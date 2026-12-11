"""In-process tests of the generated client and server core (example.gen.py):
the client over server.handle, the request context and hooks, the failure
table, the body limit and Content-Length, the transport's failure modes, the
default transport over real HTTP, and wsgi_app."""
import contextlib
import importlib.util
import io
import json
import logging
import pathlib
import socket
import sys
import threading
import traceback
import unittest
from datetime import UTC, datetime
from wsgiref.simple_server import WSGIRequestHandler, make_server

_path = pathlib.Path(__file__).parent / "example.gen.py"
_spec = importlib.util.spec_from_file_location("example_core", _path)
api = importlib.util.module_from_spec(_spec)
sys.modules[_spec.name] = api
_spec.loader.exec_module(api)

JSON = {"Content-Type": "application/json"}


def _item(item_id):
    return api.Item(
        id=item_id,
        name="widget",
        tier=api.ItemTier.PREMIUM,
        count=1,
        quantity=2,
        balance=3,
        tags=[],
        attributes={},
        class_="c",
        created_at=datetime(2020, 1, 1, tzinfo=UTC),
    )


class Service:
    def __init__(self):
        self.seen = []

    def get_items(self, ctx):
        self.seen.append(ctx)
        return [api.ItemSummary(id="1", name="one")]

    def get_item(self, ctx, item_id):
        self.seen.append(ctx)
        if item_id == "missing":
            raise api.NoSuchItem(f"no item {item_id}")
        if item_id == "boom":
            raise KeyError("secret")
        if item_id == "unencodable":
            return "not an item"
        return _item(item_id)

    def create_item(self, ctx, item):
        self.seen.append(ctx)

    def put_one(self, ctx, item_id):
        pass

    def take_one(self, ctx, item_id):
        pass

    def delete_item(self, ctx, item_id):
        self.seen.append(ctx)

    def count_by_tier(self, ctx):
        return {api.ItemTier.REGULAR: 1}


class Admin:
    def ping(self, ctx):
        return True


def _post(path, body=b"{}", headers=JSON):
    return api.HTTPRequest("POST", path, headers, body)


class _Logs:
    """Collects the records the generated module logs."""

    def __enter__(self):
        self.records = []
        self.handler = logging.Handler()
        self.handler.emit = self.records.append
        logging.getLogger(api.__name__).addHandler(self.handler)
        return self.records

    def __exit__(self, *exc):
        logging.getLogger(api.__name__).removeHandler(self.handler)


class ClientOverHandleTest(unittest.TestCase):
    def test_round_trip(self):
        service = Service()
        client = api.ExampleServiceClient("http://test/", transport=api.ExampleServiceServer(service).handle)
        self.assertEqual(client.get_items(), [api.ItemSummary(id="1", name="one")])
        self.assertEqual(client.get_item("7"), _item("7"))
        self.assertIsNone(client.create_item(api.NewItem(name="n", tier=api.ItemTier.REGULAR)))
        self.assertEqual(client.count_by_tier(), {api.ItemTier.REGULAR: 1})
        with self.assertRaises(api.NoSuchItem) as caught:
            client.get_item("missing")
        self.assertEqual((caught.exception.status, caught.exception.cause), (404, "no item missing"))

    def test_client_requests(self):
        sent = []

        def transport(request):
            sent.append(request)
            return api.HTTPResponse(200, {}, b"{}")

        client = api.ExampleServiceClient("https://example.com/api/", transport, headers={"Authorization": "Bearer t"})
        client.put_one("x")
        # A given header replaces the default of any case.
        api.ExampleServiceClient("http://test", transport, headers={"accept": "text/plain", "WEBRPC": "x"}).put_one("x")
        # The base URL's path is percent-encoded as UTF-8, like the method path.
        api.ExampleServiceClient("http://test/café/", transport).put_one("x")
        # RFC 3986 delimiters and existing escapes stay as they are.
        api.ExampleServiceClient("http://test/api;version=2/u@h:p/a%20b/", transport).put_one("x")
        request, cased, mounted, delimited = sent
        self.assertEqual(mounted.url, "http://test/caf%C3%A9/v1/ExampleService/PutOne")
        self.assertEqual(delimited.url, "http://test/api;version=2/u@h:p/a%20b/v1/ExampleService/PutOne")
        self.assertEqual(dict(cased.headers), {"Content-Type": "application/json", "accept": "text/plain", "WEBRPC": "x"})
        self.assertEqual((request.method, request.url), ("POST", "https://example.com/api/v1/ExampleService/PutOne"))
        self.assertEqual(json.loads(request.body), {"itemId": "x"})
        self.assertEqual(request.headers["Content-Type"], "application/json")
        self.assertEqual(request.headers["Accept"], "application/json")
        self.assertEqual(request.headers["Webrpc"], api.WEBRPC_HEADER_VALUE)
        self.assertEqual(request.headers["Authorization"], "Bearer t")

    def test_base_url_is_checked(self):
        bad = ("ftp://example.com", "http://", "example.com", "/v1", "http://example.com?tenant=x", "http://example.com/api#x", "http://example.com/?", "http://example.com#")
        for url in bad:
            with self.assertRaises(ValueError, msg=url):
                api.ExampleServiceClient(url)


class ContextTest(unittest.TestCase):
    def test_method_sees_the_request(self):
        service = Service()
        server = api.ExampleServiceServer(service)
        server.handle(_post("/v1/ExampleService/DeleteItem", b'{"itemId": "1"}', {"Content-Type": "application/json", "X-Trace": "t"}))
        (ctx,) = service.seen
        self.assertEqual((ctx.service, ctx.method), ("ExampleService", "DeleteItem"))
        self.assertEqual(ctx.annotations, {"auth": "admin"})
        self.assertEqual(ctx.headers["x-trace"], "t")
        self.assertEqual(ctx.request.url, "/v1/ExampleService/DeleteItem")

    def test_hooks_share_state_and_set_headers(self):
        service = Service()

        def on_request(ctx):
            ctx.state["user"] = "u"
            ctx.response_headers["X-Request-Id"] = "r1"
            ctx.response_headers["content-type"] = "text/plain"  # the server's own header wins

        server = api.ExampleServiceServer(service, on_request=on_request)
        response = server.handle(_post("/v1/ExampleService/GetItems"))
        self.assertEqual(response.status, 200)
        self.assertEqual(service.seen[0].state, {"user": "u"})
        self.assertEqual(response.headers["X-Request-Id"], "r1")
        self.assertEqual(response.headers["Content-Type"], "application/json")
        self.assertNotIn("content-type", response.headers)

        response = server.handle(_post("/v1/ExampleService/GetItem", b'{"itemId": "missing"}'))
        self.assertEqual((response.status, response.headers["X-Request-Id"]), (404, "r1"))

    def test_annotations_are_read_only(self):
        seen = []

        def on_request(ctx):
            with self.assertRaises(TypeError):
                ctx.annotations["auth"] = "nobody"
            seen.append(dict(ctx.annotations))

        server = api.ExampleServiceServer(Service(), on_request=on_request)
        for _ in range(2):
            self.assertEqual(server.handle(_post("/v1/ExampleService/DeleteItem", b'{"itemId": "1"}')).status, 200)
        self.assertEqual(seen, [{"auth": "admin"}, {"auth": "admin"}])

    def test_on_request_rejects(self):
        service = Service()

        def on_request(ctx):
            if "auth" in ctx.annotations and "authorization" not in ctx.headers:
                raise api.WebrpcBadRequest("missing credentials")

        server = api.ExampleServiceServer(service, on_request=on_request)
        response = server.handle(_post("/v1/ExampleService/DeleteItem", b'{"itemId": "1"}'))
        self.assertEqual((response.status, json.loads(response.body)["cause"]), (400, "missing credentials"))
        self.assertEqual(service.seen, [])
        response = server.handle(_post("/v1/ExampleService/DeleteItem", b'{"itemId": "1"}', {**JSON, "Authorization": "x"}))
        self.assertEqual(response.status, 200)

    def test_default_contexts_share_nothing(self):
        a, b = api.RequestContext(), api.RequestContext()
        a.state["x"] = 1
        a.response_headers["X"] = "1"
        self.assertEqual((b.state, b.response_headers, dict(b.headers)), ({}, {}, {}))
        self.assertIsNot(a.headers, b.headers)
        self.assertEqual((a.request.method, a.request.url, a.request.body), ("GET", "/", b""))
        self.assertEqual(Service().get_items(api.RequestContext()), [api.ItemSummary(id="1", name="one")])


class FailureTest(unittest.TestCase):
    def setUp(self):
        self.errors = []
        self.server = api.ExampleServiceServer(Service(), on_error=lambda ctx, err: self.errors.append((ctx.method, err)))

    def call(self, item_id):
        with _Logs() as records:
            response = self.server.handle(_post("/v1/ExampleService/GetItem", json.dumps({"itemId": item_id}).encode()))
        return response, json.loads(response.body), records

    def test_webrpc_error(self):
        response, body, records = self.call("missing")
        self.assertEqual((response.status, body["error"], body["cause"]), (404, "NoSuchItem", "no item missing"))
        self.assertEqual([(m, type(e)) for m, e in self.errors], [("GetItem", api.NoSuchItem)])
        self.assertEqual(records, [])

    def test_other_exception_is_a_logged_panic(self):
        response, body, records = self.call("boom")
        self.assertEqual((response.status, body), (500, {"error": "WebrpcServerPanic", "code": -6, "msg": "server panic", "status": 500}))
        self.assertEqual([r.exc_info[0] for r in records], [KeyError])
        ((_, err),) = self.errors
        self.assertIsInstance(err, api.WebrpcServerPanic)
        self.assertIsInstance(err.__cause__, KeyError)

    def test_result_that_does_not_encode(self):
        response, body, records = self.call("unencodable")
        self.assertEqual((response.status, body["error"], body["cause"]), (500, "WebrpcBadResponse", "failed to marshal json response"))
        self.assertEqual([r.exc_info[0] for r in records], [AttributeError])
        self.assertEqual(len(self.errors), 1)

    def test_on_error_failure_is_logged_and_ignored(self):
        def on_error(ctx, err):
            raise RuntimeError("hook bug")

        server = api.ExampleServiceServer(Service(), on_error=on_error)
        with _Logs() as records:
            response = server.handle(_post("/v1/ExampleService/GetItem", b'{"itemId": "missing"}'))
        self.assertEqual(response.status, 404)
        self.assertEqual([r.exc_info[0] for r in records], [RuntimeError])

    def test_async_method_or_hook_is_a_panic(self):
        class AsyncService(Service):
            async def get_items(self, ctx):
                return []

        async def on_request(ctx):
            pass

        for server in (api.ExampleServiceServer(AsyncService()), api.ExampleServiceServer(Service(), on_request=on_request)):
            with _Logs() as records:
                response = server.handle(_post("/v1/ExampleService/GetItems"))
            self.assertEqual(response.status, 500)
            self.assertIn("is async", str(records[0].exc_info[1]))

    def test_request_errors(self):
        server = api.ExampleServiceServer(Service(), max_body_size=16)
        cases = [
            (_post("/v1/ExampleService/Nope"), 404, "no webrpc method defined for path /v1/ExampleService/Nope"),
            (_post("/v1/ExampleService/%ff"), 404, "no webrpc method defined for path /v1/ExampleService/%ff"),
            # "//v1" is a path, not the authority "v1".
            (_post("//v1/ExampleService/GetItems"), 404, "no webrpc method defined for path //v1/ExampleService/GetItems"),
            (_post("/v1/ExampleService/GetItems", b"{}", {**JSON, "Content-Length": "-1"}), 400, "invalid Content-Length"),
            (_post("/v1/ExampleService/GetItems", b"{}", {**JSON, "Content-Length": "9" * 4301}), 400, "request body too large"),
            (_post("/v1/ExampleService/GetItems", b"{}", {**JSON, "Content-Length": "17"}), 400, "request body too large"),
            (api.HTTPRequest("GET", "/v1/ExampleService/GetItems"), 405, "unsupported HTTP method GET (only POST is allowed)"),
            (_post("/v1/ExampleService/GetItems", b"{}", {}), 400, 'unsupported Content-Type "" (only application/json is allowed)'),
            (_post("/v1/ExampleService/GetItems", b"{}", {"content-type": "text/plain"}), 400, 'unsupported Content-Type "text/plain" (only application/json is allowed)'),
            (_post("/v1/ExampleService/GetItem", b'{"itemId": "12345678"}'), 400, "request body too large"),
            (_post("/v1/ExampleService/GetItems", b"[]"), 400, "failed to unmarshal request data: expected a JSON object"),
            (_post("/v1/ExampleService/GetItem", b'{"itemId": 1}'), 400, "failed to unmarshal request data: expected a string, got int"),
        ]
        for request, status, cause in cases:
            response = server.handle(request)
            self.assertEqual((response.status, json.loads(response.body)["cause"]), (status, cause), request)
        response = server.handle(api.HTTPRequest("GET", "/v1/ExampleService/GetItems"))
        self.assertEqual(response.headers["Allow"], "POST")
        # The content type is compared without parameters and case.
        response = server.handle(_post("/v1/ExampleService/GetItems", b"{}", {"CONTENT-TYPE": "Application/JSON; charset=utf-8"}))
        self.assertEqual(response.status, 200)
        # A query is not part of the path, whatever it holds.
        self.assertEqual(server.handle(_post("/v1/ExampleService/GetItems?next=//x/y")).status, 200)
        # Leading zeros do not make a Content-Length too large.
        self.assertEqual(server.handle(_post("/v1/ExampleService/GetItems", b"{}", {**JSON, "Content-Length": "0" * 30 + "2"})).status, 200)
        # An empty body or null is {}.
        for body in (b"", b"null"):
            self.assertEqual(server.handle(_post("/v1/ExampleService/GetItems", body)).status, 200)


class DecoderExcerptTest(unittest.TestCase):
    """A decoder's message in a cause is cut to its first 200 characters, and
    then the length of the whole message (#743): it can quote a bad value whole."""

    LONG = "\u00e9" * 1000

    def assert_excerpt(self, err, prefix, start):
        cause = err.cause
        self.assertTrue(cause.startswith(prefix), cause)
        message = str(err.__context__)
        self.assertIn(self.LONG, message)
        self.assertEqual(cause, f"{prefix}{message[:200]}\u2026 ({len(message)} chars)")
        self.assertTrue(message.startswith(start), message)
        # A traceback would print the decoder's message whole: it isn't chained.
        self.assertIsNone(err.__cause__)
        self.assertNotIn(self.LONG, "".join(traceback.format_exception(err)))

    def get_item(self, **fields):
        response = api.ExampleServiceServer(Service()).handle(_post("/v1/ExampleService/GetItem", b'{"itemId": "7"}'))
        body = json.loads(response.body)
        body["item"].update(fields)
        client = api.ExampleServiceClient("http://test", lambda request: api.HTTPResponse(200, {}, json.dumps(body).encode()))
        with self.assertRaises(api.WebrpcBadResponse) as caught:
            client.get_item("7")
        return caught.exception

    def test_response(self):
        cases = [
            ("balance", "expected a bigint, got '\u00e9\u00e9"),
            ("createdAt", "expected an RFC 3339 timestamp with an offset, got '\u00e9\u00e9"),
            ("tier", "unknown ItemTier value '\u00e9\u00e9"),
        ]
        for field, start in cases:
            with self.subTest(field):
                self.assert_excerpt(self.get_item(**{field: self.LONG}), "failed to decode response: ", start)

    def test_request(self):
        errors = []
        server = api.ExampleServiceServer(Service(), on_error=lambda ctx, err: errors.append(err))
        response = server.handle(_post("/v1/ExampleService/CreateItem", json.dumps({"item": {"name": "n", "tier": self.LONG}}).encode()))
        self.assertEqual(response.status, 400)
        (err,) = errors
        self.assert_excerpt(err, "failed to unmarshal request data: ", "unknown ItemTier value '\u00e9\u00e9")
        self.assertEqual(json.loads(response.body)["cause"], err.cause)

    def test_short_message_stays_whole(self):
        err = self.get_item(balance="x" * 175)
        self.assertEqual(err.cause, f"failed to decode response: expected a bigint, got '{'x' * 175}'")
        self.assertIsInstance(err.__cause__, ValueError)


class ContentLengthTest(unittest.TestCase):
    def test_every_response_has_its_length(self):
        server = api.ExampleServiceServer(Service())
        for request in (_post("/v1/ExampleService/GetItems"), _post("/v1/ExampleService/Nope")):
            response = server.handle(request)
            self.assertEqual(response.headers["Content-Length"], str(len(response.body)))
            self.assertEqual(response.headers["Webrpc"], api.WEBRPC_HEADER_VALUE)

    def test_head_has_no_body(self):
        server = api.ExampleServiceServer(Service())
        # A 404 body does not depend on the verb: HEAD gets GET's length, without the body.
        get = server.handle(api.HTTPRequest("GET", "/v1/Nope"))
        head = server.handle(api.HTTPRequest("HEAD", "/v1/Nope"))
        self.assertEqual((get.status, head.status, head.body), (404, 404, b""))
        self.assertEqual(head.headers["Content-Length"], str(len(get.body)))
        get = server.handle(api.HTTPRequest("GET", "/v1/ExampleService/GetItems"))
        head = server.handle(api.HTTPRequest("HEAD", "/v1/ExampleService/GetItems"))
        self.assertEqual((head.status, head.body, head.headers["Allow"]), (405, b"", "POST"))
        self.assertEqual(head.headers["Content-Length"], get.headers["Content-Length"])


class TransportTest(unittest.TestCase):
    def client(self, transport):
        return api.ExampleServiceClient("http://test", transport=transport)

    def test_transport_failure_is_request_failed(self):
        def transport(request):
            raise ConnectionRefusedError("refused")

        with self.assertRaises(api.WebrpcRequestFailed) as caught:
            self.client(transport).get_items()
        self.assertEqual(caught.exception.cause, "refused")
        self.assertIsInstance(caught.exception.__cause__, ConnectionRefusedError)

    def test_webrpc_error_from_transport_passes_through(self):
        def transport(request):
            raise api.WebrpcBadResponse("failed to read response body: reset")

        with self.assertRaises(api.WebrpcBadResponse):
            self.client(transport).get_items()

    def test_broken_or_missing_body_is_a_bad_response(self):
        for response in (api.HTTPResponse(200, {}, b'{"items": [1'), api.HTTPResponse(204), api.HTTPResponse(200)):
            with self.assertRaises(api.WebrpcBadResponse, msg=response):
                self.client(lambda request, response=response: response).get_items()
        # Without outputs, the body of a 2xx is not read.
        self.assertIsNone(self.client(lambda request: api.HTTPResponse(204)).put_one("x"))
        self.assertIsNone(self.client(lambda request: api.HTTPResponse(200, {}, b"<html>")).put_one("x"))

    def test_connection_refused_over_urllib(self):
        # Bound and not listening: the port refuses connections and is not reused meanwhile.
        with socket.socket() as sock:
            sock.bind(("127.0.0.1", 0))
            client = api.ExampleServiceClient("http://127.0.0.1:%d" % sock.getsockname()[1], api.UrllibTransport(timeout=5))
            with self.assertRaises(api.WebrpcRequestFailed):
                client.get_items()

    def test_mount_path_outside_ascii_over_urllib(self):
        # The server is not mounted at /café: it answers 404 to the encoded path.
        with _serve(api.wsgi_app(api.ExampleServiceServer(Service()))) as url:
            with self.assertRaises(api.WebrpcBadRoute) as caught:
                api.ExampleServiceClient(url + "/café").get_items()
        self.assertEqual(caught.exception.cause, "no webrpc method defined for path /caf%C3%A9/v1/ExampleService/GetItems")

    def test_redirect_is_not_followed(self):
        seen = []

        def target(environ, start_response):
            seen.append(environ.get("HTTP_AUTHORIZATION"))
            start_response("200 OK", [("Content-Type", "application/json")])
            return [b'{"items": []}']

        with _serve(target) as target_url:
            for status in ("302 Found", "307 Temporary Redirect", "308 Permanent Redirect"):

                def redirect(environ, start_response, status=status):
                    start_response(status, [("Location", target_url + environ["PATH_INFO"])])
                    return [b""]

                with _serve(redirect) as url:
                    client = api.ExampleServiceClient(url, headers={"Authorization": "Bearer secret"})
                    with self.assertRaises(api.WebrpcBadResponse) as caught:
                        client.get_items()
                    self.assertEqual(caught.exception.cause, f"unexpected response (status {status[:3]})")
        self.assertEqual(seen, [])


class QuietHandler(WSGIRequestHandler):
    def log_message(self, *args):
        pass


@contextlib.contextmanager
def _serve(app):
    """Serves a WSGI app with wsgiref on a free port; yields its base URL."""
    httpd = make_server("127.0.0.1", 0, app, handler_class=QuietHandler)
    threading.Thread(target=httpd.serve_forever, daemon=True).start()
    try:
        yield "http://127.0.0.1:%d" % httpd.server_address[1]
    finally:
        httpd.shutdown()
        httpd.server_close()


class HTTPTest(unittest.TestCase):
    """The default transport against wsgi_app under wsgiref: real HTTP."""

    def setUp(self):
        app = api.wsgi_app(api.ExampleServiceServer(Service()), api.ExampleAdminServer(Admin()))
        self.httpd = make_server("127.0.0.1", 0, app, handler_class=QuietHandler)
        self.thread = threading.Thread(target=self.httpd.serve_forever, daemon=True)
        self.thread.start()
        self.base = "http://127.0.0.1:%d" % self.httpd.server_address[1]

    def tearDown(self):
        self.httpd.shutdown()
        self.httpd.server_close()

    def test_success_and_declared_error(self):
        client = api.ExampleServiceClient(self.base)
        self.assertEqual(client.get_item("7"), _item("7"))
        # urllib raises HTTPError for a 404: the transport returns it as a response.
        with self.assertRaises(api.NoSuchItem) as caught:
            client.get_item("missing")
        self.assertEqual((caught.exception.code, caught.exception.status), (2, 404))

    def test_two_services_share_the_app(self):
        self.assertTrue(api.ExampleAdminClient(self.base).ping())
        self.assertEqual(api.ExampleServiceClient(self.base).count_by_tier(), {api.ItemTier.REGULAR: 1})


def _environ(path, body=b"{}", **extra):
    environ = {
        "REQUEST_METHOD": "POST",
        "PATH_INFO": path,
        "CONTENT_TYPE": "application/json",
        "CONTENT_LENGTH": str(len(body)),
        "wsgi.input": io.BytesIO(body),
    }
    environ.update(extra)
    return environ


class WsgiAppTest(unittest.TestCase):
    def run_app(self, environ, max_body_size=32 << 20):
        seen = []

        class Recording(Service):
            def get_items(self, ctx):
                seen.append(ctx.request)
                return []

        status = []
        app = api.wsgi_app(api.ExampleServiceServer(Recording(), max_body_size=max_body_size), api.ExampleAdminServer(Admin()))
        body = b"".join(app(environ, lambda s, h: status.append((s, dict(h)))))
        return status[0], body, seen

    def test_mount_point_and_raw_path(self):
        (status, _), _, seen = self.run_app(_environ("/v1/ExampleService/GetItems", SCRIPT_NAME="/api"))
        self.assertEqual((status, seen[0].url), ("200 OK", "/v1/ExampleService/GetItems"))
        raw = "/api/v1/ExampleService/Get%49tems"
        (status, _), _, seen = self.run_app(_environ("/v1/ExampleService/GetItems", SCRIPT_NAME="/api", RAW_URI=raw + "?x=1", QUERY_STRING="x=1"))
        self.assertEqual((status, seen[0].url), ("200 OK", "/v1/ExampleService/Get%49tems?x=1"))
        # A raw path that does not agree with SCRIPT_NAME and PATH_INFO is ignored.
        (status, _), _, seen = self.run_app(_environ("/v1/ExampleService/GetItems", SCRIPT_NAME="/api", REQUEST_URI="/api2/v1/ExampleService/GetItems"))
        self.assertEqual((status, seen[0].url), ("200 OK", "/v1/ExampleService/GetItems"))

    def test_unknown_path_goes_to_the_first_server(self):
        (status, _), body, _ = self.run_app(_environ("/v1/Nope/Ping"))
        self.assertEqual((status, json.loads(body)["error"]), ("404 Not Found", "WebrpcBadRoute"))

    def test_body_is_read_up_to_the_limit(self):
        class Input(io.BytesIO):
            asked = None

            def read(self, size=-1):
                self.asked = size
                return super().read(size)

        # Without Content-Length, a terminated input is read up to one byte past the limit.
        wsgi_input = Input(b'{"x": "' + b"a" * 100 + b'"}')
        environ = _environ("/v1/ExampleService/GetItems", CONTENT_LENGTH="", **{"wsgi.input": wsgi_input, "wsgi.input_terminated": True})
        (status, headers), body, _ = self.run_app(environ, max_body_size=16)
        self.assertEqual((status, json.loads(body)["cause"]), ("400 Bad Request", "request body too large"))
        self.assertEqual(wsgi_input.asked, 17)
        self.assertEqual(headers["Content-Length"], str(len(body)))

    def test_content_length_with_many_leading_zeros(self):
        # Past the digit limit of int(), but a small length: read as such.
        (status, _), body, _ = self.run_app(_environ("/v1/ExampleService/GetItems", CONTENT_LENGTH="0" * 4301 + "2"))
        self.assertEqual((status, json.loads(body)), ("200 OK", {"items": []}))

    def test_rejected_request_is_not_read(self):
        class Unread(io.BytesIO):
            def read(self, size=-1):
                raise AssertionError("the body was read")

        cases = [
            (_environ("/v1/Nope/Ping"), "404 Not Found"),
            (_environ("/v1/ExampleService/GetItems", REQUEST_METHOD="PUT"), "405 Method Not Allowed"),
            (_environ("/v1/ExampleService/GetItems", CONTENT_TYPE="text/plain"), "400 Bad Request"),
            (_environ("/v1/ExampleService/GetItems", CONTENT_LENGTH="abc"), "400 Bad Request"),
            (_environ("/v1/ExampleService/GetItems", CONTENT_LENGTH="9" * 4301), "400 Bad Request"),
            (_environ("/v1/ExampleService/GetItems", CONTENT_LENGTH="17"), "400 Bad Request"),
            (_environ("/v1/ExampleService/GetItems", CONTENT_LENGTH="0" * 4301 + "17"), "400 Bad Request"),
        ]
        for environ, want in cases:
            environ["wsgi.input"] = Unread()
            (status, _), _, _ = self.run_app(environ, max_body_size=16)
            self.assertEqual(status, want, environ)


if __name__ == "__main__":
    unittest.main()
