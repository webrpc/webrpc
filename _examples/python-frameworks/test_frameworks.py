"""Smoke tests of the examples: each framework app served over HTTP, called by
the generated clients, with the default transport and those of transports.py."""

import io
import json
import threading
import time
import unittest
import urllib.request
from collections.abc import Callable, Iterator
from typing import Any
from wsgiref.simple_server import WSGIRequestHandler, make_server

import aiohttp
import httpx
import requests
import uvicorn
from werkzeug.exceptions import NotFound
from werkzeug.middleware.dispatcher import DispatcherMiddleware

import django_app
import fastapi_app
import flask_app
from example_gen import AsyncGreeterClient, EmptyName, GreeterClient, GreeterServer, RequestContext, WebrpcBadRequest, WebrpcBadResponse, WebrpcBadRoute, WebrpcFile
from service import Greeter
from transports import aiohttp_transport, httpx_async_transport, httpx_transport, requests_transport


class QuietHandler(WSGIRequestHandler):
    def log_message(self, format: str, *args: object) -> None:
        pass


def serve_wsgi(test: unittest.TestCase, app: Callable[..., Any]) -> str:
    httpd = make_server("127.0.0.1", 0, app, handler_class=QuietHandler)
    threading.Thread(target=httpd.serve_forever, daemon=True).start()
    test.addCleanup(httpd.server_close)
    test.addCleanup(httpd.shutdown)
    return f"http://127.0.0.1:{httpd.server_address[1]}"


def serve_asgi(test: unittest.TestCase, app: Any) -> str:
    server = uvicorn.Server(uvicorn.Config(app, host="127.0.0.1", port=0, log_level="warning"))
    thread = threading.Thread(target=server.run, daemon=True)
    thread.start()

    def stop() -> None:
        server.should_exit = True
        thread.join(timeout=10)

    test.addCleanup(stop)
    deadline = time.monotonic() + 10
    while not server.started:
        if not thread.is_alive() or time.monotonic() > deadline:
            raise RuntimeError("uvicorn did not start")
        time.sleep(0.01)
    return f"http://127.0.0.1:{server.servers[0].sockets[0].getsockname()[1]}"


def redirect(environ: dict[str, Any], start_response: Callable[..., Any]) -> list[bytes]:
    """A WSGI app answering 307 to the same path below /api."""
    start_response("307 Temporary Redirect", [("Location", "/api" + environ["PATH_INFO"]), ("Content-Length", "0")])
    return [b""]


class WatchedGreeter(Greeter):
    """Greeter, setting closed when a stream of count ends."""

    def __init__(self, closed: threading.Event) -> None:
        self._closed = closed

    def count(self, ctx: RequestContext, n: int) -> Iterator[int]:
        try:
            yield from super().count(ctx, n)
        finally:
            self._closed.set()


# A file with bytes outside UTF-8 and a name outside ASCII, to catch an encoding of either.
FILE = WebrpcFile(b"\x00\xffbinary\r\n--boundary", name="résumé.pdf", content_type="application/pdf")


def health(base_url: str) -> Any:
    with urllib.request.urlopen(base_url + "/health") as response:
        return json.load(response)


class WSGITest(unittest.TestCase):
    """Flask and Django: the mounted wsgi_app at /api and the view at /rpc/."""

    def check(self, base_url: str) -> None:
        for client in (GreeterClient(base_url + "/api"), GreeterClient(base_url)):
            self.assertEqual(client.greet("Ann"), "Hello, Ann!")
            with self.assertRaises(EmptyName):
                client.greet("")
            self.assertEqual(list(client.count(3)), [1, 2, 3])
            self.assertEqual(client.echo(FILE), FILE)
        with self.assertRaises(WebrpcBadRoute):
            GreeterClient(base_url + "/api/nope").greet("Ann")

    def check_body_limit(self, base_url: str, server: GreeterServer) -> None:
        # The view answers a body over max_body_size with the webrpc 400.
        limit = server.max_body_size
        server.max_body_size = 100
        self.addCleanup(setattr, server, "max_body_size", limit)
        with self.assertRaises(WebrpcBadRequest) as caught:
            GreeterClient(base_url).greet("x" * 200)
        self.assertEqual(caught.exception.cause, "request body too large")

    def test_flask(self) -> None:
        base_url = serve_wsgi(self, flask_app.app)
        self.check(base_url)
        self.assertEqual(health(base_url), {"status": "ok"})
        self.check_body_limit(base_url, flask_app.server)

    def test_flask_view_reads_no_oversized_body(self) -> None:
        # A declared length over max_body_size is answered without reading the body.
        body = io.BytesIO(b"x" * ((32 << 20) + 1))
        response = flask_app.app.test_client().post("/rpc/Greeter/Greet", input_stream=body, content_length=len(body.getvalue()), content_type="application/json")
        self.assertEqual((response.status_code, response.json["cause"] if response.json else None), (400, "request body too large"))
        self.assertEqual(body.tell(), 0)

    def test_django(self) -> None:
        base_url = serve_wsgi(self, django_app.application)
        self.check(base_url)
        # Over Django's 2.5 MiB DATA_UPLOAD_MAX_MEMORY_SIZE, under max_body_size.
        name = "x" * (3 << 20)
        self.assertEqual(GreeterClient(base_url).greet(name), f"Hello, {name}!")
        self.check_body_limit(base_url, django_app.server)

    def test_under_a_script_prefix(self) -> None:
        # Each app deployed at /app: the mount and the view serve below it.
        for app in (flask_app.app, django_app.application):
            self.check(serve_wsgi(self, DispatcherMiddleware(NotFound(), {"/app": app})) + "/app")

    def test_sync_transports(self) -> None:
        base_url = serve_wsgi(self, flask_app.app)
        service = flask_app.server._service
        self.addCleanup(setattr, flask_app.server, "_service", service)
        with httpx.Client(timeout=10) as client, requests.Session() as session:
            for transport in (httpx_transport(client), requests_transport(session)):
                closed = threading.Event()
                flask_app.server._service = WatchedGreeter(closed)
                greeter = GreeterClient(base_url + "/api", transport)
                self.assertEqual(greeter.greet("Ann"), "Hello, Ann!")
                with self.assertRaises(EmptyName):
                    greeter.greet("")
                self.assertEqual(list(greeter.count(3)), [1, 2, 3])
                self.assertEqual(greeter.echo(FILE), FILE)
                closed.clear()
                # An item arrives as it is sent, not after the body ends, and
                # leaving early releases the connection: the session goes on.
                with greeter.count(1_000_000) as numbers:
                    self.assertEqual(next(numbers), 1)
                    self.assertFalse(closed.is_set(), "the transport read the stream to its end")
                self.assertTrue(closed.wait(10))
                self.assertEqual(greeter.greet("Bo"), "Hello, Bo!")

    def test_views_close_a_stream_the_client_leaves(self) -> None:
        for app, server in ((flask_app.app, flask_app.server), (django_app.application, django_app.server)):
            closed = threading.Event()
            service = server._service
            server._service = WatchedGreeter(closed)
            self.addCleanup(setattr, server, "_service", service)
            # The view (/rpc), served by the framework, not the mounted wsgi_app.
            with GreeterClient(serve_wsgi(self, app)).count(1_000_000) as numbers:
                self.assertEqual(next(numbers), 1)
            self.assertTrue(closed.wait(10), app)


class FastAPITest(unittest.IsolatedAsyncioTestCase):
    """FastAPI: asgi_app mounted at /api under uvicorn, called over aiohttp and httpx."""

    def setUp(self) -> None:
        self.base_url = serve_asgi(self, fastapi_app.app)

    async def check(self, client: AsyncGreeterClient) -> None:
        self.assertEqual(await client.greet("Ann"), "Hello, Ann!")
        with self.assertRaises(EmptyName):
            await client.greet("")
        self.assertEqual([number async for number in client.count(3)], [1, 2, 3])
        self.assertEqual(await client.echo(FILE), FILE)
        # Leaving a stream early releases its connection: the session goes on.
        async with client.count(1_000_000) as numbers:
            self.assertEqual(await anext(numbers), 1)
        self.assertEqual(await client.greet("Bo"), "Hello, Bo!")

    async def test_default_transport(self) -> None:
        await self.check(AsyncGreeterClient(self.base_url + "/api"))

    async def test_aiohttp(self) -> None:
        async with aiohttp.ClientSession() as session:
            await self.check(AsyncGreeterClient(self.base_url + "/api", aiohttp_transport(session)))

    async def test_httpx(self) -> None:
        async with httpx.AsyncClient() as client:
            await self.check(AsyncGreeterClient(self.base_url + "/api", httpx_async_transport(client)))

    async def test_no_redirects(self) -> None:
        # A redirect is the response, refused by the client, not followed.
        base_url = serve_wsgi(self, DispatcherMiddleware(NotFound(), {"/moved": redirect, "/api": flask_app.app}))
        with httpx.Client() as client, requests.Session() as session:
            for transport in (httpx_transport(client), requests_transport(session)):
                with self.assertRaises(WebrpcBadResponse):
                    GreeterClient(base_url + "/moved", transport).greet("Ann")
        async with httpx.AsyncClient() as client, aiohttp.ClientSession() as session:
            for async_transport in (httpx_async_transport(client), aiohttp_transport(session)):
                with self.assertRaises(WebrpcBadResponse):
                    await AsyncGreeterClient(base_url + "/moved", async_transport).greet("Ann")

    def test_own_routes(self) -> None:
        self.assertEqual(health(self.base_url), {"status": "ok"})


if __name__ == "__main__":
    unittest.main()
