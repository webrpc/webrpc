# webrpc Python generator

The templates used by `webrpc-gen` to code-generate webrpc Python clients and
servers.

It emits stdlib `@dataclass` models (no runtime dependency for the types), an
[`httpx`](https://www.python-httpx.org/) client, and a framework-agnostic WSGI
server.

## Usage

```sh
webrpc-gen -schema=example.ridl -target=python -client -server -out=./example_api.py
```

## Options

| webrpc-gen option | Description | Default |
| --- | --- | --- |
| `-client` | generate the `httpx` client | unset |
| `-server` | generate the WSGI server and the service `Protocol` | unset |
| `-schemaHash=false` | omit the schema version and hash constants | `true` |
| `-webrpcHeader=false` | don't send the `Webrpc` version header on requests | `true` |

## Output

- **Types**: a `@dataclass` with generated `from_dict` / `to_dict`. Enums become
  `enum.Enum`; aliases become type assignments.
- **Errors**: a `WebRPCError` subclass per webrpc and schema error, and a code
  registry to rebuild them on the client.
- **Client**: one `<Service>Client`. Methods are `snake_case`, return typed
  values and raise the matching error on a non-2xx response.
- **Server**: a `<Service>` `typing.Protocol` to implement, and a
  `<Service>Server` WSGI app that routes requests, deserializes inputs and
  serializes outputs. A method's `WebRPCError` is sent as is; any other
  exception is logged with the module's `logging` logger and answered with
  `500 WebrpcServerPanic`, without its text. The body is read by
  `Content-Length`, or to the end only when the WSGI server sets
  `wsgi.input_terminated`.
- **JSON**: `NaN` and infinities are refused both ways, as JSON has no such
  numbers. A required list or map that is `null` or missing decodes as empty,
  since Go sends `null` for a nil slice or map.

Requires Python 3.11+. The client requires `httpx`.

## Known gaps

- Streaming methods, the `file` core type and `[]byte` are not supported: the
  generator fails when the schema uses them.
- REST routes (`+ GET /path`) are not supported yet. With `-client` or
  `-server` the generator fails on a routed method, since the generated code
  would only call and serve `POST <basepath><Service>/<Method>`, which a
  routed method doesn't answer on. Generating the types only still works.
- Enums are serialized as their wire value, like the Go and TypeScript
  generators: the value of a string enum, the member name (or its `json`
  meta) of a numeric one.
- Timestamps keep microsecond precision: the nanoseconds of a Go timestamp are
  truncated on decode.
- Request validation differs from the Go server in a few places. An unknown
  enum value and a missing or null non-optional timestamp are a
  `400 WebrpcBadRequest`, where Go decodes the zero value. Integer width and
  sign are not range-checked (a `uint8` of 300 is accepted). On Python 3.11 and
  later, a date-only timestamp is accepted.
- Alias-typed struct fields are deserialized through the alias name, for
  scalar aliases and aliases of user types alike.

## Tests

`tests/interop-python` runs the generated code against the Go reference
implementation (`webrpc-test`): a generated Python client against the Go
server, and the Go client against a generated Python WSGI server. The
interop schema is `tests/schema/test.ridl` without its `file` methods and
REST service.
