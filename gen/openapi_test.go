package gen

import (
	"strings"
	"testing"

	"github.com/webrpc/webrpc/schema"
	"go.yaml.in/yaml/v3"
)

const openapiRouteSchema = `
webrpc = v1

name = openapi-rest
version = v1.0.0
basepath = /api

struct Item
  - id: uint64
  - name: string

service Items
  - GetItem(id: uint64, tags?: []string, limit: int32) => (item: Item)
    + GET /items/{id}
    + GET /legacy/item/{id}

  - DeleteItem(id: uint64)
    + DELETE /items/{id}
    + success 204

  - CreateItem(item: Item, note?: string) => (item: Item)
    + POST /items
    + success 200|201

  - UpdateItem(id: uint64, name: string) => (item: Item)
    + PUT /items/{id}

  - Search(q: string) => (items: []Item)
    + QUERY /search

  - Plain(x: string) => (y: string)
`

func generateOpenAPIRoutes(t *testing.T) string {
	t.Helper()
	out, err := Generate(parseCSharpTestSchema(t, openapiRouteSchema), "openapi", &Config{TemplateOptions: map[string]interface{}{}})
	if err != nil {
		t.Fatal(err)
	}
	return out.Code
}

// pathItem returns the YAML block of one path item, up to the next path.
func pathItem(t *testing.T, code, path string) string {
	t.Helper()
	_, rest, ok := strings.Cut(code, "\n  "+path+":\n")
	if !ok {
		t.Fatalf("path %q not found", path)
	}
	for _, sep := range []string{"\n  /", "\n  #"} {
		if i := strings.Index(rest, sep); i >= 0 {
			rest = rest[:i]
		}
	}
	return rest
}

func TestOpenAPIRoutes(t *testing.T) {
	code := generateOpenAPIRoutes(t)

	t.Run("GET path and query params, merged path item", func(t *testing.T) {
		item := pathItem(t, code, "/api/items/{id}")
		for _, want := range []string{
			"    get:\n      operationId: Items-GetItem\n",
			"        - name: id\n          in: path\n          required: true\n",
			"        - name: tags\n          in: query\n          required: false\n",
			"            type: array\n            items:\n              type: string\n          style: form\n          explode: true\n",
			"        - name: limit\n          in: query\n          required: true\n",
			"    delete:\n      operationId: Items-DeleteItem\n",
			"    put:\n      operationId: Items-UpdateItem\n",
		} {
			if !strings.Contains(item, want) {
				t.Errorf("path item missing %q\n%s", want, item)
			}
		}
		if strings.Contains(item, "requestBody") && !strings.Contains(item, "    put:") {
			t.Error("GET/DELETE must not have a requestBody")
		}
		if n := strings.Count(code, "\n  /api/items/{id}:\n"); n != 1 {
			t.Errorf("path /api/items/{id} emitted %d times, want 1", n)
		}
	})

	t.Run("POST body and multiple success codes", func(t *testing.T) {
		item := pathItem(t, code, "/api/items")
		for _, want := range []string{
			"    post:\n      operationId: Items-CreateItem\n",
			"      requestBody:\n        content:\n          application/json:\n            schema:\n              type: object\n              required:\n                - item\n              properties:\n",
			"        '200':\n          description: OK\n",
			"        '201':\n          description: Created\n",
			"        '4XX':",
			"        '5XX':",
		} {
			if !strings.Contains(item, want) {
				t.Errorf("path item missing %q\n%s", want, item)
			}
		}
		if strings.Contains(item, "parameters:") {
			t.Error("POST without path params must not declare parameters")
		}
	})

	t.Run("PUT body leaves out path-bound fields", func(t *testing.T) {
		item := pathItem(t, code, "/api/items/{id}")
		_, put, _ := strings.Cut(item, "    put:")
		_, body, _ := strings.Cut(put, "requestBody:")
		body, _, _ = strings.Cut(body, "responses:")
		if !strings.Contains(body, "name:\n") || strings.Contains(body, "id:\n") {
			t.Errorf("PUT body should hold name but not id:\n%s", body)
		}
	})

	t.Run("204 has no content", func(t *testing.T) {
		item := pathItem(t, code, "/api/items/{id}")
		_, del, _ := strings.Cut(item, "    delete:")
		del, _, _ = strings.Cut(del, "    put:")
		if !strings.Contains(del, "        '204':\n          description: No Content\n        '4XX':") {
			t.Errorf("204 response should have no content:\n%s", del)
		}
	})

	t.Run("alias route gets a suffixed operationId", func(t *testing.T) {
		item := pathItem(t, code, "/api/legacy/item/{id}")
		if !strings.Contains(item, "operationId: Items-GetItem-Alias1\n") {
			t.Errorf("alias operationId missing:\n%s", item)
		}
	})

	t.Run("basepath is prefixed and routed method has no RPC path", func(t *testing.T) {
		for _, gone := range []string{"/api/Items/GetItem:", "/api/Items/CreateItem:"} {
			if strings.Contains(code, gone) {
				t.Errorf("routed method must not be emitted at its RPC path %s", gone)
			}
		}
		if !strings.Contains(code, "\n  /api/Items/Plain:\n    post:\n      operationId: Items-Plain\n") {
			t.Error("unrouted method keeps its RPC path")
		}
	})

	t.Run("QUERY is skipped with a comment", func(t *testing.T) {
		if strings.Contains(code, "\n  /api/search:") {
			t.Error("QUERY route must not become a path item")
		}
		if !strings.Contains(code, "# QUERY /api/search (Items-Search) is not representable in OpenAPI 3.0.") {
			t.Error("missing QUERY skip comment")
		}
	})
}

const openapiRouteEdgeSchema = `
webrpc = v1

name = openapi-edge
version = v1.0.0
basepath = /

struct Patch
  - id: uint64
  - fullName: string
    + json = full_name
  - secret?: string
    + json = -
  - note?: string

service Edge
  - Big(n: bigint, ns?: []bigint, ids?: []string)
    + GET /big/{n}

  - Update(Patch) => (Patch)
    + PATCH /edge/{id}

  - Gone(x: string) => ()
    + DELETE /gone
    + success 200|204
`

func generateOpenAPI(t *testing.T, ridl string) string {
	t.Helper()
	out, err := Generate(parseCSharpTestSchema(t, ridl), "openapi", &Config{TemplateOptions: map[string]interface{}{}})
	if err != nil {
		t.Fatal(err)
	}
	return out.Code
}

func TestOpenAPIRoutesEdges(t *testing.T) {
	code := generateOpenAPI(t, openapiRouteEdgeSchema)

	t.Run("bigint params are decimal strings", func(t *testing.T) {
		item := pathItem(t, code, "/big/{n}")
		for _, want := range []string{
			"        - name: n\n          in: path\n          required: true\n          schema:\n            type: string\n            pattern: '^-?[0-9]+$'\n",
			"            type: array\n            items:\n              type: string\n              pattern: '^-?[0-9]+$'\n",
		} {
			if !strings.Contains(item, want) {
				t.Errorf("missing %q\n%s", want, item)
			}
		}
	})

	t.Run("list query params are never required", func(t *testing.T) {
		item := pathItem(t, code, "/big/{n}")
		for _, name := range []string{"ns", "ids"} {
			if !strings.Contains(item, "        - name: "+name+"\n          in: query\n          required: false\n") {
				t.Errorf("list param %s must not be required\n%s", name, item)
			}
		}
		listRequired := generateOpenAPI(t, `
webrpc = v1
name = l
version = v1
basepath = /

service S
  - F(ids: []string)
    + GET /f
`)
		if !strings.Contains(listRequired, "- name: ids\n          in: query\n          required: false\n") {
			t.Errorf("required list param must still be optional on the wire\n%s", listRequired)
		}
	})

	t.Run("succinct body uses wire names, no hidden or path fields", func(t *testing.T) {
		item := pathItem(t, code, "/edge/{id}")
		_, body, _ := strings.Cut(item, "requestBody:")
		body, _, _ = strings.Cut(body, "responses:")
		for _, want := range []string{"full_name:\n", "note:\n"} {
			if !strings.Contains(body, want) {
				t.Errorf("body missing %q\n%s", want, body)
			}
		}
		for _, gone := range []string{"fullName", "secret", "id:", "$ref"} {
			if strings.Contains(body, gone) {
				t.Errorf("body must not contain %q\n%s", gone, body)
			}
		}
	})

	t.Run("empty response with 204 has no content on any code", func(t *testing.T) {
		item := pathItem(t, code, "/gone")
		if strings.Contains(item, "content:\n          application/json") || strings.Contains(item, "        '200':\n          description: OK\n          content:") {
			t.Errorf("200|204 empty route must have no success content\n%s", item)
		}
		if !strings.Contains(item, "        '200':\n          description: OK\n        '204':\n          description: No Content\n        '4XX':") {
			t.Errorf("unexpected responses\n%s", item)
		}
	})
}

func TestOpenAPIQueryOnlyPaths(t *testing.T) {
	code := generateOpenAPI(t, `
webrpc = v1
name = q
version = v1
basepath = /

service S
  - Search(q: string) => (r: string)
    + QUERY /search
`)
	if !strings.Contains(code, "\npaths: {}\n") {
		t.Errorf("QUERY-only schema must emit an empty paths mapping\n%s", code)
	}
	var doc struct {
		Paths map[string]interface{} `yaml:"paths"`
	}
	if err := yaml.Unmarshal([]byte(code), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Paths == nil || len(doc.Paths) != 0 {
		t.Errorf("paths must parse as an empty mapping, got %#v", doc.Paths)
	}
}

func TestOpenAPIRoutesDifferentParamNames(t *testing.T) {
	code := generateOpenAPI(t, `
webrpc = v1
name = p
version = v1
basepath = /

service S
  - Get(id: uint64) => (r: string)
    + GET /items/{id}

  - Put(itemId: uint64, name: string)
    + PUT /items/{itemId}
`)
	if n := strings.Count(code, "\n  /items/"); n != 1 {
		t.Fatalf("want one /items/ path key, got %d\n%s", n, code)
	}
	if !strings.Contains(code, "\n  /items/{id}:\n") {
		t.Fatalf("first route's path must be the key\n%s", code)
	}
	item := pathItem(t, code, "/items/{id}")
	_, put, _ := strings.Cut(item, "    put:")
	put, _, _ = strings.Cut(put, "responses:")
	if !strings.Contains(put, "        - name: id\n          in: path\n          required: true\n") || strings.Contains(put, "itemId:\n          in") {
		t.Errorf("PUT path param must use the key's name\n%s", put)
	}
	if strings.Contains(put, "- name: itemId") {
		t.Errorf("PUT must not declare itemId\n%s", put)
	}
	if !strings.Contains(put, "name:\n") {
		t.Errorf("PUT body keeps its real fields\n%s", put)
	}
}

const openapiRouteBodySchema = `
webrpc = v1
name = b
version = v1
basepath = /

enum Color: string
  - red
  - blue

struct Q
  - c: Color
  - cs?: []Color
  - s: string
  - goOnly: string
    + go.tag.json = -
  - gone?: string
    + json = -
  - renamed: string
    + json = ren

service S
  - A(c: Color, cs?: []Color)
    + GET /a/{c}

  - C(Q) => (Q)
    + POST /c

  - D(a: string, b?: string, skip: string, rn: string)
    + POST /d
`

// openapiPath parses the generated document and returns one path item.
func openapiPath(t *testing.T, code, path string) map[string]any {
	t.Helper()
	var doc struct {
		Paths map[string]map[string]any `yaml:"paths"`
	}
	if err := yaml.Unmarshal([]byte(code), &doc); err != nil {
		t.Fatalf("output is not valid YAML: %v\n%s", err, code)
	}
	item, ok := doc.Paths[path]
	if !ok {
		t.Fatalf("path %q not found, have %v", path, doc.Paths)
	}
	return item
}

func yamlGet(t *testing.T, v any, keys ...string) any {
	t.Helper()
	for _, k := range keys {
		m, ok := v.(map[string]any)
		if !ok {
			t.Fatalf("want a mapping before %q, got %#v", k, v)
		}
		if v, ok = m[k]; !ok {
			t.Fatalf("key %q missing", k)
		}
	}
	return v
}

func TestOpenAPIRouteBodiesAndEnums(t *testing.T) {
	code := generateOpenAPI(t, openapiRouteBodySchema)
	ref := "#/components/schemas/Color"

	t.Run("enum path and query params reference the enum schema", func(t *testing.T) {
		get := openapiPath(t, code, "/a/{c}")["get"]
		params := yamlGet(t, get, "parameters").([]any)
		if got := yamlGet(t, params[0], "schema", "$ref"); got != ref {
			t.Errorf("path param: got %v", got)
		}
		if got := yamlGet(t, params[1], "schema", "items", "$ref"); got != ref {
			t.Errorf("list query param items: got %v", got)
		}
	})

	t.Run("succinct body: wire names, required, go-only hidden field kept", func(t *testing.T) {
		post := openapiPath(t, code, "/c")["post"]
		sch := yamlGet(t, post, "requestBody", "content", "application/json", "schema")
		props := yamlGet(t, sch, "properties").(map[string]any)
		for _, want := range []string{"c", "cs", "s", "goOnly", "ren"} {
			if _, ok := props[want]; !ok {
				t.Errorf("body missing %q, have %v", want, props)
			}
		}
		for _, gone := range []string{"gone", "-", "renamed"} {
			if _, ok := props[gone]; ok {
				t.Errorf("body must not contain %q", gone)
			}
		}
		req := yamlGet(t, sch, "required").([]any)
		want := []any{"c", "s", "goOnly", "ren"}
		if len(req) != len(want) {
			t.Fatalf("required: got %v want %v", req, want)
		}
		for i := range want {
			if req[i] != want[i] {
				t.Errorf("required: got %v want %v", req, want)
			}
		}
	})

	t.Run("non-succinct body without path params is the filtered inline object", func(t *testing.T) {
		s := parseCSharpTestSchema(t, openapiRouteBodySchema)
		for _, in := range s.Services[0].Methods[2].Inputs {
			switch in.Name {
			case "skip":
				in.Meta = []schema.TypeFieldMeta{{"json": "-"}}
			case "rn":
				in.Meta = []schema.TypeFieldMeta{{"json": "renamed"}}
			}
		}
		out, err := Generate(s, "openapi", &Config{TemplateOptions: map[string]interface{}{}})
		if err != nil {
			t.Fatal(err)
		}
		post := openapiPath(t, out.Code, "/d")["post"]
		sch := yamlGet(t, post, "requestBody", "content", "application/json", "schema")
		if _, ok := sch.(map[string]any)["$ref"]; ok {
			t.Fatalf("body must be inline, got $ref")
		}
		props := yamlGet(t, sch, "properties").(map[string]any)
		for _, want := range []string{"a", "b", "renamed"} {
			if _, ok := props[want]; !ok {
				t.Errorf("body missing %q, have %v", want, props)
			}
		}
		for _, gone := range []string{"skip", "rn"} {
			if _, ok := props[gone]; ok {
				t.Errorf("body must not contain %q", gone)
			}
		}
		req := yamlGet(t, sch, "required").([]any)
		if len(req) != 2 || req[0] != "a" || req[1] != "renamed" {
			t.Errorf("required: got %v", req)
		}
	})
}

func TestOpenAPIRoutesStructure(t *testing.T) {
	code := generateOpenAPIRoutes(t)
	var doc struct {
		Paths map[string]map[string]any `yaml:"paths"`
	}
	if err := yaml.Unmarshal([]byte(code), &doc); err != nil {
		t.Fatal(err)
	}
	for path, verbs := range map[string][]string{
		"/api/items/{id}":       {"get", "delete", "put"},
		"/api/legacy/item/{id}": {"get"},
		"/api/items":            {"post"},
	} {
		item, ok := doc.Paths[path]
		if !ok {
			t.Errorf("path %q missing", path)
			continue
		}
		for _, v := range verbs {
			if _, ok := item[v]; !ok {
				t.Errorf("%s: verb %q missing, have %v", path, v, item)
			}
		}
	}
	if _, ok := doc.Paths["/api/search"]["query"]; ok {
		t.Error("QUERY must not be a verb")
	}
}
