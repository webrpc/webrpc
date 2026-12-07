"""Async in process: the async client over handle_async, async and sync
services and hooks under handle_async, cancellation, and asgi_app with
synthetic ASGI scopes. Uses test.gen.py (TestApiRest, TestApi)."""
import asyncio
import functools
import json
import logging
import threading
import unittest
import weakref
from wsgiref.simple_server import WSGIRequestHandler, make_server

from common import api, asynced
from rest_service import TestApiRestImpl
from test_rest import JSON, run_client_suite


class Blocking:
    """The calls of an async client, made synchronously on one event loop, so
    the sync client suite runs unchanged against it."""

    def __init__(self, runner, client):
        self._runner = runner
        self._client = client

    def __getattr__(self, name):
        method = getattr(self._client, name)
        return lambda *args, **kwargs: self._runner.run(method(*args, **kwargs))


def run(coroutine):
    return asyncio.run(coroutine)


class AsyncClientServerTest(unittest.TestCase):
    def suite(self, service):
        server = api.TestApiRestServer(service)
        with asyncio.Runner() as runner:
            client = api.AsyncTestApiRestClient("http://test", server.handle_async)
            run_client_suite(Blocking(runner, client))

    def test_async_service(self):
        self.suite(asynced(TestApiRestImpl()))

    def test_sync_service_in_threads(self):
        threads = set()

        class Recording(TestApiRestImpl):
            def get_child(self, ctx, id, child_id):
                threads.add(threading.get_ident())
                return super().get_child(ctx, id, child_id)

        self.suite(Recording())
        self.assertNotIn(threading.get_ident(), threads)

    def test_sync_decorator_returning_a_coroutine(self):
        def logged(method):
            @functools.wraps(method)
            def wrapper(*args):
                return method(*args)  # a coroutine: handle_async awaits it

            return wrapper

        class Service(TestApiRestImpl):
            @logged
            async def get_child(self, ctx, id, child_id):
                await asyncio.sleep(0)
                return f"decorated {id}/{child_id}"

        server = api.TestApiRestServer(Service())
        client = api.AsyncTestApiRestClient("http://test", server.handle_async)
        self.assertEqual(run(client.get_child(1, 2)), "decorated 1/2")

    def test_hooks(self):
        seen = []

        async def on_request(ctx):
            await asyncio.sleep(0)
            if ctx.headers.get("authorization") != "Bearer t":
                raise api.WebrpcBadRequest("no token")
            ctx.state["user"] = "u1"

        def on_error(ctx, err):  # a sync hook runs in a thread
            seen.append((ctx.method, type(err).__name__))

        class Service(TestApiRestImpl):
            async def get_child(self, ctx, id, child_id):
                return ctx.state["user"]

        server = api.TestApiRestServer(Service(), on_request=on_request, on_error=on_error)
        self.assertEqual(run(api.AsyncTestApiRestClient("http://test", server.handle_async, headers={"Authorization": "Bearer t"}).get_child(1, 2)), "u1")
        with self.assertRaises(api.WebrpcBadRequest):
            run(api.AsyncTestApiRestClient("http://test", server.handle_async).get_child(1, 2))
        self.assertEqual(seen, [("GetChild", "WebrpcBadRequest")])

        async def failing_on_error(ctx, err):
            raise RuntimeError("hook bug")

        server = api.TestApiRestServer(Service(), on_request=on_request, on_error=failing_on_error)
        with self.assertLogs("test_gen", logging.ERROR) as logs:
            response = run(server.handle_async(api.HTTPRequest("GET", "/rpc/items/1/children/2")))
        self.assertEqual(response.status, 400)
        self.assertIn("on_error raised an exception", logs.output[0])

    def test_exception_is_500(self):
        class Service(TestApiRestImpl):
            async def get_child(self, ctx, id, child_id):
                return {}["secret"]

        server = api.TestApiRestServer(Service())
        with self.assertLogs("test_gen", logging.ERROR):
            response = run(server.handle_async(api.HTTPRequest("GET", "/rpc/items/1/children/2")))
        self.assertEqual((response.status, json.loads(response.body)["error"]), (500, "WebrpcServerPanic"))
        self.assertNotIn(b"secret", response.body)

    def test_async_method_under_sync_handle(self):
        class Service(TestApiRestImpl):
            async def get_child(self, ctx, id, child_id):
                return "never"

        server = api.TestApiRestServer(Service())
        with self.assertLogs("test_gen", logging.ERROR) as logs:
            response = server.handle(api.HTTPRequest("GET", "/rpc/items/1/children/2"))
        self.assertEqual((response.status, json.loads(response.body)["error"]), (500, "WebrpcServerPanic"))
        self.assertIn("TestApiRest.GetChild is async: serve it with handle_async or asgi_app", "\n".join(logs.output))

    def test_cancellation_propagates(self):
        started = asyncio.Event()
        errors = []

        class Service(TestApiRestImpl):
            async def get_child(self, ctx, id, child_id):
                started.set()
                await asyncio.Event().wait()

        server = api.TestApiRestServer(Service(), on_error=lambda ctx, err: errors.append(err))

        async def main():
            task = asyncio.create_task(server.handle_async(api.HTTPRequest("GET", "/rpc/items/1/children/2")))
            await started.wait()
            task.cancel()
            with self.assertRaises(asyncio.CancelledError):
                await task

        run(main())
        self.assertEqual(errors, [])

    def test_client_cancellation(self):
        async def never(request):
            await asyncio.Event().wait()

        async def main():
            task = asyncio.create_task(api.AsyncTestApiRestClient("http://test", never).get_child(1, 2))
            await asyncio.sleep(0)
            task.cancel()
            with self.assertRaises(asyncio.CancelledError):
                await task

        run(main())

    def test_transport_failure(self):
        async def broken(request):
            raise OSError("connection refused")

        with self.assertRaises(api.WebrpcRequestFailed) as caught:
            run(api.AsyncTestApiRestClient("http://test", broken).get_child(1, 2))
        self.assertIsInstance(caught.exception.__cause__, OSError)

    def test_default_transport(self):
        server = api.TestApiRestServer(TestApiRestImpl())
        httpd = make_server("127.0.0.1", 0, api.wsgi_app(server), handler_class=QuietHandler)
        threading.Thread(target=httpd.serve_forever, daemon=True).start()
        self.addCleanup(httpd.server_close)
        self.addCleanup(httpd.shutdown)
        client = api.AsyncTestApiRestClient(f"http://127.0.0.1:{httpd.server_address[1]}")

        async def main():
            return await asyncio.gather(*(client.get_child(i, i + 1) for i in range(5)))

        self.assertEqual(run(main()), [f"/items/{i}/children/{i + 1}" for i in range(5)])


class QuietHandler(WSGIRequestHandler):
    def log_message(self, *args):
        pass


def _server():
    server = api.TestApiRestServer(TestApiRestImpl())
    response = server.handle(api.HTTPRequest("POST", "/rpc/items", JSON, b'{"item":{"id":7,"name":"seven"}}'))
    assert response.status == 201, response
    return server


async def asgi(app, method, path, *, root="", raw=None, query=b"", headers=(), chunks=(b"",), disconnect=False):
    """Calls an ASGI app with one http scope; the sent messages, or None when it sent nothing."""
    received = [{"type": "http.request", "body": chunk, "more_body": i < len(chunks) - 1} for i, chunk in enumerate(chunks)]
    if disconnect:
        received = [{"type": "http.disconnect"}]
    sent = []

    async def receive():
        return received.pop(0) if received else {"type": "http.disconnect"}

    async def send(message):
        sent.append(message)

    scope = {"type": "http", "asgi": {"version": "3.0"}, "http_version": "1.1", "method": method, "scheme": "http", "path": path, "root_path": root, "query_string": query, "headers": list(headers)}
    if raw is not None:
        scope["raw_path"] = raw
    await app(scope, receive, send)
    if not sent:
        return None
    start, body = sent
    return start["status"], {name.decode(): value.decode() for name, value in start["headers"]}, body["body"].decode()


def cause(body):
    return json.loads(body)["cause"]


class AsgiTest(unittest.TestCase):
    def setUp(self):
        self.server = _server()
        self.app = api.asgi_app(self.server)

    def call(self, *args, **kwargs):
        return run(asgi(self.app, *args, **kwargs))

    def test_paths(self):
        self.assertEqual(self.call("GET", "/rpc/items/7")[2], '{"item":{"id":7,"name":"seven"}}')
        # root_path, with the path including it (Starlette, uvicorn) or not.
        for path in ("/api/rpc/items/7", "/rpc/items/7"):
            for raw in (None, b"/api/rpc/items/7"):
                self.assertEqual(self.call("GET", path, root="/api", raw=raw)[0], 200, (path, raw))
        # A proxy that strips the mount point: raw_path without root_path.
        self.assertEqual(self.call("GET", "/rpc/items/7", root="/api", raw=b"/rpc/items/7")[0], 200)
        # The mount point is matched by whole segments.
        self.assertEqual(self.call("GET", "/api2/rpc/items/7", root="/api")[0], 404)
        # raw_path keeps "%2F" in a segment; without it the decoded path is encoded again.
        status, _, body = self.call("GET", "/rpc/items/a/b%41", raw=b"/rpc/items/a%2Fb%2541")
        self.assertEqual((status, cause(body)), (400, "invalid path param 'id': \"a/b%41\" is not a valid uint64"))
        status, _, body = self.call("GET", "/rpc/items/100%")
        self.assertEqual((status, cause(body)), (400, "invalid path param 'id': \"100%\" is not a valid uint64"))
        self.assertEqual(self.call("GET", "/rpc/items/a/b")[0], 404)  # no raw_path: "/" is a separator
        status, _, body = self.call("GET", "/rpc/items/é", raw=b"/rpc/items/%C3%A9")
        self.assertEqual((status, cause(body)), (400, "invalid path param 'id': \"é\" is not a valid uint64"))
        # A raw_path that disagrees with path is ignored.
        self.assertEqual(self.call("GET", "/rpc/items/7", raw=b"/other/7")[0], 200)
        status, _, body = self.call("GET", "/rpc/items", query=b"limit=2&tags=a&tags=b")
        self.assertIn("tags=[a b] limit=2", body)

    def test_headers(self):
        seen = {}

        def on_request(ctx):
            seen.update(ctx.headers)
            ctx.response_headers["X-Request"] = "1"

        app = api.asgi_app(api.TestApiRestServer(TestApiRestImpl(), on_request=on_request))
        headers = [(b"Cookie", b"a=1"), (b"cookie", b"b=2"), (b"x-tag", b"x"), (b"X-Tag", b"y")]
        status, response_headers, _ = run(asgi(app, "POST", "/rpc/items/reset", headers=headers))
        self.assertEqual((status, seen["cookie"], seen["x-tag"]), (200, "a=1; b=2", "x, y"))
        self.assertEqual(response_headers["x-request"], "1")
        self.assertEqual(response_headers["content-type"], "application/json")

    def test_body(self):
        chunks = (b'{"item":{"id":8,', b'"name":"eight"}}')
        status, _, body = self.call("POST", "/rpc/items", headers=[(b"content-type", b"application/json")], chunks=chunks)
        self.assertEqual((status, json.loads(body)), (201, {"item": {"id": 8, "name": "eight"}}))
        self.server.max_body_size = 10
        status, _, body = self.call("POST", "/rpc/items", headers=[(b"content-type", b"application/json")], chunks=(b"x" * 8, b"x" * 8, b"x" * 8))
        self.assertEqual((status, cause(body)), (400, "request body too large"))
        # A declared length over the limit is refused unread.
        status, _, body = self.call("POST", "/rpc/items", headers=[(b"content-type", b"application/json"), (b"content-length", b"99")], disconnect=True)
        self.assertEqual((status, cause(body)), (400, "request body too large"))

    def test_body_frame_over_the_limit(self):
        # One frame far over max_body_size: 11 bytes reach handle_async, and the
        # frame itself is no longer referenced while the request is served.
        self.server.max_body_size = 10

        class Message(dict):  # a dict that a weakref can point to
            pass

        frames = [Message(type="http.request", body=b"x" * 1_000_000, more_body=False)]
        frame = weakref.ref(frames[0])
        seen = []
        handle_async = self.server.handle_async

        async def recording(request):
            seen.append((len(request.body), frame() is None))
            return await handle_async(request)

        async def receive():
            return frames.pop()

        sent = []

        async def send(message):
            sent.append(message)

        scope = {"type": "http", "method": "POST", "path": "/rpc/items", "root_path": "", "query_string": b"", "headers": [(b"content-type", b"application/json")]}
        self.server.handle_async = recording
        run(self.app(scope, receive, send))
        self.assertEqual((sent[0]["status"], cause(sent[1]["body"]), seen), (400, "request body too large", [(11, True)]))

    def test_preflight_hooks(self):
        loop_thread = threading.get_ident()
        threads = []

        async def on_error(ctx, err):
            await asyncio.sleep(0)
            ctx.response_headers["X-Error"] = type(err).__name__

        def sync_on_error(ctx, err):
            threads.append(threading.get_ident())

        app = api.asgi_app(api.TestApiRestServer(TestApiRestImpl(), on_error=on_error))
        status, headers, _ = run(asgi(app, "POST", "/rpc/nope", disconnect=True))
        self.assertEqual((status, headers.get("x-error")), (404, "WebrpcBadRoute"))
        app = api.asgi_app(api.TestApiRestServer(TestApiRestImpl(), on_error=sync_on_error))
        self.assertEqual(run(asgi(app, "POST", "/rpc/nope", disconnect=True))[0], 404)
        self.assertEqual(len(threads), 1)
        self.assertNotEqual(threads[0], loop_thread)

    def test_disconnect(self):
        self.assertIsNone(self.call("POST", "/rpc/items", headers=[(b"content-type", b"application/json")], disconnect=True))

    def test_bodyless(self):
        status, headers, body = self.call("DELETE", "/rpc/items/7")
        self.assertEqual((status, body), (204, ""))
        self.assertNotIn("content-length", headers)
        self.assertNotIn("content-type", headers)
        _server_head = _server()
        status, headers, body = run(asgi(api.asgi_app(_server_head), "HEAD", "/rpc/items/7"))
        self.assertEqual((status, body, headers["content-type"]), (200, "", "application/json"))
        self.assertNotIn("content-length", headers)

    def test_several_servers(self):
        class Empty:
            def get_empty(self, ctx):
                return None

        app = api.asgi_app(api.TestApiRestServer(TestApiRestImpl()), api.TestApiServer(Empty()))
        self.assertEqual(run(asgi(app, "POST", "/rpc/TestApi/GetEmpty", headers=[(b"content-type", b"application/json")]))[0], 200)
        self.assertEqual(run(asgi(app, "POST", "/rpc/nope"))[0], 404)

    def test_other_scopes(self):
        async def main():
            with self.assertRaises(RuntimeError):
                await self.app({"type": "lifespan"}, None, None)

        run(main())
        with self.assertRaises(ValueError):
            api.asgi_app()


if __name__ == "__main__":
    unittest.main()
