package main

import (
	"encoding/json"
	"strings"
	"testing"
)

const fixture = `{
  "openapi": "3.1.0",
  "info": {"title": "Secret Title", "description": "d", "version": "2.3.4"},
  "servers": [{"url": "https://internal.example"}],
  "tags": [{"name": "t"}],
  "x-internal": 1,
  "security": [{"bearerAuth": []}],
  "paths": {
    "/a/{id}": {
      "summary": "s",
      "x-ext": true,
      "parameters": [{"$ref": "#/components/parameters/ID"}],
      "get": {
        "operationId": "getA", "summary": "s", "description": "d", "tags": ["t"], "externalDocs": {"url": "u"},
        "x-ext": 1, "$comment": "c", "servers": [{"url": "u"}],
        "security": [{"bearerAuth": []}],
        "parameters": [{"name": "q", "in": "query", "description": "d", "example": "e", "schema": {"type": "string", "description": "d"}}],
        "responses": {
          "200": {"description": "ok", "headers": {"X-Rate": {"description": "d", "schema": {"type": "integer"}}, "Cache-Control": {"$ref": "#/components/headers/NoStore"}},
                  "content": {"application/json": {"example": {"a": 1}, "examples": {"e": {}}, "schema": {"$ref": "#/components/schemas/A"}}},
                  "links": {"l": {"operationId": "getA"}}},
          "x-ext": {"description": "x"},
          "default": {"$ref": "#/components/responses/Err"}
        }
      },
      "post": {"operationId": "createA", "requestBody": {"description": "d", "required": true, "content": {"application/json": {"schema": {"$ref": "#/components/schemas/B"}}}}, "responses": {}},
      "delete": {"operationId": "dropped", "responses": {"200": {"$ref": "#/components/responses/OnlyDropped"}}}
    },
    "/b": {"parameters": [{"$ref": "#/components/parameters/OnlyB"}], "get": {"operationId": "other", "responses": {}}}
  },
  "components": {
    "schemas": {
      "A": {
        "type": "object", "description": "d", "title": "A", "example": {}, "examples": [1], "x-y": 1, "$comment": "c", "externalDocs": {"url": "u"}, "summary": "s", "maxLength": 12345678901234567890,
        "required": ["description", "summary"],
        "properties": {
          "description": {"type": "string", "description": "a property named description"},
          "title": {"type": "string", "title": "T"},
          "summary": {"type": "string", "description": "d"},
          "tags": {"type": "array", "items": {"type": "string", "enum": ["description", "summary"]}},
          "headers": {"type": "object", "additionalProperties": {"type": "string", "description": "d"}},
          "properties": {"type": "object", "properties": {"enum": {"type": "string", "enum": [{"$ref": "#/components/schemas/Unused"}], "default": {"$ref": "#/components/schemas/Unused"}, "const": {"description": "data"}}}},
          "x-key": {"type": "string"},
          "$defs": {"type": "string"},
          "next": {"$ref": "#/components/schemas/A"},
          "c": {"anyOf": [{"$ref": "#/components/schemas/C"}, {"type": "null"}]},
          "html": {"type": "string", "pattern": "<a>&b</a>"}
        }
      },
      "B": {"allOf": [{"$ref": "#/components/schemas/C"}, {"properties": {"n": {"type": ["integer", "null"], "description": "d"}}}]},
      "C": {"type": "object", "properties": {"b": {"$ref": "#/components/schemas/B"}}},
      "Unused": {"type": "string"}
    },
    "responses": {
      "Err": {"description": "e", "content": {"application/json": {"schema": {"$ref": "#/components/schemas/C"}}}},
      "OnlyDropped": {"description": "x"}
    },
    "parameters": {
      "ID": {"name": "id", "in": "path", "required": true, "description": "d", "schema": {"type": "string", "format": "uuid"}},
      "OnlyB": {"name": "b", "in": "query"}
    },
    "headers": {"NoStore": {"description": "d", "schema": {"type": "string"}}},
    "examples": {"E": {"value": 1}},
    "securitySchemes": {"bearerAuth": {"type": "http", "scheme": "bearer", "bearerFormat": "JWT", "description": "d"}}
  }
}`

var fixtureOps = []string{"getA", "createA"}

func decode(t *testing.T, b []byte) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

// at follows keys through nested objects; it returns nil when one is missing.
func at(v any, keys ...string) any {
	for _, k := range keys {
		m, ok := v.(map[string]any)
		if !ok {
			return nil
		}
		v = m[k]
	}
	return v
}

func TestTrim(t *testing.T) {
	b, err := trim([]byte(fixture), "svc", fixtureOps)
	if err != nil {
		t.Fatal(err)
	}
	out := decode(t, b)
	s := string(b)

	if got := at(out, "info"); !equalJSON(got, map[string]any{"title": "svc", "version": "2.3.4"}) {
		t.Errorf("info = %v", got)
	}
	for _, k := range []string{"servers", "tags", "x-internal"} {
		if _, ok := out[k]; ok {
			t.Errorf("%s kept", k)
		}
	}
	if at(out, "security") == nil {
		t.Error("security dropped")
	}
	if !strings.HasSuffix(s, "}\n") || strings.Contains(s, "\t") || !strings.Contains(s, "\n  \"components\"") {
		t.Error("want 2-space indent and a final newline")
	}
	if !strings.Contains(s, `"pattern": "<a>&b</a>"`) {
		t.Error("HTML was escaped")
	}
	if !strings.Contains(s, "12345678901234567890") {
		t.Error("number not kept exact")
	}

	// Operations and path items.
	paths := at(out, "paths").(map[string]any)
	if len(paths) != 1 || paths["/a/{id}"] == nil {
		t.Fatalf("paths = %v", paths)
	}
	item := paths["/a/{id}"].(map[string]any)
	for k := range item {
		if k != "get" && k != "post" && k != "parameters" {
			t.Errorf("path item key %s kept", k)
		}
	}
	get := item["get"].(map[string]any)
	for _, k := range []string{"summary", "description", "tags", "externalDocs", "x-ext", "$comment", "servers"} {
		if _, ok := get[k]; ok {
			t.Errorf("operation key %s kept", k)
		}
	}
	if get["operationId"] != "getA" || get["security"] == nil {
		t.Errorf("operation = %v", get)
	}
	resp := at(get, "responses").(map[string]any)
	if _, ok := resp["x-ext"]; ok || resp["200"] == nil || resp["default"] == nil {
		t.Errorf("responses = %v", resp)
	}
	r200 := resp["200"].(map[string]any)
	if r200["description"] != nil || r200["links"] != nil {
		t.Errorf("response = %v", r200)
	}
	if at(r200, "headers", "X-Rate", "schema") == nil || at(r200, "headers", "X-Rate", "description") != nil || at(r200, "headers", "Cache-Control", "$ref") == nil {
		t.Errorf("headers = %v", r200["headers"])
	}
	if mt := at(r200, "content", "application/json").(map[string]any); mt["example"] != nil || mt["examples"] != nil || mt["schema"] == nil {
		t.Errorf("media type = %v", mt)
	}

	// Components: reachable ones stay, transitively and circularly.
	for _, c := range []string{"schemas/A", "schemas/B", "schemas/C", "responses/Err", "parameters/ID", "headers/NoStore", "securitySchemes/bearerAuth"} {
		p := strings.Split(c, "/")
		if at(out, append([]string{"components"}, p...)...) == nil {
			t.Errorf("component %s dropped", c)
		}
	}
	for _, c := range []string{"schemas/Unused", "responses/OnlyDropped", "parameters/OnlyB", "examples"} {
		p := strings.Split(c, "/")
		if at(out, append([]string{"components"}, p...)...) != nil {
			t.Errorf("component %s kept", c)
		}
	}
	if at(out, "components", "securitySchemes", "bearerAuth", "description") != nil {
		t.Error("security scheme description kept")
	}
	if at(out, "components", "securitySchemes", "bearerAuth", "bearerFormat") != nil {
		t.Error("bearerFormat kept")
	}
	if at(out, "components", "schemas", "A", "properties", "title", "title") != nil {
		t.Error("title inside a property kept")
	}

	// Schema annotations go; properties with the same names stay.
	a := at(out, "components", "schemas", "A").(map[string]any)
	for _, k := range []string{"description", "example", "examples", "x-y", "$comment", "externalDocs", "summary"} {
		if _, ok := a[k]; ok {
			t.Errorf("schema key %s kept", k)
		}
	}
	if a["title"] != nil || props0(a)["title"] == nil || !equalJSON(a["required"], []any{"description", "summary"}) {
		t.Errorf("schema = %v", a)
	}
	props := a["properties"].(map[string]any)
	for _, k := range []string{"description", "summary", "tags", "headers", "properties", "title", "x-key", "$defs", "next", "c", "html"} {
		if props[k] == nil {
			t.Errorf("property %s dropped", k)
		}
	}
	if at(props, "description", "description") != nil || at(props, "headers", "additionalProperties", "description") != nil {
		t.Error("annotation inside a property kept")
	}
	if !equalJSON(at(props, "tags", "items", "enum"), []any{"description", "summary"}) {
		t.Error("enum changed")
	}
	inner := at(props, "properties", "properties", "enum").(map[string]any)
	if inner["enum"] == nil || inner["default"] == nil || at(inner, "const", "description") != "data" {
		t.Errorf("data values touched: %v", inner)
	}
	if !equalJSON(at(out, "components", "schemas", "B", "allOf").([]any)[1].(map[string]any)["properties"].(map[string]any)["n"], map[string]any{"type": []any{"integer", "null"}}) {
		t.Error("allOf member")
	}
}

func props0(m map[string]any) map[string]any { p, _ := m["properties"].(map[string]any); return p }

func equalJSON(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

func TestTrimIdempotent(t *testing.T) {
	once, err := trim([]byte(fixture), "svc", fixtureOps)
	if err != nil {
		t.Fatal(err)
	}
	twice, err := trim(once, "svc", fixtureOps)
	if err != nil {
		t.Fatal(err)
	}
	if string(once) != string(twice) {
		t.Error("trimming twice differs from trimming once")
	}
}

func TestTrimErrors(t *testing.T) {
	tests := []struct {
		name, src string
		ops       []string
		want      string
	}{
		{"missing operation", fixture, []string{"getA", "nope", "alsoNope"}, "operations not in the spec: alsoNope, nope"},
		{"external ref", strings.Replace(fixture, `"#/components/schemas/B"`, `"other.json#/B"`, 1), fixtureOps, "unsupported $ref"},
		{"url ref", strings.Replace(fixture, `"#/components/schemas/B"`, `"https://example.com/b.json"`, 1), fixtureOps, "unsupported $ref"},
		{"deep ref", strings.Replace(fixture, `"#/components/schemas/B"`, `"#/components/schemas/B/allOf/0"`, 1), fixtureOps, "unsupported $ref"},
		{"dangling ref", strings.Replace(fixture, `"#/components/schemas/B"`, `"#/components/schemas/Gone"`, 1), fixtureOps, "dangling $ref"},
		{"dangling in component", strings.Replace(fixture, `"#/components/schemas/C"}, {"type": "null"`, `"#/components/schemas/Gone"}, {"type": "null"`, 1), fixtureOps, "dangling $ref"},
		{"oauth2 scheme", strings.Replace(fixture, `{"type": "http", "scheme": "bearer"`, `{"type": "oauth2", "flows": {}, "scheme": "bearer"`, 1), fixtureOps, "unsupported security scheme type \"oauth2\""},
		{"scheme without type", strings.Replace(fixture, `{"type": "http", "scheme": "bearer"`, `{"scheme": "bearer"`, 1), fixtureOps, "unsupported security scheme type"},
		{"not JSON", `{`, fixtureOps, "not JSON"},
		{"trailing data", `{} {}`, fixtureOps, "trailing data"},
		{"not OpenAPI", `{"info": {}}`, fixtureOps, "not an OpenAPI 3 document"},
		{"no version", `{"openapi": "3.1.0", "info": {}, "paths": {}}`, nil, "no info.version"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := trim([]byte(tt.src), "svc", tt.ops)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("err = %v, want %q", err, tt.want)
			}
		})
	}
}
