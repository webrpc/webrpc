"""Smoke tests of the examples: each framework app served over HTTP, called by
the generated clients, with the default transport and those of transports.py."""

import json
import threading
import time
import unittest
import urllib.request
from collections.abc import Callable
from typing import Any
from wsgiref.simple_server import WSGIRequestHandler, make_server

import aiohttp
import httpx
import requests
import uvicorn

import django_app
import fastapi_app
import flask_app
from example_gen import AsyncGreeterClient, EmptyName, GreeterClient, WebrpcBadRoute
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
    while not server.started:
        time.sleep(0.01)

    def stop() -> None:
        server.should_exit = True
        thread.join()

    test.addCleanup(stop)
    return f"http://127.0.0.1:{server.servers[0].sockets[0].getsockname()[1]}"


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
        with self.assertRaises(WebrpcBadRoute):
            GreeterClient(base_url + "/api/nope").greet("Ann")

    def test_flask(self) -> None:
        base_url = serve_wsgi(self, flask_app.app)
        self.check(base_url)
        self.assertEqual(health(base_url), {"status": "ok"})

    def test_django(self) -> None:
        self.check(serve_wsgi(self, django_app.application))

    def test_sync_transports(self) -> None:
        base_url = serve_wsgi(self, flask_app.app)
        with httpx.Client(timeout=10) as client, requests.Session() as session:
            for transport in (httpx_transport(client), requests_transport(session)):
                greeter = GreeterClient(base_url + "/api", transport)
                self.assertEqual(greeter.greet("Ann"), "Hello, Ann!")
                with self.assertRaises(EmptyName):
                    greeter.greet("")


class FastAPITest(unittest.IsolatedAsyncioTestCase):
    """FastAPI: asgi_app mounted at /api under uvicorn, called over aiohttp and httpx."""

    def setUp(self) -> None:
        self.base_url = serve_asgi(self, fastapi_app.app)

    async def check(self, client: AsyncGreeterClient) -> None:
        self.assertEqual(await client.greet("Ann"), "Hello, Ann!")
        with self.assertRaises(EmptyName):
            await client.greet("")

    async def test_aiohttp(self) -> None:
        async with aiohttp.ClientSession() as session:
            await self.check(AsyncGreeterClient(self.base_url + "/api", aiohttp_transport(session)))

    async def test_httpx(self) -> None:
        async with httpx.AsyncClient() as client:
            await self.check(AsyncGreeterClient(self.base_url + "/api", httpx_async_transport(client)))

    def test_own_routes(self) -> None:
        self.assertEqual(health(self.base_url), {"status": "ok"})


if __name__ == "__main__":
    unittest.main()
