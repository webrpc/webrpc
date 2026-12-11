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

# Enum comment */ injected_enum; /*
enum Kind: uint32
  # Enum value comment */ injected_enum_val; /*
  - A

# Struct comment */ injected_struct; /*
struct Item
  # Field comment */ injected_field; /*
  - id: uint64

# Error comment */ injected_error; /*
error 1000 BadInput "bad input" HTTP 400

# Service comment */ injected_service; /*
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

	// findExposedMarker scans generated code for any "injected_" marker that
	// appears outside comments and string literals (e.g. after an unescaped "*/"
	// closes a block comment on the same line).
	findExposedMarker := func(target, code string) (string, bool) {
		const marker = "injected_"
		if target == "python" {
			inTriple := false
			inQuote := byte(0)
			for i := 0; i < len(code); i++ {
				if inTriple {
					if strings.HasPrefix(code[i:], `"""`) {
						inTriple = false
						i += 2
					} else if code[i] == '\\' {
						i++
					}
					continue
				}
				if inQuote != 0 {
					if code[i] == '\\' {
						i++
					} else if code[i] == inQuote {
						inQuote = 0
					}
					continue
				}
				if code[i] == '#' {
					for i < len(code) && code[i] != '\n' {
						i++
					}
					continue
				}
				if strings.HasPrefix(code[i:], `"""`) {
					inTriple = true
					i += 2
					continue
				}
				if code[i] == '"' || code[i] == '\'' {
					inQuote = code[i]
					continue
				}
				if strings.HasPrefix(code[i:], marker) {
					lineStart := strings.LastIndexByte(code[:i], '\n') + 1
					lineEnd := strings.IndexByte(code[i:], '\n')
					if lineEnd < 0 {
						lineEnd = len(code)
					} else {
						lineEnd += i
					}
					return code[lineStart:lineEnd], true
				}
			}
			return "", false
		}

		inBlock := false
		inString := false
		for i := 0; i < len(code); i++ {
			if inBlock {
				if strings.HasPrefix(code[i:], "*/") {
					inBlock = false
					i++
				}
				continue
			}
			if inString {
				if code[i] == '\\' {
					i++
				} else if code[i] == '"' {
					inString = false
				}
				continue
			}
			if strings.HasPrefix(code[i:], "//") {
				for i < len(code) && code[i] != '\n' {
					i++
				}
				continue
			}
			if strings.HasPrefix(code[i:], "/*") {
				inBlock = true
				i++
				continue
			}
			if code[i] == '"' {
				inString = true
				continue
			}
			if strings.HasPrefix(code[i:], marker) {
				lineStart := strings.LastIndexByte(code[:i], '\n') + 1
				lineEnd := strings.IndexByte(code[i:], '\n')
				if lineEnd < 0 {
					lineEnd = len(code)
				} else {
					lineEnd += i
				}
				return code[lineStart:lineEnd], true
			}
		}
		return "", false
	}

	// Sanity-check that the scanner catches a same-line block-comment breakout.
	if _, exposed := findExposedMarker("typescript", "/**\n * Struct comment */ injected_struct; /*\n */"); !exposed {
		t.Fatal("findExposedMarker failed to catch same-line block-comment breakout")
	}

	assertNoCommentBreakout := func(t *testing.T, target, code string) {
		t.Helper()
		if line, exposed := findExposedMarker(target, code); exposed {
			t.Errorf("%s emitted unescaped comment breakout: %q", target, line)
		}
	}

	// Targets that emit /** ... */ JSDoc blocks must escape */ as *\/.
	for _, target := range []string{"typescript", "javascript"} {
		t.Run(target, func(t *testing.T) {
			out, err := Generate(proto, target, &Config{
				RefreshCache:    true,
				TemplateOptions: map[string]any{"client": "", "server": ""},
			})
			if err != nil {
				t.Fatalf("generate %s: %v", target, err)
			}
			assertNoCommentBreakout(t, target, out.Code)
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
			assertNoCommentBreakout(t, tc.target, out.Code)
		})
	}
}
