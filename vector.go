package barq

import (
	"fmt"
	"math"
)

// VectorMetric controls how vector distance is calculated.
type VectorMetric uint8

const (
	MetricDefault VectorMetric = iota
	MetricInnerProduct
	MetricL2
	MetricCosine
)

// VectorEncoding controls how vectors are stored in the index.
type VectorEncoding uint8

const (
	EncodingDefault VectorEncoding = iota
	EncodingFloat32
	EncodingSQ8
)

// VectorIndexConfig configures an HNSW vector index.
type VectorIndexConfig struct {
	Dimensions     int
	Metric         VectorMetric
	Encoding       VectorEncoding
	M              int
	EFConstruction int
	EFSearch       int
	BuildThreads   int
}

func (c VectorIndexConfig) normalized() (VectorIndexConfig, error) {
	if c.Dimensions <= 0 {
		return c, fmt.Errorf("dimensions must be positive")
	}
	if c.Metric == MetricDefault {
		c.Metric = MetricCosine
	}
	if c.Metric < MetricInnerProduct || c.Metric > MetricCosine {
		return c, fmt.Errorf("invalid metric")
	}
	if c.Encoding == EncodingDefault {
		c.Encoding = EncodingFloat32
	}
	if c.Encoding < EncodingFloat32 || c.Encoding > EncodingSQ8 {
		return c, fmt.Errorf("invalid encoding")
	}
	if c.M == 0 {
		c.M = 16
	}
	if c.EFConstruction == 0 {
		c.EFConstruction = 200
	}
	if c.M < 2 || c.EFConstruction < 1 || c.EFSearch < 0 || c.BuildThreads < 0 {
		return c, fmt.Errorf("m must be at least 2; efConstruction must be positive; efSearch and buildThreads must not be negative")
	}
	return c, nil
}

// KNNOptions controls one nearest-neighbour search.
type KNNOptions struct {
	K     int
	EF    int
	Exact bool
}

func (o KNNOptions) validate(query []float32) error {
	if o.K <= 0 {
		return fmt.Errorf("barq: k must be positive")
	}
	if o.EF < 0 {
		return fmt.Errorf("barq: ef must not be negative")
	}
	if len(query) == 0 {
		return fmt.Errorf("barq: query vector must not be empty")
	}
	for _, value := range query {
		if math.IsNaN(float64(value)) || math.IsInf(float64(value), 0) {
			return fmt.Errorf("barq: query vector must contain only finite values")
		}
	}
	return nil
}

// HasVectorIndex reports whether a property currently has a local vector index.
func (db *DB) HasVectorIndex(className, propertyName string) (bool, error) {
	class, err := db.class(className)
	if err != nil {
		return false, err
	}
	property, err := db.property(class, propertyName)
	if err != nil {
		return false, err
	}
	var found bool
	err = db.call(func() error {
		var nativeErr error
		found, nativeErr = db.native.hasVectorIndex(class.key, property.key)
		return nativeErr
	})
	return found, err
}

// GetVectorIndexConfig returns the current index configuration. BuildThreads is
// a build-only setting and is not part of persisted index compatibility.
func (db *DB) GetVectorIndexConfig(className, propertyName string) (VectorIndexConfig, error) {
	class, err := db.class(className)
	if err != nil {
		return VectorIndexConfig{}, err
	}
	property, err := db.property(class, propertyName)
	if err != nil {
		return VectorIndexConfig{}, err
	}
	var config VectorIndexConfig
	err = db.call(func() error {
		var nativeErr error
		config, nativeErr = db.native.vectorIndexConfig(class.key, property.key)
		return nativeErr
	})
	return config, err
}

// AddVectorIndex creates a local vector index inside the active transaction.
func (tx *Tx) AddVectorIndex(className, propertyName string, config VectorIndexConfig) error {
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
	config, err = config.normalized()
	if err != nil {
		return err
	}
	return tx.db.native.addVectorIndex(class.key, property.key, config)
}
