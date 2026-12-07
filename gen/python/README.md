# webrpc Python generator

The templates used by `webrpc-gen` to code-generate webrpc Python clients and
servers.

The generated module needs only the Python 3.13+ standard library: `@dataclass`
models, a client that sends with `urllib.request` unless you give it another
transport, and a server core that a WSGI server, or any framework, can call.
[`_examples/python-basics`](../../_examples/python-basics) is a complete
server and client, and
[`_examples/python-frameworks`](../../_examples/python-frameworks) serves one
from FastAPI, Flask and Django and calls it over aiohttp and httpx.

## Usage

```sh
webrpc-gen -schema=example.ridl -target=python -client -server -out=./example_api.py
```

## Options

| webrpc-gen option | Description | Default |
| --- | --- | --- |
| `-client` | generate the clients | unset |
| `-server` | generate the servers, the service `Protocol`s, `wsgi_app` and `asgi_app` | unset |
| `-schemaHash=false` | omit the schema version and hash constants | `true` |
| `-webrpcHeader=false` | don't send the `Webrpc` version header on requests | `true` |

## Output

- **Types**: a `@dataclass(kw_only=True)` per struct with `from_dict` and
  `to_dict`, a `StrEnum` per enum, and a `type` statement per alias.
  RIDL comments become docstrings.
- **Errors**: a `WebrpcError` subclass per webrpc and schema error, raised
  with an optional cause: `raise UserNotFound("no user 7")`. The name, code,
  message and HTTP status are fixed per class. The client rebuilds the
  subclass from the code it receives, or a plain `WebrpcError` that keeps
  what the server sent for an unknown code.
- **HTTP**: `HTTPRequest` and `HTTPResponse`, the frozen dataclasses that
  clients, transports and servers exchange, and `RequestContext`.
- **Client**: a `<Service>Client` and an `Async<Service>Client` per service. Methods are `snake_case`,
  return typed values and raise the matching error on a non-2xx response.
- **Server**: a `<Service>` `typing.Protocol` and an `Async<Service>`
  protocol to implement, a `<Service>Server` that serves one `HTTPRequest`
  with `handle` or `handle_async`, and `wsgi_app` and `asgi_app`.
- **JSON**: `NaN` and infinities are refused both ways, as JSON has no such
  numbers.

ruff, `mypy --strict` and pyright in strict mode pass on the module, with or
without `-client` and `-server`.

## Client

```python
from example_api import ExampleClient, UserNotFound

# GetUser(userId: uint64) => (user: User)
client = ExampleClient("https://api.example.com", headers={"Authorization": "Bearer ..."})
try:
    user = client.get_user(7)
except UserNotFound as err:
    print(err.status, err.cause)
```

`<Service>Client(base_url, transport=None, *, headers=None)`, plus
`max_body_size=32 << 20` when the service has stream or file methods:

- `base_url` is the server's address, with the path of the app's mount point
  if any (`https://example.com/api`). It must be an `http` or `https` URL
  with a host and no query or fragment; a trailing `/` is dropped.
- `headers` go on every request, after `Accept`, `Content-Type` and `Webrpc`.
- `max_body_size`, only on a client of a service with stream or file methods, caps what the
  client reads itself: each item of a stream, and the whole response of a
  file method, an error response included. It also caps a file method's
  request, an upload or a download's arguments, which the client refuses
  to send (`WebrpcRequestFailed`). Over the limit, a
  read is `WebrpcBadResponse`. The responses of other methods are read
  whole by the transport, uncapped: limit them in your HTTP library's
  client if you need to.
- Optional arguments default to `None` when every argument after them is
  optional too.

A call fails with:

| Failure | Raised |
| --- | --- |
| the transport raises: connection refused, timeout, TLS, ... | `WebrpcRequestFailed`, with the original as `__cause__` |
| non-2xx with a webrpc error body | the error's class, or `WebrpcError` for an unknown code |
| non-2xx with any other body | `WebrpcBadResponse("unexpected response (status N)")` |
| 2xx with an empty or undecodable body, for a method with outputs | `WebrpcBadResponse` |

A method without outputs ignores the body of a 2xx.

### Transports

A transport is any callable that sends an `HTTPRequest` and returns the
`HTTPResponse`, whatever its status:

```python
type Transport = Callable[[HTTPRequest], HTTPResponse]
```

The default, `UrllibTransport(timeout=30.0, context=None)`, opens one
connection per call with `urllib.request`; `context` is an
`ssl.SSLContext`. It does not follow redirects: a `3xx` is the response,
and the client raises `WebrpcBadResponse` for it. A server's `handle` is a transport too, which runs a
client against a server in-process, without sockets:

```python
client = ExampleClient("http://test", ExampleServer(MyService()).handle)
```

To reuse connections, add retries or use a proxy, wrap the HTTP library you
already use. A transport raises only when it has no response; it returns
error statuses as responses.

[transports.py](../../_examples/python-frameworks/transports.py) has tested
transports over [httpx](https://www.python-httpx.org/) (or its fork
[httpx2](https://github.com/pydantic/httpx2), with `import httpx2 as httpx`)
and [requests](https://requests.readthedocs.io/), a few lines each:

```python
import httpx
import requests

from transports import httpx_transport, requests_transport

client = ExampleClient("https://api.example.com", httpx_transport(httpx.Client(timeout=10)))
client = ExampleClient("https://api.example.com", requests_transport(requests.Session()))
```

### Async client

`Async<Service>Client(base_url, transport=None, *, headers=None)`, with
`max_body_size=32 << 20` as above, has the
same methods as `async def`, the same arguments, results and errors.
Cancelling a call raises `CancelledError` in the caller and cancels an
async transport's call. The default transport's blocking urllib call, once
running in its worker thread, goes on until it completes or times out; use
an async transport (httpx, aiohttp) where real cancellation matters.

```python
user = await AsyncExampleClient("https://api.example.com").get_user(7)
```

Its transport is an `AsyncTransport`:

```python
type AsyncTransport = Callable[[HTTPRequest], Awaitable[HTTPResponse]]
```

The default runs `UrllibTransport()` in a worker thread
(`asyncio.to_thread`), as the standard library has no async HTTP client.
For many concurrent calls, wrap an async HTTP library:
[transports.py](../../_examples/python-frameworks/transports.py) has
transports over aiohttp and httpx (`httpx_async_transport`):

```python
import aiohttp

from transports import aiohttp_transport

async with aiohttp.ClientSession() as session:
    client = AsyncExampleClient("https://api.example.com", aiohttp_transport(session))
```

A server's `handle_async` is an `AsyncTransport`, for in-process tests.

## Server

```python
from wsgiref.simple_server import make_server

from example_api import ExampleServer, RequestContext, User, wsgi_app


class MyService:
    def get_user(self, ctx: RequestContext, user_id: int) -> User | None:
        ...


app = wsgi_app(ExampleServer(MyService()))
make_server("127.0.0.1", 4242, app).serve_forever()
```

A service implements the `<Service>` protocol: each method takes the
`RequestContext` first, then the schema's arguments, and returns the outputs
(a tuple when there are several). `handle` and `wsgi_app` call methods
synchronously; an `async def` method, or one returning an awaitable, is
answered with `500` and logged as `<Service>.<Method> is async: serve it
with handle_async or asgi_app`.

An async service implements `Async<Service>`, the same methods as
`async def`, and is served by `handle_async` and `asgi_app`:

```python
import uvicorn

from example_api import ExampleServer, RequestContext, User, asgi_app


class MyAsyncService:
    async def get_user(self, ctx: RequestContext, user_id: int) -> User | None:
        ...


uvicorn.run(asgi_app(ExampleServer(MyAsyncService())), port=4242)
```

`handle_async` runs an `async def` method or hook on the event loop and
any other in a worker thread (`asyncio.to_thread`), so a sync service is
served too, one thread per call. An awaitable result is awaited, as from a
sync decorator around an async method. Cancellation propagates: a cancelled
request raises `CancelledError` and is no error response. A class that mixes
sync and async methods runs under `handle_async` but fits neither protocol,
so mypy and pyright reject it as either.

`<Service>Server(service, *, on_request=None, on_error=None, max_body_size=32 << 20)`:

- `handle(request)` serves one `HTTPRequest` and returns the
  `HTTPResponse`; `await handle_async(request)` is its async twin. It never raises: every failure is an error response.
  `request.url` is the percent-encoded path and query below the app's mount
  point. A framework without WSGI mounting can call `handle` from one view
  (see [Frameworks](#frameworks)).
- `preflight(request)` is the error response for a request that fails
  before its body is read (unknown path, wrong method, bad `Content-Length`
  or `Content-Type`, a declared length over `max_body_size`), else `None`.
  An adapter calls it with the headers only, then reads the body;
  `await preflight_async(request)` is its twin for an async adapter, with
  `on_error` called as under `handle_async`.
- `on_request(ctx)` runs once the route is known, before the request body is
  decoded. It can read `ctx.headers` and `ctx.annotations`, fill
  `ctx.state` for the method, and reject the request by raising a
  `WebrpcError`.
- `on_error(ctx, err)` sees every error response, for logging or metrics.
  For an unexpected exception, `err` is the `WebrpcServerPanic` sent, with
  the exception as `__cause__`. An exception raised by `on_error` is logged
  and ignored.
- A request body over `max_body_size` bytes is refused with `400`.

`RequestContext` holds `request`, `headers` (lower-case names),
`service` and `method` (schema names), `annotations` (`+ @auth = admin`
is `{"auth": "admin"}`), `state` and `response_headers`, which go on the
response, success or error, unless the server sets that header itself.
`RequestContext()` stands in for a request when a test calls a method
directly.

A request is answered with:

| Request | Response |
| --- | --- |
| no method at the path | `404 WebrpcBadRoute` |
| a method other than `POST` | `405 WebrpcBadMethod`, with `Allow: POST` |
| a body over `max_body_size` | `400 WebrpcBadRequest` |
| a `Content-Type` other than `application/json` | `400 WebrpcBadRequest` |
| a body that is not a JSON object, or arguments that don't decode | `400 WebrpcBadRequest`; an empty body or `null` is `{}` |
| the method raises a `WebrpcError` | that error and its status |
| the method raises any other exception | `500 WebrpcServerPanic`, without its text; it is logged with the module's `logging` logger |
| the result doesn't encode | `500 WebrpcBadResponse`, logged |
| success | `200` with the outputs, `{}` for none |
| a stream method, past the checks above | `200` with the stream ([Streams](#streams)) |

Every RPC response but a stream has `Content-Length`. A `HEAD` request is answered
like a `GET` (so `405` on an RPC path), with the error body's
`Content-Length` and no body. Headers have one value per name: set repeated
response headers, such as two `Set-Cookie`, in middleware.

### REST routes

A method with routes (`+ GET /items/{id}`) is served on them, as the Go
server does, and no longer on its RPC path; a method without routes keeps
`POST <basepath><Service>/<Method>`. The client calls a method's first
route.

- Arguments: a `{name}` path param binds the argument (or field of a
  succinct request) of that name; on `GET` and `DELETE` the other
  arguments are query params (`?tags=a&tags=b` for a list, one integer per
  byte for a `[]byte`), and the request has no body. Other verbs send the
  other arguments as the JSON body; a path param overwrites the body's value.
  A param that doesn't parse as its type, or a missing required query param,
  is `400 WebrpcBadRequest`, such as `invalid path param 'id': "abc" is
  not a valid uint64`. A `bigint` param is an optional `-` and decimal
  digits, up to Python's 4,300-digit limit (see [Known gaps and
  limits](#known-gaps-and-limits)).
- An argument with `json = -` is never in the JSON body, on RPC paths
  either: it travels only as a path or query param, as with Go. Unbound, the
  server passes its Go zero value: `""`, `0`, `[]`, `None` for a
  struct, the member with the value `0` of an enum. An enum without a zero
  member takes its first, as Go's zero is no member. An output with
  `json = -` is never sent, and the client returns its zero value.
- `Content-Type: application/json` is required only for a non-empty body on
  a route with body fields. An empty or `null` body is `{}`.
- A path with routes for other verbs answers `405` with their `Allow`
  (`HEAD` with `GET`); an unknown path `404`.
- Success is the route's code (`+ success 201`). With several codes, the
  method sets one of them on `ctx.status`; unset or undeclared is `200`.
  A method with no outputs, or one empty struct, on a route that declares
  `204` or `205` never has a body or `Content-Type`, whatever the code.
  Its client returns `None` or the empty struct; elsewhere an empty body is
  `WebrpcBadResponse`.
- `HEAD` runs the `GET` method and answers its status and `Content-Type`
  with no body and no `Content-Length`.

### WSGI

`wsgi_app(*servers)` serves one or more servers of the module, such as
the services of one schema on one port: a request goes to the first server
with a route for its path, else to the first server, which answers `404`.
Any WSGI server runs it (gunicorn, uWSGI, waitress, `wsgiref`), and so does
a framework that mounts WSGI apps.

- The app serves the paths below its mount point (`SCRIPT_NAME`). The raw
  request path (`RAW_URI` or `REQUEST_URI`) is used when the server gives
  one that agrees with `SCRIPT_NAME` and `PATH_INFO`; otherwise
  `PATH_INFO` is encoded again, and an encoded `/` is then a `/`.
- A request that `preflight` refuses is answered without reading its body.
  An invalid `Content-Length` is a `400`.
- The body is read by `Content-Length`, at most `max_body_size + 1` bytes.
  Without a valid `Content-Length` it is read only when the WSGI server sets
  `wsgi.input_terminated`, as `wsgi.input` may not end where the body does.
- A stream is the app's iterable, one line per item; the WSGI server
  closes it when the client leaves ([Streams](#streams)).

### ASGI

`asgi_app(*servers)` is the ASGI twin of `wsgi_app`, served with
`handle_async` by uvicorn, hypercorn or a framework that mounts ASGI apps
(Starlette, FastAPI). The same server selection and rules apply:

- The app serves the paths below its mount point (`root_path`), whether
  the server's `path` includes it or not. The raw path (`raw_path`, which
  is optional) is used when it agrees with the path, with or without the
  mount point; otherwise the path is encoded again, and an encoded `/` is
  then a `/`. A path that itself starts with the mount point's segments is
  read as below it.
- Repeated request headers are joined with `, `, `Cookie` with `; `.
- A request that `preflight` refuses is answered without reading its body.
  The body is read up to `max_body_size + 1` bytes. On `http.disconnect`
  the app returns without answering.
- A stream is sent one line per body frame. On `http.disconnect` the
  method is cancelled and its iterator closed.
- Scopes other than `http` raise `RuntimeError`, which ASGI servers read
  as "lifespan not supported".

### Frameworks

The generated code imports no framework. A framework hosts a server in one
of two ways, each in a tested example in
[`_examples/python-frameworks`](../../_examples/python-frameworks):

- **Mount** `wsgi_app` or `asgi_app` below a path, next to the
  framework's own routes, outside its router:
  [FastAPI](../../_examples/python-frameworks/fastapi_app.py)
  (`app.mount("/api", asgi_app(server))`), and
  [Flask](../../_examples/python-frameworks/flask_app.py) and
  [Django](../../_examples/python-frameworks/django_app.py) with werkzeug's
  `DispatcherMiddleware`.
- **A view** that calls `server.handle` with an `HTTPRequest` built from
  the framework's request, inside its router, so its middleware, sessions
  and auth apply: Flask and Django, in the same files. The view passes the
  path encoded again, as frameworks decode it.

## Streams

A method with stream outputs (`=> stream (...)`) sends its results as they
are made, on one response, compatible with the Go server and client in
both directions. Stream inputs are not supported. Streams need webrpc-gen
v0.58.0 or later; v0.57.0 rejects stream methods.

```ridl
service Feed
  - Watch(topic: string) => stream (event: Event)
```

The service returns an iterator of the results: a generator for
`<Service>`, an async generator for `Async<Service>`. Each `yield` is
one item, a tuple when there are several outputs. Raising ends the stream
with that error, as a unary method's raise would answer it:

```python
class MyFeed:
    def watch(self, ctx: RequestContext, topic: str) -> Iterator[Event | None]:
        for event in events(topic):
            yield event
        raise TopicClosed()  # optional: ends the stream with the error


class MyAsyncFeed:
    async def watch(self, ctx: RequestContext, topic: str) -> AsyncIterator[Event | None]:
        async for event in subscribe(topic):
            yield event
```

The client's method returns a reader: iterate it. To leave a stream
early, use `with` (`async with`), or call `close()` (`aclose()`):
that closes the connection. A bare `break` doesn't guarantee cleanup:
the connection stays open while the reader is still referenced. The sync call
sends the request and waits for the response headers, so a failure before
the stream (a `4xx` or `5xx`, a refused connection) raises at the call:

```python
with client.watch("news") as events:  # StreamReader[Event | None]
    for event in events:
        if event is not None:  # a struct output is Event | None, as for a unary call
            print(event.title)
```

The async reader sends its request on `async with` or on the first
pull of `async for`, so a failure before the stream raises there:

```python
async with client.watch("news") as events:  # AsyncStreamReader[Event | None]; raises here
    async for event in events:
        ...

async for event in client.watch("news"):  # raises on the first pull
    ...
```

Keep-alives never surface as items. A stream ends with the error the server
raised (its class, as for a unary call), `WebrpcBadResponse` for an item
that doesn't decode, or `WebrpcStreamLost` when a read fails, or the
body ends in the middle of an item or before its `Content-Length`. A body
that ends cleanly after a whole item ends the iteration, where Go's reader
returns `WebrpcStreamFinished`.

On the wire:

- The server answers `200` with `Content-Type: application/x-ndjson` and
  an empty line, then calls the method; a failure before that (routing,
  `on_request`, the arguments) is an ordinary error response.
- Each result is one JSON line, `{}` for a method without outputs. The
  next is pulled from the iterator only after the previous line is taken.
- An error is the last line, `{"webrpcError": {...}}`, and goes through
  `on_error`; an unexpected exception is a `WebrpcServerPanic`, as for
  unary methods.
- While a pull waits, an empty line goes every `stream_keep_alive`
  seconds (`<Service>Server(..., stream_keep_alive=10.0)`, `None` for
  none), so proxies keep the connection. The sync server pulls in a
  worker thread per stream for it; with `None` it pulls in the request's
  thread.
- When the client leaves, the server closes the iterator, so a generator's
  `finally` runs. Under `asgi_app` an async method or pull is cancelled
  at once; a sync call or pull, which runs in a worker thread of the
  stream, finishes there first, then what the method returned is closed,
  even when it returns after the client left. Under `wsgi_app` the
  iterator is closed once the WSGI server's write fails, after the running
  pull.
- A `Content-Length` in `ctx.response_headers` is dropped from a stream's
  response, which has none.
- Under `asgi_app`, the call, the pulls and the close of an async iterator
  run in one task, so the `ContextVar`s an async generator sets hold
  from pull to pull and in its `finally`.

A transport streams when `request.stream_response` is set: it returns at
the headers, with an iterator of the body's chunks in `HTTPResponse.stream`
(an async iterator from an `AsyncTransport`) and `body` empty. The reader
closes it with its `close()` or `aclose()`, which must release the
connection. `UrllibTransport` and the transports of
[transports.py](../../_examples/python-frameworks/transports.py) do. A
transport that ignores the flag returns the whole body, which the reader
then reads: a finite stream arrives at its end, an endless one never.
Under the async client's default transport each read is a blocking urllib
read in a worker thread: a cancelled reader closes the connection once the
read returns, within one keep-alive. `UrllibTransport` reports a body that
ends before its `Content-Length` as `WebrpcStreamLost`. A transport of
your own must raise from its chunk iterator on such an early end too, or
the reader takes it for a clean end after a whole item.

A framework view returns `response.stream` as its streaming response
(Flask's `Response`, Django's `StreamingHttpResponse`), as in
[the examples](../../_examples/python-frameworks); `wsgi_app` and
`asgi_app` stream on their own.

## Files

A method can take files and return one, compatible with the Go server and
client in both directions. `file` and `[]file` are inputs, as arguments
or as top-level fields of an input struct; one `file` is an output. Files
need webrpc-gen v0.58.0 or later; v0.57.0 rejects the `file` type.

```ridl
service Docs
  - Upload(title: string, data: file, attachments?: []file) => (id: uint64)
  - Download(id: uint64) => (data: file)
```

A file is a `WebrpcFile`, whole in memory:

```python
@dataclass(frozen=True, slots=True)
class WebrpcFile:
    data: bytes
    name: str | None = None  # the file name the sender gave, if any
    content_type: str | None = None  # its media type, if any
```

The service takes and returns files as the client does:

```python
class MyDocs:
    def upload(self, ctx: RequestContext, title: str, data: WebrpcFile, attachments: list[WebrpcFile] | None) -> int:
        return store(title, data.name, data.data)

    def download(self, ctx: RequestContext, id: int) -> WebrpcFile:
        doc = load(id)
        return WebrpcFile(doc.data, name=doc.name, content_type="application/pdf")


id = client.upload("Report", WebrpcFile(pdf, name="report.pdf", content_type="application/pdf"), None)
report = client.download(id)  # a WebrpcFile; await client.download(id) on the async client
```

A download that returns `None` is a `500 WebrpcBadResponse`
(`method Download returned a nil file`), as in Go; the client's download
method returns a `WebrpcFile` even when the output is optional.

On the wire:

- An upload is `multipart/form-data`: a `json` part with the arguments,
  each file a `null` placeholder (a `[]file`, one per file), then a part
  per file in the schema's order, named after its argument or its field's
  JSON key. A file without a name goes with its part's name, one without a
  media type as `application/octet-stream`, as from Go's client. A name or
  media type with a CR, LF or NUL is `WebrpcRequestFailed`.
- The server binds the parts in one pass, as Go's does: a part of an
  unknown name is skipped, and a part of a later file leaves the earlier
  one missing. It reads names as Go's `mime.ParseMediaType` does (quoted
  strings, an RFC 8187 `filename*` over `filename`), and keeps the last
  path component of a file name: `""`, `.` and `..` are no name.
- A download is the file's bytes, with its `Content-Type`
  (`application/octet-stream` without one), `X-Content-Type-Options:
  nosniff`, `Content-Length` and, when it has a name,
  `Content-Disposition: inline; filename=...` as Go writes it. The
  client asks for it with `Accept-Encoding: identity`.
- File methods have no REST routes.

The server's `max_body_size` caps the whole upload, which it reads into
memory before binding (Go's server streams the parts to the method); what
a method returns is not capped. The client's `max_body_size` caps an
upload and a file method's response (see [Client](#client)). File methods
set `request.stream_response`, as stream methods do, so that the client
reads the response with that cap.

Where Go differs:

- A required file whose part is missing is `400 WebrpcBadRequest`
  (`multipart part "data" is missing`) before the method runs; Go
  passes `nil`. A `[]file` left out of the `json` part is a `400` in both.
- A part's bytes are kept as sent: a `Content-Transfer-Encoding:
  quoted-printable` part is not decoded, as Go's reader does. Browsers and
  webrpc clients don't send one.
- WSGI servers that can't read a chunked request body (`wsgiref`) get no
  upload from Go's client, which streams it chunked: serve uploads from Go
  clients with one that can (gunicorn, werkzeug's) or over ASGI.

## Names

Attributes, parameters and methods are the `snake_case` of the schema names
(`userId` is `user_id`); the wire keeps the schema name or its `json` meta.
A name that is a Python keyword, a builtin the module uses, or a generated
method (`from_dict`, `to_dict`) gets a `_` suffix: `class_`, `int_`,
`self_`. Enum members keep their schema name.

Generation fails with a message naming both sides when two names would
collide: two fields, arguments or methods with the same `snake_case`, two
declarations with the same name (a struct and an error, a struct named
`ItemsClient` and the client of the service `Items`), or a type, error or
service named like a name the module imports or defines (`Any`, `Protocol`,
`UTC`, `WebrpcError`, `ValueError`, `HTTPRequest`, `RequestContext`, ...).

## Types

| webrpc | Python | Decoding |
| --- | --- | --- |
| struct | dataclass | an object; unknown keys are ignored |
| required struct field, argument or output | `T \| None` | `null` or missing is `None`, as Go sends `null` for a nil pointer |
| optional field or argument | `T \| None = None` | omitted on output when `None`; missing or `null` is `None` |
| `[]T`, `map<K,V>` | `list[T]`, `dict[K, V]` | `null` or missing is empty, as Go sends `null` for a nil slice or map; a `null` struct element is an error |
| `[]byte`, `[]uint8` and aliases | `bytes` | standard base64 with padding; `null` or missing is `b""` |
| enum | `StrEnum` | the wire value: the value of a string enum, the member name (or its `json` meta) of a numeric one. `""` is the first member, as Go sends `""` for an unset enum; also as a map key, where it and the first member together are an error |
| integers | `int` | range-checked for their width; booleans and floats are refused. A map key is a decimal string, with an optional `+` or `-` when signed, as in Go |
| `float32`, `float64` | `float` | finite; `float32` is rounded to the nearest float32, and a value that would round to infinity is refused |
| `bigint` | `int` | a decimal string |
| `timestamp` | `datetime` | RFC 3339 with an offset; sent in UTC with `Z`. A naive `datetime` is refused on output |
| `any` | `Any` | passed through; `null` or missing is `None` |
| `file` | `WebrpcFile` | a `null` placeholder in an upload's `json` part, bound to its part (see [Files](#files)) |

A missing or `null` value of any other required type is an error: the
server answers `400 WebrpcBadRequest` and the client raises
`WebrpcBadResponse`, each with the reason as the cause.

## Known gaps and limits

- Stream inputs are not supported: the generator fails when the schema
  uses them. So does a stream with a
  succinct `any` or map output, or an output with the JSON key
  `webrpcError`, which can't be told apart from a stream error.
- Timestamps keep microsecond precision: the nanoseconds of a Go timestamp are
  truncated on decode.
- An unbound `json = -` argument of an enum without a zero member is its
  first member: Go's zero value is no member, which Python can't represent.
- Decoding is stricter than Go's, which reads a missing value as its zero
  value: a missing required scalar, string, timestamp or enum, or an unknown
  enum value, is an error; so is a missing required file, which Go passes as
  `nil` (see [Files](#files)).
- A `float32` is decoded as a `float` (binary64), then rounded to float32. A
  decimal very close to halfway between two float32 values can round to the
  other neighbour than Go, which rounds the decimal once.
- A `bigint` over 4,300 digits is refused, Python's default limit on
  converting strings to `int` (`sys.set_int_max_str_digits` changes it).

## Tests

`tests/interop-python` runs the generated code against the Go reference
implementation (`webrpc-test`): a generated Python client against the Go
server, and the Go client against a generated Python server under
werkzeug's server and, with async services over `asgi_app`, under uvicorn,
for the RPC suite of `tests/schema/test.ridl`, file methods included, and
the REST suite (`webrpc-test -rest`). A
Python client also runs against the Go wire peer
(`tests/interop-rust/go/wire`), which echoes every type. `test_wire.py`
covers the decoding rules above, `test_core.py` the client and server
behaviour, `test_rest.py` the REST routes (with the Rust interop's REST
schemas), `test_async.py` the async client, `handle_async` and
`asgi_app`, `test_stream.py` the output streams (wire bytes,
keep-alives, closing, reader framing), `test_files.py` the file methods
(multipart framing and binding, names, downloads, the client's limits), and `test.sh` runs them with ruff, mypy and pyright
(`requirements-dev.txt`) over the generated modules, typing fixtures and
`_examples/python-basics`. The typing gate also checks that a service
class mixing sync and async methods is rejected. The streams of
`tests/schema/stream.ridl` run against its Go fixture both ways: the
Python sync and async clients against the Go server, and the Go client
against the Python WSGI and ASGI servers; so do the file methods of
`tests/interop-rust/files.ridl` against theirs (`tests/interop-rust/go/files`).
