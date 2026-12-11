webrpc-gen Golang templates
===============================

This repo contains the templates used by the `webrpc-gen` cli to code-generate
webrpc Go server and client code.


## Usage

```
webrpc-gen -schema=example.ridl -target=golang -out=./example.gen.go -pkg=main -server -client

# or 
webrpc-gen -schema=example.ridl -target=github.com/webrpc/gen-golang@v0.6.0 -out=./example.gen.go -pkg=main -server -client

# or
webrpc-gen -schema=example.ridl -target=./local-go-templates-on-disk -out=./example.gen.go -pkg=main -server -client
```

As you can see, the `-target` supports default `golang`, any git URI, or a local folder :)

### Set custom template variables
Change any of the following values by passing `-option="Value"` CLI flag to `webrpc-gen`.

| webrpc-gen -option    | Default   | Description                                                                 | Added in |
|-----------------------|-----------|-----------------------------------------------------------------------------|----------|
| `-pkg=<name>`         | `"proto"` | package name                                                                | v0.5.0   |
| `-client`             | `false`   | generate client code                                                        | v0.5.0   |
| `-server`             | `false`   | generate server code                                                        | v0.5.0   |
| `-types=false`        | `true`    | don't generate types                                                        | v0.13.0  |
| `-json=sonic`         |           | use [sonic](https://github.com/bytedance/sonic) for JSON encoding           | v0.18.0  |
| `-json=v2`            |           | use [`encoding/json/v2`](https://pkg.go.dev/encoding/json/v2) (Go 1.27+, or `GOEXPERIMENT=jsonv2`) | v0.50.0  |
| `-json=jsoniter`      |           | deprecated, unsupported: jsoniter is archived upstream; does not support omitzero | v0.12.0  |
| `-json=<pkg>`         |           | use alternative drop-in replacement import path for JSON encoding package   | v0.18.0  |
| `-fixEmptyArrays`     | `false`   | `encoding/json`: fix `null` arrays with reflect (see Go [#27589][go27589])  | v0.13.0  |
| `-errorStackTrace`    | `false`   | enables error stack traces                                                  | v0.14.0  |
| `-webrpcHeader=false` | `true`    | enable client send webrpc version in http headers                           | v0.16.0  |
| `-schemaHash=false`   | `true`    | don't emit schema hash + version helper funcs (avoids merge conflicts)      | v0.30.0  |

Example:
```
webrpc-gen -schema=./proto.json -target=golang -out server.gen.go -pkg=main -server
```

## JSON wire-format guarantees

The encoder decides what a nil slice, a nil map or a zero `time.Time` looks like on the wire.
Generated Go output that talks to JavaScript should never send `null` where the schema says `list` or `map`.

| Field state | stdlib (default) | sonic (`-json=sonic`) | v2 (`-json=v2`) |
|---|---|---|---|
| required scalar/string unset | `0` / `""` / `false` | same | same |
| required time.Time zero | renders `"0001-01-01T00:00:00Z"` | renders | renders |
| required list nil | `null` | `[]` | `[]` |
| required map nil | `null` | `{}` | `{}` |
| required struct `&T{}` | object with zero-value fields | same | same |
| required struct nil | `null` | `null` | `null` |
| optional (`?`) unset | key omitted | omitted | omitted |

- JS-facing services: use `-json=sonic` or `-json=v2`. Nil required containers render `[]`/`{}` instead of `null`.
- Required struct fields must be initialized (`&T{}`). A nil struct renders `null` under every encoder.
- Optional pointers get `,omitempty`; optional lists and maps get `,omitzero`, so a non-nil empty collection is still sent.
- `-json=v2` renders nil required containers as `[]`/`{}`, like sonic, and keeps v1 decoding behavior.
- The stdlib encoder renders **nil** slices and maps as `null`; empty-but-non-nil ones render `[]`/`{}`.
  The `-fixEmptyArrays` option patches `null` arrays at runtime with reflect (see Go [#27589][go27589]).

## Set custom Go field meta tags in your RIDL file

| CLI option flag                              | Description                                                      |
|----------------------------------------------|------------------------------------------------------------------|
| `+ go.field.name = ID`                       | Set custom field name                                            |
| `+ go.field.type = uuid.UUID`                | Set custom field type (must be able to JSON unmarshal the value) |
| `+ go.type.import = github.com/google/uuid`  | Set custom field type's import path                              |
| `+ go.tag.json = id,omitempty`               | Set the options of the `json` struct tag (see below)             |
| `+ go.tag.db = id`                           | Set `db:"id"` struct tag                                         |

Example:
```ridl
struct User
  - ID: int64
    + json = id
    + go.tag.db = id
  - UUID: string
    + json = uuid
    + go.field.type = uuid.UUID
    + go.type.import = github.com/google/uuid
    + go.tag.json = uuid,omitempty
    + go.tag.db = uuid
  - Age: int
    + go.tag.json = Age,omitempty
    + go.tag.db = age
  - Name: string
    + go.tag.db = name
  - PasswordHash: string
    + go.tag.json = -
    + go.tag.db = passwd_hash
```

will result in

```go
import "github.com/google/uuid"

type User struct {
	ID           int64     `json:"id" db:"id"`
	UUID         uuid.UUID `json:"uuid,omitempty" db:"uuid"`
	Age          int       `json:"Age,omitempty" db:"age"`
	Name         string    `json:"Name" db:"name"`
	PasswordHash string    `json:"-" db:"passwd_hash"`
}
```

`go.tag.json` is copied into the `json` tag as written. It is for the tag's options,
not for its key: the part before the first comma must be the field's JSON name, which
is its `+ json` value or else the field name. `webrpc-gen` fails on any other key, and
on an empty one such as `,omitempty`, because only Go would use that key:

```
schema error: go.tag.json key 'created_at' differs from the wire name 'createdAt' in field 'createdAt' in type 'User': go.tag.json can't rename a field; use '+ json = created_at' to rename it for every target
```

To rename a field, use `+ json = name`: every target follows it.
`+ go.tag.json = -` leaves the field out of Go's JSON only.

A struct field with `+ json = -` or `+ go.tag.json = -` is hidden. No REST path
param, query param or file part binds it, so a request can't set it.

## Optional JSON fields

With `encoding/json` or a compatible encoder, optional (`?`) pointer fields
use `omitempty`: nil is omitted, while a non-nil pointer remains present even
when its value implements `IsZero()` and returns true. This preserves explicit
zero amounts and zero timestamps.

Optional slices and maps keep `omitzero`, so nil is omitted but non-nil empty
collections remain `[]` and `{}`. Non-pointer Go type overrides also keep
`omitzero`; use a pointer override when zero and unset must be distinct.

An explicit `go.tag.json` still owns the complete tag, including omission
behavior. Pointer overrides such as `*time.Time` are recognized by their leading
`*`; named Go types that hide a pointer require an explicit JSON tag.

These rules rely on v1 `omitempty` semantics. Direct `encoding/json/v2` encoding
uses different emptiness rules and needs legacy omission semantics to preserve
non-nil pointers to empty strings, objects, and collections.

`-json=v2` keeps these semantics through `DefaultOptionsV1()`.

## REST routes

Declare routes under a method in RIDL with `+ VERB /path` lines:

```ridl
basepath = /v1

service Users
  - GetUser(GetUserRequest) => (GetUserResponse)
      + GET /users/{id}
```

The full route is `{basepath}{route.path}`, here `GET /v1/users/{id}`. Route paths are absolute.

- Declaring any route replaces the method's default RPC path. The old `/v1/Users/GetUser` path returns 404.
- To keep the default RPC path, list it as a route: `+ POST /Users/GetUser`.
- The schema's `pathcase` changes default RPC paths only. Routes are served as written.
- A method can have several routes. The server registers every one of them.
- A duplicate verb and path is a generation error.
- An alias that overlaps an unrouted method's RPC path is a generation error.
- Routes may not overlap across services.
- With `GET /a/{id}` and `QUERY /a/find`, `GET /a/find` binds `id=find`.
- The first route is canonical. The generated client calls only it.
- Later routes are server-only aliases, e.g. for legacy URLs.
- Each route binds params by its own verb. `GET /users/find` can read the query while `QUERY /users/find` reads the JSON body.
- `{id}` binds to the required scalar field `id` on `GetUserRequest`.
- `GET` and `DELETE`: every other field is a query param.
- Lists repeat the key: `?ids=1&ids=2`.
- `POST`, `PUT`, `PATCH` and `QUERY`: other fields come from the JSON body.
- Precedence: body, then path, then query. A path param wins over a same-named body field.
- A required list missing from the query binds to an empty slice.
- An optional list missing from the query stays `nil`.
- Body verbs require `Content-Type: application/json`, even with an empty body.
- Other content types get 400. This blocks cross-site `text/plain` posts, which skip CORS preflight.
- `HEAD` is served by `GET` routes.
- A 405 response sets `Allow`, and it lists `HEAD` next to `GET`.
- A bad path param returns 400, e.g. `invalid path param 'id'`.
- A missing required query param returns 400, e.g. `missing query param 'limit'`.
- Integer params are range-checked per type. `int8` value `300` returns 400.
- `bigint` params are an optional `-` and decimal digits, of any size. `0x1f`, `1e3`, `+5`, `1_000` and whitespace return 400.
- For a `bigint` URL parameter, `go.field.type` supports `BigInt` and `string`, their slices for repeated query keys, and their pointers for optional scalars. An empty optional string or zero optional value-type `BigInt` is omitted. Use `*BigInt` to send an explicit zero.
- `WebrpcMethods()` keys routed methods by their ServeMux pattern, e.g. `GET /v1/users/{id}`.
  Mount them on `http.ServeMux` (Go 1.23+) or chi v5.2.3+. Older chi treats the key as a literal path.
  The generated server itself no longer routes through `http.ServeMux`: services with routes get a
  method-first `switch` in `ServeHTTP` and one self-contained handler field per route, so an external
  mux is only needed when mounting individual methods (see `Methods()`).
- A method with two routes has two `WebrpcMethods()` entries.
- Code that mounts these keys as router paths, or compares them to `r.URL.Path`, must handle routed methods.
- `MethodCtx(ctx)` works for REST calls.
- Routes need Go 1.23+ (they use `Request.Pattern`).
- The JavaScript, Kotlin, Dart, Swift and OpenAPI targets exit with an error on routed methods.

## Migrating

Breaking changes and how to migrate are listed per release in [MIGRATING.md](../../MIGRATING.md).

## Examples

See [_examples](./_examples)

## LICENSE

[MIT LICENSE](./LICENSE)

[go27589]: https://github.com/golang/go/issues/27589