# python-frameworks

A webrpc service hosted by Python web frameworks, and called with async
transports. [example.ridl](./example.ridl) is generated with
`-target=python -client -server` into [example_gen.py](./example_gen.py),
which imports no framework; the frameworks are for this folder only
([requirements.txt](./requirements.txt)). Requires Python 3.13+.

| File | Shows |
| --- | --- |
| [service.py](./service.py) | the Greeter service, sync and async, with the `Count` stream as a generator and the `Echo` file method |
| [fastapi_app.py](./fastapi_app.py) | `asgi_app` mounted at `/api` with `app.mount` |
| [flask_app.py](./flask_app.py) | `wsgi_app` mounted at `/api` with `DispatcherMiddleware`, and a view at `/rpc/` calling `server.handle` |
| [django_app.py](./django_app.py) | the same two for Django, in one file with its settings |
| [transports.py](./transports.py) | `Transport`s over httpx and requests, `AsyncTransport`s over httpx and aiohttp, each returning a live body for streams |
| [test_frameworks.py](./test_frameworks.py) | each app over HTTP, called by the generated clients |

```sh
python3 -m venv .venv && .venv/bin/pip install -r requirements.txt
make generate                     # regenerate example_gen.py
make test PYTHON=.venv/bin/python # ruff and the smoke tests
.venv/bin/uvicorn fastapi_app:app # or: .venv/bin/flask --app flask_app run, .venv/bin/python django_app.py
```

Mount or view:

- A **mount** serves the service below a path, outside the framework's
  router. Middleware that wraps the whole app still applies (FastAPI's
  `app.add_middleware`), but nothing tied to routes does: FastAPI
  dependencies, Flask's request hooks and sessions, and Django's middleware,
  which runs inside the app the mount sits in front of. `on_request`
  applies either way.
- A **view** runs inside the router, so those apply. It builds an
  `HTTPRequest` from the framework's request, with the path encoded again,
  calls `preflight`, reads at most `max_body_size + 1` bytes, and returns
  the `HTTPResponse` as the framework's response. For a stream method,
  `response.stream` is set: Flask's `Response` and Django's
  `StreamingHttpResponse` send it line by line and close it when the
  client leaves. A mount needs nothing more: `wsgi_app` and `asgi_app`
  stream on their own.
- Django's view is `csrf_exempt`, as webrpc clients send no CSRF token.
  That is right only for a bearer token or an API key header; calls
  authenticated by the session cookie need CSRF protection.

See the [generator's README](../../gen/python/README.md#frameworks).
