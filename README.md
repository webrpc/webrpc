<p align="center">
<picture>
  <source media="(prefers-color-scheme: dark)" srcset=".github/webrpc-wordmark-dark.svg">
  <img alt="webrpc" src=".github/webrpc-wordmark-light.svg" width="360">
</picture>
</p>

<p align="center">
<b>Write the schema. Generate the rest.</b>
</p>

<p align="center">
<a href="https://github.com/webrpc/webrpc/releases"><img src="https://img.shields.io/github/v/release/webrpc/webrpc" alt="Release"></a>
</p>

<p align="center">
<a href="https://webrpc.io/docs">Docs</a> · <a href="https://webrpc.io/docs/getting-started/quick-start">Quick start</a> · <a href="https://github.com/webrpc/benchmarks">Benchmarks</a> · <a href="https://github.com/webrpc/webrpc/discussions">Discussions</a>
</p>

webrpc is a schema-driven approach to writing backend servers for the Web. Write your server's
API interface in a schema format of [RIDL](./_examples/golang-basics/example.ridl) or [JSON](./_examples/golang-basics/example.webrpc.json),
and then run `webrpc-gen` to generate the networking source code for your server and client apps. From the schema,
`webrpc-gen` will generate application base class types/interfaces, JSON encoders, and networking code. In doing
so, it's able to generate fully functioning and typed client libraries to communicate with your server. Enjoy
strongly-typed Web services and never having to write an API client library again.

webrpc is native to the Web, with **zero dependencies in the browser**. The generated TypeScript or
JavaScript client is one file that uses the browser's own `fetch`: no runtime library, no Protobuf
and no proxy. Drop it into your web app and call it.

Under the hood, webrpc is a Web service meta-protocol, schema and code-generator tool for
simplifying the development of backend services for modern Web applications.

- [Why webrpc](#why-webrpc)
- [Install](#install)
- [Quick start](#quick-start)
- [Code generators](#code-generators)
- [Features](#features)
  - [Typed errors](#typed-errors)
  - [Streaming](#streaming)
  - [REST routes](#rest-routes)
  - [File uploads and downloads](#file-uploads-and-downloads)
  - [Annotations and hooks](#annotations-and-hooks)
  - [Mount beside your existing API](#mount-beside-your-existing-api)
  - [OpenAPI export](#openapi-export)
- [Coding agents](#coding-agents)
- [How it compares](#how-it-compares)
  - [Benchmarks](#benchmarks)
- [Examples](#examples)
- [Documentation](#documentation)
- [Contributing](#contributing)
  - [Building from source](#building-from-source)
  - [Writing your own generator](#writing-your-own-generator)
  - [Interop tests](#interop-tests)
  - [Format RIDL](#format-ridl)
- [Design and architecture](#design-and-architecture)
- [Authors](#authors)
- [License](#license)

## Why webrpc

**TLDR;** it's much simpler + faster to write and consume a webrpc service than traditional approaches
like a REST API or gRPC service.

  1. Code-generate your client libraries in full -- never write another API client again
  2. Compatible with the Web. A webrpc server is just a HTTP/HTTPS server that speaks JSON, and thus
     all existing browsers, http clients, load balancers, proxies, caches, and tools work
     out of the box (versus gRPC). cURL "just works".
  3. **Zero dependencies in the browser.** The web client is one generated file that uses `fetch`.
     No runtime library, no Protobuf and no grpc-web proxy, so nothing extra in your bundle.
  4. Be more productive, write more correct systems.

---

Writing a Web service / microservice takes a lot of work and time. REST is making me tired.
There are many pieces to build -- designing the routes of your service, agreeing on conventions
for the routes with your team, the request payloads, the response payloads, writing the actual server
logic, routing the methods and requests to the server handlers, implementing the handlers, and
then writing a client library for your desired language so it can speak to your Web
service. Yikes, it's a lot of work. Want to add an additional field or handler? yea, you
have to go through the entire cycle. And what about type-safety across the wire?

webrpc automates a lot the work for you. Now from a single [webrpc schema file](./schema/README.md),
you can use the `webrpc-gen` cli to generate source code for:
* Strongly-typed request / response data payloads for your target language
* Strongly-typed server interface and methods on the service, aka the RPC methods
* Complete client library to communicate with the web service

**When to use webrpc**

- You ship an API to browsers, mobile apps or other services, in more than one language, and don't want to write or sync clients, handlers and docs by hand.
- You want plain JSON over HTTP that works with your existing HTTP router, proxies, browsers and `curl`, not a binary protocol.
- You want zero dependencies in the browser: the generated TypeScript or JavaScript client is one file that uses the browser's own `fetch`.
- You want the schema to be the single source of truth: change the schema, regenerate, then fix the code the compiler flags.
- You use coding agents: the agent edits the schema and `webrpc-gen` writes the rest, so the output is reproducible and reviewable.

webrpc is not a hosted API platform, an API gateway or a binary protocol like gRPC.

## Install

```sh
# Homebrew
brew install webrpc/tap/webrpc-gen

# Install script (macOS, Linux): downloads the release binary and verifies its checksum
curl -fsSL https://webrpc.io/install.sh | sh

# Nix
nix profile install github:webrpc/webrpc
```

The install script reads `WEBRPC_VERSION` (e.g. `v0.51.0`, default latest) and `WEBRPC_INSTALL_DIR` (default `/usr/local/bin` if writable, else `~/.local/bin`). Binaries for macOS, Linux and Windows are also on the [releases page](https://github.com/webrpc/webrpc/releases).

For Go, Docker and other install methods, see [Install](https://webrpc.io/docs/getting-started/install).

## Quick start

1. Install [webrpc-gen](https://github.com/webrpc/webrpc/releases), see [Install](#install) above
2. Write+design a [webrpc schema file](./_examples/golang-basics/example.ridl) for your Web service
3. Run the code-generator to create your server interface and client, ie.
   - `webrpc-gen -schema=example.ridl -target=golang -pkg=service -server -client -out=./service/proto.gen.go`
   - `webrpc-gen -schema=example.ridl -target=typescript -client -out=./web/client.ts`
4. Implement the handlers for your server -- of course, it can't guess the server logic :)

Here is an example webrpc schema in RIDL format (a new documentation-like format introduced by webrpc)

```
webrpc = v1

name = your-app
version = v1.0.0
basepath = /v1

service ExampleService
  - Ping()
  - Status() => (status: bool)
  - GetUserByID(userID: uint64) => (user: User)
  - IsOnline(user: User) => (online: bool)
  - ListUsers(q?: UsersQueryFilter) => (page: uint32, users: []User)

struct User
  - id: uint64
  - username: string
  - createdAt?: timestamp

struct UsersQueryFilter
  - page?: uint32
  - name?: string
  - location?: string

error 1000 RateLimited     "too many requests"   HTTP 429
error 1001 DatabaseDown    "service outage"      HTTP 503
```

Note: `basepath` and `version` are required when a schema defines services. Use `basepath = /v1` for new schemas, as above; `basepath = /rpc`, `/` or any other prefix also works.

Each method is served at `POST {basepath}{Service}/{Method}`, here `POST /v1/ExampleService/Ping`. The optional `pathcase` header sets the case of the first letter of both names in that path: `literal` (the default, names as written), `camelCase` (`/v1/exampleService/ping`) or `PascalCase`. REST routes and the names in generated code do not change.

Generate webrpc Go server+client code:

```
webrpc-gen -schema=example.ridl -target=golang -pkg=main -server -client -out=./example.gen.go
```

and see the generated `./example.gen.go` file of types, server and client in Go. This is essentially
how the [golang-basics](./_examples/golang-basics) example was built.

Once your server runs on `localhost:8080`, call a method over plain HTTP:

```sh
curl -X POST http://localhost:8080/v1/ExampleService/GetUserByID \
  -H 'Content-Type: application/json' -d '{"userID": 1}'
```

Another option is to copy the [hello-webrpc](./_examples/hello-webrpc) example, and adapt it for your own webapp and server.

For syntax highlighting, see the [editor setup](https://webrpc.io/docs/tooling/editor-setup) guide.

## Code generators

| Generator                                              | Description                       | Schema | Client | Server |
|--------------------------------------------------------|-----------------------------------|--------|--------|--------|
| [golang](./gen/golang)         | Go 1.24+                          | v1     | ✅     | ✅     |
| [typescript](./gen/typescript) | TypeScript (ES2022+)              | v1     | ✅     | ✅     |
| [javascript](./gen/javascript) | JavaScript (ES6)                  | v1     | ✅     | ✅     |
| [kotlin](./gen/kotlin)         | Kotlin (coroutines, kotlinx.serialization) | v1     | ✅     |        |
| [dart](./gen/dart)             | Dart 3.1+                         | v1     | ✅     |        |
| [swift](./gen/swift)           | Swift 5.9+                        | v1     | ✅     |        |
| [csharp](./gen/csharp)         | C# 8+ (.NET Standard 2.0, Unity)  | v1     | ✅     |        |
| [python](./gen/python)         | Python 3.13+ (stdlib only, WSGI)        | v1     | ✅     | ✅     |
| [rust](./gen/rust)             | Rust 1.88+ (edition 2024, serde, tower, reqwest) | v1     | ✅     | ✅     |
| [openapi](./gen/openapi)       | OpenAPI 3.0.0 (Swagger)           | v1     | ✅ [*](https://github.com/swagger-api/swagger-codegen#overview) | ✅ [*](https://github.com/swagger-api/swagger-codegen#overview)  |

..contribute more! [webrpc generators](./gen/) are just Go templates (similar to [Hugo](https://gohugo.io/templates/) or [Helm](https://helm.sh/docs/chart_best_practices/templates/)).

## Features

### Typed errors

Declare every error your API can return in the schema. webrpc generates a typed error for each one in every target language and maps it to an HTTP status.

```ridl
error 2000 PetNotFound    "pet not found"      HTTP 404
error 3000 AlreadyAdopted "already adopted"    HTTP 409

service PetStore
  - AdoptPet(AdoptPetRequest) => (AdoptPetResponse)
    + error PetNotFound|AlreadyAdopted
```

Docs: [Errors](https://webrpc.io/docs/schema/errors)

### Error fields and details

Attach typed fields to errors. A bare `error` block adds fields to every error, including the built-in `Webrpc*` errors. Indented fields under one error are that error's details.

```ridl
# Global: on every error
error
  - requestId: string

# Details: only InvalidPayload carries violations
error 1001 InvalidPayload "Invalid payload" HTTP 400
  - violations: []FieldViolation

struct FieldViolation
  - field: string     # JSON path from the request root, e.g. "address.zip"; "" for whole-request violations
  - code: string      # machine-readable: required, too_long, invalid_format
  - message: string   # human-readable, safe to show to end users
```

Global fields sit flat next to `error`, `code`, `msg` and `status` on the wire. Details nest under an optional `details` object, which is left out when the server attached none. Optional fields are omitted when unset; a set zero value is sent:

```json
{
  "error": "InvalidPayload",
  "code": 1001,
  "msg": "Invalid payload",
  "status": 400,
  "requestId": "req-123",
  "details": {
    "violations": [{ "field": "email", "code": "required", "message": "Enter an email address." }]
  }
}
```

In Go, global fields are fields on `WebrpcError`, and each error with details gets an `<Error>Details` struct and an `<Error>Error` type, an alias of the generic `WebrpcDetailedError[<Error>Details]`. It embeds `WebrpcError` and has a `Details` field, and its `WithDetails` takes the struct by value:

```go
handler := api.NewExampleServer(&ExampleRPC{}, &api.Options{
	OnError: func(r *http.Request, rpcErr *api.WebrpcError) {
		rpcErr.RequestID = middleware.GetReqID(r.Context())
	},
})

return nil, api.ErrInvalidPayload.WithDetails(api.InvalidPayloadDetails{Violations: violations})

var invalid api.InvalidPayloadError
if errors.As(err, &invalid) && invalid.Details != nil { /* read invalid.Details.Violations */ }
```

`Details` is nil when the server sent none, so check it before reading. `errors.Is(err, api.ErrInvalidPayload)` and `errors.As` into a `WebrpcError` work too.

Error fields and details named with a trailing `Id` use Go's `ID` initialism: `requestId` is `RequestID`, `userId` is `UserID`. Add `+ go.field.name = ReqID` to override it. Struct fields keep their names.

Errors sent before the handler runs belong in `OnRequest`, so `OnError` runs. The package-level `RespondWithError(w, err)` runs no hooks.

In TypeScript, global fields are optional properties on `WebrpcError`, and in OpenAPI they are not `required`, until the servers of every target send them. Each error with details gets an `InvalidPayloadDetails` interface, and the error subclass has an optional `details` property, such as `InvalidPayloadError.details?.violations`. In OpenAPI, the error schema has an optional `details` property that refs an `InvalidPayloadDetails` schema.

`WebrpcError` is not comparable. Use `errors.Is` instead of `==`. See [MIGRATING.md](./MIGRATING.md).

### Streaming

Put `stream` after `=>` to stream a method's output. Clients read each message as it arrives, over a plain HTTP response.

```ridl
service PetStore
  - WatchPets(WatchPetsRequest) => stream (PetEvent)
```

Docs: [Streaming](https://webrpc.io/docs/schema/streaming) · Example: [webrpc-streaming](./_examples/webrpc-streaming)

### REST routes

Add a `+ VERB /path` line under a method to serve it over REST. The route is served at `{basepath}{path}` and replaces the method's default RPC path, `POST {basepath}{Service}/{Method}`. To keep the old path working, list it as a route too, such as `+ POST /PetStore/GetPet`.

```ridl
basepath = /v1

service PetStore
  - GetPet(GetPetRequest) => (GetPetResponse)
    + GET /pets/{id}
```

Docs: [REST routes](https://webrpc.io/docs/schema/rest-routes)

### File uploads and downloads

Use the `file` type in a request struct to upload a file. Uploads go as multipart form data next to the JSON fields. A method with a single `file` output downloads a file as the raw response body.

```ridl
struct UploadPhotoRequest
  - petId: uint64
  - photo: file

service PetStore
  - UploadPhoto(UploadPhotoRequest) => (UploadPhotoResponse)
  - DownloadPhoto(DownloadPhotoRequest) => (file)
```

Docs: [Files](https://webrpc.io/docs/schema/files)

### Annotations and hooks

Tag a method with your own `@annotations`. Generators read the ones they know, such as `@deprecated`, and your code reads the rest at runtime. The Go server also has `OnRequest` and `OnError` hooks, which work like gRPC interceptors. Every generated client reports its schema version, so you can see who still calls what.

```ridl
service PetStore
  - AdoptPet(AdoptPetRequest) => (AdoptPetResponse)
    + @auth = user
    + @ratelimit = 10/min
  - FindPet(FindPetRequest) => (FindPetResponse)
    + @deprecated = "Use ListPets instead."
```

Docs: [Annotations](https://webrpc.io/docs/schema/annotations)

### Mount beside your existing API

A generated server is a standard HTTP handler. Put it on the router you run today, next to your REST endpoints, behind the same middleware. No second port, no sidecar, no rewrite.

```go
r.Use(auth.Verify)

// the REST API you already run
r.Mount("/api", legacyAPI)

// webrpc, same router, same middleware
r.Handle("/v1/*", proto.NewPetStoreServer(&Server{}))
```

Docs: [Go generator](https://webrpc.io/docs/generators/go)

### OpenAPI export

The `openapi` target writes an OpenAPI 3.0.0 spec from your schema. Use it with any OpenAPI generator to build clients and servers.

```sh
webrpc-gen -schema=hello-api.ridl -target=openapi -out=./openapi.yaml
```

Docs: [OpenAPI](https://webrpc.io/docs/generators/openapi)

## Coding agents

Using an AI coding agent? Point it at the [webrpc skill](./skills/webrpc/SKILL.md), so it can write RIDL schemas, run `webrpc-gen` and use the generated code. With `webrpc-gen` installed, the agent can print the skill for its exact version:

```
webrpc-gen -skill
```

Or install it as an agent skill:

```
npx skills add webrpc/webrpc
```

See the [agent skill](https://webrpc.io/docs/getting-started/agent-skill) guide for more.

## How it compares

| | webrpc | gRPC | Twirp | OpenAPI | By hand |
|---|---|---|---|---|---|
| Schema | RIDL or JSON | Protobuf | Protobuf | YAML or JSON | None |
| On the wire | JSON over HTTP | Protobuf over HTTP/2 | Protobuf or JSON over HTTP | JSON over HTTP | Whatever you wrote |
| Browser calls | Direct, with `fetch` | Needs grpc-web or a gateway | Direct, with JSON | Direct | Direct |
| Web client dependencies | None, one generated file | grpc-web and Protobuf runtimes | Protobuf runtime | Varies by generator | None |
| Streaming | Server to client, over plain HTTP | Bidirectional, over HTTP/2 | No | Limited | Build it yourself |
| Typed errors | Declared per schema and per method | Status codes plus details | Fixed code set plus metadata | Per response schema | By convention |
| REST routes | Opt in per method | Via gateway annotations | No | Native | Native |

Read more: [vs gRPC](https://webrpc.io/docs/compare/vs-grpc), [vs Twirp](https://webrpc.io/docs/compare/vs-twirp), [vs OpenAPI](https://webrpc.io/docs/compare/vs-openapi), [vs hand-written](https://webrpc.io/docs/compare/vs-hand-written).

Pick gRPC when every hop is service to service and you need bidirectional streams or binary throughput.

### Benchmarks

Every test in the [benchmarks](https://github.com/webrpc/benchmarks) suite makes the same call, `GetTimeline`. It sends 1.2 KB of JSON and gets back a social feed of 20 posts: 13.9 KB of JSON.

webrpc runs against gRPC-Web (Envoy), grpc-gateway, Connect and Twirp, from Go and Chromium clients, over HTTP/1.1 and HTTP/2 with TLS. In the 2026-12-09 run (webrpc v0.58.0, Apple M4 Pro):

- **Browser:** webrpc served the most requests per second of every stack tested, over both HTTP/1.1 and HTTP/2.
- **Server CPU:** webrpc used the least CPU per request of the JSON stacks, about a third less than Connect (json) and half of Twirp (json).
- **Cross-language:** a matrix runs every client against every server, across Go, Rust, Node.js, Python and the browser.

Charts and the latest results: [webrpc.io/#benchmarks](https://webrpc.io/#benchmarks). Method and raw data: [webrpc/benchmarks](https://github.com/webrpc/benchmarks).

## Examples

| Example                                        | Description                                   |
|------------------------------------------------|-----------------------------------------------|
| [hello-webrpc](./_examples/hello-webrpc)           | Go server <=> TypeScript webapp                    |
| [golang-basics](./_examples/golang-basics)         | Go server <=> Go client                            |
| [golang-api-acl](./_examples/golang-api-acl)       | Go server with JWT auth and per-method ACL         |
| [golang-imports](./_examples/golang-imports)       | Go server, schema split across RIDL files          |
| [node-js](./_examples/node-js)                     | Node.js server <=> JavaScript client, no dependencies |
| [node-ts](./_examples/node-ts)                     | Node.js server <=> TypeScript webapp client        |
| [python-basics](./_examples/python-basics)         | Python server <=> Python client, stdlib only       |
| [python-frameworks](./_examples/python-frameworks) | Python server hosted by web frameworks, async client |
| [rust-basics](./_examples/rust-basics)             | Rust server <=> Rust client                        |
| [tanstack-query](./_examples/tanstack-query)       | TypeScript client with TanStack Query (React)      |
| [webrpc-streaming](./_examples/webrpc-streaming)   | Go chat server <=> TypeScript webapp, streaming    |

More walkthroughs are on the [examples](https://webrpc.io/docs/getting-started/examples) page.

## Documentation

Full docs are at [webrpc.io/docs](https://webrpc.io/docs):

- [Getting started](https://webrpc.io/docs/getting-started/introduction)
- [Schema (RIDL)](https://webrpc.io/docs/schema/ridl-overview)
- [Generators](https://webrpc.io/docs/generators/go)
- [Guides](https://webrpc.io/docs/guides/auth-and-acl)
- [Write your own generator](https://webrpc.io/docs/write-your-own/template-basics)
- [Tooling](https://webrpc.io/docs/tooling/webrpc-gen-cli)
- [Compare](https://webrpc.io/docs/compare/vs-grpc)
- [Schema reference](./schema/README.md) and [MIGRATING.md](./MIGRATING.md)

**Schema.** A webrpc schema describes your structs, enums, services and errors. It uses a small set of types, such as integers, floats, lists, maps and structs. See [Types](https://webrpc.io/docs/schema/types) and the [schema readme](./schema/README.md).

> **Terminology note:** `webrpc` is always written as a single all-lowercase word, and `RIDL` (RPC Interface Design Language, `.ridl`) is always written in all uppercase.

## Contributing

### Building from source

1. Install Go 1.26+
2. $ `make build`
3. $ `make test`
4. $ `make install`

### Writing your own generator

See [webrpc-gen documentation](./gen). For a walkthrough, read [Template basics](https://webrpc.io/docs/write-your-own/template-basics).

### Interop tests

Every webrpc generator implements the reference `TestApi` schema. Run `webrpc-test` to check your generated client and server against it. See [Interop tests](https://webrpc.io/docs/write-your-own/interop-tests).

### Format RIDL
- Use [ridlfmt](https://github.com/webrpc/ridlfmt)
- Supports same arguments as `gofmt` 
- See: [Example](https://github.com/webrpc/webrpc/blob/master/_examples/golang-basics/Makefile#L4)

## Design and architecture

<details>
<summary>Read the original design notes</summary>

webrpc services speak JSON, as our goals are to build services that communicate with webapps.
We optimize for developer experience, ease of use and productivity when building backends
for modern webapps. However, webrpc also works great for service<->service communication,
but it won't be as fast as gRPC in that scenario, but I'd be surprised to hear if for the majority
of cases that this would be a bottleneck or costly tradeoff.

webrpc is heavily inspired by gRPC and Twirp. It is architecturally the same and has a similar
workflow, but simpler. In fact, the webrpc schema is similar in design to protobuf, as
in we have messages (structs) and RPC methods, but the type system is arguably more flexible and
code-gen tooling is simpler. The [webrpc schema](./schema/README.md) is a documentation-like
language for describing a server's api interface and the type system within is inspired by Go,
Typescript and WASM.

We've been thinking about webrpc's design for years, and were happy to see gRPC and Twirp
come onto the scene and pave the way with some great patterns. Over the years and after writing
dozens of backends for Javascript-based Webapps and native mobile apps, and even built prior
libraries like [chi](https://github.com/go-chi/chi), a HTTP router for Go -- we asked ourselves: 

Why have "Rails" and "Django" been such productive frameworks for writing webapps? And the answer
we came to is that its productive because the server and client are the same program,
running in the same process on the same computer. Rails/Django/others like it, when rendering
client-state can just call a function in the same program, the client and the server
are within the same domain and same state -- everything is a function-call away. Compare this to
modern app development such as writing a React.js SPA or a native iOS mobile app, where the app
speaks to an external API server with now the huge added effort to bridge data/runtime from
one namespace (the app) to an entirely other namespace (the server). It's too much work and
takes too much time, and is too brittle. There is a better way! instead of writing the code..
just generate it. If we generate all of the code to native objects in both app/server,
suddenly, we can make a remote service once again feel like calling a method on the same
program running on the same computer/process. Remote-Procedure-Call works!

Finally, we'd like to compare generated RPC services (gRPC/Twirp/webrpc/other) to the most
common pattern to writing services by "making a RESTful API", where the machinery is similar
to RPC services. Picture the flow of data when a client calls out to a server -- from a client
runtime proxy-object, we encode that object, send it over the wire, the server decodes it into
a server runtime proxy-object, the server handler queries the db, returns a proxy object,
encodes it, and sends the function return data over the wire again. That is a ton of work,
especially if you have to write it by hand and then maintain robust code in both the client and
the server. Ahh, I just want to call a function on my server from my app! Save yourself the work
and time, and code-generate it instead - Enter gRPC / Twirp .. and now, webrpc :) 

</details>

## Authors

* [Peter Kieltyka](https://github.com/pkieltyka)
* [Vojtech Vitek](https://github.com/VojtechVitek)
* [José Carlos Nieto](https://github.com/xiam)
* ..and full list of [contributors](https://github.com/webrpc/webrpc/graphs/contributors)!

## License

MIT
