package barq

import "fmt"

// Results is a live collection of objects. Close it when finished.
type Results struct {
	db     *DB
	native *nativeResults
	class  classMeta
}

// Len returns the current result count.
func (r *Results) Len() (int, error) {
	if r == nil || r.native == nil || r.native.ptr == nil {
		return 0, ErrHandleClosed
	}
	var count int
	err := r.db.call(func() error {
		var nativeErr error
		count, nativeErr = r.db.native.resultsCount(r.native)
		return nativeErr
	})
	return count, err
}

// At returns the object at index. The caller owns the returned handle.
func (r *Results) At(index int) (*Object, error) {
	if r == nil || r.native == nil || r.native.ptr == nil {
		return nil, ErrHandleClosed
	}
	if index < 0 {
		return nil, fmt.Errorf("barq: result index must not be negative")
	}
	var native *nativeObject
	err := r.db.call(func() error {
		var nativeErr error
		native, nativeErr = r.db.native.resultsObject(r.native, index)
		return nativeErr
	})
	if err != nil {
		return nil, err
	}
	return &Object{db: r.db, native: native, class: r.class}, nil
}

// Filter applies a Barq Query Language expression with no bound arguments.
func (r *Results) Filter(query string) (*Results, error) {
	if r == nil || r.native == nil || r.native.ptr == nil {
		return nil, ErrHandleClosed
	}
	var native *nativeResults
	err := r.db.call(func() error {
		var nativeErr error
		native, nativeErr = r.db.native.filter(r.native, r.class.key, query)
		return nativeErr
	})
	if err != nil {
		return nil, err
	}
	return &Results{db: r.db, native: native, class: r.class}, nil
}

// KNN applies a nearest-neighbour search to these results. Filtering before KNN
// limits the candidate set.
func (r *Results) KNN(propertyName string, query []float32, options KNNOptions) (*Results, error) {
	if r == nil || r.native == nil || r.native.ptr == nil {
		return nil, ErrHandleClosed
	}
	if err := options.validate(query); err != nil {
		return nil, err
	}
	property, err := r.db.property(r.class, propertyName)
	if err != nil {
		return nil, err
	}
	if property.schema.Vector == nil {
		return nil, fmt.Errorf("barq: property has no vector index")
	}
	if len(query) != property.schema.Vector.Dimensions {
		return nil, fmt.Errorf("barq: query vector has the wrong dimension")
	}
	var native *nativeResults
	err = r.db.call(func() error {
		var nativeErr error
		native, nativeErr = r.db.native.knn(r.native, property.key, query, options)
		return nativeErr
	})
	if err != nil {
		return nil, err
	}
	return &Results{db: r.db, native: native, class: r.class}, nil
}

// Close releases this results handle.
func (r *Results) Close() error {
	if r == nil || r.native == nil || r.native.ptr == nil {
		return nil
	}
	return r.db.call(func() error {
		r.native.release()
		return nil
	})
}
