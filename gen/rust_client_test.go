package gen

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
)

const rustClientTestSchema = `
webrpc = v1

name = rust-client-test
version = v1.0.0
basepath = /rpc

struct Item
  - id: uint64
  - name: string

struct GetItemRequest
  - id: uint64

struct GetItemResponse
  - item: Item

service Items
  - Ping()
  - GetItem(GetItemRequest) => (GetItemResponse)
  - Find(id: uint64, ctx: string, opt?: string) => (item: Item, tags: []string)
  - New(type: string) => (ok: bool)
`

func TestRustClientGenerate(t *testing.T) {
	out, err := Generate(parseCSharpTestSchema(t, rustClientTestSchema), "rust", &Config{
		TemplateOptions: map[string]any{"client": ""},
	})
	if err != nil {
		t.Fatal(err)
	}

	for _, want := range []string{
		"pub struct RequestBody {",
		"pub trait Transport:",
		"impl Transport for ::reqwest::Client {",
		"pub struct ItemsClient<T> {",
		"pub async fn ping(",
		// A method without a comment is documented with its route and its errors.
		"    /// `POST /rpc/Items/GetItem`\n    ///\n    /// # Errors\n",
		"pub async fn get_item(",
		"req: &self::GetItemRequest",
		"pub async fn find(",
		"ctx_: &str",
		"pub async fn new_(",
		"r#type: &str",
		".header(WEBRPC_HEADER, WEBRPC_HEADER_VALUE)",
		`reqwest = { version = "0.13", default-features = false }`,
	} {
		if !strings.Contains(out.Code, want) {
			t.Errorf("generated client code does not contain:\n%s", want)
		}
	}

	again, err := Generate(parseCSharpTestSchema(t, rustClientTestSchema), "rust", &Config{
		TemplateOptions: map[string]any{"client": ""},
	})
	if err != nil {
		t.Fatal(err)
	}
	if again.Code != out.Code {
		t.Error("generating the same client schema twice gave different output")
	}
}

func TestRustClientFlags(t *testing.T) {
	noReqwest, err := Generate(parseCSharpTestSchema(t, rustClientTestSchema), "rust", &Config{
		TemplateOptions: map[string]any{"client": "", "reqwest": "false"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(noReqwest.Code, "reqwest") {
		t.Error("-reqwest=false output should not mention reqwest")
	}
	if !strings.Contains(noReqwest.Code, "pub trait Transport:") {
		t.Error("-reqwest=false output should still define Transport")
	}

	noHeader, err := Generate(parseCSharpTestSchema(t, rustClientTestSchema), "rust", &Config{
		TemplateOptions: map[string]any{"client": "", "webrpcHeader": "false"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(noHeader.Code, ".header(WEBRPC_HEADER, WEBRPC_HEADER_VALUE)") {
		t.Error("-webrpcHeader=false output should not send the Webrpc header")
	}
}

func TestRustClientRejections(t *testing.T) {
	if opts := os.Getenv("WEBRPC_TEST_RUST_CLIENT_OPTS"); opts != "" {
		var templateOptions map[string]any
		if err := json.Unmarshal([]byte(opts), &templateOptions); err != nil {
			t.Fatal(err)
		}
		if _, err := Generate(parseCSharpTestSchema(t, os.Getenv("WEBRPC_TEST_RUST_CLIENT_SCHEMA")), "rust", &Config{TemplateOptions: templateOptions}); err != nil {
			fmt.Fprintln(os.Stderr, err)
		}
		os.Exit(0)
	}

	const base = `
webrpc = v1

name = rust-client-reject
version = v1.0.0

struct Item
  - id: uint64

service Items
`

	tt := []struct {
		name   string
		schema string
		err    string
	}{
		{
			name:   "route placeholder via go.tag.json",
			schema: "webrpc = v1\n\nname = rust-client-reject\nversion = v1.0.0\n\nstruct Req\n  - id: uint64\n    + go.tag.json = item_id\n\nstruct Resp\n  - ok: bool\n\nservice Items\n  - Get(Req) => (Resp)\n      + GET /items/{item_id}\n",
			err:    `rust generator error: route GET /items/{item_id} references path param "item_id", which has no matching field (go.tag.json is ignored; use + json = item_id)`,
		},
		{
			name:   "succinct direct file input",
			schema: "webrpc = v1\n\nname = rust-client-reject\nversion = v1.0.0\n\nservice Items\n  - Echo(file) => (file)\n",
			err:    `rust generator error: succinct direct file input is not supported (Items.Echo); use a named argument such as Echo(data: file)`,
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			opts, err := json.Marshal(map[string]any{"client": ""})
			if err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(os.Args[0], "-test.run=^TestRustClientRejections$")
			cmd.Env = append(os.Environ(), "WEBRPC_TEST_RUST_CLIENT_OPTS="+string(opts), "WEBRPC_TEST_RUST_CLIENT_SCHEMA="+tc.schema)
			out, err := cmd.CombinedOutput()

			exitErr, ok := err.(*exec.ExitError)
			if !ok || exitErr.ExitCode() != 1 {
				t.Fatalf("expected exit code 1, got %v:\n%s", err, out)
			}
			if !strings.Contains(string(out), tc.err) {
				t.Errorf("expected error %q, got:\n%s", tc.err, out)
			}
		})
	}
}

func TestRustClientStream(t *testing.T) {
	const src = `webrpc = v1

name = rust-client-stream
version = v1.0.0

struct Event
  - id: uint64

service Feed
  - Watch(topic: string) => stream (event: Event)
  - Pulse() => stream ()
`
	res, err := Generate(parseCSharpTestSchema(t, src), "rust", &Config{
		TemplateOptions: map[string]any{"client": ""},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"pub struct FeedWatchReader<B>",
		"pub struct FeedPulseReader<B>",
		"struct WebrpcStreamProbe",
		"fn webrpc_probe_stream_line(",
		"async fn webrpc_call_stream<",
	} {
		if !strings.Contains(res.Code, want) {
			t.Errorf("generated stream client missing %q", want)
		}
	}
	if strings.Contains(res.Code, "futures-channel") {
		t.Error("client-only streaming must not list futures-channel dependency")
	}
}
