# REST routes in every target

## Summary

REST routes (`+ GET /users/{id}`) work in the golang, typescript, javascript, python and
rust targets, and in the csharp client. The kotlin, dart and swift clients and the openapi
target exit with an error on any routed method. This plan closes that gap, so one schema with
routes generates for every target, and proves it with interop tests against the Go reference
server (`webrpc-test -server -rest`).

## User-flow and API impact

- Schema authors: no RIDL change. Routed schemas now generate for kotlin, dart, swift and openapi.
- Client users (kotlin, dart, swift): method signatures stay the same. The generated client
  calls the canonical route instead of `POST /rpc/...`.
  Exception: in dart, optional arguments of routed methods become nullable positional arguments.
  Dart also now maps `bigint` to `BigInt` and drops only `json = -` fields, which fixes routeless schemas that
  previously failed or generated invalid Dart.
- OpenAPI consumers: routed methods appear under their real verb and path.
- Schemas without routes: generated output is byte-identical to master in every target.

## API shape

No schema-model or RIDL change. Targets reuse the existing template helpers
(`MethodHasRoute`, `MethodCanonicalRoute`, `RouteHasBody`, `RoutePath`, `RouteParams`,
`RouteSuccessCodes`, `MethodHasEmptyResponse`).

Client wire behaviour, the same as the csharp client (`gen/csharp/client.go.tmpl`):
- Call only the canonical (first) route: `{baseUrl}{basepath}{path}`.
- `{param}` path segments: percent-encoded field value. `bigint` as decimal digits.
- `GET`/`DELETE`: the other non-hidden fields go into the query string, by wire name.
  Optional fields left unset are omitted. Lists repeat the key.
- `POST`/`PUT`/`PATCH`/`QUERY`: the JSON body, exactly as the RPC request body.
- Any status in the method's success set is success. `204`/`205` mean an empty response.
- Errors: the same `WebrpcError` decoding as RPC calls.

OpenAPI (`gen/openapi`):
- A routed method is emitted once per route, as `paths["{basepath}{path}"][verb]`.
- Path params: `in: path`, required. GET/DELETE fields: `in: query`. Others: `requestBody`.
- One response per success code. 204/205 have no content. Error responses as today.
- `operationId` stays `{Service}-{Method}` for the canonical route. Alias routes add a suffix.

## Steps

1. **kotlin client.** Implement routes in `gen/kotlin`; drop the hard error.
   Verify: `go test ./gen/ -run Kotlin` passes; a routed schema generates and compiles.
2. **dart client.** Implement routes in `gen/dart`; drop the hard error.
   Verify: `go test ./gen/ -run Dart` passes; a routed schema generates and analyzes clean.
3. **swift client.** Implement routes in `gen/swift`; drop the hard error.
   Verify: `go test ./gen/ -run Swift` passes; a routed schema generates and compiles.
4. **openapi.** Emit routed methods as above; drop the hard error.
   Verify: `go test ./gen/ -run OpenAPI` passes; the output validates as OpenAPI 3.
5. **Interop harnesses.** `tests/interop-kotlin`, `tests/interop-dart`, `tests/interop-swift`:
   each runs its generated client against `webrpc-test -server -rest` (the `TestApiRest` suite),
   in the style of `tests/interop-csharp/test.sh`.
   Verify: each `test.sh` passes locally (kotlin and dart may run in Docker).
6. **CI.** One job per new harness in `.github/workflows/ci.yml`.
   Verify: all CI jobs green on the PR.
7. **Docs.** Update the target-support lines in `skills/webrpc/SKILL.md`, `README.md` and each
   target README.
   Verify: no doc still says kotlin, dart, swift or openapi reject routes.
8. **Zero diff.** `make generate && make diff` shows changes only in routed fixtures.
   Verify: `make test` passes.

## Out of scope

- Server generation for kotlin, dart, swift and csharp. They have no server target today.
- Streaming or file-upload methods with routes in targets that lack those features for RPC.
- Strict-decode opt-in for REST bodies (#530).
