package gen

import (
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
