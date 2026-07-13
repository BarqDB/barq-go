package barq

/*
#cgo CFLAGS: -I${SRCDIR}/external/core/src
#cgo darwin LDFLAGS: ${SRCDIR}/external/core/build-go/src/barq/object-store/c_api/libbarq-ffi-static.a ${SRCDIR}/external/core/build-go/src/barq/object-store/libbarq-object-store.a ${SRCDIR}/external/core/build-go/src/barq/parser/libbarq-parser.a ${SRCDIR}/external/core/build-go/src/barq/sync/libbarq-sync.a ${SRCDIR}/external/core/build-go/src/barq/libbarq.a -framework Security -framework Foundation -lz -lcompression -lc++
#cgo linux LDFLAGS: ${SRCDIR}/external/core/build-go/src/barq/object-store/c_api/libbarq-ffi-static.a ${SRCDIR}/external/core/build-go/src/barq/object-store/libbarq-object-store.a ${SRCDIR}/external/core/build-go/src/barq/parser/libbarq-parser.a ${SRCDIR}/external/core/build-go/src/barq/sync/libbarq-sync.a ${SRCDIR}/external/core/build-go/src/barq/libbarq.a -lz -lssl -lcrypto -ldl -lpthread -lm -lstdc++
#include <stdlib.h>
#include "bridge.h"
*/
import "C"

import (
	"fmt"
	"math"
	"unsafe"
)

type nativeDB struct {
	ptr *C.barq_t
}

type nativeObject struct {
	ptr *C.barq_object_t
}

type nativeResults struct {
	ptr *C.barq_results_t
}

func lastError() error {
	var value C.barq_error_t
	if !bool(C.barq_get_last_error(&value)) {
		return fmt.Errorf("barq: native call failed without an error")
	}
	err := &Error{
		Code:       int(value.error),
		Categories: uint(value.categories),
	}
	if value.message != nil {
		err.Message = C.GoString(value.message)
	}
	if value.path != nil {
		err.Path = C.GoString(value.path)
	}
	C.barq_clear_last_error()
	return err
}

func checkBool(ok C.bool) error {
	if !bool(ok) {
		return lastError()
	}
	return nil
}

func propertyTypeToNative(value PropertyType) C.barq_property_type_e {
	switch value {
	case TypeInt:
		return C.BARQ_PROPERTY_TYPE_INT
	case TypeBool:
		return C.BARQ_PROPERTY_TYPE_BOOL
	case TypeString:
		return C.BARQ_PROPERTY_TYPE_STRING
	case TypeBinary:
		return C.BARQ_PROPERTY_TYPE_BINARY
	case TypeFloat32:
		return C.BARQ_PROPERTY_TYPE_FLOAT
	case TypeFloat64:
		return C.BARQ_PROPERTY_TYPE_DOUBLE
	default:
		panic("invalid property type")
	}
}

func collectionTypeToNative(value CollectionType) C.barq_collection_type_e {
	if value == CollectionList {
		return C.BARQ_COLLECTION_TYPE_LIST
	}
	return C.BARQ_COLLECTION_TYPE_NONE
}

func buildNativeSchema(schema Schema) (*C.barq_schema_t, error) {
	builder := C.barq_go_schema_builder_new(C.size_t(len(schema)))
	if builder == nil {
		return nil, fmt.Errorf("barq: could not allocate schema builder")
	}
	defer C.barq_go_schema_builder_free(builder)

	for classIndex, class := range schema {
		className := C.CString(class.Name)
		primaryKey := C.CString(class.PrimaryKey)
		C.barq_go_schema_builder_set_class(builder, C.size_t(classIndex), className, primaryKey,
			C.size_t(len(class.Properties)))
		C.free(unsafe.Pointer(className))
		C.free(unsafe.Pointer(primaryKey))
		for propertyIndex, property := range class.Properties {
			name := C.CString(property.Name)
			flags := C.int(C.BARQ_PROPERTY_NORMAL)
			if property.Optional {
				flags |= C.BARQ_PROPERTY_NULLABLE
			}
			if property.Indexed {
				flags |= C.BARQ_PROPERTY_INDEXED
			}
			if property.Name == class.PrimaryKey {
				flags |= C.BARQ_PROPERTY_PRIMARY_KEY
			}
			C.barq_go_schema_builder_set_property(builder, C.size_t(classIndex), C.size_t(propertyIndex), name,
				propertyTypeToNative(property.Type), collectionTypeToNative(property.Collection), flags)
			C.free(unsafe.Pointer(name))
		}
	}

	native := C.barq_go_schema_builder_build(builder)
	if native == nil {
		return nil, lastError()
	}
	if err := checkBool(C.barq_schema_validate(native, C.uint64_t(C.BARQ_SCHEMA_VALIDATION_BASIC))); err != nil {
		C.barq_release(unsafe.Pointer(native))
		return nil, err
	}
	return native, nil
}

func openNative(config Config) (*nativeDB, error) {
	schema, err := buildNativeSchema(config.Schema)
	if err != nil {
		return nil, err
	}
	defer C.barq_release(unsafe.Pointer(schema))

	nativeConfig := C.barq_config_new()
	if nativeConfig == nil {
		return nil, lastError()
	}
	defer C.barq_release(unsafe.Pointer(nativeConfig))

	path := C.CString(config.Path)
	C.barq_config_set_path(nativeConfig, path)
	C.free(unsafe.Pointer(path))
	C.barq_config_set_schema_mode(nativeConfig, C.BARQ_SCHEMA_MODE_AUTOMATIC)
	C.barq_config_set_schema(nativeConfig, schema)
	C.barq_config_set_schema_version(nativeConfig, C.uint64_t(config.SchemaVersion))
	C.barq_config_set_in_memory(nativeConfig, C.bool(config.InMemory))

	// barq-core has no built-in default scheduler on non-Apple/Android
	// platforms, so barq_open aborts on e.g. Linux unless one is supplied. The
	// binding runs every native call on one locked OS thread, so a
	// thread-confined scheduler is the correct model on every platform.
	scheduler := C.barq_go_make_generic_scheduler()
	if scheduler == nil {
		return nil, lastError()
	}
	C.barq_config_set_scheduler(nativeConfig, scheduler)
	C.barq_release(unsafe.Pointer(scheduler))

	ptr := C.barq_open(nativeConfig)
	if ptr == nil {
		return nil, lastError()
	}
	return &nativeDB{ptr: ptr}, nil
}

func (n *nativeDB) close() error {
	if n == nil || n.ptr == nil {
		return nil
	}
	err := checkBool(C.barq_close(n.ptr))
	C.barq_release(unsafe.Pointer(n.ptr))
	n.ptr = nil
	return err
}

func (n *nativeDB) beginWrite() error { return checkBool(C.barq_begin_write(n.ptr)) }
func (n *nativeDB) commit() error     { return checkBool(C.barq_commit(n.ptr)) }
func (n *nativeDB) rollback() error   { return checkBool(C.barq_rollback(n.ptr)) }

func (n *nativeDB) resolveClass(name string) (uint32, error) {
	cname := C.CString(name)
	defer C.free(unsafe.Pointer(cname))
	var found C.bool
	var info C.barq_class_info_t
	if err := checkBool(C.barq_find_class(n.ptr, cname, &found, &info)); err != nil {
		return 0, err
	}
	if !bool(found) {
		return 0, fmt.Errorf("%w: %s", ErrUnknownClass, name)
	}
	return uint32(info.key), nil
}

func (n *nativeDB) resolveProperty(classKey uint32, name string) (int64, error) {
	cname := C.CString(name)
	defer C.free(unsafe.Pointer(cname))
	var found C.bool
	var info C.barq_property_info_t
	if err := checkBool(C.barq_find_property(n.ptr, C.barq_class_key_t(classKey), cname, &found, &info)); err != nil {
		return 0, err
	}
	if !bool(found) {
		return 0, fmt.Errorf("%w: %s", ErrUnknownProperty, name)
	}
	return int64(info.key), nil
}

func makeNativeValue(value any) (C.barq_value_t, func(), error) {
	cleanup := func() {}
	switch value := value.(type) {
	case nil:
		return C.barq_go_null_value(), cleanup, nil
	case int:
		return C.barq_go_int_value(C.int64_t(value)), cleanup, nil
	case int8:
		return C.barq_go_int_value(C.int64_t(value)), cleanup, nil
	case int16:
		return C.barq_go_int_value(C.int64_t(value)), cleanup, nil
	case int32:
		return C.barq_go_int_value(C.int64_t(value)), cleanup, nil
	case int64:
		return C.barq_go_int_value(C.int64_t(value)), cleanup, nil
	case uint:
		if uint64(value) > math.MaxInt64 {
			return C.barq_value_t{}, cleanup, fmt.Errorf("barq: integer is too large")
		}
		return C.barq_go_int_value(C.int64_t(value)), cleanup, nil
	case uint32:
		return C.barq_go_int_value(C.int64_t(value)), cleanup, nil
	case uint64:
		if value > math.MaxInt64 {
			return C.barq_value_t{}, cleanup, fmt.Errorf("barq: integer is too large")
		}
		return C.barq_go_int_value(C.int64_t(value)), cleanup, nil
	case bool:
		return C.barq_go_bool_value(C.bool(value)), cleanup, nil
	case string:
		ptr := copyBytes([]byte(value))
		cleanup = func() { C.free(ptr) }
		return C.barq_go_string_value((*C.char)(ptr), C.size_t(len(value))), cleanup, nil
	case []byte:
		ptr := copyBytes(value)
		cleanup = func() { C.free(ptr) }
		return C.barq_go_binary_value((*C.uint8_t)(ptr), C.size_t(len(value))), cleanup, nil
	case float32:
		return C.barq_go_float_value(C.float(value)), cleanup, nil
	case float64:
		return C.barq_go_double_value(C.double(value)), cleanup, nil
	default:
		return C.barq_value_t{}, cleanup, fmt.Errorf("barq: unsupported value type %T", value)
	}
}

func copyBytes(value []byte) unsafe.Pointer {
	if len(value) == 0 {
		return C.malloc(1)
	}
	return C.CBytes(value)
}

func (n *nativeDB) createObject(class classMeta, values map[string]any) (*nativeObject, error) {
	var ptr *C.barq_object_t
	if class.schema.PrimaryKey != "" {
		pk, exists := values[class.schema.PrimaryKey]
		if !exists {
			return nil, fmt.Errorf("barq: missing primary key %q", class.schema.PrimaryKey)
		}
		value, cleanup, err := makeNativeValue(pk)
		if err != nil {
			return nil, err
		}
		ptr = C.barq_object_create_with_primary_key(n.ptr, C.barq_class_key_t(class.key), value)
		cleanup()
	} else {
		ptr = C.barq_object_create(n.ptr, C.barq_class_key_t(class.key))
	}
	if ptr == nil {
		return nil, lastError()
	}
	object := &nativeObject{ptr: ptr}
	for name, value := range values {
		if name == class.schema.PrimaryKey {
			continue
		}
		property, exists := class.properties[name]
		if !exists {
			object.release()
			return nil, fmt.Errorf("%w: %s.%s", ErrUnknownProperty, class.schema.Name, name)
		}
		if err := n.setObjectValue(object, property, value); err != nil {
			object.release()
			return nil, err
		}
	}
	return object, nil
}

func (n *nativeDB) setObjectValue(object *nativeObject, property propertyMeta, value any) error {
	if property.schema.Collection == CollectionList {
		values, ok := value.([]float32)
		if !ok || property.schema.Type != TypeFloat32 {
			return fmt.Errorf("barq: %s expects []float32", property.schema.Name)
		}
		if config := property.schema.Vector; config != nil && len(values) != config.Dimensions {
			return fmt.Errorf("barq: %s expects a vector with %d dimensions", property.schema.Name, config.Dimensions)
		}
		for _, item := range values {
			if math.IsNaN(float64(item)) || math.IsInf(float64(item), 0) {
				return fmt.Errorf("barq: %s expects only finite vector values", property.schema.Name)
			}
		}
		list := C.barq_get_list(object.ptr, C.barq_property_key_t(property.key))
		if list == nil {
			return lastError()
		}
		defer C.barq_release(unsafe.Pointer(list))
		if err := checkBool(C.barq_list_clear(list)); err != nil {
			return err
		}
		for index, item := range values {
			if err := checkBool(C.barq_list_insert(list, C.size_t(index), C.barq_go_float_value(C.float(item)))); err != nil {
				return err
			}
		}
		return nil
	}
	native, cleanup, err := makeNativeValue(value)
	if err != nil {
		return err
	}
	defer cleanup()
	return checkBool(C.barq_set_value(object.ptr, C.barq_property_key_t(property.key), native, false))
}

func (n *nativeDB) findObject(class classMeta, primaryKey any) (*nativeObject, bool, error) {
	if class.schema.PrimaryKey == "" {
		return nil, false, fmt.Errorf("barq: class %s has no primary key", class.schema.Name)
	}
	value, cleanup, err := makeNativeValue(primaryKey)
	if err != nil {
		return nil, false, err
	}
	defer cleanup()
	var found C.bool
	ptr := C.barq_object_find_with_primary_key(n.ptr, C.barq_class_key_t(class.key), value, &found)
	if !bool(found) {
		if ptr != nil {
			C.barq_release(unsafe.Pointer(ptr))
		}
		var nativeError C.barq_error_t
		if bool(C.barq_get_last_error(&nativeError)) {
			return nil, false, lastError()
		}
		return nil, false, nil
	}
	if ptr == nil {
		return nil, false, lastError()
	}
	return &nativeObject{ptr: ptr}, true, nil
}

func (n *nativeDB) getObjectValue(object *nativeObject, property propertyMeta) (any, error) {
	if property.schema.Collection == CollectionList {
		list := C.barq_get_list(object.ptr, C.barq_property_key_t(property.key))
		if list == nil {
			return nil, lastError()
		}
		defer C.barq_release(unsafe.Pointer(list))
		var size C.size_t
		if err := checkBool(C.barq_list_size(list, &size)); err != nil {
			return nil, err
		}
		out := make([]float32, int(size))
		for index := range out {
			var value C.barq_value_t
			if err := checkBool(C.barq_list_get(list, C.size_t(index), &value)); err != nil {
				return nil, err
			}
			if C.barq_go_value_type(value) != C.BARQ_TYPE_FLOAT {
				return nil, fmt.Errorf("barq: list %s contained a non-float value", property.schema.Name)
			}
			out[index] = float32(C.barq_go_value_float(value))
		}
		return out, nil
	}
	var value C.barq_value_t
	if err := checkBool(C.barq_get_value(object.ptr, C.barq_property_key_t(property.key), &value)); err != nil {
		return nil, err
	}
	switch C.barq_go_value_type(value) {
	case C.BARQ_TYPE_NULL:
		return nil, nil
	case C.BARQ_TYPE_INT:
		return int64(C.barq_go_value_int(value)), nil
	case C.BARQ_TYPE_BOOL:
		return bool(C.barq_go_value_bool(value)), nil
	case C.BARQ_TYPE_STRING:
		return C.GoStringN(C.barq_go_value_string_data(value), C.int(C.barq_go_value_string_size(value))), nil
	case C.BARQ_TYPE_BINARY:
		return C.GoBytes(unsafe.Pointer(C.barq_go_value_binary_data(value)), C.int(C.barq_go_value_binary_size(value))), nil
	case C.BARQ_TYPE_FLOAT:
		return float32(C.barq_go_value_float(value)), nil
	case C.BARQ_TYPE_DOUBLE:
		return float64(C.barq_go_value_double(value)), nil
	default:
		return nil, fmt.Errorf("barq: unsupported stored value type %d", int(C.barq_go_value_type(value)))
	}
}

func (o *nativeObject) release() {
	if o != nil && o.ptr != nil {
		C.barq_release(unsafe.Pointer(o.ptr))
		o.ptr = nil
	}
}

func (n *nativeDB) all(classKey uint32) (*nativeResults, error) {
	ptr := C.barq_object_find_all(n.ptr, C.barq_class_key_t(classKey))
	if ptr == nil {
		return nil, lastError()
	}
	return &nativeResults{ptr: ptr}, nil
}

func (r *nativeResults) release() {
	if r != nil && r.ptr != nil {
		C.barq_release(unsafe.Pointer(r.ptr))
		r.ptr = nil
	}
}

func (n *nativeDB) resultsCount(results *nativeResults) (int, error) {
	var count C.size_t
	if err := checkBool(C.barq_results_count(results.ptr, &count)); err != nil {
		return 0, err
	}
	return int(count), nil
}

func (n *nativeDB) resultsObject(results *nativeResults, index int) (*nativeObject, error) {
	ptr := C.barq_results_get_object(results.ptr, C.size_t(index))
	if ptr == nil {
		return nil, lastError()
	}
	return &nativeObject{ptr: ptr}, nil
}

func (n *nativeDB) filter(results *nativeResults, classKey uint32, query string) (*nativeResults, error) {
	cquery := C.CString(query)
	defer C.free(unsafe.Pointer(cquery))
	parsed := C.barq_query_parse(n.ptr, C.barq_class_key_t(classKey), cquery, 0, nil)
	if parsed == nil {
		return nil, lastError()
	}
	defer C.barq_release(unsafe.Pointer(parsed))
	ptr := C.barq_results_filter(results.ptr, parsed)
	if ptr == nil {
		return nil, lastError()
	}
	return &nativeResults{ptr: ptr}, nil
}

func metricToNative(metric VectorMetric) C.barq_vector_metric_e {
	switch metric {
	case MetricInnerProduct:
		return C.BARQ_VECTOR_METRIC_INNER_PRODUCT
	case MetricL2:
		return C.BARQ_VECTOR_METRIC_L2
	default:
		return C.BARQ_VECTOR_METRIC_COSINE
	}
}

func metricFromNative(metric C.barq_vector_metric_e) VectorMetric {
	switch metric {
	case C.BARQ_VECTOR_METRIC_INNER_PRODUCT:
		return MetricInnerProduct
	case C.BARQ_VECTOR_METRIC_L2:
		return MetricL2
	default:
		return MetricCosine
	}
}

func encodingToNative(encoding VectorEncoding) C.barq_vector_encoding_e {
	if encoding == EncodingSQ8 {
		return C.BARQ_VECTOR_ENCODING_SQ8
	}
	return C.BARQ_VECTOR_ENCODING_FLOAT32
}

func encodingFromNative(encoding C.barq_vector_encoding_e) VectorEncoding {
	if encoding == C.BARQ_VECTOR_ENCODING_SQ8 {
		return EncodingSQ8
	}
	return EncodingFloat32
}

func (n *nativeDB) addVectorIndex(classKey uint32, propertyKey int64, config VectorIndexConfig) error {
	native := C.barq_vector_index_config_t{
		metric:          metricToNative(config.Metric),
		encoding:        encodingToNative(config.Encoding),
		dimensions:      C.size_t(config.Dimensions),
		m:               C.size_t(config.M),
		ef_construction: C.size_t(config.EFConstruction),
		ef_search:       C.size_t(config.EFSearch),
		build_threads:   C.size_t(config.BuildThreads),
	}
	return checkBool(C.barq_add_vector_index(n.ptr, C.barq_class_key_t(classKey),
		C.barq_property_key_t(propertyKey), &native))
}

func (n *nativeDB) hasVectorIndex(classKey uint32, propertyKey int64) (bool, error) {
	var found C.bool
	if err := checkBool(C.barq_has_vector_index(n.ptr, C.barq_class_key_t(classKey),
		C.barq_property_key_t(propertyKey), &found)); err != nil {
		return false, err
	}
	return bool(found), nil
}

func (n *nativeDB) vectorIndexConfig(classKey uint32, propertyKey int64) (VectorIndexConfig, error) {
	var config C.barq_vector_index_config_t
	if err := checkBool(C.barq_get_vector_index_config(n.ptr, C.barq_class_key_t(classKey),
		C.barq_property_key_t(propertyKey), &config)); err != nil {
		return VectorIndexConfig{}, err
	}
	return VectorIndexConfig{
		Dimensions:     int(config.dimensions),
		Metric:         metricFromNative(config.metric),
		Encoding:       encodingFromNative(config.encoding),
		M:              int(config.m),
		EFConstruction: int(config.ef_construction),
		EFSearch:       int(config.ef_search),
		BuildThreads:   int(config.build_threads),
	}, nil
}

func (n *nativeDB) removeVectorIndex(classKey uint32, propertyKey int64) error {
	return checkBool(C.barq_remove_vector_index(n.ptr, C.barq_class_key_t(classKey),
		C.barq_property_key_t(propertyKey)))
}

func (n *nativeDB) rebuildVectorIndex(classKey uint32, propertyKey int64) error {
	return checkBool(C.barq_rebuild_vector_index(n.ptr, C.barq_class_key_t(classKey),
		C.barq_property_key_t(propertyKey)))
}

func (n *nativeDB) knn(results *nativeResults, propertyKey int64, query []float32,
	options KNNOptions) (*nativeResults, error) {
	ptr := C.barq_results_knn_search(results.ptr, C.barq_property_key_t(propertyKey),
		(*C.float)(unsafe.Pointer(&query[0])), C.size_t(len(query)), C.size_t(options.K), C.size_t(options.EF),
		C.bool(options.Exact))
	if ptr == nil {
		return nil, lastError()
	}
	return &nativeResults{ptr: ptr}, nil
}
