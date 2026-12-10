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

	// Both WebrpcError (< 500) and WebrpcException (>= 500) expose the full
	// error envelope fields and accept optional overrides in fromCode.
	for _, want := range []string{
		"factory WebrpcError.fromCode(",
		"factory WebrpcException.fromCode(",
		"String? name,",
		"String? message,",
		"String? cause,",
		"int? httpStatus,",
		"final String name;",
		"final String? cause;",
		"int get code => id.code;",
		"case 1000:",
		"case 2000:",
		// _handleResponse reads error, code, msg, cause, status from the envelope.
		"decoded['error'] is String ? decoded['error'] as String : null",
		"decoded['msg'] is String ? decoded['msg'] as String : null",
		"decoded['cause'] is String ? decoded['cause'] as String : null",
		"decoded['status'] is int ? decoded['status'] as int : response.statusCode",
		"WebrpcException.fromCode(rawCode, name: name, message: message, cause: cause, httpStatus: httpStatus)",
		"WebrpcError.fromCode(rawCode, name: name, message: message, cause: cause, httpStatus: httpStatus)",
		// Non-JSON or non-object error bodies map to WebrpcBadResponse (-5).
		"on FormatException catch (e)",
		"if (decoded is! Map<String, dynamic>)",
		"if (rawCode is! int)",
	} {
		if !strings.Contains(out.Code, want) {
			t.Errorf("generated Dart client missing %q", want)
		}
	}
}
