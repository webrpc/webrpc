# webrpc golang-acl example

Authentication and per-method access control (ACL) for a Go webrpc server using `chi` and `go-chi/jwtauth`.

## How it works

The generated Go server is a standard `http.Handler`, so auth and ACLs live in ordinary HTTP middleware in front of it rather than as `token: string` parameters on every RIDL method:

1. **JWT verification** (`jwtauth.Verifier`): parses and verifies `Authorization: Bearer <jwt>` when present.
2. **Session middleware** (`session.go`): maps verified claims to a `Session{Type, UserID, Email}` on `r.Context()`. A missing `Authorization` header becomes `SessionPublic`; any present header that fails verification (empty `Bearer`, malformed, expired, bad signature) is rejected with `401 Unauthorized` (with `WWW-Authenticate: Bearer`) rather than downgraded to public. Valid tokens are also checked against the user store so banned or deleted accounts are rejected immediately instead of waiting for JWT expiry.
3. **ACL middleware** (`acl.go`): resolves the target service and method from `r.URL.Path` using the generated `proto.WebrpcMethods()` table (no manual path parsing), checks the `rpcACL` bitmask table, and answers `401 Unauthorized` (public caller) or `403 PermissionDenied` (authenticated caller without permission). Methods missing from `rpcACL` are denied by default, and `ValidateACL()` checks `proto.WebRPCServices` at startup and in tests so a new method cannot ship accidentally open.
4. **Fine-grained checks in handlers** (`rpc.go`): handlers read `SessionFromContext(ctx)` for resource-level rules, such as `Store.ListOrders` allowing users to read only their own orders while admins can read anyone's.

## Running the example

Start the server (binds to `127.0.0.1:4242` by default; override with `-addr`). Set `JWT_SECRET` in the environment to use your own signing key — if unset, the server logs a warning and falls back to a built-in dev-only secret:

```bash
cd _examples/golang-acl
make run
```

In another terminal, mint dev JWTs with `-token` (uses `JWT_SECRET` if set):

```bash
USER_TOKEN=$(go run . -token=user)
ADMIN_TOKEN=$(go run . -token=admin)
```

Call public, user, and admin endpoints with `curl`:

```bash
# Public method (no token needed) -> 200
curl -s -X POST http://localhost:4242/v1/Store/ListProducts \
  -H 'Content-Type: application/json' -d '{}'

# User method without a token -> 401 Unauthorized
curl -s -X POST http://localhost:4242/v1/Store/GetProfile \
  -H 'Content-Type: application/json' -d '{}'

# User method with a user token -> 200
curl -s -X POST http://localhost:4242/v1/Store/GetProfile \
  -H 'Content-Type: application/json' \
  -H "Authorization: Bearer $USER_TOKEN" -d '{}'

# Fine-grained check: user-1 asking for user-2's orders -> 403 PermissionDenied
curl -s -X POST http://localhost:4242/v1/Store/ListOrders \
  -H 'Content-Type: application/json' \
  -H "Authorization: Bearer $USER_TOKEN" -d '{"userId":"user-2"}'

# Admin method with a user token -> 403 PermissionDenied
curl -s -X POST http://localhost:4242/v1/Admin/ListUsers \
  -H 'Content-Type: application/json' \
  -H "Authorization: Bearer $USER_TOKEN" -d '{}'

# Admin method with an admin token -> 200
curl -s -X POST http://localhost:4242/v1/Admin/ListUsers \
  -H 'Content-Type: application/json' \
  -H "Authorization: Bearer $ADMIN_TOKEN" -d '{}'
```

## Clients

- **Go**: attach the header per call with `proto.WithHTTPRequestHeaders`:
  ```go
  ctx, _ := proto.WithHTTPRequestHeaders(ctx, http.Header{
      "Authorization": {"Bearer " + jwt},
  })
  user, err := storeClient.GetProfile(ctx)
  ```
  Or wrap `http.Client`'s `RoundTripper` to add `Authorization` automatically.
- **TypeScript**: pass a `fetch` wrapper when constructing the client that injects the `Authorization` header on every request.

## Variant: ACL in the schema

Instead of a Go map (`rpcACL`), you can attach method annotations in RIDL (for example `+ @auth = admin`) and read them in `ACLMiddleware` via `m.Annotation("auth")`. That keeps the policy next to each method declaration, at the trade-off of exposing access-control metadata in the public schema.

## Testing

```bash
make test
```
