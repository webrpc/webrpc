package gen

import (
	"strings"
	"testing"
	"testing/fstest"

	"github.com/webrpc/webrpc/schema/ridl"
)

func TestSwiftNameCollisions(t *testing.T) {
	for _, tc := range []struct {
		name, schema, want string
	}{
		{
			"struct fields",
			"struct Item\n  - USDTBalance: string\n  - usdt_balance: string\n",
			"field Item.USDTBalance and field Item.usdt_balance both generate the Swift name usdtBalance",
		},
		{
			"plural acronym",
			"struct Item\n  - myNFTs: []string\n  - my_nfts: []string\n",
			"field Item.myNFTs and field Item.my_nfts both generate the Swift name myNfts",
		},
		{
			"enum members",
			"enum Kind: uint32\n  - USDTBalance\n  - USDT_BALANCE\n",
			"enum member Kind.USDTBalance and enum member Kind.USDT_BALANCE both generate the Swift name usdtBalance",
		},
		{
			"errors",
			"error 1001 TooManyNFTs \"too many\" HTTP 400\nerror 1002 TooMany_NFTs \"too many\" HTTP 400\n",
			"error TooManyNFTs and error TooMany_NFTs both generate the Swift name tooManyNfts",
		},
		{
			"error and fallback",
			"error 1001 Unknown \"unknown\" HTTP 400\n",
			"the generated fallback and error Unknown both generate the Swift name unknown",
		},
		{
			"methods without arguments",
			"service Items\n  - GetUSDTBalance()\n  - Get_USDT_Balance()\n",
			"methods Items.GetUSDTBalance and Items.Get_USDT_Balance both generate the Swift method getUsdtBalance()",
		},
		{
			"methods with one request type",
			"struct Req\n  - id: uint64\n\nstruct Resp\n  - id: uint64\n\nservice Items\n  - GetUSDTBalance(Req) => (Resp)\n  - Get_USDT_Balance(Req) => (Resp)\n",
			"methods Items.GetUSDTBalance and Items.Get_USDT_Balance both generate the Swift method getUsdtBalance(_ request:Req)",
		},
		{
			"arguments",
			"service Items\n  - Get(USDTBalance: string, usdt_balance: string)\n",
			"argument USDTBalance of Items.Get and argument usdt_balance of Items.Get both generate the Swift name usdtBalance",
		},
		{
			"outputs",
			"service Items\n  - Get() => (userID: uint64, user_id: uint64)\n",
			"output userID of Items.Get and output user_id of Items.Get both generate the Swift name userId",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fsys := fstest.MapFS{"schema.ridl": {Data: []byte("webrpc = v1\nname = test\nversion = v1.0.0\nbasepath = /rpc\n\n" + tc.schema)}}
			s, err := ridl.NewParser(fsys, "/", "schema.ridl").Parse()
			if err != nil {
				t.Fatal(err)
			}
			_, err = Generate(s, "swift", &Config{TemplateOptions: map[string]any{"client": ""}})
			if err == nil || !strings.Contains(err.Error(), "swift generator error: "+tc.want) {
				t.Fatalf("expected diagnostic containing %q, got %v", tc.want, err)
			}
		})
	}
}

// A name is escaped when its generated form is a keyword, whatever the schema
// spelling: THROWs is "throws" in camel case.
func TestSwiftKeywordNames(t *testing.T) {
	schema := "webrpc = v1\nname = test\nversion = v1.0.0\nbasepath = /rpc\n\n" +
		"enum Kind: uint32\n  - THROWs\n  - DEFAULT\n  - plain\n\n" +
		"struct Item\n  - CLASs: string\n  - name: string\n\n" +
		"error 1001 THROWs \"throws\" HTTP 400\n\n" +
		"service Items\n  - THROWs(CLASs: string) => (In: string)\n  - Default()\n"
	fsys := fstest.MapFS{"schema.ridl": {Data: []byte(schema)}}
	s, err := ridl.NewParser(fsys, "/", "schema.ridl").Parse()
	if err != nil {
		t.Fatal(err)
	}
	out, err := Generate(s, "swift", &Config{TemplateOptions: map[string]any{"client": ""}})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		// Enum cases.
		"    case `throws`\n    case `default`\n    case plain\n",
		"        case .`throws`:\n            return \"THROWs\"",
		"            self = .`default`",
		// Properties and their coding keys.
		"    public let `class`: String\n    public let name: String\n",
		"        self.`class` = `class`",
		"        case `class` = \"CLASs\"",
		"            public let `in`: String",
		// Error cases.
		"    case `throws`\n    case unknown\n",
		"        case .`throws`:\n            return 1001",
		"            return .`throws`",
		// Methods.
		"    public func `throws`(",
		"    public func `default`(",
	} {
		if !strings.Contains(out.Code, want) {
			t.Errorf("generated Swift does not contain %q", want)
		}
	}
}

// Two methods with one Swift name are overloads when their parameters differ.
func TestSwiftMethodOverloads(t *testing.T) {
	schema := "webrpc = v1\nname = test\nversion = v1.0.0\nbasepath = /rpc\n\n" +
		"service Items\n  - GetHTTP(id: string)\n  - Get_Http(name: uint32)\n"
	fsys := fstest.MapFS{"schema.ridl": {Data: []byte(schema)}}
	s, err := ridl.NewParser(fsys, "/", "schema.ridl").Parse()
	if err != nil {
		t.Fatal(err)
	}
	out, err := Generate(s, "swift", &Config{TemplateOptions: map[string]any{"client": ""}})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"    public func getHttp(_ request:TestItemsAPI.GetHTTP.Request) async throws {",
		"    public func getHttp(_ request:TestItemsAPI.Get_Http.Request) async throws {",
	} {
		if !strings.Contains(out.Code, want) {
			t.Errorf("generated Swift does not contain %q", want)
		}
	}
}

func generateSwiftTest(t *testing.T, schema string) string {
	t.Helper()
	fsys := fstest.MapFS{"schema.ridl": {Data: []byte("webrpc = v1\nname = test\nversion = v1.0.0\nbasepath = /rpc\n\n" + schema)}}
	s, err := ridl.NewParser(fsys, "/", "schema.ridl").Parse()
	if err != nil {
		t.Fatal(err)
	}
	out, err := Generate(s, "swift", &Config{TemplateOptions: map[string]any{"client": ""}})
	if err != nil {
		t.Fatal(err)
	}
	return out.Code
}

// A routed method calls its canonical route; the runtime helpers exist only
// for a schema with routes.
func TestSwiftRestRoutes(t *testing.T) {
	out := generateSwiftTest(t, `enum Kind: string
  - A
  - B

struct Find
  - id: uint64
  - term?: string
    + json = q
  - kinds: []Kind
  - big: bigint
  - secret?: string
    + json = -
  - skipped?: string
    + go.tag.json = -

struct Item
  - id: uint64

struct Found
  - item: Item

service Items
  - Find(Find) => (Found)
    + GET /items/{big}/find
    + POST /items/find
  - Create(id: uint64, name: string) => (item: Item)
    + success 201
    + POST /items
  - Drop(id: uint64)
    + success 204
    + DELETE /items/{id}
  - Plain(id: uint64) => (item: Item)
`)
	for _, want := range []string{
		"private struct WebRPCRestURL {",
		"func send(\n        baseURL: String,\n        method: String,",
		"func executeWebRPCRest<Response>(",
		// Path and query params, by wire name, formatted by type.
		"url.addQuery(\"q\", request.term.map { v in v })",
		"url.addQueryList(\"kinds\", request.kinds.map { v in v.wireValue })",
		"url.setPath(\"big\", request.big)",
		"url.addQuery(\"id\", String(request.id))",
		"verb: \"GET\",\n            path: try url.build(route: \"/rpc/items/{big}/find\"),\n            body: nil,",
		// A body verb sends the RPC request body.
		"verb: \"POST\",\n            path: try url.build(route: \"/rpc/items\"),\n            body: body,",
		// A route without outputs, and the empty-response flag.
		"_ = try await executeWebRPCRest(",
		"verb: \"DELETE\",\n            path: try url.build(route: \"/rpc/items/{id}\"),\n            body: nil,\n            successCodes: [204],\n            emptyOk: true,",
		// The declared success codes are passed to the runtime.
		"successCodes: [200],",
		"successCodes: [201],",
		"guard successCodes.contains(response.statusCode)",
		// A method without a route keeps the default dispatch.
		"urlPath: TestItemsAPI.Plain.urlPath",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("generated Swift does not contain %q", want)
		}
	}
	// Hidden fields never bind to a param. The alias route is server-only.
	for _, unwanted := range []string{"\"secret\"", "request.secret", "request.skipped", "addQuery(\"skipped\"", "\"/rpc/items/find\""} {
		if strings.Contains(out, unwanted) {
			t.Errorf("generated Swift contains %q", unwanted)
		}
	}
}

// A schema without routes generates none of the REST code.
func TestSwiftNoRestWithoutRoutes(t *testing.T) {
	out := generateSwiftTest(t, "service Items\n  - Get(id: uint64) => (name: string)\n")
	for _, unwanted := range []string{"WebRPCRestURL", "executeWebRPCRest", "func send(", "webRPCRestEscape"} {
		if strings.Contains(out, unwanted) {
			t.Errorf("generated Swift contains %q", unwanted)
		}
	}
}

// An empty-response route may answer without a body: a named empty struct
// output decodes from its wire key.
func TestSwiftRestEmptyNamedOutput(t *testing.T) {
	out := generateSwiftTest(t, `struct Empty

service Items
  - Reset(id: uint64) => (e: Empty)
      + POST /reset/{id}
      + success 200|205
  - Succ(Empty) => (Empty)
      + POST /succ
      + success 200|205
`)
	for _, want := range []string{
		"emptyOk: true,\n            emptyBody: \"{\\\"e\\\":{}}\",",
		"Data(emptyBody.utf8)",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("generated Swift does not contain %q", want)
		}
	}
	if n := strings.Count(out, "emptyBody: \""); n != 1 {
		t.Errorf("want one named emptyBody argument, got %d", n)
	}
}

// A Go-only field is optional, and an optional empty output decodes from "{}".
func TestSwiftGoOnlyFieldAndOptionalEmptyOutput(t *testing.T) {
	out := generateSwiftTest(t, `struct Empty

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
`)
	if !strings.Contains(out, "let secret: String?") {
		t.Error("Go-only field is not optional")
	}
	if strings.Contains(out, "emptyBody: \"") {
		t.Error("optional empty output synthesizes a value")
	}
}
