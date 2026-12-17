package server

import (
	"maps"
	"reflect"

	"github.com/cucumber/messages/go/v35"
	"github.com/google/jsonschema-go/jsonschema"
)

// messagesPackage is the import path of Cucumber's message types.
var messagesPackage = reflect.TypeFor[messages.Envelope]().PkgPath()

// schemaFor infers T's JSON Schema with each Cucumber message type it reaches
// written once, under $defs, and referred to by $ref: inline, the
// GherkinDocument alone repeats Location, Tag and Step dozens of times.
func schemaFor[T any]() (*jsonschema.Schema, error) {
	types := map[reflect.Type]bool{}
	collect(reflect.TypeFor[T](), types, map[reflect.Type]bool{})
	refs := maps.Clone(forOptions.TypeSchemas)
	for t := range types {
		// Messages hold one another by pointer, and For makes the schema of a
		// pointer allow null by adding "null" to its types: a ref without
		// types would become null only.
		refs[t] = &jsonschema.Schema{Ref: "#/$defs/" + t.Name(), Types: []string{"null", "object"}}
	}
	root, err := jsonschema.For[T](&jsonschema.ForOptions{TypeSchemas: refs})
	if err != nil {
		return nil, err
	}
	if len(types) == 0 {
		return root, nil
	}
	root.Defs = map[string]*jsonschema.Schema{}
	for t := range types {
		// The type's own schema, with the message types inside it as refs.
		own := maps.Clone(refs)
		delete(own, t)
		s, err := jsonschema.ForType(t, &jsonschema.ForOptions{TypeSchemas: own})
		if err != nil {
			return nil, err
		}
		root.Defs[t.Name()] = s
	}
	return root, nil
}

// collect finds the named struct types of Cucumber's messages package that
// t reaches.
func collect(t reflect.Type, found, seen map[reflect.Type]bool) {
	if seen[t] {
		return
	}
	seen[t] = true
	switch t.Kind() {
	case reflect.Pointer, reflect.Slice, reflect.Array, reflect.Map:
		collect(t.Elem(), found, seen)
	case reflect.Struct:
		if t.PkgPath() == messagesPackage && t.Name() != "" {
			found[t] = true
		}
		for i := range t.NumField() {
			if f := t.Field(i); f.IsExported() {
				collect(f.Type, found, seen)
			}
		}
	}
}
