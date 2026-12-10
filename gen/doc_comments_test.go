package gen

import (
	"strings"
	"testing"
	"testing/fstest"

	"github.com/webrpc/webrpc/schema/ridl"
)

// TestDocCommentBlockEscape verifies that schema comments and @deprecated
// annotations containing "*/" cannot break out of block comments in any target.
func TestDocCommentBlockEscape(t *testing.T) {
	const src = `webrpc = v1
name = example
version = v1.0.0
basepath = /rpc

# Struct comment */ injected_struct; /*
struct Item
  # Field comment */ injected_field; /*
  - id: uint64

service Example
  # Method comment */ injected_method; /*
  - Ping()
    + @deprecated = "use V2 */ injected_dep; /*"

  - OnlyDeprecated()
    + @deprecated = "old */ injected_only_dep; /*"
`
	fsys := fstest.MapFS{"example.ridl": {Data: []byte(src)}}
	proto, err := ridl.NewParser(fsys, "/", "example.ridl").Parse()
	if err != nil {
		t.Fatalf("parse: %v", err)
	}

	// Targets that emit /** ... */ JSDoc blocks must escape */ as *\/.
	for _, target := range []string{"typescript", "javascript"} {
		t.Run(target, func(t *testing.T) {
			out, err := Generate(proto, target, &Config{
				RefreshCache:    true,
				TemplateOptions: map[string]any{"client": ""},
			})
			if err != nil {
				t.Fatalf("generate %s: %v", target, err)
			}
			for _, bad := range []string{
				"*/ injected_method;",
				"*/ injected_dep;",
				"*/ injected_only_dep;",
			} {
				if strings.Contains(out.Code, bad) {
					t.Errorf("%s output contains unescaped block-comment close %q", target, bad)
				}
			}
			for _, want := range []string{
				`*\/ injected_method;`,
				`*\/ injected_dep;`,
				`*\/ injected_only_dep;`,
			} {
				if !strings.Contains(out.Code, want) {
					t.Errorf("%s output missing escaped comment %q", target, want)
				}
			}
		})
	}

	// Other targets use line comments (//, ///), Python docstrings, or omit
	// schema comments; verify none of them emit an unescaped block-comment breakout.
	for _, tc := range []struct {
		target string
		opts   map[string]any
	}{
		{"golang", map[string]any{"pkg": "proto", "client": "", "server": ""}},
		{"rust", map[string]any{"client": "", "server": ""}},
		{"python", map[string]any{"client": "", "server": ""}},
		{"csharp", map[string]any{"client": ""}},
		{"kotlin", map[string]any{"client": ""}},
		{"swift", map[string]any{"client": ""}},
		{"dart", map[string]any{"client": ""}},
	} {
		t.Run(tc.target, func(t *testing.T) {
			out, err := Generate(proto, tc.target, &Config{
				RefreshCache:    true,
				TemplateOptions: tc.opts,
			})
			if err != nil {
				t.Fatalf("generate %s: %v", tc.target, err)
			}
			// No line should start with bare injected code outside a comment/string.
			for _, line := range strings.Split(out.Code, "\n") {
				trimmed := strings.TrimSpace(line)
				if strings.HasPrefix(trimmed, "injected_") {
					t.Errorf("%s emitted unguarded injected line: %q", tc.target, line)
				}
			}
		})
	}
}
