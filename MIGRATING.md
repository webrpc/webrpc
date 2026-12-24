# Migrating between webrpc versions

Breaking changes per release, newest first. Each entry starts with the error you see after regenerating with the new `webrpc-gen`, so you can search this page for it.

## Unreleased

### OpenAPI: struct field properties use the `+ json` name

A struct field with `+ json = <name>` is now listed in `properties` and `required` under `<name>`. It used the RIDL field name before. A field with `+ json = -` is left out.

### Go: `OnError` and `OnRequest` on the server struct are deprecated

Gopls and staticcheck flag `rpc.OnError` and `rpc.OnRequest` as deprecated. They still work. Pass the hooks in `Options` instead:

```go
- rpc := api.NewExampleServer(&ExampleRPC{})
- rpc.OnError = onError
+ rpc := api.NewExampleServer(&ExampleRPC{}, &api.Options{OnError: onError})
```

### Go: `WebRPCError` is now `WebrpcError`, and errors can't be compared with `==`

`WebRPCError` is renamed to `WebrpcError`. The old name is a deprecated alias, so `go fix ./...` (Go 1.26+) rewrites it.

`WebrpcError` is no longer comparable. `err == proto.ErrX` and `switch err { case proto.ErrX: }` stop compiling. Use `errors.Is`:

```go
- if err == proto.ErrUserNotFound {
+ if errors.Is(err, proto.ErrUserNotFound) {
```

A `WebrpcError` also can't be a map key. Key by `Code` instead. `errors.Is`, `errors.As`, `OnError` and returning sentinels work as before.

### Go: an error with details has its own sentinel type

An error that declares details is now a `<Name>Error` (an alias of the generic `WebrpcDetailedError[<Name>Details]`) that embeds `WebrpcError`, with a `Details *<Name>Details` field and a typed `WithDetails(<Name>Details)`. `var e WebrpcError = ErrX` stops compiling for such errors. Declare it as `error`, or use `ErrX.WebrpcError`. A stream error with details comes back as a `<Name>Error` value, a plain one still as `*WebrpcError`, so use `errors.As`, not a type assertion.

A client reads details with `var e XError; errors.As(err, &e)` and `e.Details`, which is nil when the server sent none. A type assertion `err.(WebrpcError)` fails on these errors: use `errors.As(err, &rpcErr)`.

### Go: an alias of `bigint`, `timestamp` or an enum changes its JSON

If a Go server or client sent `{}` or an integer for a field whose type is an alias of `bigint`, `timestamp` or an enum, it now sends what the TypeScript generator already did: a decimal string, an RFC 3339 string or the enum name. Go generated `type Big BigInt`, a defined type that lost the JSON and text methods of its target. The alias now carries methods that delegate to the target, so a Go peer that relied on the old encoding must be regenerated together with its counterpart.

An enum alias is now sent as the enum name, not its integer: `1` becomes `"DISABLED"`. An old and a new Go peer can't decode each other, so regenerate every Go peer together. Enum integers you stored in a database or a cache no longer decode: migrate them to the names first.

Aliases with `+ go.type` or `+ go.alias` are unchanged. An alias of such an alias, such as `type Outer: Aliased` after `type Aliased: bigint` with `+ go.alias = BigInt`, follows the target like any other: `Outer` now encodes as a decimal string. This holds only when the `+ go.alias` value is the target's own Go type (`BigInt`, `time.Time` or the enum's name). Any other `+ go.alias` or `+ go.type` in the chain keeps the old encoding.

If your own code declares `MarshalJSON`, `UnmarshalJSON`, `MarshalText` or `UnmarshalText` on a generated alias of `bigint` or `timestamp`, or `MarshalText` or `UnmarshalText` on an alias of an enum, the package no longer compiles:

```
./api.gen.go:42:14: method Big.MarshalJSON already declared at ./big.go:5:14
```

Delete your methods if they only restored the target's encoding: the generated ones now do that. To keep a custom encoding, define the type yourself and point the alias at it with `+ go.type`.

### Annotations above a method are a parse error

**Error**

```
annotations above a method are no longer supported: write it below the method as '+ @name = value', or run 'ridlfmt -w <file>' to migrate, get ridlfmt at https://github.com/webrpc/ridlfmt/releases
```

**Fix**

Move each `@name[:value]` line below its `- Method` line as `+ @name = value`. Run `ridlfmt -w <file>` to do it for the whole file. Get ridlfmt from [its releases page](https://github.com/webrpc/ridlfmt/releases). `ridlfmt` does not move an annotation that sits after the last method, so move that one by hand.

The public `ridl.Parser.Warnings()` API was removed. Above-method annotations now fail with the error instead of a warning, so there is nothing left to report. Remove calls to `Warnings()`.

### Go: map values that are aliases or enums are no longer pointers

**Error**

```
cannot use b (variable of type *B8) as B8 value in assignment
cannot use []*Color{…} (value of type []*Color) as []Color value in assignment
*server.Impl does not implement Service (wrong type for method Labels)
		have Labels() (map[string]Label, error)
		want Labels() (map[string]*Label, error)
```

**Fix**

A map value that is an alias or an enum, or a list of them, was generated with a pointer. `map<string,B8>` was `map[string]*B8` and `map<string,[]Color>` was `map[string][]*Color`. They are now `map[string]B8` and `map[string][]Color`, the same types these schema types have outside a map. Drop the pointer where your code builds or reads these maps, for example assign `*b` instead of `b`, or `[]Color{c}` instead of `[]*Color{&c}`.

The change reaches the service interface and the client methods, so server implementations stop compiling ("does not implement") and client call sites need the same edit:

```go
// before
func (s *Server) Labels(ctx context.Context) (map[string]*Label, error)
func (s *Server) Colors(ctx context.Context) ([]*Color, error)
// after
func (s *Server) Labels(ctx context.Context) (map[string]Label, error)
func (s *Server) Colors(ctx context.Context) ([]Color, error)
```

A `null` map value used to decode to a nil pointer. It now decodes to the zero value without an error, so code that tested for `nil` to detect `null` no longer sees it.

A list of a byte alias in a map, such as `map<string,[]B8>` with `type B8: byte`, now encodes as a base64 string like any `[]B8`. Before, it was a JSON array of numbers, so clients that sent or read that array must switch to the string.

### TypeScript and JavaScript: undeclared keys are dropped when a struct is decoded

If a method, or the result of a call, is missing a key that the schema doesn't declare, add the field to the schema. Decoding a struct now builds a new object holding only its declared fields, as Go's decoder does. This applies to the TypeScript and JavaScript servers (method arguments, succinct inputs and REST body fields) and clients (responses and stream messages), nested structs and lists of structs included. A field with `+ json = -` has no wire name, so its key is dropped too. Map keys and `any` values are kept as sent.

Clients now decode every response, not only in schemas that use `bigint`. A null optional field in a response stays `null`, as before. A method with no outputs resolves with `{}` rather than the response body. `JsonDecode(data, type)` drops undeclared keys too.

Decoding never writes to its input. `JsonDecode` returns a new object for a struct, and a list or map is copied when one of its elements changes. Code that expected the decoded value to be the object it passed in should use the return value.

### `go.tag.json` can't rename a field

**Error**

```
schema error: go.tag.json key 'created_at' differs from the wire name 'createdAt' in field 'createdAt' in type 'User': go.tag.json can't rename a field; use '+ json = created_at' to rename it for every target
```

**Fix**

`go.tag.json` is for Go struct tag options such as `,omitempty`. Its key, the part before the first comma, must now be the field's wire name: its `+ json` value, or else the field name. Before, another key renamed the field in Go only. The other targets kept the wire name, so a TypeScript client and a Go server disagreed about the field without any error.

Rename the field with `+ json`, which every target follows, and keep `go.tag.json` for the options:

```ridl
  - createdAt?: timestamp
    + json = created_at
    + go.tag.json = created_at,omitempty
```

The generated Go code doesn't change: the Go struct tag is still the `go.tag.json` value as written. The other targets now use `created_at` too, so regenerate their clients and servers together. To keep the name the other targets used, make the key `createdAt` instead; then Go's JSON key changes.

- An empty key is an error too: `go.tag.json ',omitempty' has no key`. With `+ go.tag.json = ,omitempty` on `createdAt`, Go named the key `CreatedAt`. Write the key: `+ go.tag.json = createdAt,omitempty`. That changes Go's key to `createdAt`, the name the other targets already use. To keep `CreatedAt` in every target instead, use `+ json = CreatedAt` with `+ go.tag.json = CreatedAt,omitempty`.
- `+ go.tag.json = -` still leaves the field out of Go's JSON. `-,omitempty` is an error: Go reads it as the literal key `-`.
- The same rule covers `go.tag.json` on a method argument of a JSON schema.
- REST path and query keys and multipart part names are always the wire name now. The Go server and client, the TypeScript and JavaScript servers and clients, and the C#, Dart, Kotlin and Swift clients no longer read `go.tag.json` for them.
- A struct field with `+ go.tag.json = -` is never a route param or a file part: see the next entry.

### A hidden struct field is never bound from a route or a file part

A struct field with `+ json = -` or `+ go.tag.json = -` is hidden: it is server-side data. No target sends or binds it as a path param, a query param or a multipart file part now, so a request can't set it.

Before, the Go server bound a hidden field of a request struct from the query key `-` on a `GET` or `DELETE` route, and a hidden file field from the part named `-`. A caller could set the field with `GET /users?-=x`. The Go client sent it the same way, the Rust client sent a hidden file field as the part `-`, and the C# client failed to generate.

- A route whose path names a hidden field fails:

  ```
  schema error: path param '{secret}' of method 'Users.Find' names a field that '+ json = -' leaves out of JSON: a hidden field is never bound from a route, so remove the meta or the param
  ```

- A hidden field of a `GET` or `DELETE` request struct can now have any type. It was rejected unless it was a scalar or a list of scalars, as a query param must be.
- A method argument with `json = -`, which only a JSON schema can declare, is not hidden. It is an input that travels in the route alone: the path or the query binds it by its name, and it is never in the body. That is unchanged.
- The TypeScript and JavaScript REST clients build the query of a `GET` or `DELETE` call from the route's params alone. Before, they sent every key of the request object, so a field with `+ go.tag.json = -`, or a key the schema doesn't declare, went into the URL. The query keys now follow the schema's field order, not the order of the request object's keys.
- A required field with `+ go.tag.json = -` in the request struct of a `GET` or `DELETE` route fails:

  ```
  schema error: field 'internal' of method 'Users.Find' is required and hidden with '+ go.tag.json = -', but route 'GET /find/{id}' has no body and never binds a hidden field, so no request can supply it: make the field optional, or hide it in every target with '+ json = -'
  ```

  `go.tag.json = -` hides the field in Go alone. The other targets keep it, and their servers rejected every request without it. A field with `+ json = -` is in no target's wire type, so it can stay required.

### A client error's cause quotes at most 200 characters of the response

When a client can't use a response, its error's `cause` quotes the response text. The cause now holds the first 200 characters, and then the length of the whole text:

```
expected a JSON error object: response text: <the first 200 characters>… (1834 chars)
```

Before, the TypeScript, JavaScript, Kotlin and Swift clients put the whole text in the cause, so a proxy's error page or a large body went into logs and error reports with the error. The C# client cut the text at 512 characters and added `...`.

- A text of 200 characters or fewer is quoted whole, without the `… (N chars)` marker.
- The cut and the length count Unicode code points, so a surrogate pair is never split.
- The rule covers a body that isn't JSON, a body that isn't a JSON object, a stream line that isn't JSON, and a value that is no bigint (`invalid bigint value: …`, and `invalid bigint: …` in C#).
- The `cause` of an error that the server sent is not cut.
- If your code reads the response text out of `cause`, it gets the excerpt now.
- In the TypeScript and JavaScript clients, the cause of a body that isn't JSON starts with the engine's own `JSON.parse` message, which is left as it is. That message can quote a little of the text: about 10 characters in V8, and up to about 200 in JavaScriptCore.
- C#: the serializer's own message is cut by the same rule, since it can quote a value whole. A `WebrpcBadResponseException` for a response that fails to deserialize has no `InnerException` now: the serializer's exception prints that message in `ToString()`.
- Swift: the decoder's own text in the cause is cut by the same rule, since it can quote a bad enum value or a map key whole.
- Go: the decoder's own message in the cause is cut by the same rule, since it can quote a bad timestamp, bigint or number whole. `errors.As` and `errors.Is` still reach the decoder's error. The Go server cuts the same message in its `failed to unmarshal request data` error, and the value in its `invalid path param` and `invalid query param` errors.
- Kotlin: a result that fails to decode throws a `WebRpcError` now, where it threw kotlinx's `SerializationException`. Its `error` is `WebrpcBadResponse`, its `code` is -5 and its `message` is `Unable to decode response`. Its `causeString` is kotlinx's own message, cut by the same rule, since that message can quote a bad value or a map key whole.
- Kotlin: an error response whose body is no webrpc error has `code` -5 and `ErrorKind.WEBRPC_BAD_RESPONSE` now, like every other `WebrpcBadResponse`. It had -999 and `ErrorKind.UNKNOWN`. If you match that case by `ErrorKind.UNKNOWN`, match `ErrorKind.WEBRPC_BAD_RESPONSE`. A JSON object without a `code`, such as `{}` or `{"msg":"Gateway"}`, is no webrpc error either: it was a `WebrpcEndpoint` error with code -999.
- Rust: serde's own message in the cause is cut by the same rule, since it can quote a bad string or enum value whole.
- Python: the decoder's own message in the cause is cut by the same rule, since it can quote a bad bigint, timestamp or enum value whole. A cut message's exception is no longer the error's `__cause__`, since a traceback prints it whole; it stays in `__context__`.
- The Go, Rust, Python and Dart clients never quoted the response text.

### TypeScript client bigint values

The TypeScript client now returns native `bigint` values wherever the schema declares `bigint`, including maps, nested lists, aliases and stream messages. Servers must encode these values as decimal strings on the wire. A JSON number or `null` in a required bigint slot raises `WebrpcBadResponseError`.

A native `bigint` inside an `any` field now encodes as a decimal string even in schemas without a declared `bigint`. Previously encoding threw. TanStack Query keys use the same strings. An `any` field containing a decimal string still decodes as a string.

### TypeScript server rejects non-object RPC requests

If a call now returns HTTP 400 with `request data must be a JSON object`, send the method's arguments as a JSON object. For a method with no arguments, use `{}`. An empty body and JSON `null` still work for object requests. A succinct method in a JSON schema takes its declared input directly, so a string or list input is sent as a string or list. For a succinct map, JSON `null` decodes to an empty map.

### TypeScript server validates the contents of maps, lists and aliases

An invalid element in a collection now returns HTTP 400 before the method runs. Send bigint values as decimal strings, including in nested collections and recursive structs, and use JSON `null` for a field declared as `null`. Byte lists accept standard padded base64 from Go, including inside maps and lists. Malformed base64 now returns HTTP 400.

### TypeScript generated name collisions

If generation reports that a schema name collides with a generated helper or error class, rename the schema declaration. For example, an error named `UserNotFound` generates the class `UserNotFoundError`, so a struct needs a different name. Standard web and JavaScript names such as `Response` and `Array` are supported.

If TypeScript server generation reports a file part colliding with the multipart `json` part, rename the file part in the schema and regenerate both peers.

### TypeScript server request size and file validation

Generated servers now return HTTP 413 for JSON requests over 100 KiB and multipart requests over 32 MiB. Pass `{ maxBodySize, maxUploadSize }` to `serve<Service>Rpc` to set limits in bytes. Requests with JSON arguments must declare `Content-Type: application/json` before sending the body. For a bodyless POST, pass a `Request` with no body or send `Content-Length: 0`.

If a multipart request now returns HTTP 400, send `json` once as a text field and send files as file parts. Only list fields accept repeated file parts.

### JavaScript server: `serve<Service>Rpc` replaces the Express app

**Error**

```
SyntaxError: The requested module './example.gen.mjs' does not provide an export named 'createExampleApp'
```

**Fix**

The JavaScript server (`-target=javascript -server`) no longer imports `express` or builds an Express app. It now generates `serve<Service>Rpc(service, ctx, request)`, like the TypeScript server: it takes a web-standard `Request` and returns a `Response`, or `null` when the path is not one of the service's methods. The generated code has no imports, so it runs on `node:http`, express, Bun or Deno.

Method handlers are now camelCase and take your context first:

```js
// Before
const app = createExampleApp({
  GetUser: async ({ userId }) => ({ user: await db.user(userId) }),
})
app.listen(4242)

// After: a web-standard Request in, a Response out.
import http from 'node:http'
import { Readable } from 'node:stream'
import { pipeline } from 'node:stream/promises'
import { serveExampleRpc } from './example.gen.mjs'

const service = {
  getUser: async (ctx, { userId }) => ({ user: await db.user(userId) }),
}

// A client that disconnects mid-response rejects the response pipeline with a
// premature close or a socket error: nothing to report.
const disconnectCodes = new Set(['ERR_STREAM_PREMATURE_CLOSE', 'ECONNRESET', 'EPIPE'])

// The Request constructor throws on CONNECT, TRACE and TRACK: answer them first.
const forbiddenMethods = new Set(['CONNECT', 'TRACE', 'TRACK'])

// Node hands every request a stream; only one with Content-Length or
// Transfer-Encoding has a body.
const hasBody = (req) => req.method !== 'GET' && req.method !== 'HEAD' &&
  (req.headers['content-length'] !== undefined || req.headers['transfer-encoding'] !== undefined)

const toRequest = (req) => new Request(`http://${req.headers.host}${req.originalUrl ?? req.url}`, {
  method: req.method,
  headers: req.headers,
  body: hasBody(req) ? Readable.toWeb(req) : undefined,
  duplex: 'half',
})

// handle returns false when the request is not one of the service's methods.
const handle = async (req, res, ctx) => {
  if (forbiddenMethods.has(req.method)) {
    res.writeHead(405, { Allow: 'POST' }).end()
    return true
  }
  let request
  try {
    request = toRequest(req)
  } catch {
    res.writeHead(400).end()
    return true
  }
  const response = await serveExampleRpc(service, ctx, request)
  if (response === null) return false
  res.writeHead(response.status, Object.fromEntries(response.headers))
  // Stream the body, such as a file download, without buffering it.
  if (response.body && (res.destroyed || res.closed)) {
    // The client is gone already: release the body, such as an open file.
    await response.body.cancel().catch(() => {})
  } else if (response.body) {
    await pipeline(Readable.fromWeb(response.body), res).catch((err) => {
      if (!disconnectCodes.has(err?.code)) console.error(err)
    })
  } else {
    res.end()
  }
  return true
}

// On node:http
http.createServer(async (req, res) => {
  try {
    if (!(await handle(req, res, {}))) res.writeHead(404).end()
  } catch (err) {
    console.error(err)
    if (!res.headersSent) res.writeHead(500)
    res.end()
  }
}).listen(4242)

// On express: mount it before any body parser, as it reads the body itself.
app.use(async (req, res, next) => {
  try {
    if (!(await handle(req, res, { user: req.user }))) next()
  } catch (err) {
    next(err)
  }
})
```

Errors use the webrpc error JSON that every webrpc client reads: `{"error", "code", "msg", "cause", "status"}`. Previously, the server wrote `{"msg", "status"}` or plain text. Throw the generated error classes, such as `new UserNotFoundError({ cause: 'no user 42' })`, for schema errors; any other exception becomes a 400 `WebrpcEndpoint` error whose `cause` is the exception message, as in the TypeScript server.

The server checks requests before your handlers run. It accepts only `POST`, and a request with a body must declare `Content-Type: application/json`, checked before the body is read; only a request known to have no body (`Content-Length: 0`) may omit it, and is read as `{}`. A body that is not a JSON object is a 400. Arguments are validated against their schema types, including nested structs, lists, maps and aliases, and `bigint` values become `BigInt`. JSON bodies are capped at 100 KiB, like Express's default, and upload bodies at 32 MiB, like the Go server's; a larger body is a 413. Raise the caps with `serveExampleRpc(service, ctx, request, { maxBodySize, maxUploadSize })`. The server no longer checks that the result has every output field. Return `withStatus(201, result)` for a custom HTTP status. File upload and download methods are now supported.

### JavaScript client: plain objects, error classes, BigInt and the Webrpc header

**Error**

```
TypeError: user.toJSON is not a function
```

**Fix**

The JavaScript client (`-target=javascript -client`) now behaves like the TypeScript client.

Structs are plain objects. The client no longer generates a class per struct, so `new User(...)`, `user.toJSON()` and `user instanceof User` no longer work. Reading and writing fields, such as `user.id`, still works, and nested structs are now plain objects too:

```js
// Before
const { user } = await api.getUser({ userId: 1 })
send(user.toJSON())
const draft = new User({ id: 1, username: 'alice' })

// After
const { user } = await api.getUser({ userId: 1 })
send(user)
const draft = { id: 1, username: 'alice' }
```

Errors are instances of the generated error classes instead of the parsed error JSON. Read `err.message` instead of `err.msg`, and `err.name` instead of `err.error`; `code`, `status` and `cause` keep their names. A response that is not a webrpc error object, such as a `null` body or an HTML error page, is a `WebrpcBadResponseError` instead of a thrown `null` or `{code: 'unknown'}`, and a failed `fetch` is a `WebrpcRequestFailedError`:

```js
// Before
try {
  await api.getUser({ userId: 2 })
} catch (err) {
  if (err.error === 'UserNotFound') console.log(err.msg)
}

// After
import { UserNotFoundError } from './example.gen.mjs'

try {
  await api.getUser({ userId: 2 })
} catch (err) {
  if (err instanceof UserNotFoundError) console.log(err.message)
}
```

`bigint` values are read as `BigInt` instead of strings at any depth, including in lists, maps and nested structs, and `BigInt` arguments are sent as decimal strings instead of throwing `TypeError: Do not know how to serialize a BigInt`. Compare with `10n`, not `'10'`, and convert with `String(value)` where you need a string.

Requests now carry the `Webrpc` header, as the TypeScript client's do. If your server or proxy answers CORS preflights with an allowlist of request headers, add `Webrpc` to it, or generate the client with `-webrpcHeader=false`.

### TypeScript and JavaScript clients: methods named `Fetch`, `Url`, `Hostname`, `Path` or `Constructor`

**Error**

```
typescript generator error: the method Files.Fetch collides with the fetch member of the generated client; rename the method
```

**Fix**

The generated client class has members named `fetch`, `url`, `hostname` and `path`, and a constructor. A method with one of those names, with any first-letter case, used to generate a client that did not compile (TypeScript) or that called the wrong function (JavaScript). `webrpc-gen -client` now reports the collision instead. Rename the method in the schema, for example `Fetch` to `FetchFile`. Server generation is not affected.

### TypeScript and JavaScript clients: `err.status` is the HTTP status when the error body has none

**Error**

No error. `err.status` changes for some failed calls.

**Fix**

When a failed response is a JSON object without a numeric `status`, the error's `status` is now the HTTP status of the response. It used to be the default of the error class, so a proxy's `{"message":"bad gateway"}` with HTTP 502 gave a `WebrpcEndpointError` with `status` 400; it now has `status` 502. A `status` in the body still wins, and webrpc servers always send one, so errors from a webrpc server are unchanged. If your code compares `err.status` with 400 to catch such answers, check `err instanceof WebrpcEndpointError` or `err.code` instead.

### TypeScript and JavaScript clients: an aborted call rejects with the abort, not `WebrpcRequestFailedError`

**Error**

No error. A `catch` that looked for `WebrpcRequestFailedError` no longer sees aborted calls.

**Fix**

A call aborted through its `AbortSignal` now rejects with the abort itself: an `AbortError`, or the reason you passed to `abort(reason)`. It used to reject with `WebrpcRequestFailedError` when the abort came before the response headers, and with the abort only when it came while the body was read.

```ts
// Before
try {
  await api.getUser({ userId: 1 }, undefined, signal)
} catch (err) {
  if (err instanceof WebrpcRequestFailedError && signal.aborted) return
  throw err
}

// After
import { WebrpcError } from './client.gen'

try {
  await api.getUser({ userId: 1 }, undefined, signal)
} catch (err) {
  // Only the abort itself: the reason you aborted with, or an AbortError. Another failure
  // can race a cancel and should still be reported. A WebrpcError is never the abort by
  // its name: the server can send an error named AbortError.
  const aborted =
    (signal.aborted && err === signal.reason) ||
    (!(err instanceof WebrpcError) && (err as Error)?.name === 'AbortError')
  if (aborted) return
  throw err
}
```

A `fetch` that rejects for any other reason is still a `WebrpcRequestFailedError`, also when it happens while the signal is aborted. The other failures did not change: an error the server sent rejects with its `WebrpcError`, and a JSON body the client can't read, or rejects while decoding, with a `WebrpcBadResponseError`.

### TypeScript client: a stream's `onError` always gets a `WebrpcError`

**Error**

No error. `onError` receives other errors than before in three cases.

**Fix**

- A failed `fetch` used to reach `onError` as the raw error, such as a `TypeError`. It is now a `WebrpcRequestFailedError` whose `cause` starts with `fetch():`. `reconnect()` works as before.
- An abort before the response headers used to reach `onError` as the raw `AbortError`. It is now a `WebrpcClientAbortedError`, as for an abort of an open stream, and its `reconnect` throws.
- An abort with a reason, `abort(new Error('stop'))`, on an open stream used to be a `WebrpcStreamLostError`. It is now a `WebrpcClientAbortedError`. An `AbortError` that is not your abort, while the stream's signal is still live, is now a `WebrpcStreamLostError` and can reconnect.

If your `onError` checked `error.name === 'AbortError'` or `error instanceof TypeError`, check `error instanceof WebrpcClientAbortedError` or `WebrpcRequestFailedError` instead.

If your `onError` stops on a `WebrpcRequestFailedError`, as the `webrpc-streaming` example did, it now stops reconnecting when the server is down. Retry the failed fetches: a `WebrpcRequestFailedError` whose `cause` starts with `fetch():`. An error line the server sends with code -1 is a `WebrpcRequestFailedError` too, without that `cause`; handle it like any other error from the server, so that it can't make the handler reconnect forever. Leave the rest of the handler as it is: an error that ends the stream for good, such as `WebrpcClientAbortedError` (your abort) or `WebrpcStreamFinishedError` (the server closed the stream), should still not be retried.

### TypeScript server: REST params follow the Go server

**Error**

No error. Three REST cases now behave as on the Go server.

**Fix**

- An error response to a `HEAD` request has no body. The status and headers are unchanged.
- A `float32` param rounds to `float32` first: `16777217` is read as `16777216`, and `3.4028235e38` is accepted where it returned 400.
- A scalar param takes the first value of a repeated query key, and later values aren't checked: `?limit=4&limit=x` is `limit = 4`, where it returned 400. A list still checks every value.
### TypeScript client: a bad stream line ends the stream

**Error**

No error. A stream that sends a line the client can't use now stops at that line.

**Fix**

A stream line that is not a JSON object now calls `onError` once with a `WebrpcBadResponseError` and ends the stream. `onMessage` only ever gets a message. Call `reconnect()` in `onError` to start again.

Before, the client kept reading after such a line, and what it reported depended on the line:

- A line that is not JSON called `onError`, then `onMessage(undefined)`.
- A line of valid JSON that is not an object, such as `5` or an array, reached `onMessage` as it was, with no `onError`.
- A `null` line called `onError`, then `onMessage(null)`.

A stream that stays silent for 11 seconds still ends with a `WebrpcStreamLostError`. Its `cause` is now `reader.read(): Timeout, no data or heartbeat received`, where it was a `TypeError` about a released reader, and the connection is closed.

### TypeScript client: stream and path param edge cases

**Error**

No error. The TypeScript client now handles these cases as the JavaScript client does.

**Fix**

- A stream body that ends in the middle of a line calls `onError` with a `WebrpcStreamLostError`, and `reconnect()` works. Before, the partial line was dropped and `onClose` ran.
- Once a stream is aborted, also from `onOpen` or `onMessage`, no further message reaches `onMessage` and `onClose` does not run. `onError` gets one `WebrpcClientAbortedError`. Before, the lines already read were still delivered, and `onClose` could run.
- A stream that stays silent ends after 11 seconds. Before, it could take up to 22. The time starts when `onOpen` returns.
- An `onOpen` that throws still rejects `closed` with its error, and the response body is now cancelled.
- A response whose body is already locked calls `onError` with a `WebrpcBadResponseError`. Before, `closed` rejected with a `TypeError`.
- A routed call with a missing or `null` path field rejects with a `WebrpcBadRequestError` before anything is sent. Before, the path was sent with `undefined` or `null` in it.

### Go client: a stream cut off in the middle of a line is lost, not finished

**Error**

No error. `Read()` returns another error for a stream that was cut off.

**Fix**

When a stream's body ends in the middle of a line, `Read()` returns `ErrWebrpcStreamLost`. It returned `ErrWebrpcStreamFinished` and dropped the partial line. Code that treats `ErrWebrpcStreamFinished` as a clean end needs no change; code that reconnects on `ErrWebrpcStreamLost` now also reconnects here.

### TypeScript client: stricter success bodies, headers and fetch failures

**Error**

```
WebrpcBadResponse: bad response
```

with the `cause` `expected a JSON object: response text: null`.

**Fix**

The TypeScript client (`-target=typescript -client`) now has the same guards as the JavaScript client.

A successful response must be a JSON object, unless the method is succinct and has an output. A body such as `null`, `[1]` or `5` used to resolve as it was; it is now a `WebrpcBadResponseError`. A webrpc server never sends such a body, so this error means that something else answered the request, for example a proxy. Fix that answer.

A header you pass can no longer double a header the client sets. The client sets `Webrpc`, and `Content-Type` on a request with a JSON body. Your entry with one of those names, in any letter case, used to be sent alongside the client's, and `fetch` joined the two into one value such as `custom, webrpc@v0.58.1;...`. It is now dropped. To send your own `Webrpc` value, generate the client with `-webrpcHeader=false`.

A `fetch` that throws synchronously no longer makes the method throw. A unary method rejects with `WebrpcRequestFailedError`, as for any other failed request, so a `try` around the call without `await` no longer catches it. A stream method reports the error to `onError` instead of throwing:

```ts
// Before: caught a fetch that threw synchronously
try {
  const stream = api.watch(req, { onMessage, onError })
} catch (err) {
  report(err)
}

// After: every failed request reaches onError
const stream = api.watch(req, { onMessage, onError: (err) => report(err) })
```

## v0.58.0

### TypeScript method interfaces and schema types must have distinct names

`typescript generator error: the generated request interface for Items.Get collides with schema struct GetRequest` now stops generation. Rename the schema type and its references if its name matches a generated `<Method>Request` or `<Method>Response` (`Args` or `Return` with `-compat`). Previously, TypeScript silently merged identically named interfaces. Succinct methods use their declared types directly.

### TypeScript server: streaming methods take a `WebrpcStreamWriter`

**Error**

```
error TS2322: Type '(_ctx: null, req: WatchRequest) => Promise<WatchResponse>' is not assignable to type '(ctx: null, req: WatchRequest, stream: WebrpcStreamWriter<WatchResponse>) => Promise<void>'.
  Type 'Promise<WatchResponse>' is not assignable to type 'Promise<void>'.
```

**Fix**

Previously, the TypeScript server generated a unary signature for `=> stream (...)` methods, which no stream client could read. Update streaming method implementations to write messages through the third `stream` argument and return `Promise<void>`:

```ts
// Before: one JSON response, which no stream client could read.
async watch(ctx, req) { return { key: req.key, seq: 1 } }

// After
async watch(ctx, req, stream) { await stream.write({ key: req.key, seq: 1 }) }
```

In addition, a schema with a stream output (or a succinct stream output struct field) whose wire name is `webrpcError` no longer generates for TypeScript: `webrpcError` is reserved for stream error frames, and the client previously read every message carrying it as an error. Rename the output or its `+ json` meta.

### JavaScript: stream methods fail generation

**Error**

```
javascript generator error: stream methods are not supported (Example.Watch); use the typescript target
```

```
javascript generator error: stream input methods are not supported (Example.Send)
```

**Fix**

Previously, the JavaScript target generated stream methods as unary calls in both the client and the server, so no stream client or server could use them. Now `-client` and `-server` fail on them; generating the types alone still works. Generate a client or server for output streams (`=> stream (...)`) with the `typescript` target. For any stream method, you can use `-service` to generate only services without streams.

### Python, Rust, Kotlin, Swift and C#: acronyms in generated names

**Error**

```
AttributeError: 'ExampleClient' object has no attribute 'get_https_tatus_v2'
```

```
error[E0407]: method `get_https_tatus_v2` is not a member of trait `Example`
```

```
e: Unresolved reference: httpsTatus
```

`Example` stands for your service. Other errors are possible, depending on which names your code uses.

**Why**

The `snakeCase`, `camelCase`, `pascalCase` and `kebabCase` template functions split a run of capitals after its last letter. A run of capitals is now one word, except its last letter when a lowercase letter follows. A lone `s` that ends the word after a run of capitals is a plural and stays with the run.

| Schema name | Before | Now |
| --- | --- | --- |
| `HTTPStatusV2` | `https_tatus_v2`, `httpsTatusV2`, `HttpsTatusV2` | `http_status_v2`, `httpStatusV2`, `HttpStatusV2` |
| `APIKey` | `apik_ey`, `apikEy`, `ApikEy` | `api_key`, `apiKey`, `ApiKey` |
| `URLs` | `url_s`, `urlS`, `UrlS` | `urls`, `urls`, `Urls` |
| `userIDs` | `user_id_s`, `userIdS`, `UserIdS` | `user_ids`, `userIds`, `UserIds` |

Only names with a run of capitals before a lowercase letter change. `userID`, `ID` and `V2` don't.

**Fix**

If generation reports a collision, first rename one of the schema declarations. For example, Python and Rust now generate `http_status` for both `HTTPStatus` and `http_status`, and Kotlin generates the property `httpStatus` for both. To keep the existing JSON wire key when renaming a field, set its `json` metadata:

```ridl
struct Result
  - responseStatus: uint32
    + json = HTTPStatus
  - http_status: uint32
```

Regenerate, then rename what your code uses:

- Python: field attributes, method names and argument names, such as `get_https_tatus_v2(httpc_ode=...)` to `get_http_status_v2(http_code=...)`.
- Rust: struct fields, service trait and client method names, argument names, and `WebrpcError` constants, such as `INVALID_HTTPR_EQUEST` to `INVALID_HTTP_REQUEST`. Enum variants, such as `Kind::HttpsTatus` to `Kind::HttpStatus`.
- Kotlin: properties of data classes and of method `Request` and `Response` classes, such as `httpsTatus` to `httpStatus`. Error enum constants, such as `INVALID_HTTPR_EQUEST` to `INVALID_HTTP_REQUEST`. The API and client class prefix that comes from the schema name, such as `HttpgAtewayExampleClient` to `HttpGatewayExampleClient`.
- Swift: properties, enum cases, `WebRPCErrorKind` cases and client method names, such as `usdtbAlance` to `usdtBalance`, and the API and client type prefix that comes from the schema name. The Swift target already handled common initialisms such as `HTTP`, `URL`, `API` and `ID`, so only names with other acronyms change.
- C#: the default namespace, which comes from the schema name, such as `HttpgAteway` to `HttpGateway`. Nothing changes if you pass `-namespace`. Pass `-namespace=HttpgAteway` to keep the old one.
- External generators that use these four functions change the same way.

For an unchanged schema, JSON keys, RPC paths, REST routes, and error names and codes stay the same.

## v0.57.0

### Service names must start with an ASCII A-Z letter

**Error**

```
schema error: service name must start with upper case: 'users'
```

**Fix**

Rename the service, for example `service users` to `service Users`.

The default RPC path uses the service name, so the rename moves `/rpc/users/getUser` to `/rpc/Users/getUser`. If every service and method in the schema already starts with a lowercase letter in its URL, add `pathcase = camelCase` to the schema header to preserve those paths:

```ridl
basepath = /rpc
pathcase = camelCase

service Users
  - GetUser(GetUserRequest) => (GetUserResponse)
```

`pathcase = camelCase` lowers the first ASCII letter of every service and method name in default RPC paths, so `Users.GetUser` and `Users.getUser` are both served at `/rpc/users/getUser`. For mixed paths that do not match `camelCase` (such as `/rpc/users/GetUser` or `/rpc/Admin/ping`), keep `literal`. Where every target you generate supports REST routes (Go, TypeScript, Rust, Python, and C# clients), add an explicit `+ POST` route at each old path instead. Write the route without the basepath, which is prepended: with `basepath = /rpc`, `+ POST /users/GetUser` serves `/rpc/users/GetUser`. Stream and file methods cannot have routes: for those, or for other targets, rewrite the old URL to the new one on your server or proxy, or move clients to the new path. REST routes and generated names do not change. The values are `literal` (default), `camelCase` and `PascalCase`.

### Python: the generated API is redesigned

**Error**

```
TypeError: ExampleClient.__init__() got an unexpected keyword argument 'client'
```

`ExampleClient` stands for your generated client. Other errors are possible, depending on which parts of the old API your code used.

**Fix**

Regenerate, then update your code:

- Python 3.13 or newer is required. The generated module uses only the standard library.
- The client no longer uses httpx. `ExampleClient(base_url, client=httpx.Client())` becomes `ExampleClient(base_url)`, which uses `UrllibTransport`, or `ExampleClient(base_url, transport)` with your own transport ([examples](_examples/python-frameworks/transports.py)).
- `ExampleServer(service)` is no longer a WSGI app. Serve `wsgi_app(ExampleServer(service))`, or `asgi_app(...)` for ASGI.
- Service methods take a `RequestContext` first: `def get_user(self, ctx, user_id)`.
- Fields and arguments are `snake_case` (`user.user_id` for `userId`), and dataclasses take keyword arguments only.
- In the JSON body, inline arguments and outputs with `json` metadata use their `json` name, as the Go generator does, where v0.56.0 used their schema name; REST path and query params keep the argument's name. A `json = -` argument is never in the JSON body but is still sent as a path or query param when its route has one, and a `json = -` output is never sent. Struct fields and everything else keep their wire names.
- `WebRPCError` is now `WebrpcError`. An error's first argument is its cause, as in `UserNotFound("no user 7")`, and its message is fixed.
- Enums are `StrEnum`s.
- A naive `datetime` is refused on output, where v0.56.0 sent it as UTC. Use timezone-aware values, such as `datetime.now(UTC)`.
- `[]uint8` is `bytes`, sent as a base64 string, as Go sends it. v0.56.0 sent a list of integers. Old and new peers can't decode each other's `[]uint8` values, so upgrade both sides together.
- A method with REST routes is served and called only on its routes, where v0.56.0 used the default RPC path, `POST <basepath><Service>/<Method>`, for every method. If none of the method's routes is the old POST path, the old path is no longer the method's RPC endpoint: it gets a 404, a 405 when a route uses the same path with another verb, or whichever route matches it, such as `POST /Items/{id}`, which may bind `GetItem` as a path parameter of this or another method. An upgraded client also fails against a v0.56.0 server: upgrade clients and servers together. A route at the old path, such as `+ POST /Items/GetItem` for `/rpc/Items/GetItem` with `basepath = /rpc`, keeps an old client working only if the method's JSON keys did not change (see the `json` metadata bullet above).

See [gen/python/README.md](gen/python/README.md) for the full API.

## v0.52.0

### Go server: `MethodNameCtxKey` and `ServiceNameCtxKey` removed

**Error**

```
undefined: proto.MethodNameCtxKey
undefined: proto.ServiceNameCtxKey
```

`proto` stands for your generated package.

**Why**

The generated server no longer stores the service and method name in the request context. `MethodCtx(ctx)` resolves them from the request. This saves three allocations per request.

**Reading the name**

Before:

```go
method, _ := ctx.Value(proto.MethodNameCtxKey).(string)
service, _ := ctx.Value(proto.ServiceNameCtxKey).(string)
```

After:

```go
if m, ok := proto.MethodCtx(ctx); ok {
	method, service := m.Name(), m.Service()
}
```

**Tests that injected a name**

Inject the request instead. `MethodCtx` resolves the method from its path.

Before:

```go
ctx = context.WithValue(ctx, proto.MethodNameCtxKey, "Ping")
```

After:

```go
r := httptest.NewRequest("POST", "/rpc/Example/Ping", nil)
ctx = context.WithValue(ctx, proto.HTTPRequestCtxKey, r)
```

Use the path the method is served on, which depends on the schema's basepath. `proto.WebrpcMethods()` lists every path as a map key.

**Also changed**

- `MethodNameFromContext` and `ServiceNameFromContext` still work. They are deprecated in favor of `MethodCtx`.
- On a path that is not a known method, both return `""`. Before, `ServiceNameFromContext` returned the service name.
- `MethodCtx(r.Context())` and the two name helpers now also resolve the method inside `OnRequest` and `OnError` hooks of plain RPC methods. Before, only the handler `ctx` carried the method name.
