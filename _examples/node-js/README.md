# node-js

A webrpc server and client in plain JavaScript, with no dependencies.

The generated `serveExampleRpc(service, ctx, request)` takes a web-standard
`Request` and returns a `Response`, or `null` when the path is not one of the
service's methods. [server.mjs](./server.mjs) hosts it on `node:http`; the same
call works from an express route, `Bun.serve` or `Deno.serve`.

```
make generate    # server.gen.mjs and client.gen.mjs from service.ridl
make run-server  # http://localhost:4242
make run-client  # in another terminal
make test        # server and client in one process
```
