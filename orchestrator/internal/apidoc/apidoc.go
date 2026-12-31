// Package apidoc erzeugt aus Go-Typen eine OpenAPI-3.0-Beschreibung der stabilen Routen (Kapitel 154)
// und erkennt unverträgliche Änderungen an ihr.
package apidoc

import (
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Op: eine beschriebene Route. Request/Response sind Nullwerte der Go-Typen, die der Handler liest bzw. schreibt.
type Op struct {
	Method, Path, ID, Summary string
	Request, Response         any
	Anonymous                 bool
	ContentType               string // Antwort, leer = application/json
	// Query: Parameter der Anfrage-URL. Right: nötiges Rollenrecht (leer = Anmeldung genügt). ServiceScope: Freigabe eines
	// Dienstzugangs (leer = für Dienstzugänge gesperrt). Errors: zusätzliche Fehlercodes mit Bedeutung.
	Query        []Param
	Right        string
	ServiceScope string
	Errors       map[int]string
	// Preview: ohne Stabilitätszusage.
	Preview bool
}

// Param ist ein Query-Parameter.
type Param struct{ Name, Type, Description string }

type builder struct{ schemas map[string]any }

var (
	timeType    = reflect.TypeOf(time.Time{})
	rawType     = reflect.TypeOf(json.RawMessage{})
	marshalType = reflect.TypeOf((*json.Marshaler)(nil)).Elem()
)

func (b *builder) schema(t reflect.Type) map[string]any {
	switch {
	case t == timeType:
		return map[string]any{"type": "string", "format": "date-time"}
	case t == rawType || t.Kind() == reflect.Interface || t.Implements(marshalType):
		return map[string]any{} // beliebiges JSON
	}
	switch t.Kind() {
	case reflect.Pointer:
		return b.schema(t.Elem())
	case reflect.String:
		return map[string]any{"type": "string"}
	case reflect.Bool:
		return map[string]any{"type": "boolean"}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return map[string]any{"type": "integer"}
	case reflect.Float32, reflect.Float64:
		return map[string]any{"type": "number"}
	case reflect.Slice, reflect.Array:
		if t.Elem().Kind() == reflect.Uint8 {
			return map[string]any{"type": "string", "format": "byte"}
		}
		return map[string]any{"type": "array", "items": b.schema(t.Elem())}
	case reflect.Map:
		return map[string]any{"type": "object", "additionalProperties": b.schema(t.Elem())}
	case reflect.Struct:
		if t.Name() == "" {
			return b.object(t)
		}
		name := t.String() // paket.Typ
		if _, ok := b.schemas[name]; !ok {
			b.schemas[name] = nil // Platzhalter gegen Rekursion
			b.schemas[name] = b.object(t)
		}
		return map[string]any{"$ref": "#/components/schemas/" + name}
	}
	return map[string]any{}
}

func (b *builder) object(t reflect.Type) map[string]any {
	props := map[string]any{}
	required := b.fields(t, props)
	out := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		out["required"] = required
	}
	return out
}

// fields füllt props und nennt die Pflichtfelder (Struct-Tag `api:"required"`).
func (b *builder) fields(t reflect.Type, props map[string]any) (required []any) {
	for i := range t.NumField() {
		f := t.Field(i)
		tag, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		if tag == "-" {
			continue
		}
		if f.Anonymous && tag == "" {
			e := f.Type
			if e.Kind() == reflect.Pointer {
				e = e.Elem()
			}
			if e.Kind() == reflect.Struct {
				required = append(required, b.fields(e, props)...)
				continue
			}
		}
		if !f.IsExported() {
			continue
		}
		if tag == "" {
			tag = f.Name
		}
		props[tag] = b.schema(f.Type)
		if f.Tag.Get("api") == "required" {
			required = append(required, tag)
		}
	}
	return required
}

// Document baut die Beschreibung.
func Document(title, version string, ops []Op) ([]byte, error) {
	b := &builder{schemas: map[string]any{}}
	paths := map[string]map[string]any{}
	content := func(ct string, v any) map[string]any {
		s := map[string]any{"type": "string"}
		if v != nil {
			s = b.schema(reflect.TypeOf(v))
		}
		return map[string]any{ct: map[string]any{"schema": s}}
	}
	for _, o := range ops {
		ct := o.ContentType
		if ct == "" {
			ct = "application/json"
		}
		responses := map[string]any{"200": map[string]any{"description": "OK", "content": content(ct, o.Response)}}
		for code, text := range errorResponses(o) {
			responses[strconv.Itoa(code)] = map[string]any{"description": text}
		}
		op := map[string]any{"operationId": o.ID, "summary": o.Summary, "responses": responses}
		if o.Right != "" {
			op["x-required-right"] = o.Right
		}
		if o.ServiceScope != "" {
			op["x-service-scope"] = o.ServiceScope
		}
		if o.Preview {
			op["x-stability"] = "preview"
		}
		if o.Request != nil {
			op["requestBody"] = map[string]any{"content": content("application/json", o.Request)}
		}
		if o.Anonymous {
			op["security"] = []any{}
		}
		var params []any
		for _, seg := range strings.Split(o.Path, "/") {
			if strings.HasPrefix(seg, "{") {
				params = append(params, map[string]any{"name": strings.Trim(seg, "{}"), "in": "path", "required": true, "schema": map[string]any{"type": "string"}})
			}
		}
		for _, q := range o.Query {
			params = append(params, map[string]any{"name": q.Name, "in": "query", "description": q.Description, "schema": map[string]any{"type": q.Type}})
		}
		if params != nil {
			op["parameters"] = params
		}
		if paths[o.Path] == nil {
			paths[o.Path] = map[string]any{}
		}
		m := strings.ToLower(o.Method)
		if paths[o.Path][m] != nil {
			return nil, fmt.Errorf("apidoc: %s %s doppelt", o.Method, o.Path)
		}
		paths[o.Path][m] = op
	}
	out, err := json.MarshalIndent(map[string]any{
		"openapi":  "3.0.3",
		"info":     map[string]any{"title": title, "version": version},
		"paths":    paths,
		"security": []any{map[string]any{"bearer": []any{}}},
		"components": map[string]any{"schemas": b.schemas,
			"securitySchemes": map[string]any{"bearer": map[string]any{"type": "http", "scheme": "bearer"}}},
	}, "", " ")
	return append(out, '\n'), err
}

// errorResponses leitet die üblichen Fehler aus der Route ab und ergänzt die eigenen.
func errorResponses(o Op) map[int]string {
	out := map[int]string{}
	if o.Request != nil {
		out[400] = "Body unlesbar oder ungültig"
	}
	if !o.Anonymous {
		out[401] = "Keine oder ungültige Anmeldung"
	}
	if o.Right != "" || o.ServiceScope != "" {
		out[403] = "Recht, Freigabe oder Kanal fehlt"
	}
	if strings.Contains(o.Path, "{") {
		out[404] = "Objekt unbekannt"
	}
	maps.Copy(out, o.Errors)
	return out
}

// Breaking nennt, was in neu gegenüber alt fehlt oder seinen Typ geändert hat. Ergänzungen sind erlaubt.
func Breaking(old, neu []byte) ([]string, error) {
	var a, b any
	if err := json.Unmarshal(old, &a); err != nil {
		return nil, fmt.Errorf("apidoc: alte Beschreibung: %w", err)
	}
	if err := json.Unmarshal(neu, &b); err != nil {
		return nil, fmt.Errorf("apidoc: neue Beschreibung: %w", err)
	}
	var out []string
	var walk func(path string, a, b any)
	walk = func(path string, a, b any) {
		switch x := a.(type) {
		case map[string]any:
			y, ok := b.(map[string]any)
			if !ok {
				out = append(out, path+" geändert")
				return
			}
			// Ein bisher beliebiges Schema darf nicht nachträglich eingeengt werden und umgekehrt.
			if len(x) == 0 && len(y) != 0 {
				out = append(out, path+" geändert")
				return
			}
			keys := make([]string, 0, len(x))
			for k := range x {
				keys = append(keys, k)
			}
			slices.Sort(keys)
			for _, k := range keys {
				if k == "summary" || k == "description" || (k == "version" && path == "/info") {
					continue
				}
				if v, ok := y[k]; !ok {
					out = append(out, path+"/"+k+" entfernt")
				} else {
					walk(path+"/"+k, x[k], v)
				}
			}
		default:
			if !reflect.DeepEqual(a, b) {
				out = append(out, path+" geändert")
			}
		}
	}
	walk("", a, b)
	return out, nil
}

// Schema beschreibt einen einzelnen Go-Typ als JSON-Schema; verschachtelte Typen stehen unter components.
func Schema(v any) (schema map[string]any, components map[string]any) {
	b := &builder{schemas: map[string]any{}}
	return b.schema(reflect.TypeOf(v)), b.schemas
}
