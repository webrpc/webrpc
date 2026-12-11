package gen

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/webrpc/webrpc/schema"
)

// TestSuccinctEmptyInputsOrOutputs verifies that JSON-schema methods with
// succinct: true and missing inputs, missing outputs, or neither generate and
// compile cleanly for Go (client + server) and C# clients (issue #694).
func TestSuccinctEmptyInputsOrOutputs(t *testing.T) {
	cases := []struct {
		name   string
		method string
		wantGo []string
		wantCS []string
	}{
		{
			name:   "no outputs",
			method: `{"name":"Send","succinct":true,"inputs":[{"name":"req","type":"Req"}],"outputs":[]}`,
			wantGo: []string{
				"func (c *exampleClient) Send(ctx context.Context, req Req) error {",
				"doHTTPRequest(ctx, c.client, c.urls[0], req, nil)",
				"serveSendJSON(ctx context.Context, w http.ResponseWriter, r *http.Request) {",
			},
			wantCS: []string{
				"global::System.Threading.Tasks.Task SendAsync(global::Example.Req request, global::System.Threading.CancellationToken cancellationToken = default)",
				"var __json = global::Example.WebrpcJson.Serialize(request);",
				"await global::Example.WebrpcHttp.CallAsync(_httpClient, __request, cancellationToken).ConfigureAwait(false);",
			},
		},
		{
			name:   "no inputs",
			method: `{"name":"Fetch","succinct":true,"inputs":[],"outputs":[{"name":"resp","type":"Resp"}]}`,
			wantGo: []string{
				"func (c *exampleClient) Fetch(ctx context.Context) (*Resp, error) {",
				"doHTTPRequest(ctx, c.client, c.urls[0], nil, &out)",
				"serveFetchJSON(ctx context.Context, w http.ResponseWriter, r *http.Request) {",
				"respPayload := ret0",
			},
			wantCS: []string{
				"global::System.Threading.Tasks.Task<global::Example.Resp> FetchAsync(global::System.Threading.CancellationToken cancellationToken = default)",
				`var __json = "{}";`,
				"return await global::Example.WebrpcHttp.CallAsync<global::Example.Resp>(_httpClient, __request, false, cancellationToken).ConfigureAwait(false);",
			},
		},
		{
			name:   "neither inputs nor outputs",
			method: `{"name":"Ping","succinct":true,"inputs":[],"outputs":[]}`,
			wantGo: []string{
				"func (c *exampleClient) Ping(ctx context.Context) error {",
				"doHTTPRequest(ctx, c.client, c.urls[0], nil, nil)",
				"servePingJSON(ctx context.Context, w http.ResponseWriter, r *http.Request) {",
			},
			wantCS: []string{
				"global::System.Threading.Tasks.Task PingAsync(global::System.Threading.CancellationToken cancellationToken = default)",
				`var __json = "{}";`,
				"await global::Example.WebrpcHttp.CallAsync(_httpClient, __request, cancellationToken).ConfigureAwait(false);",
			},
		},
		{
			name:   "no inputs with struct alias output",
			method: `{"name":"FetchAlias","succinct":true,"inputs":[],"outputs":[{"name":"resp","type":"RespAlias"}]}`,
			wantGo: []string{
				"func (c *exampleClient) FetchAlias(ctx context.Context) (RespAlias, error) {",
				"serveFetchAliasJSON(ctx context.Context, w http.ResponseWriter, r *http.Request) {",
			},
			wantCS: []string{
				"global::System.Threading.Tasks.Task<global::Example.Resp> FetchAliasAsync(global::System.Threading.CancellationToken cancellationToken = default)",
				"return await global::Example.WebrpcHttp.CallAsync<global::Example.Resp>(_httpClient, __request, false, cancellationToken).ConfigureAwait(false);",
			},
		},
		{
			name:   "list output",
			method: `{"name":"ListTags","succinct":true,"inputs":[],"outputs":[{"name":"tags","type":"[]string"}]}`,
			wantGo: []string{
				"func (c *exampleClient) ListTags(ctx context.Context) ([]string, error) {",
				"serveListTagsJSON(ctx context.Context, w http.ResponseWriter, r *http.Request) {",
			},
			wantCS: []string{
				"global::System.Threading.Tasks.Task<global::System.Collections.Generic.List<string>> ListTagsAsync(global::System.Threading.CancellationToken cancellationToken = default)",
				"return await global::Example.WebrpcHttp.CallAsync<global::System.Collections.Generic.List<string>>(_httpClient, __request, false, cancellationToken).ConfigureAwait(false);",
			},
		},
		{
			name:   "map output",
			method: `{"name":"GetCounts","succinct":true,"inputs":[],"outputs":[{"name":"counts","type":"map<string,int32>"}]}`,
			wantGo: []string{
				"func (c *exampleClient) GetCounts(ctx context.Context) (map[string]int32, error) {",
				"serveGetCountsJSON(ctx context.Context, w http.ResponseWriter, r *http.Request) {",
			},
			wantCS: []string{
				"global::System.Threading.Tasks.Task<global::System.Collections.Generic.Dictionary<string, int>> GetCountsAsync(global::System.Threading.CancellationToken cancellationToken = default)",
				"return await global::Example.WebrpcHttp.CallAsync<global::System.Collections.Generic.Dictionary<string, int>>(_httpClient, __request, false, cancellationToken).ConfigureAwait(false);",
			},
		},
		{
			name:   "list alias output",
			method: `{"name":"ListTagAlias","succinct":true,"inputs":[],"outputs":[{"name":"tags","type":"StringList"}]}`,
			wantGo: []string{
				"func (c *exampleClient) ListTagAlias(ctx context.Context) (StringList, error) {",
			},
			wantCS: []string{
				"return await global::Example.WebrpcHttp.CallAsync<global::System.Collections.Generic.List<string>>(_httpClient, __request, false, cancellationToken).ConfigureAwait(false);",
			},
		},
		{
			name:   "map alias output",
			method: `{"name":"GetCountAlias","succinct":true,"inputs":[],"outputs":[{"name":"counts","type":"IntMap"}]}`,
			wantGo: []string{
				"func (c *exampleClient) GetCountAlias(ctx context.Context) (IntMap, error) {",
			},
			wantCS: []string{
				"return await global::Example.WebrpcHttp.CallAsync<global::System.Collections.Generic.Dictionary<string, int>>(_httpClient, __request, false, cancellationToken).ConfigureAwait(false);",
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw := `{
				"webrpc": "v1",
				"name": "example",
				"version": "v1.0.0",
				"basepath": "/rpc",
				"types": [
					{"kind": "struct", "name": "Req", "fields": [{"name": "id", "type": "uint64"}]},
					{"kind": "struct", "name": "Resp", "fields": [{"name": "ok", "type": "bool"}]},
					{"kind": "alias", "name": "RespAlias", "type": "Resp"},
					{"kind": "alias", "name": "StringList", "type": "[]string"},
					{"kind": "alias", "name": "IntMap", "type": "map<string,int32>"}
				],
				"services": [
					{"name": "Example", "methods": [` + tc.method + `]}
				]
			}`
			proto, err := schema.ParseSchemaJSON([]byte(raw))
			if err != nil {
				t.Fatalf("parse: %v", err)
			}

			goOut, err := Generate(proto, "golang", &Config{
				RefreshCache:    true,
				TemplateOptions: map[string]any{"pkg": "proto", "client": "", "server": ""},
			})
			if err != nil {
				t.Fatalf("generate golang: %v", err)
			}
			for _, want := range tc.wantGo {
				if !strings.Contains(goOut.Code, want) {
					t.Errorf("Go output missing %q", want)
				}
			}

			// Compile generated Go client + server together in a temp module.
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/succincttest\n\ngo 1.25\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "api.gen.go"), []byte(goOut.Code), 0o644); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command("go", "build", "./...")
			cmd.Dir = dir
			cmd.Env = append(os.Environ(), "GOWORK=off")
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("generated Go client+server failed to compile: %v\n%s\n\n%s", err, out, goOut.Code)
			}

			csOut, err := Generate(proto, "csharp", &Config{
				RefreshCache:    true,
				TemplateOptions: map[string]any{"client": "", "namespace": "Example"},
			})
			if err != nil {
				t.Fatalf("generate csharp: %v", err)
			}
			for _, want := range tc.wantCS {
				if !strings.Contains(csOut.Code, want) {
					t.Errorf("C# client missing %q", want)
				}
			}
		})
	}
}

// TestCSharpSuccinctNonStructOutputError verifies that the C# generator
// rejects succinct methods whose output is not a struct type (since
// CallAsync<T> and ReadStreamAsync<T> constrain T : class, new()).
func TestCSharpSuccinctNonStructOutputError(t *testing.T) {
	cases := []struct {
		name    string
		method  string
		wantErr string
	}{
		{
			name:    "scalar bool output without input",
			method:  `{"name":"Check","succinct":true,"inputs":[],"outputs":[{"name":"ok","type":"bool"}]}`,
			wantErr: "csharp generator error: succinct method Example.Check output must be a struct, list, or map type (got bool)",
		},
		{
			name:    "scalar string output with input",
			method:  `{"name":"Greet","succinct":true,"inputs":[{"name":"req","type":"Req"}],"outputs":[{"name":"msg","type":"string"}]}`,
			wantErr: "csharp generator error: succinct method Example.Greet output must be a struct, list, or map type (got string)",
		},
		{
			name:    "enum output",
			method:  `{"name":"GetKind","succinct":true,"inputs":[],"outputs":[{"name":"kind","type":"Kind"}]}`,
			wantErr: "csharp generator error: succinct method Example.GetKind output must be a struct, list, or map type (got Kind)",
		},
		{
			name:    "byte slice output",
			method:  `{"name":"GetBytes","succinct":true,"inputs":[],"outputs":[{"name":"data","type":"[]byte"}]}`,
			wantErr: "csharp generator error: succinct method Example.GetBytes output must be a struct, list, or map type (got []byte)",
		},
		{
			name:    "uint8 slice output",
			method:  `{"name":"GetUint8s","succinct":true,"inputs":[],"outputs":[{"name":"data","type":"[]uint8"}]}`,
			wantErr: "csharp generator error: succinct method Example.GetUint8s output must be a struct, list, or map type (got []uint8)",
		},
		{
			name:    "byte alias slice output",
			method:  `{"name":"GetOctets","succinct":true,"inputs":[],"outputs":[{"name":"data","type":"[]Octet"}]}`,
			wantErr: "csharp generator error: succinct method Example.GetOctets output must be a struct, list, or map type (got []Octet)",
		},
		{
			name:    "alias of byte slice output",
			method:  `{"name":"GetBlob","succinct":true,"inputs":[],"outputs":[{"name":"data","type":"Blob"}]}`,
			wantErr: "csharp generator error: succinct method Example.GetBlob output must be a struct, list, or map type (got Blob)",
		},
		{
			name:    "scalar stream output",
			method:  `{"name":"Watch","succinct":true,"streamOutput":true,"inputs":[],"outputs":[{"name":"ok","type":"bool"}]}`,
			wantErr: "csharp generator error: succinct method Example.Watch output must be a struct, list, or map type (got bool)",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw := `{
				"webrpc": "v1",
				"name": "example",
				"version": "v1.0.0",
				"basepath": "/rpc",
				"types": [
					{"kind": "struct", "name": "Req", "fields": [{"name": "id", "type": "uint64"}]},
					{"kind": "enum", "name": "Kind", "type": "string", "fields": [{"name": "A", "value": "a"}]},
					{"kind": "alias", "name": "Octet", "type": "byte"},
					{"kind": "alias", "name": "Blob", "type": "[]byte"}
				],
				"services": [
					{"name": "Example", "methods": [` + tc.method + `]}
				]
			}`
			proto, err := schema.ParseSchemaJSON([]byte(raw))
			if err != nil {
				t.Fatalf("parse: %v", err)
			}
			_, err = Generate(proto, "csharp", &Config{
				RefreshCache:    true,
				TemplateOptions: map[string]any{"client": "", "namespace": "Example"},
			})
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.wantErr)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("expected error %q, got:\n%v", tc.wantErr, err)
			}
		})
	}
}
