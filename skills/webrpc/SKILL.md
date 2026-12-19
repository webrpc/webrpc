---
name: webrpc
description: Build typed HTTP APIs with webrpc. Install webrpc-gen, write .ridl schemas, generate Go/TypeScript/JavaScript/Kotlin/Dart/Swift/C#/Python/Rust clients and servers or an OpenAPI spec, and use the generated code. Use when working with webrpc, RIDL, webrpc-gen, generated *.gen.go / *.gen.ts files, or designing a webrpc API contract.
---

# webrpc

webrpc generates typed servers and clients from one schema file. You write the API
contract in RIDL (`.ridl`), `webrpc-gen` generates the code, and server and client
speak plain JSON over HTTP. By default every method is `POST {basepath}{Service}/{Method}`
with a JSON body. Add REST routes only when an API needs them.

If `webrpc-gen` is installed, `webrpc-gen -skill` prints this guide plus a reference
generated from that binary: its version, CLI flags and each target's options. Prefer it
over a copy of this file, which may be for a different version.

## Naming
- **webrpc**: one lowercase word, even at the start of a sentence (never `WebRPC`, `Webrpc`).
- **RIDL**: uppercase for the format; `.ridl` for the file extension.
- **CLI tools**: `webrpc-gen` and `ridlfmt`, lowercase.
- These rules cover prose. Identifiers and wire names (`WebrpcError`, `WebrpcMethods()`,
  the `Webrpc` HTTP header) follow their language's conventions; never rename them.

## Install webrpc-gen
Check first: `webrpc-gen -version`. Otherwise pick one:
```
curl -fsSL https://webrpc.io/install.sh | sh        # macOS/Linux release binary, checksum-verified
brew install webrpc/tap/webrpc-gen                   # Homebrew
go install github.com/webrpc/webrpc/cmd/webrpc-gen@latest
nix profile install github:webrpc/webrpc
docker run --rm -v "$PWD:/src" -w /src ghcr.io/webrpc/webrpc-gen -schema=api.ridl -target=golang -out=api.gen.go
```
In a Go project, prefer pinning it in `go.mod` so everyone generates with the same version:
`go get -tool github.com/webrpc/webrpc/cmd/webrpc-gen@latest`, then run `go tool webrpc-gen ...`.
Also install the formatter: `go install github.com/webrpc/ridlfmt@latest`.

## Workflow
1. Write or edit the `.ridl` schema. Run `ridlfmt -w <file>.ridl`.
2. Generate code with `webrpc-gen` (commands below). Put the commands in a Makefile target
   or a `//go:generate` line so they are easy to rerun.
3. Implement the generated server interface in your own files.
4. Call the API through the generated client.
5. After every schema change, regenerate everything and fix what the compiler reports.

Never edit `*.gen.*` files: they are overwritten on the next run.

## Generate code
```
webrpc-gen -schema=api.ridl -target=golang -pkg=api -server -client -out=./api/api.gen.go
webrpc-gen -schema=api.ridl -target=typescript -client -out=./web/src/api.gen.ts
webrpc-gen -schema=api.ridl -target=openapi -out=./openapi.gen.yaml
```
- Built-in targets: `golang`, `typescript`, `javascript`, `kotlin`, `dart`, `swift`,
  `csharp`, `python`, `rust`, `openapi`. Servers: golang, typescript, javascript, python, rust.
- Target options follow the target: `-pkg`, `-server`, `-client` for golang, and so on.
  `webrpc-gen -target=<name> -h` lists a target's options.
- `-service=A,B` generates only some services; `-ignore=@internal` / `-match=@public`
  filter methods by annotation.
- Useful golang options: `-errorStackTrace`, `-json=sonic`. Pin a target's templates
  with `-target=golang@v0.14.0`.

## Go server
`webrpc-gen -target=golang -server` generates a `<Service>Server` interface and a
`New<Service>Server(impl)` constructor that returns an `http.Handler`.
```go
type ExampleRPC struct{}

func (s *ExampleRPC) GetUser(ctx context.Context, userID uint64) (*api.User, error) {
	user, err := db.FindUser(ctx, userID)
	if err != nil {
		return nil, api.ErrUserNotFound.WithCause(err)
	}
	return user, nil
}

func main() {
	http.ListenAndServe(":4242", api.NewExampleServer(&ExampleRPC{}))
}
```
- Copy method signatures from the generated interface; the compiler checks the rest.
- The handler serves paths under the schema's `basepath`. With a router, mount it so the
  full path still reaches it (e.g. chi: `r.Handle("/*", handler)`).
- Return schema errors (`api.ErrXxx`) to send that code and HTTP status. Wrap causes with
  `.WithCause(err)` / `.WithCausef(...)`. Any other error is sent as the generic
  `WebrpcEndpoint` error (HTTP 400), so map failures to schema errors yourself.

## TypeScript client
```ts
import { Example, UserNotFoundError } from "./api.gen"

const api = new Example("https://api.example.com", fetch)

try {
  const { user } = await api.getUser({ userID: 1 })
} catch (err) {
  if (err instanceof UserNotFoundError) {
    // handle the schema error
  }
}
```
Methods take one object of named inputs and resolve to an object of named outputs.
Each schema error becomes an `<Name>Error` class.

## Go client
```go
client := api.NewExampleClient("https://api.example.com", http.DefaultClient)
user, err := client.GetUser(ctx, 1)
if errors.Is(err, api.ErrUserNotFound) {
	// handle the schema error
}
```

## Rust server and client
`webrpc-gen -schema=example.ridl -target=rust -server -client -out=./src/example.gen.rs`
generates one module; its header comment lists the Cargo dependencies to add. It needs
Rust 1.88+ and edition 2024. Declare it unformatted (or drop the skip and run `cargo fmt`
after each generate):
```rust
#[rustfmt::skip]
#[path = "example.gen.rs"]
mod example;
```
The snippets use the schema of `_examples/rust-basics`, whose `tests/doc_snippets.rs`
compiles them. Full guide: `gen/rust/README.md` in the webrpc repo.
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
Serve it with axum: the server is a tower `Service` mounted under its path prefix.
```rust
let server = ExampleServer::new(MyService);
let app = axum::Router::new().route_service("/v1/Example/{*method}", server);
let listener = tokio::net::TcpListener::bind("127.0.0.1:4242").await?;
axum::serve(listener, app).await
```
- Implement the trait with plain `async fn`s; copy signatures from the generated trait.
  Arguments arrive owned; return schema errors (`WebrpcError::USER_NOT_FOUND`), with
  `.with_cause(format!("no user {id}"))` for detail.
- Options:
  ```rust
  let options = ServerOptions::default()
      .max_body_size(64 << 20)
      .on_error(|ctx, err| eprintln!("{} {}: {err}", ctx.method(), ctx.uri().path()));
  let server = ExampleServer::new(MyService).with_options(options);
  ```
- Without tower (`-tower=false`): drops `tower-service`; call `server.handle(req).await` from hyper or any framework.
- Unit-test a method without a server:
  ```rust
  #[tokio::test]
  async fn unknown_user() {
      let req = GetUserRequest { user_id: 911, ..Default::default() };
      let err = MyService.get_user_v2(&RequestContext::default(), req).await.unwrap_err();
      assert!(err.is(&WebrpcError::USER_NOT_FOUND));
  }
  ```
- Client (reqwest by default): methods borrow what they send (`&str`, `&[T]`, `&Struct`);
  scalars, enums and file-holding arguments go by value.
  ```rust
  let client = example::ExampleClient::new("http://localhost:4242", reqwest::Client::new());
  let req = example::GetUserRequest { user_id: 1, ..Default::default() };
  match client.get_user_v2(&req).await {
      Ok(resp) => println!("{}", resp.user.username),
      Err(err) if err.is(&example::WebrpcError::USER_NOT_FOUND) => println!("no such user"),
      Err(err) => return Err(err.into()),
  }
  ```
- Streams: a method with stream outputs gets a `<Service><Method>Writer` on the server, and
  returns a `<Service><Method>Reader` on the client. `reader.next()` is the reader's own
  async method, so it needs no import; the reader is also a `futures_core::Stream`.
  ```rust
  // sketch: rust-basics has no streams. For `service Stream` with
  // `- Countdown(from: uint32) => stream (n: uint32, at: timestamp)`,
  // generated into `mod stream`. chrono::Utc::now() needs chrono's "clock" feature.
  use stream::{RequestContext, Stream, StreamCountdownWriter, WebrpcError};

  impl Stream for MyStreamService {
      async fn countdown(&self, _ctx: &RequestContext, from: u32, mut stream: StreamCountdownWriter) -> Result<(), WebrpcError> {
          for n in (1..=from).rev() {
              stream.send(n, chrono::Utc::now()).await?;
          }
          Ok(())
      }
      // and the trait's other methods
  }

  // Client:
  let mut reader = client.countdown(3).await?;
  while let Some(item) = reader.next().await {
      let (n, at) = item?;
      println!("{n} at {at}");
  }
  ```
- Files: `WebrpcFile::from_bytes(data).with_name("a.png").with_content_type("image/png")`;
  read one with `file.body.bytes().await`.

## Python server and client
`webrpc-gen -schema=example.ridl -target=python -server -client -out=./example_gen.py`
generates one module that imports only the standard library (Python 3.13+); without
`-server` and `-client` it holds only the types. The snippets use the schema of
`_examples/python-basics`. Full guide: `gen/python/README.md` in the webrpc repo.
```python
from wsgiref.simple_server import make_server

from example_gen import ExampleServer, GetUserRequest, GetUserResponse, Intent, Kind, RequestContext, User, UserNotFound, wsgi_app


class ExampleService:
    def get_user_v2(self, ctx: RequestContext, get_user_request: GetUserRequest) -> GetUserResponse | None:
        if get_user_request.user_id == 911:
            raise UserNotFound(f"no user {get_user_request.user_id}")
        user = User(id=get_user_request.user_id, username="alice", kind=Kind.User, intent=Intent.openSession)
        return GetUserResponse(code=200, user=user)

    # sketch: the protocol's other methods go here too.


make_server("127.0.0.1", 4242, wsgi_app(ExampleServer(ExampleService()))).serve_forever()
```
- A service implements the generated `<Service>` protocol: `RequestContext` first, then
  the schema's arguments in `snake_case`; several outputs return a tuple, and a struct
  output is `T | None`. Copy signatures from the protocol; mypy or pyright checks the rest.
- Raise schema errors (`UserNotFound("no user 7")`, the cause) to send that code and HTTP
  status. Any other exception is sent as a `500 WebrpcServerPanic` without its text, and logged.
- `ExampleServer(service, on_request=..., on_error=..., max_body_size=...)`. `wsgi_app` runs
  under any WSGI server; `asgi_app` runs `async def` methods (the `Async<Service>` protocol)
  under uvicorn or a framework's mount, such as FastAPI's `app.mount("/api", asgi_app(server))`.
- Client:
  ```python
  from example_gen import ExampleClient, GetUserRequest, UserNotFound

  client = ExampleClient("http://localhost:4242", headers={"X-Access-Key": "example-key"})
  try:
      response = client.get_user_v2(GetUserRequest(user_id=1))
  except UserNotFound as err:
      print(err.status, err.cause)
  ```
  `AsyncExampleClient` has the same methods as `async def`. The default transport is
  `urllib`; pass a `Transport`, a callable from `HTTPRequest` to `HTTPResponse`, to use
  httpx or requests.
- Unit-test a method without a server, with `RequestContext()` for the request:
  `ExampleService().get_user_v2(RequestContext(), GetUserRequest(user_id=911))` raises
  `UserNotFound`. `ExampleClient("http://test", server.handle)` runs a client against a
  server in process.
- Streams: the service method yields each result, and the client method returns a reader.
  ```python
  # sketch: python-basics has no streams. For `service Stream` with
  # `- Countdown(from: uint32) => stream (n: uint32, at: timestamp)`:
  def countdown(self, ctx: RequestContext, from_: int) -> Iterator[tuple[int, datetime]]:
      for n in range(from_, 0, -1):
          yield n, datetime.now(UTC)

  # Client: leaving the with block closes the connection.
  with client.countdown(3) as items:
      for n, at in items:
          print(n, at)
  ```
- Files: `file` arguments and outputs are `WebrpcFile(data, name=None, content_type=None)`,
  whole in memory (`data: bytes`). Send `WebrpcFile(pdf, name="a.pdf", content_type="application/pdf")`;
  a download method returns a `WebrpcFile` (awaited on the async client). Both sides take
  `max_body_size=` (bytes) to cap uploads and file responses.

## Rules
- Edit `.ridl` sources, never `*.gen.*` output — rerun codegen instead.
- Identifiers are case-sensitive. Run `ridlfmt` after edits. No circular imports.
- Prefer succinct method signatures (one request struct in, one response struct out);
  never mix succinct and multi-arg forms in one method.
- Common mistakes: missing `webrpc = v1`; deprecated `message` keyword (use `struct`);
  forgetting `?` on nullable fields; omitting `HTTP <status>` on non-400 errors.

## Header (required) and imports
```
webrpc = v1
name = <schema-name>
version = <schema-version>
basepath = /v1

import "path/to/file.ridl"    # everything (quotes optional)
import "../shared/ids.ridl"   # named members only
  - OrgID
```
`basepath` is required when a schema defines services. Use `basepath = /v1` for new schemas, so
methods are served under `/v1/`; `basepath = /rpc`, `/` or any other prefix also works if you
don't want a version in the path. A schema has one basepath, declared in the root file; an
imported file may omit it or repeat the same value.

`pathcase` is optional. It sets the case of the first letter of the service and method names in
default RPC paths: `literal` (default, names as written), `camelCase` or `PascalCase`. With
`pathcase = camelCase`, `Users.GetUser` is served at `/v1/users/getUser`. The value ignores case.
Only the first letter changes (`GetURL` becomes `getURL`), and REST routes and generated names
stay as written. Like basepath, it is declared in the root file; an imported file may omit it or
repeat the same value. Service names must start with an ASCII A-Z letter, so use
`pathcase = camelCase` when the first letter of the path segments must be lowercase
(`GetURL` becomes `getURL`).

Imports merge into one flat schema. An import with no referenced member can be
intentional (pulls types into the generated package) — keep those in codegen roots only.

## Multi-file layout (recommended for larger projects)
```
schema/
  main.ridl          # Go codegen root: imports errors.ridl + every app/*.ridl
  errors.ridl        # all errors in one place
  app/<app>.ridl     # per-app TS codegen roots
  service/<app>/     # one service block per domain
  model/             # shared structs, typed ids, enums
```
Go codegen runs on `main.ridl` (one unified package); TS codegen on `app/<app>.ridl`
so each webapp sees only its own surface.

## Types
`#` starts a comment; adjacent comments attach to the next definition as docs.
Core: `byte`, `bool`, `any`, `null`, `string`, `timestamp`, `uint8`-`64`, `int8`-`64`,
`float32/64`, `[]T`, `map<K,V>`.
```
struct User
  - id: uint64
  - name?: string    # optional; fields are required unless marked ?

enum SortOrder: uint32   # values default by index
  - DESC
  - ASC

type WebhookID: string          # alias: JSON stays string;
  + go.alias = typeid.UUID      # Go uses this type (typed IDs, uuid.UUID, ...)
  + go.type.import = github.com/example/typeid
```

## Services, errors, annotations
```
error 1000 Unauthorized "unauthorized" HTTP 401    # status defaults to 400
error 4001 InvalidTransition "invalid state" HTTP 409

service Example
  - GetUser(GetUserRequest) => (GetUserResponse)   # succinct form, preferred
    + @deprecated = "use NewMethod instead"
    + @access = s2s
  - Ping() => (version: string)                    # no-payload inline return is fine
```
- Group error codes by range (1xxx auth, 2xxx validation, 3xxx not-found, 4xxx business).
- A method block holds `+ @name[ = value]` annotations, `+ VERB /path` routes,
  `+ success <codes>` and `+ error <Name>` option lines; all of them interleave
  freely below the `- Method` line. Anything else in the block is a parse error.
  One annotation per line: the value after `=` follows struct-tag rules — a bare value is a
  single word (backslashes stay literal), so quote anything with spaces, a literal `#`, or escapes. Above-method
  annotations are a parse error: migrate with `ridlfmt -w <file>` to `+ @name = value`.
- A method lists the errors it can throw with one or more `+ error A|B` option lines below
  the `- Method` line; the list merges in order across lines. The old `errors A|B` clause on
  the `- Method` line is a parse error. Names are case-sensitive and must match a schema
  `error` declaration; a repeated name is a parse error.
- Go: the server and client find a `WebrpcError` with `errors.As`, so wrapping it with `%w` is fine.
  Never compare errors with `==`: use `errors.Is(err, proto.ErrXxx)`. Add context with `proto.ErrXxx.WithCause(err)`.
- Custom annotations (`@access`, `@perms`) are readable at runtime: middleware calls
  `proto.MethodCtx(ctx)` then `Annotation("access")` / `HasAnnotation(...)`.

## Error fields and details
```
error                                  # bare block: global fields on every error
  - requestId: string

error 1001 InvalidPayload "Invalid payload" HTTP 400
  - violations: []FieldViolation       # details: only this error carries them

struct FieldViolation
  - field: string                      # JSON path from the request root, e.g. "address.zip"; "" for whole-request violations
  - code: string                       # machine-readable: required, too_long, invalid_format
  - message: string                    # human-readable, safe to show to end users
```
- Field lines use the struct field grammar: `- name: type`, `?` for optional, `+ meta` lines.
- In Go, an error field or detail ending in `Id` becomes `ID`: `requestId` is `RequestID`. Struct fields keep `Id`.
- Only the root schema's bare `error` block applies; bare blocks in imported files are ignored. A schema has at most one.
- Reserved global field names: `error`, `code`, `msg`, `cause`, `status`, `name`, `message`, `details`, and
  the Go members `Error`, `Is`, `Unwrap`, `WithCause`, `WithCausef`, `StackFrames`, `As`,
  `WithDetails`, `MarshalJSON`, `UnmarshalJSON`, `Name`, `Code`, `Message`, `Cause`, `HTTPStatus`.
  A `+ json` key is checked the same way: `+ json = status` is reserved too.
- Global fields are flat in the error JSON. Details nest under an optional `details` object, so a
  detail may share a name with a global field or a base key. Name no type `<Error>Details` for an error with details.
- Go target: the type names `WebrpcError` and `WebRPCError` are reserved, and `<Error>Error` for any error with details. Name no type `<Error>Error` for an error with details.
- Within one set (the global fields, or one error's details), no two fields may share a Go name. `go.tag.json` follows the struct rule, and `file` types are not allowed.
- Required details are always sent; an unset required list is `[]` with `-fixEmptyArrays` and `null` without it, as in a struct. `details` is left out when none were attached.
- Global fields are optional for consumers: TypeScript types them `requestId?: string` and OpenAPI does not list them as `required`, since servers of other targets do not send them yet.
- Go: `var e api.XxxError; errors.As(err, &e)` then read `e.Details`, which is nil when none were sent; attach with `api.ErrXxx.WithDetails(api.XxxDetails{...})`, which only exists on errors with details.
  TypeScript: `err.details?` has the `XxxDetails` interface.
  Set global fields in `Options.OnError`, passed to `New...Server`. Compare errors with `errors.Is`, never `==`.

## REST routes
```
basepath = /v1

service Users
  - GetUser(GetUserRequest) => (GetUserResponse)
      + GET /users/{id}
      + POST /Users/GetUser      # extra route: server-only alias, keeps the old RPC path
```
- `+ VERB /path` goes under the method. Paths are absolute; the full route is `{basepath}{path}`.
- A method can have several routes. The first is canonical: the generated client calls only it.
- Any route replaces the default RPC path (`POST {basepath}{Service}/{Method}` under `literal`,
  or `POST /v1/users/getUser` under `pathcase = camelCase`). List the old path as a route to keep it.
- `pathcase` changes default RPC paths only. Routes are served exactly as written, so an alias route
  must spell the old path verbatim (e.g. `+ POST /Users/GetUser` for `literal`, or `+ POST /users/getUser`
  for `camelCase`).
- `{id}` binds to a required scalar request field (`bigint` included, sent as decimal digits).
  `GET`/`DELETE` send other fields as query params; `POST`/`PUT`/`PATCH`/`QUERY` send them in the JSON body.
- An empty body is a zero-value request and needs no `Content-Type` — empty means zero
  bytes: a whitespace-only body is a payload and still requires `application/json`, then
  decodes as the zero-value request. A route with zero body fields drops the check
  entirely: any Content-Type is accepted, and a non-empty body is parsed as JSON (unknown
  fields ignored; malformed JSON is a 400). A route *with* body fields still requires
  `application/json` for non-empty bodies: a cross-site form POST (`text/plain`) triggers
  no CORS preflight, so this check is the CSRF guard. Note the classic RPC dispatcher
  requires `application/json` on every request; the relaxed REST rules assume
  header/token auth — cookie-auth deployments need their own CSRF defense.
- `+ success <codes>` declares the method's allowed success statuses as a
  pipe-separated set, e.g. `+ success 200|201`. It applies to every route of the
  method, wherever the `+ success` line sits in the method block. One per method;
  it requires at least one route. The first is the default; no `+ success` line
  means 200. Codes must be 2xx and unique, and 204/205 are allowed
  only for methods with an empty response (no outputs or an empty struct); such routes
  never carry a response body or `Content-Type`. The WriteHeader responsibility is fixed
  at codegen time: on a single-code route (or no `+ success` line) the framework writes
  the declared status and the handler must not; on a multi-code route the Go handler
  picks one with `ResponseWriterFromContext(ctx).WriteHeader(code)` — not validated, the
  declared set is the contract. The TypeScript server picks it the same way via the
  generated `withStatus(status, result)` helper (an untagged result uses the declared
  default).
- Unit-testing a Go handler that writes a status needs a ResponseWriter in ctx: inject
  one with `context.WithValue(ctx, HTTPResponseWriterCtxKey, httptest.NewRecorder())`.
- Routed endpoints ignore unknown fields in the JSON body. A strict-decode opt-in is
  proposed in [#530](https://github.com/webrpc/webrpc/issues/530).
- The golang, typescript, rust and python targets support routes, and so does the csharp
  client. Other targets exit with an error.

## Field metadata
```
  - id: string
    + go.field.name = ID       # rename the Go field
    + go.field.type = uint64   # override the Go type
    + go.tag.db = id           # any go.tag.<name> becomes a struct tag
  - featureIndex: int
    + json = -                 # server-only: dropped from Go json AND the TS interface
```
- `+ json = -` vs `+ go.tag.json = -`: the latter is Go-only — the field stays in the TS
  interface but is always `undefined` at runtime (the TS type lies). Either way the field
  is hidden: no client puts it in a REST path, a query or a file part, and no server binds
  it from one. In the request struct of a `GET` or `DELETE` route, a `go.tag.json = -`
  field must be optional, or `webrpc-gen` fails.
- `go.tag.json` is only for Go tag options: `+ go.tag.json = createdAt,omitempty`. Its
  key (the part before the comma) must be the field's wire name, or `webrpc-gen` fails;
  `,omitempty` without a key fails too. Rename a field with `+ json = name`, which every
  target follows.
- The generator title-cases names naively (`userId` → `UserId`); fix acronyms with
  `go.field.name` (`ID`, `URL`, `URI`, `API`, `JSON`, `HTTP`, `RPC`, `IP`, `DB`, ...).

### Inferred Go types — override only to get a *different* type
| RIDL | Go |
|---|---|
| primitives, `[]T`, `map<K,V>` | direct equivalents; `timestamp` → `time.Time` |
| `name?: <simple>` | pointer (`*string`); `name?: []T` stays `[]T` (already nil-able) |
| struct fields | pointers: `*S`, `[]*S`, `map[K]*S` (succinct method arg: value) |
| enum / alias | value; pointer when optional |

Useful overrides: a different type (`json.RawMessage`, typed IDs), value-element slices
(`[]S`), non-pointer optionals. Overrides matching the table are noise — delete them.

## Custom templates
`-target` accepts a local Go text/template directory, and fields carry arbitrary
metadata — combine them to generate validators, permission constants, etc.:
```
  - email: string
    + validate = "required,maxlen=320,email"
```
```
webrpc-gen -schema=main.ridl -target=./schema/templates/validate-go -pkg=proto -out=./proto/validate.gen.go
```

## More
- Docs: https://webrpc.io/docs (schema reference, per-language generator guides).
- Examples: https://github.com/webrpc/webrpc/tree/master/_examples
  (`hello-webrpc` is a Go server plus a TypeScript web app).
- Breaking changes between releases: https://github.com/webrpc/webrpc/blob/master/MIGRATING.md
