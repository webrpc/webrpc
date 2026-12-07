"""Wire-format tests of the generated wire.gen.py: the decode and encode rules
of each webrpc type (plan section 4.4), in both directions, and the server and
client paths around them."""
import base64
import contextlib
import importlib.util
import inspect
import io
import json
import logging
import pathlib
import socket
import struct
import sys
import threading
import typing
from datetime import UTC, datetime, timedelta, timezone, tzinfo
from wsgiref.simple_server import WSGIRequestHandler, make_server

_path = pathlib.Path(__file__).parent / "wire.gen.py"
_spec = importlib.util.spec_from_file_location("wire_gen", _path)
api = importlib.util.module_from_spec(_spec)
sys.modules[_spec.name] = api
_spec.loader.exec_module(api)


def _serve(impl, method, raw, content_length=True, environ=None):
    """Posts raw bytes to the generated server and returns (status, response bytes)."""
    status = []
    env = {
        "REQUEST_METHOD": "POST",
        "PATH_INFO": f"/rpc/Wire/{method}",
        "CONTENT_TYPE": "application/json",
        "wsgi.input": io.BytesIO(raw),
    }
    if content_length:
        env["CONTENT_LENGTH"] = str(len(raw))
    env.update(environ or {})
    out = b"".join(api.wsgi_app(api.WireServer(impl))(env, lambda s, h: status.append(s)))
    return status[0], out


def _call(impl, method, body, content_length=True, environ=None):
    """Posts a JSON body to the generated server and returns (status, JSON)."""
    status, out = _serve(impl, method, json.dumps(body).encode(), content_length, environ)
    return status, json.loads(out)


_NO_JSON = object()


def _http(status, json_body=_NO_JSON, content=b""):
    """A response for a client's transport to return."""
    if json_body is not _NO_JSON:
        content = json.dumps(json_body).encode()
    return api.HTTPResponse(status, {}, content)


def _client(respond):
    """A generated client whose requests are answered by respond(request)."""
    return api.WireClient("http://x", transport=respond)


def _replying(body, seen=None):
    """A client that records each request body in seen and answers 200 with body."""

    def respond(request):
        if seen is not None:
            seen.append(json.loads(request.body))
        return _http(200, body)

    return _client(respond)


def _rejects(fn, errors=(TypeError, ValueError)):
    try:
        fn()
    except errors:
        return True
    return False


@contextlib.contextmanager
def _logs():
    """Collects the records the generated module logs."""
    records = []
    handler = logging.Handler()
    handler.emit = records.append
    logger = logging.getLogger(api.__name__)
    logger.addHandler(handler)
    try:
        yield records
    finally:
        logger.removeHandler(handler)


def _scalars(**change):
    wire = {
        "i8": -8,
        "u8": 8,
        "u64": 2**64 - 1,
        "f32": 1.5,
        "f64": 0.1,
        "at": "2020-01-01T00:00:00Z",
        "big": "-123456789012345678901234567890",
        "country": "Canada",
        "kind": "ADMIN",
        "byCountry": {"USA": 1},
        "byId": {"-7": "x"},
        "byCode": {"7": "x"},
        "anything": {"nested": [1, True, "ok", None]},
    }
    wire.update(change)
    return wire


# 4.4 struct: from_dict takes an object, ignores unknown keys, never returns None.
def test_struct_decodes_an_object_and_ignores_unknown_keys():
    assert api.User.from_dict({"id": 1, "extra": "ignored"}) == api.User(id=1)
    assert api.User(id=1).to_dict() == {"id": 1}
    for name, value in {"list": [], "string": "x", "null": None}.items():
        assert _rejects(lambda: api.Team.from_dict({"users": [value], "kind": "User"})), name
    assert dataclass_kw_only(api.User)


def dataclass_kw_only(cls):
    try:
        cls(1)
    except TypeError:
        return True
    return False


# 4.4 required struct-typed field, argument or output: null or missing is None.
def test_required_structs_accept_null_both_ways():
    for wire in ({"parent": None, "children": []}, {"children": []}):
        tree = api.Tree.from_dict(wire)
        assert tree.parent is None and tree.children == [] and tree.by_name == {}, wire
    tree = api.Tree(parent=api.Tree(parent=None, children=[], by_name={}), children=[], by_name={})
    assert tree.to_dict() == {"parent": {"parent": None, "children": [], "byName": {}}, "children": [], "byName": {}}
    assert api.AliasHolder.from_dict({"user": None}) == api.AliasHolder(user=None)
    assert api.AliasHolder.from_dict({}) == api.AliasHolder(user=None)
    assert api.AliasHolder(user=None).to_dict() == {"user": None}

    seen = []
    assert _replying({"user": None}, seen).alias_struct(None) is None
    assert _replying({}).alias_struct(None) is None
    assert seen == [{"user": None}]

    class Impl:
        def alias_struct(self, ctx, user):
            assert user is None
            return None

    assert _call(Impl(), "AliasStruct", {"user": None}) == ("200 OK", {"user": None})
    assert _call(Impl(), "AliasStruct", {}) == ("200 OK", {"user": None})

    # A list or map of structs refuses a null element.
    for wire in ({"children": [None]}, {"byName": {"a": None}}):
        assert _rejects(lambda: api.Tree.from_dict(wire)), wire
        status, body = _call(Impl(), "EchoTree", {"tree": wire})
        assert (status, body["error"]) == ("400 Bad Request", "WebrpcBadRequest"), body
        try:
            _replying({"tree": wire}).echo_tree(None)
        except api.WebrpcBadResponse:
            pass
        else:
            raise AssertionError(f"{wire}: expected WebrpcBadResponse")


# 4.4 optional field or argument: omitted when None; missing or null is None.
def test_unset_optionals_are_omitted():
    assert api.Opt(need="n").to_dict() == {"need": "n"}
    assert api.Opt(need="n", may="m").to_dict() == {"need": "n", "may": "m"}
    assert api.Opt.from_dict({"need": "n", "may": None}) == api.Opt(need="n")
    assert api.Opt.from_dict({"need": "n"}) == api.Opt(need="n")

    seen = []
    assert _replying({"z": None, "w": "w"}, seen).maybe(None, "y") == (None, "w")
    assert seen == [{"y": "y"}]

    class Impl:
        def maybe(self, ctx, x, y):
            assert x is None
            return None, "w"

    assert _call(Impl(), "Maybe", {"x": None, "y": "y"}) == ("200 OK", {"w": "w"})
    assert _call(Impl(), "Maybe", {"y": "y"}) == ("200 OK", {"w": "w"})


# 4.4 enum: the wire value; "" is the first member, also as a map key.
def test_enums():
    data = api.Data(k=api.Kind.Admin, c=api.Country.CA)
    assert data.to_dict() == {"k": "ADMIN", "c": "Canada"}
    assert api.Data.from_dict({"k": "ADMIN", "c": "Canada"}) == data
    assert api.Data.from_dict({"k": "", "c": ""}) == data
    assert _rejects(lambda: api.Data.from_dict({"k": "NOPE", "c": "Canada"}))
    assert _rejects(lambda: api.Data.from_dict({"k": "Admin", "c": "Canada"}))  # the member name is not the wire value
    assert _rejects(lambda: api.Data.from_dict({"c": "Canada"}))  # a missing enum is an error

    scalars = api.Scalars.from_dict(_scalars(byCountry={"": 1, "USA": 2}))
    assert scalars.by_country == {api.Country.CA: 1, api.Country.US: 2}
    assert scalars.to_dict()["byCountry"] == {"Canada": 1, "USA": 2}
    for keys in ({"": 1, "Canada": 2}, {"Canada": 2, "": 1}):
        assert _rejects(lambda: api.Scalars.from_dict(_scalars(byCountry=keys))), keys

    # An enum without members has no first member: every value is an error.
    assert list(api.Nothing) == []
    for value in ("", "x", None):
        assert _rejects(lambda: api.HasNothing.from_dict({"n": value})), value


# 4.4 alias: as the aliased type.
def test_aliases():
    wire = {"users": [{"id": 1}], "nested": [{"id": 2}], "kind": "User"}
    team = api.Team.from_dict(wire)
    assert team == api.Team(users=[api.User(id=1)], nested=[api.User(id=2)], kind=api.Kind.User)
    assert team.to_dict() == wire
    assert api.K2.__value__ is api.Kind
    assert api.Users.__value__ == list[api.User]
    assert api.Blob.__value__ is bytes


# 4.4 integers: range-checked; booleans and floats (also 1.0) are refused.
def test_integers():
    assert api.Scalars.from_dict(_scalars()).u64 == 2**64 - 1
    assert api.Scalars.from_dict(_scalars(byId={"-9223372036854775808": "min"})).by_id == {-(2**63): "min"}
    # As in Go, a signed key may carry a "+" and an unsigned one may not.
    assert api.Scalars.from_dict(_scalars(byId={"+7": "x"})).by_id == {7: "x"}
    assert api.Scalars.from_dict(_scalars(byCode={"4294967295": "x"})).by_code == {2**32 - 1: "x"}
    for change in (
        {"i8": 128},
        {"i8": -129},
        {"u8": -1},
        {"u8": 256},
        {"u64": 2**64},
        {"u8": True},
        {"u8": 1.0},
        {"u8": "1"},
        {"byId": {"1_0": "x"}},
        {"byId": {" 1": "x"}},
        {"byId": {"9223372036854775808": "x"}},
        {"byId": {"+9223372036854775808": "x"}},
        {"byId": {"+-1": "x"}},
        {"byId": {"+": "x"}},
        {"byCode": {"+1": "x"}},
        {"byCode": {"-1": "x"}},
        {"byCode": {"4294967296": "x"}},
    ):
        assert _rejects(lambda: api.Scalars.from_dict(_scalars(**change))), change


# 4.4 floats: finite both ways; float32 is range-checked; an integer is a float.
def test_floats():
    scalars = api.Scalars.from_dict(_scalars(f32=1, f64=2))
    assert (scalars.f32, scalars.f64) == (1.0, 2.0) and type(scalars.f32) is float
    # float32 is rounded to the nearest float32, as Go does. Go writes the
    # largest float32 as 3.4028235e+38, which is above it as a float64.
    float32_max = struct.unpack("<f", bytes.fromhex("ffff7f7f"))[0]
    for sign in (1, -1):
        assert api.Scalars.from_dict(_scalars(f32=sign * 3.4028235e38)).f32 == sign * float32_max
        # Exactly halfway to 2**128 rounds to even, which is infinity: Go refuses it.
        assert _rejects(lambda: api.Scalars.from_dict(_scalars(f32=sign * (2.0**128 - 2.0**103))))
        assert _rejects(lambda: api.Scalars.from_dict(_scalars(f32=sign * 3.4028236e38)))
    assert api.Scalars.from_dict(_scalars(f32=1.1)).f32 == struct.unpack("<f", struct.pack("<f", 1.1))[0] != 1.1
    assert api.Scalars.from_dict(_scalars(f64=1.1)).f64 == 1.1
    for change in ({"f32": 3.5e38}, {"f64": float("nan")}, {"f64": float("inf")}, {"f64": True}, {"f64": "1.5"}, {"f32": 10**400}):
        assert _rejects(lambda: api.Scalars.from_dict(_scalars(**change))), change

    class Impl:
        def echo_scalars(self, ctx, scalars):
            return scalars

    base = json.dumps({"scalars": _scalars()})
    assert _serve(Impl(), "EchoScalars", base.encode())[0] == "200 OK"
    for token in ("NaN", "Infinity", "-Infinity", "1e400"):
        for old, new in (('"f64": 0.1', '"f64": ' + token), ('"nested": [1', '"nested": [' + token + ", 1")):  # a float field, and inside any
            raw = base.replace(old, new)
            assert raw != base
            status, out = _serve(Impl(), "EchoScalars", raw.encode())
            cause = json.loads(out)["cause"]
            assert status == "400 Bad Request" and cause.startswith("failed to unmarshal request data: "), (token, new, out)
        for raw in (b'{"f": %s}' % token.encode(),):
            try:
                _client(lambda request, raw=raw: _http(200, content=raw)).ratio()
            except api.WebrpcBadResponse:
                continue
            raise AssertionError(f"{token}: expected WebrpcBadResponse")


# 4.4 bigint: a quoted decimal string.
def test_bigint():
    assert api.Big.from_dict({"n": "123"}).n == 123
    assert api.Big.from_dict({"n": "-123"}).n == -123
    assert api.Big.from_dict({"n": 123}).n == 123
    assert api.Big(n=-(10**30)).to_dict() == {"n": "-" + "1" + "0" * 30}
    for name, value in {"bool": True, "float": 1.5, "list": [1], "word": "x", "underscore": "1_000", "spaces": " 12 ", "plus": "+1"}.items():
        assert _rejects(lambda: api.Big.from_dict({"n": value})), name


# 4.4 timestamp: RFC 3339 with an offset; encoded in UTC with Z; a naive value is refused.
def test_timestamps():
    at = api.Scalars.from_dict(_scalars(at="2020-01-01T01:00:00.123456789+01:00")).at
    assert at == datetime(2020, 1, 1, 0, 0, 0, 123456, tzinfo=UTC)
    assert api.Scalars.from_dict(_scalars(at="0001-01-01T00:00:00Z")).at == datetime(1, 1, 1, tzinfo=UTC)
    for text in ("2020-01-01T00:00:00", "2020-01-01", "20200101T000000Z", "2020-W01-1", "2020-01-01 00:00:00Z", "yesterday"):
        assert _rejects(lambda: api.Scalars.from_dict(_scalars(at=text))), text
    scalars = api.Scalars.from_dict(_scalars())
    scalars.at = datetime(2020, 1, 1, 1, 0, 0, 5, tzinfo=timezone(timedelta(hours=1)))
    assert scalars.to_dict()["at"] == "2020-01-01T00:00:00.000005Z"
    scalars.at = datetime(2020, 1, 1)
    assert _rejects(scalars.to_dict)

    class NoOffset(tzinfo):  # a tzinfo without an offset makes a naive datetime
        def utcoffset(self, dt):
            return None

    scalars.at = datetime(2020, 1, 1, tzinfo=NoOffset())
    assert _rejects(scalars.to_dict)


# 4.4 bytes: padded standard base64; null or missing is b"".
def test_bytes():
    raw = bytes([0, 1, 2, 255])
    b64 = base64.b64encode(raw).decode()
    wire = {"raw": b64, "u8s": b64, "octets": b64, "blob": b64, "blobs": [b64, ""], "opt": b64, "byName": {"k": b64}}
    value = api.Bytes.from_dict(wire)
    assert value == api.Bytes(raw=raw, u8s=raw, octets=raw, blob=raw, blobs=[raw, b""], opt=raw, by_name={"k": raw})
    assert value.to_dict() == wire
    empty = api.Bytes.from_dict({"raw": None, "blobs": None})
    assert empty == api.Bytes(raw=b"", u8s=b"", octets=b"", blob=b"", blobs=[], by_name={})
    assert empty.to_dict() == {"raw": "", "u8s": "", "octets": "", "blob": "", "blobs": [], "byName": {}}
    for bad in ("AAEC/w", "not base64!", [0, 1]):
        assert _rejects(lambda: api.Bytes.from_dict({"raw": bad})), bad

    class Impl:
        def echo_bytes(self, ctx, bytes_):
            return bytes_

    assert _call(Impl(), "EchoBytes", {"bytes": wire}) == ("200 OK", {"bytes": wire})
    seen = []
    assert _replying({"bytes": wire}, seen).echo_bytes(value) == value
    assert seen == [{"bytes": wire}]


# 4.4 lists and maps: null or missing decodes to empty (Go writes a nil slice or map as null).
def test_null_or_missing_required_lists_and_maps_are_empty():
    for body in ({"things": None, "byId": None}, {}):
        assert _replying(body).things() == ([], {}), body
    assert api.Team.from_dict({"users": None, "kind": "User"}) == api.Team(users=[], nested=[], kind=api.Kind.User)

    class Impl:
        def check(self, ctx, kind, at, code, tags, ok, f):
            return tags == []

    valid = {"kind": "ADMIN", "at": "2020-01-01T00:00:00Z", "code": 1, "ok": True, "f": 1.5}
    assert _call(Impl(), "Check", {**valid, "tags": None}) == ("200 OK", {"ok": True})
    assert _call(Impl(), "Check", valid) == ("200 OK", {"ok": True})


# 4.4 any: passed through; null or missing is None (Go writes a nil any as null).
def test_any():
    assert api.Scalars.from_dict(_scalars()).anything == {"nested": [1, True, "ok", None]}
    assert api.Scalars.from_dict(_scalars(anything=None)).anything is None
    wire = _scalars()
    del wire["anything"]
    assert api.Scalars.from_dict(wire).anything is None
    assert api.Scalars.from_dict(_scalars(anything=None)).to_dict()["anything"] is None


# Strictness: a missing or null required scalar, string, timestamp or enum is an error.
def test_required_scalars_are_validated():
    class Impl:
        def check(self, ctx, kind, at, code, tags, ok, f):
            return True

        def alias_text(self, ctx, text):
            return text

    valid = {"kind": "ADMIN", "at": "2020-01-01T00:00:00Z", "code": 1, "tags": ["a"], "ok": True, "f": 1.5}
    assert _call(Impl(), "Check", valid) == ("200 OK", {"ok": True})
    for key in ("kind", "at", "code", "ok", "f"):
        for body in ({k: v for k, v in valid.items() if k != key}, {**valid, key: None}):
            status, out = _call(Impl(), "Check", body)
            assert status == "400 Bad Request" and out["error"] == "WebrpcBadRequest" and out["cause"], (key, out)
    for body in ({}, {"text": None}):
        status, out = _call(Impl(), "AliasText", body)
        assert status == "400 Bad Request", (body, out)
        try:
            _replying(body).alias_text("x")
        except api.WebrpcBadResponse:
            continue
        raise AssertionError(f"{body}: expected WebrpcBadResponse")
    for wire in ({}, {"need": None}):
        assert _rejects(lambda: api.Opt.from_dict(wire)), wire


def test_snake_case_names_and_wire_names():
    seen = []
    assert _replying({"b": "out"}, seen).flatten(api.FlattenRequest(a="in")) == api.FlattenResponse(b="out")
    assert _replying({"b": "out"}, seen).go(api.Import(a="in")) == api.FlattenResponse(b="out")
    assert seen == [{"a": "in"}, {"a": "in"}]

    class Impl:
        def flatten(self, ctx, flatten_request):
            return api.FlattenResponse(b=flatten_request.a + "!")

        def go(self, ctx, import_):
            return api.FlattenResponse(b=import_.a + "!")

    assert _call(Impl(), "Flatten", {"a": "in"}) == ("200 OK", {"b": "in!"})
    assert _call(Impl(), "Go", {"a": "in"}) == ("200 OK", {"b": "in!"})


# 4.4 required struct output of a succinct method: a null body is None (Go sends a nil pointer as null).
def test_succinct_null_output():
    assert _client(lambda request: _http(200, content=b"null")).flatten(api.FlattenRequest(a="")) is None
    try:
        _client(lambda request: _http(200)).flatten(api.FlattenRequest(a=""))
    except api.WebrpcBadResponse:
        pass
    else:
        raise AssertionError("expected WebrpcBadResponse for an empty body")

    class Impl:
        def flatten(self, ctx, flatten_request):
            return None

    assert _serve(Impl(), "Flatten", b'{"a": "in"}') == ("200 OK", b"null")
    assert api.Scalars.from_dict(_scalars()).by_country == {api.Country.US: 1}


def test_reserved_names_in_methods_and_arguments():
    seen = []
    client = _replying({"ok": True}, seen)
    assert client.from_("c") is True
    assert client.import_() is None
    assert client.get("s") is True
    assert seen == [{"class": "c"}, {}, {"self": "s"}]

    class Impl:
        def from_(self, ctx, class_):
            return class_ == "c"

        def import_(self, ctx):
            pass

        def get(self, ctx, self_):
            return self_ == "s"

    assert _call(Impl(), "From", {"class": "c"}) == ("200 OK", {"ok": True})
    assert _call(Impl(), "Import", {}) == ("200 OK", {})
    assert _call(Impl(), "Get", {"self": "s"}) == ("200 OK", {"ok": True})


def test_methods_named_like_server_internals():
    class Impl:
        def respond(self, ctx):
            return "r"

        def error(self, ctx):
            return "e"

        def headers(self, ctx):
            return "h"

    for method in ("Respond", "Error", "Headers"):
        assert _call(Impl(), method, {}) == ("200 OK", {"v": method[0].lower()}), method


# 4.3 errors.
def test_errors():
    err = api.WebrpcBadRequest("field x is wrong")
    assert (err.name, err.code, err.message, err.status, err.cause) == ("WebrpcBadRequest", -4, "bad request", 400, "field x is wrong")
    assert str(err) == "WebrpcBadRequest -4: bad request: field x is wrong"
    assert str(api.WebrpcBadRoute()) == "WebrpcBadRoute -2: bad route"
    assert err.to_dict() == {"error": "WebrpcBadRequest", "code": -4, "msg": "bad request", "status": 400, "cause": "field x is wrong"}


def test_unknown_error_code_keeps_what_the_server_sent():
    body = {"error": "Custom", "code": 777, "msg": "m", "cause": "c", "status": 422}
    try:
        _client(lambda request: _http(422, json_body=body)).get("s")
    except api.WebrpcError as err:
        got = (type(err), err.name, err.code, err.message, err.cause, err.status)
    else:
        raise AssertionError("expected an error")
    assert got == (api.WebrpcError, "Custom", 777, "m", "c", 422)


def test_error_body_without_a_code_keeps_its_message():
    body = {"error": "Custom", "msg": "m", "cause": "c", "status": 500}
    try:
        _client(lambda request: _http(500, json_body=body)).get("s")
    except api.WebrpcError as err:
        got = (type(err), err.name, err.code, err.message, err.cause, err.status)
    else:
        raise AssertionError("expected an error")
    assert got == (api.WebrpcError, "Custom", 0, "m", "c", 500)


def test_unusable_responses_are_bad_responses():
    cases = {
        "redirect without body": _http(302),
        "error status with a JSON array": _http(500, json_body=["x"]),
        "error status with HTML": _http(502, content=b"<html>bad gateway</html>"),
        "error status with a boolean code": _http(500, json_body={"code": True, "msg": "x"}),
        "error status with a string code": _http(500, json_body={"code": "1", "msg": "x"}),
        "success with a JSON array": _http(200, json_body=[1]),
        "success with HTML": _http(200, content=b"<html>"),
        "success with an undecodable value": _http(200, json_body={"kind": "NOPE"}),
    }
    for name, response in cases.items():
        try:
            _client(lambda request, response=response: response).get_kind()
        except api.WebrpcBadResponse as err:
            assert err.cause, name
        else:
            raise AssertionError(f"{name}: expected WebrpcBadResponse")


def test_unexpected_handler_exceptions_are_logged_server_panics():
    class Impl:
        def respond(self, ctx):
            return {}["secret"]

        def error(self, ctx):
            raise api.WebrpcBadRoute("kept")

    with _logs() as records:
        status, body = _call(Impl(), "Respond", {})
    assert status == "500 Internal Server Error", status
    assert body == {"error": "WebrpcServerPanic", "code": -6, "msg": "server panic", "status": 500}, body
    assert [r.exc_info[0] for r in records] == [KeyError], records

    with _logs() as records:
        status, body = _call(Impl(), "Error", {})
    assert (status, body["error"], body["cause"]) == ("404 Not Found", "WebrpcBadRoute", "kept"), body
    assert records == []


def test_results_that_do_not_encode_are_bad_responses():
    class Impl:
        def __init__(self, value):
            self.value = value

        def ratio(self, ctx):
            return self.value

        def anything(self, ctx):
            return self.value

    class TooDeep(dict):
        # The encoder calls items() on a dict subclass: this raises what a too
        # deeply nested value does, whatever the runtime's stack depth.
        def items(self):
            raise RecursionError("maximum recursion depth exceeded")

    for method, value, error in (
        ("Ratio", float("nan"), ValueError),
        ("Ratio", float("inf"), ValueError),
        ("Anything", {"nested": [TooDeep(a=1)]}, RecursionError),
    ):
        with _logs() as records:
            status, out = _serve(Impl(value), method, b"{}")
        assert status == "500 Internal Server Error", (method, value, status)
        assert json.loads(out) == {"error": "WebrpcBadResponse", "code": -5, "msg": "bad response", "status": 500, "cause": "failed to marshal json response"}, out
        assert [r.exc_info[0] for r in records] == [error], records

    sent = []
    try:
        _client(lambda request: sent.append(request)).check(api.Kind.User, datetime.now(UTC), 1, [], True, float("nan"))
    except ValueError:
        pass
    else:
        raise AssertionError("expected NaN to be refused")
    assert sent == []


@contextlib.contextmanager
def _json_loads_raising(error):
    """Makes the generated module's JSON decoder raise error."""

    def loads(raw):
        raise error

    saved = api._json_loads
    api._json_loads = loads
    try:
        yield
    finally:
        api._json_loads = saved


def test_deeply_nested_json_is_a_bad_request_or_response():
    # How deep the decoder gets before RecursionError depends on the runtime's
    # stack, so the error is also raised directly: either way it is a 400 on
    # the server and WebrpcBadResponse on the client, never a 500 or a crash.
    deep = b"[" * 200000
    for raising in (contextlib.nullcontext(), _json_loads_raising(RecursionError("maximum recursion depth exceeded"))):
        with raising:
            status, out = _serve(None, "Import", deep)
            assert (status, json.loads(out)["error"]) == ("400 Bad Request", "WebrpcBadRequest"), out
            try:
                _client(lambda request: _http(200, content=deep)).ratio()
            except api.WebrpcBadResponse:
                pass
            else:
                raise AssertionError("expected WebrpcBadResponse")


def test_unknown_path_is_checked_before_the_verb():
    for path, verb, want in [
        ("/rpc/Wire/Nope", "GET", ("404 Not Found", "WebrpcBadRoute")),
        ("/rpc/Wire/Nope", "POST", ("404 Not Found", "WebrpcBadRoute")),
        ("/rpc/Wire/Import", "GET", ("405 Method Not Allowed", "WebrpcBadMethod")),
    ]:
        status, body = _call(None, "", {}, environ={"PATH_INFO": path, "REQUEST_METHOD": verb})
        assert (status, body["error"]) == want, (path, verb, status, body)


def test_status_lines_carry_reason_phrases():
    class Impl:
        def import_(self, ctx):
            pass

        def from_(self, ctx, class_):
            return class_ == "c"

    assert _call(Impl(), "Import", {})[0] == "200 OK"
    assert _call(Impl(), "From", {})[0] == "400 Bad Request"
    assert api._status_line(200) == "200 OK"
    assert api._status_line(599) == "599 Unknown"


def test_body_is_read_by_content_length_only():
    class Impl:
        def from_(self, ctx, class_):
            return class_ == "c"

    # Without Content-Length the body is read only from a terminated wsgi.input.
    status, body = _call(Impl(), "From", {"class": "c"}, content_length=False)
    assert (status, body["error"]) == ("400 Bad Request", "WebrpcBadRequest"), body
    terminated = {"wsgi.input_terminated": True}
    assert _call(Impl(), "From", {"class": "c"}, content_length=False, environ=terminated) == ("200 OK", {"ok": True})
    # An invalid Content-Length counts as none.
    for length in ("-1", "x", " 9"):
        status, body = _call(Impl(), "From", {"class": "c"}, environ={"CONTENT_LENGTH": length})
        assert (status, body["cause"]) == ("400 Bad Request", "failed to unmarshal request data: missing required value: class"), (length, body)
        status, body = _call(Impl(), "From", {"class": "c"}, environ={"CONTENT_LENGTH": length, **terminated})
        assert (status, body) == ("200 OK", {"ok": True}), (length, body)
    # Only Content-Length bytes are read, even when more follow.
    raw = b'{"class": "c"}'
    status, out = _serve(Impl(), "From", raw + b"trailing garbage", environ={"CONTENT_LENGTH": str(len(raw))})
    assert (status, json.loads(out)) == ("200 OK", {"ok": True}), out


def test_wsgiref_answers_a_post_without_content_length():
    class Impl:
        def import_(self, ctx):
            pass

    class QuietHandler(WSGIRequestHandler):
        def log_message(self, *args):
            pass

    server = make_server("127.0.0.1", 0, api.wsgi_app(api.WireServer(Impl())), handler_class=QuietHandler)
    thread = threading.Thread(target=server.handle_request, daemon=True)
    thread.start()
    try:
        # The connection stays open, so wsgi.input never ends: reading it to
        # EOF would block until the client gives up.
        with socket.create_connection(server.server_address, timeout=5) as sock:
            sock.sendall(b"POST /rpc/Wire/Import HTTP/1.1\r\nHost: x\r\nContent-Type: application/json\r\n\r\n{}")
            response = b""
            while b"\r\n" not in response:
                chunk = sock.recv(65536)
                if not chunk:
                    break
                response += chunk
    finally:
        thread.join(5)
        server.server_close()
    assert response.split(b"\r\n")[0].endswith(b" 200 OK"), response


def test_empty_success_body_is_accepted_only_without_outputs():
    empty = lambda request: _http(200)  # noqa: E731
    assert _client(empty).import_() is None
    for name, call in {
        "get": lambda c: c.get("x"),
        "flatten": lambda c: c.flatten(api.FlattenRequest(a="a")),
    }.items():
        try:
            call(_client(empty))
        except api.WebrpcBadResponse:
            continue
        raise AssertionError(f"{name}: expected WebrpcBadResponse")


def test_optional_method_input_annotations():
    def parameters(cls, name):
        return inspect.signature(getattr(cls, name)).parameters

    for cls in (api.WireClient, api.Wire):
        assert parameters(cls, "maybe")["x"].annotation == "str | None"
        assert parameters(cls, "maybe")["y"].annotation == "str"


# Real lookup of every annotation (4.4 names): a generated name that shadowed an
# import or another declaration would fail here, not at import.
def test_every_annotation_resolves_and_every_error_is_catchable():
    hints = {}
    for name, value in vars(api).items():
        if isinstance(value, typing.TypeAliasType):
            value.__value__
        if not inspect.isclass(value) or value.__module__ != api.__name__:
            continue
        typing.get_type_hints(value, localns=hints)
        for member in vars(value).values():
            if inspect.isfunction(member) or isinstance(member, classmethod):
                typing.get_type_hints(getattr(member, "__func__", member), localns=hints)
        if issubclass(value, api.WebrpcError):
            try:
                raise value("cause")
            except value as err:
                assert err.cause == "cause" and str(err).endswith(": cause"), name


if __name__ == "__main__":
    for name, fn in sorted(globals().items()):
        if name.startswith("test_") and callable(fn):
            fn()
    print("WIRE OK")
