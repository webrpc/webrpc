# python-basics

A webrpc server and client in Python, with the standard library only:
[example.ridl](./example.ridl) generated with `-target=python` into
[example_gen.py](./example_gen.py), implemented in [service.py](./service.py),
served by `wsgiref` in [server.py](./server.py) and called by
[client.py](./client.py). [test_example.py](./test_example.py) runs the
clients against the services, in-process and over HTTP. Requires Python 3.13+.

```sh
make generate   # regenerate example_gen.py
make run        # serve on 127.0.0.1:4242, or on $PORT
python3 client.py http://127.0.0.1:4242
make test       # python3 -m unittest
```

```sh
curl -X POST -H 'Content-Type: application/json' -H 'X-Access-Key: example-key' \
  -d '{"userId":1}' http://127.0.0.1:4242/v1/Example/GetUserV2
```

- `server.py` serves the `Example` and `Admin` services from one WSGI app,
  `wsgi_app(ExampleServer(...), AdminServer(...))`. Any WSGI server can serve
  `server:app` instead of `wsgiref`, such as `gunicorn server:app`.
- The methods annotated with `@auth = X-Access-Key` need that header: the
  `authenticate` hook in `service.py` reads `ctx.annotations` and raises
  `Unauthorized` before the method runs.
- The client sends with `urllib.request`. See the
  [generator's README](../../gen/python/README.md#transports) to send with
  httpx or requests instead.
