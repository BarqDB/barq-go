package barq

/*
#include "bridge.h"
*/
import "C"

// Object is a live object handle. Close it when finished.
type Object struct {
	db     *DB
	native *nativeObject
	class  classMeta
}

// Get reads one property.
func (o *Object) Get(propertyName string) (any, error) {
	if o == nil || o.native == nil || o.native.ptr == nil {
		return nil, ErrHandleClosed
	}
	property, err := o.db.property(o.class, propertyName)
	if err != nil {
		return nil, err
	}
	var value any
	err = o.db.call(func() error {
		var nativeErr error
		value, nativeErr = o.db.native.getObjectValue(o.native, property)
		return nativeErr
	})
	return value, err
}

func (o *Object) deleteNative() error {
	if err := checkBool(C.barq_object_delete(o.native.ptr)); err != nil {
		return err
	}
	o.native.release()
	return nil
}

// Close releases this object handle. It does not delete the stored object.
func (o *Object) Close() error {
	if o == nil || o.native == nil || o.native.ptr == nil {
		return nil
	}
	return o.db.call(func() error {
		o.native.release()
		return nil
	})
}
