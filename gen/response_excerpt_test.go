package gen

import (
	"strings"
	"testing"
)

// A client error's cause holds at most 200 characters of the server's text,
// and then the length of the whole text (#733). The interop suites run the
// generated helpers; this test checks that every echo of a response goes
// through one.
func TestResponseExcerpt(t *testing.T) {
	const ridl = "webrpc = v1\nname = feed\nversion = v1\nbasepath = /rpc\n" +
		"service Feed\n  - Get() => (n: bigint)\n  - Watch() => stream (n: bigint)\n"
	const plain = "webrpc = v1\nname = feed\nversion = v1\nbasepath = /rpc\n" +
		"service Feed\n  - Get() => (n: uint32)\n"

	const unary = "webrpc = v1\nname = feed\nversion = v1\nbasepath = /rpc\n" +
		"service Feed\n  - Get() => (n: bigint)\n"

	type opts = map[string]interface{}
	for _, tc := range []struct {
		name, target, schema string
		opts                 opts
		// want maps a text to the number of times the output holds it.
		want     map[string]int
		unwanted []string
	}{
		{
			name: "typescript client", target: "typescript", schema: ridl, opts: opts{"client": ""},
			want: map[string]int{
				"const webrpcExcerpt = (text: string): string => {":                        1,
				"`${text.slice(0, end)}\\u2026 (${count} chars)`":                          1,
				": response text: ${webrpcExcerpt(text)}`":                                 3,
				": stream line: ${webrpcExcerpt(line)}`":                                   1,
				"`invalid bigint value: ${webrpcExcerpt(typeof value === 'string' ? value": 1,
			},
			unwanted: []string{"${text}`", "${line}`", "JSON.stringify(value)}`"},
		},
		{
			name: "typescript server", target: "typescript", schema: plain, opts: opts{"server": ""},
			want: map[string]int{"const webrpcExcerpt = ": 1, "${webrpcExcerpt(": 1},
		},
		{
			// Nothing reads a response, so there is no helper to leave unused.
			name: "typescript types", target: "typescript", schema: ridl, opts: opts{},
			want: map[string]int{"webrpcExcerpt": 0},
		},
		{
			name: "javascript client", target: "javascript", schema: ridl, opts: opts{"client": ""},
			want: map[string]int{
				"const webrpcExcerpt = (text) => {":                                        1,
				"`${text.slice(0, end)}\\u2026 (${count} chars)`":                          1,
				": response text: ${webrpcExcerpt(text)}`":                                 3,
				": stream line: ${webrpcExcerpt(line)}`":                                   1,
				"`invalid bigint value: ${webrpcExcerpt(typeof value === 'string' ? value": 1,
			},
			unwanted: []string{"${text}`", "${line}`", "JSON.stringify(value)}`"},
		},
		{
			name: "javascript server", target: "javascript", schema: plain, opts: opts{"server": ""},
			want: map[string]int{"const webrpcExcerpt = ": 1, "${webrpcExcerpt(": 1},
		},
		{
			name: "javascript types", target: "javascript", schema: ridl, opts: opts{},
			want: map[string]int{"webrpcExcerpt": 0},
		},
		{
			name: "csharp client", target: "csharp", schema: ridl, opts: opts{"client": ""},
			want: map[string]int{
				"internal static string Excerpt(string text)":                                               1,
				"text.Substring(0, end) + \"\\u2026 (\" + count + \" chars)\"":                              1,
				"\"failed to unmarshal server error (HTTP \" + status + \"): \" + WebrpcJson.Excerpt(body)": 1,
				"\"failed to unmarshal JSON response body: \" + WebrpcJson.Excerpt(ex.Message));":           1,
				"\"failed to unmarshal JSON stream message: \" + WebrpcJson.Excerpt(ex.Message));":          1,
				"JsonException(\"invalid bigint: \" + WebrpcJson.Excerpt(text));":                           1,
			},
			// A serializer's message can quote the response, so it is cut, and its
			// exception is not the inner one.
			unwanted: []string{"Substring(0, 512)", "+ text)", "+ text,", "+ body)", "+ body,", "unmarshal JSON response body: \" + ex.Message", "stream message: \" + ex.Message", ", error);"},
		},
		{
			name: "csharp client with newtonsoft", target: "csharp", schema: ridl, opts: opts{"client": "", "json": "newtonsoft"},
			want: map[string]int{
				"internal static string Excerpt(string text)":                                  1,
				"JsonSerializationException(\"invalid bigint: \" + WebrpcJson.Excerpt(text));": 1,
			},
			// A serializer's message can quote the response, so it is cut, and its
			// exception is not the inner one.
			unwanted: []string{"Substring(0, 512)", "+ text)", "+ text,", "+ body)", "+ body,", "unmarshal JSON response body: \" + ex.Message", "stream message: \" + ex.Message", ", error);"},
		},
		{
			name: "kotlin client", target: "kotlin", schema: unary, opts: opts{"client": ""},
			want: map[string]int{
				"private fun webRpcExcerpt(text: String): String {":                               1,
				"text.substring(0, text.offsetByCodePoints(0, 200)) + \"\\u2026 ($count chars)\"": 1,
				"causeString = webRpcExcerpt(body),":                                              1,
			},
			unwanted: []string{"causeString = body"},
		},
		{
			name: "swift client", target: "swift", schema: unary, opts: opts{"client": ""},
			want: map[string]int{
				"private func webRPCExcerpt(_ text: String) -> String {":                                  1,
				"String(String.UnicodeScalarView(scalars.prefix(200))) + \"\\u{2026} (\\(count) chars)\"": 1,
				"cause: \"\\(webRPCExcerpt(cause)): \\(webRPCExcerpt(bodyText))\",":                       1,
			},
			unwanted: []string{"\\(bodyText)\"", "\\(cause): "},
		},
		{
			name: "swift client in a namespace", target: "swift", schema: unary, opts: opts{"client": "", "namespace": "Feeds"},
			want: map[string]int{
				"private static func webRPCExcerpt(_ text: String) -> String {": 1,
				"\\(webRPCExcerpt(bodyText))":                                   1,
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, err := Generate(parseCSharpTestSchema(t, tc.schema), tc.target, &Config{TemplateOptions: tc.opts})
			if err != nil {
				t.Fatal(err)
			}
			for text, n := range tc.want {
				if got := strings.Count(out.Code, text); got != n {
					t.Errorf("expected %d of %q, got %d", n, text, got)
				}
			}
			for _, text := range tc.unwanted {
				if strings.Contains(out.Code, text) {
					t.Errorf("unexpected %q", text)
				}
			}
		})
	}
}

// A decoder's own message can quote a bad value whole. The Go client and server
// wrap the decoder's error, so the cause holds an excerpt and errors.As still
// reaches the error; the Kotlin client throws a WebRpcError with an excerpt in
// place of kotlinx's exception (#743). tests/decoder_excerpt_test.go runs the
// Go code.
func TestDecoderMessageExcerpt(t *testing.T) {
	const ridl = "webrpc = v1\nname = feed\nversion = v1\nbasepath = /rpc\n" +
		"service Feed\n  - Get(id: uint64) => (n: bigint)\n    + GET /feed/{id}\n  - Put(n: bigint)\n  - Send(data: file) => (n: bigint)\n  - Watch() => stream (n: bigint)\n"
	const unary = "webrpc = v1\nname = feed\nversion = v1\nbasepath = /rpc\n" +
		"service Feed\n  - Get(id: uint64) => (n: bigint)\n  - Send(data: file) => (n: bigint)\n"

	type opts = map[string]interface{}
	for _, tc := range []struct {
		name, target, schema string
		opts                 opts
		// want maps a text to the number of times the output holds it.
		want     map[string]int
		unwanted []string
	}{
		{
			name: "golang client", target: "golang", schema: ridl, opts: opts{"pkg": "feed", "client": ""},
			want: map[string]int{
				"type webrpcExcerptError struct {":                                                    1,
				"func (e webrpcExcerptError) Error() string { return webrpcExcerpt(e.err.Error()) }":  1,
				"func (e webrpcExcerptError) Unwrap() error { return e.err }":                         1,
				"func webrpcExcerpt(text string) string {":                                            1,
				"return fmt.Sprintf(\"%s\\u2026 (%d chars)\", text[:end], count)":                     1,
				"WithCausef(\"failed to unmarshal server error: %w\", webrpcExcerptError{err})":       3,
				"WithCausef(\"failed to unmarshal JSON response body: %w\", webrpcExcerptError{err})": 3,
				"return r.handleReadError(webrpcExcerptError{err})":                                   1,
			},
			unwanted: []string{"unmarshal server error: %w\", err)", "unmarshal JSON response body: %w\", err)"},
		},
		{
			name: "golang server", target: "golang", schema: ridl, opts: opts{"pkg": "feed", "server": ""},
			want: map[string]int{
				"type webrpcExcerptError struct {":                             1,
				"func webrpcExcerpt(text string) string {":                     1,
				"%q is not a valid %s\", kind, name, webrpcExcerpt(raw), typ)": 1,
			},
			unwanted: []string{"unmarshal request data: %w\", err)"},
		},
		{
			// Without a client or a server nothing decodes, so there is no helper.
			name: "golang types", target: "golang", schema: ridl, opts: opts{"pkg": "feed"},
			want: map[string]int{"webrpcExcerpt": 0},
		},
		{
			name: "kotlin client", target: "kotlin", schema: unary, opts: opts{"client": ""},
			want: map[string]int{
				"            code = ErrorKind.WEBRPC_BAD_RESPONSE.code,\n            message = \"Unable to decode error response\",\n            causeString = webRpcExcerpt(body),\n            status = statusCode,\n            errorKind = ErrorKind.WEBRPC_BAD_RESPONSE,": 1,
				"    val code = payload?.code\n    if (payload == null || code == null) {\n        return WebRpcError(\n            error = \"WebrpcBadResponse\",":                                                                                                            1,
				"    } catch (e: kotlinx.coroutines.CancellationException) {":                    2,
				") : java.io.IOException(message, cause)":                                        1,
				") : kotlin.Exception(message)":                                                  1,
				"fun webRpcDecodeError(statusCode: Int, error: kotlin.Throwable): WebRpcError =": 1,
				"        code = ErrorKind.WEBRPC_BAD_RESPONSE.code,\n        message = \"Unable to decode response\",\n        causeString = webRpcExcerpt(error.message.orEmpty()),":                             1,
				"    } catch (e: kotlin.IllegalArgumentException) {\n        // kotlinx's SerializationException is an IllegalArgumentException.\n        throw webRpcDecodeError(response.statusCode, e)\n    }": 2,
			},
			// An error body that is no webrpc error is a WebrpcBadResponse too: -5, not the fallback kind.
			unwanted: []string{
				"return decodeSuccess(", "code = ErrorKind.UNKNOWN.code,\n            message = \"Unable to decode error response\"", "errorKind = ErrorKind.UNKNOWN,",
				// A payload without a code is no webrpc error; it gets no fallback code.
				"payload.code ?: ",
				// A struct of the schema can have the name of a built-in exception, so these are qualified.
				": IllegalArgumentException)", ": Throwable", ": Exception", ": IOException", ": CancellationException)",
				"import java.io.IOException", "import kotlinx.coroutines.CancellationException",
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, err := Generate(parseCSharpTestSchema(t, tc.schema), tc.target, &Config{TemplateOptions: tc.opts})
			if err != nil {
				t.Fatal(err)
			}
			for text, n := range tc.want {
				if got := strings.Count(out.Code, text); got != n {
					t.Errorf("expected %d of %q, got %d", n, text, got)
				}
			}
			for _, text := range tc.unwanted {
				if strings.Contains(out.Code, text) {
					t.Errorf("unexpected %q", text)
				}
			}
		})
	}
}

// Each branch of the Go server that decodes a request wraps the decoder's
// error: a unary method, the JSON part of an upload, a streaming method, a
// succinct method and a REST route with a body (#743).
func TestGoServerRequestDecodeExcerpt(t *testing.T) {
	const ridl = "webrpc = v1\nname = feed\nversion = v1\nbasepath = /rpc\n" +
		"struct Req\n  - n: bigint\nstruct Resp\n  - n: bigint\n" +
		"service Feed\n  - Get(id: uint64) => (n: bigint)\n    + GET /feed/{id}\n  - Create(n: bigint) => (n: bigint)\n    + POST /feed\n" +
		"  - Put(n: bigint)\n  - Send(data: file, n: bigint) => (n: bigint)\n  - Watch(since: bigint) => stream (n: bigint)\n  - Flat(Req) => (Resp)\n"
	const wrapped = `WithCausef("failed to unmarshal request data: %w", webrpcExcerptError{err})`

	// The function of each branch. Each one decodes a request once.
	branches := []string{
		"func (s *feedService) servePutJSON(",
		"func (s *feedService) serveSendMultipart(",
		"func (s *feedService) serveWatchJSONStream(",
		"func succinctHandler[",
		"func restHandler[",
	}

	for _, json := range []string{"", "encoding/json/v2"} {
		t.Run("json="+json, func(t *testing.T) {
			opts := map[string]interface{}{"pkg": "feed", "server": ""}
			if json != "" {
				opts["json"] = json
			}
			out, err := Generate(parseCSharpTestSchema(t, ridl), "golang", &Config{TemplateOptions: opts})
			if err != nil {
				t.Fatal(err)
			}
			for _, branch := range branches {
				start := strings.Index(out.Code, "\n"+branch)
				if start < 0 {
					t.Errorf("no %q in the output", branch)
					continue
				}
				body := out.Code[start:]
				if end := strings.Index(body, "\n}\n"); end >= 0 {
					body = body[:end]
				}
				if n := strings.Count(body, wrapped); n != 1 {
					t.Errorf("%s: expected 1 wrapped request decode, got %d", branch, n)
				}
			}
			// No decode outside these functions, and none that isn't wrapped.
			if n := strings.Count(out.Code, wrapped); n != len(branches) {
				t.Errorf("expected %d wrapped request decodes in all, got %d", len(branches), n)
			}
			if strings.Contains(out.Code, `unmarshal request data: %w", err)`) {
				t.Errorf("a request decode gives the decoder's error as it is")
			}
		})
	}
}
