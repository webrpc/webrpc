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

- **Types**: a `@dataclass(kw_only=True)` per struct with `from_dict` and
  `to_dict`, a `StrEnum` per enum, and a `type` statement per alias.
  RIDL comments become docstrings.
- **Errors**: a `WebrpcError` subclass per webrpc and schema error, raised
  with an optional cause: `raise UserNotFound("no user 7")`. The name, code,
  message and HTTP status are fixed per class. The client rebuilds the
  subclass from the code it receives, or a plain `WebrpcError` that keeps
  what the server sent for an unknown code.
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
  numbers.

Requires Python 3.13+. The types need only the standard library; the client
requires `httpx`. The types-only module (generated without `-client` and
`-server`) passes `mypy --strict` and pyright in strict mode.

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
`UTC`, `WebrpcError`, `ValueError`, ...).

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

A missing or `null` value of any other required type is an error: the
server answers `400 WebrpcBadRequest` and the client raises
`WebrpcBadResponse`, each with the reason as the cause.

## Known gaps

- Streaming methods and the `file` core type are not supported: the
  generator fails when the schema uses them.
- REST routes (`+ GET /path`) are not supported yet. With `-client` or
  `-server` the generator fails on a routed method, since the generated code
  would only call and serve `POST <basepath><Service>/<Method>` (with `pathcase` applied), which a
  routed method doesn't answer on. Generating the types only still works.
- Timestamps keep microsecond precision: the nanoseconds of a Go timestamp are
  truncated on decode.
- Decoding is stricter than Go's, which reads a missing value as its zero
  value: a missing required scalar, string, timestamp or enum, or an unknown
  enum value, is an error.
- Optional method arguments have no default value: pass `None` explicitly.

## Tests

`tests/interop-python` runs the generated code against the Go reference
implementation (`webrpc-test`): a generated Python client against the Go
server, and the Go client against a generated Python WSGI server. The
interop schema is `tests/schema/test.ridl` without its `file` methods and
REST service. A Python client also runs against the Go wire peer
(`tests/interop-rust/go/wire`), which echoes every type. `test_wire.py`
covers the decoding rules above, and `test.sh` runs ruff, mypy and pyright
(`requirements-dev.txt`) over the generated modules.
