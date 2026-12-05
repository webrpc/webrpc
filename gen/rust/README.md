# webrpc Rust generator

The templates used by `webrpc-gen` to code-generate webrpc Rust types, clients
and servers.

**Under construction.** This target is being built in phases (issue #580).
Today it generates the types, the errors and the server of a schema.
`-client` fails with "not supported yet", as do the `file` type, REST routes
and streaming methods until their phase lands.

## Usage

```sh
webrpc-gen -schema=example.ridl -target=rust -out=./src/example.gen.rs
```

The output is one self-contained module. Declare it with `#[rustfmt::skip]`;
the generated code does not promise rustfmt-stable formatting:

```rust
#[rustfmt::skip]
#[path = "example.gen.rs"]
mod example;
```

The header of the generated file lists the exact `[dependencies]` lines for
the schema and options. Generated code requires Rust 1.88+ and edition 2024.

## Options

| webrpc-gen option | Description | Default |
| --- | --- | --- |
| `-client` | generate the client (not supported yet) | unset |
| `-server` | generate the service traits and their tower `Service` servers | unset |
| `-reqwest=false` | omit the `reqwest` transport of the client | `true` |
| `-webrpcHeader=false` | the client does not send the `Webrpc` header | `true` |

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
`crate` get a `_` suffix. Generation fails, naming both sides, when two
names become the same Rust identifier, when a name starts with `Webrpc` or
`webrpc_`, or when a type collides with a generated name.

## Known gaps

- Decoding is stricter than Go's: a missing required field, a `null` scalar,
  string, timestamp or enum, an unknown enum value, a key in the wrong case and
  a duplicate key are errors.
- `null` is accepted for a required list, map or struct field, but not for an
  element nested inside a list or map. A required struct that Go sends as
  `null` decodes to the default struct.
- NaN and infinite floats serialize as `null`, which Go reads as 0.
- Timestamps are normalized to UTC on output.
- A bare JSON integer for `bigint` is accepted only in the 64-bit range.
  Strings have no limit.
- `serde_json` needs the `float_roundtrip` feature, or a float written by Go
  can come back one unit in the last place off.
- A schema that renames a field only with `go.tag.json` is not wire-compatible.
