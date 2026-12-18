package gen

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGolangReservedErrorTypeNames(t *testing.T) {
	const head = "webrpc = v1\nname = t\nversion = v1\nbasepath = /rpc\n\n"
	const details = "error 1001 A \"a\" HTTP 400\n  - a: string\n"
	tt := []struct {
		name    string
		ridl    string
		wantErr string // empty when generation must succeed
	}{
		{"type WebrpcError", head + "struct WebrpcError\n  - a: string\n", "type name 'WebrpcError' is reserved"},
		{"type WebRPCError", head + "struct WebRPCError\n  - a: string\n", "type name 'WebRPCError' is reserved"},
		{"type ErrorDetails with details", head + "struct ErrorDetails\n  - a: string\n\n" + details, "type name 'ErrorDetails' is reserved"},
		{"type ErrorDetails without details", head + "struct ErrorDetails\n  - a: string\n", ""},
		{"error Error with details", head + "error 1001 Error \"a\" HTTP 400\n  - a: string\n", "error 'Error' with details"},
		{"error Error without details", head + "error 1001 Error \"a\" HTTP 400\n", ""},
	}
	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Generate(parseCSharpTestSchema(t, tc.ridl+"\nservice Svc\n  - Ping()\n"), "golang", &Config{TemplateOptions: map[string]interface{}{"server": "", "client": ""}})
			if tc.wantErr == "" {
				require.NoError(t, err)
				return
			}
			assert.ErrorContains(t, err, tc.wantErr)
		})
	}
}
