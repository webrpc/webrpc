package gen

import (
	"strings"
	"testing"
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
			"      requestBody:\n        content:\n          application/json:\n            schema:\n              $ref: '#/components/schemas/Items_CreateItem_Request'\n",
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
