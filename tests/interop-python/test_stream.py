"""Output streams (../schema/stream.ridl): the generated clients and
servers in process, and against the Go fixture (../interop-rust/go/stream).

Usage:
  python test_stream.py                     in-process tests
  python test_stream.py client <url>        sync and async clients against a server
  python test_stream.py serve <port> [asgi] serve StreamImpl over WSGI, or AsyncStreamImpl over ASGI
"""
import asyncio
import concurrent.futures
import contextvars
import json
import sys
import threading
import time
import unittest
from socketserver import ThreadingMixIn
from wsgiref.simple_server import WSGIRequestHandler, WSGIServer, make_server

from stream_service import BASE_TIME, AsyncStreamImpl, StreamImpl, api, countdown_item, shape_item, shape_succinct_item


def expect(name, want, got):
    if want != got:
        raise AssertionError(f"{name}: want {want!r}, got {got!r}")


def expect_error(name, cls, cause, pull):
    try:
        got = pull()
    except cls as err:
        expect(f"{name} cause", cause, err.cause)
        return
    raise AssertionError(f"{name}: want {cls.__name__}, got {got!r}")


def run_client_suite(client):
    """What the Go fixture's client checks, with the sync client."""
    with client.countdown(3) as events:
        expect("Countdown(3)", [countdown_item(n) for n in (3, 2, 1)], list(events))
    expect("Countdown(0)", [], list(client.countdown(0)))
    watch = list(client.watch(api.WatchRequest(key="alpha", count=2)))
    expect("Watch", [api.WatchResponse(key="alpha", seq=1), api.WatchResponse(key="alpha", seq=2)], watch)
    events = client.countdown_fail(5)
    expect("CountdownFail first item", 5, next(events))
    expect_error("CountdownFail", api.CountdownFailed, "failed after 5", lambda: next(events))
    expect("CountdownFail after its error", [], list(events))
    expect("Pulse", [None, None, None], list(client.pulse(3)))
    events = client.fail_immediately()
    expect_error("FailImmediately", api.ImmediateFail, "failed before first item", lambda: next(events))
    expect("FailImmediately after its error", [], list(events))
    expect("NullList", [[], ["a", "b"]], list(client.null_list()))
    expect("StreamShapes", [shape_item(0), shape_item(1)], list(client.stream_shapes(2)))
    succinct = list(client.stream_shapes_succinct(api.StreamShapeQuery(count=2)))
    expect("StreamShapesSuccinct", [shape_succinct_item(0), shape_succinct_item(1)], succinct)


async def run_async_client_suite(client):
    """run_client_suite with the async client."""

    async def items(reader):
        return [item async for item in reader]

    async with client.countdown(3) as events:
        expect("Countdown(3)", [countdown_item(n) for n in (3, 2, 1)], await items(events))
    expect("Countdown(0)", [], await items(client.countdown(0)))
    watch = await items(client.watch(api.WatchRequest(key="alpha", count=2)))
    expect("Watch", [api.WatchResponse(key="alpha", seq=1), api.WatchResponse(key="alpha", seq=2)], watch)
    async with client.countdown_fail(5) as events:
        expect("CountdownFail first item", 5, await anext(events))
        try:
            await anext(events)
        except api.CountdownFailed as err:
            expect("CountdownFail cause", "failed after 5", err.cause)
        else:
            raise AssertionError("CountdownFail: want CountdownFailed")
        expect("CountdownFail after its error", [], await items(events))
    expect("Pulse", [None, None, None], await items(client.pulse(3)))
    try:
        await items(client.fail_immediately())
    except api.ImmediateFail as err:
        expect("FailImmediately cause", "failed before first item", err.cause)
    else:
        raise AssertionError("FailImmediately: want ImmediateFail")
    expect("NullList", [[], ["a", "b"]], await items(client.null_list()))
    expect("StreamShapes", [shape_item(0), shape_item(1)], await items(client.stream_shapes(2)))
    succinct = await items(client.stream_shapes_succinct(api.StreamShapeQuery(count=2)))
    expect("StreamShapesSuccinct", [shape_succinct_item(0), shape_succinct_item(1)], succinct)


class ThreadingWSGIServer(ThreadingMixIn, WSGIServer):
    daemon_threads = True


class QuietHandler(WSGIRequestHandler):
    def log_message(self, format, *args):
        pass


def serve(port, asgi):
    if asgi:
        import uvicorn

        app = api.asgi_app(api.StreamServer(AsyncStreamImpl()))
        uvicorn.run(app, host="127.0.0.1", port=port, log_level="warning", lifespan="off")
    else:
        app = api.wsgi_app(api.StreamServer(StreamImpl()))
        make_server("127.0.0.1", port, app, server_class=ThreadingWSGIServer, handler_class=QuietHandler).serve_forever()


BASE = "http://test"


def request(method, body):
    return api.HTTPRequest("POST", f"/rpc/Stream/{method}", {"content-type": "application/json"}, body)


def chunks(response):
    """The body of a live sync response, chunk by chunk, closed."""
    try:
        return list(response.stream)
    finally:
        response.stream.close()


async def chunks_async(response):
    try:
        return [chunk async for chunk in response.stream]
    finally:
        await response.stream.aclose()


def error_line(err):
    return b'{"webrpcError":' + api._json_dumps(err.to_dict()) + b"}\n"


class Scripted:
    """A live response body of given chunks; an Exception among them is raised. Counts close()."""

    def __init__(self, *chunks):
        self._chunks = iter(chunks)
        self.closed = 0

    def __iter__(self):
        return self

    def __next__(self):
        chunk = next(self._chunks)
        if isinstance(chunk, Exception):
            raise chunk
        return chunk

    def close(self):
        self.closed += 1


def scripted_client(*body, status=200, max_body_size=32 << 20):
    stream = Scripted(*body)
    client = api.StreamClient(BASE, lambda request: api.HTTPResponse(status, {}, stream=stream), max_body_size=max_body_size)
    return client, stream


async def _async_value(value):
    return value


class InProcessTest(unittest.TestCase):
    def test_sync_client_and_server(self):
        run_client_suite(api.StreamClient(BASE, api.StreamServer(StreamImpl()).handle))

    def test_async_client_and_async_service(self):
        asyncio.run(run_async_client_suite(api.AsyncStreamClient(BASE, api.StreamServer(AsyncStreamImpl()).handle_async)))

    def test_async_client_and_sync_service(self):
        asyncio.run(run_async_client_suite(api.AsyncStreamClient(BASE, api.StreamServer(StreamImpl()).handle_async)))

    def test_async_client_over_a_sync_transport_in_a_thread(self):
        transport = api._in_thread(api.StreamServer(StreamImpl()).handle)
        asyncio.run(run_async_client_suite(api.AsyncStreamClient(BASE, transport)))

    def test_decoder_message_is_cut(self):
        """A decoder's message in the cause is cut to its first 200 characters,
        and then the length of the whole message (#743)."""
        long = "\u00e9" * 1000
        client, _ = scripted_client(json.dumps({"n": 1, "at": long}).encode() + b"\n")
        with self.assertRaises(api.WebrpcBadResponse) as raised:
            next(client.countdown(1))
        message = str(raised.exception.__context__)
        self.assertIn(long, message)
        self.assertEqual(f"failed to decode stream item: {message[:200]}\u2026 ({len(message)} chars)", raised.exception.cause)
        self.assertIsNone(raised.exception.__cause__)

    def test_max_body_size(self):
        """A stream line over the client's max_body_size is a WebrpcBadResponse, and closes the stream."""
        client, stream = scripted_client(b"\n", b'{"n":1,"at":"2026-01-01T00:00:01Z"}\n', b'{"n":2,' + b" " * 64, max_body_size=40)
        reader = client.countdown(2)
        self.assertEqual(countdown_item(1), next(reader))
        with self.assertRaises(api.WebrpcBadResponse) as raised:
            next(reader)
        self.assertEqual("stream item larger than max_body_size (40 bytes)", raised.exception.cause)
        self.assertEqual(1, stream.closed)

    def test_max_body_size_after_complete_lines_in_one_chunk(self):
        """The lines a chunk completes are delivered before the oversized line
        that follows them in the same chunk raises."""
        chunk = b'{"n":1,"at":"2026-01-01T00:00:01Z"}\n\n{"n":2,"at":"2026-01-01T00:00:02Z"}\n{"n":3,' + b" " * 64
        client, stream = scripted_client(chunk, max_body_size=40)
        reader = client.countdown(3)
        self.assertEqual([countdown_item(1), countdown_item(2)], [next(reader), next(reader)])
        with self.assertRaises(api.WebrpcBadResponse) as raised:
            next(reader)
        self.assertEqual("stream item larger than max_body_size (40 bytes)", raised.exception.cause)
        self.assertEqual(1, stream.closed)
        # An oversized complete line in the middle of a chunk: the lines before it, then the error.
        client, stream = scripted_client(b'{"n":1,"at":"2026-01-01T00:00:01Z"}\n{"n":2,' + b" " * 64 + b"}\n{}\n", max_body_size=40)
        reader = client.countdown(3)
        self.assertEqual(countdown_item(1), next(reader))
        with self.assertRaises(api.WebrpcBadResponse):
            next(reader)
        self.assertEqual(1, stream.closed)

        async def main():
            async def body():
                yield chunk

            client = api.AsyncStreamClient(BASE, lambda request: _async_value(api.HTTPResponse(200, {}, stream=body())), max_body_size=40)
            reader = client.countdown(3)
            self.assertEqual([countdown_item(1), countdown_item(2)], [await anext(reader), await anext(reader)])
            with self.assertRaises(api.WebrpcBadResponse):
                await anext(reader)

        asyncio.run(main())

    def test_wire(self):
        server = api.StreamServer(StreamImpl(), stream_keep_alive=None)
        response = server.handle(request("Countdown", b'{"from":2}'))
        self.assertEqual(200, response.status)
        self.assertEqual(b"", response.body)
        self.assertEqual("application/x-ndjson", response.headers["Content-Type"])
        self.assertEqual("no-store", response.headers["Cache-Control"])
        self.assertEqual("nosniff", response.headers["X-Content-Type-Options"])
        self.assertEqual(api.WEBRPC_HEADER_VALUE, response.headers[api.WEBRPC_HEADER])
        self.assertNotIn("Content-Length", response.headers)
        self.assertEqual(
            [b"\n", b'{"n":2,"at":"2026-01-01T00:00:02Z"}\n', b'{"n":1,"at":"2026-01-01T00:00:01Z"}\n'],
            chunks(response),
        )
        self.assertEqual([b"\n", b"{}\n", b"{}\n"], chunks(server.handle(request("Pulse", b'{"count":2}'))))
        self.assertEqual(
            [b"\n", b'{"n":5}\n', error_line(api.CountdownFailed("failed after 5"))],
            chunks(server.handle(request("CountdownFail", b'{"from":5}'))),
        )
        # No inputs: an empty request; an error before the first item still follows the LF.
        self.assertEqual(
            [b"\n", error_line(api.ImmediateFail("failed before first item"))],
            chunks(server.handle(request("FailImmediately", b""))),
        )
        self.assertEqual([b"\n", b'{"key":"k","seq":1}\n'], chunks(server.handle(request("Watch", b'{"key":"k","count":1}'))))

    def test_wire_async(self):
        for service in (StreamImpl(), AsyncStreamImpl()):
            server = api.StreamServer(service, stream_keep_alive=None)
            response = asyncio.run(server.handle_async(request("CountdownFail", b'{"from":5}')))
            self.assertEqual("application/x-ndjson", response.headers["Content-Type"])
            body = asyncio.run(chunks_async(response))
            self.assertEqual([b"\n", b'{"n":5}\n', error_line(api.CountdownFailed("failed after 5"))], body)

    def test_failures_before_the_stream_are_ordinary_responses(self):
        def reject(ctx):
            raise api.ImmediateFail("no")

        server = api.StreamServer(StreamImpl())
        response = server.handle(request("Countdown", b"{bad"))
        self.assertEqual((400, None), (response.status, response.stream))
        self.assertEqual("application/json", response.headers["Content-Type"])
        response = api.StreamServer(StreamImpl(), on_request=reject).handle(request("Countdown", b'{"from":1}'))
        self.assertEqual((400, None), (response.status, response.stream))
        self.assertEqual("no", json.loads(response.body)["cause"])

    def test_errors_on_the_stream(self):
        reported = []

        class Broken:
            def countdown(self, ctx, from_):
                yield countdown_item(1)
                raise ValueError("secret")

            def watch(self, ctx, req):
                yield "not a WatchResponse"

        server = api.StreamServer(Broken(), on_error=lambda ctx, err: reported.append(type(err)))
        with self.assertLogs("stream_gen", "ERROR"):
            body = chunks(server.handle(request("Countdown", b'{"from":1}')))
        self.assertEqual(error_line(api.WebrpcServerPanic()), body[-1])
        self.assertNotIn(b"secret", b"".join(body))
        with self.assertLogs("stream_gen", "ERROR"):
            body = chunks(server.handle(request("Watch", b'{"key":"k","count":1}')))
        self.assertEqual(error_line(api.WebrpcBadResponse("failed to marshal json response")), body[-1])
        self.assertEqual([api.WebrpcServerPanic, api.WebrpcBadResponse], reported)

    def test_an_async_service_under_handle(self):
        with self.assertLogs("stream_gen", "ERROR"):
            body = chunks(api.StreamServer(AsyncStreamImpl()).handle(request("Pulse", b'{"count":1}')))
        self.assertEqual([b"\n", error_line(api.WebrpcServerPanic())], body)

    def test_keep_alive_validation(self):
        for value in (0, -1.0, float("inf"), float("nan")):
            with self.assertRaises(ValueError):
                api.StreamServer(StreamImpl(), stream_keep_alive=value)

    def test_keep_alive_and_backpressure(self):
        """A pull that waits gets keep-alives, and the method is pulled only
        for the line the client reads next."""
        for keep_alive in (0.01, None):
            release = threading.Event()
            pulls = []
            closed = threading.Event()

            class Held:
                def countdown(self, ctx, from_):
                    try:
                        for n in range(from_, 0, -1):
                            pulls.append(n)
                            if n == from_:
                                release.wait(10)
                            yield countdown_item(n)
                    finally:
                        closed.set()

            body = api.StreamServer(Held(), stream_keep_alive=keep_alive).handle(request("Countdown", b'{"from":3}')).stream
            self.assertEqual(b"\n", next(body))
            if keep_alive is not None:
                self.assertEqual(b"\n", next(body))  # a ping while the first pull is held
            release.set()
            self.assertEqual(b'{"n":3,"at":"2026-01-01T00:00:03Z"}\n', next(body))
            self.assertEqual([3], pulls)
            body.close()
            self.assertTrue(closed.wait(5))
            self.assertEqual([3], pulls)

    def test_close_during_a_pull(self):
        """Closing the body while a pull runs in the worker closes the method's iterator once that pull ends."""
        release = threading.Event()
        entered = threading.Event()
        closed = threading.Event()

        class Held:
            def countdown(self, ctx, from_):
                try:
                    entered.set()
                    release.wait(10)
                    yield countdown_item(1)
                finally:
                    closed.set()

        body = api.StreamServer(Held(), stream_keep_alive=0.01).handle(request("Countdown", b'{"from":1}')).stream
        self.assertEqual(b"\n", next(body))
        self.assertEqual(b"\n", next(body))  # a ping: the pull runs
        self.assertTrue(entered.wait(5))
        body.close()
        self.assertFalse(closed.is_set())
        release.set()
        self.assertTrue(closed.wait(5))

    def test_async_keep_alive_and_cancellation(self):
        async def main():
            release = asyncio.Event()
            cancelled = asyncio.Event()

            class Held:
                async def countdown(self, ctx, from_):
                    try:
                        await release.wait()
                        yield countdown_item(1)
                        await asyncio.Event().wait()
                    except asyncio.CancelledError:
                        cancelled.set()
                        raise

            response = await api.StreamServer(Held(), stream_keep_alive=0.01).handle_async(request("Countdown", b'{"from":1}'))
            body = response.stream
            self.assertEqual(b"\n", await anext(body))
            self.assertEqual(b"\n", await anext(body))
            release.set()
            self.assertEqual(b'{"n":1,"at":"2026-01-01T00:00:01Z"}\n', await anext(body))
            pull = asyncio.ensure_future(anext(body))
            await asyncio.sleep(0.05)
            pull.cancel()  # the client left while the method waits
            await asyncio.wait((pull,))
            await body.aclose()
            await asyncio.wait_for(cancelled.wait(), 5)

        asyncio.run(main())

    def test_asgi_disconnect_cancels_a_waiting_method(self):
        for keep_alive in (0.01, None):
            async def main():
                started = asyncio.Event()
                cancelled = asyncio.Event()
                disconnect = asyncio.Event()
                sent = []

                class Waiting:
                    async def pulse(self, ctx, count):
                        started.set()
                        try:
                            await asyncio.Event().wait()
                        except asyncio.CancelledError:
                            cancelled.set()
                            raise
                        yield None

                messages = [{"type": "http.request", "body": b'{"count":1}', "more_body": False}]

                async def receive():
                    if messages:
                        return messages.pop(0)
                    await disconnect.wait()
                    return {"type": "http.disconnect"}

                async def send(message):
                    sent.append(message)

                scope = {"type": "http", "method": "POST", "path": "/rpc/Stream/Pulse", "headers": [(b"content-type", b"application/json")]}
                app = api.asgi_app(api.StreamServer(Waiting(), stream_keep_alive=keep_alive))
                serving = asyncio.ensure_future(app(scope, receive, send))
                await asyncio.wait_for(started.wait(), 5)
                disconnect.set()
                await asyncio.wait_for(serving, 5)
                self.assertTrue(cancelled.is_set())
                self.assertEqual("http.response.start", sent[0]["type"])
                self.assertEqual(b"\n", sent[1]["body"])
                self.assertTrue(sent[1]["more_body"])

            asyncio.run(main())

    def test_reader(self):
        # Lines split across chunks, inside a UTF-8 character too, and several in one chunk.
        line = '{"key":"é","seq":1}\n'.encode()
        client, stream = scripted_client(b"\n\n", line[:9], line[9:] + b'\n{"key":"b","seq":2}\n', b'{"key":"c","seq":3,"webrpcError":null}\n')
        want = [api.WatchResponse(key="é", seq=1), api.WatchResponse(key="b", seq=2), api.WatchResponse(key="c", seq=3)]
        self.assertEqual(want, list(client.watch(api.WatchRequest(key="", count=0))))
        self.assertEqual(1, stream.closed)

        # A null item of a struct result is None.
        client, _ = scripted_client(b"null\n")
        self.assertEqual([None], list(client.watch(api.WatchRequest(key="", count=0))))

        for body, cls in (
            ((b'{"n":1}',), api.WebrpcStreamLost),  # no LF: truncated
            ((b'{"n":1}\n', OSError("reset")), api.WebrpcStreamLost),
            ((b'{"webrpcError":{"code":"x"}}\n',), api.WebrpcBadResponse),
            ((b'{"webrpcError":5}\n',), api.WebrpcBadResponse),
            ((b'{"n":"x"}\n',), api.WebrpcBadResponse),
            ((b"\xff\n",), api.WebrpcBadResponse),
            ((b" \n",), api.WebrpcBadResponse),
            ((b'{"webrpcError":{"code":1000,"cause":"c"}}\n', b'{"n":2}\n'), api.CountdownFailed),
        ):
            client, stream = scripted_client(*body)
            events = client.countdown_fail(1)
            with self.assertRaises(cls, msg=body):
                list(events)
            self.assertEqual([], list(events), body)  # nothing after the error
            self.assertEqual(1, stream.closed, body)

    def test_reader_close(self):
        client, stream = scripted_client(b'{"n":1}\n{"n":2}\n')
        with client.countdown_fail(1) as events:
            self.assertEqual(1, next(events))
        self.assertEqual(1, stream.closed)
        events.close()
        self.assertEqual([], list(events))
        self.assertEqual(1, stream.closed)

    def test_errors_before_the_stream(self):
        error = b'{"error":"ImmediateFail","code":1001,"msg":"immediate fail","cause":"c","status":400}'
        client, stream = scripted_client(error, status=400)
        with self.assertRaises(api.ImmediateFail):
            client.countdown(1)  # the sync client raises at the call
        self.assertEqual(1, stream.closed)

        async def main():
            for use in ("async with", "async for"):
                stream = Scripted(error)

                async def transport(request):
                    return api.HTTPResponse(400, {}, stream=_aiter(stream))

                reader = api.AsyncStreamClient(BASE, transport).countdown(1)  # nothing sent yet
                with self.assertRaises(api.ImmediateFail, msg=use):
                    if use == "async with":
                        async with reader:
                            raise AssertionError("not reached")
                    else:
                        async for _ in reader:
                            raise AssertionError("not reached")
                self.assertEqual(1, stream.closed, use)
                self.assertEqual([], [item async for item in reader], use)

        asyncio.run(main())

    def test_asgi_keep_alives_and_close_while_the_call_blocks(self):
        """A sync stream method that blocks before it returns its iterator:
        keep-alives go out meanwhile, and when the client leaves, the iterator
        it returns late is closed."""
        release, closed = threading.Event(), threading.Event()

        class Late:
            def __iter__(self):
                return self

            def __next__(self):
                raise StopIteration

            def close(self):
                threads.append(threading.get_ident())
                closed.set()

        threads = []

        class Blocking:
            def countdown(self, ctx, from_):
                release.wait(10)
                return Late()

        async def main():
            server = api.StreamServer(Blocking(), stream_keep_alive=0.01)
            response = await server.handle_async(request("Countdown", b'{"from":1}'))
            self.assertEqual([b"\n", b"\n", b"\n"], [await anext(response.stream) for _ in range(3)])
            await response.stream.aclose()  # the client leaves during the call
            release.set()
            self.assertTrue(await asyncio.to_thread(closed.wait, 10))

        asyncio.run(main())
        self.assertNotIn(threading.get_ident(), threads)  # the late close() runs off the event loop

    def test_asgi_late_async_iterator_is_closed(self):
        """A sync method that returns an async iterator after its client left: the iterator is closed."""
        release, closed = threading.Event(), threading.Event()

        class LateAsync:
            def __aiter__(self):
                return self

            async def __anext__(self):
                raise StopAsyncIteration

            async def aclose(self):
                closed.set()

        class Blocking:
            def countdown(self, ctx, from_):
                release.wait(10)
                return LateAsync()

        async def main():
            server = api.StreamServer(Blocking(), stream_keep_alive=0.01)
            response = await server.handle_async(request("Countdown", b'{"from":1}'))
            self.assertEqual([b"\n", b"\n"], [await anext(response.stream) for _ in range(2)])
            await response.stream.aclose()
            release.set()
            for _ in range(1000):
                if closed.is_set():
                    break
                await asyncio.sleep(0.01)
            self.assertTrue(closed.is_set())

        asyncio.run(main())

    def test_asgi_sync_work_runs_off_the_loop(self):
        """iter(), next() and close() of a sync method's result run in its worker, not on the event loop."""
        threads, closed = [], threading.Event()

        class Items:
            def __iter__(self):
                threads.append(threading.get_ident())
                return self

            def __next__(self):
                threads.append(threading.get_ident())
                raise StopIteration

            def close(self):
                threads.append(threading.get_ident())
                closed.set()

        class Service:
            def countdown(self, ctx, from_):
                return Items()

        async def main():
            server = api.StreamServer(Service(), stream_keep_alive=None)
            return await chunks_async(await server.handle_async(request("Countdown", b'{"from":1}')))

        self.assertEqual([b"\n"], asyncio.run(main()))
        self.assertTrue(closed.wait(10))
        self.assertEqual(3, len(threads))
        self.assertNotIn(threading.get_ident(), threads)

    def test_asgi_coroutine_of_a_sync_wrapper_is_cancelled(self):
        """A sync method that returns a coroutine, as a sync decorator around an
        async method does: the coroutine is cancelled when the client leaves."""
        cancelled = []

        class Service:
            def countdown(self, ctx, from_):
                return self._countdown()

            async def _countdown(self):
                try:
                    await asyncio.sleep(10)
                except asyncio.CancelledError:
                    cancelled.append(True)
                    raise

        async def main():
            server = api.StreamServer(Service(), stream_keep_alive=0.01)
            response = await server.handle_async(request("Countdown", b'{"from":1}'))
            self.assertEqual([b"\n", b"\n"], [await anext(response.stream) for _ in range(2)])
            await response.stream.aclose()
            await asyncio.sleep(0.05)
            self.assertEqual([True], cancelled)  # before asyncio.run cancels what is left

        asyncio.run(main())

    def test_asgi_aclose_returning_a_future(self):
        """An async iterator whose aclose() returns a Future, not a coroutine, ends the stream normally."""

        class Items:
            def __init__(self):
                self.pulls, self.closed = 0, False

            def __aiter__(self):
                return self

            async def __anext__(self):
                self.pulls += 1
                if self.pulls > 1:
                    raise StopAsyncIteration
                return 1, BASE_TIME

            def aclose(self):
                self.closed = True
                future = asyncio.get_running_loop().create_future()
                future.set_result(None)
                return future

        items = Items()

        class Service:
            def countdown(self, ctx, from_):
                return items

        async def main():
            server = api.StreamServer(Service(), stream_keep_alive=None)
            return await chunks_async(await server.handle_async(request("Countdown", b'{"from":1}')))

        self.assertEqual([b"\n", b'{"n":1,"at":"2026-01-01T00:00:00Z"}\n'], asyncio.run(main()))
        self.assertTrue(items.closed)

    def test_asgi_async_generator_starts_no_thread(self):
        """An async generator method is called and pulled on the loop: the stream starts no worker thread."""
        started = []

        class Service:
            async def countdown(self, ctx, from_):
                started.extend(set(threading.enumerate()) - before)
                yield 1, BASE_TIME

        async def main():
            server = api.StreamServer(Service(), stream_keep_alive=None)
            return await chunks_async(await server.handle_async(request("Countdown", b'{"from":1}')))

        before = set(threading.enumerate())
        self.assertEqual([b"\n", b'{"n":1,"at":"2026-01-01T00:00:00Z"}\n'], asyncio.run(main()))
        self.assertEqual([], started)

    def test_asgi_iterator_is_closed_before_the_error_line(self):
        """An item that fails to encode ends the stream: the generator is
        closed, its finally done, before the error line goes out, so a client
        that leaves on reading it cannot cut the cleanup short."""
        cleaned = []

        class Service:
            async def countdown(self, ctx, from_):
                try:
                    yield object(), BASE_TIME
                finally:
                    await asyncio.sleep(0.05)
                    cleaned.append(True)

        async def main():
            server = api.StreamServer(Service(), stream_keep_alive=None)
            response = await server.handle_async(request("Countdown", b'{"from":1}'))
            self.assertEqual(b"\n", await anext(response.stream))
            self.assertIn(b"webrpcError", await anext(response.stream))
            self.assertEqual([True], cleaned)
            await response.stream.aclose()

        with self.assertLogs("stream_gen", "ERROR"):
            asyncio.run(main())

    def test_asgi_sync_close_before_the_error_line(self):
        """A sync iterator's close() is done before the error line goes out."""
        closed = []

        class Items:
            def __iter__(self):
                return self

            def __next__(self):
                raise ValueError("broken")

            def close(self):
                time.sleep(0.05)
                closed.append(True)

        class Service:
            def countdown(self, ctx, from_):
                return Items()

        async def main():
            server = api.StreamServer(Service(), stream_keep_alive=None)
            response = await server.handle_async(request("Countdown", b'{"from":1}'))
            self.assertEqual(b"\n", await anext(response.stream))
            self.assertEqual(error_line(api.WebrpcServerPanic()), await anext(response.stream))
            self.assertEqual([True], closed)
            await response.stream.aclose()

        with self.assertLogs("stream_gen", "ERROR"):
            asyncio.run(main())

    def test_asgi_failing_close_keeps_the_error_line(self):
        """__anext__ raises, then aclose() raises: the close error is logged, and the client still gets the error line."""

        class Items:
            def __aiter__(self):
                return self

            async def __anext__(self):
                raise ValueError("broken")

            async def aclose(self):
                raise RuntimeError("close failed")

        class Service:
            def countdown(self, ctx, from_):
                return Items()

        async def main():
            server = api.StreamServer(Service(), stream_keep_alive=None)
            return await chunks_async(await server.handle_async(request("Countdown", b'{"from":1}')))

        with self.assertLogs("stream_gen", "ERROR") as logs:
            lines = asyncio.run(main())
        self.assertEqual([b"\n", error_line(api.WebrpcServerPanic())], lines)
        self.assertTrue(any("failed to close the stream" in line for line in logs.output))

    def test_asgi_missing_method_is_a_panic_line(self):
        """A service without the stream method: a WebrpcServerPanic line, not an exception."""

        async def main():
            server = api.StreamServer(object(), stream_keep_alive=None)
            return await chunks_async(await server.handle_async(request("Countdown", b'{"from":1}')))

        with self.assertLogs("stream_gen", "ERROR"):
            lines = asyncio.run(main())
        self.assertEqual([b"\n", error_line(api.WebrpcServerPanic())], lines)

    def test_async_generator_keeps_its_context(self):
        """The pulls and the close of an async generator run in one context: a
        ContextVar it sets holds from pull to pull, and resets in its finally."""
        var = contextvars.ContextVar("var", default=0)
        reset = []

        class Service:
            async def countdown(self, ctx, from_):
                token = var.set(from_)
                try:
                    yield 1, BASE_TIME
                    yield var.get(), BASE_TIME
                finally:
                    var.reset(token)
                    reset.append(True)

        async def main():
            server = api.StreamServer(Service(), stream_keep_alive=None)
            response = await server.handle_async(request("Countdown", b'{"from":7}'))
            return await chunks_async(response)

        lines = asyncio.run(main())
        self.assertEqual(b'{"n":7,"at":"2026-01-01T00:00:00Z"}\n', lines[2])
        self.assertEqual([True], reset)

    def test_hook_content_length_is_dropped(self):
        def hook(ctx):
            ctx.response_headers["content-LENGTH"] = "5"
            ctx.response_headers["X-Kept"] = "1"

        server = api.StreamServer(StreamImpl(), on_request=hook, stream_keep_alive=None)
        response = server.handle(request("Countdown", b'{"from":1}'))
        self.assertEqual(["1"], [v for k, v in response.headers.items() if k == "X-Kept"])
        self.assertEqual([], [k for k in response.headers if k.lower() == "content-length"])
        chunks(response)

    def test_cancelled_queued_thread_read_still_closes(self):
        """A _ThreadChunks read cancelled while queued, before it starts, leaves
        nothing that keeps aclose() from closing the response."""
        stream = Scripted(b"\n")

        async def main():
            loop = asyncio.get_running_loop()
            loop.set_default_executor(concurrent.futures.ThreadPoolExecutor(1))
            blocker = threading.Event()
            busy = loop.run_in_executor(None, blocker.wait, 10)  # holds the only worker
            chunks = api._ThreadChunks(stream)
            read = asyncio.ensure_future(anext(chunks))
            await asyncio.sleep(0.01)
            read.cancel()
            closing = asyncio.ensure_future(chunks.aclose())
            await asyncio.sleep(0.01)
            blocker.set()
            await busy
            await closing

        asyncio.run(main())
        self.assertEqual(1, stream.closed)

    def test_premature_eof_is_stream_lost(self):
        """A body that ends before its Content-Length is a lost stream, not its end."""
        from http.server import BaseHTTPRequestHandler, HTTPServer

        class Short(BaseHTTPRequestHandler):
            def do_POST(self):
                self.rfile.read(int(self.headers["Content-Length"]))
                body = b'\n{"n":1,"at":"2026-01-01T00:00:01Z"}\n'
                self.send_response(200)
                self.send_header("Content-Type", "application/x-ndjson")
                self.send_header("Content-Length", str(len(body) + 100))
                self.end_headers()
                self.wfile.write(body)
                self.close_connection = True

            def log_message(self, *args):
                pass

        httpd = HTTPServer(("127.0.0.1", 0), Short)
        threading.Thread(target=httpd.serve_forever, daemon=True).start()
        self.addCleanup(httpd.server_close)
        self.addCleanup(httpd.shutdown)
        with api.StreamClient(f"http://127.0.0.1:{httpd.server_port}").countdown(1) as items:
            self.assertEqual(countdown_item(1), next(items))
            with self.assertRaises(api.WebrpcStreamLost):
                next(items)

    def test_cancelled_between_chunks_closes_the_stream(self):
        """A cancellation that lands where the async reader lets the loop run,
        after it fed a chunk that was ready at once, still closes the response."""

        class CancelsDuringNext:
            def __init__(self):
                self.closed = 0

            def __aiter__(self):
                return self

            async def __anext__(self):
                asyncio.current_task().cancel()  # delivered at the reader's next suspension
                return b'{"n":1,'  # a partial line: the reader feeds it and reads on

            async def aclose(self):
                self.closed += 1

        async def main():
            source = CancelsDuringNext()

            async def transport(request):
                return api.HTTPResponse(200, {}, stream=source)

            reader = api.AsyncStreamClient(BASE, transport).countdown(1)
            with self.assertRaises(asyncio.CancelledError):
                await anext(reader)
            self.assertEqual(1, source.closed)

        asyncio.run(main())

    def test_early_exit_closes_the_connection(self):
        """Leaving the context manager closes the urllib response and its
        socket, and the server sees the client leave."""
        server_closed = threading.Event()

        class Endless:
            def countdown(self, ctx, from_):
                try:
                    n = 0
                    while True:
                        n += 1
                        yield countdown_item(n)
                        time.sleep(0.01)
                finally:
                    server_closed.set()

        app = api.wsgi_app(api.StreamServer(Endless(), stream_keep_alive=None))
        httpd = make_server("127.0.0.1", 0, app, server_class=ThreadingWSGIServer, handler_class=QuietHandler)
        threading.Thread(target=httpd.serve_forever, daemon=True).start()
        try:
            url = f"http://127.0.0.1:{httpd.server_address[1]}"
            with api.StreamClient(url).countdown(1) as events:
                self.assertEqual(countdown_item(1), next(events))
                response = events._stream._response
            self.assertTrue(response.isclosed())
            self.assertIsNone(response.fp)
            self.assertTrue(server_closed.wait(5))

            async def main():
                async with api.AsyncStreamClient(url).countdown(1) as events:
                    self.assertEqual(countdown_item(1), await anext(events))
                    response = events._stream._chunks._response
                return response

            server_closed.clear()
            response = asyncio.run(main())
            self.assertTrue(response.isclosed())
            self.assertTrue(server_closed.wait(5))
        finally:
            httpd.shutdown()
            httpd.server_close()


async def _aiter(chunks):
    try:
        for chunk in chunks:
            yield chunk
    finally:
        chunks.close()


if __name__ == "__main__":
    if sys.argv[1:2] == ["client"]:
        run_client_suite(api.StreamClient(sys.argv[2]))
        asyncio.run(run_async_client_suite(api.AsyncStreamClient(sys.argv[2])))
        print("PYTHON STREAM CLIENTS OK")
    elif sys.argv[1:2] == ["serve"]:
        serve(int(sys.argv[2]), sys.argv[3:] == ["asgi"])
    else:
        unittest.main()
