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
