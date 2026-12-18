# webrpc golang-api-acl example

Authentication and per-method access control (ACL) for a Go webrpc API using `chi` and `go-chi/jwtauth`.

webrpc doesn't decide how you do auth. A generated server is just handlers and endpoints over plain HTTP, so authentication and access control are yours to design: JWTs, sessions, cookies, API keys, your own middleware or your framework's. webrpc gives you the hooks and stays out of the way.

This example shows one pattern that we use in practice and that works well: JWT sessions, roles from your user store, and one ACL table that every call is checked against. Take it as a starting point, not a rule. The [Auth and ACL guide](https://webrpc.io/docs/guides/auth-and-acl) walks through it step by step.

## How it works

Because a generated Go webrpc server is a standard `http.Handler`, authentication lives in HTTP middleware in front of it, and access control runs in the server's `OnRequest` hook, rather than as `token: string` parameters on every RIDL method:

1. **`VerifyToken`** (`rpc/auth.go`): verifies `Authorization: Bearer <jwt>` when present. A missing header passes through as anonymous; any present header that is empty, malformed, expired (`401 SessionExpired`), or invalid (`401 Unauthorized`) is rejected with `WWW-Authenticate: Bearer` rather than downgraded to public.
2. **`Session`** (`rpc/auth.go`): maps verified JWT claims to a `proto.SessionType` (`Public`, `User`, or `Admin`) and looks up the account in `UserStore` so banned or deleted accounts are rejected immediately instead of waiting for token expiry.
3. **`AccessControl`** (`rpc/auth.go`, `rpc/acl.go`), called from `OnRequest` (`rpc/rpc.go`): looks up the target method via the generated `proto.WebrpcMethods()` table (no path splitting), checks the caller's session against the `rpcMethodACL` bitfield table, and denies by default (`401` for public callers, `403` for authenticated callers without permission). `rpcMethodACL.Verify(proto.WebRPCServices)` runs at startup and in tests so a new method cannot ship accidentally open.
4. **Fine-grained checks in handlers** (`rpc/store.go`): handlers read `GetSessionType(ctx)` and `GetUser(ctx)` for resource-level rules, such as `Store.ListOrders` restricting users to their own orders while allowing admins to read any user's orders.

## File tour

- `proto/api.ridl` — `SessionType` enum, auth errors (`Unauthorized`, `PermissionDenied`, `SessionExpired`, `NotFound`), and `Store` / `Admin` services.
- `proto/api.gen.go` — generated Go server and client (`make generate`).
- `rpc/acl.go` — `SessionType` constants and the per-method `rpcMethodACL` table (one line per method).
- `rpc/auth.go` — inline `Config[T]`, `ACL` bitfield (`NewACL`/`And`/`Includes`), context helpers, and the `VerifyToken` / `Session` middlewares plus the `AccessControl` check.
- `rpc/rpc.go` — chi router, the `OnError` and `OnRequest` hooks passed in `proto.Options`, and generated webrpc handlers.
- `rpc/store.go`, `rpc/admin.go` — `Store` and `Admin` method implementations, including the fine-grained `ListOrders` ownership check.
- `rpc/acl_test.go` — `TestACLVerify`, full session × method matrix, ban check, and fine-grained ownership tests.
- `main.go` — CLI entrypoint (`-addr` defaults to `127.0.0.1:4242`, `-token=<user-id>` mints a dev JWT, `JWT_SECRET` env var).

## Running the example

Start the server (binds to `127.0.0.1:4242` by default; override with `-addr`). Set `JWT_SECRET` in the environment to use your own signing key — when unset, the server logs a warning and falls back to a built-in dev-only secret:

```bash
cd _examples/golang-api-acl
make run
```

In another terminal, mint dev JWTs with `-token=<user-id>` (roles come from the user store; uses `JWT_SECRET` if set):

```bash
cd _examples/golang-api-acl
USER_TOKEN=$(go run . -token=user-1)
ADMIN_TOKEN=$(go run . -token=admin-1)
```

Call public, user, and admin endpoints with `curl`:

```bash
# Public method (no token needed) -> 200
curl -s -X POST http://127.0.0.1:4242/v1/Store/ListProducts \
  -H 'Content-Type: application/json' -d '{}'

# User method without a token -> 401 Unauthorized
curl -s -X POST http://127.0.0.1:4242/v1/Store/GetProfile \
  -H 'Content-Type: application/json' -d '{}'

# User method with a user token -> 200
curl -s -X POST http://127.0.0.1:4242/v1/Store/GetProfile \
  -H 'Content-Type: application/json' \
  -H "Authorization: Bearer $USER_TOKEN" -d '{}'

# Fine-grained check: user-1 asking for user-2's orders -> 403 PermissionDenied
curl -s -X POST http://127.0.0.1:4242/v1/Store/ListOrders \
  -H 'Content-Type: application/json' \
  -H "Authorization: Bearer $USER_TOKEN" -d '{"userId":"user-2"}'

# Admin method with a user token -> 403 PermissionDenied
curl -s -X POST http://127.0.0.1:4242/v1/Admin/ListUsers \
  -H 'Content-Type: application/json' \
  -H "Authorization: Bearer $USER_TOKEN" -d '{}'

# Admin method with an admin token -> 200
curl -s -X POST http://127.0.0.1:4242/v1/Admin/ListUsers \
  -H 'Content-Type: application/json' \
  -H "Authorization: Bearer $ADMIN_TOKEN" -d '{}'
```

## Variant: ACL in the schema

Instead of a Go map (`rpcMethodACL`), you can attach method annotations in RIDL (for example `+ @auth = admin`) and read them in `AccessControl` via `m.Annotation("auth")`. That keeps the rule next to each method declaration, at the trade-off of putting access-control metadata in the public schema.

## Rate limits

Every API call is counted by a fixed-window limiter (`rpc/ratelimit.go`), keyed by user ID when the caller is authenticated and by remote IP otherwise. The default is 60 requests per minute. Change it with `New(secret, state, WithRateLimit(limit, window))`.

Global error fields carry the limit state, so the error body always has `requestId`, and `rateLimit` when the limiter ran:

```ridl
error
  - requestId: string
  - rateLimit?: RateLimit

struct RateLimit
  - limit: int        # requests per window
  - remaining: int
  - reset: int64      # unix seconds when the window resets
  - retryAfter?: int  # seconds, only when exhausted

error 1004 RateLimited "Too many requests" HTTP 429
```

Every response carries the [IETF draft](https://datatracker.ietf.org/doc/draft-ietf-httpapi-ratelimit-headers/) headers `RateLimit-Limit`, `RateLimit-Remaining`, and `RateLimit-Reset` (seconds until the window resets). A request over the limit gets `429`, `Retry-After`, and the handler never runs:

```json
{
  "error": "RateLimited",
  "code": 1004,
  "msg": "Too many requests",
  "status": 429,
  "requestId": "f3a1c2d4e5b6-000012",
  "rateLimit": {
    "limit": 60,
    "remaining": 0,
    "reset": 1797552120,
    "retryAfter": 37
  }
}
```

## Testing

```bash
make test
```
