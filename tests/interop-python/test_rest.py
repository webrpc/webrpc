"""REST routes (TestApiRest in test.gen.py, and the Rust interop's REST
schemas): the generated client over the generated server in process, and the
server's answers held to the Go REST server's (tests/server/rest_server_test.go,
gen/golang/helpers.go.tmpl): routing, Allow, params, statuses and headers.

python test_rest.py <server-rest.py> <client-rest.py> <argmeta-rest.py> <rest-empty.py>
    runs the in-process tests, with the modules test.sh generates.
python test_rest.py <url>
    runs the client suite against the Go REST server (webrpc-test -server -rest).
"""
import http.client
import importlib.util
import io
import json
import logging
import sys
import threading
import unittest
from datetime import UTC, datetime
from wsgiref.simple_server import WSGIRequestHandler, make_server

from common import api
from rest_service import TestApiRestImpl

JSON = {"Content-Type": "application/json"}


def run_client_suite(client):
    """The calls of the Go client suite (tests/client/rest.go), through the generated client."""
    assert client.create_item(api.CreateItemRequest(item=api.Item(id=7, name="alice"))).item.name == "alice"
    assert client.get_item(api.GetItemRequest(id=7, details=True)).item.name == "alice (details)"
    names = [item.name for item in client.list_items(api.ListItemsRequest(tags=["a", "b"], limit=5)).items]
    assert "q=false tags=[a b] limit=5" in names, names
    assert client.update_item(7, "bob").name == "bob"
    assert client.patch_item(7, "carol").name == "carol"
    assert client.patch_item(7, None).name == "carol"
    assert [item.name for item in client.query_items("carol")] == ["carol"]
    at = datetime(2026, 9, 3, 12, 30, 15, tzinfo=UTC)
    echo = client.echo_params("hello world/&?=", -42, True, 1.5, at, api.Status.NOT_AVAILABLE, ["x y", "z"], None)
    assert echo == "str=hello world/&?= num=-42 flag=true fl=1.5 ts=2026-09-03T12:30:15Z status=NOT_AVAILABLE tags=[x y z] opt=<nil>", echo
    echo = client.echo_params("", 0, False, 2.0, at, api.Status.AVAILABLE, [], "é ;%")
    assert echo == "str= num=0 flag=false fl=2 ts=2026-09-03T12:30:15Z status=AVAILABLE tags=[] opt=é ;%", echo
    assert client.get_child(1, 2) == "/items/1/children/2"
    assert client.get_item_status(7) == "latest status of item 7: carol"
    assert client.rpc_method(7).name == "carol"
    assert client.lookup_item(7).name == "carol"
    assert [item.name for item in client.find_items("carol")] == ["carol"]
    max_u256 = 2**256 - 1
    assert client.echo_big_int(max_u256, -42) == (max_u256, -42)
    assert client.echo_big_int(-7, max_u256) == (-7, max_u256)
    assert client.upsert_item(api.Item(id=10, name="zoe")).name == "zoe"
    assert client.upsert_item(api.Item(id=10, name="zed")).name == "zed"
    assert client.delete_item(7) is None  # a bodyless 204
    try:
        client.get_item(api.GetItemRequest(id=7))
    except api.UnexpectedValue as err:
        assert err.cause == "no item 7", err.cause
    else:
        raise AssertionError("expected UnexpectedValue")
    assert client.delete_item(10) is None  # a bodyless 200
    assert client.reset_items() is None
    assert client.purge_items() is None
    names = [item.name for item in client.list_items(api.ListItemsRequest(tags=[], limit=1)).items]
    assert names == ["q=false tags=[] limit=1"], names


def _load(name, path):
    spec = importlib.util.spec_from_file_location(name, path)
    module = importlib.util.module_from_spec(spec)
    sys.modules[name] = module
    spec.loader.exec_module(module)
    return module


def call(server, method, url, body=b"", headers=None):
    response = server.handle(api.HTTPRequest(method, url, headers or {}, body))
    return response.status, dict(response.headers), response.body.decode()


def cause(body):
    return json.loads(body)["cause"]


class Recorder:
    """A transport that keeps the requests and answers them with a server."""

    def __init__(self, server):
        self.server = server
        self.sent = []

    def __call__(self, request):
        self.sent.append(request)
        return self.server.handle(request)


def _rest_server():
    server = api.TestApiRestServer(TestApiRestImpl())
    status, _, body = call(server, "POST", "/rpc/items", b'{"item":{"id":7,"name":"seven"}}', JSON)
    assert status == 201, (status, body)
    return server


class ClientServerTest(unittest.TestCase):
    def test_client_suite_in_process(self):
        server = api.TestApiRestServer(TestApiRestImpl())
        run_client_suite(api.TestApiRestClient("http://test", server.handle))

    def test_client_requests(self):
        recorder = Recorder(_rest_server())
        client = api.TestApiRestClient("http://test/", recorder)
        client.get_item(api.GetItemRequest(id=7, details=False))
        client.list_items(api.ListItemsRequest(q="a b&c", tags=["x", "é"], limit=2))
        client.update_item(7, "n")
        client.delete_item(7)
        client.lookup_item  # noqa: B018 (the canonical route of a method with an alias is checked below)
        get, lst, put, delete = recorder.sent
        self.assertEqual((get.method, get.url, get.body), ("GET", "http://test/rpc/items/7?details=false", b""))
        self.assertNotIn("content-type", {name.lower() for name in get.headers})
        self.assertEqual(lst.url, "http://test/rpc/items?q=a+b%26c&tags=x&tags=%C3%A9&limit=2")
        self.assertEqual((put.method, put.url, json.loads(put.body)), ("PUT", "http://test/rpc/items/7", {"id": 7, "name": "n"}))
        self.assertEqual(put.headers["Content-Type"], "application/json")
        self.assertEqual((delete.method, delete.url, delete.body), ("DELETE", "http://test/rpc/items/7", b""))

    def test_canonical_route(self):
        recorder = Recorder(_rest_server())
        client = api.TestApiRestClient("http://test", recorder)
        self.assertEqual(client.lookup_item(7).name, "seven")
        self.assertEqual(client.find_items("sev")[0].name, "seven")
        self.assertEqual(client.rpc_method(7).name, "seven")
        self.assertEqual(
            [(r.method, r.url) for r in recorder.sent],
            [
                ("GET", "http://test/rpc/items/lookup/7"),
                ("GET", "http://test/rpc/items/find?q=sev"),
                ("POST", "http://test/rpc/TestApiRest/RpcMethod"),
            ],
        )

    def test_client_error_on_unrouted_status(self):
        server = _rest_server()
        with self.assertRaises(api.WebrpcBadRoute):
            api.TestApiRestClient("http://test/nope", server.handle).get_child(1, 2)

    def test_any_2xx_is_success(self):
        server = _rest_server()

        def transport(request):
            response = server.handle(request)
            return api.HTTPResponse(202, response.headers, response.body)

        self.assertEqual(api.TestApiRestClient("http://test", transport).get_child(1, 2), "/items/1/children/2")


class GoServerParityTest(unittest.TestCase):
    """The answers of tests/server/rest_server_test.go and tests/client/rest.go."""

    def setUp(self):
        self.server = _rest_server()

    def call(self, method, url, body=b"", headers=None):
        return call(self.server, method, url, body, headers)

    def test_path_param_decoded_once(self):
        for target, want in [
            ("/rpc/items/%2541", "%41"),
            ("/rpc/items/%25", "%"),
            ("/rpc/items/100%25", "100%"),
            ("/rpc/items/a%2Fb%2541", "a/b%41"),
            ("/rpc/items/%2537", "%37"),
            ("/rpc/items/not-a-number", "not-a-number"),
            ("/rpc/items/%C3%A9", "é"),
        ]:
            status, _, body = self.call("GET", target)
            self.assertEqual((status, cause(body)), (400, f"invalid path param 'id': {json.dumps(want, ensure_ascii=False)} is not a valid uint64"), target)

    def test_param_kinds(self):
        for query, want in [
            ("num=99999999999999999999", "invalid query param 'num': \"99999999999999999999\" is not a valid int64"),
            ("num=%EF%BC%91", "invalid query param 'num': \"１\" is not a valid int64"),
            ("flag=yes", "invalid query param 'flag': \"yes\" is not a valid bool"),
            ("fl=nan", "invalid query param 'fl': \"nan\" is not a valid float64"),
            ("fl=1e999", "invalid query param 'fl': \"1e999\" is not a valid float64"),
            ("fl=%2B1.5%20", "invalid query param 'fl': \"+1.5 \" is not a valid float64"),
            ("fl=1.5+", "invalid query param 'fl': \"1.5 \" is not a valid float64"),
            ("ts=2026-09-03", "invalid query param 'ts': \"2026-09-03\" is not a valid timestamp"),
            ("status=available", "invalid query param 'status': \"available\" is not a valid Status"),
        ]:
            params = dict(p.split("=") for p in "str=s&num=1&flag=T&fl=1&ts=2026-09-03T12:30:15Z&status=AVAILABLE".split("&"))
            key, value = query.split("=")
            params[key] = value
            url = "/rpc/items/echo/params?" + "&".join(f"{k}={v}" for k, v in params.items())
            status, _, body = self.call("GET", url)
            self.assertEqual((status, cause(body)), (400, want), query)
        status, _, body = self.call("GET", "/rpc/items/echo/params?str=&num=%2B7&flag=TRUE&fl=-0.25&ts=2026-09-03T14:30:15%2B02:00&status=NOT_AVAILABLE&tags=&opt=")
        self.assertEqual(status, 200, body)
        self.assertEqual(json.loads(body), {"echo": "str= num=7 flag=true fl=-0.25 ts=2026-09-03T12:30:15Z status=NOT_AVAILABLE tags=[] opt="})

    def test_bigint_params(self):
        # An optional "-" and decimal digits, past 64 bits too; int() alone would
        # also take "+", "_", spaces and non-ASCII digits.
        status, _, body = self.call("GET", f"/rpc/items/big/-{2**256 - 1}?n=007")
        self.assertEqual((status, json.loads(body)), (200, {"id": f"-{2**256 - 1}", "n": "7"}))
        for target, where, name, value in [
            ("/rpc/items/big/0x1f?n=1", "path", "id", "0x1f"),
            ("/rpc/items/big/%2B5?n=1", "path", "id", "+5"),
            ("/rpc/items/big/1?n=1e3", "query", "n", "1e3"),
            ("/rpc/items/big/1?n=1_000", "query", "n", "1_000"),
            ("/rpc/items/big/1?n=%205", "query", "n", " 5"),
            ("/rpc/items/big/1?n=", "query", "n", ""),
            ("/rpc/items/big/1?n=%EF%BC%91", "query", "n", "１"),
        ]:
            status, _, body = self.call("GET", target)
            want = f"invalid {where} param '{name}': {json.dumps(value, ensure_ascii=False)} is not a valid bigint"
            self.assertEqual((status, cause(body)), (400, want), target)

    def test_query_parsed_as_go(self):
        # A pair with ";" or a malformed escape is dropped, as Go's URL.Query does.
        for query, want in [("limit=3;x=1&limit=4", 4), ("limit=%zz&limit=5", 5), ("limit=6&limit=7", 6), ("q&limit=1", 1)]:
            status, _, body = self.call("GET", "/rpc/items?" + query)
            self.assertEqual(status, 200, (query, body))
            self.assertIn(f" limit={want}", json.loads(body)["items"][0]["name"], query)
        status, _, body = self.call("GET", "/rpc/items?q&limit=1")
        self.assertTrue(json.loads(body)["items"][0]["name"].startswith("q=true"), body)
        status, _, body = self.call("GET", "/rpc/items?limit=3")
        self.assertEqual(json.loads(body)["items"][0]["name"], "q=false tags=[] limit=3")
        status, _, body = self.call("GET", "/rpc/items?limit=4294967296")
        self.assertEqual((status, cause(body)), (400, "invalid query param 'limit': \"4294967296\" is not a valid uint32"))
        status, _, body = self.call("GET", "/rpc/items?limit=-1")
        self.assertEqual((status, cause(body)), (400, "invalid query param 'limit': \"-1\" is not a valid uint32"))
        status, _, body = self.call("GET", "/rpc/items?tags=a")
        self.assertEqual((status, cause(body)), (400, "missing query param 'limit'"))
        status, _, body = self.call("GET", "/rpc/items?limit=1&limit=x")
        self.assertEqual(status, 200, body)  # a scalar takes the first value

    def test_get_ignores_body_and_content_type(self):
        status, _, body = self.call("GET", "/rpc/items/7", b"not json", {"Content-Type": "text/plain"})
        self.assertEqual((status, json.loads(body)), (200, {"item": {"id": 7, "name": "seven"}}))

    def test_allow(self):
        for path, want in [
            ("/rpc/items", "GET, HEAD, POST, PUT"),
            ("/rpc/items/find", "DELETE, GET, HEAD, PATCH, PUT, QUERY"),
            ("/rpc/items/reset", "DELETE, GET, HEAD, PATCH, POST, PUT"),
            ("/rpc/items/echo/params", "GET, HEAD"),
            ("/rpc/items/7", "DELETE, GET, HEAD, PATCH, PUT"),
            ("/rpc/items/7/status/latest", "GET, HEAD"),
            ("/rpc/items/1/children/2", "GET, HEAD"),
            ("/rpc/TestApiRest/LookupItem", "POST"),
        ]:
            status, headers, body = self.call("OPTIONS", path)
            self.assertEqual((status, headers.get("Allow")), (405, want), path)
            self.assertEqual(cause(body), f"unsupported HTTP method OPTIONS (allowed: {want})", path)
        status, headers, body = self.call("GET", "/rpc/TestApiRest/RpcMethod")
        self.assertEqual((status, headers["Allow"], cause(body)), (405, "POST", "unsupported HTTP method GET (only POST is allowed)"))
        status, headers, body = self.call("HEAD", "/rpc/items/7/status/latest", b"")
        self.assertEqual((status, body), (200, ""))
        # HEAD is answered as GET, with GET's Content-Length and no body.
        _, _, get_body = self.call("GET", "/rpc/TestApiRest/LookupItem")
        status, headers, body = self.call("HEAD", "/rpc/TestApiRest/LookupItem")
        self.assertEqual((status, headers["Allow"], body, headers["Content-Length"]), (405, "POST", "", str(len(get_body))))
        self.assertEqual(cause(get_body), "unsupported HTTP method GET (allowed: POST)")

    def test_not_found(self):
        for target in ("/rpc%2Fitems", "/rpc/items%2F7", "/rpc/items/", "/rpc/nope", "/rpc/items/7/wrong", "/rpc/items//children/2"):
            self.assertEqual(self.call("GET", target)[0], 404, target)
        # A routed method answers only on its REST routes.
        self.assertEqual(self.call("POST", "/rpc/TestApiRest/GetItem", b'{"id":7}', JSON)[0], 404)
        status, headers, _ = self.call("POST", "/rpc/items/7", b"{}", JSON)
        self.assertEqual((status, headers["Allow"]), (405, "DELETE, GET, HEAD, PATCH, PUT"))

    def test_static_route_wins(self):
        status, _, body = self.call("GET", "/rpc/items/lookup/7")
        self.assertEqual((status, json.loads(body)["item"]["name"]), (200, "seven"))
        status, _, body = self.call("GET", "/rpc/items/echo/params")
        self.assertEqual((status, cause(body)), (400, "missing query param 'str'"))

    def test_content_type(self):
        self.assertEqual(self.call("PATCH", "/rpc/items/7")[0], 200)  # body fields, no body: no Content-Type needed
        self.assertEqual(self.call("PATCH", "/rpc/items/7", b'{"name":"x"}', {"Content-Type": "text/plain"})[0], 400)
        self.assertEqual(self.call("PATCH", "/rpc/items/7", b" ")[0], 400)  # a body, even blank, needs it
        self.assertEqual(self.call("PATCH", "/rpc/items/7", b" \n", JSON)[0], 200)  # blank JSON is {}
        self.assertEqual(self.call("PATCH", "/rpc/items/7", b"null", JSON)[0], 200)  # null keeps the path param
        status, _, body = self.call("PATCH", "/rpc/items/7", b"[]", JSON)
        self.assertEqual((status, cause(body)), (400, "failed to unmarshal request data: expected a JSON object"))
        status, _, body = self.call("POST", "/rpc/items", b'{"item":{"id":5,"name":"csrf"}}', {"Content-Type": "text/plain"})
        self.assertEqual(status, 400)
        self.assertEqual(cause(body), 'unsupported Content-Type "text/plain" (only application/json is allowed)')
        # No body fields: no check, and the JSON is parsed with unknown fields ignored.
        self.assertEqual(self.call("POST", "/rpc/items/reset", b'{"item":{"id":5,"name":"csrf"}}', {"Content-Type": "text/plain"})[0], 200)
        self.assertEqual(self.call("POST", "/rpc/items/reset", b"{")[0], 400)
        # The RPC path keeps its rule: always JSON.
        self.assertEqual(self.call("POST", "/rpc/TestApiRest/RpcMethod", b'{"id":7}')[0], 400)
        self.assertEqual(self.call("POST", "/rpc/TestApiRest/RpcMethod", b"", JSON)[0], 400)  # id is required

    def test_path_overwrites_body(self):
        self.call("POST", "/rpc/items", b'{"item":{"id":9,"name":"nine"}}', JSON)
        status, _, body = self.call("PUT", "/rpc/items/9", b'{"id": 1, "name": "dave"}', JSON)
        self.assertEqual((status, json.loads(body)), (200, {"item": {"id": 9, "name": "dave"}}))
        self.assertEqual(self.call("GET", "/rpc/items/1")[0], 400)

    def test_lookup_alias(self):
        status, _, body = self.call("POST", "/rpc/TestApiRest/LookupItem", b'{"id": 7}', JSON)
        self.assertEqual((status, json.loads(body)), (200, {"item": {"id": 7, "name": "seven"}}))
        status, _, body = self.call("QUERY", "/rpc/items/find", b'{"q": "sev"}', JSON)
        self.assertEqual((status, json.loads(body)), (200, {"items": [{"id": 7, "name": "seven"}]}))
        status, _, body = self.call("QUERY", "/rpc/items/find?q=sev", b"", JSON)
        self.assertEqual(status, 400, body)  # QUERY reads its body, not the query

    def test_success_codes(self):
        status, headers, body = self.call("POST", "/rpc/items", b'{"item":{"id":1,"name":"a"}}', JSON)
        self.assertEqual((status, headers["Content-Type"], headers["Content-Length"]), (201, "application/json", str(len(body))))
        # 200|201: the method's ctx.status picks one; unset or undeclared is 200.
        self.assertEqual(self.call("PUT", "/rpc/items", b'{"item":{"id":50,"name":"a"}}', JSON)[0], 201)
        self.assertEqual(self.call("PUT", "/rpc/items", b'{"item":{"id":50,"name":"a"}}', JSON)[0], 200)
        # 200|204 on an empty response: no body and no Content-Type on either.
        status, headers, body = self.call("DELETE", "/rpc/items/50")
        self.assertEqual((status, body), (204, ""))
        self.assertNotIn("Content-Type", headers)
        self.assertNotIn("Content-Length", headers)
        self.call("POST", "/rpc/items", b'{"item":{"id":10,"name":"a"}}', JSON)
        status, headers, body = self.call("DELETE", "/rpc/items/10")
        self.assertEqual((status, body, headers["Content-Length"]), (200, "", "0"))
        self.assertNotIn("Content-Type", headers)
        status, headers, body = self.call("POST", "/rpc/items/purge")
        self.assertEqual((status, body), (204, ""))
        self.assertNotIn("Content-Type", headers)
        # A 200-only empty response keeps its JSON body.
        status, headers, body = self.call("POST", "/rpc/items/reset")
        self.assertEqual((status, body, headers["Content-Type"]), (200, "{}", "application/json"))
        # An error on a bodyless route is a normal error response.
        status, headers, body = self.call("DELETE", "/rpc/items/404")
        self.assertEqual((status, headers["Content-Type"], cause(body)), (400, "application/json", "no item 404"))

    def test_status_selection(self):
        class Picky(TestApiRestImpl):
            def __init__(self, status):
                super().__init__()
                self.status = status

            def upsert_item(self, ctx, item):
                ctx.status = self.status
                return item

            def get_child(self, ctx, id, child_id):
                ctx.status = 201  # ignored: a single-code route
                return "child"

            def rpc_method(self, ctx, id):
                ctx.status = 201  # ignored: an RPC path
                return api.Item(id=id, name="rpc")

        for picked, want in [(201, 201), (200, 200), (None, 200), (418, 200), (204, 200)]:
            server = api.TestApiRestServer(Picky(picked))
            self.assertEqual(call(server, "PUT", "/rpc/items", b'{"item":{"id":1,"name":"a"}}', JSON)[0], want, picked)
        server = api.TestApiRestServer(Picky(201))
        self.assertEqual(call(server, "GET", "/rpc/items/1/children/2")[0], 200)
        self.assertEqual(call(server, "POST", "/rpc/TestApiRest/RpcMethod", b'{"id":1}', JSON)[0], 200)

    def test_head(self):
        status, headers, body = self.call("HEAD", "/rpc/items/7")
        self.assertEqual((status, body, headers["Content-Type"]), (200, "", "application/json"))
        self.assertNotIn("Content-Length", headers)  # as Go: the body is never encoded
        _, _, get_body = self.call("GET", "/rpc/items/99")
        status, headers, body = self.call("HEAD", "/rpc/items/99")
        self.assertEqual((status, body, headers["Content-Length"]), (400, "", str(len(get_body))))
        status, headers, body = self.call("HEAD", "/rpc/nope")
        self.assertEqual((status, body), (404, ""))

        ran = []

        class Counting(TestApiRestImpl):
            def get_item_status(self, ctx, id):
                ran.append(ctx.request.method)
                return "x"

        server = api.TestApiRestServer(Counting())
        self.assertEqual(call(server, "HEAD", "/rpc/items/1/status/latest")[0], 200)
        self.assertEqual(ran, ["HEAD"])  # HEAD runs the method

    def test_hooks_and_exceptions(self):
        seen = []

        class Broken(TestApiRestImpl):
            def reset_items(self, ctx):
                return {}["secret detail"]

        logging.disable(logging.CRITICAL)
        self.addCleanup(logging.disable, logging.NOTSET)
        server = api.TestApiRestServer(Broken(), on_error=lambda ctx, err: seen.append((ctx.method, type(err).__name__, repr(err.__cause__))))
        status, _, body = call(server, "POST", "/rpc/items/reset")
        self.assertEqual((status, json.loads(body)), (500, {"error": "WebrpcServerPanic", "code": -6, "msg": "server panic", "status": 500}))
        self.assertEqual(seen, [("ResetItems", "WebrpcServerPanic", "KeyError('secret detail')")])

        def auth(ctx):
            if ctx.headers.get("authorization") != "Bearer t":
                raise api.WebrpcBadRequest("no token")
            ctx.response_headers["X-Seen"] = ctx.method

        server = api.TestApiRestServer(TestApiRestImpl(), on_request=auth)
        self.assertEqual(call(server, "POST", "/rpc/items/reset")[0], 400)
        status, headers, _ = call(server, "POST", "/rpc/items/purge", headers={"Authorization": "Bearer t"})
        self.assertEqual((status, headers["X-Seen"]), (204, "PurgeItems"))


class WsgiTest(unittest.TestCase):
    def run_app(self, server, environ):
        captured = {}
        env = {"REQUEST_METHOD": "GET", "SCRIPT_NAME": "", "QUERY_STRING": "", "wsgi.input": io.BytesIO(b"")}
        env.update(environ)
        body = b"".join(api.wsgi_app(server)(env, lambda status, headers: captured.update(status=status, headers=dict(headers))))
        return int(captured["status"][:3]), captured["headers"], body.decode()

    def test_paths(self):
        server = _rest_server()
        self.assertEqual(self.run_app(server, {"PATH_INFO": "/rpc/items/7"})[0], 200)
        self.assertEqual(self.run_app(server, {"PATH_INFO": "/rpc/items", "QUERY_STRING": "limit=2&tags=a&tags=b"})[2].count("tags=[a b] limit=2"), 1)
        # A mount point: the app sees the path below it.
        self.assertEqual(self.run_app(server, {"SCRIPT_NAME": "/api", "PATH_INFO": "/rpc/items/7", "REQUEST_URI": "/api/rpc/items/7?x=1"})[0], 200)
        self.assertEqual(self.run_app(server, {"SCRIPT_NAME": "/api2", "PATH_INFO": "/api/rpc/items/7"})[0], 404)
        # The raw path keeps "%2F" inside a segment; the decoded PATH_INFO alone is not decoded again.
        status, _, body = self.run_app(server, {"PATH_INFO": "/rpc/items/a/b%41", "REQUEST_URI": "/rpc/items/a%2Fb%2541"})
        self.assertEqual((status, cause(body)), (400, "invalid path param 'id': \"a/b%41\" is not a valid uint64"))
        status, _, body = self.run_app(server, {"PATH_INFO": "/rpc/items/100%"})
        self.assertEqual((status, cause(body)), (400, "invalid path param 'id': \"100%\" is not a valid uint64"))
        status, _, body = self.run_app(server, {"PATH_INFO": "/rpc/items/\u00c3\u00a9"})
        self.assertEqual((status, cause(body)), (400, "invalid path param 'id': \"é\" is not a valid uint64"))

    def test_bodyless_and_head(self):
        server = _rest_server()
        status, headers, body = self.run_app(server, {"REQUEST_METHOD": "DELETE", "PATH_INFO": "/rpc/items/7"})
        self.assertEqual((status, body), (204, ""))
        self.assertNotIn("Content-Length", headers)
        status, headers, body = self.run_app(server, {"REQUEST_METHOD": "HEAD", "PATH_INFO": "/rpc/items/7"})
        self.assertEqual((status, body), (400, ""))
        server = _rest_server()
        # No Content-Length and an input that is not terminated: no body is read,
        # so none needs a Content-Type, and the optional body field is absent.
        status, _, body = self.run_app(server, {"REQUEST_METHOD": "PATCH", "PATH_INFO": "/rpc/items/7", "wsgi.input": io.BytesIO(b"x")})
        self.assertEqual((status, json.loads(body)), (200, {"item": {"id": 7, "name": "seven"}}))
        # A terminated input is read, and its body needs JSON.
        terminated = {"REQUEST_METHOD": "PATCH", "PATH_INFO": "/rpc/items/7", "wsgi.input": io.BytesIO(b'{"name":"x"}'), "wsgi.input_terminated": True}
        status, _, body = self.run_app(server, terminated)
        self.assertEqual((status, cause(body)), (400, 'unsupported Content-Type "" (only application/json is allowed)'))
        status, _, body = self.run_app(server, {**terminated, "wsgi.input": io.BytesIO(b'{"name":"x"}'), "CONTENT_TYPE": "application/json"})
        self.assertEqual((status, json.loads(body)), (200, {"item": {"id": 7, "name": "x"}}))
        status, _, _ = self.run_app(server, {"REQUEST_METHOD": "POST", "PATH_INFO": "/rpc/items/reset", "CONTENT_LENGTH": "0"})
        self.assertEqual(status, 200)


class WsgirefTest(unittest.TestCase):
    """Content-Length over a real WSGI server: wsgiref adds one to a response
    without it unless the app's iterable has no len()."""

    def test_content_length(self):
        server = _rest_server()
        call(server, "POST", "/rpc/items", b'{"item":{"id":10,"name":"ten"}}', JSON)
        httpd = make_server("127.0.0.1", 0, api.wsgi_app(server), handler_class=QuietHandler)
        threading.Thread(target=httpd.serve_forever, daemon=True).start()
        self.addCleanup(httpd.server_close)
        self.addCleanup(httpd.shutdown)
        for method, path, status, length in [
            ("HEAD", "/rpc/items/7", 200, None),
            ("HEAD", "/rpc/items/99", 400, "x"),
            ("GET", "/rpc/items/7", 200, "x"),
            ("DELETE", "/rpc/items/10", 200, "0"),
            ("DELETE", "/rpc/items/7", 204, None),
        ]:
            connection = http.client.HTTPConnection("127.0.0.1", httpd.server_address[1])
            self.addCleanup(connection.close)
            connection.request(method, path)
            response = connection.getresponse()
            response.read()
            got = response.getheader("Content-Length")
            self.assertEqual(response.status, status, (method, path))
            if length == "x":
                self.assertIsNotNone(got, (method, path))
                self.assertNotEqual(got, "0", (method, path))
            else:
                self.assertEqual(got, length, (method, path))


class QuietHandler(WSGIRequestHandler):
    def log_message(self, *args):
        pass


class RestSchemasTest(unittest.TestCase):
    """The Rust interop's REST schemas, served and called in process: every
    param kind, empty responses, success codes, json renames and json = -."""

    @classmethod
    def setUpClass(cls):
        cls.sr = _load("server_rest", MODULES[0])
        cls.cr = _load("client_rest", MODULES[1])
        cls.am = _load("argmeta_rest", MODULES[2])
        cls.re = _load("rest_empty", MODULES[3])

    def test_empty_struct_on_empty_body(self):
        # Only a route that declares 204 or 205 may answer without a body.
        re = self.re
        for status in (200, 204, 205):
            client = re.RestEmptyClient("http://test", lambda request, status=status: re.HTTPResponse(status))
            self.assertEqual(client.delete(), re.Empty(), status)
            self.assertEqual(client.reset(), re.Empty(), status)
            for method in (client.rpc, client.get):
                with self.assertRaises(re.WebrpcBadResponse, msg=(status, method)):
                    method()
        client = re.RestEmptyClient("http://test", lambda request: re.HTTPResponse(200, JSON, b'{"e":{}}'))
        self.assertEqual((client.rpc(), client.get(), client.delete()), (re.Empty(), re.Empty(), re.Empty()))

    def test_server_rest_params(self):
        sr = self.sr

        class Impl:
            def get_path(self, ctx, i8, u64, f32, flag, kind, region, at):
                return i8, u64, f32, flag, kind, region, at

            def get_lists(self, ctx, ints, kinds, ats, blob, opt_blob, flags):
                return ints, kinds, ats, blob, opt_blob, flags

            def keywords(self, ctx, type, match):
                return type, match

            def get_item(self, ctx, id, verbose):
                return id, verbose

            def search(self, ctx, q, limit):
                return q, limit

            def post_hidden(self, ctx, hidden):
                return hidden

            def get_hidden_only(self, ctx, hidden_only):
                return hidden_only

            def post_shapes(self, ctx, shapes):
                return shapes

            def root(self, ctx):
                return True

        server = sr.ServerRestServer(Impl())
        client = sr.ServerRestClient("http://test/", Recorder(server))
        at = datetime(2026, 1, 2, 3, 4, 5, tzinfo=UTC)
        self.assertEqual(client.get_path(-128, 2**64 - 1, 1.5, False, sr.Kind.ALPHA, sr.Region.EU, at), (-128, 2**64 - 1, 1.5, False, sr.Kind.ALPHA, sr.Region.EU, at))
        sent = client._transport.sent[-1]
        self.assertEqual(sent.url, "http://test/api/v2/path/-128/18446744073709551615/1.5/false/alpha_wire/eu-west/2026-01-02T03%3A04%3A05Z")
        lists = ([1, -2], [sr.Kind.BETA, sr.Kind.ALPHA], [at], b"\x00\xff", None, [True, False])
        self.assertEqual(client.get_lists(*lists), lists)
        self.assertEqual(
            client._transport.sent[-1].url,
            "http://test/api/v2/lists?ints=1&ints=-2&kinds=BETA&kinds=alpha_wire&ats=2026-01-02T03%3A04%3A05Z&blob=0&blob=255&flags=true&flags=false",
        )
        # Empty lists send no query pairs: an optional one comes back absent, as from Go.
        self.assertEqual(client.get_lists([], [], None, b"", b"", None), ([], [], None, b"", None, None))
        status, _, body = call(server, "GET", "/api/v2/lists?blob=256")
        self.assertEqual((status, cause(body)), (400, "invalid query param 'blob': \"256\" is not a valid uint8"))
        status, _, body = call(server, "GET", "/api/v2/path/-129/1/1/t/BETA/us-east/2026-01-02T03:04:05Z")
        self.assertEqual((status, cause(body)), (400, "invalid path param 'i8': \"-129\" is not a valid int8"))
        status, _, body = call(server, "GET", "/api/v2/path/1/1/3.5e38/t/BETA/us-east/2026-01-02T03:04:05Z")
        self.assertEqual((status, cause(body)), (400, "invalid path param 'f32': \"3.5e38\" is not a valid float32"))
        status, _, body = call(server, "GET", "/api/v2/path/1/1/1/t/GAMMA/us-east/2026-01-02T03:04:05Z")
        self.assertEqual((status, cause(body)), (400, "invalid path param 'kind': \"GAMMA\" is not a valid Kind"))
        status, _, body = call(server, "GET", "/api/v2/path/1/1/1/t/BETA/US/2026-01-02T03:04:05Z")
        self.assertEqual((status, cause(body)), (400, "invalid path param 'region': \"US\" is not a valid Region"))
        # Params declared in another order than the path: bound by name.
        self.assertEqual(client.keywords("a b", "c/d"), ("a b", "c/d"))
        self.assertEqual(client._transport.sent[-1].url, "http://test/api/v2/kw/a%20b/c%2Fd")
        for bad in ("", ".", ".."):
            with self.assertRaises(sr.WebrpcBadRequest) as caught:
                client.keywords(bad, "x")
            self.assertEqual(caught.exception.cause, f"invalid path param 'type': {json.dumps(bad)}")
        self.assertEqual(client.get_item(5, True), (5, True))
        self.assertEqual(client._transport.sent[-1].url, "http://test/api/v2/items/5?verbose=true")
        self.assertEqual(json.loads(call(server, "GET", "/api/v2/items/5/alias")[2]), {"id": 5})
        self.assertEqual(json.loads(call(server, "POST", "/api/v2/ServerRest/GetItem", b'{"id":5}', JSON)[2]), {"id": 5})
        self.assertEqual(client.search("q", None), ("q", None))
        self.assertEqual(client._transport.sent[-1].method, "QUERY")
        self.assertEqual(json.loads(call(server, "GET", "/api/v2/search?q=x&limit=3")[2]), {"q": "x", "limit": 3})
        self.assertTrue(client.root())
        self.assertEqual(client._transport.sent[-1].url, "http://test/api/v2")  # "/" under the basepath, as Go
        # json = -: the hidden field is not generated, so on the wire nowhere, nor a param.
        hidden = client.post_hidden(sr.Hidden(id=3, name="n"))
        self.assertEqual((hidden.id, hidden.name), (3, "n"))
        self.assertEqual((client._transport.sent[-1].url, json.loads(client._transport.sent[-1].body)), ("http://test/api/v2/hidden/3", {"id": 3, "name": "n"}))
        self.assertEqual(client.get_hidden_only(sr.HiddenOnly()), sr.HiddenOnly())
        self.assertEqual((client._transport.sent[-1].url, client._transport.sent[-1].body), ("http://test/api/v2/hidden", b""))
        # A bigint travels in the body.
        shapes = sr.Shapes(
            id=1, kind=sr.Kind.BETA, region=sr.Region.US, at=at, meta={}, kinds={sr.Kind.ALPHA: sr.Region.EU}, blob=b"b",
            node=sr.Node(id=1, label="l", children=[]), tags=[], big=2**70, extra=None, type="t",
        )
        got = client.post_shapes(shapes)
        self.assertEqual(got, shapes)
        self.assertEqual(client._transport.sent[-1].url, "http://test/api/v2/shapes/1/BETA/us-east")
        self.assertEqual(json.loads(client._transport.sent[-1].body)["big"], "1180591620717411303424")

    def test_server_rest_empty_responses(self):
        sr = self.sr

        class Impl:
            def __init__(self, status=None):
                self.status = status

            def delete_empty(self, ctx, id):
                ctx.status = self.status
                return sr.Empty()

            def reset(self, ctx):
                return None

            def reset_maybe(self, ctx):
                ctx.status = self.status

            def reset_content(self, ctx):
                return None

            def create(self, ctx, name, node):
                ctx.status = self.status
                return 1, node

            def rpc(self, ctx, id):
                return id

        for status in (204, 200, None):
            server = sr.ServerRestServer(Impl(status))
            client = sr.ServerRestClient("http://test", server.handle)
            want = 204 if status == 204 else 200
            for verb, path, method in [("DELETE", "/api/v2/empty/1", lambda: client.delete_empty(1)), ("POST", "/api/v2/reset/maybe", client.reset_maybe)]:
                got, headers, body = call(server, verb, path)
                self.assertEqual((got, body), (want, ""), (status, path))
                self.assertNotIn("Content-Type", headers)
                self.assertEqual(headers.get("Content-Length"), None if want == 204 else "0")
                result = method()
                self.assertEqual(result, sr.Empty() if path.endswith("/1") else None)
        server = sr.ServerRestServer(Impl())
        client = sr.ServerRestClient("http://test", server.handle)
        got, headers, body = call(server, "PATCH", "/api/v2/reset/content")
        self.assertEqual((got, body, headers["Content-Length"]), (205, "", "0"))
        self.assertNotIn("Content-Type", headers)
        self.assertIsNone(client.reset_content())
        self.assertEqual(call(server, "POST", "/api/v2/reset"), (200, {"Webrpc": sr.WEBRPC_HEADER_VALUE, "Content-Type": "application/json", "Content-Length": "2"}, "{}"))
        self.assertIsNone(client.reset())
        # 201|202: unset is 200, as Go's implicit WriteHeader.
        for status, want in [(202, 202), (201, 201), (None, 200)]:
            server = sr.ServerRestServer(Impl(status))
            self.assertEqual(call(server, "POST", "/api/v2/items", b'{"name":"n"}', JSON)[0], want)
            self.assertEqual(sr.ServerRestClient("http://test", server.handle).create("n", None), (1, None))
        # A succinct empty-struct result on a bodyless 2xx is the empty struct.
        cr = self.cr

        def bodyless(request):
            return cr.HTTPResponse(204)

        self.assertEqual(cr.ClientRestClient("http://test", bodyless).delete_empty_struct(1), cr.Empty())
        with self.assertRaises(cr.WebrpcBadResponse):
            cr.ClientRestClient("http://test", bodyless).get_slug("s", None)

    def test_client_rest_requests(self):
        cr = self.cr
        sent = []

        def transport(request):
            sent.append(request)
            return cr.HTTPResponse(200, JSON, b'{"ok":true}')

        client = cr.ClientRestClient("http://test", transport)
        client.get_bytes(b"\x01\xfe", None)
        client.get_bytes(b"", b"")
        client.get_slug("a/b %é", "x;y")
        client.get_mixed("1", "2", "3")
        client.get_hidden(cr.HiddenOnlyRequest())
        client.post_hidden(cr.HiddenOnlyRequest())
        client.post_skip_with_body(cr.SkipWithBodyRequest(id=4, name="n"))
        client.get_enum_and_time(cr.RestKind.ALPHA, cr.RestRegion.US, datetime(2026, 1, 2, tzinfo=UTC), None)
        self.assertEqual(
            [(r.method, r.url, r.body) for r in sent],
            [
                ("GET", "http://test/rpc/bytes?req=1&req=254", b""),
                ("GET", "http://test/rpc/bytes", b""),
                ("GET", "http://test/rpc/slugs/a%2Fb%20%25%C3%A9?q=x%3By", b""),
                ("GET", "http://test/rpc/mix/1/2/mid/3/end", b""),
                ("GET", "http://test/rpc/hidden", b""),
                ("POST", "http://test/rpc/hidden", b"{}"),
                ("POST", "http://test/rpc/skip/4", b'{"id":4,"name":"n"}'),
                ("GET", "http://test/rpc/enum-time/alpha_wire/us-east?at=2026-01-02T00%3A00%3A00Z", b""),
            ],
        )

        class Impl:
            def get_bytes(self, ctx, req, opt):
                return req == b"\x01\xfe" and opt is None

            def get_enum_and_time(self, ctx, kind, region, at, opt_kind):
                return (kind, region, opt_kind) == (cr.RestKind.ALPHA, cr.RestRegion.US, cr.RestKind.BETA)

            def get_slug(self, ctx, slug, q):
                return (slug, q) == ("a/b %é", "x;y")

        client = cr.ClientRestClient("http://test", cr.ClientRestServer(Impl()).handle)
        self.assertTrue(client.get_bytes(b"\x01\xfe", None))
        self.assertTrue(client.get_enum_and_time(cr.RestKind.ALPHA, cr.RestRegion.US, datetime(2026, 1, 2, tzinfo=UTC), cr.RestKind.BETA))
        self.assertTrue(client.get_slug("a/b %é", "x;y"))

    def test_argmeta_renames(self):
        am = self.am
        seen = []

        class Impl:
            def update(self, ctx, user_id, display_name, note, secret, profile):
                seen.append((user_id, display_name, note, secret))
                return f"{display_name}#{user_id}"

            def find(self, ctx, first_name):
                seen.append(first_name)
                return 3

            def hide(self, ctx, secret, token):
                seen.append((secret, token))

        recorder = Recorder(am.ArgMetaRestServer(Impl()))
        client = am.ArgMetaRestClient("http://test", recorder)
        self.assertEqual(client.update(42, "Ann", "n", "s", None), "Ann#42")
        self.assertEqual(client.find("Bo"), 3)
        self.assertIsNone(client.hide("s", "t"))
        update, find, hide = recorder.sent
        # The path param is named userId in the route and user_id in the body;
        # an argument with json = - is not sent, and is its zero value.
        self.assertEqual((update.url, json.loads(update.body)), ("http://test/rpc/users/42", {"user_id": 42, "display_name": "Ann", "n": "n"}))
        self.assertEqual(find.url, "http://test/rpc/users?firstName=Bo")
        self.assertEqual((hide.url, hide.body), ("http://test/rpc/hide", b"{}"))
        self.assertEqual(seen, [(42, "Ann", "n", ""), "Bo", ("", None)])
        # A "-" key in the body is not the hidden argument.
        status, _, _ = call(recorder.server, "POST", "/rpc/hide", b'{"-": "x", "secret": "y", "token": "z"}', JSON)
        self.assertEqual((status, seen[-1]), (200, ("", None)))
        # The path param wins over the body's key.
        status, _, body = call(recorder.server, "POST", "/rpc/users/7", b'{"user_id": 1, "display_name": "x"}', JSON)
        self.assertEqual((status, json.loads(body)), (200, {"full_name": "x#7"}))
        status, _, body = call(recorder.server, "GET", "/rpc/users?first_name=Bo")
        self.assertEqual((status, cause(body)), (400, "missing query param 'firstName'"))


if __name__ == "__main__":
    if len(sys.argv) == 2 and sys.argv[1].startswith("http"):
        run_client_suite(api.TestApiRestClient(sys.argv[1]))
        print("PYTHON REST CLIENT OK")
    else:
        MODULES = sys.argv[1:5]
        if len(MODULES) != 4:
            sys.exit(__doc__)
        unittest.main(argv=sys.argv[:1])
