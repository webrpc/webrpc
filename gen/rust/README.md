# webrpc Rust generator

The templates used by `webrpc-gen` to code-generate webrpc Rust types, clients
and servers.

It emits serde types, one `WebrpcError` type, and a framework-agnostic server:
a trait per service to implement, served by a generated tower `Service` over
`http` types that mounts in axum, hyper or any other tower-based stack.

**Under construction.** This target is being built in phases (issue #580).
`-client` fails with "not supported yet", as do the `file` type, REST routes
and streaming methods until their phase lands.

## Usage

```sh
webrpc-gen -schema=example.ridl -target=rust -server -out=./src/example.gen.rs
```

The output is one self-contained module. Declare it with `#[rustfmt::skip]`;
the generated code does not promise rustfmt-stable formatting:

```rust
#[rustfmt::skip]
#[path = "example.gen.rs"]
mod example;
```

Generated code requires Rust 1.88+ and edition 2024. See
[`_examples/rust-basics`](../../_examples/rust-basics) for a complete server.

## Options

| webrpc-gen option | Description | Default |
| --- | --- | --- |
| `-client` | generate the client (not supported yet) | unset |
| `-server` | generate the service traits and their tower `Service` servers | unset |
| `-reqwest=false` | omit the `reqwest` transport of the client | `true` |
| `-webrpcHeader=false` | the client does not send the `Webrpc` header | `true` |

## Dependencies

The header of the generated file lists the exact `[dependencies]` lines for
the schema and options:

| Dependency | When |
| --- | --- |
| `serde = { version = "1", features = ["derive"] }` | always |
| `serde_json = { version = "1", features = ["float_roundtrip"] }` | always |
| `chrono = { version = "0.4", default-features = false, features = ["std", "serde"] }` | the schema uses `timestamp` |
| `bytes = "1"`, `http = "1"`, `http-body = "1"`, `http-body-util = "0.1"` | `-server` or `-client` |
| `tower-service = "0.3"` | `-server` |

The generated code names no async runtime; your HTTP server brings one.

## Output

- **Types**: serde structs, enums and aliases (see [Types](#types)).
- **Errors**: one `WebrpcError` struct with an associated constant per webrpc
  and schema error (`WebrpcError::USER_NOT_FOUND`). Return one from a
  handler, optionally `.with_cause(...)`; compare them with `is` or `kind()`.
- **Server**, with `-server`, for each service `Example`:
  - `trait Example`, with one method per RPC. Implement it with plain
    `async fn`s that take a `&RequestContext` (the method, URI, headers and
    extensions of the request) and the arguments, and return
    `Result<_, WebrpcError>`: `()` for no outputs, the value for one, a
    tuple for several, the response struct for a succinct method.
  - `ExampleServer<S>`, cheap to clone: `ExampleServer::new(service)`, or
    `from_arc`, then `.with_options(ServerOptions { .. })`. It is a
    `tower_service::Service<http::Request<B>>` that never fails, and
    `handle(request)` serves one request without tower.
  - `ServerOptions`: `max_body_size` (default 32 MiB) and `on_error`, a hook
    called with the request and the error before every error response.

A handler that panics answers `500 WebrpcServerPanic` instead of tearing down
the connection.

## Serving

```rust
use example::{Example, ExampleServer, RequestContext, WebrpcError};

struct MyService;

impl Example for MyService {
    async fn ping(&self, _ctx: &RequestContext) -> Result<(), WebrpcError> {
        Ok(())
    }
    // ...
}
```

The server answers `POST <basepath><Service>/<Method>` only: mount it under
that prefix.

### axum

```rust
let server = ExampleServer::new(MyService);
let app = axum::Router::new().route_service("/rpc/Example/{*method}", server);
let listener = tokio::net::TcpListener::bind("127.0.0.1:4242").await?;
axum::serve(listener, app).await
```

### hyper

With `hyper` (features `server`, `http1`) and `hyper-util` (features
`tokio`, `service`):

```rust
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

### actix-web

actix-web 4 uses `http` 0.2 types and a request body that is not `Send`,
so it needs a bridge that rebuilds the request and buffers its body:

```rust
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

### Request size and middleware

The server reads at most `ServerOptions::max_body_size` bytes of a request
body (32 MiB by default) and answers `400 WebrpcBadRequest` beyond that. It is
the only setting that raises the limit: axum's `DefaultBodyLimit` applies to
axum extractors, not to this service. A method without inputs never reads the
body, so the limit bounds what the server reads, not what a peer may send.

To refuse large or slow requests outright, put tower middleware in front of
the service, for example with `tower-http` (features `limit`, `timeout`):

```rust
let app = axum::Router::new()
    .route_service("/rpc/Example/{*method}", server)
    .layer(tower_http::limit::RequestBodyLimitLayer::new(1 << 20))
    .layer(tower_http::timeout::TimeoutLayer::with_status_code(
        http::StatusCode::REQUEST_TIMEOUT,
        std::time::Duration::from_secs(30),
    ));
```

`RequestBodyLimitLayer` answers `413` for a declared `Content-Length`
over its limit; a body that outgrows it while streaming reaches the service as
a read error, a `400 WebrpcBadRequest`.

## Types

| webrpc | Rust |
| --- | --- |
| `bool` | `bool` |
| `byte`, `uint8` ... `uint64`, `int8` ... `int64` | `u8` ... `u64`, `i8` ... `i64` |
| `int`, `uint` | `i64`, `u64` |
| `float32`, `float64` | `f32`, `f64` |
| `string` | `String` |
| `bigint` | `BigInt`, a decimal string |
| `timestamp` | `chrono::DateTime<chrono::Utc>` |
| `any` | `serde_json::Value` |
| `null` | `Null` |
| `[]byte` | `Base64Bytes`, a padded base64 string |
| `[]T`, `map<K,V>` | `Vec<T>`, `BTreeMap<K, V>` |
| optional `name?: T` | `Option<T>` |

- Structs derive `Debug, Clone, PartialEq, Default` and serde. Fields are
  `snake_case` and always keep their wire name with `#[serde(rename)]`; only
  the `json` meta changes it. `go.*` metas are ignored.
- Enums, int-backed or string-backed, are JSON strings on the wire, as Go
  writes them. The first member is the default.
- A struct field on a recursive cycle is `Option<Box<T>>` even when the schema
  marks it required, as Go sends `null` for a nil pointer.
- Errors are one `WebrpcError` struct with an `i64` code and an associated
  constant per webrpc and schema error (`WebrpcError::USER_NOT_FOUND`);
  `kind()` gives a `WebrpcErrorKind` for exhaustive matching.

## Names

Keywords become raw identifiers (`r#type`); `self`, `Self`, `super` and
`crate` get a `_` suffix. A method named `new` becomes `new_`, and arguments
named `ctx` or `stream` become `ctx_` and `stream_`; all keep their RIDL
names on the wire. Generation fails, naming both sides, when two names become
the same Rust identifier, when a type, error or service name starts with
`Webrpc`, when an argument or method name starts with `webrpc_`, or when a
type collides with a generated name.

## Known gaps

- Decoding is stricter than Go's: a missing required field, a `null` scalar,
  string, timestamp or enum, an unknown enum value, a key in the wrong case and
  a duplicate key are errors. On the server they are `400 WebrpcBadRequest`.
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
- `go.*` metas are ignored: a schema that renames a field only with
  `go.tag.json` is not wire-compatible.
- The server reads at most `max_body_size` of a request body; Go caps only
  uploads. Stricter limits and timeouts belong in middleware in front of the
  service.
- A panic becomes a `500` only when the crate is built with unwinding panics
  (not `panic = "abort"`).
- No wasm targets. actix-web needs the bridge above.

## Tests

`tests/interop-rust` runs the generated code against the Go reference
implementation (`webrpc-test`): the Go client against a generated Rust server.
The interop schema is `tests/schema/test.ridl` without its `file` methods and
REST service. It also tests the wire format of every type and each step of the
server's request handling.
