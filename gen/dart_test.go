package gen

import (
	"strings"
	"testing"
	"testing/fstest"

	"github.com/webrpc/webrpc/schema"
	"github.com/webrpc/webrpc/schema/ridl"
)

func TestDartErrorEnvelope(t *testing.T) {
	const src = `webrpc = v1
name = example
version = v1.0.0
basepath = /rpc

error 1000 UserNotFound "user not found" HTTP 404
error 2000 UpstreamDown "upstream unavailable" HTTP 503

service Example
  - Ping()
`
	fsys := fstest.MapFS{"example.ridl": {Data: []byte(src)}}
	proto, err := ridl.NewParser(fsys, "/", "example.ridl").Parse()
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	out, err := Generate(proto, "dart", &Config{
		RefreshCache:    true,
		TemplateOptions: map[string]any{"client": ""},
	})
	if err != nil {
		t.Fatalf("generate: %v", err)
	}

	// Both WebrpcError (< 500) and WebrpcException (>= 500) expose full
	// envelope fields, tryFromCode, fromCode, and unknown constructors.
	for _, want := range []string{
		"WebrpcError.unknown({",
		"WebrpcException.unknown({",
		"static WebrpcError? tryFromCode(",
		"static WebrpcException? tryFromCode(",
		"factory WebrpcError.fromCode(",
		"factory WebrpcException.fromCode(",
		"final ErrorId? id;",
		"final int code;",
		"final String name;",
		"final String? cause;",
		"case 1000:",
		"case 2000:",
		// _handleResponse reads error, code, msg, cause, status from the envelope.
		"decoded['error'] is String ? decoded['error'] as String : null",
		"decoded['msg'] is String ? decoded['msg'] as String : null",
		"decoded['cause'] is String ? decoded['cause'] as String : null",
		"decoded['status'] is int ? decoded['status'] as int : response.statusCode",
		// Non-JSON, non-object, or non-int-code error bodies map to WebrpcBadResponse (-5).
		"on FormatException catch (e)",
		"if (decoded is! Map<String, dynamic>)",
		"if (rawCode is! int)",
	} {
		if !strings.Contains(out.Code, want) {
			t.Errorf("generated Dart client missing %q", want)
		}
	}

	// Verify exact dispatch order inside _handleResponse:
	// 1. Lookup by code via WebrpcError.tryFromCode (regardless of httpStatus,
	//    so an OnError status override crossing 500 still returns UserNotFound).
	// 2. Lookup by code via WebrpcException.tryFromCode.
	// 3. Unknown numeric code falls back to WebrpcException.unknown / WebrpcError.unknown
	//    preserving code, name, message, cause and httpStatus (not collapsing to -5).
	handleIdx := strings.Index(out.Code, "Future<void> _handleResponse(")
	if handleIdx < 0 {
		t.Fatal("missing _handleResponse")
	}
	handleBody := out.Code[handleIdx:]
	if endIdx := strings.Index(handleBody, "\n}"); endIdx > 0 {
		handleBody = handleBody[:endIdx]
	}

	errLookup := strings.Index(handleBody, "WebrpcError.tryFromCode(")
	excLookup := strings.Index(handleBody, "WebrpcException.tryFromCode(")
	statusBranch := strings.Index(handleBody, "if (httpStatus >= 500)")
	unknownExc := strings.Index(handleBody, "WebrpcException.unknown(")
	unknownErr := strings.Index(handleBody, "WebrpcError.unknown(")

	if errLookup < 0 || excLookup < 0 || statusBranch < 0 || unknownExc < 0 || unknownErr < 0 {
		t.Fatalf("missing expected dispatch branches in _handleResponse:\n%s", handleBody)
	}
	if !(errLookup < excLookup && excLookup < statusBranch && statusBranch < unknownExc && unknownExc < unknownErr) {
		t.Errorf("_handleResponse must look up by code (WebrpcError then WebrpcException) before branching on httpStatus >= 500 for unknown codes:\n%s", handleBody)
	}
	if strings.Contains(handleBody, "on ArgumentError") {
		t.Errorf("_handleResponse should not catch ArgumentError and collapse unknown codes to -5:\n%s", handleBody)
	}
}

func generateDart(t *testing.T, src string) (string, error) {
	t.Helper()
	fsys := fstest.MapFS{"example.ridl": {Data: []byte(src)}}
	proto, err := ridl.NewParser(fsys, "/", "example.ridl").Parse()
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	out, err := Generate(proto, "dart", &Config{
		RefreshCache:    true,
		TemplateOptions: map[string]any{"client": ""},
	})
	if err != nil {
		return "", err
	}
	return out.Code, nil
}

func TestDartRestRoutes(t *testing.T) {
	const src = `webrpc = v1
name = example
version = v1.0.0
basepath = /rpc

service Example
  - GetUser(id: uint64, verbose?: bool, tags: []string) => (name: string)
      + GET /users/{id}
      + POST /Example/GetUser
  - SetName(id: bigint, name?: string)
      + success 204
      + PUT /users/{id}
  - Search(SearchRequest) => (SearchResponse)
      + GET /search/{kind}
  - Plain(id: uint64) => (name: string)

struct SearchRequest
  - kind: string
  - q: string
    + json = query
  - secret: string
    + json = -

struct SearchResponse
  - names: []string
`
	code, err := generateDart(t, src)
	if err != nil {
		t.Fatalf("generate: %v", err)
	}

	for _, want := range []string{
		// The canonical route only, from the host without the RPC prefix.
		"_restBaseUrl = hostname.replaceFirst(",
		"url.setPath(r'id', id);",
		"url.addQuery(r'verbose', verbose);",
		"url.addQueryList(r'tags', tags);",
		"url.build(_restBaseUrl, r'/rpc/users/{id}')",
		"_httpClient.send(\n            'GET',",
		// Body routes send the JSON body and accept an optional argument as null.
		"'PUT',",
		"Future<void> setName(BigInt id, String? name) async",
		// A succinct request binds struct fields by wire name, and decodes the bare struct.
		"url.setPath(r'kind', searchRequest.kind);",
		"url.addQuery(r'query', searchRequest.query);",
		"_searchSearchResponse(json)",
		// The runtime pieces.
		"class _WebrpcRestUrl {",
		"Future<WebrpcHttpResponse> send(String method, WebrpcHttpRequest request);",
		// The declared success codes decide success.
		"_handleResponse(response, successCodes: const {200});",
		"_handleResponse(response, successCodes: const {204});",
		"!successCodes.contains(response.statusCode)",
		// A method without a route keeps the RPC call.
		"uri: _makeUri('Plain')",
	} {
		if !strings.Contains(code, want) {
			t.Errorf("generated Dart client missing %q", want)
		}
	}
	for _, unwanted := range []string{
		"searchRequest.secret", // hidden fields are never params
		"/Example/GetUser",     // alias routes are server-only
		"_makeUri('GetUser')",
		"_makeUri('SetName')",
	} {
		if strings.Contains(code, unwanted) {
			t.Errorf("generated Dart client has %q", unwanted)
		}
	}
}

func TestDartNoRoutesNoRestRuntime(t *testing.T) {
	const src = `webrpc = v1
name = example
version = v1.0.0
basepath = /rpc

service Example
  - Ping()
  - GetUser(id: uint64) => (name: string)
`
	code, err := generateDart(t, src)
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	for _, unwanted := range []string{"_WebrpcRestUrl", "_restBaseUrl", "_httpClient.send(", "Future<WebrpcHttpResponse> send("} {
		if strings.Contains(code, unwanted) {
			t.Errorf("generated Dart client without routes has %q", unwanted)
		}
	}
}

// A routeless schema with a bigint field generates the BigInt type.
func TestDartRoutelessBigint(t *testing.T) {
	const src = `webrpc = v1
name = example
version = v1.0.0
basepath = /rpc

struct Account
  - id: bigint

service Example
  - GetAccount(id: bigint) => (account: Account)
`
	code, err := generateDart(t, src)
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	for _, want := range []string{"BigInt id;", "Future<({Account account})> getAccount(BigInt id)"} {
		if !strings.Contains(code, want) {
			t.Errorf("generated Dart missing %q", want)
		}
	}
}

// A hidden struct field is left out of the constructor, fromJson and toJson.
func TestDartHiddenStructField(t *testing.T) {
	const src = `webrpc = v1
name = example
version = v1.0.0
basepath = /rpc

struct Account
  - id: uint64
  - secret: string
    + json = -

service Example
  - GetAccount(id: uint64) => (account: Account)
`
	code, err := generateDart(t, src)
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	for _, unwanted := range []string{"this.-", "'-'", ".-"} {
		if strings.Contains(code, unwanted) {
			t.Errorf("generated Dart has %q", unwanted)
		}
	}
}

// A Go-only go.tag.json = - field stays in Dart, nullable: the Go server never sends it.
func TestDartGoOnlyHiddenFieldStays(t *testing.T) {
	const src = `webrpc = v1
name = example
version = v1.0.0
basepath = /rpc

struct Account
  - id: uint64
  - internal: string
    + go.tag.json = -

service Example
  - GetAccount(id: uint64) => (account: Account)
`
	code, err := generateDart(t, src)
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	for _, want := range []string{"this.internal", "final String? internal;", "if (internal != null) 'internal': toJsonObject(internal)"} {
		if !strings.Contains(code, want) {
			t.Errorf("generated Dart missing %q", want)
		}
	}
}

// A route-only argument marked json = - stays out of the REST body.
func TestDartRestBodySkipsHiddenArg(t *testing.T) {
	s, err := schema.ParseSchemaJSON([]byte(`{"webrpc": "v1", "name": "test", "version": "v1", "basepath": "/rpc", "services": [{"name": "Items", "methods": [{
		"name": "Put",
		"routes": [{"verb": "POST", "path": "/items/{id}"}],
		"inputs": [{"name": "id", "type": "uint64"}, {"name": "note", "type": "string"}, {"name": "secret", "type": "string", "meta": [{"json": "-"}]}],
		"outputs": []
	}]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	out, err := Generate(s, "dart", &Config{TemplateOptions: map[string]any{"client": ""}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.Code, "'note': note,") {
		t.Error("generated Dart REST body misses the note argument")
	}
	for _, unwanted := range []string{"'secret': secret", "'-'"} {
		if strings.Contains(out.Code, unwanted) {
			t.Errorf("generated Dart contains %q", unwanted)
		}
	}
}

// An empty-response route may answer without a body: a named empty struct
// output decodes from its wire key.
func TestDartRestEmptyNamedOutput(t *testing.T) {
	const src = `webrpc = v1
name = example
version = v1.0.0
basepath = /rpc

struct Empty

service Example
  - Reset(id: uint64) => (e: Empty)
      + POST /reset/{id}
      + success 200|205
`
	code, err := generateDart(t, src)
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	want := "response.body.trim().isEmpty ? <String, dynamic>{r'e': <String, dynamic>{}} : jsonDecode(response.body)"
	if !strings.Contains(code, want) {
		t.Errorf("generated Dart missing %q", want)
	}
}

// A struct with no visible fields is valid Dart, and a Go-only field is
// nullable so decoding a real Go response, which never sends it, works.
func TestDartEmptyAndGoOnlyStructs(t *testing.T) {
	const src = `webrpc = v1
name = example
version = v1.0.0
basepath = /rpc

struct Empty

struct Box
  - id: uint64
  - secret: string
    + go.tag.json = -
  - shadow: string
    + json = -

service Example
  - Get(id: uint64) => (b: Box)
      + GET /box/{id}
  - Maybe(id: uint64) => (e?: Empty)
      + POST /maybe/{id}
      + success 200|205
`
	code, err := generateDart(t, src)
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	for _, want := range []string{
		"    Empty();\n",
		"Empty.fromJson(Map<String, dynamic> json) {}",
		"required this.id",
		"this.secret",
		"final String? secret;",
		"if (secret != null) 'secret': toJsonObject(secret),",
		"<String, dynamic>{} : jsonDecode(response.body)",
		"Future<({Empty? e})> maybe(",
	} {
		if !strings.Contains(code, want) {
			t.Errorf("generated Dart missing %q", want)
		}
	}
	for _, unwanted := range []string{"Empty({", "required this.secret", "shadow", "r'e': <String, dynamic>{}"} {
		if strings.Contains(code, unwanted) {
			t.Errorf("generated Dart contains %q", unwanted)
		}
	}
}
