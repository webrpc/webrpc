# rust-basics

A webrpc server and client in Rust: [example.ridl](./example.ridl) (the
[golang-basics](../golang-basics) schema without its file methods) generated
with `-target=rust`, implemented in [src/lib.rs](./src/lib.rs) and served by
axum in [src/main.rs](./src/main.rs). [tests/example.rs](./tests/example.rs)
calls it with the generated client.

```sh
make generate   # regenerate src/example.gen.rs
make run        # serve on :4242, or on $PORT
make test       # cargo fmt --check, clippy, and the client against the server
```

```sh
curl -X POST -H 'Content-Type: application/json' \
  -d '{"userId":12,"prefs":{}}' http://localhost:4242/v1/Example/GetUserV2
```
