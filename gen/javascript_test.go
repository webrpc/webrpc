package gen

import (
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/webrpc/webrpc/schema"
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
		"((req = undefined) => req === undefined ? /** @type {const} */ (['Users', 'getUser']) : /** @type {const} */ (['Users', 'getUser', queryKeyReq(req)])),",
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

	// Also without bigint, the client decodes every response: undeclared keys are dropped.
	out, err = Generate(parseCSharpTestSchema(t, strings.Replace(ridl, "  - balance: bigint\n", "", 1)), "javascript", &Config{TemplateOptions: map[string]interface{}{"client": ""}})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"const webrpcTypes = {", "const webrpcDecodeFields = ", ".then((_data) => webrpcDecode"} {
		if !strings.Contains(out.Code, want) {
			t.Errorf("generated JS client without bigint lacks %q", want)
		}
	}
}

func TestJavaScriptGenerationErrors(t *testing.T) {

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
	const route = "  - GetItem(id: uint64) => (name: string)\n    + GET /items/{id}\n"
	const inputErr = "javascript generator error: stream input methods are not supported (Chat.Watch)"
	tt := []struct {
		name   string
		method string
		opts   map[string]interface{}
		err    string
	}{
		{name: "method named QueryKey", method: "  - QueryKey()\n", opts: map[string]interface{}{"client": ""}, err: "javascript generator error: the method Chat.QueryKey collides with the queryKey helper of the generated client; rename the method"},
		{name: "method named QueryOptions", method: "  - QueryOptions()\n", opts: map[string]interface{}{"client": ""}, err: "javascript generator error: the method Chat.QueryOptions collides with the queryOptions helper of the generated client; rename the method"},
		{name: "method named queryOptions", method: "  - queryOptions()\n", opts: map[string]interface{}{"client": ""}, err: "javascript generator error: the method Chat.queryOptions collides with the queryOptions helper of the generated client; rename the method"},
		{name: "method named MutationOptions", method: "  - MutationOptions()\n", opts: map[string]interface{}{"client": ""}, err: "javascript generator error: the method Chat.MutationOptions collides with the mutationOptions helper of the generated client; rename the method"},
		// A service of file methods has mutationOptions only.
		{name: "upload method named MutationOptions", method: "\nservice Files\n  - MutationOptions(data: file)\n", opts: map[string]interface{}{"client": ""}, err: "javascript generator error: the method Files.MutationOptions collides with the mutationOptions helper of the generated client; rename the method"},
		{name: "service named like a generated binding", method: "\nservice JsonEncode\n  - Ping()\n", opts: map[string]interface{}{"client": ""}, err: "javascript generator error: schema service JsonEncode collides with a generated name; rename the service"},
		{name: "service named like an error class", method: "\nservice UserNotFoundError\n  - Ping()\n\nerror 1000 UserNotFound \"nope\" HTTP 404\n", opts: map[string]interface{}{"client": ""}, err: "javascript generator error: schema service UserNotFoundError collides with the class of schema error UserNotFound; rename the service"},
		{name: "service named like the upload helper", method: "  - Up(data: file)\n\nservice JsonEncodeUploadArgs\n  - Ping()\n", opts: map[string]interface{}{"client": ""}, err: "javascript generator error: schema service JsonEncodeUploadArgs collides with a generated name; rename the service"},
		{name: "stream input", method: input, opts: map[string]interface{}{"client": "", "server": ""}, err: inputErr},
		{name: "stream input server", method: input, opts: map[string]interface{}{"server": ""}, err: inputErr},
		{name: "stream output named webrpcError", method: "  - Watch() => stream (webrpcError: uint32)\n", opts: map[string]interface{}{"server": ""}, err: "javascript generator error: the stream output webrpcError of Chat.Watch uses the wire name \"webrpcError\", which is reserved for stream errors"},
		{name: "succinct stream field named webrpcError", method: "  - Watch(In) => stream (Out)\n\nstruct In\n  - n: uint32\n\nstruct Out\n  - err: string\n    + json = webrpcError\n", opts: map[string]interface{}{"server": ""}, err: "javascript generator error: the field Out.err of the stream output of Chat.Watch uses the wire name \"webrpcError\", which is reserved for stream errors"},
		{name: "enum named like the keep-alive default", method: output + "\nenum DefaultStreamKeepAliveInterval: uint32\n  - A\n", opts: map[string]interface{}{"server": ""}, err: "javascript generator error: schema enum DefaultStreamKeepAliveInterval collides with a generated constant; rename the type"},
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
		// The server has no client helpers, and a service of file methods has no queryOptions.
		{name: "server method QueryKey", method: "  - QueryKey()\n", opts: map[string]interface{}{"server": ""}},
		{name: "upload method named QueryOptions", method: "\nservice Files\n  - QueryOptions(data: file)\n", opts: map[string]interface{}{"client": ""}},
		// The server emits no class per service, and the upload helper exists only with uploads.
		{name: "server service JsonEncode", method: "\nservice JsonEncode\n  - Ping()\n", opts: map[string]interface{}{"server": ""}},
		{name: "service JsonEncodeUploadArgs without uploads", method: "\nservice JsonEncodeUploadArgs\n  - Ping()\n", opts: map[string]interface{}{"client": ""}},
		{name: "client enum FormData with exports", method: "  - Upload(data: file) => ()\n\nenum FormData: uint32\n  - A\n", opts: map[string]interface{}{"client": ""}},
		{name: "struct JSON without exports", method: "\nstruct JSON\n  - id: uint64\n", opts: map[string]interface{}{"client": "", "server": "", "exports": "false"}},
		{name: "types only: file argument named json", method: "  - Upload(json: file) => ()\n", opts: map[string]interface{}{}},
		{name: "struct Math", method: "\nstruct Math\n  - id: uint64\n", opts: both},
		{name: "struct Blob", method: "\nstruct Blob\n  - id: uint64\n", opts: both},
		{name: "struct JSON", method: "\nstruct JSON\n  - id: uint64\n", opts: both},
		{name: "struct FormData", method: "  - Upload(data: file) => ()\n\nstruct FormData\n  - id: uint64\n", opts: both},
		{name: "struct WebrpcError", method: "\nstruct WebrpcError\n  - id: uint64\n", opts: both},
		{name: "struct Chat", method: "\nstruct Chat\n  - id: uint64\n", opts: both},
		{name: "enum Chat on the server", method: "\nenum Chat: uint32\n  - A\n", opts: map[string]interface{}{"server": ""}},
		// The client and the server serve streams and REST routes; types alone have neither.
		{name: "stream output server", method: output, opts: map[string]interface{}{"server": ""}},
		{name: "stream output client", method: output, opts: map[string]interface{}{"client": ""}},
		{name: "stream output client and server", method: output, opts: both},
		{name: "REST route server", method: route, opts: map[string]interface{}{"server": ""}},
		{name: "REST route client and server", method: route, opts: both},
		{name: "types only: REST route", method: route, opts: map[string]interface{}{}},
		{name: "enum DefaultStreamKeepAliveInterval without streams", method: "\nenum DefaultStreamKeepAliveInterval: uint32\n  - A\n", opts: map[string]interface{}{"server": ""}},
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
			_, err := Generate(parseCSharpTestSchema(t, ridl+tc.method), "javascript", &Config{TemplateOptions: tc.opts})
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.err)
			}
			if !strings.Contains(err.Error(), tc.err) {
				t.Errorf("expected error %q, got:\n%v", tc.err, err)
			}
		})
	}
	t.Run("succinct stream non-struct output", func(t *testing.T) {
		s, err := schema.ParseSchemaJSON([]byte(`{"webrpc":"v1","name":"s","version":"v1.0.0","basepath":"/rpc","types":[{"kind":"struct","name":"In","fields":[{"name":"id","type":"uint64"}]}],"services":[{"name":"S","methods":[{"name":"Watch","succinct":true,"streamOutput":true,"inputs":[{"name":"req","type":"In"}],"outputs":[{"name":"v","type":"string"}]}]}]}`))
		if err != nil {
			t.Fatal(err)
		}
		want := "javascript generator error: the succinct stream method S.Watch must have one struct input and one struct output"
		_, err = Generate(s, "javascript", &Config{TemplateOptions: map[string]interface{}{"server": ""}})
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("expected error %q, got %v", want, err)
		}
	})
}

// TestJavaScriptDuplicateFilePartGuard verifies that the JS template's
// duplicate-part guard catches colliding multipart file parts even when a
// caller passes an unvalidated schema AST directly to Generate.
func TestJavaScriptDuplicateFilePartGuard(t *testing.T) {
	fileType := &schema.VarType{Expr: "file", Type: schema.T_File}
	structA := &schema.Type{
		Kind:   schema.TypeKind_Struct,
		Name:   "A",
		Fields: []*schema.TypeField{{Name: "data", Type: fileType}},
	}
	structB := &schema.Type{
		Kind:   schema.TypeKind_Struct,
		Name:   "B",
		Fields: []*schema.TypeField{{Name: "data", Type: fileType}},
	}
	s := &schema.WebRPCSchema{
		WebrpcVersion: "v1",
		SchemaName:    "chat",
		SchemaVersion: "v1.0.0",
		BasePath:      "/rpc",
		Types:         []*schema.Type{structA, structB},
		Services: []*schema.Service{{
			Name: "Chat",
			Methods: []*schema.Method{{
				Name: "Upload",
				Inputs: []*schema.MethodArgument{
					{Name: "a", Type: &schema.VarType{Expr: "A", Type: schema.T_Struct, Struct: &schema.VarStructType{Name: "A", Type: structA}}},
					{Name: "b", Type: &schema.VarType{Expr: "B", Type: schema.T_Struct, Struct: &schema.VarStructType{Name: "B", Type: structB}}},
				},
			}},
		}},
	}

	// Types-only output has no multipart code and succeeds.
	if _, err := Generate(s, "javascript", &Config{}); err != nil {
		t.Fatalf("types-only generation failed: %v", err)
	}

	wantErr := "javascript generator error: Chat.Upload has two multipart file parts named data (from arguments a and b); rename one of the file fields"
	for _, tc := range []struct {
		name string
		opts map[string]interface{}
	}{
		{name: "server", opts: map[string]interface{}{"server": ""}},
		{name: "client", opts: map[string]interface{}{"client": ""}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Generate(s, "javascript", &Config{TemplateOptions: tc.opts})
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", wantErr)
			}
			if !strings.Contains(err.Error(), wantErr) {
				t.Errorf("expected error %q, got:\n%v", wantErr, err)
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
		"type B1: byte\ntype B2: B1\ntype B3: B2\ntype B4: B3\ntype B5: B4\ntype B6: B5\ntype B7: B6\ntype B8: B7\ntype B9: B8\ntype B10: B9\n\n" +
		"struct Doc\n  - data: []byte\n  - parts: [][]uint8\n  - amount: Amount\n  - raw: Bytes\n  - more: []Byte\n  - deep: []B10\n\n" +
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
		// However long the alias chain.
		" * @property {(string | number[])} deep\n",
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

// Platform types in JSDoc go through globalThis, so a schema type named like
// one (Promise, AbortSignal, Blob) doesn't shadow them; a schema type still
// refers to the schema's own.
func TestJavaScriptClientPlatformTypeNames(t *testing.T) {
	const ridl = "webrpc = v1\nname = t\nversion = v1\nbasepath = /rpc\n\n" +
		"struct Promise\n  - id: uint64\n\nstruct AbortSignal\n  - id: uint64\n\ntype Blob: string\n\n" +
		"service Svc\n  - Get(p: Promise) => (b: Blob)\n  - Up(data: file) => ()\n  - Down() => (data: file)\n  - Watch() => stream (s: AbortSignal)\n"
	out, err := Generate(parseCSharpTestSchema(t, ridl), "javascript", &Config{TemplateOptions: map[string]interface{}{"client": ""}})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"queryFn: (context: { signal: globalThis.AbortSignal }) => globalThis.Promise<{ b: Blob }> }}",
		"     * @param {{ p: Promise }} req\n",
		"mutationFn: (req: { data: globalThis.Blob }) => globalThis.Promise<{}> }}",
		"body: globalThis.ReadableStream<globalThis.Uint8Array> | null, blob: () => globalThis.Promise<globalThis.Blob> }>",
		"onMessage: (message: { s: AbortSignal }) => void, onError: (error: WebrpcError, reconnect: () => globalThis.Promise<void>) => void",
		"headers?: object, signal?: globalThis.AbortSignal }} options\n",
		"closed: globalThis.Promise<void> }}",
	} {
		if !strings.Contains(out.Code, want) {
			t.Errorf("expected generated JS client to contain %q", want)
		}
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

// queryOptions and mutationOptions cover the unary methods; a method with a
// file input or output is a mutation only. They carry JSDoc types.
func TestJavaScriptQueryOptions(t *testing.T) {
	const ridl = `
webrpc = v1

name = users
version = v1.0.0
basepath = /rpc

struct User
  - id: uint64

service Users
  - Ping()
  - GetUser(id: uint64, name?: string) => (user: User)
  - Download(id: uint64) => (data: file)
  - Upload(name: string, data: file) => (id: uint64)
`
	out, err := Generate(parseCSharpTestSchema(t, ridl), "javascript", &Config{TemplateOptions: map[string]interface{}{"client": ""}})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"    ping: (headers) => ({\n      queryKey: this.queryKey.ping(),\n      queryFn: ({ signal }) => this.ping(headers, signal),",
		// The key and the request share one copy of req.
		"    getUser: (req, headers) => {\n      const snapshot = webrpcSnapshot(req)\n      return {\n        queryKey: this.queryKey.getUser(snapshot),\n        queryFn: ({ signal }) => this.getUser(snapshot, headers, signal),",
		"     * @param {{ id: number, name?: string }} req\n     * @param {object} [headers]\n     * @returns {{ queryKey: readonly ['Users', 'getUser', { id: number, name?: string }], queryFn: (context: { signal: globalThis.AbortSignal }) => globalThis.Promise<{ user: User }> }}",
		"    getUser: (headers) => ({\n      mutationKey: ['Users', 'getUser'],\n      mutationFn: (req) => this.getUser(req, headers),",
		"mutationFn: () => this.ping(headers),",
		// A file method is a mutation, not a query: a downloaded body can be read once.
		"mutationFn: (req) => this.upload(req, headers),",
		"mutationFn: (req: { name: string, data: globalThis.Blob }) => globalThis.Promise<{ id: number }> }}",
		"mutationFn: (req) => this.download(req, headers),",
		// Without req, the key is the prefix of every query of the method. Without a
		// bigint in the schema, the key holds the request itself.
		"    getUser: /** @type {{ (): readonly ['Users', 'getUser'], (req: { id: number, name?: string }): readonly ['Users', 'getUser', { id: number, name?: string }] }} */ ((req = undefined) => req === undefined ? /** @type {const} */ (['Users', 'getUser']) : /** @type {const} */ (['Users', 'getUser', req])),",
		"    ping: () => ['Users', 'ping'],",
		// A method that uploads a file has only the prefix key.
		"    upload: () => ['Users', 'upload'],",
		// Thrown values become error causes through errorText, which can't throw.
		"cause: `fetch(): ${errorText(error)}`",
		"cause: `res.text(): ${errorText(error)}`",
		"  try {\n    return globalThis.String(error instanceof globalThis.Error ? error.message : error)\n  } catch {\n    return 'unknown error'\n  }",
	} {
		if !strings.Contains(out.Code, want) {
			t.Errorf("expected generated JS client to contain %q", want)
		}
	}
	for _, absent := range []string{
		"upload: (req, headers) => {", "download: (req, headers) => {",
		"queryKeyReq", "\nimport ", "<no value>",
	} {
		if strings.Contains(out.Code, absent) {
			t.Errorf("generated JS client contains %q", absent)
		}
	}
}

// A query key must survive JSON.stringify, which TanStack Query hashes it with,
// so a schema with bigints converts them in the key; the request snapshot keeps
// its BigInt values.
func TestJavaScriptQueryKeyBigInt(t *testing.T) {
	const ridl = "webrpc = v1\nname = accounts\nversion = v1\nbasepath = /rpc\n" +
		"struct Filter\n  - ids: []bigint\n" +
		"service Accounts\n  - Ping()\n  - GetBalance(accountId: bigint) => (balance: bigint)\n  - Find(Filter) => (Filter)\n"
	gen := func(ridl string, opts map[string]interface{}) string {
		t.Helper()
		out, err := Generate(parseCSharpTestSchema(t, ridl), "javascript", &Config{TemplateOptions: opts})
		if err != nil {
			t.Fatal(err)
		}
		return out.Code
	}
	client := map[string]interface{}{"client": ""}
	code := gen(ridl, client)
	for _, want := range []string{
		"    ping: () => ['Accounts', 'ping'],",
		"((req = undefined) => req === undefined ? /** @type {const} */ (['Accounts', 'getBalance']) : /** @type {const} */ (['Accounts', 'getBalance', queryKeyReq(req)])),",
		"(req: { accountId: bigint }): readonly ['Accounts', 'getBalance', object] }} */",
		"const queryKeyReq = (req) => globalThis.JSON.parse(JsonEncode(req))",
		// The request copy keeps its BigInt values.
		"const snapshot = webrpcSnapshot(req)",
	} {
		if !strings.Contains(code, want) {
			t.Errorf("expected generated JS client to contain %q", want)
		}
	}
	// When uploads are the only methods with inputs, no key uses queryKeyReq.
	uploadOnly := gen("webrpc = v1\nname = files\nversion = v1\nbasepath = /rpc\nservice Files\n  - Upload(id: bigint, data: file)\n", client)
	if !strings.Contains(uploadOnly, "    upload: () => ['Files', 'upload'],") || strings.Contains(uploadOnly, "queryKeyReq") {
		t.Errorf("upload-only client: expected a prefix key and no queryKeyReq")
	}
	// The server has no client helpers.
	if server := gen(ridl, map[string]interface{}{"server": ""}); strings.Contains(server, "queryKeyReq") || strings.Contains(server, "errorText") {
		t.Errorf("generated JS server contains client helpers")
	}
}

// A JSON schema can declare what RIDL can't: a succinct method without outputs,
// and argument names that aren't identifiers. Enum values become a JSDoc union.
func TestJavaScriptClientJSONSchema(t *testing.T) {
	s, err := schema.ParseSchemaJSON([]byte(`{
		"webrpc": "v1", "name": "t", "version": "v1.0.0", "basepath": "/rpc",
		"types": [
			{"kind": "enum", "name": "Kind", "type": "uint32", "fields": [{"name": "A", "value": "0"}, {"name": "B", "value": "1"}]},
			{"kind": "enum", "name": "Mark", "type": "string", "fields": [{"name": "Odd", "value": "it's */"}]},
			{"kind": "struct", "name": "In", "fields": [{"name": "n", "type": "bigint"}]}
		],
		"services": [{"name": "Svc", "methods": [
			{"name": "Fire", "succinct": true, "inputs": [{"name": "in", "type": "In"}], "outputs": []},
			{"name": "Odd", "inputs": [{"name": "user-id", "type": "string"}, {"name": "ok_$1", "type": "Kind"}], "outputs": [{"name": "x*/y", "type": "Mark"}]}
		]}]
	}`))
	if err != nil {
		t.Fatal(err)
	}
	out, err := Generate(s, "javascript", &Config{TemplateOptions: map[string]interface{}{"client": ""}})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"/** @typedef {'A' | 'B'} Kind */\nexport var Kind;",
		`/** @typedef {'it\'s *\/'} Mark */`,
		"fire = (req, headers, signal) => {",
		"queryFn: (context: { signal: globalThis.AbortSignal }) => globalThis.Promise<{}> }}",
		"mutationFn: (req: { 'user-id': string, ok_$1: Kind }) => globalThis.Promise<{ 'x*\\/y': Mark }> }}",
		"const snapshot = webrpcSnapshot(req)",
		// Without an output, the body is checked like a method's with named outputs,
		// and decodes against none of them: the result is {}.
		"return buildResponse(res, true, signal).then((_data) => webrpcDecodeResult(_data, []))\n",
	} {
		if !strings.Contains(out.Code, want) {
			t.Errorf("expected generated JS client to contain %q", want)
		}
	}

	// At runtime: a succinct method without an output rejects a null body and
	// takes an empty one as its zero result.
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not found: skipping the runtime check")
	}
	dir := t.TempDir()
	if err := os.WriteFile(dir+"/client.gen.mjs", []byte(out.Code), 0o644); err != nil {
		t.Fatal(err)
	}
	check := `
import assert from 'node:assert/strict'
import { Svc, WebrpcBadResponseError } from './client.gen.mjs'
const answer = (body) => new Svc('http://localhost', async () => new Response(body, { status: 200 }))
await assert.rejects(answer('null').fire({ n: 1n }), (err) =>
  err instanceof WebrpcBadResponseError && err.cause === 'expected a JSON object: response text: null')
assert.deepEqual(await answer('').fire({ n: 1n }), {})
assert.deepEqual(await answer('{}').fire({ n: 1n }), {})
`
	if err := os.WriteFile(dir+"/check.mjs", []byte(check), 0o644); err != nil {
		t.Fatal(err)
	}
	if msg, err := exec.Command(node, dir+"/check.mjs").CombinedOutput(); err != nil {
		t.Errorf("node check.mjs: %v\n%s", err, msg)
	}
}

// A JSON schema can declare a succinct method without inputs, without outputs,
// or without either, which RIDL can't (#694). The server generates for each,
// reads the request as the zero request, and answers the method's result.
func TestJavaScriptServerSuccinctJSONSchema(t *testing.T) {
	for _, tc := range []struct{ name, inputs, outputs, want string }{
		{"no inputs", "[]", `[{"name": "out", "type": "Out"}]`, `{"n":"7"}`},
		{"no outputs", `[{"name": "in", "type": "In"}]`, "[]", `{"n":"7"}`},
		{"neither", "[]", "[]", `{"n":"7"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, err := schema.ParseSchemaJSON([]byte(`{
				"webrpc": "v1", "name": "t", "version": "v1.0.0", "basepath": "/rpc",
				"types": [
					{"kind": "struct", "name": "In", "fields": [{"name": "n", "type": "bigint", "optional": true}]},
					{"kind": "struct", "name": "Out", "fields": [{"name": "n", "type": "bigint"}]}
				],
				"services": [{"name": "Svc", "methods": [
					{"name": "Fire", "succinct": true, "inputs": ` + tc.inputs + `, "outputs": ` + tc.outputs + `}
				]}]
			}`))
			if err != nil {
				t.Fatal(err)
			}
			out, err := Generate(s, "javascript", &Config{TemplateOptions: map[string]interface{}{"server": ""}})
			if err != nil {
				t.Fatal(err)
			}
			node, err := exec.LookPath("node")
			if err != nil {
				t.Skip("node not found: skipping the runtime check")
			}
			dir := t.TempDir()
			if err := os.WriteFile(dir+"/server.gen.mjs", []byte(out.Code), 0o644); err != nil {
				t.Fatal(err)
			}
			// The method returns 7n as its result; the empty body is the zero request.
			check := `
import { serveSvcRpc } from './server.gen.mjs'
const res = await serveSvcRpc({ fire: async (_ctx, req) => ({ n: 7n, req }) }, null,
  new Request('http://localhost/rpc/Svc/Fire', { method: 'POST' }))
const body = await res.json()
process.stdout.write(res.status + ' ' + JSON.stringify({ n: body.n }) + ' ' + JSON.stringify(body.req))
`
			if err := os.WriteFile(dir+"/check.mjs", []byte(check), 0o644); err != nil {
				t.Fatal(err)
			}
			got, err := exec.Command(node, dir+"/check.mjs").CombinedOutput()
			if err != nil {
				t.Fatalf("node check.mjs: %v\n%s", err, got)
			}
			if want := "200 " + tc.want + " {}"; string(got) != want {
				t.Errorf("got %q, want %q", got, want)
			}
		})
	}
}

// A route param of a succinct method is read by its Go JSON name (go.tag.json),
// as the Go server reads it, and binds to the field's JSON name; a field left
// out of the JSON encoding is checked but not bound.
func TestJavaScriptServerRestParamKeys(t *testing.T) {
	const ridl = `
webrpc = v1

name = items
version = v1.0.0
basepath = /rpc

struct Req
  - id: uint64
    + go.tag.json = item_id
  - plain: string
  - renamed?: string
    + json = other
  - hidden?: string
    + json = -
    + go.tag.json = secret

struct Resp
  - ok: bool

service Items
  - Get(Req) => (Resp)
      + GET /items/{item_id}
`
	out, err := Generate(parseCSharpTestSchema(t, ridl), "javascript", &Config{TemplateOptions: map[string]interface{}{"server": ""}})
	if err != nil {
		t.Fatal(err)
	}
	want := "params: [{ name: 'item_id', key: 'id', type: 'uint64', optional: false, list: false }, { name: 'plain', type: 'string', optional: false, list: false }, { name: 'other', type: 'string', optional: true, list: false }, { name: 'secret', key: null, type: 'string', optional: true, list: false }] },"
	if !strings.Contains(out.Code, want) {
		t.Errorf("expected generated JS server to contain %q", want)
	}
}

// A method named like a member of the client class fails client generation
// (#681). Generate returns the error: it must not end the calling program.
func TestJavaScriptClientMemberNameCollisions(t *testing.T) {
	const header = "webrpc = v1\nname = names\nversion = v1\nbasepath = /rpc\nservice Items\n  - "
	for method, member := range map[string]string{
		"Fetch":       "fetch",
		"Url":         "url",
		"Hostname":    "hostname",
		"Path":        "path",
		"Constructor": "constructor",
		"fetch":       "fetch",
	} {
		t.Run(method, func(t *testing.T) {
			s := parseCSharpTestSchema(t, header+method+"()\n")
			want := "javascript generator error: the method Items." + method + " collides with the " + member + " member of the generated client; rename the method"
			_, err := Generate(s, "javascript", &Config{TemplateOptions: map[string]interface{}{"client": ""}})
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Fatalf("expected Generate to return an error containing %q, got %v", want, err)
			}

			// A server has no such members.
			if _, err := Generate(s, "javascript", &Config{TemplateOptions: map[string]interface{}{"server": ""}}); err != nil {
				t.Fatal(err)
			}
		})
	}

	// Names that only start like a member are free.
	s := parseCSharpTestSchema(t, header+"FetchAll()\n  - UrlFor()\n  - PathOf()\n")
	if _, err := Generate(s, "javascript", &Config{TemplateOptions: map[string]interface{}{"client": ""}}); err != nil {
		t.Fatal(err)
	}
}

// An error object without a status of its own takes the HTTP status of the
// response, not the error class's default (#687).
func TestJavaScriptClientErrorStatus(t *testing.T) {
	s := parseCSharpTestSchema(t, "webrpc = v1\nname = t\nversion = v1\nbasepath = /rpc\nservice Svc\n  - Ping()\n")
	out, err := Generate(s, "javascript", &Config{TemplateOptions: map[string]interface{}{"client": ""}})
	if err != nil {
		t.Fatal(err)
	}
	want := "throw (webrpcErrorByCode[code] || WebrpcError).new(typeof data.status === 'number' ? data : { ...data, status: res.status })"
	if !strings.Contains(out.Code, want) {
		t.Errorf("expected generated JS client to contain %q", want)
	}
}

// A unary call rethrows an abort as it is, at the fetch stage as while the body is read (#684).
func TestJavaScriptClientAborts(t *testing.T) {
	s := parseCSharpTestSchema(t, "webrpc = v1\nname = t\nversion = v1\nbasepath = /rpc\nservice Svc\n  - Ping()\n  - Upload(data: file)\n")
	out, err := Generate(s, "javascript", &Config{TemplateOptions: map[string]interface{}{"client": ""}})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		// The reason by identity first, and a WebrpcError that is not the reason is never an abort.
		"  if (signal?.aborted && globalThis.Object.is(error, signal.reason)) return true\n  return !(error instanceof WebrpcError) && error?.name === 'AbortError'\n",
		"    if (webrpcIsAbort(error, signal)) throw error\n",
	} {
		if !strings.Contains(out.Code, want) {
			t.Errorf("expected generated JS client to contain %q", want)
		}
	}
	const handler = "      if (webrpcIsAbort(error, signal)) throw error\n      throw WebrpcRequestFailedError.new({ cause: `fetch(): ${errorText(error)}` })"
	if n := strings.Count(out.Code, handler); n != 2 {
		t.Errorf("expected both fetch rejection handlers to rethrow an abort, got %d", n)
	}
}

// A routed method calls its REST route, and is async so that an invalid path
// param rejects; an unrouted one keeps its RPC path.
func TestJavaScriptClientRestRoutes(t *testing.T) {
	const ridl = `
webrpc = v1

name = items
version = v1.0.0
basepath = /v1

service Items
  - GetItem(id: uint64, details?: bool) => (name: string)
      + GET /items/{id}
  - Purge()
      + POST /items/purge
  - Ping()
`
	out, err := Generate(parseCSharpTestSchema(t, ridl), "javascript", &Config{TemplateOptions: map[string]interface{}{"client": ""}})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"  getItem = async (req, headers, signal) => {\n    return this.fetch(\n      ...createHttpRestRequest(this.hostname, 'GET', '/v1/items/{id}', false, req, headers, signal)).then((res) => {",
		"  purge = async (headers, signal) => {\n    return this.fetch(\n      ...createHttpRestRequest(this.hostname, 'POST', '/v1/items/purge', true, {}, headers, signal)).then((res) => {\n      return buildResponse(res, true, signal)",
		"  ping = (headers, signal) => {\n    return this.fetch(\n      this.url('Ping'),",
		"const createHttpRestRequest = (hostname, method, path, hasBody, req, headers = {}, signal = null, wireNames = {}) => {",
		// The routed call rethrows an abort at the fetch stage too (#684).
		"      // An abort reaches the caller unchanged, as it does while the body is read.\n      if (webrpcIsAbort(error, signal)) throw error\n      throw WebrpcRequestFailedError.new({ cause: `fetch(): ${errorText(error)}` })\n    })\n  }\n\n  ping = ",
	} {
		if !strings.Contains(out.Code, want) {
			t.Errorf("expected generated JS client to contain %q", want)
		}
	}
}

// A stream method returns { abort, closed }, and decodes each message's bigint
// values like a unary result; a message that fails to decode ends the stream
// with an error.
func TestJavaScriptClientStreams(t *testing.T) {
	const ridl = `
webrpc = v1

name = feed
version = v1.0.0
basepath = /rpc

service Feed
  - Ticks(from: bigint) => stream (n: bigint, label?: string)
  - Items(Query) => stream (Item)

struct Query
  - id: bigint

struct Item
  - id: bigint
`
	out, err := Generate(parseCSharpTestSchema(t, ridl), "javascript", &Config{TemplateOptions: map[string]interface{}{"client": ""}})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"   * @param {{ from: bigint }} req\n   * @param {{ onMessage: (message: { n: bigint, label?: string }) => void, onError: (error: WebrpcError, reconnect: () => globalThis.Promise<void>) => void, onOpen?: () => void, onClose?: () => void, headers?: object, signal?: globalThis.AbortSignal }} options\n   * @returns {{ abort: (reason?: any) => void, closed: globalThis.Promise<void> }}\n   */\n  ticks = (req, options) => {",
		"(res) => webrpcReadStream(res, options, _fetch, abortSignal, (_data) => webrpcDecodeResult(_data, [['n', 'bigint'], ['label', 'string', true]])),",
		"(res) => webrpcReadStream(res, options, _fetch, abortSignal, (_data) => webrpcDecode('Item', _data, true)),",
	} {
		if !strings.Contains(out.Code, want) {
			t.Errorf("expected generated JS client to contain %q", want)
		}
	}

	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not found: skipping the runtime check")
	}
	dir := t.TempDir()
	if err := os.WriteFile(dir+"/client.gen.mjs", []byte(out.Code), 0o644); err != nil {
		t.Fatal(err)
	}
	check := `
import assert from 'node:assert/strict'
import { Feed, WebrpcError } from './client.gen.mjs'
const feed = (body) => new Feed('http://localhost', async () => new Response(body))
const run = async (call) => {
  const got = [], errs = []
  await call({ onMessage: (m) => got.push(m), onError: (e) => errs.push(e) }).closed
  return { got, errs }
}
let r = await run((o) => feed('\n{"n":"9007199254740993"}\n{"n":"1","label":"x"}\n').ticks({ from: 1n }, o))
assert.deepEqual(r, { got: [{ n: 9007199254740993n }, { n: 1n, label: 'x' }], errs: [] })
r = await run((o) => feed('{"id":"5"}\n').items({ id: 1n }, o))
assert.deepEqual(r, { got: [{ id: 5n }], errs: [] })
r = await run((o) => feed('{"n":"1"}\n{"n":"x"}\n{"n":"2"}\n').ticks({ from: 1n }, o))
assert.deepEqual(r.got, [{ n: 1n }])
assert.equal(r.errs.length, 1)
assert.ok(r.errs[0] instanceof WebrpcError, String(r.errs[0]))
`
	if err := os.WriteFile(dir+"/check.mjs", []byte(check), 0o644); err != nil {
		t.Fatal(err)
	}
	if msg, err := exec.Command(node, dir+"/check.mjs").CombinedOutput(); err != nil {
		t.Errorf("node check.mjs: %v\n%s", err, msg)
	}
}

// A routed call sends a succinct field by its Go JSON name (go.tag.json) in the
// path and the query, as the Go server reads it; the request uses its JSON name.
func TestJavaScriptClientRestWireNames(t *testing.T) {
	const ridl = `
webrpc = v1

name = items
version = v1.0.0
basepath = /rpc

struct Req
  - id: uint64
    + go.tag.json = item_id
  - page?: uint32
    + go.tag.json = page_no
  - renamed?: string
    + json = other
  - hidden?: string
    + json = -
    + go.tag.json = secret

struct Resp
  - ok: bool

service Items
  - Get(Req) => (Resp)
      + GET /items/{item_id}
  - Put(Req) => (Resp)
      + PUT /items/{item_id}
`
	out, err := Generate(parseCSharpTestSchema(t, ridl), "javascript", &Config{TemplateOptions: map[string]interface{}{"client": ""}})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"createHttpRestRequest(this.hostname, 'GET', '/rpc/items/{item_id}', false, req, headers, signal, { id: 'item_id', page: 'page_no' })",
		// A body verb sends the other fields in the JSON body, by their JSON names.
		"createHttpRestRequest(this.hostname, 'PUT', '/rpc/items/{item_id}', true, req, headers, signal, { id: 'item_id' })",
	} {
		if !strings.Contains(out.Code, want) {
			t.Errorf("expected generated JS client to contain %q", want)
		}
	}

	// go.tag.json takes any text, and a JSON schema can carry a backslash. The
	// map's names are string literals, so a quote or a backslash in one is escaped.
	quoted, err := schema.ParseSchemaJSON([]byte(`{
		"webrpc": "v1", "name": "quoted", "version": "v1.0.0", "basepath": "/rpc",
		"types": [
			{"kind": "struct", "name": "Req", "fields": [
				{"name": "q", "type": "string", "meta": [{"go.tag.json": "it's"}]},
				{"name": "path", "type": "string", "optional": true, "meta": [{"go.tag.json": "a\\b"}]}
			]},
			{"kind": "struct", "name": "Resp", "fields": [{"name": "ok", "type": "bool"}]}
		],
		"services": [{"name": "Quoted", "methods": [
			{"name": "Search", "succinct": true, "routes": [{"verb": "GET", "path": "/search"}],
				"inputs": [{"name": "req", "type": "Req"}], "outputs": [{"name": "resp", "type": "Resp"}]}
		]}]
	}`))
	if err != nil {
		t.Fatal(err)
	}
	quotedOut, err := Generate(quoted, "javascript", &Config{TemplateOptions: map[string]interface{}{"client": ""}})
	if err != nil {
		t.Fatal(err)
	}
	if want := `headers, signal, { q: 'it\'s', path: 'a\\b' })`; !strings.Contains(quotedOut.Code, want) {
		t.Errorf("expected generated JS client to contain %q", want)
	}

	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not found: skipping the runtime check")
	}
	dir := t.TempDir()
	if err := os.WriteFile(dir+"/client.gen.mjs", []byte(out.Code), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir+"/quoted.gen.mjs", []byte(quotedOut.Code), 0o644); err != nil {
		t.Fatal(err)
	}
	check := `
import assert from 'node:assert/strict'
import { Items } from './client.gen.mjs'
import { Quoted } from './quoted.gen.mjs'
const sent = []
const api = new Items('http://localhost', async (url, init) => {
  sent.push([url, init.body])
  return new Response('{"ok":true}')
})
await api.get({ id: 7, page: 2, other: 'x', ['__proto__']: 'p' })
await api.put({ id: 7, page: 2 })
// A missing or null path field rejects before fetch, rather than sending "undefined" or "null".
for (const req of [{ page: 2 }, { id: null }]) {
  await assert.rejects(api.get(req), (e) => e.name === 'WebrpcBadRequest' && e.cause === "missing path param 'item_id'")
}
// The body of a body verb is the request's JSON, as for an RPC call. A property
// named __proto__, which no schema field can be, is still a query param like any other.
assert.deepEqual(sent, [
  ['http://localhost/rpc/items/7?page_no=2&other=x&__proto__=p', undefined],
  ['http://localhost/rpc/items/7', '{"id":7,"page":2}'],
])
sent.length = 0
await new Quoted('http://localhost', async (url, init) => {
  sent.push([url, init.body])
  return new Response('{"ok":true}')
}).search({ q: 'x', path: 'y' })
assert.deepEqual(sent, [['http://localhost/rpc/search?it%27s=x&a%5Cb=y', undefined]])
`
	if err := os.WriteFile(dir+"/check.mjs", []byte(check), 0o644); err != nil {
		t.Fatal(err)
	}
	if msg, err := exec.Command(node, dir+"/check.mjs").CombinedOutput(); err != nil {
		t.Errorf("node check.mjs: %v\n%s", err, msg)
	}
}

// Generated JavaScript has no trailing whitespace: `git diff --check` flags it.
func TestJavaScriptNoTrailingWhitespace(t *testing.T) {
	const ridl = `
webrpc = v1

name = feed
version = v1.0.0
basepath = /rpc

service Feed
  - Ticks(from: bigint) => stream (n: bigint, label?: string)
  - Get(id: uint32) => (item: Item)
      + GET /items/{id}
  - Put(file: file) => (item: Item)

struct Item
  - id: bigint
`
	for _, opts := range []map[string]interface{}{{"client": ""}, {"server": ""}, {"client": "", "server": ""}} {
		out, err := Generate(parseCSharpTestSchema(t, ridl), "javascript", &Config{TemplateOptions: opts})
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(out.Code, "\n") {
			if strings.TrimRight(line, " \t") != line {
				t.Errorf("%v: line %d ends with whitespace: %q", opts, i+1, line)
			}
		}
	}
}
