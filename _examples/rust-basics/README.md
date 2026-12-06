# rust-basics

A webrpc server and client in Rust: [example.ridl](./example.ridl) (the
[golang-basics](../golang-basics) schema) generated with `-target=rust`,
implemented in [src/lib.rs](./src/lib.rs) and served by axum in
[src/main.rs](./src/main.rs). [tests/example.rs](./tests/example.rs) calls it
with the generated client.

```sh
make generate   # regenerate src/example.gen.rs
make run        # serve on 127.0.0.1:4242, or on $PORT
make test       # cargo fmt --check, clippy, and the client against the server
```

```sh
curl -X POST -H 'Content-Type: application/json' \
  -d '{"userId":12,"prefs":{}}' http://localhost:4242/v1/Example/GetUserV2
```

## Files

`UploadAvatar` takes a `file` inside its request struct, so it is a
`multipart/form-data` request: a `json` part with the other fields, then a
part named `avatar`. The generated server needs the `multer` and
`futures-core` dependencies for it, as listed in the header of
[src/example.gen.rs](./src/example.gen.rs).

```sh
curl -F 'json={"userId":7}' -F 'avatar=@me.png;type=image/png' \
  http://localhost:4242/v1/Example/UploadAvatar
curl -o avatar.png -D - -H 'Content-Type: application/json' \
  -d '{"userId":7}' http://localhost:4242/v1/Example/DownloadAvatar
```

The avatar is the method's only file and is not a `[]file`, so the server
streams it: the handler runs as soon as the avatar part's headers arrive, and
`avatar.body` reads the rest of the request as it comes in. A body that
breaks off, or grows past `max_body_size` (32 MiB unless raised with
`ServerOptions`, as `router_with_options` does), is then an error from
`chunk()` or `bytes()`, not a `400` before the handler runs, so read the
file to its end before acting on it. A method with several files or a
`[]file` gets them read into memory before its handler runs.

`DownloadAvatar` returns a `file`: the response body is the raw file, and
its name, content type and size go in the `Content-Disposition`,
`Content-Type` and `Content-Length` headers.
