webrpc Javascript (ES6) generator
=================================

> NOTE: the javascript generator is almost identical to the typescript one,
> just without the types.. we could have even omitted this generator
> and just relied on `tsc` to compile to es5/es6 JS versions, but
> for ease of use for devs that don't use TS, we offer this generator.

This generator, from a webrpc schema/design file will code-generate:

1. Client -- an isomorphic/universal Javascript client to speak to a webrpc server using the
provided schema. This client is compatible with any webrpc server language (ie. Go, nodejs, etc.).
As the client is isomorphic, means you can use this within a Web browser or use the client in a 
server like nodejs -- both without needing any dependencies. It behaves like the TypeScript
client, without the types. See [Client](#client).

2. Server -- a web-standard server handler with no dependencies: `serve<Service>Rpc` takes a
`Request` and returns a `Response`, so it runs on `node:http`, express, Bun or Deno. See
[Server](#server) and [_examples/node-js](../../_examples/node-js).

## Usage

```
webrpc-gen -schema=example.ridl -target=javascript -server -client -out=./example.gen.ts
```

or 

```
webrpc-gen -schema=example.ridl -target=github.com/webrpc/gen-javascript@v0.7.0 -server -client -out=./example.gen.js
```

or

```
webrpc-gen -schema=example.ridl -target=./local-templates-on-disk -server -client -out=./example.gen.js
```

### Set custom template variables
Change any of the following values by passing `-option="Value"` CLI flag to `webrpc-gen`.

| webrpc-gen -option   | Description                | Default value              |
|----------------------|----------------------------|----------------------------|
| `-client`            | generate client code       | unset (`false`)            |
| `-server`            | generate server code       | unset (`false`)            |
| `-exports=false`     | disable "exports" in code  | enabled (`true`)           |
| `-webrpcHeader=false` | don't send the `Webrpc` header with client requests | enabled (`true`) |

Example:
```
webrpc-gen -schema=example.ridl -target=javascript -server -client -exports=false -out=./example.gen.js
```

## Client

For each service, `-client` generates a class with one method per schema method, in camelCase.
A method takes the request arguments, optional extra headers and an optional `AbortSignal`, and
resolves to the response fields as a plain object:

```js
import { Example, UserNotFoundError, WebrpcError } from './example.gen.mjs'

const api = new Example('http://localhost:4242', fetch)

try {
  const { user } = await api.getUser({ userId: 1 }, { Authorization: 'Bearer ...' }, AbortSignal.timeout(5000))
  console.log(user.username)
} catch (err) {
  if (err instanceof UserNotFoundError) {
    // err.name, err.code, err.message, err.status and err.cause come from the server's error JSON.
  }
}
```

* Structs are plain objects, documented with a JSDoc `@typedef` each, as are aliases. A byte
  list (`[]byte`) travels as a base64 string and is typed `string | number[]`. `bigint` values are sent
  as decimal strings and read back as `BigInt` at any depth: in lists, maps, aliases and nested
  structs. A response `bigint` that is not a decimal string, such as a JSON number that has
  already lost precision, is a `WebrpcBadResponseError`. A response struct holds only its
  declared fields, as in Go: undeclared keys are dropped at any depth, while map keys and `any`
  values are kept.
* Errors are instances of the generated error classes, all extending `WebrpcError` (and
  `Error`). An error object's numeric `code` maps to its class, such as
  `UserNotFoundError` for a schema error or `WebrpcBadRequestError` for a webrpc error; an
  object without a numeric `code` is a `WebrpcEndpointError` (code 0), and a code that no error
  declares is the base `WebrpcError`. An error body that is not a webrpc error object, a
  success body that is not a JSON object, and a body that fails to read (`cause` starts with
  `res.text():`) are a `WebrpcBadResponseError`; a `fetch` that throws or rejects, also
  synchronously, is a `WebrpcRequestFailedError`. An aborted call rejects with the abort itself:
  an `AbortError`, or the reason you passed to `abort(reason)`. The `cause` of a
  `WebrpcBadResponseError` quotes at most 200 characters of the response text, and then the
  text's length, as in `… (1834 chars)`.
* Requests carry the `Webrpc` header, which names the generator and schema versions; turn it off
  with `-webrpcHeader=false`. A header of yours with the name of one the client sets
  (`Webrpc`, or `Content-Type` on JSON requests), in any letter case, is dropped.
  `VersionFromHeader(response.headers)` reads a server's header.
* Each helper of the client carries JSDoc types, so editors and `tsc` with `allowJs` see the
  request and response types; see [TanStack Query](#tanstack-query-queryoptions-and-mutationoptions).
  The generated client and server type-check under `checkJs` (without `strict`).
  A struct or alias named like a class of the client (a service, `WebrpcError` or an error
  class) is a duplicate identifier under `checkJs`, though the code runs; rename it to type-check.

### TanStack Query: `queryOptions` and `mutationOptions`

The client has ready-made options objects for [TanStack Query](https://tanstack.com/query) v5,
with no imports: they are plain objects, so they work with React, Vue, Solid, Svelte and Angular
Query, and with `QueryClient` methods.

```js
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Example } from './example.gen.mjs'

const client = new Example('http://localhost:4242', fetch)

function UserProfile({ userId }) {
  const queryClient = useQueryClient()
  const { data } = useQuery(client.queryOptions.getUser({ userId }))

  const rename = useMutation({
    ...client.mutationOptions.updateUser(),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: client.queryKey.getUser({ userId }) }),
  })

  return <button onClick={() => rename.mutate({ userId, name: 'alice' })}>{data?.user.name}</button>
}
```

* `client.queryOptions.<method>(req, headers?)` returns `{ queryKey, queryFn }`. The `queryFn`
  passes TanStack's `AbortSignal` to the request, so cancelled queries abort it. The key and the
  request share one copy of `req`, taken when you call it, so changing `req` later affects neither.
  The key's copy is `req` encoded as JSON and parsed again, as it is sent, so a `toJSON`
  method applies and it matches `queryKey.<method>(req)`. The request gets that copy decoded
  with the method's request type, so its `bigint` values are `BigInt` again and it sends what
  a direct call sends.
* `client.mutationOptions.<method>(headers?)` returns `{ mutationKey, mutationFn }`; call
  `mutate(req)`.
* Spread either object to add options:
  `useQuery({ ...client.queryOptions.getUser({ userId }), enabled: userId > 0, select: (d) => d.user })`.
* `client.queryKey.<method>(req)` is the query's key, `[ServiceName, methodName, req]`; mutation
  keys are `[ServiceName, methodName]`. Invalidate one query by its key, every query of a method
  with `client.queryKey.<method>()`, or a whole service with `{ queryKey: ['Example'] }`.
* Headers are not part of the key, so two accounts or tenants that send different headers share
  a cache entry. Use one `QueryClient` per account, or prefix the key with a scope that is not a
  secret, such as an account ID: `{ ...options, queryKey: [accountId, ...options.queryKey] }`.
  Never put a token in a key.
* In a schema with `bigint` fields, the key holds a copy of the request with each `BigInt` as a
  decimal string, because TanStack Query hashes keys with `JSON.stringify`. The request that is
  sent keeps its `BigInt` values.
* The client's errors are the generated error classes, such as `UserNotFoundError`, all extending
  `WebrpcError`. An abort or your own code can throw something else, so check
  `error instanceof WebrpcError` before you read `error.code` or `error.status`.
* A method with a `file` input or output has `mutationOptions` only: an upload is not a query,
  and a downloaded file's body can be read once, so a cached one would fail on its second read.
  A method with a `file` input also has only the `client.queryKey.<method>()` form, since a file
  can't be part of a key. To cache a download, read it in your own `queryFn`:

  ```js
  useQuery({
    queryKey: client.queryKey.downloadAvatar({ userId }),
    queryFn: ({ signal }) => client.downloadAvatar({ userId }, undefined, signal).then((file) => file.blob()),
  })
  ```
* A method can't be named `QueryKey`, nor `QueryOptions` or `MutationOptions` in a service that
  gets that helper: it would replace the helper on the client, so `webrpc-gen` reports an error.
  The same holds for the client class's own members: `Fetch`, `Url`, `Hostname`, `Path` and
  `Constructor`. Rename the method.

## Server

For each service, `-server` generates `serve<Service>Rpc(service, ctx, request)`. It takes a
web-standard `Request` and resolves to a `Response`, or to `null` when the request path is not
one of the service's methods, so you can try your other routes. `ctx` is passed through to your
handlers unchanged.

`service` has one async method per schema method, in camelCase, taking `ctx` and the request
arguments and returning the response fields:

```js
import { serveExampleRpc, UserNotFoundError, withStatus } from './example.gen.mjs'

const service = {
  async getUser(ctx, { userId }) {
    const user = await db.user(userId)
    if (!user) throw new UserNotFoundError({ cause: `no user ${userId}` })
    return { user }
  },
  async createUser(ctx, { name }) {
    return withStatus(201, { user: await db.createUser(name) })
  },
}

// Bun and Deno serve Request/Response directly.
Bun.serve({ fetch: async (request) => (await serveExampleRpc(service, {}, request)) ?? new Response(null, { status: 404 }) })
```

On `node:http` or express, convert the request and the response; see
[_examples/node-js/server.mjs](../../_examples/node-js/server.mjs) and the JavaScript server
entry in [MIGRATING.md](../../MIGRATING.md). On express, mount the handler before any body
parser, as it reads the request body itself.

The handler matches the TypeScript server:

* It accepts only `POST` (other methods get 405 with `Allow: POST`). A request with a body must
  declare `Content-Type: application/json`, checked before the body is read (a CSRF guard). Only
  an empty body may omit it: no body at all, `Content-Length: 0`, or a body of unknown length
  that ends before its first byte (read only that far). It is read as `{}`; so is an empty or
  `null` JSON body. A body that is not a JSON object is a 400.
* Bodies are read up to a cap, also without `Content-Length`: `options.maxBodySize` for JSON
  (default 100 KiB) and `options.maxUploadSize` for upload methods (default 32 MiB), passed as
  `serveExampleRpc(service, ctx, request, { maxBodySize: 1 << 20 })`. A larger body is a 413.
  When `request.signal` aborts while the body is read (the client went away), the read stops
  and the call settles with a `WebrpcClientAborted` error (499), even if the host never ends
  the body stream.
* It validates every argument against its schema type, including nested structs, lists, map
  values, enums and aliases, and reads `bigint` values as `BigInt` at any depth. A byte list sent
  as a string must be base64 as Go's standard encoding reads it: padded, with CR and LF ignored.
  Explicit `null` for an optional argument or field is read as absent. The method gets only
  declared arguments and fields, as in Go: undeclared keys are dropped at any depth, while map
  keys and `any` values are kept.
* Errors are written as the webrpc error JSON, `{"error", "code", "msg", "cause", "status"}`.
  Throw the generated error classes for schema errors; any other exception is a
  `WebrpcEndpoint` error whose `cause` is its message.
* `withStatus(status, result)` sets a custom HTTP status on a successful response, also for
  downloads; 204, 205 and 304 responses have no body.

## Streams

The server serves output streams (`=> stream (...)`) as the TypeScript server does. A stream
method takes a third argument, the stream writer, and the response is NDJSON, one JSON object per
line:

```js
const service = {
  async watch(ctx, { key }, stream) {
    for await (const event of events(key, { signal: stream.signal })) {
      await stream.write({ event })
    }
  },
}
```

* `await stream.write(message)` resolves once the response body has taken the line, so a slow
  client slows the method down. Await each write: a write made while another is waiting rejects.
  After the method has settled or the client has gone away, `write` rejects with
  `WebrpcStreamFinishedError`. A message that doesn't encode to a JSON object (a `toJSON()` that
  returns `undefined`, say) is not written: the write rejects with `TypeError`; if the method
  catches the rejection it may continue, otherwise the stream ends with an error line.
* `stream.signal` aborts when the client goes away, and when the method settles.
* The first line is an empty ping, so the client sees the stream open. While the method waits,
  more pings follow every `options.streamKeepAliveInterval` milliseconds (default
  `DefaultStreamKeepAliveInterval`, 10 s; a negative value disables them).
* A method that throws ends the stream with a `{"webrpcError": {...}}` line, in the error JSON.

On the client, a stream method takes the request and `{ onMessage, onError, onOpen, onClose,
headers, signal }`, and returns `{ abort, closed }`, as the TypeScript client does:

```js
const { abort, closed } = api.watch({ key: 'pets' }, {
  onMessage: ({ event }) => console.log(event),
  onError: (error, reconnect) => {
    if (!(error instanceof WebrpcClientAbortedError)) setTimeout(reconnect, 1000)
  },
})
```

`onError(error, reconnect)` always gets a `WebrpcError`:

* `WebrpcClientAbortedError` when you aborted the stream, with `abort()` or your `signal`. Its
  `reconnect` throws. An abort from `onOpen` or `onMessage` stops delivery at once: no later
  message reaches `onMessage`, and `onClose` is not called.
* `WebrpcRequestFailedError` when `fetch` failed, `WebrpcStreamLostError` when an open stream
  broke, ended in the middle of a line, or stayed silent for 11 s (the server's 10 s
  keep-alive and a second),
  `WebrpcBadResponseError` for a line that isn't a JSON object or a response body that
  something else is already reading, or the error the server sent.
  Each ends the stream; call `reconnect()` to send the request again.

`closed` resolves when the stream has ended, and rejects when one of your callbacks throws. A
message's `bigint` fields are `BigInt` values, as in a unary result. Stream methods have no
TanStack Query helpers. Stream inputs (`- stream Method(...)`) are not supported.

## REST routes

The server serves REST routes (`+ VERB /path` under a method) as the TypeScript and Go servers
do. A routed method answers on its routes alone, not on its RPC path.

* Path params (`/items/{id}`) and query params are parsed by their schema types, like the Go
  server: `bool` takes `1`, `t`, `true`, `0`, `f`, `false` and their case variants;
  integers must fit their size (64-bit ones the safe integer range), floats must be finite
  (a `float32` rounds to `float32` first), `timestamp` must be RFC 3339, and `bigint` is read
  as `BigInt`. An invalid or missing required param is a 400. A repeated query key gives a list
  every value, and a scalar its first value; later values aren't checked.
* A param's key is its field's JSON name: its `+ json` value, or else the field name, as on
  the Go server. A hidden field, with `+ json = -` or `+ go.tag.json = -`, is never a path
  or query param: the client doesn't put it in the URL, and a request can't set it. The
  client's query holds the route's params alone.
* Request data is the JSON body, then the path params, then the query params; a later source
  wins. Body checks and caps are those of an RPC request. A route whose fields all come from the
  path or query still has its body parsed, but none of its keys reach the method, as in Go.
* A static segment beats a param (`/items/search` over `/items/{id}`). `HEAD` is served by
  every `GET` route, without the body; an error answers `HEAD` without its body too. A path
  that matches only routes of other methods is a 405, with an `Allow` header listing them.
* A route's declared success status is the response status, unless the method returns
  `withStatus(status, result)`.

The client calls a routed method on its route, as the TypeScript client does: path fields fill
the route's template, URL-encoded, and the other fields go to the query string (a list as
repeated keys), or to the JSON body for a verb with a body. A path field that is missing or
null, or whose value is empty, `.` or `..`, rejects with `WebrpcBadRequestError` before the
request is sent: there is no segment to send, or URL parsers would drop it. A
field goes in the path, the query or the body by its JSON name. The method's call signature
and result are those of an RPC method.

## File uploads and downloads

The generated client supports the webrpc `file` core type, mirroring the
TypeScript client's behavior (without the types):

* Upload methods (methods with `file` / `[]file` inputs) send a
  `multipart/form-data` request built with `FormData`: a leading `json` part
  carrying the JSON-encoded arguments (file fields serialized as `null`),
  followed by one part per file (`[]file` is sent as repeated parts). Pass
  `Blob` or `File` values as the file arguments.
* Download methods (methods returning a single `file`) resolve to a plain
  `{ name, contentType, size, body, blob() }` object reconstructed from the
  raw HTTP response: `name`/`contentType`/`size` come from the response
  headers, `body` is the raw `ReadableStream`, and `blob()` buffers the whole
  body into a `Blob`. Errors are thrown as error classes, as for other methods.

The generated server reads upload methods from the same `multipart/form-data`
request: file arguments arrive as `File` (or `File[]`) values next to the
JSON arguments. A download method returns a `Blob` or `File`, which is sent
as the raw response body; a `File`'s name sets the `Content-Disposition`
filename.

**Note:** Generated code requires ES2022+ runtime environment, as for the TypeScript target.

## LICENSE

[MIT LICENSE](./LICENSE)
