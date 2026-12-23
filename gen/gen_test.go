package gen

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/require"
	"github.com/webrpc/webrpc/schema"
	"github.com/webrpc/webrpc/schema/ridl"
)

// Minimal schema; the templates os.Exit on invalid schemas, which would kill
// the test binary.
var testSchema = &schema.WebRPCSchema{WebrpcVersion: "v1", SchemaName: "test"}

func captureStderr(t *testing.T, fn func()) string {
	t.Helper()

	var buf bytes.Buffer
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	origStderr := os.Stderr
	os.Stderr = w
	defer func() { os.Stderr = origStderr }()

	done := make(chan struct{})
	go func() {
		io.Copy(&buf, r)
		close(done)
	}()

	fn()

	w.Close()
	<-done
	r.Close()
	return buf.String()
}

func TestJsoniterDeprecationWarning(t *testing.T) {
	config := &Config{
		TemplateOptions: map[string]interface{}{"json": "jsoniter"},
	}

	stderr := captureStderr(t, func() {
		if _, err := Generate(testSchema, "golang", config); err != nil {
			t.Fatal(err)
		}
	})

	if !strings.Contains(stderr, "warning: -json=jsoniter is deprecated and unsupported") {
		t.Errorf("expected jsoniter deprecation warning on stderr, got: %q", stderr)
	}
}

func TestNoJsoniterWarningByDefault(t *testing.T) {
	stderr := captureStderr(t, func() {
		if _, err := Generate(testSchema, "golang", &Config{}); err != nil {
			t.Fatal(err)
		}
	})

	if strings.Contains(stderr, "warning:") {
		t.Errorf("unexpected warning with default json option, got: %q", stderr)
	}
}

func TestGoRejectsUnsupportedBigIntRouteOverride(t *testing.T) {
	const source = `webrpc = v1
version = v1.0.0
basepath = /rpc
struct Lookup
  - id: bigint
    + go.field.type = float64
struct Result
  - ok: bool
service Items
  - Get(Lookup) => (Result)
    + GET /items/{id}
`
	s, err := ridl.NewParser(fstest.MapFS{"schema.ridl": {Data: []byte(source)}}, "/", "schema.ridl").Parse()
	if err != nil {
		t.Fatal(err)
	}
	for _, side := range []string{"client", "server"} {
		t.Run(side, func(t *testing.T) {
			_, err := Generate(s, "golang", &Config{TemplateOptions: map[string]any{side: ""}})
			const want = `bigint route parameter "id" has unsupported go.field.type "float64"; use string or BigInt`
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Fatalf("expected diagnostic containing %q, got %v", want, err)
			}
		})
	}
}

func TestGoBigIntRoutesWithImportedTypes(t *testing.T) {
	const source = `webrpc = v1
version = v1.0.0
basepath = /rpc
struct Lookup
  - id: bigint
  - limit?: bigint
  - values: []bigint
struct Result
  - id: bigint
service Items
  - Get(Lookup) => (Result)
    + GET /items/{id}
  - Echo(id: bigint) => (id: bigint)
    + GET /echo/{id}
`
	s, err := ridl.NewParser(fstest.MapFS{"schema.ridl": {Data: []byte(source)}}, "/", "schema.ridl").Parse()
	require.NoError(t, err)
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example\n\ngo 1.26\n"), 0644))
	generate := func(s *schema.WebRPCSchema, opts map[string]any) {
		t.Helper()
		out, err := Generate(s, "golang", &Config{TemplateOptions: opts, Format: true})
		require.NoError(t, err)
		require.NoError(t, out.FormatErr)
		pkgDir := filepath.Join(dir, opts["pkg"].(string))
		require.NoError(t, os.Mkdir(pkgDir, 0755))
		require.NoError(t, os.WriteFile(filepath.Join(pkgDir, "api.gen.go"), []byte(out.Code), 0644))
	}
	for _, opts := range []map[string]any{
		// A shared server package supplies the service interface as well as its types.
		{"pkg": "types", "server": ""},
		{"pkg": "api", "client": "", "server": "", "importTypesFrom": "example/types"},
		// A client alone can import a types-only package.
		{"pkg": "model"},
		{"pkg": "client", "client": "", "importTypesFrom": "example/model"},
	} {
		generate(s, opts)
	}

	// An existing string-backed model has no BigInt type or constructor.
	const overrides = `webrpc = v1
version = v1.0.0
basepath = /rpc
struct Lookup
  - id: bigint
    + go.field.type = string
service Items
  - Get(Lookup) => (Lookup)
    + GET /items/{id}
`
	s, err = ridl.NewParser(fstest.MapFS{"schema.ridl": {Data: []byte(overrides)}}, "/", "schema.ridl").Parse()
	require.NoError(t, err)
	modelDir := filepath.Join(dir, "stringmodel")
	require.NoError(t, os.Mkdir(modelDir, 0755))
	require.NoError(t, os.WriteFile(filepath.Join(modelDir, "types.go"), []byte("package stringmodel\ntype Lookup struct { Id string }\n"), 0644))
	generate(s, map[string]any{"pkg": "stringclient", "client": "", "importTypesFrom": "example/stringmodel"})
	cmd := exec.Command("go", "build", "./...")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOWORK=off")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generated packages failed to build: %v\n%s", err, output)
	}
}

func TestGoSuccinctRouteJSONTagOptions(t *testing.T) {
	const source = `webrpc = v1
version = v1.0.0
basepath = /rpc
struct Lookup
  - number: bigint
    + json = id
    + go.tag.json = id,omitempty
    + go.field.name = ItemID
service Items
  - Get(Lookup) => (Lookup)
    + GET /items/{id}
`
	s, err := ridl.NewParser(fstest.MapFS{"schema.ridl": {Data: []byte(source)}}, "/", "schema.ridl").Parse()
	require.NoError(t, err)
	for side, want := range map[string]string{
		"client": `ub.setPath("id", restFormatBigInt(lookup.ItemID))`,
		"server": `restPath(p, "id", "bigint", &req.ItemID, restBigInt)`,
	} {
		t.Run(side, func(t *testing.T) {
			out, err := Generate(s, "golang", &Config{TemplateOptions: map[string]any{side: ""}, Format: true})
			require.NoError(t, err)
			require.NoError(t, out.FormatErr)
			require.Contains(t, out.Code, want)
		})
	}
}

// The Go struct tag is the go.tag.json value as written: the schema checks that
// its key is the field's wire name, so the tag only adds options (#738).
func TestGoTagJSONOptions(t *testing.T) {
	const source = `webrpc = v1
version = v1.0.0
basepath = /rpc
struct User
  - createdAt?: timestamp
    + go.tag.json = createdAt,omitzero
  - deletedAt?: timestamp
    + json = deleted_at
    + go.tag.json = deleted_at,omitempty
  - count: uint64
    + go.tag.json = count,omitempty,string
  - plain?: string
    + go.tag.json = plain
  - passwordHash: string
    + go.tag.json = -
service Users
  - Get() => (user: User)
`
	s, err := ridl.NewParser(fstest.MapFS{"schema.ridl": {Data: []byte(source)}}, "/", "schema.ridl").Parse()
	require.NoError(t, err)
	out, err := Generate(s, "golang", &Config{TemplateOptions: map[string]any{"server": ""}, Format: true})
	require.NoError(t, err)
	require.NoError(t, out.FormatErr)
	for _, want := range []string{
		"json:\"createdAt,omitzero\"",
		"json:\"deleted_at,omitempty\"",
		"json:\"count,omitempty,string\"",
		// A key without options has none: go.tag.json owns them.
		"json:\"plain\"",
	} {
		require.Contains(t, out.Code, "\x60"+want+"\x60")
	}
	require.Regexp(t, "PasswordHash +string +\x60json:\"-\"\x60", out.Code)

	// An empty key would make Go name the key after the Go field: no schema gets that far.
	_, err = ridl.NewParser(fstest.MapFS{"schema.ridl": {Data: []byte(strings.Replace(source, "= createdAt,omitzero", "= ,omitzero", 1))}}, "/", "schema.ridl").Parse()
	require.ErrorContains(t, err, "go.tag.json ',omitzero' has no key in field 'createdAt' in type 'User': write the key, '+ go.tag.json = createdAt,omitzero'")
}

func TestGeneratorErrorsReturnError(t *testing.T) {
	routed, err := ridl.NewParser(fstest.MapFS{"schema.ridl": {Data: []byte(`webrpc = v1
name = test
version = v1.0.0
basepath = /rpc
service Items
  - Get(id: uint64) => (ok: bool)
    + GET /items/{id}
`)}}, "/", "schema.ridl").Parse()
	require.NoError(t, err)

	streamed, err := ridl.NewParser(fstest.MapFS{"schema.ridl": {Data: []byte(`webrpc = v1
name = test
version = v1.0.0
basepath = /rpc
service Items
  - Watch() => stream (n: uint32)
`)}}, "/", "schema.ridl").Parse()
	require.NoError(t, err)

	intMapKey, err := ridl.NewParser(fstest.MapFS{"schema.ridl": {Data: []byte(`webrpc = v1
name = test
version = v1.0.0
basepath = /rpc
struct Bad
  - items: map<uint32,string>
`)}}, "/", "schema.ridl").Parse()
	require.NoError(t, err)

	cases := []struct {
		name   string
		target string
		schema *schema.WebRPCSchema
		opts   map[string]any
		want   string
	}{
		{
			name:   "golang unknown option",
			target: "golang",
			schema: testSchema,
			opts:   map[string]any{"bogus": "1"},
			want:   `-bogus="1" is not supported target option`,
		},
		{
			name:   "typescript bad enumStyle",
			target: "typescript",
			schema: testSchema,
			opts:   map[string]any{"enumStyle": "const"},
			want:   `-enumStyle="const" is not supported`,
		},
		{
			name:   "kotlin REST route",
			target: "kotlin",
			schema: routed,
			opts:   map[string]any{"client": ""},
			want:   "the Kotlin target does not support REST routes yet",
		},
		{
			name:   "kotlin streaming",
			target: "kotlin",
			schema: streamed,
			opts:   map[string]any{"client": ""},
			want:   "streaming methods are not supported (Items.Watch)",
		},
		{
			name:   "dart streaming",
			target: "dart",
			schema: streamed,
			opts:   map[string]any{"client": ""},
			want:   "streaming methods are not supported (Items.Watch)",
		},
		{
			name:   "dart server unsupported",
			target: "dart",
			schema: testSchema,
			opts:   map[string]any{"server": ""},
			want:   "server generation not yet supported",
		},
		{
			name:   "dart REST route",
			target: "dart",
			schema: routed,
			opts:   map[string]any{"client": ""},
			want:   "the Dart target does not support REST routes yet",
		},
		{
			name:   "swift streaming",
			target: "swift",
			schema: streamed,
			opts:   map[string]any{"client": ""},
			want:   "streaming methods are not supported (Items.Watch)",
		},
		{
			name:   "swift REST route",
			target: "swift",
			schema: routed,
			opts:   map[string]any{"client": ""},
			want:   "the Swift target does not support REST routes yet",
		},
		{
			name:   "swift int map key",
			target: "swift",
			schema: intMapKey,
			opts:   map[string]any{"client": ""},
			want:   "unsupported Swift map key type uint32",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Generate(tc.schema, tc.target, &Config{TemplateOptions: tc.opts})
			require.Error(t, err)
			require.Contains(t, err.Error(), tc.want)
		})
	}
}

func TestUnsupportedOptionErrorIncludesGuidance(t *testing.T) {
	for _, target := range []string{"typescript", "javascript", "golang", "kotlin", "dart", "csharp", "python", "rust", "swift"} {
		t.Run(target, func(t *testing.T) {
			_, err := Generate(testSchema, target, &Config{TemplateOptions: map[string]any{"bogus": "1"}})
			require.Error(t, err)
			msg := err.Error()
			require.Contains(t, msg, `-bogus="1" is not supported target option`)
			require.Contains(t, msg, "supported: -client")
			require.Contains(t, msg, "run webrpc-gen -target="+target+" -help for details")
		})
	}
}

func TestGoTagJSONMetaOrder(t *testing.T) {
	const jsonFirst = `webrpc = v1
name = test
version = v1.0.0
basepath = /rpc

struct Event
  - createdAt: string
    + json = created_at
    + go.tag.json = created_at,omitempty
  - count: uint64
    + json = item_count
    + go.tag.json = item_count,string
  - total?: uint64
    + json = total_count
    + go.tag.json = total_count,omitempty,string
  - bare?: string
    + json = bare_val
    + go.tag.json = bare_val
  - hidden: string
    + json = secret
    + go.tag.json = -
`
	const goTagFirst = `webrpc = v1
name = test
version = v1.0.0
basepath = /rpc

struct Event
  - createdAt: string
    + go.tag.json = created_at,omitempty
    + json = created_at
  - count: uint64
    + go.tag.json = item_count,string
    + json = item_count
  - total?: uint64
    + go.tag.json = total_count,omitempty,string
    + json = total_count
  - bare?: string
    + go.tag.json = bare_val
    + json = bare_val
  - hidden: string
    + go.tag.json = -
    + json = secret
`
	var outputs []string
	for _, tc := range []struct {
		name string
		src  string
	}{
		{name: "json before go.tag.json", src: jsonFirst},
		{name: "go.tag.json before json", src: goTagFirst},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, err := ridl.NewParser(fstest.MapFS{"schema.ridl": {Data: []byte(tc.src)}}, "/", "schema.ridl").Parse()
			require.NoError(t, err)
			out, err := Generate(s, "golang", &Config{
				RefreshCache:    true,
				Format:          true,
				TemplateOptions: map[string]any{"pkg": "proto", "schemaHash": "false"},
			})
			require.NoError(t, err)
			require.NoError(t, out.FormatErr)
			for _, want := range []string{
				"\tCreatedAt string  `json:\"created_at,omitempty\"`",
				"\tCount     uint64  `json:\"item_count,string\"`",
				"\tTotal     *uint64 `json:\"total_count,omitempty,string\"`",
				"\tBare      *string `json:\"bare_val\"`",
				"\tHidden    string  `json:\"-\"`",
			} {
				require.Contains(t, out.Code, want)
			}
			outputs = append(outputs, out.Code)
		})
	}
	if len(outputs) == 2 {
		require.Equal(t, outputs[0], outputs[1], "generated Go code must not depend on meta order")
	}

	t.Run("method argument with non-string json meta", func(t *testing.T) {
		raw := `{
			"webrpc": "v1",
			"name": "test",
			"version": "v1.0.0",
			"basepath": "/rpc",
			"services": [{
				"name": "Example",
				"methods": [{
					"name": "Echo",
					"inputs": [{"name": "count", "type": "uint64", "meta": [{"json": null}, {"go.tag.json": "count,string"}]}],
					"outputs": []
				}]
			}]
		}`
		s, err := schema.ParseSchemaJSON([]byte(raw))
		require.NoError(t, err)
		out, err := Generate(s, "golang", &Config{
			RefreshCache:    true,
			Format:          true,
			TemplateOptions: map[string]any{"pkg": "proto", "server": ""},
		})
		require.NoError(t, err)
		require.NoError(t, out.FormatErr)
		require.Contains(t, out.Code, "`json:\"count,string\"`")
		require.NotContains(t, out.Code, "<nil>")
	})
}
