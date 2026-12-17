# Typed error fields and details

Issue: [webrpc#414](https://github.com/webrpc/webrpc/issues/414), RIDL shape from
[this comment](https://github.com/webrpc/webrpc/issues/414#issuecomment-7039100772).

## Summary

webrpc errors can carry typed, schema-defined fields:

- **Global fields** live in a bare `error` block. Every error carries them, including the
  built-in `Webrpc*` errors. Example: `requestId`.
- **Error details** are indented under one error. Only that error carries them.
  Example: `issues` on `InvalidPayload`.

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
  - issues: []ErrorIssue

struct ErrorIssue
  - code: string
  - field?: string
  - message: string
```

- Field lines use the struct field grammar: `- name: type`, `?` for optional, `+ meta` lines.
- At most one bare `error` block per schema, imports included.
- Reserved field names: `error`, `code`, `msg`, `cause`, `status`, `name`, `message`.
- Reserved Go members, since they collide with `WebrpcError`: `Error`, `Is`, `Unwrap`,
  `WithCause`, `WithCausef`, `StackFrames`, `As`, `WithDetails`, `MarshalJSON`,
  `UnmarshalJSON`, `Name`, `Code`, `Message`, `Cause`, `HTTPStatus`. The check uses the
  Go name after the `Id` to `ID` rule, and `go.field.name` overrides it.
- A detail must not reuse a global field's name.
- Two errors may declare details with the same name and different types.
- No schema type may be named `<Error>Details` for an error that has fields.

## Wire format

Fields sit flat next to the existing keys. Old clients ignore them.

```json
{
  "error": "InvalidPayload",
  "code": 1001,
  "msg": "Invalid payload",
  "status": 400,
  "requestId": "req-123",
  "issues": [{ "code": "required", "field": "email", "message": "is required" }]
}
```

- Required fields are always sent. Optional fields use `omitempty`.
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
+        { "name": "issues", "type": "[]ErrorIssue", "optional": false }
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
	details    ErrorDetails
}

// Deprecated: use WebrpcError.
//
//go:fix inline
type WebRPCError = WebrpcError

// Sentinels never change type, whatever the schema adds later.
var ErrInvalidPayload = WebrpcError{Code: 1001, Name: "InvalidPayload", ...}

// One struct per error with fields. It implements error so errors.As can target it.
type InvalidPayloadDetails struct {
	Issues []ErrorIssue `json:"issues"`
}

func (e WebrpcError) WithDetails(d ErrorDetails) WebrpcError
func (e WebrpcError) As(target any) bool // fills *InvalidPayloadDetails etc.
```

Server:

```go
// Global fields: set once for every error.
rpc.OnError = func(r *http.Request, rpcErr *proto.WebrpcError) {
	rpcErr.RequestID = middleware.GetReqID(r.Context())
}

// Error details: set in the handler.
return nil, proto.ErrInvalidPayload.
	WithDetails(proto.InvalidPayloadDetails{Issues: issues}).
	WithCausef("decode body: %w", err)
```

Hand-written code writes errors through the server's method, so `OnError` runs:

```go
srv.RespondWithError(w, r, err)
```

The package-level `RespondWithError(w, err)` stays as a deprecated alias that skips `OnError`.

A sentinel returned without `WithDetails` omits the detail keys. The decoder and `errors.As` give zero details.

Client:

```go
if errors.Is(err, proto.ErrInvalidPayload) { ... }

var rpcErr proto.WebrpcError
if errors.As(err, &rpcErr) {
	log.Warn(rpcErr.Message, "requestId", rpcErr.RequestID)
}

var details proto.InvalidPayloadDetails
if errors.As(err, &details) {
	render(details.Issues)
}
```

Generated internals:

- `WebrpcError.MarshalJSON` flattens `details` next to the base keys.
- `WebrpcError.UnmarshalJSON` decodes the base, then the fields type matching `code`.
- `Is` uses `errors.As` instead of `target.(WebRPCError)`.

### Breaking changes (Go)

| User code | After | Fix |
|---|---|---|
| `err == proto.ErrX`, `switch err { case proto.ErrX: }` | compile error | `errors.Is(err, proto.ErrX)` |
| `WebrpcError` as a map key | compile error | key by `Code` |
| `proto.WebRPCError` | deprecated alias | `go fix ./...` (Go 1.26+) |

`errors.Is`, `errors.As`, `OnError` and returning sentinels keep working unchanged.

## TypeScript API

TypeScript already generates one subclass per error. Fields become properties:

```ts
export class WebrpcError extends Error {
  requestId: string
  // ...existing properties
}

export class InvalidPayloadError extends WebrpcError {
  issues: ErrorIssue[]
}
```

Client decode already picks the subclass by `code`. It now also copies the fields.
The TypeScript server encodes them flat on the error response.

## OpenAPI

- The shared error schema gains the global fields.
- Each error with fields gets its own schema: `allOf` the shared one plus its fields.
  Its name is `Error<Name>WithDetails`, e.g. `ErrorInvalidPayloadWithDetails`.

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
5. **Go generator**: global fields on the base, `<Error>Details` types, `WithDetails`, `As`,
   JSON marshal and unmarshal, streaming wrapper.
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
- A dedicated Go type per error (options C1/C2 in the design discussion).

## Open questions

1. `WithDetails` called with the details of another error, e.g.
   `ErrUnavailable.WithDetails(InvalidPayloadDetails{})`. Default: panic. It is a
   programming error and fails the first test that hits it.
