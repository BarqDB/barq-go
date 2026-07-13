package barq

import "fmt"

// PropertyType is the stored scalar type of a property.
type PropertyType uint8

const (
	TypeInt PropertyType = iota + 1
	TypeBool
	TypeString
	TypeBinary
	TypeFloat32
	TypeFloat64
)

// CollectionType describes whether a property is scalar or a collection.
type CollectionType uint8

const (
	CollectionNone CollectionType = iota
	CollectionList
)

// Property describes one persisted property.
type Property struct {
	Name       string
	Type       PropertyType
	Collection CollectionType
	Optional   bool
	Indexed    bool
	Vector     *VectorIndexConfig
}

// ObjectSchema describes one top-level object class.
type ObjectSchema struct {
	Name       string
	PrimaryKey string
	Properties []Property
}

// Schema is the set of classes opened by a DB.
type Schema []ObjectSchema

func (s Schema) validate() error {
	if len(s) == 0 {
		return fmt.Errorf("barq: schema must contain at least one class")
	}
	classes := make(map[string]struct{}, len(s))
	for _, class := range s {
		if class.Name == "" {
			return fmt.Errorf("barq: class name must not be empty")
		}
		if _, exists := classes[class.Name]; exists {
			return fmt.Errorf("barq: duplicate class %q", class.Name)
		}
		classes[class.Name] = struct{}{}
		properties := make(map[string]Property, len(class.Properties))
		for _, property := range class.Properties {
			if property.Name == "" {
				return fmt.Errorf("barq: property name must not be empty in %q", class.Name)
			}
			if _, exists := properties[property.Name]; exists {
				return fmt.Errorf("barq: duplicate property %q.%s", class.Name, property.Name)
			}
			if property.Type < TypeInt || property.Type > TypeFloat64 {
				return fmt.Errorf("barq: invalid type for %q.%s", class.Name, property.Name)
			}
			if property.Collection != CollectionNone && property.Collection != CollectionList {
				return fmt.Errorf("barq: unsupported collection for %q.%s", class.Name, property.Name)
			}
			if property.Collection == CollectionList && property.Type != TypeFloat32 {
				return fmt.Errorf("barq: only float32 lists are currently supported for %q.%s", class.Name, property.Name)
			}
			if property.Vector != nil {
				if property.Type != TypeFloat32 || property.Collection != CollectionList {
					return fmt.Errorf("barq: vector property %q.%s must be a float32 list", class.Name, property.Name)
				}
				if _, err := property.Vector.normalized(); err != nil {
					return fmt.Errorf("barq: invalid vector config for %q.%s: %w", class.Name, property.Name, err)
				}
			}
			properties[property.Name] = property
		}
		if class.PrimaryKey != "" {
			pk, exists := properties[class.PrimaryKey]
			if !exists {
				return fmt.Errorf("barq: primary key %q is missing from class %q", class.PrimaryKey, class.Name)
			}
			if pk.Collection != CollectionNone || (pk.Type != TypeInt && pk.Type != TypeString) {
				return fmt.Errorf("barq: primary key %q.%s must be an int or string", class.Name, class.PrimaryKey)
			}
		}
	}
	return nil
}

type propertyMeta struct {
	key    int64
	schema Property
}

type classMeta struct {
	key        uint32
	schema     ObjectSchema
	properties map[string]propertyMeta
}
