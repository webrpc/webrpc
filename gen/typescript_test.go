package gen

import (
	"encoding/json"
	"os"
	"os/exec"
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
	if rawOpts := os.Getenv("WEBRPC_TEST_TS_OPTS"); rawOpts != "" {
		var opts map[string]any
		if err := json.Unmarshal([]byte(rawOpts), &opts); err != nil {
			t.Fatal(err)
		}
		_, err := Generate(parseTypeScriptTestSchema(t, os.Getenv("WEBRPC_TEST_TS_SCHEMA")), "typescript", &Config{
			TemplateOptions: opts,
		})
		if err != nil {
			t.Fatal(err)
		}
		return
	}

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
				opts, err := json.Marshal(map[string]any{mode: ""})
				require.NoError(t, err)

				cmd := exec.Command(os.Args[0], "-test.run=^TestTypeScriptStreamGenerationErrors$")
				cmd.Env = append(os.Environ(), "WEBRPC_TEST_TS_OPTS="+string(opts), "WEBRPC_TEST_TS_SCHEMA="+tc.schema)
				out, err := cmd.CombinedOutput()

				exitErr, ok := err.(*exec.ExitError)
				if !ok || exitErr.ExitCode() != 1 {
					t.Fatalf("expected exit code 1, got %v:\n%s", err, out)
				}
				assert.Contains(t, string(out), tc.want)
			})
		}
	}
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
		assert.Contains(t, out.Code, "options?: WebrpcServerOptions")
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
		assert.Contains(t, out.Code, "options?: WebrpcServerOptions")
		assert.Contains(t, out.Code, "const webrpcJsonResponse")
		assert.Contains(t, out.Code, "const webrpcSuccessResponse")
		assert.Contains(t, out.Code, "const webrpcTaggedStatus")
	})

	t.Run("unary-only schema omits streaming helpers and options", func(t *testing.T) {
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
		assert.NotContains(t, out.Code, "options?: WebrpcServerOptions")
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
		assert.Contains(t, out.Code, "pulse(ctx: Context, req: PulseRequest, stream: WebrpcStreamWriter<PulseResponse>): Promise<void>")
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
		"    ping: (headers?: object) => ({\n      queryKey: this.queryKey.ping(),\n      queryFn: ({ signal }: { signal: AbortSignal }): Promise<PingResponse> => this.ping(headers, signal),",
		"    getUser: (req: GetUserRequest, headers?: object) => ({\n      queryKey: this.queryKey.getUser(req),\n      queryFn: ({ signal }: { signal: AbortSignal }): Promise<GetUserResponse> => this.getUser(req, headers, signal),",
		"queryFn: ({ signal }: { signal: AbortSignal }): Promise<WebrpcFile> => this.download(req, headers, signal),",
		"    getUser: (headers?: object) => ({\n      mutationKey: ['Users', 'getUser'] as const,\n      mutationFn: (req: GetUserRequest): Promise<GetUserResponse> => this.getUser(req, headers),",
		"mutationFn: (): Promise<PingResponse> => this.ping(headers),",
		// An upload is a mutation, not a query.
		"mutationFn: (req: UploadRequest): Promise<UploadResponse> => this.upload(req, headers),",
		// Without a bigint in the schema, the key holds the request itself.
		"getUser: (req: GetUserRequest) => ['Users', 'getUser', req] as const,",
	} {
		if !strings.Contains(out.Code, want) {
			t.Errorf("expected generated TS client to contain %q", want)
		}
	}
	for _, absent := range []string{
		"watch: (req: WatchRequest, headers?: object)", "watch: (headers?: object)",
		"feed: (req: FeedRequest, headers?: object)", "feed: (headers?: object)",
		"upload: (req: UploadRequest, headers?: object)",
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
	assert.Contains(t, out.Code, "getBalance: (req: GetBalanceRequest) => ['Accounts', 'getBalance', queryKeyReq(req)] as const,")
	assert.Contains(t, out.Code, "const queryKeyReq = <T>(req: T): WebrpcQueryKeyReq<T> => JSON.parse(JsonEncode(req))")
	// The request itself keeps its BigInt values.
	assert.Contains(t, out.Code, "queryFn: ({ signal }: { signal: AbortSignal }): Promise<GetBalanceResponse> => this.getBalance(req, headers, signal),")

	out, err = Generate(s, "typescript", &Config{TemplateOptions: map[string]interface{}{"server": ""}})
	require.NoError(t, err)
	assert.NotContains(t, out.Code, "queryKeyReq")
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
}
