#include "bridge.h"

#include <pthread.h>
#include <stdlib.h>
#include <string.h>

struct barq_go_schema_builder {
    size_t class_count;
    barq_class_info_t* classes;
    barq_property_info_t** properties;
};

static char* duplicate_string(const char* value)
{
    return strdup(value ? value : "");
}

barq_go_schema_builder_t* barq_go_schema_builder_new(size_t class_count)
{
    barq_go_schema_builder_t* builder = calloc(1, sizeof(*builder));
    if (!builder)
        return NULL;
    builder->class_count = class_count;
    builder->classes = calloc(class_count, sizeof(*builder->classes));
    builder->properties = calloc(class_count, sizeof(*builder->properties));
    if (!builder->classes || !builder->properties) {
        barq_go_schema_builder_free(builder);
        return NULL;
    }
    return builder;
}

void barq_go_schema_builder_set_class(barq_go_schema_builder_t* builder, size_t class_index, const char* name,
                                      const char* primary_key, size_t property_count)
{
    if (!builder || class_index >= builder->class_count)
        return;
    barq_class_info_t* info = &builder->classes[class_index];
    info->name = duplicate_string(name);
    info->primary_key = duplicate_string(primary_key);
    info->num_properties = property_count;
    info->num_computed_properties = 0;
    info->key = BARQ_INVALID_CLASS_KEY;
    info->flags = BARQ_CLASS_NORMAL;
    builder->properties[class_index] = calloc(property_count, sizeof(barq_property_info_t));
}

void barq_go_schema_builder_set_property(barq_go_schema_builder_t* builder, size_t class_index,
                                         size_t property_index, const char* name, barq_property_type_e type,
                                         barq_collection_type_e collection, int flags)
{
    if (!builder || class_index >= builder->class_count ||
        property_index >= builder->classes[class_index].num_properties)
        return;
    barq_property_info_t* info = &builder->properties[class_index][property_index];
    info->name = duplicate_string(name);
    info->public_name = duplicate_string("");
    info->type = type;
    info->collection_type = collection;
    info->link_target = duplicate_string("");
    info->link_origin_property_name = duplicate_string("");
    info->key = BARQ_INVALID_PROPERTY_KEY;
    info->flags = flags;
}

barq_schema_t* barq_go_schema_builder_build(barq_go_schema_builder_t* builder)
{
    if (!builder)
        return NULL;
    return barq_schema_new(builder->classes, builder->class_count,
                           (const barq_property_info_t**)builder->properties);
}

void barq_go_schema_builder_free(barq_go_schema_builder_t* builder)
{
    if (!builder)
        return;
    for (size_t i = 0; i < builder->class_count; ++i) {
        free((void*)builder->classes[i].name);
        free((void*)builder->classes[i].primary_key);
        for (size_t j = 0; j < builder->classes[i].num_properties; ++j) {
            barq_property_info_t* info = &builder->properties[i][j];
            free((void*)info->name);
            free((void*)info->public_name);
            free((void*)info->link_target);
            free((void*)info->link_origin_property_name);
        }
        free(builder->properties[i]);
    }
    free(builder->properties);
    free(builder->classes);
    free(builder);
}

barq_value_t barq_go_null_value(void)
{
    barq_value_t out = {0};
    out.type = BARQ_TYPE_NULL;
    return out;
}

barq_value_t barq_go_int_value(int64_t value)
{
    barq_value_t out = {0};
    out.integer = value;
    out.type = BARQ_TYPE_INT;
    return out;
}

barq_value_t barq_go_bool_value(bool value)
{
    barq_value_t out = {0};
    out.boolean = value;
    out.type = BARQ_TYPE_BOOL;
    return out;
}

barq_value_t barq_go_string_value(const char* data, size_t size)
{
    barq_value_t out = {0};
    out.string.data = data;
    out.string.size = size;
    out.type = BARQ_TYPE_STRING;
    return out;
}

barq_value_t barq_go_binary_value(const uint8_t* data, size_t size)
{
    barq_value_t out = {0};
    out.binary.data = data;
    out.binary.size = size;
    out.type = BARQ_TYPE_BINARY;
    return out;
}

barq_value_t barq_go_float_value(float value)
{
    barq_value_t out = {0};
    out.fnum = value;
    out.type = BARQ_TYPE_FLOAT;
    return out;
}

barq_value_t barq_go_double_value(double value)
{
    barq_value_t out = {0};
    out.dnum = value;
    out.type = BARQ_TYPE_DOUBLE;
    return out;
}

int64_t barq_go_value_int(barq_value_t value) { return value.integer; }
bool barq_go_value_bool(barq_value_t value) { return value.boolean; }
const char* barq_go_value_string_data(barq_value_t value) { return value.string.data; }
size_t barq_go_value_string_size(barq_value_t value) { return value.string.size; }
const uint8_t* barq_go_value_binary_data(barq_value_t value) { return value.binary.data; }
size_t barq_go_value_binary_size(barq_value_t value) { return value.binary.size; }
float barq_go_value_float(barq_value_t value) { return value.fnum; }
double barq_go_value_double(barq_value_t value) { return value.dnum; }
barq_value_type_e barq_go_value_type(barq_value_t value) { return value.type; }

// A thread-confined scheduler: it belongs to the thread that created it and
// reports that it cannot deliver notifications, mirroring barq-core's built-in
// GenericScheduler. That matches the Go binding, which pins all native work to
// one locked OS thread and only performs synchronous operations.
typedef struct {
    pthread_t thread;
} barq_go_scheduler_state;

static void barq_go_scheduler_free(barq_userdata_t userdata)
{
    free(userdata);
}

static void barq_go_scheduler_notify(barq_userdata_t userdata, barq_work_queue_t* work_queue)
{
    (void)userdata;
    (void)work_queue;
}

static bool barq_go_scheduler_is_on_thread(barq_userdata_t userdata)
{
    barq_go_scheduler_state* state = (barq_go_scheduler_state*)userdata;
    return pthread_equal(state->thread, pthread_self()) != 0;
}

static bool barq_go_scheduler_is_same_as(const barq_userdata_t a, const barq_userdata_t b)
{
    return a == b;
}

static bool barq_go_scheduler_can_deliver_notifications(barq_userdata_t userdata)
{
    (void)userdata;
    return false;
}

barq_scheduler_t* barq_go_make_generic_scheduler(void)
{
    barq_go_scheduler_state* state = calloc(1, sizeof(*state));
    if (!state)
        return NULL;
    state->thread = pthread_self();
    return barq_scheduler_new(state, barq_go_scheduler_free, barq_go_scheduler_notify,
                              barq_go_scheduler_is_on_thread, barq_go_scheduler_is_same_as,
                              barq_go_scheduler_can_deliver_notifications);
}
