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
			wantRoute: `case "/rpc/Chat/SendMessage":`,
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
			wantRoute: `case "/v1/Chat/SendMessage":`,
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

// The templates exit the process on unsupported input, so the error cases run
// in a subprocess of the test binary.
func TestJavaScriptStreamErrors(t *testing.T) {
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
	tt := []struct {
		name   string
		method string
		opts   map[string]interface{}
	}{
		{name: "stream output client", method: "  - Watch(key: string) => stream (seq: uint32)", opts: map[string]interface{}{"client": ""}},
		{name: "stream output server", method: "  - Watch(key: string) => stream (seq: uint32)", opts: map[string]interface{}{"server": ""}},
		{name: "stream input", method: "  - stream Watch(seq: uint32)", opts: map[string]interface{}{"client": "", "server": ""}},
	}
	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			opts, err := json.Marshal(tc.opts)
			if err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(os.Args[0], "-test.run=^TestJavaScriptStreamErrors$")
			cmd.Env = append(os.Environ(), "WEBRPC_TEST_JS_OPTS="+string(opts), "WEBRPC_TEST_JS_SCHEMA="+ridl+tc.method+"\n")
			out, err := cmd.CombinedOutput()

			exitErr, ok := err.(*exec.ExitError)
			if !ok || exitErr.ExitCode() != 1 {
				t.Fatalf("expected exit code 1, got %v:\n%s", err, out)
			}
			want := "javascript generator error: stream methods are not supported (Chat.Watch); use the typescript target"
			if !strings.Contains(string(out), want) {
				t.Errorf("expected error %q, got:\n%s", want, out)
			}
		})
	}
}
