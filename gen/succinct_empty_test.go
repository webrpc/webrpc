package gen

import (
	"go/parser"
	"go/token"
	"strings"
	"testing"

	"github.com/webrpc/webrpc/schema"
)

// TestSuccinctEmptyInputsOrOutputs verifies that JSON-schema methods with
// succinct: true and missing inputs, missing outputs, or neither generate
// cleanly for Go and C# clients (issue #694).
func TestSuccinctEmptyInputsOrOutputs(t *testing.T) {
	cases := []struct {
		name      string
		method    string
		wantGo    []string
		wantCS    []string
	}{
		{
			name:   "no outputs",
			method: `{"name":"Send","succinct":true,"inputs":[{"name":"req","type":"Req"}],"outputs":[]}`,
			wantGo: []string{
				"func (c *exampleClient) Send(ctx context.Context, req Req) error {",
				"doHTTPRequest(ctx, c.client, c.urls[0], req, nil)",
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
			},
			wantCS: []string{
				"global::System.Threading.Tasks.Task PingAsync(global::System.Threading.CancellationToken cancellationToken = default)",
				`var __json = "{}";`,
				"await global::Example.WebrpcHttp.CallAsync(_httpClient, __request, cancellationToken).ConfigureAwait(false);",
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
					{"kind": "struct", "name": "Resp", "fields": [{"name": "ok", "type": "bool"}]}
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
				TemplateOptions: map[string]any{"pkg": "proto", "client": ""},
			})
			if err != nil {
				t.Fatalf("generate golang: %v", err)
			}
			if _, err := parser.ParseFile(token.NewFileSet(), "client.gen.go", goOut.Code, 0); err != nil {
				t.Fatalf("generated Go does not parse: %v\n%s", err, goOut.Code)
			}
			for _, want := range tc.wantGo {
				if !strings.Contains(goOut.Code, want) {
					t.Errorf("Go client missing %q", want)
				}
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
