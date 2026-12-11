# webrpc-gen Typescript templates

This repo contains the templates used by the `webrpc-gen` cli to code-generate
webrpc Typescript server and client code.

This generator, from a webrpc schema/design file will code-generate:

1. Client -- an isomorphic/universal Typescript client to speak to a webrpc server using the
   provided schema. This client is compatible with any webrpc server language (ie. Go, nodejs, etc.).
   As the client is isomorphic, means you can use this within a Web browser or use the client in a
   server like nodejs -- both without needing any dependencies. I suggest to read the generated TS
   output of the generated code, and you shall see, its nothing fancy, just the sort of thing you'd
   write by hand.

2. Server -- a nodejs Typescript server handler. See examples.

## Features

### TanStack Query: `queryOptions` and `mutationOptions`

The generated client has ready-made options objects for [TanStack Query](https://tanstack.com/query)
v5, with no imports: they are plain objects, so they work with React, Vue, Solid, Svelte and
Angular Query, and with `QueryClient` methods.

```typescript
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Example } from './client.gen'

const client = new Example('http://localhost:3000', fetch)

function UserProfile({ userId }: { userId: number }) {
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
* In a schema with `bigint` or `any` fields, the key holds a copy of the request with each `BigInt` as a
  decimal string, because TanStack Query hashes keys with `JSON.stringify`. The request that is
  sent encodes native `BigInt` values as decimal strings. On receipt, declared `bigint` values
  become native `bigint` again, including in maps, lists and stream messages. An `any` value
  keeps its JSON representation.
* The client's errors are the generated error classes, such as `UserNotFoundError`. They all
  extend `WebrpcError`. TanStack Query types `error` as `Error`, because an abort or your own
  code can throw something else, so narrow it before you read the webrpc fields:

  ```typescript
  import { WebrpcError } from './client.gen'

  const { error } = useQuery(client.queryOptions.getUser({ userId }))
  if (error instanceof WebrpcError) console.log(error.code, error.status)
  ```
* The plain objects don't tag the key with the data type, so `queryClient.getQueryData(key)` needs
  a type argument. To get it inferred, wrap them in TanStack's `queryOptions()`:
  `queryOptions(client.queryOptions.getUser(req))`.
* Stream methods have no options objects. A method with a `file` input or output has
  `mutationOptions` only: an upload is not a query, and a downloaded `WebrpcFile` can be read
  once, so a cached one would fail on its second read. A method with a `file` input also has
  only the `client.queryKey.<method>()` form, since a file can't be part of a key. To cache a
  download, read it in your own `queryFn`:

  ```typescript
  useQuery({
    queryKey: client.queryKey.downloadAvatar({ userId }),
    queryFn: ({ signal }) => client.downloadAvatar({ userId }, undefined, signal).then((file) => file.blob()),
  })
  ```
* A method can't be named `QueryKey`, nor `QueryOptions` or `MutationOptions` in a service that
  gets that helper: it would replace the helper on the client, so `webrpc-gen` reports an error.
  The same holds for the client class's own members: `Fetch`, `Url`, `Hostname`, `Path` and
  `Constructor`. Rename the method.

See [_examples/tanstack-query](../../_examples/tanstack-query) for a React app.

### Aborting a call

Every unary method takes an optional `AbortSignal` as its last argument. An aborted call rejects
with the abort itself: an `AbortError`, or the reason you passed to `abort(reason)`. It is not a
`WebrpcError`. A `fetch` that rejects for any other reason is a `WebrpcRequestFailedError`. The
other failures are as without a signal: an error the server sent rejects with its `WebrpcError`,
and a JSON body the client can't read, or rejects while decoding, with a `WebrpcBadResponseError`.
Its `cause` quotes at most 200 characters of the response text, and then the text's length, as in
`… (1834 chars)`.

### Enum style: `enum` vs `union`

TypeScript best practices are moving away from `enum` declarations — they emit runtime
code that can't be erased, which is incompatible with the `erasableSyntaxOnly` tsconfig
option and tooling that expects type-only syntax to disappear at build time.

The `-enumStyle` option lets you choose how schema enums are code-generated:

| `-enumStyle` value | Output |
| ------------------ | ------ |
| `enum` (default) | Traditional TypeScript `export enum` |
| `union` | `as const` object + union type (erasable, no runtime `enum`) |

Given this schema:

```ridl
enum Kind: uint32
  - USER
  - ADMIN

enum Intent: string
  - openSession
  - closeSession
```

`-enumStyle=enum` (default) generates:

```typescript
export enum Kind {
  USER = 'USER',
  ADMIN = 'ADMIN'
}

export enum Intent {
  openSession = 'openSession',
  closeSession = 'closeSession'
}
```

`-enumStyle=union` generates:

```typescript
export const Kind = {
  USER: 'USER',
  ADMIN: 'ADMIN',
} as const
export type Kind = (typeof Kind)[keyof typeof Kind]

export const Intent = {
  openSession: 'openSession',
  closeSession: 'closeSession',
} as const
export type Intent = (typeof Intent)[keyof typeof Intent]
```

The `union` style produces a value (the `const` object) and a type that share the same
name, so it's *mostly* a drop-in replacement anywhere the enum was used — function
parameters, interface fields, and client/server code all reference the type by the same
identifier. You still get autocompletion and access to members via `Kind.USER`, and
nothing is left behind at runtime beyond a plain object.

There are two behavioral differences from a real `enum` to be aware of:

- **No reverse mapping for numeric enums.** A numeric TypeScript `enum` lets you look up a
  member name by its value (`WebrpcErrorCodes[1000]` → `'Unauthorized'`). A `const` object
  has no reverse entries, so `WebrpcErrorCodes[1000]` is `undefined`. Consumer code that maps
  an error code back to its name this way must be updated. (Schema enums are unaffected — they
  are generated with string values regardless of their backing type.)
- **Members can't be used directly as types.** With an `enum` you can write `type T = Kind.USER`.
  In the `union` style `Kind.USER` is a value, so use `type T = typeof Kind.USER` instead.

Passing any value other than `enum` or `union` (e.g. `-enumStyle=foo`) prints an error and exits.

## REST routes

Declare a route under a method in RIDL with a `+ VERB /path` line:

```ridl
basepath = /v1

service Users
  - GetUser(GetUserRequest) => (GetUserResponse)
      + GET /users/{id}
```

The full route is `{basepath}{route.path}`, here `GET /v1/users/{id}`. Route paths are absolute.

- Declaring any route replaces the method's default RPC path. The old `/v1/Users/GetUser` path returns 404.
- To keep the RPC path, list it explicitly: `+ POST /Users/GetUser`. It then works as a normal REST route.
- The schema's `pathcase` changes default RPC paths only. Routes are served as written.
- A method can declare several routes, each with its own verb and path params.
- The first route is canonical. The generated client always calls it.
- Later routes are server-only aliases. The server binds each by its own verb.
- Example: `+ GET /items/find` and `+ QUERY /items/find` share one implementation. `GET` reads query params, `QUERY` reads the JSON body.
- A duplicate verb and path is a generation error.
- An alias that overlaps an unrouted method's RPC path is a generation error.
- Routes may not overlap across services.
- With `GET /a/{id}` and `QUERY /a/find`, `GET /a/find` binds `id=find`.
- `{id}` binds to the required scalar field `id` on `GetUserRequest`.
- `GET` and `DELETE`: every other field is a query param.
- Lists repeat the key: `?ids=1&ids=2`. A scalar takes the first value of a repeated key, as in Go; later values aren't checked.
- A param's key is its field's JSON name: its `+ json` value, or else the field name. The path, the query and the JSON body all use it, as on the Go server.
- A hidden field, with `+ json = -` or `+ go.tag.json = -`, is never a path or query param: the client doesn't put it in the URL, and a request can't set it. The client's query holds the route's params alone.
- `POST`, `PUT`, `PATCH` and `QUERY`: other fields come from the JSON body.
- Precedence: body, then path, then query. A path param wins over a same-named body field.
- A required list missing from the query binds to `[]`.
- An optional list missing from the query stays `undefined`.
- Body verbs require `Content-Type: application/json` unless the body is empty: no body, `Content-Length: 0`, or a body of unknown length that ends before its first byte.
- Other content types get 400. This blocks cross-site `text/plain` posts, which skip CORS preflight.
- A body of `null` is read as `{}`, as in Go. Other non-object bodies return 400.
- `HEAD` is served by `GET` routes, without a body. An error answers `HEAD` without its body too.
- A 405 response sets `Allow`, and it lists `HEAD` next to `GET`.
- A bad path param returns 400, e.g. `invalid path param 'id'`.
- Timestamp params must be RFC 3339 with an uppercase `T` and `Z`, as in Go. `2026-02-30T...` returns 400.
- Float params must be finite decimals. `0x10`, `NaN` and `Inf` return 400. A `float32` rounds to `float32` first, as in Go: `16777217` is read as `16777216`, and a value that rounds past its max returns 400.
- A missing required query param returns 400, e.g. `missing query param 'limit'`.
- Integer params are range-checked per type. `int8` value `300` returns 400.
- 64-bit integer params must be safe integers (`Number.isSafeInteger`). Larger values return 400.
- `bigint` params are an optional `-` and decimal digits, of any size. `0x1f`, `1e3`, `+5`, `1_000` and whitespace return 400.
- The JavaScript, Kotlin, Dart, Swift and OpenAPI targets exit with an error on routed methods.

## Undeclared keys

A decoded struct holds only its declared fields, as in Go: the server drops undeclared keys from the arguments, REST body fields included, and the client drops them from responses and stream messages, at any depth. Map keys and `any` values are kept. Decoding never writes to its input.

Each client method decodes against its own outputs, so a method with no outputs resolves with `{}`. Same-named methods of two services share one merged `<Method>Request` and `<Method>Response` interface, so the client and server methods of such a name are typed with their own arguments and outputs, written out, and `JsonDecode(data, '<Method>Response')` decodes against the merged interface.

## Server request limits

The generated server reads at most 100 KiB of JSON or 32 MiB of multipart data per request, including requests without a `Content-Length`. An oversized body gets HTTP 413 with a `WebrpcBadRequest` error. When `request.signal` aborts while the body is read (the client went away), the read stops and the call settles with a `WebrpcClientAborted` error (499), even if the host never ends the body stream. To change a limit, pass a byte count as the fourth argument to the handler:

```ts
await servePetStoreRpc(service, ctx, request, { maxBodySize: 256 * 1024, maxUploadSize: 8 * 1024 * 1024 })
```

For multipart uploads, send at most one text part named `json`. A single file field accepts one file part, and a list accepts multiple file parts with the same name.

## Streaming

A method with `=> stream (...)` in RIDL generates a server method that takes a typed `WebrpcStreamWriter<T>` as its third argument and returns `Promise<void>`:

```ts
const service: PetStoreServer<Ctx> = {
  async watchPets(ctx, req, stream) {
    for await (const event of pets.subscribe({ signal: stream.signal })) {
      await stream.write(event)
    }
  },
}
```

- `await stream.write(message)` sends one message as a line of NDJSON (`application/x-ndjson`) and resolves once the response body has taken it. Always `await` each write: calling `write` while another write is waiting rejects.
- Returning from the method ends the stream cleanly. Throwing a `WebrpcError` (including schema errors) sends that error as the final line; throwing any other error sends `WebrpcEndpoint` with the error message as its cause.
- `stream.signal` is an `AbortSignal` that aborts when the client disconnects or when the method settles. After the stream closes, `write` rejects with `WebrpcStreamFinishedError`.
- Keep-alive pings (`\n`) are sent every `DefaultStreamKeepAliveInterval` (10,000 ms) while the method runs. Override or disable this via the optional fourth argument of `serve<Service>Rpc`:

```ts
await servePetStoreRpc(service, ctx, request, { streamKeepAliveInterval: 5_000 }) // 0 or unset = 10 s; negative = off
```

  Generated TypeScript clients assume pings at least every ~10 s (11 s idle timeout); only raise or disable `streamKeepAliveInterval` when clients do not enforce that limit (for example, Go or Rust clients, or a custom client).

- Host notes:
  - On `node:http`, write `response.body` with `pipeline(Readable.fromWeb(response.body), res)` (not `.pipe(res)`), so a client disconnect cancels the web stream and aborts `stream.signal`.
  - Disable response buffering or compression middleware on streaming endpoints, as buffering delays individual NDJSON lines.

On the client, a stream method takes `{ onMessage, onError, onOpen, onClose, signal }` and returns
`{ abort, closed }`. `onError(error, reconnect)` always gets a `WebrpcError`:

- `WebrpcClientAbortedError` when you aborted the stream, with `abort()` or your `signal`. Its
  `reconnect` throws. An abort from `onOpen` or `onMessage` stops delivery at once: no later
  message reaches `onMessage`, and `onClose` is not called.
- `WebrpcRequestFailedError` when `fetch` failed.
- `WebrpcStreamLostError` when an open stream broke, ended in the middle of a line, or stayed
  silent for 11 s (the server's 10 s keep-alive and a second).
- `WebrpcBadResponseError` for a line that isn't a JSON object, or a response body that
  something else is already reading.
- The error the server sent.

Each ends the stream; call `reconnect()` to send the request again. `closed` resolves when the
stream has ended, and rejects when one of your callbacks throws.

## Usage

```
webrpc-gen -schema=example.ridl -target=typescript -server -client -out=./example.gen.ts
```

or

```
webrpc-gen -schema=example.ridl -target=github.com/webrpc/gen-typescript@v0.7.0 -server -client -out=./example.gen.ts
```

or

```
webrpc-gen -schema=example.ridl -target=./local-templates-on-disk -server -client -out=./example.gen.ts
```

As you can see, the `-target` supports default `typescript`, any git URI, or a local folder :)

### Set custom template variables

Change any of the following values by passing `-option="Value"` CLI flag to `webrpc-gen`.

| webrpc-gen -option | Description                             | Default value | Version |
| ------------------ | --------------------------------------- | ------------- | ------- |
| `-client`          | generate client code                    | `false`       | v0.0.1  |
| `-server`          | generate server code                    | `false`       | v0.0.1  |
| `-webrpcHeader`    | send Webrpc header in all HTTP requests | `true`        | v0.15.0 |
| `-schemaHash=false` | don't emit schema hash + version consts | `true`        | v0.28.0 |
| `-enumStyle`       | enum codegen style: `enum` or `union`   | `enum`        | v0.29.0 |

**Note:** Generated code requires ES2022+ runtime environment.

## LICENSE

[MIT LICENSE](./LICENSE)
