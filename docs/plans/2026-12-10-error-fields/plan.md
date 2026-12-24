# Typed error fields and details

Issue: [webrpc#414](https://github.com/webrpc/webrpc/issues/414), RIDL shape from
[this comment](https://github.com/webrpc/webrpc/issues/414#issuecomment-7039100772).

## Summary

webrpc errors can carry typed, schema-defined fields:

- **Global fields** live in a bare `error` block. Every error carries them, including the
  built-in `Webrpc*` errors. Example: `requestId`.
- **Error details** are indented under one error. Only that error carries them.
  Example: `violations` on `InvalidPayload`.

The same release cleans up the Go error type:

- `WebRPCError` is renamed to `WebrpcError`. The old name stays as a deprecated alias.
- Comparing errors with `==` stops compiling. Use `errors.Is` / `errors.As` instead.

## RIDL

```ridl
# Global: fields added to every error
error
  - requestId: string

# Per-error: details only this error carries
error 1001 InvalidPayload "Invalid payload" HTTP 400
  - violations: []FieldViolation

struct FieldViolation
  - field: string     # JSON path from the request root, e.g. "address.zip"; "" for whole-request violations
  - code: string      # machine-readable: required, too_long, invalid_format
  - message: string   # human-readable, safe to show to end users
```

- Field lines use the struct field grammar: `- name: type`, `?` for optional, `+ meta` lines.
- Only the root schema's bare `error` block applies; imported files' blocks are ignored. A schema has at most one.
- Reserved global field names: `error`, `code`, `msg`, `cause`, `status`, `name`, `message`, `details`.
  A `+ json` rename of a global field is checked against the same wire keys.
- Reserved Go members of a global field, since they collide with `WebrpcError`: `Error`, `Is`, `Unwrap`,
  `WithCause`, `WithCausef`, `StackFrames`, `As`, `WithDetails`, `MarshalJSON`,
  `UnmarshalJSON`, `Name`, `Code`, `Message`, `Cause`, `HTTPStatus`. The check uses the
  Go name after the `Id` to `ID` rule, and `go.field.name` overrides it.
- Details nest under `details`, so they only need unique names within their error. They may reuse
  a global field name or a base key. A detail named `Error` collides with the Go details type.
- Two errors may declare details with the same name and different types.
- No schema type may be named `<Error>Details` for an error that has details.

## Wire format

Global fields sit flat next to the existing keys. Details nest under an optional `details`
object. Old clients ignore both.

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

- `details` is omitted when the server attached none. Inside it, required fields are always
  sent and optional fields use `omitempty`, as in a struct. An unset required list is `[]` with
  `-fixEmptyArrays` and `null` without it, as in a struct response. Required struct-typed
  details behave as struct fields do: a nil pointer is `null`.
- Global fields are required or optional the same way, flat at the top level. The Go server
  always sends the required ones. Consumers still treat every global field as optional (see
  TypeScript and OpenAPI) until the servers of all targets send them.
- The streaming wrapper `{"webrpcError": {...}}` carries the same object.
- Schemas without error fields or details keep today's wire format.

## Schema JSON

```diff
 {
   "webrpc": "v1",
+  "errorFields": [
+    { "name": "requestId", "type": "string", "optional": false }
+  ],
   "errors": [
     {
       "code": 1001,
       "name": "InvalidPayload",
       "message": "Invalid payload",
-      "httpStatus": 400
+      "httpStatus": 400,
+      "details": [
+        { "name": "violations", "type": "[]FieldViolation", "optional": false }
+      ]
     }
   ]
 }
```

Both keys are omitted when empty.
Vocabulary: global values are *fields* (`errorFields`, `.ErrorFields`); per-error values are *details* (`errors[].details`, `$error.Details`, `<Error>Details`). Field and detail objects use the same shape as struct fields.

## Go API

```go
type WebrpcError struct {
	_          [0]func() // not comparable: use errors.Is / errors.As
	Name       string    `json:"error"`
	Code       int       `json:"code"`
	Message    string    `json:"msg"`
	Cause      string    `json:"cause,omitempty"`
	HTTPStatus int       `json:"status"`
	RequestID  string    `json:"requestId"` // global field
	cause      error
	details    error // an <Error>Details value
}

// Deprecated: use WebrpcError.
//
//go:fix inline
type WebRPCError = WebrpcError

// An error without details stays a plain WebrpcError.
var ErrUnavailable = WebrpcError{Code: 1002, Name: "Unavailable", ...}

// An error with details gets its own type embedding WebrpcError.
type InvalidPayloadError struct {
	WebrpcError
	Details *InvalidPayloadDetails `json:"details,omitempty"`
}
var ErrInvalidPayload = InvalidPayloadError{WebrpcError: WebrpcError{Code: 1001, Name: "InvalidPayload", ...}}

// One struct per error with fields.
type InvalidPayloadDetails struct {
	Violations []*FieldViolation `json:"violations"`
}

func (e InvalidPayloadError) WithDetails(d InvalidPayloadDetails) InvalidPayloadError
func (e InvalidPayloadError) WithCause(cause error) InvalidPayloadError // and WithCausef
func (e WebrpcError) As(target any) bool // fills *WebrpcError; also for an embedding <Error>Error
```

Server:

```go
// Global fields: set once for every error.
srv := proto.NewTestApiServer(impl, &proto.Options{
	OnError: func(r *http.Request, rpcErr *proto.WebrpcError) {
		rpcErr.RequestID = middleware.GetReqID(r.Context())
	},
})

// Error details: set in the handler.
return nil, proto.ErrInvalidPayload.
	WithDetails(proto.InvalidPayloadDetails{Violations: violations}).
	WithCausef("decode body: %w", err)
```

Errors sent before the handler runs belong in `OnRequest`, so `OnError` runs. The package-level `RespondWithError(w, err)` runs no hooks.

A sentinel returned without `WithDetails` omits `details`. `Details` is then nil on the client, so it
checks that before reading them. `As` into `WebrpcError` works for every schema and every `<Error>Error`,
also for the `*WebrpcError` a stream yields.

Client:

```go
if errors.Is(err, proto.ErrInvalidPayload) { ... }

var rpcErr proto.WebrpcError
if errors.As(err, &rpcErr) {
	log.Warn(rpcErr.Message, "requestId", rpcErr.RequestID)
}

var invalid proto.InvalidPayloadError
if errors.As(err, &invalid) && invalid.Details != nil {
	render(invalid.Details.Violations)
}
```

Generated internals:

- `<Error>Error` marshals as the flat base plus `details` when set. Under `-fixEmptyArrays` it has its own
  `MarshalJSON`, so nil required lists go out as `[]` and the embedded `WebrpcError`'s is not promoted.
- The client decodes a body into the `<Error>Error` matching `code` when that error has details, else a plain `WebrpcError`.
- The server marshals the original `<Error>Error` with the `OnError`-mutated `WebrpcError` swapped in, so `Details` and `RequestID` both go out.
- `Is` uses `errors.As` instead of `target.(WebRPCError)`.

### Breaking changes (Go)

| User code | After | Fix |
|---|---|---|
| `err == proto.ErrX`, `switch err { case proto.ErrX: }` | compile error | `errors.Is(err, proto.ErrX)` |
| `WebrpcError` as a map key | compile error | key by `Code` |
| `proto.WebRPCError` | deprecated alias | `go fix ./...` (Go 1.26+) |

`errors.Is`, `errors.As`, `OnError` and returning sentinels keep working unchanged.

## TypeScript API

TypeScript already generates one subclass per error. Global fields become properties, and
details become one interface per error plus an optional `details` property:

```ts
export class WebrpcError extends Error {
  requestId?: string | undefined // global fields are optional, see below
  // ...existing properties
}

export interface InvalidPayloadDetails {
  violations: FieldViolation[]
}

export class InvalidPayloadError extends WebrpcError {
  details?: InvalidPayloadDetails | undefined
}
```

Global fields are typed optional, even when the schema says required. Servers of the other targets
do not send them yet, so a TypeScript client cannot rely on them. A required global field is
required for the Go server only, and the Go client struct is unchanged.

Client decode already picks the subclass by `code`. It now also decodes the global fields and `details`
with the same schema-driven decoder as struct fields, so `bigint` values are `bigint`. The TypeScript
server encodes the global fields flat and `details` only when set, with `JsonEncode`, so `bigint`
values are decimal strings, also in a stream's error line.

## OpenAPI

- Each error schema `Error<Name>` gains the global fields, under their JSON wire names. They are
  not listed in `required`, because servers of other targets do not send them yet.
- Each error with details gets a `<Error>Details` component, e.g. `InvalidPayloadDetails`: an object
  with its fields and a required list. The error schema refs it as an optional `details` property.

## Steps

1. **Rename** `WebRPCError` to `WebrpcError` in `gen/golang`, plus the `//go:fix inline` alias.
   Update the `WebRPCError` mention in `AGENTS.md`.
   - Verify: `make generate && make test`. A test file still using `WebRPCError` compiles.
2. **Ban `==`**: add `_ [0]func()` to `WebrpcError`. Switch `Is` to `errors.As`.
   - Verify: `make test`. A `go/types` test asserts `WebrpcError` is not comparable.
3. **RIDL parser**: bare `error` block and indented error details, reusing the struct
   field parser. Reject reserved names, global clashes and a second global block.
   - Verify: new cases in `schema/ridl/parser_test.go`. Goldens refreshed with
     `make update-ridl-test-golden-examples`.
4. **Schema model**: `errorFields` and per-error `details` in `schema/`, with type
   resolution and validation. Extend `tests/schema/test.ridl` with both kinds.
   - Verify: `make generate`. `tests/schema/test.gen.json` shows only the new keys.
5. **Go generator**: global fields on the base, `<Error>Error` types with `Details`, `WithDetails`, `As`,
   server body, client decode, streaming wrapper.
   - Verify: `tests/server` returns `requestId` + `issues`. `tests/client` reads them via
     `errors.As`, over plain JSON and over a stream.
6. **TypeScript generator**: properties on `WebrpcError` and on the error subclasses,
   client decode and server encode.
   - Verify: the interop suite in `make test` passes with the extended schema.
7. **OpenAPI generator**: error schemas as above.
   - Verify: generated `openapi.yaml` passes the existing OpenAPI validation.
8. **Docs**: wire format section in `README.md`, RIDL syntax in `skills/webrpc/SKILL.md`,
   a migration note for `==` and the rename.
   - Verify: `make generate && make diff` is clean.

## Out of scope

- Generators for javascript, kotlin, dart, swift, csharp and python. They ignore the
  fields, which stays wire-compatible. Each gets its own follow-up PR.
- Per-method error fields.

## Open questions

1. `WithDetails` called with the details of another error does not compile: it exists
   only on the error's own type.
