package gen

import (
	"fmt"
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
					{"kind": "alias", "name": "RespAlias", "type": "Resp"}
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
	if raw := os.Getenv("WEBRPC_TEST_CS_SUCCINCT_SCHEMA"); raw != "" {
		proto, err := schema.ParseSchemaJSON([]byte(raw))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := Generate(proto, "csharp", &Config{
			RefreshCache:    true,
			TemplateOptions: map[string]any{"client": "", "namespace": "Example"},
		}); err != nil {
			fmt.Fprintln(os.Stderr, err)
		}
		os.Exit(0)
	}

	cases := []struct {
		name    string
		method  string
		wantErr string
	}{
		{
			name:    "scalar bool output without input",
			method:  `{"name":"Check","succinct":true,"inputs":[],"outputs":[{"name":"ok","type":"bool"}]}`,
			wantErr: "csharp generator error: succinct method Example.Check output must be a struct type (got bool)",
		},
		{
			name:    "scalar string output with input",
			method:  `{"name":"Greet","succinct":true,"inputs":[{"name":"req","type":"Req"}],"outputs":[{"name":"msg","type":"string"}]}`,
			wantErr: "csharp generator error: succinct method Example.Greet output must be a struct type (got string)",
		},
		{
			name:    "scalar stream output",
			method:  `{"name":"Watch","succinct":true,"streamOutput":true,"inputs":[],"outputs":[{"name":"ok","type":"bool"}]}`,
			wantErr: "csharp generator error: succinct method Example.Watch output must be a struct type (got bool)",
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
					{"kind": "struct", "name": "Req", "fields": [{"name": "id", "type": "uint64"}]}
				],
				"services": [
					{"name": "Example", "methods": [` + tc.method + `]}
				]
			}`
			cmd := exec.Command(os.Args[0], "-test.run=^TestCSharpSuccinctNonStructOutputError$")
			cmd.Env = append(os.Environ(), "WEBRPC_TEST_CS_SUCCINCT_SCHEMA="+raw)
			out, err := cmd.CombinedOutput()

			exitErr, ok := err.(*exec.ExitError)
			if !ok || exitErr.ExitCode() != 1 {
				t.Fatalf("expected exit code 1, got %v:\n%s", err, out)
			}
			if !strings.Contains(string(out), tc.wantErr) {
				t.Errorf("expected error %q, got:\n%s", tc.wantErr, out)
			}
		})
	}
}
