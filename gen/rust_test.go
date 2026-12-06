package gen

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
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
		// Schema names are kept as written, so they need not be camel case.
		"#![allow(dead_code, missing_docs, unreachable_pub, non_camel_case_types)]\n",
		// A struct has no serde derive of its own. The derive is on a private copy
		// of its fields, and the struct's Deserialize reads a JSON object only,
		// through WebrpcObjectDeserializer.
		"#[derive(Debug, Clone, PartialEq, Eq, Hash, Default)]\npub struct Item {\n    pub id: u64,\n    pub r#type: ::std::string::String,\n",
		"const _: () = {\n    #[derive(::serde::Serialize, ::serde::Deserialize)]\n    #[serde(remote = \"self::Item\", rename = \"Item\")]\n    struct WebrpcDef {\n        #[serde(rename = \"id\")]\n        id: u64,\n",
		"    impl ::serde::Serialize for self::Item {\n        fn serialize<S: ::serde::Serializer>(&self, serializer: S) -> ::std::result::Result<S::Ok, S::Error> {\n            WebrpcDef::serialize(self, serializer)\n",
		"    impl<'de> ::serde::Deserialize<'de> for self::Item {\n        fn deserialize<D: ::serde::Deserializer<'de>>(deserializer: D) -> ::std::result::Result<Self, D::Error> {\n            WebrpcDef::deserialize(WebrpcObjectDeserializer(deserializer))\n",
		"#[derive(Debug, Clone)]\npub struct WebrpcError {\n    /// The error name, such as `WebrpcBadRequest`: \"error\" in JSON.\n    pub name: ::std::borrow::Cow<'static, str>,\n",
		"    #[serde(remote = \"WebrpcError\", rename = \"WebrpcError\")]\n    struct WebrpcDef {\n",
		"    impl<'de> ::serde::Deserialize<'de> for WebrpcError {\n",
		"struct WebrpcObjectDeserializer<D>(D);\n",
		"        self.0.deserialize_map(visitor)\n",
		"struct WebrpcObjectOnly<T>(T);\n",
		// An enum has written-out serde impls and reads a JSON string only.
		"#[repr(u32)]\n#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord, Hash, Default)]\npub enum Kind {\n    #[default]\n    User = 0,\n    Admin = 1,\n}\n",
		"    #[must_use]\n    pub const fn as_str(&self) -> &'static str {\n        match self {\n            Self::User => \"USER\",\n            Self::Admin => \"admin\",\n        }\n    }\n",
		"        serializer.serialize_str(self.as_str())\n",
		"        webrpc_deserialize_enum(\n            deserializer,\n            \"Kind\",\n            &[\"USER\", \"admin\"],\n            &[Self::User, Self::Admin],\n        )\n",
		"fn webrpc_deserialize_enum<'de, D: ::serde::Deserializer<'de>, T: ::std::marker::Copy>(\n",
		"    deserializer.deserialize_str(WebrpcEnumVisitor { name, names, values })\n",
		// A schema without a map keyed by an enum has no WebrpcShape helpers.
		// "" is the first member: Go writes it for an enum that was never set.
		"                ::std::option::Option::None if v.is_empty() && !self.values.is_empty() => ::std::result::Result::Ok(self.values[0]),\n",
		"        #[serde(rename = \"webrpcVersion\")]\n        webrpc_version: ::std::string::String,\n",
		"        #[serde(rename = \"id\")]\n        id: u64,\n",
		"        #[serde(rename = \"type\")]\n        r#type: ::std::string::String,\n",
		"        #[serde(rename = \"self\")]\n        self_: ::std::string::String,\n",
		"        #[serde(rename = \"userID\")]\n        user_id: ::std::string::String,\n",
		"        #[serde(rename = \"tags\", deserialize_with = \"webrpc_null_as_default\")]\n        tags: ::std::vec::Vec<::std::string::String>,\n",
		"        #[serde(rename = \"blob\", deserialize_with = \"webrpc_null_as_default\")]\n        blob: Base64Bytes,\n",
		"        #[serde(rename = \"big\")]\n        big: BigInt,\n",
		"        #[serde(rename = \"nick\", default, skip_serializing_if = \"::std::option::Option::is_none\")]\n        nick: ::std::option::Option<::std::string::String>,\n",
		// Recursive edges are Option<Box<_>>; a required one has no default.
		"        #[serde(rename = \"parent\")]\n        parent: ::std::option::Option<::std::boxed::Box<self::Node>>,\n",
		"        #[serde(rename = \"next\", default, skip_serializing_if = \"::std::option::Option::is_none\")]\n        next: ::std::option::Option<::std::boxed::Box<self::Node>>,\n",
		"        #[serde(rename = \"children\", deserialize_with = \"webrpc_null_as_default\")]\n        children: ::std::vec::Vec<self::Node>,\n",
		// Int-backed enums are strings on the wire, with the json meta as the value.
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
	// The schema has an enum, but no map keyed by one.
	for _, unwanted := range []string{"pub struct Null", "chrono", "WebrpcShape"} {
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
		// A method without a comment is documented with its route.
		"    /// `POST /rpc/Items/GetItem`\n",
		"    fn get_item(&self, ctx: &RequestContext, id: u64) -> impl ::std::future::Future<Output = ::std::result::Result<self::Item, WebrpcError>> + ::std::marker::Send;\n",
		"impl<S: self::Items> ItemsServer<S> {\n",
		"            \"/rpc/Items/GetItem\" => {\n",
		"<S as self::Items>::get_item(&self.service, &ctx, webrpc_args.id)",
		// The private argument struct is decoded from a JSON object only.
		"let WebrpcObjectOnly(webrpc_args) = webrpc_read_json::<_, WebrpcObjectOnly<WebrpcArgs>>(body, self.options.max_body_size).await?;",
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
		"        Self { parts, status: ::std::sync::atomic::AtomicU16::new(0) }\n",
		"    pub fn status(&self) -> ::std::option::Option<::http::StatusCode> {\n",
		"impl ::std::default::Default for RequestContext {\n",
		"let ctx = RequestContext::from(parts);",
		// A method without a comment is documented with its first route.
		"    /// `GET /rpc/items/{id}`\n    fn get_item(",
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

// Streaming methods get a writer argument and an ndjson body (plan section 3.10).
func TestRustServerStream(t *testing.T) {
	schema := strings.Replace(rustTestSchema, "  - GetItem(id: uint64) => (item: Item)", "  - GetItem(id: uint64) => (item: Item)\n  - Watch(from: uint64) => stream (id: uint64, label?: string)", 1)
	out, err := Generate(parseCSharpTestSchema(t, schema), "rust", &Config{TemplateOptions: map[string]any{"server": ""}})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"// futures-channel = \"0.3\"\n// futures-core = \"0.3\"\n",
		"    fn watch(&self, ctx: &RequestContext, from: u64, stream: ItemsWatchWriter) -> impl ::std::future::Future<Output = ::std::result::Result<(), WebrpcError>> + ::std::marker::Send;",
		"pub struct ItemsWatchWriter {\n",
		"        id: u64,\n        label: ::std::option::Option<&str>,\n    ) -> ::std::result::Result<(), WebrpcError> {",
		"    pub keep_alive: ::std::option::Option<KeepAlive>,\n",
		"pub struct KeepAlive {\n",
		"    pub fn new<F, Fut>(interval: ::std::time::Duration, sleep: F) -> Self\n",
		"    pub fn keep_alive(mut self, keep_alive: KeepAlive) -> Self {\n",
		"    pub fn on_error(mut self, hook: impl ::std::ops::Fn(&RequestContext, &WebrpcError)",
		"impl ::std::convert::From<::http::request::Parts> for RequestContext {\n",
		"    Stream(WebrpcStreamBody),\n",
		"let webrpc_ctx = ::std::sync::Arc::clone(&ctx);",
		"webrpc_closer.close_channel();",
	} {
		if !strings.Contains(out.Code, want) {
			t.Errorf("generated code does not contain:\n%s", want)
		}
	}

	// Without streaming methods there is no keep-alive option.
	plain, err := Generate(parseCSharpTestSchema(t, rustTestSchema), "rust", &Config{TemplateOptions: map[string]any{"server": ""}})
	if err != nil {
		t.Fatal(err)
	}
	for _, unwanted := range []string{"KeepAlive", "futures-channel", "webrpc_closer", "::std::sync::Arc::new(RequestContext"} {
		if strings.Contains(plain.Code, unwanted) {
			t.Errorf("%s generated for a schema without streams", unwanted)
		}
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
		"#[derive(Debug, Default)]\npub struct Upload {\n    pub file: WebrpcFile,\n    pub maybe: ::std::option::Option<WebrpcFile>,\n",
		"    #[serde(remote = \"self::Upload\", rename = \"Upload\")]\n",
		"        #[serde(rename = \"file\", default)]\n        file: WebrpcFile,\n",
		"        #[serde(rename = \"maybe\", default, skip_serializing_if = \"::std::option::Option::is_none\", skip_deserializing)]\n        maybe: ::std::option::Option<WebrpcFile>,\n",
		"        #[serde(rename = \"files\", deserialize_with = \"webrpc_deserialize_files\")]\n        files: ::std::vec::Vec<WebrpcFile>,\n",
		"        #[serde(rename = \"moreFiles\", default, serialize_with = \"webrpc_serialize_optional_files\", deserialize_with = \"webrpc_deserialize_optional_files\")]\n        more_files: ::std::option::Option<::std::vec::Vec<WebrpcFile>>,\n",
		"#[derive(Debug, Clone, PartialEq, Eq, Hash, Default)]\npub struct DownloadRequest {\n",
		"pub struct WebrpcFile {\n",
		"    pub fn from_bytes(bytes: impl ::std::convert::Into<::bytes::Bytes>) -> Self {\n",
		"    pub fn with_name(mut self, name: impl ::std::convert::Into<::std::string::String>) -> Self {\n",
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

// A service name may start in lower case, so it can be a Rust keyword. The
// trait is then a raw identifier; the server, the client and the route keep
// the schema name. (Type and error names start in upper case.)
func TestRustServiceNamedLikeAKeyword(t *testing.T) {
	const schema = `
webrpc = v1

name = rust-test
version = v1.0.0
basepath = /rpc

service gen
  - Ping()
  - Pong()
      + GET /pong
  - Tick(from: uint32) => stream (n: uint32)
`
	out, err := Generate(parseCSharpTestSchema(t, schema), "rust", &Config{TemplateOptions: map[string]any{"server": "", "client": ""}})
	if err != nil {
		t.Fatal(err)
	}
	// A schema without enums has no enum helper.
	if strings.Contains(out.Code, "webrpc_deserialize_enum") {
		t.Error("generated code has the enum helper, but the schema has no enum")
	}
	for _, want := range []string{
		"pub trait r#gen: ::std::marker::Send + ::std::marker::Sync + 'static {\n",
		"pub struct genServer<S> {\n",
		"impl<S: self::r#gen> genServer<S> {\n",
		"    S: self::r#gen,\n",
		"<S as self::r#gen>::ping(&self.service, &ctx)",
		// A REST route calls through the trait name too.
		"<S as self::r#gen>::pong(&self.service, &ctx)",
		// A streaming method's writer is named after the service, unescaped.
		"pub struct genTickWriter {\n",
		"fn tick(&self, ctx: &RequestContext, from: u32, stream: genTickWriter)",
		"let webrpc_stream = genTickWriter { tx: webrpc_tx };",
		"<S as self::r#gen>::tick(&webrpc_service, &webrpc_ctx, ",
		// With a REST route in the service, paths are matched by segments.
		"webrpc_rest_match::<0>(webrpc_segs, webrpc_method == \"POST\", &[\"rpc\", \"gen\", \"Ping\"])",
		"pub struct genClient<T> {\n",
		"webrpc_call(&self.transport, webrpc_base_url, \"/rpc/gen/Ping\", ",
	} {
		if !strings.Contains(out.Code, want) {
			t.Errorf("generated code does not contain:\n%s", want)
		}
	}
}

// rustMetaSchema is a JSON schema: only JSON can put a json meta on a method
// argument. Go names such an argument by its json meta in JSON bodies, and by
// its schema name in a URL and as a multipart part.
const rustMetaSchema = `{
	"webrpc": "v1",
	"name": "rust-meta",
	"version": "v1.0.0",
	"basepath": "/rpc/",
	"services": [{
		"name": "Meta",
		"methods": [
			{
				"name": "Update",
				ROUTES
				"inputs": [
					{"name": "userId", "type": "uint64", "optional": false, "meta": [{"json": "user_id"}]},
					{"name": "displayName", "type": "string", "optional": false, "meta": [{"json": "display_name"}]},
					{"name": "note", "type": "string", "optional": true, "meta": [{"json": "n"}]},
					{"name": "secret", "type": "string", "optional": false, "meta": [{"json": "-"}]}
				],
				"outputs": [
					{"name": "fullName", "type": "string", "optional": false, "meta": [{"json": "full_name"}]}
				]
			},
			{
				"name": "Store",
				"inputs": [
					{"name": "docs", "type": "[]file", "optional": false, "meta": [{"json": "documents"}]},
					{"name": "title", "type": "string", "optional": false}
				],
				"outputs": [
					{"name": "count", "type": "uint32", "optional": false}
				]
			}
		]
	}]
}`

func TestRustArgumentJSONNames(t *testing.T) {
	generate := func(routes string, opts map[string]any) string {
		t.Helper()
		s, err := schema.ParseSchemaJSON([]byte(strings.Replace(rustMetaSchema, "ROUTES", routes, 1)))
		if err != nil {
			t.Fatal(err)
		}
		out, err := Generate(s, "rust", &Config{TemplateOptions: opts})
		if err != nil {
			t.Fatal(err)
		}
		return out.Code
	}
	expect := func(code string, wants ...string) {
		t.Helper()
		for _, want := range wants {
			if !strings.Contains(code, want) {
				t.Errorf("generated code does not contain:\n%s", want)
			}
		}
	}

	expect(generate("", map[string]any{"server": ""}),
		"                        #[serde(rename = \"user_id\")]\n                        user_id: u64,\n",
		"                        #[serde(rename = \"display_name\")]\n                        display_name: ::std::string::String,\n",
		"                        #[serde(rename = \"n\", default)]\n                        note: ::std::option::Option<::std::string::String>,\n",
		// json = - keeps the argument off the wire, as Go's json:"-" does.
		"                        #[serde(skip)]\n                        secret: ::std::string::String,\n",
		"                        #[serde(rename = \"full_name\")]\n                        full_name: &'a ::std::string::String,\n",
		// A file argument: the part has the argument name, the JSON key the json name.
		"                        #[serde(rename = \"documents\", deserialize_with = \"webrpc_deserialize_files\")]\n                        docs: ::std::vec::Vec<WebrpcFile>,\n",
		"WebrpcUpload::begin(&ctx, body, self.options.max_body_size, &[\"docs\"]).await?;",
		"webrpc_file_counts(&webrpc_json, &[(\"documents\", ::std::option::Option::None)])?;",
		"webrpc_args.docs = webrpc_upload.files(\"docs\", 0, webrpc_count).await?;",
		"let WebrpcObjectOnly(mut webrpc_args) = webrpc_decode_upload_json::<WebrpcObjectOnly<WebrpcArgs>>(&webrpc_json)?;",
	)

	expect(generate("", map[string]any{"client": ""}),
		"            #[serde(rename = \"user_id\")]\n            user_id: &'a u64,\n",
		"            #[serde(rename = \"n\", skip_serializing_if = \"::std::option::Option::is_none\")]\n            note: ::std::option::Option<&'a str>,\n",
		"            #[serde(skip)]\n            secret: &'a str,\n",
		"            #[serde(rename = \"full_name\")]\n            full_name: ::std::string::String,\n",
		"            #[serde(rename = \"documents\")]\n            docs: &'a ::std::vec::Vec<WebrpcFile>,\n",
		"webrpc_parts.extend(docs.into_iter().map(|webrpc_f| (\"docs\", webrpc_f)));",
		"let WebrpcObjectOnly(webrpc_ret) = webrpc_from_json::<WebrpcObjectOnly<WebrpcRet>>(&webrpc_body)?;",
	)

	// REST: the URL binds the argument by its schema name; the body uses the json names.
	expect(generate(`"routes": [{"verb": "POST", "path": "/users/{userId}"}],`, map[string]any{"client": ""}),
		"        struct WebrpcRestBody<'a> {\n            #[serde(rename = \"display_name\")]\n            display_name: &'a str,\n            #[serde(rename = \"n\", skip_serializing_if = \"::std::option::Option::is_none\")]\n            note: ::std::option::Option<&'a str>,\n        }\n",
		"webrpc_push_path_param(&mut webrpc_path, \"userId\", &webrpc_pval)?;",
		// The skipped argument is in neither the URL nor the body; it is still used once.
		"        let _ = &secret;\n        let mut webrpc_path = ::std::string::String::new();\n",
		"            #[serde(rename = \"full_name\")]\n            full_name: ::std::string::String,\n",
		"                let WebrpcObjectOnly(webrpc_ret) = webrpc_from_json::<WebrpcObjectOnly<WebrpcRet>>(&webrpc_body)?;",
	)

	// REST server: the private struct of the route keeps the serde attributes.
	// The argument the path binds is optional and keyed by its json name; the
	// path parameter itself has the schema name. The body is an object or null.
	expect(generate(`"routes": [{"verb": "POST", "path": "/users/{userId}"}],`, map[string]any{"server": ""}),
		"                    struct WebrpcRestArgs {\n                        #[serde(rename = \"user_id\", default)]\n                        user_id: ::std::option::Option<u64>,\n                        #[serde(rename = \"display_name\")]\n                        display_name: ::std::string::String,\n                        #[serde(rename = \"n\", default)]\n                        note: ::std::option::Option<::std::string::String>,\n                        #[serde(skip)]\n                        secret: ::std::string::String,\n                    }\n",
		"webrpc_rest_param(\"path\", \"userId\", \"uint64\", webrpc_p0, <u64 as WebrpcRestScalar>::webrpc_parse)?",
		"    webrpc_decode_json::<::std::option::Option<WebrpcObjectOnly<T>>>(&body).map(|args| match args {\n",
	)
	// A succinct request struct: its fields come from rustField in wire mode.
	const succinct = `
webrpc = v1

name = rust-test
version = v1.0.0
basepath = /rpc

struct Inner
  - displayName: string
    + json = display_name

struct Wrap
  - id: uint64
  - inner: Inner
  - optInner?: Inner
    + json = opt_inner
  - tags: []string

service Wraps
  - Put(Wrap) => (Wrap)
      + PUT /wraps/{id}
`
	out, err := Generate(parseCSharpTestSchema(t, succinct), "rust", &Config{TemplateOptions: map[string]any{"server": ""}})
	if err != nil {
		t.Fatal(err)
	}
	expect(out.Code,
		"                    struct WebrpcRestArgs {\n                        #[serde(rename = \"id\", default)]\n                        id: ::std::option::Option<u64>,\n                        #[serde(rename = \"inner\", deserialize_with = \"webrpc_null_as_default\")]\n                        inner: self::Inner,\n                        #[serde(rename = \"opt_inner\", default, skip_serializing_if = \"::std::option::Option::is_none\")]\n                        opt_inner: ::std::option::Option<self::Inner>,\n                        #[serde(rename = \"tags\", deserialize_with = \"webrpc_null_as_default\")]\n                        tags: ::std::vec::Vec<::std::string::String>,\n                    }\n",
	)
}

func TestRustLargeErrorCode(t *testing.T) {
	// The schema keeps an error code in an int.
	if strconv.IntSize < 64 {
		t.Skip("an error code above 32 bits needs a 64-bit int")
	}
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
		// A schema that starts with "{" is a JSON schema; any other is RIDL.
		var s *schema.WebRPCSchema
		if src := os.Getenv("WEBRPC_TEST_RUST_SCHEMA"); strings.HasPrefix(src, "{") {
			var err error
			if s, err = schema.ParseSchemaJSON([]byte(src)); err != nil {
				t.Fatal(err)
			}
		} else {
			s = parseCSharpTestSchema(t, src)
		}
		if _, err := Generate(s, "rust", &Config{TemplateOptions: templateOptions}); err != nil {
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
			name:   "stream output with the json name webrpcError",
			schema: `{"webrpc": "v1", "name": "rust-test", "version": "v1.0.0", "services": [{"name": "Items", "methods": [{"name": "Watch", "streamOutput": true, "inputs": [], "outputs": [{"name": "failure", "type": "string", "optional": false, "meta": [{"json": "webrpcError"}]}]}]}]}`,
			err:    `rust generator error: the stream output failure of Items.Watch uses the wire name "webrpcError", which is reserved for stream errors`,
		},
		{
			name:   "service named self",
			schema: strings.Replace(base, "service Items", "service self", 1),
			err:    `rust generator error: the service name "self" is a Rust keyword that cannot be a raw identifier`,
		},
		{
			name:   "server route placeholder via go.tag.json",
			schema: base + "  - Lookup(LookupRequest) => (Item)\n      + GET /items/{item_id}\n\nstruct LookupRequest\n  - id: uint64\n    + go.tag.json = item_id\n",
			opts:   map[string]any{"server": ""},
			err:    `rust generator error: route GET /items/{item_id} references path param "item_id", which has no matching field (go.tag.json is ignored; use + json = item_id)`,
		},
		{
			name:   "succinct stream output field named webrpcError",
			schema: base + "  - Watch(WatchRequest) => stream (WatchEvent)\n\nstruct WatchRequest\n  - id: uint64\n\nstruct WatchEvent\n  - failure: string\n    + json = webrpcError\n",
			err:    `rust generator error: the field WatchEvent.failure of the stream output of Items.Watch uses the wire name "webrpcError", which is reserved for stream errors`,
		},
		{
			name:   "succinct stream output map",
			schema: `{"webrpc":"v1","name":"s","version":"v1","services":[{"name":"S","methods":[{"name":"Watch","succinct":true,"streamOutput":true,"inputs":[],"outputs":[{"name":"m","type":"map<string,any>"}]}]}]}`,
			err:    `rust generator error: succinct stream output of type map<string,any> is not supported (S.Watch); use a named output`,
		},
		{
			name:   "succinct stream output any",
			schema: `{"webrpc":"v1","name":"s","version":"v1","services":[{"name":"S","methods":[{"name":"Watch","succinct":true,"streamOutput":true,"inputs":[],"outputs":[{"name":"v","type":"any"}]}]}]}`,
			err:    `rust generator error: succinct stream output of type any is not supported (S.Watch); use a named output`,
		},
		{
			name:   "succinct stream output map alias",
			schema: `{"webrpc":"v1","name":"s","version":"v1","types":[{"kind":"alias","name":"Payload","type":"map<string,string>"}],"services":[{"name":"S","methods":[{"name":"Watch","succinct":true,"streamOutput":true,"inputs":[],"outputs":[{"name":"m","type":"Payload"}]}]}]}`,
			err:    `rust generator error: succinct stream output of type map<string,string> is not supported (S.Watch); use a named output`,
		},
		{
			name:   "succinct stream output chained map alias",
			schema: `{"webrpc":"v1","name":"s","version":"v1","types":[{"kind":"alias","name":"Inner","type":"map<string,string>"},{"kind":"alias","name":"Outer","type":"Inner"}],"services":[{"name":"S","methods":[{"name":"Watch","succinct":true,"streamOutput":true,"inputs":[],"outputs":[{"name":"m","type":"Outer","optional":true}]}]}]}`,
			err:    `rust generator error: succinct stream output of type map<string,string> is not supported (S.Watch); use a named output`,
		},
		{
			name:   "succinct stream output any alias",
			schema: `{"webrpc":"v1","name":"s","version":"v1","types":[{"kind":"alias","name":"Dyn","type":"any"}],"services":[{"name":"S","methods":[{"name":"Watch","succinct":true,"streamOutput":true,"inputs":[],"outputs":[{"name":"v","type":"Dyn"}]}]}]}`,
			err:    `rust generator error: succinct stream output of type any is not supported (S.Watch); use a named output`,
		},
		{
			name:   "succinct stream output chained any alias",
			schema: `{"webrpc":"v1","name":"s","version":"v1","types":[{"kind":"alias","name":"Inner","type":"any"},{"kind":"alias","name":"Outer","type":"Inner"}],"services":[{"name":"S","methods":[{"name":"Watch","succinct":true,"streamOutput":true,"inputs":[],"outputs":[{"name":"v","type":"Outer","optional":true}]}]}]}`,
			err:    `rust generator error: succinct stream output of type any is not supported (S.Watch); use a named output`,
		},
		{
			name:   "json schema map alias",
			schema: `{"webrpc":"v1","name":"s","version":"v1","types":[{"kind":"alias","name":"Inner","type":"map<string,string>"},{"kind":"alias","name":"Outer","type":"Inner"}],"services":[{"name":"S","methods":[{"name":"Watch","streamOutput":true,"inputs":[],"outputs":[{"name":"item","type":"Outer"}]}]}]}`,
			err:    `rust generator error: alias Inner to map type map<string,string> is not supported in JSON schemas`,
		},
		{
			name:   "int enum invalid discriminant",
			schema: `{"webrpc":"v1","name":"s","version":"v1","types":[{"kind":"enum","name":"Bad","type":"uint8","fields":[{"name":"A","value":"notanint"}]}]}`,
			err:    `rust generator error: enum Bad.A has invalid u8 discriminant "notanint"`,
		},
		{
			name:   "int enum out of range u8",
			schema: `{"webrpc":"v1","name":"s","version":"v1","types":[{"kind":"enum","name":"Bad","type":"uint8","fields":[{"name":"A","value":"256"}]}]}`,
			err:    `rust generator error: enum Bad.A discriminant "256" is out of range for u8`,
		},
		{
			name:   "int enum negative in unsigned",
			schema: `{"webrpc":"v1","name":"s","version":"v1","types":[{"kind":"enum","name":"Bad","type":"uint64","fields":[{"name":"A","value":"-1"}]}]}`,
			err:    `rust generator error: enum Bad.A discriminant "-1" is out of range for u64`,
		},
		{
			name:   "int enum out of range u64",
			schema: `{"webrpc":"v1","name":"s","version":"v1","types":[{"kind":"enum","name":"Bad","type":"uint64","fields":[{"name":"A","value":"18446744073709551616"}]}]}`,
			err:    `rust generator error: enum Bad.A discriminant "18446744073709551616" is out of range for u64`,
		},
		{
			name:   "int enum out of range i64 min",
			schema: `{"webrpc":"v1","name":"s","version":"v1","types":[{"kind":"enum","name":"Bad","type":"int64","fields":[{"name":"A","value":"-9223372036854775809"}]}]}`,
			err:    `rust generator error: enum Bad.A discriminant "-9223372036854775809" is out of range for i64`,
		},
		{
			name:   "int enum duplicate numeric value",
			schema: `{"webrpc":"v1","name":"s","version":"v1","types":[{"kind":"enum","name":"Dup","type":"int32","fields":[{"name":"First","value":"+00"},{"name":"Second","value":"-0"}]}]}`,
			err:    `rust generator error: enum Dup members First and Second have duplicate numeric value 0`,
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

func TestRustCombinedFileAndRestHelperNames(t *testing.T) {
	const src = `webrpc = v1

name = rust-file-rest-combined
version = v1.0.0

service Mixed
  - GetItem(id: string) => (name: string)
      + GET /items/{id}
  - Download(name: string) => (data: file)
`
	out, err := Generate(parseCSharpTestSchema(t, src), "rust", &Config{
		TemplateOptions: map[string]any{"client": "", "server": ""},
	})
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(out.Code, "fn webrpc_percent_decode("); n != 1 {
		t.Errorf("expected 1 fn webrpc_percent_decode definition, got %d", n)
	}
	if n := strings.Count(out.Code, "fn webrpc_file_percent_decode("); n != 1 {
		t.Errorf("expected 1 fn webrpc_file_percent_decode definition, got %d", n)
	}
}

// Client methods and stream sends borrow what they only serialize (H1):
// strings as &str, lists as &[T], maps, structs, any, bigint and bytes as &T,
// optional ones as Option<&T>. Scalars, enums, timestamps and arguments that
// hold a file stay by value, and the server trait keeps owned arguments.
func TestRustClientBorrows(t *testing.T) {
	const src = `webrpc = v1

name = borrow
version = v1.0.0

enum Kind: uint32
  - A
  - B

struct Item
  - id: uint64

struct Upload
  - f: file
  - note: string

service S
  - Call(s: string, n: uint32, l: []int32, m: map<string,int32>, a: any, b: bigint, bs: []byte, k: Kind, t: timestamp, it: Item, os?: string, ol?: []Item, on?: uint32) => ()
  - Succ(Item) => (Item)
  - Up(f: file, u: Upload, note: string) => ()
  - Watch(it: Item) => stream (s: string, it?: Item, n: uint32)
  - WatchItems(Item) => stream (Item)
`
	out, err := Generate(parseCSharpTestSchema(t, src), "rust", &Config{
		TemplateOptions: map[string]any{"client": "", "server": ""},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"&self, s: &str, n: u32, l: &[i32], m: &::std::collections::BTreeMap<::std::string::String, i32>, a: &::serde_json::Value, b: &BigInt, bs: &Base64Bytes, k: self::Kind, t: ::chrono::DateTime<::chrono::Utc>, it: &self::Item, os: ::std::option::Option<&str>, ol: ::std::option::Option<&[self::Item]>, on: ::std::option::Option<u32>,\n",
		"&WebrpcArgs { s, n: &n, l, m, a, b, bs, k: &k, t: &t, it, os, ol, on: on.as_ref() }",
		"        &self, req: &self::Item,\n    ) -> ::std::result::Result<self::Item, WebrpcError> {",
		"webrpc_call(&self.transport, webrpc_base_url, \"/rpc/S/Succ\", req, true)",
		// The file parts are moved into the body.
		"        &self, f: WebrpcFile, u: self::Upload, note: &str,\n",
		"        s: &str,\n        it: ::std::option::Option<&self::Item>,\n        n: u32,\n",
		"webrpc_stream_line(&WebrpcRet { s, it, n: &n })",
		"        resp: &self::Item,\n",
		"webrpc_stream_line(resp)",
		// The server trait takes owned arguments.
		"fn call(&self, ctx: &RequestContext, s: ::std::string::String, n: u32, l: ::std::vec::Vec<i32>,",
		"fn succ(&self, ctx: &RequestContext, req: self::Item)",
	} {
		if !strings.Contains(out.Code, want) {
			t.Errorf("generated code does not contain:\n%s", want)
		}
	}
}

func TestRustNamedChainedMapAliasStream(t *testing.T) {
	// Named stream output using chained map aliases in RIDL generates cleanly
	// (RIDL parses alias underlying map types, unlike JSON schemas).
	const src = `webrpc = v1

name = chained-map-stream
version = v1.0.0

type Inner: map<string, string>
type Outer: Inner

service S
  - Watch() => stream (item: Outer)
`
	out, err := Generate(parseCSharpTestSchema(t, src), "rust", &Config{
		TemplateOptions: map[string]any{"client": "", "server": ""},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"pub type Inner = ::std::collections::BTreeMap<::std::string::String, ::std::string::String>;",
		"pub type Outer = self::Inner;",
		"pub struct SWatchReader<B>",
		"impl<B> ::futures_core::Stream for SWatchReader<B>\n",
		"pub struct SWatchWriter",
	} {
		if !strings.Contains(out.Code, want) {
			t.Errorf("generated code does not contain:\n%s", want)
		}
	}
}

func TestRustDeprecated(t *testing.T) {
	const src = `webrpc = v1

name = rust-deprecated
version = v1.0.0

service Api
  - Current() => (ok: bool)
  - OldRpc() => (ok: bool)
    + @deprecated = "Use Current instead."
  - OldBare() => (ok: bool)
    + @deprecated
  - OldRest(id: string) => (ok: bool)
    + GET /old/{id}
    + @deprecated = "Use Current"
  - OldStream() => stream (n: uint32)
    + @deprecated = "No longer streamed"
`
	out, err := Generate(parseCSharpTestSchema(t, src), "rust", &Config{
		TemplateOptions: map[string]any{"client": "", "server": ""},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		// Server trait methods
		"    #[deprecated(note = \"Use Current instead.\")]\n    fn old_rpc(",
		"    #[deprecated]\n    fn old_bare(",
		"    #[deprecated(note = \"Use Current\")]\n    fn old_rest(",
		"    #[deprecated(note = \"No longer streamed\")]\n    fn old_stream(",
		// Client methods
		"    #[deprecated(note = \"Use Current instead.\")]\n    pub async fn old_rpc(",
		"    #[deprecated]\n    pub async fn old_bare(",
		"    #[deprecated(note = \"Use Current\")]\n    pub async fn old_rest(",
		"    #[deprecated(note = \"No longer streamed\")]\n    pub async fn old_stream(",
		// Generated server dispatch suppresses the deprecation lint (RPC, REST, streaming)
		"#[allow(deprecated)] <S as self::Api>::old_rpc(&self.service, &ctx).await",
		"#[allow(deprecated)] <S as self::Api>::old_bare(&self.service, &ctx).await",
		"#[allow(deprecated)] <S as self::Api>::old_rest(&self.service, &ctx, webrpc_args.id.unwrap_or_default()).await",
		"#[allow(deprecated)] <S as self::Api>::old_stream(&webrpc_service, &webrpc_ctx, webrpc_stream).await",
	} {
		if !strings.Contains(out.Code, want) {
			t.Errorf("generated code does not contain:\n%s", want)
		}
	}
	// Non-deprecated method must not carry #[deprecated] or #[allow(deprecated)].
	if strings.Contains(out.Code, "#[allow(deprecated)] <S as self::Api>::current(") {
		t.Errorf("non-deprecated method current should not have #[allow(deprecated)]")
	}
}

func TestRustS2StyleAudit(t *testing.T) {
	const src = `webrpc = v1

name = rust-s2
version = v1.0.0

enum IntKind: int32
  - ZERO = 0
  - ONE = 1
  - TEN = 10
    + json = ten

enum StrKind: string
  - ALPHA = "alpha"
  - BETA = "beta"

struct Plain
  - id: uint64
  - kind: IntKind
  - counts: map<IntKind, uint32>
  - n: null

struct WithFloat
  - score: float64

struct TransitiveFloat
  - inner: WithFloat

struct WithAny
  - dynVal: any

struct RecHash
  - id: uint64
  - next?: RecHash

service S2
  - Watch() => stream (n: uint32)
`
	out, err := Generate(parseCSharpTestSchema(t, src), "rust", &Config{
		TemplateOptions: map[string]any{"client": "", "server": ""},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		// M2: #[repr(i32)] + explicit discriminants for int enum, no repr for string enum, as_str + Display
		"#[repr(i32)]\n#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord, Hash, Default)]\npub enum IntKind {\n    #[default]\n    Zero = 0,\n    One = 1,\n    Ten = 10,\n}\n",
		"\n#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord, Hash, Default)]\npub enum StrKind {\n    #[default]\n    Alpha,\n    Beta,\n}\n",
		"impl ::std::fmt::Display for self::IntKind {",
		"impl ::std::fmt::Display for self::StrKind {",
		// M4: Eq + Hash on Plain and RecHash; omitted on WithFloat, TransitiveFloat, WithAny
		"#[derive(Debug, Clone, PartialEq, Eq, Hash, Default)]\npub struct Plain {",
		"#[derive(Debug, Clone, PartialEq, Eq, Hash, Default)]\npub struct RecHash {",
		"#[derive(Debug, Clone, PartialEq, Default)]\npub struct WithFloat {",
		"#[derive(Debug, Clone, PartialEq, Default)]\npub struct TransitiveFloat {",
		"#[derive(Debug, Clone, PartialEq, Default)]\npub struct WithAny {",
		// M1: Debug on client, server, options, RequestContext, bodies, writer, reader
		"impl ::std::fmt::Debug for RequestContext {",
		"impl ::std::fmt::Debug for ServerOptions {",
		"impl ::std::fmt::Debug for KeepAlive {",
		"impl ::std::fmt::Debug for ResponseBody {",
		"impl<S> ::std::fmt::Debug for S2Server<S> {",
		"impl ::std::fmt::Debug for S2WatchWriter {",
		"impl ::std::fmt::Debug for RequestBody {",
		"impl<T> ::std::fmt::Debug for S2Client<T> {",
		"impl<B> ::std::fmt::Debug for S2WatchReader<B> {",
		// M8: #[must_use]
		"    #[must_use]\n    pub const fn new(",
		"    #[must_use]\n    pub fn with_cause(",
		"    #[must_use]\n    pub fn is(",
		"    #[must_use]\n    pub fn kind(",
		"    #[must_use]\n    pub fn with_options(",
		// L3: Transport for &T and Arc<T>
		"impl<T: Transport + ?::std::marker::Sized> Transport for &T {",
		"impl<T: Transport + ?::std::marker::Sized> Transport for ::std::sync::Arc<T> {",
		// L4: BodyError::source() delegates
		"impl ::std::error::Error for BodyError {\n    fn source(&self) -> ::std::option::Option<&(dyn ::std::error::Error + 'static)> {\n        self.0.source()\n    }\n}",
		// L10: blank line before reader struct (no "}pub struct")
		"}\n\n/// Reads the items of S2.Watch: call `next`, or use it as a\n/// `futures_core::Stream`.\npub struct S2WatchReader<B> {",
	} {
		if !strings.Contains(out.Code, want) {
			t.Errorf("generated code does not contain:\n%s", want)
		}
	}
	if strings.Contains(out.Code, "}pub struct ") {
		t.Errorf("generated code must not contain %q", "}pub struct ")
	}

	// JSON schema: full signed/u64 enum ranges with canonicalized discriminants,
	// plus chained alias to float64 disabling Eq/Hash on Point.
	const jsonSrc = `{
		"webrpc": "v1",
		"name": "s2-json",
		"version": "v1.0.0",
		"types": [
			{"kind": "enum", "name": "SignedExtremes", "type": "int64", "fields": [
				{"name": "Min", "value": "-9223372036854775808"},
				{"name": "Zero", "value": "-0"},
				{"name": "Seven", "value": "+007"},
				{"name": "Max", "value": "9223372036854775807"}
			]},
			{"kind": "enum", "name": "UnsignedExtremes", "type": "uint64", "fields": [
				{"name": "Zero", "value": "000"},
				{"name": "Max", "value": "18446744073709551615"}
			]},
			{"kind": "alias", "name": "Real", "type": "float64"},
			{"kind": "alias", "name": "Num", "type": "Real"},
			{"kind": "struct", "name": "Point", "fields": [
				{"name": "x", "type": "Num"}
			]},
			{"kind": "struct", "name": "Plain", "fields": [
				{"name": "id", "type": "uint64"}
			]}
		]
	}`
	s, err := schema.ParseSchemaJSON([]byte(jsonSrc))
	if err != nil {
		t.Fatal(err)
	}
	jsonOut, err := Generate(s, "rust", &Config{})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"#[repr(i64)]\n#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord, Hash, Default)]\npub enum SignedExtremes {\n    #[default]\n    Min = -9223372036854775808,\n    Zero = 0,\n    Seven = 7,\n    Max = 9223372036854775807,\n}\n",
		"#[repr(u64)]\n#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord, Hash, Default)]\npub enum UnsignedExtremes {\n    #[default]\n    Zero = 0,\n    Max = 18446744073709551615,\n}\n",
		"#[derive(Debug, Clone, PartialEq, Default)]\npub struct Point {",
		"#[derive(Debug, Clone, PartialEq, Eq, Hash, Default)]\npub struct Plain {",
	} {
		if !strings.Contains(jsonOut.Code, want) {
			t.Errorf("JSON generated code does not contain:\n%s", want)
		}
	}
}

func TestRustServerNoTower(t *testing.T) {
	const src = `webrpc = v1

name = rust-no-tower
version = v1.0.0

service Api
  - Ping() => (ok: bool)
  - GetItem(id: string) => (name: string)
      + GET /items/{id}
  - Upload(data: file) => (data: file)
  - Watch() => stream (n: uint32)
`
	withTower, err := Generate(parseCSharpTestSchema(t, src), "rust", &Config{
		TemplateOptions: map[string]any{"server": ""},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"// tower-service = \"0.3\"\n",
		"impl<S, B> ::tower_service::Service<::http::Request<B>> for ApiServer<S>",
		"pub async fn handle<B>(&self, request: ::http::Request<B>) -> ::http::Response<ResponseBody>",
	} {
		if !strings.Contains(withTower.Code, want) {
			t.Errorf("default -server output does not contain:\n%s", want)
		}
	}

	noTower, err := Generate(parseCSharpTestSchema(t, src), "rust", &Config{
		TemplateOptions: map[string]any{"server": "", "tower": "false"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(noTower.Code, "pub async fn handle<B>(&self, request: ::http::Request<B>) -> ::http::Response<ResponseBody>") {
		t.Errorf("-tower=false output missing handle()")
	}
	for _, unwanted := range []string{"tower_service", "tower-service"} {
		if strings.Contains(noTower.Code, unwanted) {
			t.Errorf("-tower=false output must not contain %q", unwanted)
		}
	}
}

// A map keyed by an enum is read through its WebrpcShape, which refuses ""
// next to the first member's name, wherever the map is.
func TestRustEnumKeyedMaps(t *testing.T) {
	const src = `webrpc = v1

name = enum-maps
version = v1.0.0

enum Color: string
  - Red
  - Blue

enum Level: uint32
  - Low = 1
  - High = 2

type Counts: map<Level,uint32>
type CountsAgain: Counts

struct Maps
  - byColor: map<Color,uint32>
  - opt?: map<Level,string>
  - nested: []map<string,map<Color,uint32>>
  - aliased: CountsAgain
  - plain: map<string,Color>
  - blob: []byte
  - colors: []Color

service S
  - Get(byColor: map<Color,uint32>, opt?: CountsAgain) => (byColor: map<Color,uint32>)
  - Watch() => stream (item: Counts)
`
	out, err := Generate(parseCSharpTestSchema(t, src), "rust", &Config{
		TemplateOptions: map[string]any{"client": "", "server": ""},
	})
	if err != nil {
		t.Fatal(err)
	}
	const decode = " as WebrpcShape>::webrpc_decode\")]\n"
	for _, want := range []string{
		"trait WebrpcShape<'de> {\n",
		"struct WebrpcEnumMapOf<K, S>(::std::marker::PhantomData<(K, S)>);\n",
		// A required map reads null as its default, an optional one as None.
		"        #[serde(rename = \"byColor\", deserialize_with = \"<WebrpcOrDefault<WebrpcEnumMapOf<self::Color, WebrpcPlain<u32>>>" + decode + "        by_color: ::std::collections::BTreeMap<self::Color, u32>,\n",
		"        #[serde(rename = \"opt\", default, skip_serializing_if = \"::std::option::Option::is_none\", deserialize_with = \"<WebrpcOptOf<WebrpcEnumMapOf<self::Level, WebrpcPlain<::std::string::String>>>" + decode,
		// Inside a list and a map keyed by a string, and behind two aliases.
		"        #[serde(rename = \"nested\", deserialize_with = \"<WebrpcOrDefault<WebrpcVecOf<WebrpcMapOf<::std::string::String, WebrpcEnumMapOf<self::Color, WebrpcPlain<u32>>>>>" + decode,
		"        #[serde(rename = \"aliased\", deserialize_with = \"<WebrpcOrDefault<WebrpcEnumMapOf<self::Level, WebrpcPlain<u32>>>" + decode,
		// Other fields are read as before.
		"        #[serde(rename = \"plain\", deserialize_with = \"webrpc_null_as_default\")]\n",
		"        #[serde(rename = \"blob\", deserialize_with = \"webrpc_null_as_default\")]\n",
		"        #[serde(rename = \"colors\", deserialize_with = \"webrpc_null_as_default\")]\n",
		// Arguments, return values and stream items.
		"                        #[serde(rename = \"opt\", default, deserialize_with = \"<WebrpcOptOf<WebrpcEnumMapOf<self::Level, WebrpcPlain<u32>>>" + decode + "                        opt: ::std::option::Option<self::CountsAgain>,\n",
		"            #[serde(rename = \"item\", deserialize_with = \"<WebrpcOrDefault<WebrpcEnumMapOf<self::Level, WebrpcPlain<u32>>>" + decode + "            item: self::Counts,\n",
		// Serializing does not go through a shape.
		"            #[serde(rename = \"byColor\")]\n            by_color: &'a ::std::collections::BTreeMap<self::Color, u32>,\n",
	} {
		if !strings.Contains(out.Code, want) {
			t.Errorf("generated code does not contain:\n%s", want)
		}
	}
}

// TestRustDocSnippets checks that every Rust snippet of the Rust README and
// the webrpc skill appears, as written, in _examples/rust-basics/tests/doc_snippets.rs,
// which compiles them. Indentation and blank lines are ignored. A snippet that
// starts with a "// sketch" comment is not checked; one that ends with one is a
// partial trait impl, checked from its second line to the sketch line.
func TestRustDocSnippets(t *testing.T) {
	read := func(path string) string {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	lines := func(s string) []string {
		var out []string
		for l := range strings.SplitSeq(s, "\n") {
			if l = strings.TrimSpace(l); l != "" {
				out = append(out, l)
			}
		}
		return out
	}
	compiled := strings.Join(lines(read("../_examples/rust-basics/tests/doc_snippets.rs")), "\n")
	block := regexp.MustCompile("(?s)```rust\n(.*?)```")

	for _, doc := range []string{"rust/README.md", "../skills/webrpc/SKILL.md"} {
		for _, m := range block.FindAllStringSubmatch(read(doc), -1) {
			snippet := lines(m[1])
			if len(snippet) == 0 || strings.HasPrefix(snippet[0], "// sketch") {
				continue
			}
			if strings.Contains(m[1], "mod example;") {
				continue // the module declaration, in src/lib.rs
			}
			for i, l := range snippet {
				if strings.HasPrefix(l, "// sketch") {
					snippet = snippet[1:i]
					break
				}
			}
			if !strings.Contains(compiled, strings.Join(snippet, "\n")) {
				t.Errorf("%s: snippet not in _examples/rust-basics/tests/doc_snippets.rs:\n%s", doc, m[1])
			}
		}
	}
}
