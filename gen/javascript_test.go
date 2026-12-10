package gen

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestJavaScriptServerBasePath(t *testing.T) {
	tt := []struct {
		name      string
		ridl      string
		wantRoute string
	}{
		{
			name: "rpc basepath",
			ridl: `
webrpc = v1

name = chat
version = v1.0.0
basepath = /rpc

service Chat
  - SendMessage(username: string, text: string)
`,
			wantRoute: `const prefix = '/rpc/Chat/'`,
		},
		{
			name: "custom basepath",
			ridl: `
webrpc = v1

name = chat
version = v1.0.0
basepath = /v1

service Chat
  - SendMessage(username: string, text: string)
`,
			wantRoute: `const prefix = '/v1/Chat/'`,
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			out, err := Generate(parseCSharpTestSchema(t, tc.ridl), "javascript", &Config{
				TemplateOptions: map[string]interface{}{"server": ""},
			})
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(out.Code, "<no value>") {
				t.Errorf("generated JS server contains <no value>:\n%s", out.Code)
			}
			if !strings.Contains(out.Code, tc.wantRoute) {
				t.Errorf("expected generated JS server to contain %q", tc.wantRoute)
			}
		})
	}
}

// The JavaScript server is web-standard (Request in, Response out): it imports
// nothing, so it runs on node:http, express, Bun or Deno with no dependencies,
// and it serves file upload and download methods.
func TestJavaScriptServerNoImports(t *testing.T) {
	const ridl = `
webrpc = v1

name = files
version = v1.0.0
basepath = /rpc

struct Item
  - id: uint64
  - big: bigint

service Files
  - Get(id: uint64) => (item: Item)
  - Upload(data: file, more: []file) => (size: uint64)
  - Download(id: uint64) => (data: file)
`
	for _, opts := range []map[string]interface{}{
		{"server": ""},
		{"server": "", "client": ""},
	} {
		out, err := Generate(parseCSharpTestSchema(t, ridl), "javascript", &Config{TemplateOptions: opts})
		if err != nil {
			t.Fatal(err)
		}
		for _, line := range strings.Split(out.Code, "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), "import ") || strings.Contains(line, "require(") {
				t.Errorf("opts %v: generated JS server imports a module: %q", opts, line)
			}
		}
		if strings.Contains(out.Code, "'express'") || strings.Contains(out.Code, "\"express\"") {
			t.Errorf("opts %v: generated JS server mentions express", opts)
		}
		for _, want := range []string{
			"export const serveFilesRpc = async (service, ctx, request, options = {}) =>",
			"service.upload(ctx, ",
			"service.download(ctx, ",
			"export const withStatus = ",
			"export class WebrpcError extends globalThis.Error",
		} {
			if !strings.Contains(out.Code, want) {
				t.Errorf("opts %v: expected generated JS server to contain %q", opts, want)
			}
		}
	}
}

// The JavaScript client mirrors the TypeScript client without the types: it
// returns plain objects, throws generated error classes and sends the Webrpc
// header unless -webrpcHeader=false.
func TestJavaScriptClient(t *testing.T) {
	const ridl = `
webrpc = v1

name = users
version = v1.0.0
basepath = /rpc

struct User
  - id: uint64
  - balance: bigint

error 1000 UserNotFound "user not found" HTTP 404

service Users
  # GetUser returns a user.
  - GetUser(id: uint64) => (user: User)
    + @deprecated = "Use GetUserV2."
`
	out, err := Generate(parseCSharpTestSchema(t, ridl), "javascript", &Config{TemplateOptions: map[string]interface{}{"client": ""}})
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(out.Code, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "import ") {
			t.Errorf("generated JS client imports a module: %q", line)
		}
	}
	for _, want := range []string{
		" * @typedef {object} User",
		" * @property {bigint} balance",
		"   * GetUser returns a user.\n   *\n   * @deprecated Use GetUserV2.\n   */\n  getUser = (req, headers, signal) => {",
		"getUser: (req) => ['Users', 'getUser', req],",
		".then((_data) => webrpcDecodeResult(_data, [['user', 'User']]))",
		"User: { struct: [['id', 'uint64'], ['balance', 'bigint']] },",
		"export const JsonDecode = (data, type = 'any') =>",
		"export class UserNotFoundError extends WebrpcError",
		"[WebrpcHeader]: WebrpcHeaderValue",
		"export function VersionFromHeader(headers)",
	} {
		if !strings.Contains(out.Code, want) {
			t.Errorf("expected generated JS client to contain %q", want)
		}
	}
	for _, absent := range []string{"class User {", "_data['", "toJSON()", "BIG_INT_FIELDS", "serveUsersRpc"} {
		if strings.Contains(out.Code, absent) {
			t.Errorf("generated JS client contains %q", absent)
		}
	}

	out, err = Generate(parseCSharpTestSchema(t, ridl), "javascript", &Config{TemplateOptions: map[string]interface{}{"client": "", "webrpcHeader": "false"}})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.Code, "[WebrpcHeader]: WebrpcHeaderValue") {
		t.Error("-webrpcHeader=false: generated JS client still sends the Webrpc header")
	}

	// Without bigint, the client carries no type table and returns the data as is.
	out, err = Generate(parseCSharpTestSchema(t, strings.Replace(ridl, "  - balance: bigint\n", "", 1)), "javascript", &Config{TemplateOptions: map[string]interface{}{"client": ""}})
	if err != nil {
		t.Fatal(err)
	}
	for _, absent := range []string{"webrpcTypes", "webrpcDecode", ".then((_data)"} {
		if strings.Contains(out.Code, absent) {
			t.Errorf("generated JS client without bigint contains %q", absent)
		}
	}
}

// The templates exit the process on unsupported input, so the error cases run
// in a subprocess of the test binary.
func TestJavaScriptGenerationErrors(t *testing.T) {
	if opts := os.Getenv("WEBRPC_TEST_JS_OPTS"); opts != "" {
		var templateOptions map[string]interface{}
		if err := json.Unmarshal([]byte(opts), &templateOptions); err != nil {
			t.Fatal(err)
		}
		if _, err := Generate(parseCSharpTestSchema(t, os.Getenv("WEBRPC_TEST_JS_SCHEMA")), "javascript", &Config{TemplateOptions: templateOptions}); err != nil {
			fmt.Fprintln(os.Stderr, err)
		}
		os.Exit(0)
	}

	const ridl = `
webrpc = v1

name = chat
version = v1.0.0
basepath = /rpc

service Chat
  - SendMessage(username: string, text: string)
`
	const output = "  - Watch(key: string) => stream (seq: uint32)\n"
	const input = "  - stream Watch(seq: uint32)\n"
	const outputErr = "javascript generator error: stream methods are not supported (Chat.Watch); use the typescript target"
	const inputErr = "javascript generator error: stream input methods are not supported (Chat.Watch)\n"
	tt := []struct {
		name   string
		method string
		opts   map[string]interface{}
		err    string
	}{
		{name: "stream output client", method: output, opts: map[string]interface{}{"client": ""}, err: outputErr},
		{name: "service named like a generated binding", method: "\nservice JsonEncode\n  - Ping()\n", opts: map[string]interface{}{"client": ""}, err: "javascript generator error: schema service JsonEncode collides with a generated name; rename the service"},
		{name: "service named like an error class", method: "\nservice UserNotFoundError\n  - Ping()\n\nerror 1000 UserNotFound \"nope\" HTTP 404\n", opts: map[string]interface{}{"client": ""}, err: "javascript generator error: schema service UserNotFoundError collides with the class of schema error UserNotFound; rename the service"},
		{name: "service named like the upload helper", method: "  - Up(data: file)\n\nservice JsonEncodeUploadArgs\n  - Ping()\n", opts: map[string]interface{}{"client": ""}, err: "javascript generator error: schema service JsonEncodeUploadArgs collides with a generated name; rename the service"},
		{name: "stream output server", method: output, opts: map[string]interface{}{"server": ""}, err: outputErr},
		{name: "stream input", method: input, opts: map[string]interface{}{"client": "", "server": ""}, err: inputErr},
		{name: "bidirectional stream", method: "  - stream Watch(seq: uint32) => stream (n: uint32)\n", opts: map[string]interface{}{"client": ""}, err: inputErr},
		{
			name:   "enum named like an error class",
			method: "\nenum UserNotFoundError: uint32\n  - A\n\nerror 1000 UserNotFound \"nope\" HTTP 404\n",
			opts:   map[string]interface{}{"client": ""},
			err:    "javascript generator error: schema enum UserNotFoundError collides with the class of schema error UserNotFound; rename the type",
		},
		{
			name:   "enum named like a webrpc error class",
			method: "\nenum WebrpcBadRequestError: uint32\n  - A\n",
			opts:   map[string]interface{}{"server": ""},
			err:    "javascript generator error: schema enum WebrpcBadRequestError collides with the class of webrpc error WebrpcBadRequest; rename the type",
		},
		{
			name:   "enum named like the webrpc base error class",
			method: "\nenum WebrpcError: uint32\n  - A\n",
			opts:   map[string]interface{}{"client": ""},
			err:    "javascript generator error: schema enum WebrpcError collides with a generated name; rename the type",
		},
		{
			name:   "file argument named json",
			method: "  - Upload(json: file) => ()\n",
			opts:   map[string]interface{}{"server": ""},
			err:    "javascript generator error: the file argument json of Chat.Upload collides with the multipart \"json\" part; rename it",
		},
		{
			name:   "enum named like the client class",
			method: "\nenum Chat: uint32\n  - A\n",
			opts:   map[string]interface{}{"client": ""},
			err:    "javascript generator error: schema enum Chat collides with the client class of service Chat; rename the type",
		},
		{
			name:   "enum named like a global the server uses, without exports",
			method: "\nenum JSON: uint32\n  - A\n",
			opts:   map[string]interface{}{"server": "", "exports": "false"},
			err:    "javascript generator error: schema enum JSON would replace the platform global JSON in a classic script (-exports=false); rename the type",
		},
		{
			name:   "enum named like a global the client uses, without exports",
			method: "\nenum FormData: uint32\n  - A\n",
			opts:   map[string]interface{}{"client": "", "exports": "false"},
			err:    "javascript generator error: schema enum FormData would replace the platform global FormData in a classic script (-exports=false); rename the type",
		},
		{
			name:   "types only: enum named like a platform global, without exports",
			method: "\nenum JSON: uint32\n  - A\n",
			opts:   map[string]interface{}{"exports": "false"},
			err:    "javascript generator error: schema enum JSON would replace the platform global JSON in a classic script (-exports=false); rename the type",
		},
		{
			name:   "types only: enum Temporal, without exports",
			method: "\nenum Temporal: uint32\n  - A\n",
			opts:   map[string]interface{}{"exports": "false"},
			err:    "javascript generator error: schema enum Temporal would replace the platform global Temporal in a classic script (-exports=false); rename the type",
		},
		{
			name:   "enum NaN, without exports",
			method: "\nenum NaN: uint32\n  - A\n",
			opts:   map[string]interface{}{"client": "", "exports": "false"},
			err:    "javascript generator error: schema enum NaN would replace the platform global NaN in a classic script (-exports=false); rename the type",
		},
		{
			name:   "enum named like a global no helper uses, without exports",
			method: "\nenum Intl: uint32\n  - A\n",
			opts:   map[string]interface{}{"server": "", "exports": "false"},
			err:    "javascript generator error: schema enum Intl would replace the platform global Intl in a classic script (-exports=false); rename the type",
		},
		{
			name:   "two file parts with one name",
			method: "  - Upload(a: A, b: B) => ()\n\nstruct A\n  - data: file\n\nstruct B\n  - data: file\n",
			opts:   map[string]interface{}{"server": ""},
			err:    "javascript generator error: Chat.Upload has two multipart file parts named data (from arguments a and b); rename one of the file fields",
		},
	}

	// Structs are JSDoc typedefs, and platform globals are reached through
	// globalThis: none of these declares a clashing binding.
	both := map[string]interface{}{"client": "", "server": ""}
	for _, tc := range []struct {
		name   string
		method string
		opts   map[string]interface{}
	}{
		{name: "enum JSON with exports", method: "\nenum JSON: uint32\n  - A\n", opts: both},
		// The server emits no class per service, and the upload helper exists only with uploads.
		{name: "server service JsonEncode", method: "\nservice JsonEncode\n  - Ping()\n", opts: map[string]interface{}{"server": ""}},
		{name: "service JsonEncodeUploadArgs without uploads", method: "\nservice JsonEncodeUploadArgs\n  - Ping()\n", opts: map[string]interface{}{"client": ""}},
		{name: "client enum FormData with exports", method: "  - Upload(data: file) => ()\n\nenum FormData: uint32\n  - A\n", opts: map[string]interface{}{"client": ""}},
		{name: "struct JSON without exports", method: "\nstruct JSON\n  - id: uint64\n", opts: map[string]interface{}{"client": "", "server": "", "exports": "false"}},
		{name: "types only: file argument named json", method: "  - Upload(json: file) => ()\n", opts: map[string]interface{}{}},
		{name: "types only: two file parts with one name", method: "  - Upload(a: A, b: B) => ()\n\nstruct A\n  - data: file\n\nstruct B\n  - data: file\n", opts: map[string]interface{}{}},
		{name: "struct Math", method: "\nstruct Math\n  - id: uint64\n", opts: both},
		{name: "struct Blob", method: "\nstruct Blob\n  - id: uint64\n", opts: both},
		{name: "struct JSON", method: "\nstruct JSON\n  - id: uint64\n", opts: both},
		{name: "struct FormData", method: "  - Upload(data: file) => ()\n\nstruct FormData\n  - id: uint64\n", opts: both},
		{name: "struct WebrpcError", method: "\nstruct WebrpcError\n  - id: uint64\n", opts: both},
		{name: "struct Chat", method: "\nstruct Chat\n  - id: uint64\n", opts: both},
		{name: "enum Chat on the server", method: "\nenum Chat: uint32\n  - A\n", opts: map[string]interface{}{"server": ""}},
	} {
		t.Run("no collision: "+tc.name, func(t *testing.T) {
			if _, err := Generate(parseCSharpTestSchema(t, ridl+tc.method), "javascript", &Config{TemplateOptions: tc.opts}); err != nil {
				t.Fatal(err)
			}
		})
	}

	t.Run("types only", func(t *testing.T) {
		out, err := Generate(parseCSharpTestSchema(t, ridl+output+"  - stream Send(seq: uint32)\n"), "javascript", &Config{})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out.Code, "WebRPCSchemaHash") {
			t.Errorf("expected generated types, got:\n%s", out.Code)
		}
	})
	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			opts, err := json.Marshal(tc.opts)
			if err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(os.Args[0], "-test.run=^TestJavaScriptGenerationErrors$")
			cmd.Env = append(os.Environ(), "WEBRPC_TEST_JS_OPTS="+string(opts), "WEBRPC_TEST_JS_SCHEMA="+ridl+tc.method)
			out, err := cmd.CombinedOutput()

			exitErr, ok := err.(*exec.ExitError)
			if !ok || exitErr.ExitCode() != 1 {
				t.Fatalf("expected exit code 1, got %v:\n%s", err, out)
			}
			if !strings.Contains(string(out), tc.err) {
				t.Errorf("expected error %q, got:\n%s", tc.err, out)
			}
		})
	}
}

// Schema comments and the deprecated annotation go into a JSDoc block comment:
// a "*/" in them must not end the comment and let schema text run as code.
func TestJavaScriptClientCommentEscape(t *testing.T) {
	const ridl = `
webrpc = v1

name = inj
version = v1.0.0
basepath = /rpc

service Evil
  # Ping */ globalThis.pwned = 1 /*
  - Ping()
    + @deprecated = "use */ globalThis.pwned = 2 /* instead"
`
	out, err := Generate(parseCSharpTestSchema(t, ridl), "javascript", &Config{TemplateOptions: map[string]interface{}{"client": ""}})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"   * Ping *\\/ globalThis.pwned = 1 /*\n",
		"   * @deprecated use *\\/ globalThis.pwned = 2 /* instead\n",
	} {
		if !strings.Contains(out.Code, want) {
			t.Errorf("expected generated JS client to contain %q", want)
		}
	}
	if strings.Contains(out.Code, "*/ globalThis.pwned") {
		t.Errorf("a schema comment ends the JSDoc block")
	}
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not found: skipping the syntax check")
	}
	path := t.TempDir() + "/client.gen.mjs"
	if err := os.WriteFile(path, []byte(out.Code), 0o644); err != nil {
		t.Fatal(err)
	}
	if msg, err := exec.Command(node, "--check", path).CombinedOutput(); err != nil {
		t.Errorf("node --check: %v\n%s", err, msg)
	}
}

// The client documents every schema type: aliases get a @typedef, and a byte
// list, which travels as a base64 string, is typed as such.
func TestJavaScriptClientTypedefs(t *testing.T) {
	const ridl = "webrpc = v1\nname = docs\nversion = v1\nbasepath = /rpc\n\n" +
		"type Amount: bigint\ntype Bytes: []byte\ntype Byte: byte\ntype Octet: Byte\ntype ByteList: []Octet\n\n" +
		"struct Doc\n  - data: []byte\n  - parts: [][]uint8\n  - amount: Amount\n  - raw: Bytes\n  - more: []Byte\n\n" +
		"service Docs\n  - Get(id: uint64) => (doc: Doc, total: bigint, extra?: bigint)\n"
	out, err := Generate(parseCSharpTestSchema(t, ridl), "javascript", &Config{TemplateOptions: map[string]interface{}{"client": ""}})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"/** @typedef {bigint} Amount */",
		"/** @typedef {(string | number[])} Bytes */",
		" * @property {(string | number[])} data\n",
		" * @property {(string | number[])[]} parts\n",
		" * @property {Amount} amount\n",
		// An alias of byte, also through another alias, is a byte.
		" * @property {(string | number[])} more\n",
		"/** @typedef {(string | number[])} ByteList */",
		"/** @typedef {number} Byte */",
		// A required output is decoded also when null; an optional one may be null.
		"webrpcDecodeResult(_data, [['doc', 'Doc'], ['total', 'bigint'], ['extra', 'bigint', true]])",
		// A synchronous throw from the injected fetch becomes a rejection.
		"this.fetch = (input, init) => new globalThis.Promise((resolve) => resolve(fetch(input, init)))",
		// The caller's headers can't duplicate the ones the client sets.
		"webrpcHeaders(headers, { 'Content-Type': 'application/json', [WebrpcHeader]: WebrpcHeaderValue })",
	} {
		if !strings.Contains(out.Code, want) {
			t.Errorf("expected generated JS client to contain %q", want)
		}
	}
	if strings.Contains(out.Code, "// type Amount") {
		t.Errorf("an alias is a comment instead of a @typedef")
	}
}

// The Rust interop wire schema covers byte lists through an alias of byte, and
// a succinct method, whose body passes through as is (null included).
func TestJavaScriptClientWireSchema(t *testing.T) {
	ridl, err := os.ReadFile("../tests/interop-rust/wire.ridl")
	if err != nil {
		t.Fatal(err)
	}
	out, err := Generate(parseCSharpTestSchema(t, string(ridl)), "javascript", &Config{TemplateOptions: map[string]interface{}{"client": ""}})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		" * @property {(string | number[])} byteAliasList\n",
		"return buildResponse(res, false, signal, true).then((_data) => webrpcDecode('EchoOutput', _data, true))",
		"return buildResponse(res, false, signal).then((_data) => webrpcDecodeResult(_data, [['wire', 'WireTypes']]))",
	} {
		if !strings.Contains(out.Code, want) {
			t.Errorf("expected generated JS client to contain %q", want)
		}
	}
}
