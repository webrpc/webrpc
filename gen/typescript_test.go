package gen

import (
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/webrpc/webrpc/schema"
)

func parseTypeScriptTestSchema(t *testing.T, src string) *schema.WebRPCSchema {
	t.Helper()
	if strings.HasPrefix(strings.TrimSpace(src), "{") {
		s, err := schema.ParseSchemaJSON([]byte(src))
		require.NoError(t, err)
		return s
	}
	return parseCSharpTestSchema(t, src)
}

func TestTypeScriptMethodInterfaceNameCollisions(t *testing.T) {
	const header = "webrpc = v1\nname = names\nversion = v1\nbasepath = /rpc\n"
	for _, tc := range []struct {
		declaration, method, kind, name string
		compat                          bool
	}{
		{"struct GetRequest", "Get()", "request", "struct GetRequest", false},
		{"struct GetResponse", "Get() => stream (id: uint32)", "response", "struct GetResponse", false},
		{"enum GetArgs: uint32\n  - First", "Get()", "request", "enum GetArgs", true},
		{"type GetReturn: string", "Get()", "response", "alias GetReturn", true},
		{"struct GetRequest", "Get() => (data: file)", "request", "struct GetRequest", false},
	} {
		s := parseTypeScriptTestSchema(t, header+tc.declaration+"\nservice Items\n  - "+tc.method+"\n")
		for _, mode := range []string{"types", "client", "server"} {
			t.Run(tc.name+"/"+tc.method+"/"+mode, func(t *testing.T) {
				opts := map[string]any{}
				if mode != "types" {
					opts[mode] = ""
				}
				if tc.compat {
					opts["compat"] = ""
				}
				_, err := Generate(s, "typescript", &Config{TemplateOptions: opts})
				require.ErrorContains(t, err, "typescript generator error: the generated "+tc.kind+" interface for Items.Get collides with schema "+tc.name)
			})
		}
	}

	// These interfaces use the declared types directly or have different suffixes.
	for _, tc := range []struct {
		target, declarations, method string
		compat                       bool
	}{
		{"typescript", "struct GetRequest\nstruct GetResponse", "Get(GetRequest) => (GetResponse)", false},
		{"typescript", "struct GetResponse", "Get() => (data: file)", false},
		{"typescript", "struct GetArgs\nstruct GetReturn", "Get()", false},
		{"typescript", "struct GetRequest\nstruct GetResponse", "Get()", true},
		{"typescript", "struct GetREQUEST", "Get()", false},
		// JavaScript emits schema classes but no per-method request/response declarations.
		{"javascript", "struct GetRequest\nstruct GetResponse", "Get()", false},
	} {
		s := parseTypeScriptTestSchema(t, header+tc.declarations+"\nservice Items\n  - "+tc.method+"\n")
		opts := map[string]any{"client": "", "server": ""}
		if tc.compat {
			opts["compat"] = ""
		}
		_, err := Generate(s, tc.target, &Config{TemplateOptions: opts})
		require.NoError(t, err)
	}
}

func TestTypeScriptStreamGenerationErrors(t *testing.T) {
	dr2JSON, err := os.ReadFile("../tests/interop-rust/dr2-stream-shapes.json")
	require.NoError(t, err)

	base := `
webrpc = v1
name = ts-test
version = v1.0.0
basepath = /rpc

service Items
`
	cases := []struct {
		name   string
		schema string
		want   string
	}{
		{
			name:   "named stream output webrpcError",
			schema: base + "  - Watch() => stream (webrpcError: string)\n",
			want:   `typescript generator error: the stream output webrpcError of Items.Watch uses the wire name "webrpcError", which is reserved for stream errors`,
		},
		{
			name:   "succinct stream output struct field json webrpcError",
			schema: base + "  - Watch(WatchRequest) => stream (WatchEvent)\n\nstruct WatchRequest\n  - id: uint64\n\nstruct WatchEvent\n  - failure: string\n    + json = webrpcError\n",
			want:   `typescript generator error: the field WatchEvent.failure of the stream output of Items.Watch uses the wire name "webrpcError", which is reserved for stream errors`,
		},
		{
			name:   "succinct stream output struct field named webrpcError",
			schema: base + "  - Watch(WatchRequest) => stream (WatchEvent)\n\nstruct WatchRequest\n  - id: uint64\n\nstruct WatchEvent\n  - webrpcError: string\n",
			want:   `typescript generator error: the field WatchEvent.webrpcError of the stream output of Items.Watch uses the wire name "webrpcError", which is reserved for stream errors`,
		},
		{
			name:   "dr2-stream-shapes succinct non-struct",
			schema: string(dr2JSON),
			want:   `typescript generator error: the succinct stream method Dr2Stream.ScalarStream must have one struct input and one struct output`,
		},
		{
			name:   "succinct stream output map",
			schema: `{"webrpc":"v1","name":"s","version":"v1.0.0","basepath":"/rpc","services":[{"name":"S","methods":[{"name":"Watch","succinct":true,"streamOutput":true,"inputs":[],"outputs":[{"name":"m","type":"map<string,any>"}]}]}]}`,
			want:   `typescript generator error: the succinct stream method S.Watch must have one struct input and one struct output`,
		},
		{
			name:   "succinct stream output any",
			schema: `{"webrpc":"v1","name":"s","version":"v1.0.0","basepath":"/rpc","services":[{"name":"S","methods":[{"name":"Watch","succinct":true,"streamOutput":true,"inputs":[],"outputs":[{"name":"v","type":"any"}]}]}]}`,
			want:   `typescript generator error: the succinct stream method S.Watch must have one struct input and one struct output`,
		},
	}

	for _, tc := range cases {
		for _, mode := range []string{"client", "server"} {
			t.Run(tc.name+"/"+mode, func(t *testing.T) {
				_, err := Generate(parseTypeScriptTestSchema(t, tc.schema), "typescript", &Config{
					TemplateOptions: map[string]any{mode: ""},
				})
				require.Error(t, err)
				assert.Contains(t, err.Error(), tc.want)
			})
		}
	}
}

func TestTypeScriptObjectRequestWithArrayEnum(t *testing.T) {
	s := parseTypeScriptTestSchema(t, `
webrpc = v1
name = array-enum
version = v1
basepath = /rpc

enum Array: string
  - Yes = "yes"

service Example
  - Ping()
`)
	out, err := Generate(s, "typescript", &Config{
		TemplateOptions: map[string]interface{}{"server": ""},
	})
	require.NoError(t, err)
	assert.Contains(t, out.Code, "globalThis.Array.isArray(data)")
}

func TestTypeScriptServerStreamingHelpers(t *testing.T) {
	t.Run("all-streaming schema omits unary helpers", func(t *testing.T) {
		s := parseTypeScriptTestSchema(t, `
webrpc = v1
name = stream-only
version = v1.0.0
basepath = /rpc

service Events
  - Watch(topic: string) => stream (msg: string)
`)
		out, err := Generate(s, "typescript", &Config{
			TemplateOptions: map[string]interface{}{"server": ""},
		})
		require.NoError(t, err)
		assert.Contains(t, out.Code, "export interface WebrpcStreamWriter<T>")
		assert.Contains(t, out.Code, "options: WebrpcServerOptions = {}")
		assert.NotContains(t, out.Code, "const webrpcJsonResponse")
		assert.NotContains(t, out.Code, "const webrpcSuccessResponse")
		assert.NotContains(t, out.Code, "const webrpcTaggedStatus")
		assert.NotContains(t, out.Code, "status = 200")
	})

	t.Run("mixed schema emits both unary and streaming helpers", func(t *testing.T) {
		s := parseTypeScriptTestSchema(t, `
webrpc = v1
name = mixed
version = v1.0.0
basepath = /rpc

service Events
  - Ping() => (ok: bool)
  - Watch(topic: string) => stream (msg: string)
`)
		out, err := Generate(s, "typescript", &Config{
			TemplateOptions: map[string]interface{}{"server": ""},
		})
		require.NoError(t, err)
		assert.Contains(t, out.Code, "export interface WebrpcStreamWriter<T>")
		assert.Contains(t, out.Code, "options: WebrpcServerOptions = {}")
		assert.Contains(t, out.Code, "const webrpcJsonResponse")
		assert.Contains(t, out.Code, "const webrpcSuccessResponse")
		assert.Contains(t, out.Code, "const webrpcTaggedStatus")
	})

	t.Run("unary-only schema omits streaming helpers and keep-alive option", func(t *testing.T) {
		s := parseTypeScriptTestSchema(t, `
webrpc = v1
name = unary-only
version = v1.0.0
basepath = /rpc

service Events
  - Ping() => (ok: bool)
`)
		out, err := Generate(s, "typescript", &Config{
			TemplateOptions: map[string]interface{}{"server": ""},
		})
		require.NoError(t, err)
		assert.NotContains(t, out.Code, "WebrpcStreamWriter")
		assert.NotContains(t, out.Code, "streamKeepAliveInterval")
		assert.Contains(t, out.Code, "options: WebrpcServerOptions = {}")
		assert.Contains(t, out.Code, "const webrpcJsonResponse")
		assert.Contains(t, out.Code, "const webrpcSuccessResponse")
		assert.Contains(t, out.Code, "const webrpcTaggedStatus")
	})

	t.Run("zero-output stream uses generated response type and does not shadow Record", func(t *testing.T) {
		s := parseTypeScriptTestSchema(t, `
webrpc = v1
name = record-shadow
version = v1.0.0
basepath = /rpc

struct Record
  - id: string

service Events
  - Pulse() => stream ()
`)
		out, err := Generate(s, "typescript", &Config{
			TemplateOptions: map[string]interface{}{"server": ""},
		})
		require.NoError(t, err)
		assert.Contains(t, out.Code, "pulse(ctx: _Context, req: PulseRequest, stream: WebrpcStreamWriter<PulseResponse>): globalThis.Promise<void>")
		assert.NotContains(t, out.Code, "Record<string, never>")
	})
}

// queryOptions and mutationOptions cover the unary methods, not stream methods,
// and the client still imports nothing.
func TestTypeScriptQueryOptions(t *testing.T) {
	const ridl = `
webrpc = v1

name = users
version = v1.0.0
basepath = /rpc

struct User
  - id: uint64

service Users
  - Ping()
  - GetUser(id: uint64) => (user: User)
  - Download(id: uint64) => (data: file)
  - Upload(name: string, data: file) => (id: uint64)
  - Watch(id: uint64) => stream (user: User)
  - stream Feed(id: uint64) => (count: uint64)
`
	out, err := Generate(parseCSharpTestSchema(t, ridl), "typescript", &Config{TemplateOptions: map[string]interface{}{"client": ""}})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"    ping: (headers?: object) => ({\n      queryKey: this.queryKey.ping(),\n      queryFn: ({ signal }: { signal: globalThis.AbortSignal }): globalThis.Promise<PingResponse> => this.ping(headers, signal),",
		// The key and the request share one copy of req.
		"    getUser: (req: GetUserRequest, headers?: object) => {\n      const snapshot = webrpcSnapshot(req)\n      return {\n        queryKey: this.queryKey.getUser(snapshot),\n        queryFn: ({ signal }: { signal: globalThis.AbortSignal }): globalThis.Promise<GetUserResponse> => this.getUser(snapshot, headers, signal),",
		"    getUser: (headers?: object) => ({\n      mutationKey: ['Users', 'getUser'] as const,\n      mutationFn: (req: GetUserRequest): globalThis.Promise<GetUserResponse> => this.getUser(req, headers),",
		"mutationFn: (): globalThis.Promise<PingResponse> => this.ping(headers),",
		// A file method is a mutation, not a query: a downloaded body can be read once.
		"mutationFn: (req: UploadRequest): globalThis.Promise<UploadResponse> => this.upload(req, headers),",
		"mutationFn: (req: DownloadRequest): globalThis.Promise<WebrpcFile> => this.download(req, headers),",
		// Without req, the key is the prefix of every query of the method. Without a bigint
		// in the schema, the key holds the request itself.
		"    getUser: ((req?: GetUserRequest) => req === undefined ? ['Users', 'getUser'] as const : ['Users', 'getUser', req] as const) as {\n      (): readonly ['Users', 'getUser']\n      (req: GetUserRequest): readonly ['Users', 'getUser', GetUserRequest]\n    },",
		"    ping: () => ['Users', 'ping'] as const,",
		// A method that uploads a file has only the prefix key.
		"    upload: () => ['Users', 'upload'] as const,",
		// A failed body read is a WebrpcError too.
		"cause: `res.text(): ${errorText(error)}`},",
		// Reading the thrown value's text can't throw (#692).
		"  try {\n    return globalThis.String(error instanceof globalThis.Error ? error.message : error)\n  } catch {\n    return 'unknown error'\n  }",
		// An abort during the body read passes through unchanged.
		"    if (webrpcIsAbort(error, signal)) throw error\n",
	} {
		if !strings.Contains(out.Code, want) {
			t.Errorf("expected generated TS client to contain %q", want)
		}
	}
	for _, absent := range []string{
		"watch: (req: WatchRequest, headers?: object)", "watch: (headers?: object)",
		"feed: (req: FeedRequest, headers?: object)", "feed: (headers?: object)",
		"upload: (req: UploadRequest, headers?: object)",
		"download: (req: DownloadRequest, headers?: object)",
		"queryKeyReq", "\nimport ",
	} {
		if strings.Contains(out.Code, absent) {
			t.Errorf("generated TS client contains %q", absent)
		}
	}
}

// A query key must survive JSON.stringify, which TanStack Query hashes it with,
// so a schema with bigints converts them in the key.
func TestTypeScriptQueryKeyBigInt(t *testing.T) {
	const ridl = "webrpc = v1\nname = accounts\nversion = v1\nbasepath = /rpc\n" +
		"service Accounts\n  - Ping()\n  - GetBalance(accountId: bigint) => (balance: bigint)\n"
	s := parseTypeScriptTestSchema(t, ridl)

	out, err := Generate(s, "typescript", &Config{TemplateOptions: map[string]interface{}{"client": ""}})
	require.NoError(t, err)
	assert.Contains(t, out.Code, "ping: () => ['Accounts', 'ping'] as const,")
	assert.Contains(t, out.Code, "getBalance: ((req?: GetBalanceRequest) => req === undefined ? ['Accounts', 'getBalance'] as const : ['Accounts', 'getBalance', queryKeyReq(req)] as const) as {\n      (): readonly ['Accounts', 'getBalance']\n      (req: GetBalanceRequest): readonly ['Accounts', 'getBalance', WebrpcQueryKeyReq<GetBalanceRequest>]\n    },")
	// A method that uploads a file has only the prefix key: a file can't be part of a key.
	upload := parseTypeScriptTestSchema(t, ridl+"  - Upload(id: bigint, data: file)\n")
	withUpload, err := Generate(upload, "typescript", &Config{TemplateOptions: map[string]interface{}{"client": ""}})
	require.NoError(t, err)
	assert.Contains(t, withUpload.Code, "    upload: () => ['Accounts', 'upload'] as const,")
	assert.Contains(t, withUpload.Code, "queryKeyReq(req)")
	// When uploads are the only methods with inputs, no key uses queryKeyReq.
	uploadOnly := parseTypeScriptTestSchema(t, "webrpc = v1\nname = files\nversion = v1\nbasepath = /rpc\nservice Files\n  - Upload(id: bigint, data: file)\n")
	onlyUpload, err := Generate(uploadOnly, "typescript", &Config{TemplateOptions: map[string]interface{}{"client": ""}})
	require.NoError(t, err)
	assert.Contains(t, onlyUpload.Code, "    upload: () => ['Files', 'upload'] as const,")
	assert.NotContains(t, onlyUpload.Code, "queryKeyReq")
	assert.Contains(t, out.Code, "const queryKeyReq = <T>(req: T): WebrpcQueryKeyReq<T> => globalThis.JSON.parse(JsonEncode(req))")
	// The request itself keeps its BigInt values.
	// The request copy is req as it is sent: a parse of its JSON encoding.
	assert.Contains(t, out.Code, "const snapshot = webrpcSnapshot(req)")
	assert.Contains(t, out.Code, "const webrpcSnapshot = <T>(req: T): T => globalThis.JSON.parse(JsonEncode(req))")
	assert.Contains(t, out.Code, "queryFn: ({ signal }: { signal: globalThis.AbortSignal }): globalThis.Promise<GetBalanceResponse> => this.getBalance(snapshot, headers, signal),")

	out, err = Generate(s, "typescript", &Config{TemplateOptions: map[string]interface{}{"server": ""}})
	require.NoError(t, err)
	assert.NotContains(t, out.Code, "queryKeyReq")
	assert.NotContains(t, out.Code, "webrpcSnapshot")
	// JsonDecode of a server-only build knows the method shapes too.
	assert.Contains(t, out.Code, "  GetBalanceRequest: { struct: [['accountId', 'bigint']] },\n")

	// No key takes a request here, so the helper would be an unused local.
	outputOnly := parseTypeScriptTestSchema(t, "webrpc = v1\nname = totals\nversion = v1\nbasepath = /rpc\nservice Totals\n  - GetTotal() => (total: bigint)\n")
	out, err = Generate(outputOnly, "typescript", &Config{TemplateOptions: map[string]interface{}{"client": ""}})
	require.NoError(t, err)
	assert.Contains(t, out.Code, "webrpcDecodeResult(data, [['total', 'bigint']]) as GetTotalResponse")
	assert.NotContains(t, out.Code, "queryKeyReq")
	assert.NotContains(t, out.Code, "WebrpcQueryKeyReq")

	// A schema type can't take the name of the emitted helper type. The schema
	// rejects a type named queryKeyReq itself: type names start with upper case.
	taken := parseTypeScriptTestSchema(t, ridl+"struct WebrpcQueryKeyReq\n  - id: uint64\n")
	_, err = Generate(taken, "typescript", &Config{TemplateOptions: map[string]interface{}{"client": ""}})
	require.ErrorContains(t, err, "typescript generator error: the schema struct WebrpcQueryKeyReq collides with a helper of the generated client; rename it")
	// Without the helper, the name is free.
	free := parseTypeScriptTestSchema(t, "webrpc = v1\nname = free\nversion = v1\nbasepath = /rpc\nstruct WebrpcQueryKeyReq\n  - id: uint64\nservice Items\n  - Get(id: uint64)\n")
	_, err = Generate(free, "typescript", &Config{TemplateOptions: map[string]interface{}{"client": ""}})
	require.NoError(t, err)
}

// A method named after a helper of the client class would replace it.
func TestTypeScriptClientHelperNameCollisions(t *testing.T) {
	const header = "webrpc = v1\nname = names\nversion = v1\nbasepath = /rpc\nservice Items\n  - "
	for method, helper := range map[string]string{
		"QueryKey":        "queryKey",
		"QueryOptions":    "queryOptions",
		"MutationOptions": "mutationOptions",
		"queryOptions":    "queryOptions",
	} {
		t.Run(method, func(t *testing.T) {
			s := parseTypeScriptTestSchema(t, header+method+"()\n")
			_, err := Generate(s, "typescript", &Config{TemplateOptions: map[string]interface{}{"client": ""}})
			require.ErrorContains(t, err, "typescript generator error: the method Items."+method+" collides with the "+helper+" helper of the generated client; rename the method")

			// The server has no such helpers.
			_, err = Generate(s, "typescript", &Config{TemplateOptions: map[string]interface{}{"server": ""}})
			require.NoError(t, err)
		})
	}

	// The class's own members are taken too, also for a stream method (#681).
	for method, member := range map[string]string{
		"Fetch":       "fetch",
		"Url":         "url",
		"Hostname":    "hostname",
		"Path":        "path",
		"Constructor": "constructor",
		"fetch":       "fetch",
	} {
		t.Run("member/"+method, func(t *testing.T) {
			for _, signature := range []string{"()\n", "() => stream (id: uint64)\n"} {
				s := parseTypeScriptTestSchema(t, header+method+signature)
				_, err := Generate(s, "typescript", &Config{TemplateOptions: map[string]interface{}{"client": ""}})
				require.ErrorContains(t, err, "typescript generator error: the method Items."+method+" collides with the "+member+" member of the generated client; rename the method")

				// A server has no such members.
				_, err = Generate(s, "typescript", &Config{TemplateOptions: map[string]interface{}{"server": ""}})
				require.NoError(t, err)
			}
		})
	}
	// Names that only start like a member are free.
	s0 := parseTypeScriptTestSchema(t, header+"FetchAll()\n  - UrlFor()\n  - PathOf()\n")
	_, err0 := Generate(s0, "typescript", &Config{TemplateOptions: map[string]interface{}{"client": ""}})
	require.NoError(t, err0)

	// A service of stream methods gets no queryOptions or mutationOptions, so those names are free.
	// queryKey is always there.
	for method, wantErr := range map[string]bool{"QueryOptions": false, "MutationOptions": false, "QueryKey": true} {
		t.Run("stream only/"+method, func(t *testing.T) {
			s := parseTypeScriptTestSchema(t, header+method+"() => stream (id: uint64)\n")
			out, err := Generate(s, "typescript", &Config{TemplateOptions: map[string]interface{}{"client": ""}})
			if wantErr {
				require.ErrorContains(t, err, "the method Items."+method+" collides with the queryKey helper")
				return
			}
			require.NoError(t, err)
			assert.NotContains(t, out.Code, "queryOptions = {")
			assert.NotContains(t, out.Code, "mutationOptions = {")
		})
	}

	// An upload-only service has mutationOptions but no queryOptions.
	s := parseTypeScriptTestSchema(t, header+"QueryOptions(data: file)\n")
	_, err := Generate(s, "typescript", &Config{TemplateOptions: map[string]interface{}{"client": ""}})
	require.NoError(t, err)
	s = parseTypeScriptTestSchema(t, header+"MutationOptions(data: file)\n")
	_, err = Generate(s, "typescript", &Config{TemplateOptions: map[string]interface{}{"client": ""}})
	require.ErrorContains(t, err, "the method Items.MutationOptions collides with the mutationOptions helper")
}

// A route param of a succinct method is read by its Go JSON name (go.tag.json),
// as the Go server reads it, and binds to the field's JSON name; a field left
// out of the JSON encoding is checked but not bound (#716).
func TestTypeScriptServerRestParams(t *testing.T) {
	s := parseTypeScriptTestSchema(t, `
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
`)
	out, err := Generate(s, "typescript", &Config{TemplateOptions: map[string]interface{}{"server": ""}})
	require.NoError(t, err)
	for _, want := range []string{
		"params: [{ name: 'item_id', key: 'id', type: 'uint64', optional: false, list: false }, { name: 'plain', type: 'string', optional: false, list: false }, { name: 'other', type: 'string', optional: true, list: false }, { name: 'secret', key: null, type: 'string', optional: true, list: false }] },",
		"type WebrpcRestParam = { name: string, key?: string | null, type: string, optional: boolean, list: boolean }",
		"for (const { name, key = name, type, optional, list } of route.params) {",
		// A scalar takes the first of repeated values.
		"const values = list ? all : all.slice(0, 1)",
		// A float32 rounds to float32 before the finiteness check.
		"const n = type === 'float32' ? globalThis.Math.fround(globalThis.Number(value)) : globalThis.Number(value)",
		// Every response to HEAD loses its body, also an error.
		"if (rest instanceof globalThis.Response) return head(rest)",
		"return head(webrpcErrorResponse(err))",
		"return head(webrpcErrorResponse(new WebrpcBadMethodError(",
	} {
		assert.Contains(t, out.Code, want)
	}

	// go.tag.json takes any text, and a JSON schema can carry a backslash. A
	// param's name is a string literal, so a quote or a backslash in it is escaped.
	s = parseTypeScriptTestSchema(t, `{
		"webrpc": "v1", "name": "items", "version": "v1.0.0", "basepath": "/rpc",
		"types": [
			{"kind": "struct", "name": "Req", "fields": [
				{"name": "q", "type": "string", "meta": [{"go.tag.json": "it's"}]},
				{"name": "path", "type": "string", "optional": true, "meta": [{"go.tag.json": "a\\b"}]}
			]},
			{"kind": "struct", "name": "Resp", "fields": [{"name": "ok", "type": "bool"}]}
		],
		"services": [{"name": "Items", "methods": [
			{"name": "Search", "succinct": true, "routes": [{"verb": "GET", "path": "/search"}],
				"inputs": [{"name": "req", "type": "Req"}], "outputs": [{"name": "resp", "type": "Resp"}]}
		]}]
	}`)
	out, err = Generate(s, "typescript", &Config{TemplateOptions: map[string]interface{}{"server": ""}})
	require.NoError(t, err)
	assert.Contains(t, out.Code, `params: [{ name: 'it\'s', key: 'q', type: 'string', optional: false, list: false }, { name: 'a\\b', key: 'path', type: 'string', optional: true, list: false }] },`)
}

// A JSON schema can declare what RIDL can't: a succinct method without an
// input, without an output, or without both.
func TestTypeScriptSuccinctWithoutInputOrOutput(t *testing.T) {
	s, err := schema.ParseSchemaJSON([]byte(`{
		"webrpc": "v1", "name": "t", "version": "v1.0.0", "basepath": "/rpc",
		"types": [
			{"kind": "struct", "name": "In", "fields": [{"name": "n", "type": "uint32"}]},
			{"kind": "struct", "name": "Out", "fields": [{"name": "n", "type": "uint32"}]}
		],
		"services": [{"name": "Svc", "methods": [
			{"name": "Fire", "succinct": true, "inputs": [{"name": "in", "type": "In"}], "outputs": []},
			{"name": "Poll", "succinct": true, "inputs": [], "outputs": [{"name": "out", "type": "Out"}]},
			{"name": "Ping", "succinct": true, "inputs": [], "outputs": []},
			{"name": "Export", "succinct": true, "inputs": [], "outputs": [{"name": "data", "type": "file"}]}
		]}]
	}`))
	require.NoError(t, err)

	client, err := Generate(s, "typescript", &Config{TemplateOptions: map[string]interface{}{"client": ""}})
	require.NoError(t, err)
	for _, want := range []string{
		// The interface and the class agree.
		"  fire(req: In, headers?: object, signal?: globalThis.AbortSignal): globalThis.Promise<{}>\n",
		"  poll(headers?: object, signal?: globalThis.AbortSignal): globalThis.Promise<Out>\n",
		"  ping(headers?: object, signal?: globalThis.AbortSignal): globalThis.Promise<{}>\n",
		"  fire = (req: In, headers?: object, signal?: globalThis.AbortSignal): globalThis.Promise<{}> => {",
		"  poll = (headers?: object, signal?: globalThis.AbortSignal): globalThis.Promise<Out> => {",
		"  ping = (headers?: object, signal?: globalThis.AbortSignal): globalThis.Promise<{}> => {",
		// Without an output the body decodes against none: the result is {}, also for an empty body.
		"      return buildResponse(res, true, signal).then(data => webrpcDecodeResult(data, []) as {})\n",
		"mutationFn: (req: In): globalThis.Promise<{}> => this.fire(req, headers),",
		"    poll: () => ['Svc', 'poll'] as const,",
	} {
		assert.Contains(t, client.Code, want)
	}
	assert.NotContains(t, client.Code, "JsonDecode<>")
	// Only a method with a succinct output passes its body through as it is.
	assert.Contains(t, client.Code, "      return buildResponse(res, false, signal, true).then(data => webrpcDecode(")
	assert.Equal(t, 1, strings.Count(client.Code, "signal, true)"))

	server, err := Generate(s, "typescript", &Config{TemplateOptions: map[string]interface{}{"server": ""}})
	require.NoError(t, err)
	for _, want := range []string{
		"  fire(ctx: _Context, req: In): globalThis.Promise<{}>\n",
		"  poll(ctx: _Context, req: {}): globalThis.Promise<Out>\n",
		"  ping(ctx: _Context, req: {}): globalThis.Promise<{}>\n",
		"  export(ctx: _Context, req: {}): globalThis.Promise<globalThis.Blob | globalThis.File>\n",
	} {
		assert.Contains(t, server.Code, want)
	}
}

// The client's guards, as in the JavaScript client (#688): a success body that
// is not a JSON object is a bad response unless the method is succinct with an
// output, a caller's header can't double one the client sets, and a fetch that
// throws synchronously rejects.
func TestTypeScriptClientGuards(t *testing.T) {
	s := parseTypeScriptTestSchema(t, `webrpc = v1

name = guards
version = v1.0.0
basepath = /rpc

struct User
  - id: uint64

service Users
  - Ping()
  - GetUser(id: uint64) => (user: User)
  - Find(User) => (User)
  - Upload(data: file) => (id: uint64)
  - List(after: uint64) => (users: []User)
    + GET /users
`)
	out, err := Generate(s, "typescript", &Config{TemplateOptions: map[string]interface{}{"client": ""}})
	require.NoError(t, err)
	for _, want := range []string{
		"cause: `expected a JSON object: response text: ${text}`},",
		// Only a succinct method with an output takes any JSON value; the others
		// decode against their own outputs.
		"      return buildResponse(res, true, signal).then(data => webrpcDecodeResult(data, []) as PingResponse)\n",
		"      return buildResponse(res, false, signal).then(data => webrpcDecodeResult(data, [['user', 'User']]) as GetUserResponse)\n",
		"      return buildResponse(res, false, signal, true).then(data => webrpcDecode(",
		// Every request's headers go through webrpcHeaders.
		"const reqHeaders = webrpcHeaders(headers, { 'Content-Type': 'application/json', [WebrpcHeader]: WebrpcHeaderValue })",
		"const reqHeaders = webrpcHeaders(headers, { [WebrpcHeader]: WebrpcHeaderValue })",
		"headers: webrpcHeaders(headers, own),",
		"this.fetch = (input: globalThis.RequestInfo, init?: globalThis.RequestInit) => new globalThis.Promise((resolve) => resolve(fetch(input, init)))",
	} {
		assert.Contains(t, out.Code, want)
	}
	assert.NotContains(t, out.Code, "...headers")
	// The object guard is there once.
	assert.Equal(t, 1, strings.Count(out.Code, "expected a JSON object: response text"))

	out, err = Generate(s, "typescript", &Config{TemplateOptions: map[string]interface{}{"client": "", "webrpcHeader": "false"}})
	require.NoError(t, err)
	assert.Contains(t, out.Code, "const reqHeaders = webrpcHeaders(headers, { 'Content-Type': 'application/json' })")
	assert.Contains(t, out.Code, "const reqHeaders = webrpcHeaders(headers, {})")
	assert.Contains(t, out.Code, "const own: { [name: string]: string } = {}")
}

// An error object without a status of its own takes the HTTP status of the
// response, not the error class's default (#687).
func TestTypeScriptClientErrorStatus(t *testing.T) {
	s := parseTypeScriptTestSchema(t, "webrpc = v1\nname = t\nversion = v1\nbasepath = /rpc\nservice Svc\n  - Ping()\n")
	out, err := Generate(s, "typescript", &Config{TemplateOptions: map[string]interface{}{"client": ""}})
	require.NoError(t, err)
	assert.Contains(t, out.Code, "throw (webrpcErrorByCode[code] || WebrpcError).new(typeof data.status === 'number' ? data : { ...data, status: res.status })")
}

// One abort rule at every stage (#684): a unary call rethrows an abort as it is,
// and a stream's onError always gets a WebrpcError.
func TestTypeScriptClientAborts(t *testing.T) {
	s := parseTypeScriptTestSchema(t, "webrpc = v1\nname = t\nversion = v1\nbasepath = /rpc\nservice Svc\n  - Ping()\n  - Watch() => stream (n: uint32)\n")
	out, err := Generate(s, "typescript", &Config{TemplateOptions: map[string]interface{}{"client": ""}})
	require.NoError(t, err)
	for _, want := range []string{
		// The reason by identity first, and a WebrpcError that is not the reason is never an abort.
		"  if (signal?.aborted && globalThis.Object.is(error, signal.reason)) return true\n  return !(error instanceof WebrpcError) && error?.name === 'AbortError'\n",
		// The fetch stage and the body read share the rule.
		"      if (webrpcIsAbort(error, signal)) throw error\n      throw WebrpcRequestFailedError.new({ cause: `fetch(): ${errorText(error)}` })",
		"    if (webrpcIsAbort(error, signal)) throw error\n",
		// Streams: the fetch stage, the body of an error response and the read loop.
		"        sseFetchError(error, options, _fetch, abortSignal)",
		"        sseAbortError(error, options.onError)",
		"                sseAbortError(error, onError, res.status)",
		"                if (sseAborted(error, signal)) {\n                    sseAbortError(error, onError)\n                } else {",
		"    if (!signal?.aborted) return false\n    if (globalThis.Object.is(error, signal.reason)) return true\n    return !(error instanceof WebrpcError) && error?.name === 'AbortError'\n",
	} {
		assert.Contains(t, out.Code, want)
	}
	// No raw error reaches onError.
	assert.NotContains(t, out.Code, "options.onError(error, _fetch)")
	assert.NotContains(t, out.Code, "error instanceof DOMException")
}

// A JSON schema can give a succinct method an input or an output that is no
// struct. Its type is rendered as a TypeScript type, not as the webrpc type name.
func TestTypeScriptSuccinctNonStructTypes(t *testing.T) {
	s, err := schema.ParseSchemaJSON([]byte(`{
		"webrpc": "v1", "name": "t", "version": "v1.0.0", "basepath": "/rpc",
		"types": [],
		"services": [{"name": "Svc", "methods": [
			{"name": "Count", "succinct": true, "inputs": [], "outputs": [{"name": "n", "type": "uint32"}]},
			{"name": "Tags", "succinct": true, "inputs": [], "outputs": [{"name": "tags", "type": "[]string"}]},
			{"name": "Double", "succinct": true, "inputs": [{"name": "n", "type": "uint32"}], "outputs": [{"name": "n", "type": "map<string,bool>"}]}
		]}]
	}`))
	require.NoError(t, err)

	client, err := Generate(s, "typescript", &Config{TemplateOptions: map[string]interface{}{"client": ""}})
	require.NoError(t, err)
	for _, want := range []string{
		"  count(headers?: object, signal?: globalThis.AbortSignal): globalThis.Promise<number>\n",
		"  count = (headers?: object, signal?: globalThis.AbortSignal): globalThis.Promise<number> => {",
		"      return buildResponse(res, false, signal, true).then(data => webrpcDecode('uint32', data, 'response') as number)\n",
		"  tags = (headers?: object, signal?: globalThis.AbortSignal): globalThis.Promise<globalThis.Array<string>> => {",
		"  double = (req: number, headers?: object, signal?: globalThis.AbortSignal): globalThis.Promise<{[key: string]: boolean}> => {",
		"    double: ((req?: number) => req === undefined ? ['Svc', 'double'] as const : ['Svc', 'double', req] as const) as {",
		"      (req: number): readonly ['Svc', 'double', number]",
		"mutationFn: (req: number): globalThis.Promise<{[key: string]: boolean}> => this.double(req, headers),",
	} {
		assert.Contains(t, client.Code, want)
	}

	server, err := Generate(s, "typescript", &Config{TemplateOptions: map[string]interface{}{"server": ""}})
	require.NoError(t, err)
	for _, want := range []string{
		"  count(ctx: _Context, req: {}): globalThis.Promise<number>\n",
		"  tags(ctx: _Context, req: {}): globalThis.Promise<globalThis.Array<string>>\n",
		"  double(ctx: _Context, req: number): globalThis.Promise<{[key: string]: boolean}>\n",
	} {
		assert.Contains(t, server.Code, want)
	}
	for _, code := range []string{client.Code, server.Code} {
		assert.NotContains(t, code, "<uint32>")
		assert.NotContains(t, code, ": uint32")
		assert.NotContains(t, code, "<[]string>")
	}
}

// The stream read loop (#712): a bad line ends the stream with one error, the
// idle timer is always cleared, and a timeout cancels the reader.
func TestTypeScriptClientStreamReadLoop(t *testing.T) {
	s := parseTypeScriptTestSchema(t, "webrpc = v1\nname = t\nversion = v1\nbasepath = /rpc\nservice Svc\n  - Watch() => stream (n: uint32)\n")
	out, err := Generate(s, "typescript", &Config{TemplateOptions: map[string]interface{}{"client": ""}})
	require.NoError(t, err)
	for _, want := range []string{
		// A bad line: one error, then the loop returns before onMessage.
		"cause: `JSON.parse(): ${errorText(error)}: stream line: ${line}`,\n                        }),\n                        retryFetch\n                    )\n                    return\n",
		"throw new globalThis.Error(\"expected a JSON object\")",
		// The timer is cleared however the loop ends, and an early end cancels the body.
		"    } finally {\n        globalThis.clearTimeout(idleTimer)\n        // Reading stopped before the end: release the connection.\n        if (!done) reader.cancel().catch(() => {})\n    }",
		// The timeout cancels the reader, so the pending read ends and the cause is the timeout.
		"            timedOut = true\n            reader.cancel().catch(() => {})\n        }, sseIdleTimeout)",
		// Every read starts the idle timer again; no clock is read.
		"                restartIdle()\n                // At the end, flush the decoder too",
		"if (timedOut) throw new globalThis.Error(\"Timeout, no data or heartbeat received\")",
	} {
		assert.Contains(t, out.Code, want)
	}
	assert.NotContains(t, out.Code, "reader.releaseLock()")
	assert.NotContains(t, out.Code, "setInterval")
	assert.NotContains(t, out.Code, "Date.now()")
	// A stream cut off mid-line reports the size of the partial line, not its text.
	assert.NotContains(t, out.Code, "mid-line: ${buffer}")
}

// A routed call sends a go.tag.json field under that name in the path and the
// query, the key the Go server reads (#716). The map names only the fields
// whose key differs from their JSON name.
func TestTypeScriptClientRestWireNames(t *testing.T) {
	s := parseTypeScriptTestSchema(t, `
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
  - both?: string
    + json = a
    + go.tag.json = b
  - hidden?: string
    + json = -
    + go.tag.json = secret

struct Plain
  - id: uint64

struct Resp
  - ok: bool

service Items
  - Get(Req) => (Resp)
      + GET /items/{item_id}
  - Put(Req) => (Resp)
      + PUT /items/{item_id}
  - Find(Plain) => (Resp)
      + GET /plain/{id}
  - List(after: uint64) => (ok: bool)
      + GET /items
`)
	out, err := Generate(s, "typescript", &Config{TemplateOptions: map[string]interface{}{"client": ""}})
	require.NoError(t, err)
	for _, want := range []string{
		"...createHttpRestRequest(this.hostname, 'GET', '/rpc/items/{item_id}', false, req, headers, signal, { 'id': 'item_id', 'a': 'b' })).then((res) => {",
		"...createHttpRestRequest(this.hostname, 'PUT', '/rpc/items/{item_id}', true, req, headers, signal, { 'id': 'item_id', 'a': 'b' })).then((res) => {",
		// Nothing to map: the call is as before.
		"...createHttpRestRequest(this.hostname, 'GET', '/rpc/plain/{id}', false, req, headers, signal)).then((res) => {",
		"...createHttpRestRequest(this.hostname, 'GET', '/rpc/items', false, req, headers, signal)).then((res) => {",
		"wire: { [field: string]: string } = {}): [string, object] => {",
		"fields[globalThis.Object.prototype.hasOwnProperty.call(wire, name) ? wire[name]! : name] = value",
	} {
		assert.Contains(t, out.Code, want)
	}

	// go.tag.json takes any text, and a JSON schema can carry a backslash. The
	// map's names are string literals, so a quote or a backslash in one is escaped.
	s = parseTypeScriptTestSchema(t, `{
		"webrpc": "v1", "name": "items", "version": "v1.0.0", "basepath": "/rpc",
		"types": [
			{"kind": "struct", "name": "Req", "fields": [
				{"name": "q", "type": "string", "meta": [{"go.tag.json": "it's"}]},
				{"name": "path", "type": "string", "optional": true, "meta": [{"go.tag.json": "a\\b"}]}
			]},
			{"kind": "struct", "name": "Resp", "fields": [{"name": "ok", "type": "bool"}]}
		],
		"services": [{"name": "Items", "methods": [
			{"name": "Search", "succinct": true, "routes": [{"verb": "GET", "path": "/search"}],
				"inputs": [{"name": "req", "type": "Req"}], "outputs": [{"name": "resp", "type": "Resp"}]}
		]}]
	}`)
	out, err = Generate(s, "typescript", &Config{TemplateOptions: map[string]interface{}{"client": ""}})
	require.NoError(t, err)
	assert.Contains(t, out.Code, `headers, signal, { 'q': 'it\'s', 'path': 'a\\b' })).then((res) => {`)
}

func TestTypeScriptGeneratedNames(t *testing.T) {
	const header = "webrpc = v1\nname = names\nversion = v1\nbasepath = /rpc\n"
	service := "\nservice Store\n  - Get()\n"
	for _, tc := range []struct{ decl, mode, want string }{
		{"error 1000 Missing \"missing\" HTTP 404\nstruct MissingError" + service, "client", "schema struct MissingError collides with the class of schema error Missing"},
		{"type WebrpcServerOptions: string" + service, "server", "schema alias WebrpcServerOptions collides with a generated helper"},
		{"type WebrpcServerOptions: string" + service, "client", ""},
		{"type WebrpcField: string" + service, "server", "schema alias WebrpcField collides with a generated helper"},
		{"struct WebrpcShape" + service, "server", "schema struct WebrpcShape collides with a generated helper"},
		{"type WebrpcField: bigint\nstruct WebrpcShape" + service, "client", ""},
		{"type WebrpcField: bigint\nstruct WebrpcShape" + service, "", ""},
		{"type WebrpcQueryKeyReq: string\nservice Echo\n  - Read(v: any)", "client", ""},
		{"type WebrpcHeader: string" + service, "client", ""},
		{"struct VersionFromHeader" + service, "server", ""},
		{"enum WebrpcHeader: string\n  - First" + service, "client", "schema enum WebrpcHeader collides with a generated helper"},
		{"service VersionFromHeader\n  - Get()", "client", "schema service VersionFromHeader collides with a generated helper"},
		{"service Store\n  - Put(json: file)", "client", ""},
		{"service Store\n  - Put(json: file)", "server", "file argument json of Store.Put collides with the multipart \"json\" part"},
		{"service Store\n  - Put(json: file)", "", ""},
	} {
		s := parseTypeScriptTestSchema(t, header+tc.decl+"\n")
		opts := map[string]any{}
		if tc.mode != "" {
			opts[tc.mode] = ""
		}
		_, err := Generate(s, "typescript", &Config{TemplateOptions: opts})
		if tc.want == "" {
			require.NoError(t, err)
		} else {
			require.ErrorContains(t, err, tc.want)
		}
	}
}

func TestTypeScriptQuotedSchemaStrings(t *testing.T) {
	s := parseTypeScriptTestSchema(t, `{
		"webrpc":"v1","name":"labels","version":"v1","basepath":"/rpc",
		"types":[{"kind":"enum","name":"Label","type":"string","fields":[
			{"name":"Desk","value":"today's\\tags\nnext"}
		]}],
		"services":[{"name":"Labels","methods":[{"name":"Echo","inputs":[
			{"name":"user's label","type":"Label"}],"outputs":[{"name":"value","type":"Label"}]
		}]}]
	}`)
	for _, style := range []string{"enum", "union"} {
		out, err := Generate(s, "typescript", &Config{TemplateOptions: map[string]any{
			"client": "", "server": "", "enumStyle": style,
		}})
		require.NoError(t, err)
		require.Contains(t, out.Code, `'today\'s\\tags\nnext'`)
		require.Contains(t, out.Code, `'user\'s label': Label`)
	}
}

// Generated TypeScript has no trailing whitespace, also on blank lines between
// a server's cases and around the stream helpers.
func TestTypeScriptNoTrailingWhitespace(t *testing.T) {
	s := parseTypeScriptTestSchema(t, `webrpc = v1

name = spaces
version = v1.0.0
basepath = /rpc

struct Item
  - id: uint64

service Items
  - Get(id: uint64) => (item: Item)
  - Put(item: Item) => (item: Item)
  - Watch() => stream (item: Item)
`)
	out, err := Generate(s, "typescript", &Config{TemplateOptions: map[string]interface{}{"client": "", "server": ""}})
	require.NoError(t, err)
	for i, line := range strings.Split(out.Code, "\n") {
		if strings.TrimRight(line, " \t") != line {
			t.Errorf("line %d has trailing whitespace: %q", i+1, line)
		}
	}
}
