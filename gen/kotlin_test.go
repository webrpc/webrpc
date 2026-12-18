package gen

import (
	"strings"
	"testing"
	"testing/fstest"

	"github.com/webrpc/webrpc/schema"
	"github.com/webrpc/webrpc/schema/ridl"
)

func TestKotlinErrorKindCollisions(t *testing.T) {
	for _, tc := range []struct {
		name, errors, want string
	}{
		{
			"acronym",
			`error 1001 InvalidHTTPRequest "invalid request" HTTP 400
error 1002 InvalidHttp_Request "invalid request" HTTP 400`,
			"error InvalidHTTPRequest and error InvalidHttp_Request both generate ErrorKind.INVALID_HTTP_REQUEST",
		},
		{
			"fallback",
			`error 1001 Unknown "unknown" HTTP 400`,
			"the generated fallback and error Unknown both generate ErrorKind.UNKNOWN",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fsys := fstest.MapFS{"schema.ridl": {Data: []byte("webrpc = v1\n" + tc.errors + "\n")}}
			s, err := ridl.NewParser(fsys, "/", "schema.ridl").Parse()
			if err != nil {
				t.Fatal(err)
			}
			_, err = Generate(s, "kotlin", &Config{TemplateOptions: map[string]any{"client": ""}})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected diagnostic containing %q, got %v", tc.want, err)
			}
		})
	}
}

func TestKotlinPropertyCollisions(t *testing.T) {
	for _, tc := range []struct {
		name, schema, want string
	}{
		{
			"struct fields",
			"struct Item\n  - HTTPStatus: uint32\n  - http_status: uint32\n",
			"field Item.HTTPStatus and field Item.http_status both generate the property httpStatus",
		},
		{
			"plural acronym",
			"struct Item\n  - userIDs: []uint64\n  - user_ids: []uint64\n",
			"field Item.userIDs and field Item.user_ids both generate the property userIds",
		},
		{
			"arguments",
			"service Items\n  - Get(APIKey: string, api_key: string)\n",
			"argument APIKey of Items.Get and argument api_key of Items.Get both generate the property apiKey",
		},
		{
			"outputs",
			"service Items\n  - Get() => (userID: uint64, user_id: uint64)\n",
			"output userID of Items.Get and output user_id of Items.Get both generate the property userId",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fsys := fstest.MapFS{"schema.ridl": {Data: []byte("webrpc = v1\nname = test\nversion = v1.0.0\nbasepath = /rpc\n\n" + tc.schema)}}
			s, err := ridl.NewParser(fsys, "/", "schema.ridl").Parse()
			if err != nil {
				t.Fatal(err)
			}
			_, err = Generate(s, "kotlin", &Config{TemplateOptions: map[string]any{"client": ""}})
			if err == nil || !strings.Contains(err.Error(), "kotlin generator error: "+tc.want) {
				t.Fatalf("expected diagnostic containing %q, got %v", tc.want, err)
			}
		})
	}
}

// A property is escaped when its generated name is a keyword, whatever the
// schema spelling: CLASs is "class" in camel case.
func TestKotlinKeywordProperties(t *testing.T) {
	schema := "webrpc = v1\nname = test\nversion = v1.0.0\nbasepath = /rpc\n\n" +
		"struct Item\n  - CLASs: string\n  - object: string\n  - Fun: string\n  - name: string\n\n" +
		"service Items\n  - Get(CLASs: string) => (Val: string)\n"
	fsys := fstest.MapFS{"schema.ridl": {Data: []byte(schema)}}
	s, err := ridl.NewParser(fsys, "/", "schema.ridl").Parse()
	if err != nil {
		t.Fatal(err)
	}
	out, err := Generate(s, "kotlin", &Config{TemplateOptions: map[string]any{"client": ""}})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"@SerialName(\"CLASs\")\n    val `class`: String,",
		"val `object`: String,",
		"@SerialName(\"Fun\")\n    val `fun`: String,",
		"val name: String,",
		"@SerialName(\"CLASs\")\n            val `class`: String,",
		"@SerialName(\"Val\")\n            val `val`: String,",
	} {
		if !strings.Contains(out.Code, want) {
			t.Errorf("generated Kotlin does not contain %q", want)
		}
	}
}

func generateKotlin(t *testing.T, schema string, opts map[string]any) (string, error) {
	t.Helper()
	fsys := fstest.MapFS{"schema.ridl": {Data: []byte("webrpc = v1\nname = test\nversion = v1.0.0\nbasepath = /rpc\n\n" + schema)}}
	s, err := ridl.NewParser(fsys, "/", "schema.ridl").Parse()
	if err != nil {
		t.Fatal(err)
	}
	out, err := Generate(s, "kotlin", &Config{TemplateOptions: opts})
	if err != nil {
		return "", err
	}
	return out.Code, nil
}

// A routed call binds a succinct field by its wire name, the json meta or else
// the field name, and leaves out a hidden field.
func TestKotlinClientRest(t *testing.T) {
	code, err := generateKotlin(t, `
struct Req
  - id: uint64
    + json = item_id
  - plain: string
    + go.tag.json = plain,omitempty
  - renamed?: string
    + json = other
  - hidden?: string
    + json = -
  - internal?: string
    + go.tag.json = -
  - tags: []string

struct Resp
  - ok: bool

service Items
  - Get(Req) => (Resp)
      + GET /items/{item_id}
  - Put(Req) => (Resp)
      + PUT /items/{item_id}
      + success 200|201
  - Drop(id: uint64)
      + DELETE /items/{id}
      + success 204
  - Reset()
      + POST /items/reset
  - Rpc(id: uint64)
`, map[string]any{"client": "", "okhttpTransport": ""})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		// Wire names bind the params, a hidden field is not one.
		"url.setPath(\"item_id\", request.id)\n            url.addQuery(\"plain\", request.plain)\n            url.addQuery(\"other\", request.renamed)\n            url.addQueryList(\"tags\", request.tags)\n            return url.build(\"/rpc/items/{item_id}\")",
		// A body route sends the path field in the body and nothing in the query.
		"url.setPath(\"item_id\", request.id)\n            return url.build(\"/rpc/items/{item_id}\")",
		"const val restVerb: String = \"DELETE\"",
		"const val restVerb: String = \"PUT\"",
		"val restSuccess: Set<Int> = setOf(200, 201)",
		"val restSuccess: Set<Int> = setOf(204)",
		"const val restEmptyResponse: Boolean = true",
		"fun restPath(json: Json = WebRpcJson): String {",
		"path = TestItemsApi.Get.restPath(request, json),\n            body = null,",
		"path = TestItemsApi.Put.restPath(request, json),\n            body = TestItemsApi.Put.encodeRequest(request, json),",
		// The declared success codes decide success, not the 2xx range.
		"if (response.statusCode !in successCodes) {",
		"suspend fun send(",
		"override suspend fun send(",
		"fun build(route: String): String {",
		// A method without a route keeps the default dispatch.
		"return executeWebRpc(\n            baseUrl = baseUrl,\n            urlPath = TestItemsApi.Rpc.urlPath,",
	} {
		if !strings.Contains(code, want) {
			t.Errorf("generated Kotlin does not contain %q", want)
		}
	}
	for _, unwanted := range []string{"url.addQuery(\"hidden\"", "url.addQuery(\"internal\"", "request.hidden"} {
		if strings.Contains(code, unwanted) {
			t.Errorf("generated Kotlin contains %q", unwanted)
		}
	}
}

// A schema without routes generates none of the REST code.
func TestKotlinClientNoRest(t *testing.T) {
	code, err := generateKotlin(t, "service Items\n  - Get(id: uint64) => (name: string)\n", map[string]any{"client": "", "okhttpTransport": ""})
	if err != nil {
		t.Fatal(err)
	}
	for _, unwanted := range []string{"executeWebRpcRest", "WebRpcRestUrl", "restPath", "restVerb", "suspend fun send(", "encodeToJsonElement"} {
		if strings.Contains(code, unwanted) {
			t.Errorf("generated Kotlin contains %q", unwanted)
		}
	}
}

// An argument with json = - is route-only, and the Request class leaves it out.
func TestKotlinClientRestRouteOnlyArgument(t *testing.T) {
	for _, tc := range []struct{ name, route, want string }{
		{"path", "/items/{secret}", "can't bind argument secret of Items.Get to a REST route param, it has 'json = -'"},
		{"query", "/items", "can't bind argument secret of Items.Get to a REST route param, it has 'json = -'"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, err := schema.ParseSchemaJSON([]byte(`{"webrpc": "v1", "name": "test", "version": "v1", "basepath": "/rpc", "services": [{"name": "Items", "methods": [{
				"name": "Get",
				"routes": [{"verb": "GET", "path": "` + tc.route + `"}],
				"inputs": [{"name": "name", "type": "string"}, {"name": "secret", "type": "string", "meta": [{"json": "-"}]}],
				"outputs": []
			}]}]}`))
			if err != nil {
				t.Fatal(err)
			}
			_, err = Generate(s, "kotlin", &Config{TemplateOptions: map[string]any{"client": ""}})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected diagnostic containing %q, got %v", tc.want, err)
			}
		})
	}
}

// An empty-response route may answer without a body: a named empty struct
// output decodes from its wire key.
func TestKotlinRestEmptyNamedOutput(t *testing.T) {
	code, err := generateKotlin(t, `
struct Empty

service Items
  - Reset(id: uint64) => (e: Empty)
      + POST /reset/{id}
      + success 200|205
  - Succ(Empty) => (Empty)
      + POST /succ
      + success 200|205
`, map[string]any{"client": "", "okhttpTransport": ""})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"const val restEmptyBody: String = \"{\\\"e\\\":{}}\"",
		"const val restEmptyBody: String = \"{}\"",
		"emptyBody = TestItemsApi.Reset.restEmptyBody,",
		"        emptyBody\n",
	} {
		if !strings.Contains(code, want) {
			t.Errorf("generated Kotlin does not contain %q", want)
		}
	}
}

// A Go-only field is nullable, and an optional empty output decodes from "{}".
func TestKotlinGoOnlyFieldAndOptionalEmptyOutput(t *testing.T) {
	code, err := generateKotlin(t, `
struct Empty

struct Box
  - id: uint64
  - secret: string
    + go.tag.json = -

service Items
  - Get(id: uint64) => (b: Box)
      + GET /box/{id}
  - Maybe(id: uint64) => (e?: Empty)
      + POST /maybe/{id}
      + success 200|205
`, map[string]any{"client": "", "okhttpTransport": ""})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(code, "val secret: String? = null,") {
		t.Error("Go-only field is not nullable")
	}
	if strings.Contains(code, "restEmptyBody: String = \"{\\\"e\\\":{}}\"") {
		t.Error("optional empty output synthesizes a value")
	}
}
