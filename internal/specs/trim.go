package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
)

// trim reduces an OpenAPI document to what the CLI needs: the listed
// operations, the components they reach, the security schemes, and no free
// text. Annotations are dropped by position, never by name alone: keys of a
// name map (schema properties, paths, response codes, headers, content types,
// components) are user-chosen and stay, and enum, const, default and required
// are data that is never read.
func trim(src []byte, name string, ops []string) ([]byte, error) {
	dec := json.NewDecoder(bytes.NewReader(src))
	dec.UseNumber()
	var doc any
	if err := dec.Decode(&doc); err != nil {
		return nil, fmt.Errorf("not JSON: %w", err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("not JSON: trailing data")
	}
	root, ok := doc.(map[string]any)
	if !ok {
		return nil, errors.New("not a JSON object")
	}
	if v, _ := root["openapi"].(string); !strings.HasPrefix(v, "3.") {
		return nil, errors.New("not an OpenAPI 3 document")
	}
	info, _ := root["info"].(map[string]any)
	version, _ := info["version"].(string)
	if version == "" {
		return nil, errors.New("no info.version")
	}

	t := &trimmer{root: root, done: map[string]bool{}, comps: map[string]map[string]any{}}
	paths, err := t.paths(root["paths"], ops)
	if err != nil {
		return nil, err
	}
	out := map[string]any{
		"openapi": root["openapi"],
		"info":    map[string]any{"title": name, "version": version},
		"paths":   paths,
	}
	if v, ok := root["jsonSchemaDialect"]; ok {
		out["jsonSchemaDialect"] = v
	}
	if v, ok := root["security"]; ok {
		out["security"] = v // requirements name schemes: data
	}
	comps, err := t.components()
	if err != nil {
		return nil, err
	}
	if len(comps) > 0 {
		out["components"] = comps
	}

	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(out); err != nil { // map keys are sorted
		return nil, err
	}
	return buf.Bytes(), nil
}

type trimmer struct {
	root  map[string]any
	queue []string                  // $refs still to follow
	done  map[string]bool           // $refs already seen
	comps map[string]map[string]any // trimmed components by section
}

// refSections are the component sections a $ref may point into.
var refSections = map[string]func(*trimmer, any) (any, error){
	"schemas":       (*trimmer).schema,
	"responses":     (*trimmer).response,
	"parameters":    (*trimmer).parameter,
	"headers":       (*trimmer).parameter,
	"requestBodies": (*trimmer).requestBody,
}

var methods = []string{"get", "put", "post", "delete", "options", "head", "patch", "trace"}

type walkFn func(any) (any, error)

func (t *trimmer) paths(v any, ops []string) (map[string]any, error) {
	m, ok := v.(map[string]any)
	if !ok {
		return nil, errors.New("no paths")
	}
	want := map[string]bool{}
	for _, o := range ops {
		want[o] = true
	}
	found := map[string]bool{}
	out := map[string]any{}
	for p, item := range m {
		if strings.HasPrefix(p, "x-") {
			continue
		}
		pi, ok := item.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("path %s is not an object", p)
		}
		kept := map[string]any{}
		for _, meth := range methods {
			op, ok := pi[meth].(map[string]any)
			if !ok {
				continue
			}
			id, _ := op["operationId"].(string)
			if !want[id] {
				continue
			}
			found[id] = true
			o, err := t.operation(op)
			if err != nil {
				return nil, fmt.Errorf("%s %s: %w", meth, p, err)
			}
			kept[meth] = o
		}
		if len(kept) == 0 {
			continue
		}
		if ps, ok := pi["parameters"]; ok {
			a, err := t.array(ps, t.parameter)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", p, err)
			}
			kept["parameters"] = a
		}
		out[p] = kept
	}
	var missing []string
	for _, o := range ops {
		if !found[o] {
			missing = append(missing, o)
		}
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		return nil, fmt.Errorf("operations not in the spec: %s", strings.Join(missing, ", "))
	}
	return out, nil
}

// components returns the components reached by $ref, and every security scheme.
func (t *trimmer) components() (map[string]any, error) {
	rc, _ := t.root["components"].(map[string]any)
	for len(t.queue) > 0 {
		ref := t.queue[0]
		t.queue = t.queue[1:]
		section, name, err := t.resolve(ref)
		if err != nil {
			return nil, err
		}
		v, err := refSections[section](t, rc[section].(map[string]any)[name])
		if err != nil {
			return nil, fmt.Errorf("%s: %w", ref, err)
		}
		if t.comps[section] == nil {
			t.comps[section] = map[string]any{}
		}
		t.comps[section][name] = v
	}
	out := map[string]any{}
	for s, m := range t.comps {
		out[s] = m
	}
	if ss, ok := rc["securitySchemes"].(map[string]any); ok && len(ss) > 0 {
		m, err := t.names(ss, t.securityScheme)
		if err != nil {
			return nil, err
		}
		out["securitySchemes"] = m
	}
	return out, nil
}

// securityScheme keeps an http or apiKey scheme. Other types (oauth2 flows,
// OpenID URLs) carry text and URLs that this trim does not walk, so they fail.
func (t *trimmer) securityScheme(v any) (any, error) {
	if m, ok := v.(map[string]any); ok {
		if typ, _ := m["type"].(string); typ != "http" && typ != "apiKey" {
			return nil, fmt.Errorf("unsupported security scheme type %q: want http or apiKey", typ)
		}
	}
	return t.object(v, map[string]bool{"bearerFormat": true}, nil)
}

// resolve checks that ref is #/components/<section>/<name> and exists.
func (t *trimmer) resolve(ref string) (section, name string, err error) {
	parts := strings.Split(ref, "/")
	if len(parts) != 4 || parts[0] != "#" || parts[1] != "components" {
		return "", "", fmt.Errorf("unsupported $ref %q: only #/components/<section>/<name>", ref)
	}
	section = parts[2]
	name = strings.NewReplacer("~1", "/", "~0", "~").Replace(parts[3])
	if _, ok := refSections[section]; !ok {
		return "", "", fmt.Errorf("unsupported $ref %q: section %q", ref, section)
	}
	rc, _ := t.root["components"].(map[string]any)
	sm, _ := rc[section].(map[string]any)
	if _, ok := sm[name]; !ok {
		return "", "", fmt.Errorf("dangling $ref %q", ref)
	}
	return section, name, nil
}

// annotation reports whether key is free text on a fixed-field object.
func annotation(key string) bool {
	switch key {
	case "description", "summary", "example", "examples", "externalDocs", "$comment":
		return true
	}
	return strings.HasPrefix(key, "x-")
}

// object copies a fixed-field object: annotations and the keys in drop go;
// $ref is recorded; walk handles the keys that hold further objects; every
// other value is data and is copied as it is.
func (t *trimmer) object(v any, drop map[string]bool, walk map[string]walkFn) (map[string]any, error) {
	m, ok := v.(map[string]any)
	if !ok {
		return nil, errors.New("not an object")
	}
	out := make(map[string]any, len(m))
	for k, val := range m {
		if k == "$ref" {
			if s, ok := val.(string); ok {
				t.note(s)
			}
		} else if annotation(k) || drop[k] {
			continue
		}
		if w := walk[k]; w != nil {
			r, err := w(val)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", k, err)
			}
			val = r
		}
		out[k] = val
	}
	return out, nil
}

func (t *trimmer) note(ref string) {
	if !t.done[ref] {
		t.done[ref] = true
		t.queue = append(t.queue, ref)
	}
}

// names walks a name map: keys stay, values go through f.
func (t *trimmer) names(v any, f walkFn) (any, error) {
	m, ok := v.(map[string]any)
	if !ok {
		return nil, errors.New("not an object")
	}
	out := make(map[string]any, len(m))
	for k, val := range m {
		r, err := f(val)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", k, err)
		}
		out[k] = r
	}
	return out, nil
}

func (t *trimmer) array(v any, f walkFn) (any, error) {
	a, ok := v.([]any)
	if !ok {
		return nil, errors.New("not an array")
	}
	out := make([]any, len(a))
	for i, val := range a {
		r, err := f(val)
		if err != nil {
			return nil, err
		}
		out[i] = r
	}
	return out, nil
}

func (t *trimmer) nameMap(f func(any) (any, error)) walkFn {
	return func(v any) (any, error) { return t.names(v, f) }
}

func (t *trimmer) arrayOf(f func(any) (any, error)) walkFn {
	return func(v any) (any, error) { return t.array(v, f) }
}

func (t *trimmer) operation(v any) (any, error) {
	return t.object(v, map[string]bool{"tags": true, "servers": true, "callbacks": true}, map[string]walkFn{
		"parameters":  t.arrayOf(t.parameter),
		"requestBody": t.requestBody,
		"responses": func(v any) (any, error) {
			m, ok := v.(map[string]any)
			if !ok {
				return nil, errors.New("not an object")
			}
			c := make(map[string]any, len(m))
			for k, r := range m {
				if !strings.HasPrefix(k, "x-") {
					c[k] = r
				}
			}
			return t.names(c, t.response)
		},
	})
}

// parameter walks a parameter or a header.
func (t *trimmer) parameter(v any) (any, error) {
	return t.object(v, nil, map[string]walkFn{
		"schema":  t.schema,
		"content": t.nameMap(t.mediaType),
	})
}

func (t *trimmer) response(v any) (any, error) {
	return t.object(v, map[string]bool{"links": true}, map[string]walkFn{
		"headers": t.nameMap(t.parameter),
		"content": t.nameMap(t.mediaType),
	})
}

func (t *trimmer) requestBody(v any) (any, error) {
	return t.object(v, nil, map[string]walkFn{"content": t.nameMap(t.mediaType)})
}

func (t *trimmer) mediaType(v any) (any, error) {
	return t.object(v, nil, map[string]walkFn{
		"schema": t.schema,
		"encoding": t.nameMap(func(v any) (any, error) {
			return t.object(v, nil, map[string]walkFn{"headers": t.nameMap(t.parameter)})
		}),
	})
}

// schema walks a JSON Schema, which may also be a boolean.
func (t *trimmer) schema(v any) (any, error) {
	if _, ok := v.(bool); ok {
		return v, nil
	}
	one := map[string]walkFn{}
	for _, k := range []string{"additionalProperties", "unevaluatedProperties", "unevaluatedItems", "additionalItems",
		"not", "if", "then", "else", "contains", "propertyNames", "contentSchema"} {
		one[k] = t.schema
	}
	for _, k := range []string{"properties", "patternProperties", "$defs", "definitions", "dependentSchemas"} {
		one[k] = t.nameMap(t.schema)
	}
	for _, k := range []string{"allOf", "anyOf", "oneOf", "prefixItems"} {
		one[k] = t.arrayOf(t.schema)
	}
	one["items"] = func(v any) (any, error) {
		if _, ok := v.([]any); ok {
			return t.array(v, t.schema)
		}
		return t.schema(v)
	}
	return t.object(v, map[string]bool{"title": true}, one)
}
