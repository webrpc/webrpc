package gen

import (
	"strings"
	"testing"
	"testing/fstest"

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

func TestDartBigInt(t *testing.T) {
	const src = `webrpc = v1
name = example
version = v1.0.0
basepath = /rpc

struct Account
  - balance: bigint
  - limit?: bigint
  - history: []bigint
  - totals: map<string,bigint>

service Example
  - Transfer(amount: bigint) => (account: Account, fee: bigint)
`
	fsys := fstest.MapFS{"example.ridl": {Data: []byte(src)}}
	proto, err := ridl.NewParser(fsys, "/", "example.ridl").Parse()
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	out, err := Generate(proto, "dart", &Config{TemplateOptions: map[string]any{"client": ""}})
	if err != nil {
		t.Fatalf("generate: %v", err)
	}

	for _, want := range []string{
		"final BigInt balance;",
		"final BigInt? limit;",
		"final List<BigInt> history;",
		"final Map<String, BigInt> totals;",
		"= _bigIntFromJson(v0);",
		"= _bigIntFromJsonOptional(v0);",
	} {
		if !strings.Contains(out.Code, want) {
			t.Errorf("generated Dart client missing %q", want)
		}
	}
}
