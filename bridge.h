#ifndef BARQ_GO_BRIDGE_H
#define BARQ_GO_BRIDGE_H

#include <barq.h>

#ifdef __cplusplus
extern "C" {
#endif

typedef struct barq_go_schema_builder barq_go_schema_builder_t;

barq_go_schema_builder_t* barq_go_schema_builder_new(size_t class_count);
void barq_go_schema_builder_set_class(barq_go_schema_builder_t*, size_t class_index, const char* name,
                                      const char* primary_key, size_t property_count);
void barq_go_schema_builder_set_property(barq_go_schema_builder_t*, size_t class_index, size_t property_index,
                                         const char* name, barq_property_type_e type,
                                         barq_collection_type_e collection, int flags);
barq_schema_t* barq_go_schema_builder_build(barq_go_schema_builder_t*);
void barq_go_schema_builder_free(barq_go_schema_builder_t*);

barq_value_t barq_go_null_value(void);
barq_value_t barq_go_int_value(int64_t value);
barq_value_t barq_go_bool_value(bool value);
barq_value_t barq_go_string_value(const char* data, size_t size);
barq_value_t barq_go_binary_value(const uint8_t* data, size_t size);
barq_value_t barq_go_float_value(float value);
barq_value_t barq_go_double_value(double value);

int64_t barq_go_value_int(barq_value_t value);
bool barq_go_value_bool(barq_value_t value);
const char* barq_go_value_string_data(barq_value_t value);
size_t barq_go_value_string_size(barq_value_t value);
const uint8_t* barq_go_value_binary_data(barq_value_t value);
size_t barq_go_value_binary_size(barq_value_t value);
float barq_go_value_float(barq_value_t value);
double barq_go_value_double(barq_value_t value);
barq_value_type_e barq_go_value_type(barq_value_t value);

// Creates a thread-confined scheduler. The Go binding serializes every native
// call onto one locked OS thread and never uses async change notifications, so
// there is no event loop to bind to. barq-core only ships a built-in default
// scheduler on Apple/Android/Emscripten; on other platforms (e.g. Linux)
// barq_open() aborts unless a scheduler is supplied, so we always supply this
// one. The returned handle must be released with barq_release().
barq_scheduler_t* barq_go_make_generic_scheduler(void);

#ifdef __cplusplus
}
#endif

#endif
