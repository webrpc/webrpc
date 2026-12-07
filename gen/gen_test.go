package gen

import (
	"bytes"
	"io"
	"os"
	"strings"
	"testing"
	"testing/fstest"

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
