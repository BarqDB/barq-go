package barq

import (
	"fmt"
	"runtime"
	"sync"
)

// Config controls how a database is opened.
type Config struct {
	Path          string
	Schema        Schema
	SchemaVersion uint64
	InMemory      bool
}

type task struct {
	fn   func() error
	done chan taskResult
}

type taskResult struct {
	err        error
	panicValue any
}

// DB is one open Barq database. All native work is serialized on one locked OS
// thread so Go may safely use the client from different goroutines.
type DB struct {
	native  *nativeDB
	classes map[string]classMeta
	tasks   chan task
	stop    chan struct{}

	gate   sync.RWMutex
	closed bool
}

// Open opens or creates a database and reconciles vector indexes declared in
// the schema.
func Open(config Config) (*DB, error) {
	if config.Path == "" {
		return nil, fmt.Errorf("barq: path must not be empty")
	}
	if err := config.Schema.validate(); err != nil {
		return nil, err
	}
	db := &DB{
		classes: make(map[string]classMeta, len(config.Schema)),
		tasks:   make(chan task),
		stop:    make(chan struct{}),
	}
	ready := make(chan struct{})
	go db.run(ready)
	<-ready

	err := db.call(func() error {
		native, err := openNative(config)
		if err != nil {
			return err
		}
		db.native = native
		if err := db.loadMetadata(config.Schema); err != nil {
			return err
		}
		return db.reconcileVectorIndexes()
	})
	if err != nil {
		_ = db.closeAfterOpenFailure()
		return nil, err
	}
	return db, nil
}

func (db *DB) run(ready chan<- struct{}) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	close(ready)
	for {
		select {
		case current := <-db.tasks:
			result := taskResult{}
			func() {
				defer func() { result.panicValue = recover() }()
				result.err = current.fn()
			}()
			current.done <- result
		case <-db.stop:
			return
		}
	}
}

func (db *DB) call(fn func() error) error {
	db.gate.RLock()
	defer db.gate.RUnlock()
	if db.closed {
		return ErrClosed
	}
	return db.callLocked(fn)
}

func (db *DB) callLocked(fn func() error) error {
	done := make(chan taskResult, 1)
	db.tasks <- task{fn: fn, done: done}
	result := <-done
	if result.panicValue != nil {
		panic(result.panicValue)
	}
	return result.err
}

func (db *DB) loadMetadata(schema Schema) error {
	for _, class := range schema {
		classKey, err := db.native.resolveClass(class.Name)
		if err != nil {
			return err
		}
		meta := classMeta{
			key:        classKey,
			schema:     class,
			properties: make(map[string]propertyMeta, len(class.Properties)),
		}
		for _, property := range class.Properties {
			key, err := db.native.resolveProperty(classKey, property.Name)
			if err != nil {
				return err
			}
			meta.properties[property.Name] = propertyMeta{key: key, schema: property}
		}
		db.classes[class.Name] = meta
	}
	return nil
}

func (db *DB) reconcileVectorIndexes() (err error) {
	if err = db.native.beginWrite(); err != nil {
		return err
	}
	committed := false
	defer func() {
		if !committed {
			_ = db.native.rollback()
		}
	}()
	for _, class := range db.classes {
		for name, property := range class.properties {
			if property.schema.Vector == nil {
				continue
			}
			desired, normalizeErr := property.schema.Vector.normalized()
			if normalizeErr != nil {
				return normalizeErr
			}
			has, nativeErr := db.native.hasVectorIndex(class.key, property.key)
			if nativeErr != nil {
				return nativeErr
			}
			if !has {
				if nativeErr = db.native.addVectorIndex(class.key, property.key, desired); nativeErr != nil {
					return nativeErr
				}
				continue
			}
			existing, nativeErr := db.native.vectorIndexConfig(class.key, property.key)
			if nativeErr != nil {
				return nativeErr
			}
			if !persistedVectorConfigEqual(existing, desired) {
				return fmt.Errorf("barq: vector index %s.%s has a different persisted configuration", class.schema.Name, name)
			}
		}
	}
	if err = db.native.commit(); err != nil {
		return err
	}
	committed = true
	return nil
}

func persistedVectorConfigEqual(left, right VectorIndexConfig) bool {
	return left.Dimensions == right.Dimensions && left.Metric == right.Metric && left.Encoding == right.Encoding &&
		left.M == right.M && left.EFConstruction == right.EFConstruction && left.EFSearch == right.EFSearch
}

func (db *DB) class(name string) (classMeta, error) {
	class, exists := db.classes[name]
	if !exists {
		return classMeta{}, fmt.Errorf("%w: %s", ErrUnknownClass, name)
	}
	return class, nil
}

func (db *DB) property(class classMeta, name string) (propertyMeta, error) {
	property, exists := class.properties[name]
	if !exists {
		return propertyMeta{}, fmt.Errorf("%w: %s.%s", ErrUnknownProperty, class.schema.Name, name)
	}
	return property, nil
}

// Write runs fn in a write transaction. The callback runs on the database's
// locked native thread; use the supplied Tx inside it rather than calling DB or
// handle methods recursively.
func (db *DB) Write(fn func(*Tx) error) error {
	if fn == nil {
		return fmt.Errorf("barq: write callback must not be nil")
	}
	return db.call(func() (err error) {
		if err = db.native.beginWrite(); err != nil {
			return err
		}
		committed := false
		defer func() {
			if !committed {
				_ = db.native.rollback()
			}
		}()
		tx := &Tx{db: db, active: true}
		func() {
			defer func() { tx.active = false }()
			err = fn(tx)
		}()
		if err != nil {
			return err
		}
		if err = db.native.commit(); err != nil {
			return err
		}
		committed = true
		return nil
	})
}

// All returns live results containing every object of className.
func (db *DB) All(className string) (*Results, error) {
	class, err := db.class(className)
	if err != nil {
		return nil, err
	}
	var native *nativeResults
	err = db.call(func() error {
		var nativeErr error
		native, nativeErr = db.native.all(class.key)
		return nativeErr
	})
	if err != nil {
		return nil, err
	}
	return &Results{db: db, native: native, class: class}, nil
}

// Find returns an object by primary key. found is false when it does not exist.
func (db *DB) Find(className string, primaryKey any) (object *Object, found bool, err error) {
	class, err := db.class(className)
	if err != nil {
		return nil, false, err
	}
	var native *nativeObject
	err = db.call(func() error {
		var nativeErr error
		native, found, nativeErr = db.native.findObject(class, primaryKey)
		return nativeErr
	})
	if err != nil || !found {
		return nil, found, err
	}
	return &Object{db: db, native: native, class: class}, true, nil
}

// Close closes the database. All Object and Results handles must be closed first.
func (db *DB) Close() error {
	db.gate.Lock()
	defer db.gate.Unlock()
	if db.closed {
		return nil
	}
	err := db.callLocked(func() error { return db.native.close() })
	db.closed = true
	close(db.stop)
	return err
}

func (db *DB) closeAfterOpenFailure() error {
	db.gate.Lock()
	defer db.gate.Unlock()
	var err error
	if db.native != nil {
		err = db.callLocked(func() error { return db.native.close() })
	}
	db.closed = true
	close(db.stop)
	return err
}

// Tx is active only for the duration of a Write callback.
type Tx struct {
	db     *DB
	active bool
}

func (tx *Tx) checkActive() error {
	if tx == nil || tx.db == nil || !tx.active {
		return fmt.Errorf("barq: transaction is no longer active")
	}
	return nil
}

// Create inserts an object and sets its initial values.
func (tx *Tx) Create(className string, values map[string]any) (*Object, error) {
	if err := tx.checkActive(); err != nil {
		return nil, err
	}
	class, err := tx.db.class(className)
	if err != nil {
		return nil, err
	}
	native, err := tx.db.native.createObject(class, values)
	if err != nil {
		return nil, err
	}
	return &Object{db: tx.db, native: native, class: class}, nil
}

// Set updates one property inside the active write transaction.
func (tx *Tx) Set(object *Object, propertyName string, value any) error {
	if err := tx.checkActive(); err != nil {
		return err
	}
	if object == nil || object.native == nil || object.native.ptr == nil {
		return ErrHandleClosed
	}
	if object.db != tx.db {
		return fmt.Errorf("barq: object belongs to a different database")
	}
	property, err := tx.db.property(object.class, propertyName)
	if err != nil {
		return err
	}
	return tx.db.native.setObjectValue(object.native, property, value)
}

// Get reads one property inside the active write transaction.
func (tx *Tx) Get(object *Object, propertyName string) (any, error) {
	if err := tx.checkActive(); err != nil {
		return nil, err
	}
	if object == nil || object.native == nil || object.native.ptr == nil {
		return nil, ErrHandleClosed
	}
	if object.db != tx.db {
		return nil, fmt.Errorf("barq: object belongs to a different database")
	}
	property, err := tx.db.property(object.class, propertyName)
	if err != nil {
		return nil, err
	}
	return tx.db.native.getObjectValue(object.native, property)
}

// Delete deletes an object inside the active write transaction.
func (tx *Tx) Delete(object *Object) error {
	if err := tx.checkActive(); err != nil {
		return err
	}
	if object == nil || object.native == nil || object.native.ptr == nil {
		return ErrHandleClosed
	}
	if object.db != tx.db {
		return fmt.Errorf("barq: object belongs to a different database")
	}
	return object.deleteNative()
}

// RemoveVectorIndex removes a vector index inside the active write transaction.
func (tx *Tx) RemoveVectorIndex(className, propertyName string) error {
	if err := tx.checkActive(); err != nil {
		return err
	}
	class, err := tx.db.class(className)
	if err != nil {
		return err
	}
	property, err := tx.db.property(class, propertyName)
	if err != nil {
		return err
	}
	return tx.db.native.removeVectorIndex(class.key, property.key)
}

// RebuildVectorIndex rebuilds a vector index inside the active write transaction.
func (tx *Tx) RebuildVectorIndex(className, propertyName string) error {
	if err := tx.checkActive(); err != nil {
		return err
	}
	class, err := tx.db.class(className)
	if err != nil {
		return err
	}
	property, err := tx.db.property(class, propertyName)
	if err != nil {
		return err
	}
	return tx.db.native.rebuildVectorIndex(class.key, property.key)
}
