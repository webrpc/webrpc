# webrpc Rust generator

The templates used by `webrpc-gen` to code-generate webrpc Rust types, clients
and servers.

It emits serde types, one `WebrpcError` type, a client over a small
`Transport` trait (implemented for `reqwest`), and a framework-agnostic
server: a trait per service to implement, served by a generated tower
`Service` over `http` types that mounts in axum, hyper or any other
tower-based stack.

## Usage

```sh
webrpc-gen -schema=example.ridl -target=rust -client -server -out=./src/example.gen.rs
```

The output is one self-contained module. Declare it with `#[rustfmt::skip]`;
the generated code does not promise rustfmt-stable formatting. To keep a
formatted copy instead, drop the attribute and run `cargo fmt` after each
generate:

```rust
#[rustfmt::skip]
#[path = "example.gen.rs"]
mod example;
```

Generated code requires Rust 1.88+ and edition 2024. See
[`_examples/rust-basics`](../../_examples/rust-basics) for a complete server
and client. The snippets below use its schema, and
`_examples/rust-basics/tests/doc_snippets.rs` compiles them; a snippet marked
`sketch` is partial or needs another schema or crate.

## Options

| webrpc-gen option | Description | Default |
| --- | --- | --- |
| `-client` | generate the clients and the `Transport` trait | unset |
| `-server` | generate the service traits and their tower `Service` servers | unset |
| `-reqwest=false` | omit the `reqwest` transport of the client | `true` |
| `-tower=false` | omit the `tower_service::Service` impl on generated servers | `true` |
| `-webrpcHeader=false` | the client does not send the `Webrpc` header | `true` |

## Dependencies

The header of the generated file lists the exact `[dependencies]` lines for
the schema and options:

| Dependency | When |
| --- | --- |
| `serde = { version = "1", features = ["derive"] }` | always |
| `serde_json = { version = "1", features = ["float_roundtrip"] }` | always |
| `chrono = { version = "0.4", default-features = false, features = ["std", "serde"] }` | the schema uses `timestamp` |
| `bytes = "1"`, `http = "1"`, `http-body = "1"`, `http-body-util = "0.1"` | `-server` or `-client`, or the schema uses `file` |
| `tower-service = "0.3"` | `-server` without `-tower=false` |
| `multer = "3"`, `futures-core = "0.3"` | `-server` and a method uploads a file |
| `futures-channel = "0.3"`, `futures-core = "0.3"` | `-server` and a method streams |
| `futures-core = "0.3"` | `-client` and a method streams |
| `reqwest = { version = "0.13", default-features = false }` | `-client` without `-reqwest=false`; add a TLS feature such as `rustls` for https |

The generated code names no async runtime; your HTTP server or client brings
one.

## Output

- **Types**: serde structs, enums and aliases (see [Types](#types)).
- **Errors**: one `WebrpcError` struct with an associated constant per webrpc
  and schema error (`WebrpcError::USER_NOT_FOUND`). Return one from a
  handler, optionally with a cause, `WebrpcError::USER_NOT_FOUND.with_cause("no user 7")`;
  compare them with `is` or `kind()`.
- **Server**, with `-server`, for each service `Example`:
  - `trait Example`, with one method per RPC. Implement it with plain
    `async fn`s that take a `&RequestContext` (the method, URI, headers and
    extensions of the request) and the arguments, and return
    `Result<_, WebrpcError>`: `()` for no outputs, the value for one, a
    tuple for several, the response struct for a succinct method. Streaming
    methods take a `<Service><Method>Writer` as their last argument
    and return `Result<(), WebrpcError>`.
  - `ExampleServer<S>`, cheap to clone: `ExampleServer::new(service)`, or
    `from_arc`, then `.with_options(options)`. It implements
    `tower_service::Service<http::Request<B>>` (unless `-tower=false`) and
    never fails, and `handle(request)` serves one request without tower.
  - `ServerOptions`: `max_body_size` (default 32 MiB), `on_error` (a hook
    called with the request and the error before every error response), and
    `keep_alive` (optional timer for streaming keep-alive lines), each set
    with a method of the same name, as in
    [Request size and middleware](#request-size-and-middleware).

- **Client**, with `-client`, for each service `Example`:
  - `ExampleClient<T>`, built with `ExampleClient::new(base_url, transport)`,
    with one `async` method per RPC that takes the arguments and returns
    `Result<_, WebrpcError>`, shaped as in the trait (or
    `Result<<Service><Method>Reader<T::ResponseBody>, WebrpcError>` for a
    streaming method). Each method's doc comment is its schema comment, or
    its route and errors when it has none. A request to
    `http://host/v1/Example/Ping` takes the base URL `http://host`. The
    base URL may have a path. Its query and fragment are dropped and its path
    is cleaned as Go's `url.JoinPath` does: `http://host//api/./v1/` is
    `http://host/api/v1`. A path with raw text is escaped as Go escapes it:
    `http://host/a b/café` is `http://host/a%20b/caf%C3%A9`.
  - `Transport`, the one method a client needs to send an
    `http::Request`. It is implemented for `reqwest::Client` unless
    `-reqwest=false`.

A handler that panics answers `500 WebrpcServerPanic` instead of tearing down
the connection.

Methods annotated `@deprecated` get `#[deprecated(note = "...")]` (or bare
`#[deprecated]` when the annotation has no value) on both the client and the
server trait. Generated server dispatch carries `#[allow(deprecated)]`, so
implementing and serving the method stays warning-free under `-D warnings`.

## Calling

```rust
let client = example::ExampleClient::new("http://localhost:4242", reqwest::Client::new());
let req = example::GetUserRequest { user_id: 1, ..Default::default() };
match client.get_user_v2(&req).await {
    Ok(resp) => println!("{}", resp.user.username),
    Err(err) if err.is(&example::WebrpcError::USER_NOT_FOUND) => println!("no such user"),
    Err(err) => return Err(err.into()),
}
```

A client method borrows what it only serializes, so a caller keeps its
values and can retry without cloning: a `string` is `&str`, a list `&[T]`, a
struct, map, `any`, `bigint` or `[]byte` `&T`, and an optional one
`Option<&T>` (`Some("x")`, `item.as_ref()`, `list.as_deref()`). Scalars,
enums and timestamps are passed by value, as are arguments that hold a
`file`, whose body is moved into the request. The server trait takes owned
values.

The error of a failed call is the server's error, schema errors included, or
`WebrpcRequestFailed` when the request could not be sent and
`WebrpcBadResponse` when the response could not be read. Timeouts, TLS,
proxies and connection pooling are the transport's: configure the
`reqwest::Client`, or implement `Transport` to add headers or use another
HTTP client:

```rust
use example::{BoxError, RequestBody, Transport};

struct WithToken {
    http: reqwest::Client,
    token: String,
}

impl Transport for WithToken {
    type ResponseBody = reqwest::Body;

    async fn send(&self, mut request: http::Request<RequestBody>) -> Result<http::Response<reqwest::Body>, BoxError> {
        let value = format!("Bearer {}", self.token).parse()?;
        request.headers_mut().insert(http::header::AUTHORIZATION, value);
        self.http.send(request).await
    }
}
```

## Serving

```rust
use example::{Example, ExampleServer, GetUserRequest, GetUserResponse, RequestContext, User, WebrpcError};

struct MyService;

impl Example for MyService {
    async fn ping(&self, _ctx: &RequestContext) -> Result<(), WebrpcError> {
        Ok(())
    }

    async fn get_user_v2(&self, _ctx: &RequestContext, req: GetUserRequest) -> Result<GetUserResponse, WebrpcError> {
        if req.user_id == 911 {
            return Err(WebrpcError::USER_NOT_FOUND.with_cause(format!("no user {}", req.user_id)));
        }
        let user = User { id: req.user_id, ..Default::default() };
        Ok(GetUserResponse { user, ..Default::default() })
    }

    // sketch: the trait's other methods go here too.
}
```

A method returns a schema error, `WebrpcError::USER_NOT_FOUND`, to answer
with its code and HTTP status; `with_cause` adds a message for this case.

The server answers `POST <basepath><Service>/<Method>`, and the REST routes
of its methods (see [REST routes](#rest-routes)): mount it under that prefix,
or as a fallback when routes leave the prefix. The prefix is the schema's
`basepath`; rust-basics sets `/v1/`, so the snippets mount
`/v1/Example/{*method}`. With `pathcase = camelCase` in the schema the default
paths start with `/v1/example/`, so mount that prefix instead.

### axum

```rust
let server = ExampleServer::new(MyService);
let app = axum::Router::new().route_service("/v1/Example/{*method}", server);
let listener = tokio::net::TcpListener::bind("127.0.0.1:4242").await?;
axum::serve(listener, app).await
```

When a REST route falls outside `<basepath><Service>/`, mount the server as
the fallback:

```rust
let app = axum::Router::new().fallback_service(server);
```

### hyper

With `hyper` (features `server`, `http1`) and `hyper-util` (features
`tokio`, `service`):

```rust
// sketch: needs hyper and hyper-util, which rust-basics does not use.
use hyper_util::rt::TokioIo;
use hyper_util::service::TowerToHyperService;

let server = ExampleServer::new(MyService);
let listener = tokio::net::TcpListener::bind("127.0.0.1:4242").await?;
loop {
    let (stream, _) = listener.accept().await?;
    let service = TowerToHyperService::new(server.clone());
    tokio::spawn(async move {
        let io = TokioIo::new(stream);
        if let Err(err) = hyper::server::conn::http1::Builder::new().serve_connection(io, service).await {
            eprintln!("connection error: {err}");
        }
    });
}
```

With `-tower=false`, drop `tower-service` from `Cargo.toml` and call
`server.handle(req)` directly from hyper or any other HTTP server:

```rust
// sketch: needs hyper, which rust-basics does not use.
let server = ExampleServer::new(MyService);
let svc = hyper::service::service_fn(move |req: http::Request<hyper::body::Incoming>| {
    let server = server.clone();
    async move { Ok::<_, std::convert::Infallible>(server.handle(req).await) }
});
```

### actix-web

actix-web 4 uses `http` 0.2 types and a request body that is not `Send`,
so it needs a bridge that rebuilds the request and buffers its body:

```rust
// sketch: needs actix-web, which rust-basics does not use.
use actix_web::{App, HttpRequest, HttpResponse, HttpServer, web};
use http_body_util::{BodyDataStream, Full};

async fn webrpc(server: web::Data<ExampleServer<MyService>>, req: HttpRequest, body: web::Bytes) -> HttpResponse {
    let mut request = http::Request::builder().method(req.method().as_str()).uri(req.uri().to_string());
    for (name, value) in req.headers() {
        request = request.header(name.as_str(), value.as_bytes());
    }
    let Ok(request) = request.body(Full::new(body)) else {
        return HttpResponse::BadRequest().finish();
    };
    let (parts, body) = server.handle(request).await.into_parts();
    let mut response = HttpResponse::build(actix_web::http::StatusCode::from_u16(parts.status.as_u16()).unwrap());
    for (name, value) in &parts.headers {
        response.insert_header((name.as_str(), value.as_bytes()));
    }
    response.streaming(BodyDataStream::new(body))
}

let server = ExampleServer::new(MyService);
HttpServer::new(move || {
    App::new()
        .app_data(web::Data::new(server.clone()))
        .app_data(web::PayloadConfig::new(32 << 20)) // actix's own limit, 256 KiB by default
        .default_service(web::to(webrpc))
})
.bind(("127.0.0.1", 4242))?
.run()
.await
```

### Unit tests

A service method is a plain `async fn`, so a test calls it without a server.
`RequestContext::default()` is the context of an empty `GET /` request:

```rust
#[tokio::test]
async fn unknown_user() {
    let req = GetUserRequest { user_id: 911, ..Default::default() };
    let err = MyService.get_user_v2(&RequestContext::default(), req).await.unwrap_err();
    assert!(err.is(&WebrpcError::USER_NOT_FOUND));
}
```

For a method that reads headers or extensions, build the context from a
request: `RequestContext::from(http::Request::builder().header("x-user", "7").body(()).unwrap().into_parts().0)`.
`_examples/rust-basics` has this test in `src/lib.rs` and calls the server
over HTTP in `tests/example.rs`. To test a streaming method, see
[Streaming](#streaming).

### Request size and middleware

The server reads at most `ServerOptions::max_body_size` bytes of a request
body (32 MiB by default) and answers `400 WebrpcBadRequest` beyond that. Set it,
and the error hook, with `ServerOptions`:

```rust
let options = ServerOptions::default()
    .max_body_size(64 << 20)
    .on_error(|ctx, err| eprintln!("{} {}: {err}", ctx.method(), ctx.uri().path()));
let server = ExampleServer::new(MyService).with_options(options);
```

`max_body_size` is the only setting that raises the limit: axum's `DefaultBodyLimit` applies to
axum extractors, not to this service. A method without inputs never reads the
body unless a REST route gives it one, so the limit bounds what the server
reads, not what a peer may send.

To refuse large or slow requests outright, put tower middleware in front of
the service, for example with `tower-http` (features `limit`, `timeout`):

```rust
// sketch: needs tower-http, which rust-basics does not use.
let app = axum::Router::new()
    .route_service("/v1/Example/{*method}", server)
    .layer(tower_http::limit::RequestBodyLimitLayer::new(1 << 20))
    .layer(tower_http::timeout::TimeoutLayer::with_status_code(
        http::StatusCode::REQUEST_TIMEOUT,
        std::time::Duration::from_secs(30),
    ));
```

`RequestBodyLimitLayer` answers `413` for a declared `Content-Length`
over its limit; a body that outgrows it while streaming reaches the service as
a read error, a `400 WebrpcBadRequest`.

`ResponseBody` implements `Default` (an empty body), so tower-http layers that
answer a request themselves, such as `CorsLayer`, `TimeoutLayer` and
`RequestBodyLimitLayer`, also wrap the server directly, without axum:
`CorsLayer::permissive().layer(server)`.

### File uploads and downloads

```rust
// An argument holding a file is passed by value.
let png = std::fs::read("me.png")?;
let avatar = WebrpcFile::from_bytes(png).with_name("me.png").with_content_type("image/png");
client.upload_avatar(UploadAvatarRequest { user_id: 7, avatar }).await?;
let file = client.download_avatar(&DownloadAvatarRequest { user_id: 7 }).await?;
let data = file.body.bytes().await?;
println!("{} bytes of {:?}", data.len(), file.content_type);
```

```rust
impl Example for MyService {
    // Read an upload to its end before using it.
    async fn upload_avatar(&self, _ctx: &RequestContext, req: UploadAvatarRequest) -> Result<UploadAvatarResponse, WebrpcError> {
        let data = req.avatar.body.bytes().await.map_err(|err| WebrpcError::WEBRPC_BAD_REQUEST.with_cause(err))?;
        Ok(UploadAvatarResponse { size: data.len() as u64 })
    }

    async fn download_avatar(&self, _ctx: &RequestContext, req: DownloadAvatarRequest) -> Result<WebrpcFile, WebrpcError> {
        let data = std::fs::read(format!("avatars/{}.png", req.user_id))
            .map_err(|err| WebrpcError::USER_NOT_FOUND.with_cause(err))?;
        Ok(WebrpcFile::from_bytes(data).with_content_type("image/png"))
    }

    // sketch: the trait's other methods go here too.
}
```

A method with `file` inputs takes a `multipart/form-data` request: an
optional first part named `json` holds the other arguments (`{}` without
it), then one part per file, named after its argument or struct field, in
schema order. A `[]file` is as many parts with the same name as its JSON
list has `null`s; as in Go, a required one must be declared even inside an
optional struct argument that the `json` part leaves out, which the server
creates for its files. Parts with other names, or without a valid
`form-data` `Content-Disposition`, are skipped, and parts after the last
file are ignored. A missing required file, or fewer parts than a `[]file`
declares, is a `400 WebrpcBadRequest`; a missing optional file is `None`.
A file's `name` is the part's file name without its directory (`filename*`
wins over `filename`; `.` and `..` count as no name), its
`content_type` the part's `Content-Type`, and its `size` is `None`.

A method with exactly one file input, not a `[]file`, streams it: the
handler runs as soon as its part's headers are in, however the bytes arrive,
and its `FileBody` reads the request as it arrives. A body that breaks off or outgrows `max_body_size` then shows
up as an error from `chunk()` or `bytes()`, not as a `400`, so read the file
to its end before acting on it. Every other upload is read into memory before
the handler runs, up to `max_body_size` in all.

A method returning a `file` answers `200` with the file's bytes as the body,
its `content_type` (default `application/octet-stream`),
`X-Content-Type-Options: nosniff`, `Content-Length` when `size` is set,
and `Content-Disposition: inline` with the file's `name` when it has one. An
error from the `FileBody` after the headers ends the response body early.

### REST routes

A method with `+ GET /items/{id}` style routes is served on its routes instead
of its default path, with the same trait method; methods without routes keep
`POST <basepath><Service>/<Method>`. HEAD is served by GET routes, and every
response to HEAD, errors included, has no body. A path that matches no route is a `404 WebrpcBadRoute`, and one that
another verb serves a `405 WebrpcBadMethod` with an `Allow` header.

Path segments are percent-decoded once, so `%2F` stays inside its param.
Path and query params are parsed with Go's rules for their type (`strconv`
for numbers and bools, underscores between digits of a float included;
`time.Time.UnmarshalText` for timestamps; enums as their JSON string; a
`bigint` as an optional `-` and decimal digits, of any size), and a
query param is read from the first of its repeated keys; a list takes them
all. On POST, PUT, PATCH and QUERY the other arguments are the JSON body,
where a path param wins over the same field in the body. A body route with
body fields requires `application/json` for a non-empty body; an empty body
is the default request. The body is a JSON object or `null`. The client
always sends a body on these routes, `{}` when no argument is left for it,
as Go does. Binding errors are a `400 WebrpcBadRequest` with Go's
cause, such as `invalid path param 'id': "abc" is not a valid uint64` or
`missing query param 'limit'`, the value quoted as Go's `%q` does.

A route that declares one success code answers with it. On a route that
declares several (`+ success 200|201`), the handler picks one:

```rust
// sketch: a method with `+ success 200|201` routes, which rust-basics does not have.
async fn upsert_item(&self, ctx: &RequestContext, item: Item) -> Result<Item, WebrpcError> {
    if self.insert(&item) {
        ctx.set_status(http::StatusCode::CREATED);
    }
    Ok(item)
}
```

A status outside the declared set falls back to the first declared one. A
method with an empty response on a route that declares 204 or 205 never sends
a body or `Content-Type`, whatever the status; otherwise an empty response
is `{}`.

The client calls a method's first route: path params percent-encoded, the
other fields as query params on GET and DELETE (repeated keys for lists) or
as the JSON body. Any 2xx is success.

### Streaming

Only output streams (`=> stream (...)`) are supported; stream inputs
(`stream Foo(...)`) fail generation.

On the server, a method with `=> stream (...)` outputs gets a writer as its
last argument, `<Service><Method>Writer`, and returns once it has sent
everything. `send` borrows its arguments as client methods do:

```rust
// sketch: from tests/schema/stream.ridl; rust-basics has no streams.
// Utc::now() needs chrono's "clock" feature.
async fn countdown(&self, _ctx: &RequestContext, from: u32, mut stream: StreamCountdownWriter) -> Result<(), WebrpcError> {
    for n in (1..=from).rev() {
        stream.send(n, Utc::now()).await?;
    }
    Ok(())
}
```

The response is `200` with `Content-Type: application/x-ndjson`: a blank
first line, then one JSON object per `send`. When the method returns an
error or panics, the error hook runs and the last line is
`{"webrpcError":{...}}`; errors before the method runs (method, content type,
arguments) are ordinary JSON error responses. The response body runs the
method itself, so nothing is spawned and dropping the body (the client went
away) drops the method. `send` returns once its item is queued, after the
body has taken the previous one, so a slow client slows the method down; it
fails only when the item does not serialize (`WebrpcBadResponse`), or with
`WebrpcStreamFinished` once the method has returned.

Keep-alive lines need a timer from your runtime:

```rust
// sketch: for a schema with streaming methods.
let options = ServerOptions::default().keep_alive(KeepAlive::new(Duration::from_secs(10), tokio::time::sleep));
```

A blank line is then sent every `interval` while the method runs, and none
after it returns.

On the client, a streaming method returns
`Result<<Service><Method>Reader<T::ResponseBody>, WebrpcError>`; a non-2xx
status or transport failure returns an error from the call itself:

```rust
// sketch: from tests/schema/stream.ridl.
let mut reader = client.countdown(3).await?;
while let Some(item) = reader.next().await {
    let (n, at) = item?;
    println!("{n} at {at}");
}
```

The reader is also a `futures_core::Stream` of the same items, for
`StreamExt` combinators. `reader.next().await` returns `Option<Result<..., WebrpcError>>` shaped
like the method's outputs (the single value, tuple, succinct response struct,
or `()` for `=> stream ()`). Blank keep-alive lines are skipped. Each
non-empty line is checked for `{"webrpcError":...}` before decoding the typed
item, yielding the server error, `WebrpcBadResponse` on a malformed line or
error payload, or `WebrpcStreamLost` if the response body fails mid-stream.
After EOF or any error, `next()` returns `None` and drops the response body.

To test a streaming method, serve one in-memory request with
`<Service>Server::handle` and read the lines of the response body:

```rust
// sketch: for the Stream service of tests/schema/stream.ridl.
use http_body_util::{BodyExt, Full};

#[tokio::test]
async fn countdown_sends_three_items() {
    let request = http::Request::post("/rpc/Stream/Countdown")
        .header("content-type", "application/json")
        .body(Full::new(bytes::Bytes::from_static(br#"{"from":3}"#)))
        .unwrap();
    let response = StreamServer::new(MyStreamService).handle(request).await;
    assert_eq!(response.status(), http::StatusCode::OK);
    let body = response.into_body().collect().await.unwrap().to_bytes();
    let items: Vec<serde_json::Value> = body
        .split(|&b| b == b'\n')
        .filter(|line| !line.is_empty())
        .map(|line| serde_json::from_slice(line).unwrap())
        .collect();
    assert_eq!(items.len(), 3);
    assert_eq!(items[0]["n"], 3);
}
```

`tests/interop-rust/tests/server_stream.rs` tests the stream server this way,
frame by frame.

## Types

| webrpc | Rust |
| --- | --- |
| `bool` | `bool` |
| `byte`, `uint8` ... `uint64`, `int8` ... `int64` | `u8` ... `u64`, `i8` ... `i64` |
| `int`, `uint` | `i64`, `u64` |
| `float32`, `float64` | `f32`, `f64` |
| `string` | `String` |
| `bigint` | `BigInt`, a decimal string (`FromStr` returns `ParseBigIntError`, which converts to `WebrpcError::WEBRPC_BAD_REQUEST`) |
| `timestamp` | `chrono::DateTime<chrono::Utc>` |
| `any` | `serde_json::Value` |
| `null` | `Null` |
| `[]byte` | `Base64Bytes`, a padded base64 string |
| `[]T`, `map<K,V>` | `Vec<T>`, `BTreeMap<K, V>` |
| `file`, `[]file` | `WebrpcFile`, `Vec<WebrpcFile>` |
| optional `name?: T` | `Option<T>` |

- Structs derive `Debug, Clone, PartialEq, Default`, plus `Eq` and `Hash`
  when no field, at any depth, is a float, `any` or a file, and implement serde's
  `Serialize` and `Deserialize`. Fields are `snake_case` and always keep
  their wire name; only the `json` meta changes it. `go.*` metas are ignored. A method argument or
  return value with a `json` meta (a JSON schema can declare one) has that
  name in JSON bodies too; in a REST URL and as a multipart part it keeps its
  schema name, as in Go.
- A struct, the arguments and the return values of a method, and an error
  are read from a JSON object only. An array of the values in field order,
  which serde's derive would also accept, is an error, as in Go. The trait
  impl is the only `deserialize` function of a generated type.
- Enums derive `Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord, Hash,
  Default`; `as_str()` and `Display` give a member's JSON name. An
  int-backed enum is `#[repr]` of its integer type, with the schema values
  as discriminants, so `Kind::Admin as u32` is its number.
- Enums, int-backed or string-backed, are JSON strings on the wire, as Go
  writes them, and are read from a string only. The first member is the
  default, and the empty string `""` is read as the first member, in JSON
  and in a REST param: Go writes `""` for an enum that was never set when it
  is string-backed or has no member with the value 0. Rust writes the first
  member back, so a round trip turns `""` into its name. In a map keyed by an
  enum, Go keeps `""` and the first member's name as two keys; they are one
  member in Rust, so a map with both is a decode error when it is read as
  part of a generated struct, or as an argument, return value or stream item
  of a generated server or client, at any depth inside lists and maps. A
  bare `BTreeMap` keyed by an enum, or an alias of one, that you decode with
  serde yourself has no such check: the later of the two keys wins. A key
  written twice keeps its last value, as in any map and as in Go.
- A struct field on a recursive cycle is `Option<Box<T>>` even when the schema
  marks it required, as Go sends `null` for a nil pointer.
- A `WebrpcFile` has an optional `name`, `content_type` and `size`, and a
  `FileBody` that is read once with `chunk()` or `bytes()` and is an
  `http_body::Body`. Build one from bytes with
  `WebrpcFile::from_bytes(data).with_name("a.png").with_content_type("image/png")`,
  which sets `size`, or set `body` to `FileBody::from_body` to stream it. In JSON a file is `null`, and a `[]file` is one
  `null` per file; an optional `[]file` that is `None` is written as `[]`.  A struct with a file field derives only `Debug` and `Default`.
- Errors are one `WebrpcError` struct with an `i64` code and an associated
  constant per webrpc and schema error (`WebrpcError::USER_NOT_FOUND`);
  `kind()` gives a `WebrpcErrorKind` for exhaustive matching.

## Names

Keywords become raw identifiers (`r#type`); `self`, `Self`, `super` and
`crate` get a `_` suffix. A method named `new` becomes `new_`, and arguments
named `ctx` or `stream` become `ctx_` and `stream_`; all keep their RIDL
names on the wire. A service whose name is a keyword has a raw identifier as
its trait (`r#gen`), while `genServer`, `genClient` and the route keep the
name. Generation fails, naming both sides, when two names become
the same Rust identifier, when a type, error or service name starts with
`Webrpc`, when an argument or method name starts with `webrpc_`, or when a
type collides with a generated name. A service named `self`, `super`, `crate`
or `_`, and a stream output named `webrpcError`, also fail generation.

## Known gaps

- Decoding is stricter than Go's: a missing required field, a `null` scalar,
  string, timestamp or enum, an unknown enum value other than `""`, a key in the wrong case and
  a duplicate key are errors. On the server they are `400 WebrpcBadRequest`, on
  the client `WebrpcBadResponse`.
- `null` is accepted for a required list, map or struct field, for arguments
  and return values and for a whole succinct request, but not for an element
  nested inside a list or map.
- A required struct that Go sends as `null` decodes to the default struct.
- NaN and infinite floats serialize as `null`, which Go reads as 0.
- Timestamps are normalized to UTC on output.
- A bare JSON integer for `bigint` is accepted only in the 64-bit range.
  Strings have no limit.
- `serde_json` needs the `float_roundtrip` feature, or a float written by Go
  can come back one unit in the last place off.
- `go.*` metas are ignored. `webrpc-gen` rejects a `go.tag.json` whose key
  differs from the field's JSON name, so Go uses the same wire names. The one
  exception is `go.tag.json = -`: like `json = -`, it hides a struct field, and
  a hidden field is never a REST path param, query param or file part.
- The server reads at most `max_body_size` of a request body; Go caps only
  uploads. An upload of more than one file is held in memory, and a streamed
  file reports a broken or oversized body to the handler instead of
  answering `400`. Stricter limits and timeouts belong in middleware in front of the
  service.
- A panic becomes a `500` only when the crate is built with unwinding panics
  (not `panic = "abort"`).
- Stream inputs (`stream Foo(...)`) are not supported and fail generation.
- Succinct direct file inputs (`Echo(file) => (file)`) are rejected by schema
  validation for every target; name the input and any outputs
  (`Echo(data: file) => (data: file)`) or wrap the input in a request struct
  (`Echo(EchoRequest) => (file)`).
- File uploads: a missing required file part is `400 WebrpcBadRequest` (Go
  passes a nil file). An optional `[]file` that is `None` is sent as `[]`
  (Go servers refuse a missing one).
- REST routes: an empty request body is the default request even when the
  method has required body fields, as in Go. On a body route, the client leaves the
  fields bound by the URL out of the JSON body; Go sends the whole request.
- Base URL: a well-formed percent escape in the host follows the `http` crate's rules rather than Go's: Rust refuses a
  UTF-8 host name such as `%C3%A9.test`, which Go accepts, and passes an IPv6
  zone such as `[fe80::1%41]`, which Go refuses.
- REST params: a float in hexadecimal notation is refused, as is an unknown
  enum name that is not empty, which Go reads as the first member. A path segment that is not
  UTF-8 is not a valid `string`. The error for an invalid param quotes its
  value as Go's `%q` does for ASCII and invalid UTF-8; whether another
  character is printed or escaped follows the Rust toolchain's Unicode data,
  so it can differ from Go (combining marks such as U+0301 are escaped where
  Go prints them).
- Streaming: without `KeepAlive`, a stream sends no blank line after the
  first; Go's server pings every 10 seconds by default. The response has no
  `Connection: keep-alive` header, which Go sends.
- No wasm targets. actix-web needs the bridge above.

## Tests

`tests/interop-rust` runs the generated code against the Go reference
implementation (`webrpc-test` and companion Go harnesses), testing both a
generated Rust client against the Go server and the Go client against a
generated Rust server for `TestApi` and `TestApiRest`
(`tests/schema/test.ridl`), `wire.ridl`, `files.ridl` and `stream.ridl`. It
also runs Rust-to-Rust loopbacks (`loopback.rs`, `loopback_files.rs`,
`loopback_rest.rs`, `loopback_stream.rs`), unit and integration suites for
wire encoding, argument metadata, files, REST, streaming, client and server
behaviour (`wire.rs`, `argmeta.rs`, `files_types.rs`, `client_rpc.rs`,
`client_files.rs`, `client_rest.rs`, `client_stream.rs`, `server_rpc.rs`,
`server_files.rs`, `server_rest.rs`, `server_stream.rs`), and
dependency-isolation crates (`types-only`, `server-only`, `server-no-tower`, `client-custom`).
