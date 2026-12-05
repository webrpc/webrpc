package gen

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/webrpc/webrpc/schema"
)

const rustTestSchema = `
webrpc = v1

name = rust-test
version = v1.0.0
basepath = /rpc

# A struct field may start with webrpc: only fields access it.
struct Version
  - webrpcVersion: string

enum Kind: uint32
  - USER
  - ADMIN
    + json = admin

struct Item
  - id: uint64
  - type: string
  - self: string
  - userID: string
  - tags: []string
  - blob: []byte
  - big: bigint
  - nick?: string

struct Node
  - parent: Node
  - next?: Node
  - children: []Node

service Items
  - GetItem(id: uint64) => (item: Item)
`

func TestRustGenerate(t *testing.T) {
	out, err := Generate(parseCSharpTestSchema(t, rustTestSchema), "rust", &Config{})
	if err != nil {
		t.Fatal(err)
	}

	for _, want := range []string{
		"#![allow(dead_code, missing_docs, unreachable_pub)]\n",
		"pub struct Item {\n",
		"    #[serde(rename = \"webrpcVersion\")]\n    pub webrpc_version: ::std::string::String,\n",
		"    #[serde(rename = \"id\")]\n    pub id: u64,\n",
		"    #[serde(rename = \"type\")]\n    pub r#type: ::std::string::String,\n",
		"    #[serde(rename = \"self\")]\n    pub self_: ::std::string::String,\n",
		"    #[serde(rename = \"userID\")]\n    pub user_id: ::std::string::String,\n",
		"    #[serde(rename = \"tags\", deserialize_with = \"webrpc_null_as_default\")]\n    pub tags: ::std::vec::Vec<::std::string::String>,\n",
		"    #[serde(rename = \"blob\", deserialize_with = \"webrpc_null_as_default\")]\n    pub blob: Base64Bytes,\n",
		"    #[serde(rename = \"big\")]\n    pub big: BigInt,\n",
		"    #[serde(rename = \"nick\", default, skip_serializing_if = \"::std::option::Option::is_none\")]\n    pub nick: ::std::option::Option<::std::string::String>,\n",
		// Recursive edges are Option<Box<_>>; a required one has no default.
		"    #[serde(rename = \"parent\")]\n    pub parent: ::std::option::Option<::std::boxed::Box<self::Node>>,\n",
		"    #[serde(rename = \"next\", default, skip_serializing_if = \"::std::option::Option::is_none\")]\n    pub next: ::std::option::Option<::std::boxed::Box<self::Node>>,\n",
		"    #[serde(rename = \"children\", deserialize_with = \"webrpc_null_as_default\")]\n    pub children: ::std::vec::Vec<self::Node>,\n",
		// Int-backed enums are strings on the wire, with the json meta as the value.
		"    #[default]\n    #[serde(rename = \"USER\")]\n    User,\n    #[serde(rename = \"admin\")]\n    Admin,\n",
		"pub struct BigInt(",
		"pub struct Base64Bytes(",
		"    pub const WEBRPC_BAD_REQUEST: Self = Self::new(-4, \"WebrpcBadRequest\", \"bad request\", 400);\n",
		"            -4 => WebrpcErrorKind::WebrpcBadRequest,\n",
	} {
		if !strings.Contains(out.Code, want) {
			t.Errorf("generated code does not contain:\n%s", want)
		}
	}

	// Helper types are generated only when the schema needs them.
	for _, unwanted := range []string{"pub struct Null", "chrono"} {
		if strings.Contains(out.Code, unwanted) {
			t.Errorf("generated code contains %q", unwanted)
		}
	}

	again, err := Generate(parseCSharpTestSchema(t, rustTestSchema), "rust", &Config{})
	if err != nil {
		t.Fatal(err)
	}
	if again.Code != out.Code {
		t.Error("generating the same schema twice gave different output")
	}
}

func TestRustServer(t *testing.T) {
	out, err := Generate(parseCSharpTestSchema(t, rustTestSchema), "rust", &Config{TemplateOptions: map[string]any{"server": ""}})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"// tower-service = \"0.3\"\n",
		"pub trait Items: ::std::marker::Send + ::std::marker::Sync + 'static {\n",
		"    fn get_item(&self, ctx: &RequestContext, id: u64) -> impl ::std::future::Future<Output = ::std::result::Result<self::Item, WebrpcError>> + ::std::marker::Send;\n",
		"impl<S: self::Items> ItemsServer<S> {\n",
		"            \"/rpc/Items/GetItem\" => {\n",
		"<S as self::Items>::get_item(&self.service, &ctx, webrpc_args.id)",
		"impl<S, B> ::tower_service::Service<::http::Request<B>> for ItemsServer<S>\n",
	} {
		if !strings.Contains(out.Code, want) {
			t.Errorf("generated code does not contain:\n%s", want)
		}
	}

	// A schema without REST routes has no status in RequestContext.
	if strings.Contains(out.Code, "set_status") || strings.Contains(out.Code, "AtomicU16") {
		t.Error("generated code without REST routes has set_status")
	}
}

// REST routes dispatch on the verb, then on the decoded path segments (plan section 3.9).
func TestRustServerRest(t *testing.T) {
	routes := strings.Replace(rustTestSchema, "  - GetItem(id: uint64) => (item: Item)", "  - GetItem(id: uint64) => (item: Item)\n      + GET /items/{id}\n      + success 200|203\n  - Count() => (n: uint64)\n  - Pair(a: string, b: string)\n      + GET /pairs/{a}/{b}", 1)
	out, err := Generate(parseCSharpTestSchema(t, routes), "rust", &Config{TemplateOptions: map[string]any{"server": ""}})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"    status: ::std::sync::atomic::AtomicU16,\n",
		"    pub fn set_status(&self, status: ::http::StatusCode) {\n",
		"let ctx = RequestContext { parts, status: ::std::sync::atomic::AtomicU16::new(0) };",
		"if let ::std::option::Option::Some([webrpc_p0]) = webrpc_rest_match::<1>(webrpc_segs, matches!(webrpc_method, \"GET\" | \"HEAD\"), &[\"rpc\", \"items\", \"\"]) {",
		"                        id: ::std::option::Option::Some(webrpc_rest_param(\"path\", \"id\", \"uint64\", webrpc_p0, <u64 as WebrpcRestScalar>::webrpc_parse)?),\n",
		"<S as self::Items>::get_item(&self.service, &ctx, webrpc_args.id.unwrap_or_default())",
		"webrpc_rest_response(&ctx, &[200, 203], ::std::option::Option::Some(webrpc_body))",
		"(&[\"rpc\", \"items\", \"\"], \"GET, HEAD\"),",
		// Adjacent params are separate segments in the Allow table too.
		"(&[\"rpc\", \"pairs\", \"\", \"\"], \"GET, HEAD\"),",
		// HEAD skips serializing the result, and error responses drop their body.
		"                    if ctx.parts.method == ::http::Method::HEAD {\n                        // HEAD sends no body, so the result is not serialized.\n                        return ::std::result::Result::Ok(webrpc_rest_response(&ctx, &[200, 203], ::std::option::Option::Some(::bytes::Bytes::new())));\n",
		"*response.body_mut() = ResponseBody { inner: WebrpcResponseBodyInner::Full(::std::option::Option::None) };",
		// Methods without routes keep their POST path.
		"if webrpc_rest_match::<0>(webrpc_segs, webrpc_method == \"POST\", &[\"rpc\", \"Items\", \"Count\"]).is_some() {",
	} {
		if !strings.Contains(out.Code, want) {
			t.Errorf("generated code does not contain:\n%s", want)
		}
	}
	// The timestamp parser needs chrono, which this schema does not use.
	if strings.Contains(out.Code, "webrpc_rest_time") {
		t.Error("webrpc_rest_time generated for a schema without timestamps")
	}
}

// Files generate their types without -client and -server (plan section 3.8).
func TestRustFileTypes(t *testing.T) {
	const schema = `
webrpc = v1

name = rust-files
version = v1.0.0

struct Upload
  - file: file
  - maybe?: file
  - files: []file
  - moreFiles?: []file

struct DownloadRequest
  - id: uint64

service Files
  - Upload(upload: Upload, extra?: file) => (size: uint64)
  - Download(DownloadRequest) => (file)
`
	out, err := Generate(parseCSharpTestSchema(t, schema), "rust", &Config{})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"// http-body-util = \"0.1\"\n",
		"#[derive(Debug, Default, ::serde::Serialize, ::serde::Deserialize)]\npub struct Upload {\n",
		"    #[serde(rename = \"file\", default)]\n    pub file: WebrpcFile,\n",
		"    #[serde(rename = \"maybe\", default, skip_serializing_if = \"::std::option::Option::is_none\", skip_deserializing)]\n    pub maybe: ::std::option::Option<WebrpcFile>,\n",
		"    #[serde(rename = \"files\", deserialize_with = \"webrpc_deserialize_files\")]\n    pub files: ::std::vec::Vec<WebrpcFile>,\n",
		"    #[serde(rename = \"moreFiles\", default, serialize_with = \"webrpc_serialize_optional_files\", deserialize_with = \"webrpc_deserialize_optional_files\")]\n    pub more_files: ::std::option::Option<::std::vec::Vec<WebrpcFile>>,\n",
		"#[derive(Debug, Clone, PartialEq, Default, ::serde::Serialize, ::serde::Deserialize)]\npub struct DownloadRequest {\n",
		"pub struct WebrpcFile {\n",
		"pub struct FileBody {\n",
	} {
		if !strings.Contains(out.Code, want) {
			t.Errorf("generated code does not contain:\n%s", want)
		}
	}
	if strings.Contains(out.Code, "multer") {
		t.Error("multer is listed without -server")
	}

	// A schema without files has no file types.
	plain, err := Generate(parseCSharpTestSchema(t, rustTestSchema), "rust", &Config{})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(plain.Code, "WebrpcFile") {
		t.Error("WebrpcFile generated for a schema without files")
	}
}

// The server streams a single file part and buffers several (plan section 3.8, D8).
func TestRustServerFiles(t *testing.T) {
	const schema = `
webrpc = v1

name = rust-files
version = v1.0.0
basepath = /rpc/

struct Doc
  - docs: []file
    + go.tag.json = docs_go

struct Stored
  - count: uint32

service Files
  - Store(Doc) => (Stored)
  - One(note: string, data: file) => (size: uint64)
  - Two(a: file, b?: file) => (size: uint64)
  - Many(files: []file) => (count: uint32)
  - Get(id: uint64) => (data: file)
  - Maybe(id: uint64) => (data?: file)
`
	out, err := Generate(parseCSharpTestSchema(t, schema), "rust", &Config{TemplateOptions: map[string]any{"server": ""}})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"// multer = \"3\"\n// futures-core = \"0.3\"\n",
		"webrpc_check_rpc_request(&ctx, \"multipart/form-data\")?;",
		"WebrpcUpload::begin(&ctx, body, self.options.max_body_size, &[\"data\"]).await?;",
		"webrpc_args.data = webrpc_upload.file(\"data\", 0, true).await?.ok_or_else(|| webrpc_missing_part(\"data\"))?;",
		"webrpc_args.a = webrpc_upload.file(\"a\", 0, false).await?.ok_or_else(|| webrpc_missing_part(\"a\"))?;",
		"webrpc_args.b = webrpc_upload.file(\"b\", 1, false).await?;",
		"let webrpc_counts = webrpc_file_counts(&webrpc_json, &[(\"files\", ::std::option::Option::None)])?;",
		"let webrpc_count = webrpc_counts[0].ok_or_else(|| webrpc_undeclared_files(\"files\"))?;",
		"webrpc_args.files = webrpc_upload.files(\"files\", 0, webrpc_count).await?;",
		"webrpc_ret.ok_or_else(|| WebrpcError::WEBRPC_BAD_RESPONSE.with_cause(\"method Maybe returned a nil file\"))?;",
		"webrpc_file_response(webrpc_ret)",
		// go.tag.json is ignored, as by the Rust client and serde.
		"webrpc_file_counts(&webrpc_json, &[(\"docs\", ::std::option::Option::None)])?;",
		"webrpc_req.docs = webrpc_upload.files(\"docs\", 0, webrpc_count).await?;",
		"    File(FileBody),\n",
	} {
		if !strings.Contains(out.Code, want) {
			t.Errorf("generated code does not contain:\n%s", want)
		}
	}

	// Without uploads, no multipart code and no multer.
	plain, err := Generate(parseCSharpTestSchema(t, rustTestSchema), "rust", &Config{TemplateOptions: map[string]any{"server": ""}})
	if err != nil {
		t.Fatal(err)
	}
	for _, unwanted := range []string{"multer", "WebrpcUpload", "webrpc_file_response", "File(FileBody)"} {
		if strings.Contains(plain.Code, unwanted) {
			t.Errorf("generated code without files contains %q", unwanted)
		}
	}
}

func TestRustLargeErrorCode(t *testing.T) {
	// The RIDL parser reads error codes with 32 bits; a JSON schema keeps 64.
	s, err := schema.ParseSchemaJSON([]byte(`{
		"webrpc": "v1",
		"name": "bigcode",
		"version": "v0.1.0",
		"errors": [{"code": 4294967296, "name": "BigCode", "message": "big code", "httpStatus": 400}]
	}`))
	if err != nil {
		t.Fatal(err)
	}
	out, err := Generate(s, "rust", &Config{})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"    pub const BIG_CODE: Self = Self::new(4294967296, \"BigCode\", \"big code\", 400);\n",
		"            4294967296 => WebrpcErrorKind::BigCode,\n",
	} {
		if !strings.Contains(out.Code, want) {
			t.Errorf("generated code does not contain:\n%s", want)
		}
	}
}

// The templates exit the process on unsupported input, so the error cases run
// in a subprocess of the test binary.
func TestRustErrors(t *testing.T) {
	if opts := os.Getenv("WEBRPC_TEST_RUST_OPTS"); opts != "" {
		var templateOptions map[string]any
		if err := json.Unmarshal([]byte(opts), &templateOptions); err != nil {
			t.Fatal(err)
		}
		if _, err := Generate(parseCSharpTestSchema(t, os.Getenv("WEBRPC_TEST_RUST_SCHEMA")), "rust", &Config{TemplateOptions: templateOptions}); err != nil {
			fmt.Fprintln(os.Stderr, err)
		}
		os.Exit(0)
	}

	const base = `
webrpc = v1

name = rust-test
version = v1.0.0

struct Item
  - id: uint64

service Items
  - GetItem(id: uint64) => (item: Item)
`

	tt := []struct {
		name   string
		schema string
		opts   map[string]any
		err    string
	}{
		{
			name: "unknown option",
			opts: map[string]any{"pkg": "api"},
			err:  "-pkg=\"api\" is not supported target option\n\nUsage:\n",
		},
		{
			name:   "stream input",
			schema: base + "  - stream Send(id: uint64)\n",
			err:    "rust generator error: stream input is not supported (Items.Send)",
		},
		{
			name:   "colliding fields",
			schema: base + "\nstruct Clash\n  - a_b: string\n  - aB: string\n",
			err:    `rust generator error: fields Clash.a_b and Clash.aB both generate the Rust field "a_b"`,
		},
		{
			name:   "colliding arguments",
			schema: base + "  - Put(a_b: string, aB: string)\n",
			err:    `rust generator error: arguments a_b and aB of Items.Put both generate the Rust name "a_b"`,
		},
		{
			name:   "colliding outputs",
			schema: base + "  - Get() => (a_b: string, aB: string)\n",
			err:    `rust generator error: outputs a_b and aB of Items.Get both generate the Rust name "a_b"`,
		},
		{
			name:   "colliding methods",
			schema: base + "  - Get_Item(id: uint64) => (item: Item)\n",
			err:    `rust generator error: methods Items.GetItem and Items.Get_Item both generate the Rust method "get_item"`,
		},
		{
			name:   "colliding enum members",
			schema: base + "\nenum Kind: uint32\n  - USER_ID\n  - UserId\n",
			err:    `rust generator error: enum members Kind.USER_ID and Kind.UserId both generate the Rust variant "UserId"`,
		},
		{
			name:   "colliding errors",
			schema: base + "\nerror 1 UserID \"a\"\nerror 2 User_ID \"b\"\n",
			err:    `rust generator error: errors UserID and User_ID both generate the Rust constant "USER_ID"`,
		},
		{
			name:   "type named Webrpc",
			schema: base + "\nstruct WebrpcThing\n  - id: uint64\n",
			err:    `rust generator error: the type name "WebrpcThing" starts with Webrpc, which is reserved for generated code`,
		},
		{
			name:   "argument named webrpc_",
			schema: base + "  - Put(webrpc_body: string)\n",
			err:    `rust generator error: the argument webrpc_body of Items.Put generates the Rust name "webrpc_body", which starts with webrpc_ (reserved for generated code)`,
		},
		{
			name:   "type named Transport",
			schema: base + "\nstruct Transport\n  - id: uint64\n",
			err:    `rust generator error: the type name "Transport" collides with a generated Rust name`,
		},
		{
			name:   "type named Self",
			schema: base + "\nstruct Self\n  - id: uint64\n",
			err:    `rust generator error: the type name "Self" collides with a generated Rust name`,
		},
		{
			name:   "type named like the client",
			schema: base + "\nstruct ItemsClient\n  - id: uint64\n",
			err:    "rust generator error: the type ItemsClient collides with the generated Rust type ItemsClient of service Items",
		},
		{
			name:   "service named like a type",
			schema: base + "\nservice Item\n  - Ping()\n",
			err:    `rust generator error: the service name "Item" collides with the type Item`,
		},
		{
			name:   "stream output named webrpcError",
			schema: base + "  - Watch() => stream (webrpcError: string)\n",
			err:    `rust generator error: the stream output webrpcError of Items.Watch uses the wire name "webrpcError", which is reserved for stream errors`,
		},
		{
			name:   "server route placeholder via go.tag.json",
			schema: base + "  - Lookup(LookupRequest) => (Item)\n      + GET /items/{item_id}\n\nstruct LookupRequest\n  - id: uint64\n    + go.tag.json = item_id\n",
			opts:   map[string]any{"server": ""},
			err:    `rust generator error: route GET /items/{item_id} references path param "item_id", which has no matching field (go.tag.json is ignored; use + json = item_id)`,
		},
		{
			name:   "server with a streaming method",
			schema: base + "  - Watch() => stream (id: uint64)\n",
			opts:   map[string]any{"server": ""},
			err:    "rust generator error: streaming methods are not supported yet (Items.Watch)",
		},
		{
			name:   "succinct stream output field named webrpcError",
			schema: base + "  - Watch(WatchRequest) => stream (WatchEvent)\n\nstruct WatchRequest\n  - id: uint64\n\nstruct WatchEvent\n  - failure: string\n    + json = webrpcError\n",
			err:    `rust generator error: the field WatchEvent.failure of the stream output of Items.Watch uses the wire name "webrpcError", which is reserved for stream errors`,
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			ridlSchema := tc.schema
			if ridlSchema == "" {
				ridlSchema = base
			}
			opts, err := json.Marshal(tc.opts)
			if err != nil {
				t.Fatal(err)
			}

			cmd := exec.Command(os.Args[0], "-test.run=^TestRustErrors$")
			cmd.Env = append(os.Environ(), "WEBRPC_TEST_RUST_OPTS="+string(opts), "WEBRPC_TEST_RUST_SCHEMA="+ridlSchema)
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
