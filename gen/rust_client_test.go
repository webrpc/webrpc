package gen

import (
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
	tt := []struct {
		name   string
		schema string
		err    string
	}{
		{
			name:   "route placeholder via go.tag.json",
			schema: "webrpc = v1\n\nname = rust-client-reject\nversion = v1.0.0\nbasepath = /rpc\n\nstruct Req\n  - id: uint64\n    + go.tag.json = item_id\n\nstruct Resp\n  - ok: bool\n\nservice Items\n  - Get(Req) => (Resp)\n      + GET /items/{item_id}\n",
			err:    `rust generator error: route GET /items/{item_id} references path param "item_id", which has no matching field (go.tag.json is ignored; use + json = item_id)`,
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Generate(parseCSharpTestSchema(t, tc.schema), "rust", &Config{
				TemplateOptions: map[string]any{"client": ""},
			})
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.err)
			}
			if !strings.Contains(err.Error(), tc.err) {
				t.Errorf("expected error %q, got:\n%v", tc.err, err)
			}
		})
	}
}

func TestRustClientStream(t *testing.T) {
	const src = `webrpc = v1

name = rust-client-stream
version = v1.0.0
basepath = /rpc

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
