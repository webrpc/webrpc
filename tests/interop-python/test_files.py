"""File methods. The Files service of ../interop-rust/files.ridl against its Go
fixture (../interop-rust/go/files), both ways; and in process, the file methods
of ../interop-rust/server-files.ridl: the multipart reader, the binding of parts
to arguments, downloads, and the client's max_body_size.

Usage:
  python test_files.py <server-files module>  the in-process tests
  python test_files.py client <url>           the Go fixture's cases, sync and async clients
  python test_files.py serve <port> [asgi]    serves Files for the Go fixture's client
"""
import asyncio
import importlib.util
import json
import pathlib
import sys
import unittest

from common import asynced


def load(path, name):
    spec = importlib.util.spec_from_file_location(name, path)
    module = importlib.util.module_from_spec(spec)
    sys.modules[name] = module
    spec.loader.exec_module(module)
    return module


api = load(pathlib.Path(__file__).parent / "files.gen.py", "files_gen")
F = api.WebrpcFile


def echo(file):
    return None if file is None else api.FileEcho(name=file.name or "", content=file.data)


class FilesImpl:
    """The Go fixture's Files service: each file echoed back with its name."""

    def upload_succinct(self, ctx, req):
        return api.SuccinctUploadResponse(
            label=req.label, count=req.count, primary=echo(req.primary), optional=echo(req.optional), extras=[echo(f) for f in req.extras]
        )

    def upload_wrapped(self, ctx, wrapper):
        return wrapper.tag, echo(wrapper.doc)

    def upload_optional(self, ctx, note, data):
        return note, echo(data)

    def upload_optional_list(self, ctx, files):
        return [echo(f) for f in files or []]


def E(name, content):
    return api.FileEcho(name=name, content=content)


# The cases of the Go fixture's runClient: name, call, expected result.
CASES = [
    (
        "UploadSuccinct(full)",
        lambda c: c.upload_succinct(
            api.SuccinctUploadRequest(
                label="pack-1",
                count=2,
                primary=F(b"primary\x00\xff", "résumé-primary.bin"),
                optional=F(b"opt", "opt.bin"),
                extras=[F(b"alpha", "e1.bin"), F(b"bravo", "e2.bin")],
            )
        ),
        api.SuccinctUploadResponse(
            label="pack-1",
            count=2,
            primary=E("résumé-primary.bin", b"primary\x00\xff"),
            optional=E("opt.bin", b"opt"),
            extras=[E("e1.bin", b"alpha"), E("e2.bin", b"bravo")],
        ),
    ),
    (
        "UploadSuccinct(minimal)",
        lambda c: c.upload_succinct(api.SuccinctUploadRequest(label="pack-2", count=0, primary=F(b"1234", "p.bin"), optional=None, extras=[])),
        api.SuccinctUploadResponse(label="pack-2", count=0, primary=E("p.bin", b"1234"), optional=None, extras=[]),
    ),
    (
        "UploadWrapped",
        lambda c: c.upload_wrapped(api.Wrapper(tag="wrapped", doc=F(b"wrapped\x00bytes", "résumé-doc.bin"))),
        ("wrapped", E("résumé-doc.bin", b"wrapped\x00bytes")),
    ),
    ("UploadOptional(present)", lambda c: c.upload_optional("with", F(b"hello", "f.bin")), ("with", E("f.bin", b"hello"))),
    ("UploadOptional(absent)", lambda c: c.upload_optional("without", None), ("without", None)),
    ("UploadOptionalList(None)", lambda c: c.upload_optional_list(None), []),
    ("UploadOptionalList(empty)", lambda c: c.upload_optional_list([]), []),
    (
        "UploadOptionalList(2)",
        lambda c: c.upload_optional_list([F(b"1111", "a.bin"), F(b"2222", "b.bin")]),
        [E("a.bin", b"1111"), E("b.bin", b"2222")],
    ),
    # A file without a name goes as its part's name, as from Go's client.
    ("UploadOptional(unnamed)", lambda c: c.upload_optional("unnamed", F(b"x")), ("unnamed", E("data", b"x"))),
]


def expect(name, want, got):
    assert want == got, f"{name}: want {want!r}, got {got!r}"


def run_client_suite(client):
    for name, call, want in CASES:
        expect(name, want, call(client))


async def run_async_client_suite(client):
    for name, call, want in CASES:
        expect(name, want, await call(client))


def serve(port, asgi):
    if asgi:
        import uvicorn

        app = api.asgi_app(api.FilesServer(asynced(FilesImpl())))
        uvicorn.run(app, host="127.0.0.1", port=port, log_level="warning", lifespan="off")
    else:
        # werkzeug's server reads the chunked uploads of Go's client; wsgiref doesn't.
        import logging

        from werkzeug.serving import make_server

        logging.getLogger("werkzeug").setLevel(logging.ERROR)
        make_server("127.0.0.1", port, api.wsgi_app(api.FilesServer(FilesImpl())), threaded=True).serve_forever()


# In process: ../interop-rust/server-files.ridl, loaded by main as sf.
sf = None
BOUNDARY = "b0undary"


def SF(data, name=None, content_type=None):
    return sf.WebrpcFile(data, name, content_type)


def info(file):
    return sf.Info(name=file.name, content_type=file.content_type, content=file.data.decode("latin-1"))


def infos(files):
    return None if files is None else [info(f) for f in files]


class ServerFilesImpl:
    def __init__(self):
        self.calls = 0

    def only(self, ctx, data):
        self.calls += 1
        return info(data)

    def read(self, ctx, mode, data):
        return len(data.data), None

    def maybe(self, ctx, note, data):
        return None if data is None else info(data)

    def two(self, ctx, a, b):
        return info(a), info(b)

    def many(self, ctx, files):
        return infos(files)

    def store(self, ctx, doc):
        extra = None if doc.extra is None else info(doc.extra)
        return sf.Stored(title=doc.title, main=info(doc.main), extra=extra, attachments=infos(doc.attachments), more=infos(doc.more))

    def optional(self, ctx, doc):
        return doc.title, info(doc.main)

    def rename(self, ctx, renamed):
        return sf.RenamedInfo(title=renamed.title, main=info(renamed.main), docs=infos(renamed.docs), parts=infos(renamed.parts))

    def rename_arg(self, ctx, doc):
        return self.rename(ctx, doc)

    def get(self, ctx, name, content_type, size, fail):
        if fail:
            raise sf.WebrpcEndpoint(cause="no such file")
        ctx.response_headers["X-Trace"] = "t1"
        ctx.response_headers["Content-Type"] = "text/html"  # the file's own wins
        if size == 404:
            return None
        return sf.WebrpcFile(b"x" * (size or 0), name, content_type)

    def get_maybe(self, ctx, present):
        return sf.WebrpcFile(b"") if present else None

    def echo_maybe(self, ctx, keep, data):
        return data if keep else None


def part(name=None, data=b"", filename=None, content_type=None, disposition=None):
    """A part's header block and data; disposition replaces the one of name and filename."""
    if disposition is None and name is not None:
        disposition = f'form-data; name="{name}"' + (f'; filename="{filename}"' if filename is not None else "")
    lines = []
    if disposition is not None:
        lines.append(b"Content-Disposition: " + disposition.encode())
    if content_type is not None:
        lines.append(b"Content-Type: " + content_type.encode())
    return b"\r\n".join(lines), data


def body(*parts, boundary=BOUNDARY, preamble=b"", epilogue=b"", close=True):
    dash = b"--" + boundary.encode()
    out = preamble + b"\r\n" + dash if preamble else dash
    for headers, data in parts:
        out += b"\r\n" + (headers + b"\r\n" if headers else b"") + b"\r\n" + data + b"\r\n" + dash
    return out + (b"--\r\n" + epilogue if close else b"\r\n")


def json_part(value):
    return part("json", json.dumps(value).encode())


def post(server, method, payload, content_type=f"multipart/form-data; boundary={BOUNDARY}"):
    return server.handle(sf.HTTPRequest("POST", f"/rpc/ServerFiles/{method}", {"content-type": content_type}, payload))


class Chunks:
    """A live response body of given chunks: an Exception among them is raised."""

    def __init__(self, *chunks):
        self.chunks = list(chunks)
        self.closed = False

    def __iter__(self):
        return self

    def __next__(self):
        if not self.chunks:
            raise StopIteration
        chunk = self.chunks.pop(0)
        if isinstance(chunk, Exception):
            raise chunk
        return chunk

    def close(self):
        self.closed = True


class AsyncChunks(Chunks):
    def __aiter__(self):
        return self

    async def __anext__(self):
        try:
            return next(self)
        except StopIteration:
            raise StopAsyncIteration from None

    async def aclose(self):
        self.closed = True


class Scripted:
    """A transport answering every request with a live response of status, headers and chunks."""

    def __init__(self, status, headers, *chunks, cls=Chunks):
        self.status, self.headers = status, headers
        self.stream = cls(*chunks)
        self.sent = []

    def __call__(self, request):
        self.sent.append(request)
        return sf.HTTPResponse(self.status, self.headers, stream=self.stream)

    async def send_async(self, request):
        return self(request)


class InProcessTest(unittest.TestCase):
    def setUp(self):
        self.impl = ServerFilesImpl()
        self.server = sf.ServerFilesServer(self.impl)
        self.client = sf.ServerFilesClient("http://test", self.server.handle)

    def expect_error(self, response, status, cause):
        self.assertEqual(status, response.status, response.body)
        self.assertEqual(cause, json.loads(response.body)["cause"])

    def test_roundtrip(self):
        """Every shape of ServerFiles through the generated client and server, sync and async."""
        a, b = SF(b"a\x00\xff\r\n--b0undary", "a.bin", "text/plain"), SF(b"")

        def sent(name):  # b as received in the part name: Go's client's defaults
            return info(SF(b"", name, "application/octet-stream"))

        doc = sf.Doc(title="t", main=a, extra=None, attachments=[a, b], more=None)
        renamed = sf.Renamed(title="r", main=a, docs=[b], parts=[])

        def calls(c):
            return [
                ("only", lambda: c.only(a), info(a)),
                ("read", lambda: c.read("all", a), (len(a.data), None)),
                ("maybe None", lambda: c.maybe("n", None), None),
                ("maybe", lambda: c.maybe("n", b), sent("data")),
                ("two", lambda: c.two(a, b), (info(a), sent("b"))),
                ("many", lambda: c.many([a, a]), [info(a), info(a)]),
                ("many empty", lambda: c.many([]), []),
                # An optional []file goes as [] for None: Go's server needs the declaration.
                ("store", lambda: c.store(doc), sf.Stored(title="t", main=info(a), extra=None, attachments=[info(a), sent("attachments")], more=[])),
                ("store more", lambda: c.store(sf.Doc(title="t", main=a, extra=a, attachments=[], more=[a])), sf.Stored(title="t", main=info(a), extra=info(a), attachments=[], more=[info(a)])),
                ("optional", lambda: c.optional(doc), ("t", info(a))),
                ("rename", lambda: c.rename(renamed), sf.RenamedInfo(title="r", main=info(a), docs=[sent("docs")], parts=[])),
                ("rename_arg", lambda: c.rename_arg(renamed), sf.RenamedInfo(title="r", main=info(a), docs=[sent("docs")], parts=[])),
                ("get", lambda: c.get("r.txt", "text/plain", 3, False), SF(b"xxx", "r.txt", "text/plain")),
                ("get bare", lambda: c.get(None, None, None, False), SF(b"", None, "application/octet-stream")),
                ("get_maybe", lambda: c.get_maybe(True), SF(b"", None, "application/octet-stream")),
                ("echo_maybe", lambda: c.echo_maybe(True, a), a),
            ]

        for name, call, want in calls(self.client):
            with self.subTest(name):
                self.assertEqual(want, call())

        async def main():
            client = sf.AsyncServerFilesClient("http://test", self.server.handle_async)
            for name, call, want in calls(client):
                with self.subTest(f"async {name}"):
                    self.assertEqual(want, await call())

        asyncio.run(main())

    def test_upload_request(self):
        """The request of an upload: JSON first, each file a part, with Go's names and defaults."""
        transport = Scripted(200, {"Content-Type": "application/json"}, b'{"a":{"content":""},"b":{"content":""}}')
        client = sf.ServerFilesClient("http://test", transport, headers={"content-type": "text/plain", "Accept-Encoding": "gzip", "X-Key": "k"})
        client.two(SF(b"A\r\n", 'q"\\.bin', "text/csv"), SF(b"B"))
        request = transport.sent[0]
        self.assertTrue(request.stream_response)
        content_type = request.headers["Content-Type"]
        self.assertTrue(content_type.startswith("multipart/form-data; boundary="), content_type)
        self.assertEqual({"Accept", "Webrpc", "Content-Type", "Accept-Encoding", "X-Key"}, set(request.headers))
        self.assertEqual("identity", request.headers["Accept-Encoding"])
        boundary = content_type.split("=", 1)[1]
        want = body(
            json_part({"a": None, "b": None}),
            part(disposition='form-data; name="a"; filename="q\\"\\\\.bin"', content_type="text/csv", data=b"A\r\n"),
            part(disposition='form-data; name="b"; filename="b"', content_type="application/octet-stream", data=b"B"),
            boundary=boundary,
        )
        self.assertEqual(want.replace(b'{"a": null, "b": null}', b'{"a":null,"b":null}'), request.body)

    def test_upload_limits(self):
        """An upload over max_body_size, or a header value with CR, LF or NUL, is never sent."""
        transport = Scripted(200, {})
        client = sf.ServerFilesClient("http://test", transport, max_body_size=200)
        with self.assertRaises(sf.WebrpcRequestFailed) as raised:
            client.only(SF(b"x" * 200))
        self.assertIn("over max_body_size (200 bytes)", raised.exception.cause)
        for bad in (SF(b"", "a\r\nX: y"), SF(b"", "a\nb"), SF(b"", None, "text/plain\r\nX: y"), SF(b"", "a\x00")):
            with self.subTest(bad), self.assertRaises(sf.WebrpcRequestFailed):
                client.only(bad)
        # A download's JSON request is capped too.
        with self.assertRaises(sf.WebrpcRequestFailed) as raised:
            client.get("x" * 200, None, None, False)
        self.assertIn("over max_body_size (200 bytes)", raised.exception.cause)
        self.assertEqual([], transport.sent)

    def test_bound_as_parts_come(self):
        """Parts bind to the method's slots in one pass, as in Go: unknown parts
        are skipped, and a part of a later slot leaves the earlier one missing.
        A missing required file is a 400 before the method runs."""
        j = json_part({"a": None, "b": None})
        a, b = part("a", b"A", "a.bin"), part("b", b"B", "b.bin")
        cases = [
            ("in order", (j, a, b), 200, None),
            ("unknown parts", (j, part("x", b"X"), a, part("y"), b, part("z")), 200, None),
            ("b before a", (j, b, a), 400, 'multipart part "a" is missing'),
            ("no b", (j, a), 400, 'multipart part "b" is missing'),
            ("a twice", (j, a, a, b), 200, None),
        ]
        for name, parts, status, cause in cases:
            with self.subTest(name):
                response = post(self.server, "Two", body(*parts))
                self.assertEqual(status, response.status, response.body)
                if cause is not None:
                    self.assertEqual(cause, json.loads(response.body)["cause"])
        self.expect_error(post(self.server, "Only", body(json_part({}))), 400, 'multipart part "data" is missing')
        self.assertEqual(0, self.impl.calls)

    def test_json_part(self):
        """The arguments are the first part when it is named json; else none."""
        data = part("data", b"D", "d.bin")
        for name, parts in [("no json", (data,)), ("json after", (data, json_part({"x": 1}))), ("json first", (json_part({}), data))]:
            with self.subTest(name):
                response = post(self.server, "Only", body(*parts))
                self.assertEqual(200, response.status, response.body)
                self.assertEqual({"name": "d.bin", "content": "D"}, json.loads(response.body)["info"])
        self.expect_error(post(self.server, "Only", body(part("json", b"[1]"), data)), 400, "failed to unmarshal request data: expected a JSON object")

    def test_file_lists(self):
        """A []file takes one part per null of its declaration; an optional one may be undeclared."""
        f = part("files", b"F")
        cases = [
            ("two", ({"files": [None, None]}, f, f), 200, None),
            ("none", ({"files": []},), 200, None),
            ("extra parts", ({"files": [None]}, f, f), 200, None),
            ("short", ({"files": [None, None]}, f), 400, 'multipart part "files" is missing'),
            ("undeclared", ({},), 400, 'multipart part "json" must declare "files" as a JSON array with one null per file part'),
            ("null", ({"files": None},), 400, 'multipart part "json" must declare "files" as a JSON array with one null per file part'),
            ("not a list", ({"files": "x"}, f), 400, "failed to unmarshal request data: expected a list, got str"),
        ]
        for name, (declaration, *parts), status, cause in cases:
            with self.subTest(name):
                response = post(self.server, "Many", body(json_part(declaration), *parts))
                self.assertEqual(status, response.status, response.body)
                if cause is not None:
                    self.assertEqual(cause, json.loads(response.body)["cause"])
        doc = {"doc": {"title": "t", "main": None, "attachments": []}}
        response = post(self.server, "Optional", body(json_part(doc), part("main", b"M")))
        self.assertEqual(200, response.status, response.body)
        # A null struct argument declares no list: a 400, as in Go.
        self.expect_error(
            post(self.server, "Optional", body(json_part({"doc": None}))),
            400,
            'multipart part "json" must declare "attachments" as a JSON array with one null per file part',
        )
        # Renamed: the part is the field's json name; go.tag.json only adds Go tag options.
        renamed = {"title": "r", "mainFile": None, "parts": [None]}
        response = post(self.server, "Rename", body(json_part(renamed), part("mainFile", b"M"), part("parts", b"P")))
        self.assertEqual(200, response.status, response.body)

    def test_content_disposition(self):
        """The name and file name of a part, as Go's mime.ParseMediaType reads them."""
        cases = [
            ('form-data; name="data"; filename="a.txt"', "a.txt"),
            ("form-data; name=data; filename=a.txt", "a.txt"),
            ('form-data; filename="b.txt"; name="data"', "b.txt"),
            ('FORM-DATA; NAME="data"; FILENAME="c.txt"', "c.txt"),
            ('form-data; name="data"; filename="q\\"uote.txt"', 'q"uote.txt'),
            ('form-data; name="data"; filename="../../etc/passwd"', "passwd"),
            ('form-data; name="data"; filename="dir/x.bin"', "x.bin"),
            ('form-data; name="data"; filename=".."', None),
            ('form-data; name="data"; filename=""', None),
            ('form-data; name="data"', None),
            ("form-data; name=\"data\"; filename*=UTF-8''r%C3%A9sum%C3%A9.txt", "résumé.txt"),
            ("form-data; name=\"data\"; filename*=utf-8''%E2%82%AC.txt; filename=\"e.txt\"", "€.txt"),
            ("form-data; name=\"data\"; filename=\"e.txt\"; filename*=UTF-8'en'%E2%82%AC.txt", "€.txt"),
            ("form-data; name=\"data\"; filename=\"e.txt\"; filename*=ISO-8859-1''%E9.txt", "e.txt"),
            ("form-data; name=\"data\"; filename=\"e.txt\"; filename*=UTF-8''bad%zz", "e.txt"),
            ("form-data; name=\"data\"; filename=\"e.txt\"; filename*=\"UTF-8''x.txt\"", "e.txt"),
            ('form-data; name="data"; filename="a.txt";', "a.txt"),
        ]
        for disposition, filename in cases:
            with self.subTest(disposition):
                response = post(self.server, "Only", body(part(disposition=disposition, data=b"D")))
                self.assertEqual(200, response.status, response.body)
                self.assertEqual(filename, json.loads(response.body)["info"].get("name"))
        # Without a valid form-data name, a part is no file part.
        for disposition in [
            'attachment; name="data"',
            'form-data; name="data"; name="data"',
            'form-data; name="data"; filename="a"; filename="b"',
            'form-data; name="data',
            "form-data; name=da ta",
            "form-data; =data",
        ]:
            with self.subTest(disposition):
                self.expect_error(post(self.server, "Only", body(part(disposition=disposition))), 400, 'multipart part "data" is missing')
        response = post(self.server, "Only", body(part("data", b"D", content_type="image/png")))
        self.assertEqual("image/png", json.loads(response.body)["info"]["contentType"])

    def test_framing(self):
        """A part's bytes are kept exactly, whatever looks like a boundary in them;
        a preamble, an epilogue and spaces after a delimiter are allowed."""
        data = b"\r\n--b0undaryX\r\n--b0undary-\r\n--b0undar\r\n--b0undary--not-a-delimiter\r\n\x00\xff"
        boundary = "b0undary"
        cases = [
            ("plain", body(part("data", data))),
            ("preamble and epilogue", body(part("data", data), preamble=b"ignored\r\n--b0undary is not here", epilogue=b"--b0undary\r\nignored")),
            ("spaces after delimiters", body(part("data", data)).replace(b"--b0undary\r\n", b"--b0undary \t\r\n")),
            ("empty headers before", body(part(), part("data", data))),
        ]
        for name, payload in cases:
            with self.subTest(name):
                response = post(self.server, "Only", payload, f"multipart/form-data; boundary={boundary}")
                self.assertEqual(200, response.status, response.body)
                self.assertEqual(data.decode("latin-1"), json.loads(response.body)["info"]["content"])
        quoted = post(self.server, "Only", body(part("data", b"D"), boundary="a b:c"), 'multipart/form-data; boundary="a b:c"')
        self.assertEqual(200, quoted.status, quoted.body)
        # A close delimiter may end the body without a CRLF.
        self.assertEqual(200, post(self.server, "Only", body(part("data", b"D"))[:-2]).status)
        # Framing past the parts the method reads is never looked at.
        unread = body(part("data", b"D"), close=False) + b"garbage"
        self.assertEqual(200, post(self.server, "Only", unread).status)

    def test_malformed(self):
        def failed(reason):
            return f"failed to parse multipart form: {reason}"

        cases = [
            ("no boundary", body(part("data")), "multipart/form-data", failed("no multipart boundary param in Content-Type")),
            ("long boundary", body(part("data"), boundary="b" * 71), "multipart/form-data; boundary=" + "b" * 71, failed("no multipart boundary param in Content-Type")),
            ("no part", b"nothing", None, failed("no part")),
            ("truncated", body(part("data", b"D"))[:-14], None, failed("unexpected end of the body")),
            ("headers too large", body(part(disposition='form-data; name="data"; x="' + "y" * (16 << 10) + '"')), None, failed("malformed or too large part headers")),
            ("bad header line", body((b"no colon here", b"D")), None, failed("malformed MIME header line")),
            ("folded header line", body((b'Content-Disposition: form-data;\r\n name="data"', b"D")), None, failed("malformed MIME header line")),
            ("json", b"{}", "application/json", 'unsupported Content-Type "application/json" (only multipart/form-data is allowed)'),
        ]
        for name, payload, content_type, cause in cases:
            with self.subTest(name):
                self.expect_error(post(self.server, "Only", payload, content_type or f"multipart/form-data; boundary={BOUNDARY}"), 400, cause)
        self.assertEqual(0, self.impl.calls)

    def test_server_max_body_size(self):
        payload = body(part("data", b"D"))
        at = sf.ServerFilesServer(self.impl, max_body_size=len(payload))
        self.assertEqual(200, post(at, "Only", payload).status)
        over = sf.ServerFilesServer(self.impl, max_body_size=len(payload) - 1)
        self.expect_error(post(over, "Only", payload), 400, "request body too large")

    def test_download_response(self):
        """A download is the file's bytes, with Go's headers."""

        def get(name, content_type=None, size=3, fail=False):
            payload = json.dumps({"name": name, "contentType": content_type, "size": size, "fail": fail}).encode()
            return self.server.handle(sf.HTTPRequest("POST", "/rpc/ServerFiles/Get", {"content-type": "application/json"}, payload))

        response = get("report.pdf", "application/pdf")
        self.assertEqual(200, response.status)
        self.assertEqual(b"xxx", response.body)
        self.assertEqual(
            {
                "Webrpc": response.headers["Webrpc"],
                "Content-Type": "application/pdf",
                "X-Content-Type-Options": "nosniff",
                "Content-Length": "3",
                "Content-Disposition": "inline; filename=report.pdf",
                "X-Trace": "t1",
            },
            dict(response.headers),
        )
        cases = [
            ("my report.pdf", 'inline; filename="my report.pdf"'),
            ('a"b\\c', 'inline; filename="a\\"b\\\\c"'),
            ("résumé.pdf", "inline; filename*=utf-8''r%C3%A9sum%C3%A9.pdf"),
            ("a\nb", "inline; filename*=utf-8''a%0Ab"),
            ("x*'%.bin", "inline; filename=x*'%.bin"),
        ]
        for name, disposition in cases:
            with self.subTest(name):
                self.assertEqual(disposition, get(name).headers["Content-Disposition"])
                self.assertEqual(name, self.client.get(name, None, 3, False).name)
        self.assertNotIn("Content-Disposition", get(None).headers)
        self.assertEqual("application/octet-stream", get(None).headers["Content-Type"])
        self.expect_error(get(None, size=404), 500, "method Get returned a nil file")
        self.expect_error(get(None, "text/plain\r\nX-Evil: 1"), 500, "invalid file content type 'text/plain\\r\\nX-Evil: 1'")
        self.expect_error(get(None, fail=True), 400, "no such file")
        with self.assertRaises(sf.WebrpcEndpoint):
            self.client.get(None, None, None, True)
        with self.assertRaises(sf.WebrpcBadResponse):
            self.client.get_maybe(False)

    def test_download_client(self):
        """The client reads a download whole, up to max_body_size, and closes it."""
        cases = [
            ("whole", {"Content-Length": "4", "Content-Type": "a/b", "Content-Disposition": "inline; filename=f.txt"}, [b"ab", b"cd"], SF(b"abcd", "f.txt", "a/b")),
            ("unknown length", {}, [b"ab", b"cd"], SF(b"abcd")),
            ("at the limit", {"Content-Length": "16"}, [b"1234567890abcdef"], SF(b"1234567890abcdef")),
            ("ext name", {"Content-Disposition": "attachment; filename*=UTF-8''%E2%82%AC.txt"}, [], SF(b"", "€.txt")),
            ("bad disposition", {"Content-Disposition": 'inline; filename="x'}, [], SF(b"")),
            ("compressed", {"Content-Length": "100", "Content-Encoding": "gzip"}, [b"abcd"], SF(b"abcd")),
            ("leading zeros", {"Content-Length": "00000000000000000001"}, [b"a"], SF(b"a")),
        ]
        for name, headers, chunks, want in cases:
            with self.subTest(name):
                transport = Scripted(200, headers, *chunks)
                client = sf.ServerFilesClient("http://test", transport, max_body_size=16)
                self.assertEqual(want, client.get(None, None, None, False))
                self.assertTrue(transport.stream.closed)
                self.assertEqual("identity", transport.sent[0].headers["Accept-Encoding"])
        failures = [
            ("declared over", {"Content-Length": "17"}, [], "response body larger than max_body_size (16 bytes)"),
            ("read over", {}, [b"123456789", b"abcdefgh"], "response body larger than max_body_size (16 bytes)"),
            ("truncated", {"Content-Length": "6"}, [b"abc"], None),
            ("longer than declared", {"Content-Length": "2"}, [b"abc"], None),
            ("read error", {}, [b"ab", OSError("reset")], "failed to read response body: reset"),
            ("bad length", {"Content-Length": "x"}, [], None),
        ]
        for name, headers, chunks, cause in failures:
            with self.subTest(name):
                transport = Scripted(200, headers, *chunks)
                client = sf.ServerFilesClient("http://test", transport, max_body_size=16)
                with self.assertRaises(sf.WebrpcBadResponse) as raised:
                    client.get(None, None, None, False)
                if cause is not None:
                    self.assertEqual(cause, raised.exception.cause)
                self.assertTrue(transport.stream.closed)
        # A buffered response, from a transport that ignores stream_response, is checked as a live one.
        buffered = sf.ServerFilesClient("http://test", lambda request: sf.HTTPResponse(200, {"Content-Length": "4"}, b"abc"))
        with self.assertRaises(sf.WebrpcBadResponse):
            buffered.get(None, None, None, False)
        buffered = sf.ServerFilesClient("http://test", lambda request: sf.HTTPResponse(200, {"Content-Length": "03"}, b"abc"))
        self.assertEqual(SF(b"abc"), buffered.get(None, None, None, False))
        error = json.dumps({"error": "WebrpcEndpoint", "code": 0, "msg": "endpoint error", "cause": "gone", "status": 400}).encode()
        transport = Scripted(400, {"Content-Type": "application/json"}, error)
        with self.assertRaises(sf.WebrpcEndpoint) as raised:
            sf.ServerFilesClient("http://test", transport).get(None, None, None, False)
        self.assertEqual("gone", raised.exception.cause)
        self.assertTrue(transport.stream.closed)

        async def main():
            transport = Scripted(200, {"Content-Length": "4"}, b"ab", b"cd", cls=AsyncChunks)
            client = sf.AsyncServerFilesClient("http://test", transport.send_async, max_body_size=16)
            self.assertEqual(SF(b"abcd"), await client.get(None, None, None, False))
            self.assertTrue(transport.stream.closed)
            transport = Scripted(200, {}, b"123456789", b"abcdefgh", cls=AsyncChunks)
            client = sf.AsyncServerFilesClient("http://test", transport.send_async, max_body_size=16)
            with self.assertRaises(sf.WebrpcBadResponse):
                await client.get(None, None, None, False)
            self.assertTrue(transport.stream.closed)
            # An upload's JSON response is capped too.
            transport = Scripted(200, {}, b'{"info":{"content":"' + b"x" * 8 + b'"}}', cls=AsyncChunks)
            client = sf.AsyncServerFilesClient("http://test", transport.send_async, max_body_size=1000)
            self.assertEqual("x" * 8, (await client.only(SF(b""))).content)
            client = sf.AsyncServerFilesClient("http://test", transport.send_async, max_body_size=300)
            with self.assertRaises(sf.WebrpcRequestFailed):
                await client.only(SF(b"x" * 300))

        asyncio.run(main())

    def test_wsgi_gateway_refuses_a_chunked_upload_over_the_limit(self):
        """Through a real WSGI server: a chunked upload, with no Content-Length,
        over max_body_size is the 400, and the method never runs."""
        import http.client
        import logging
        import threading

        from werkzeug.serving import make_server

        logging.getLogger("werkzeug").setLevel(logging.ERROR)
        payload = body(part("data", b"x" * 1000))
        app = sf.wsgi_app(sf.ServerFilesServer(self.impl, max_body_size=len(payload) - 1))
        httpd = make_server("127.0.0.1", 0, app, threaded=True)
        threading.Thread(target=httpd.serve_forever, daemon=True).start()
        self.addCleanup(httpd.server_close)
        self.addCleanup(httpd.shutdown)
        connection = http.client.HTTPConnection("127.0.0.1", httpd.server_port, timeout=10)
        self.addCleanup(connection.close)
        headers = {"Content-Type": f"multipart/form-data; boundary={BOUNDARY}", "Transfer-Encoding": "chunked"}
        connection.request("POST", "/rpc/ServerFiles/Only", body=iter([payload[:500], payload[500:]]), headers=headers, encode_chunked=True)
        response = connection.getresponse()
        self.assertEqual(400, response.status)
        self.assertEqual("request body too large", json.loads(response.read())["cause"])
        self.assertEqual(0, self.impl.calls)

    def test_urllib_live_error(self):
        """UrllibTransport hands an error status over live too, for the client to read."""
        import threading
        from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

        class Handler(BaseHTTPRequestHandler):
            def do_POST(self):
                self.rfile.read(int(self.headers["Content-Length"]))
                payload = json.dumps({"error": "WebrpcBadRequest", "code": -4, "msg": "bad request", "cause": "nope", "status": 400}).encode()
                self.send_response(400)
                self.send_header("Content-Type", "application/json")
                self.send_header("Content-Length", str(len(payload)))
                self.end_headers()
                self.wfile.write(payload)

            def log_message(self, *args):
                pass

        httpd = ThreadingHTTPServer(("127.0.0.1", 0), Handler)
        threading.Thread(target=httpd.serve_forever, daemon=True).start()
        try:
            client = sf.ServerFilesClient(f"http://127.0.0.1:{httpd.server_port}")
            with self.assertRaises(sf.WebrpcBadRequest) as raised:
                client.get(None, None, None, False)
            self.assertEqual("nope", raised.exception.cause)
        finally:
            httpd.shutdown()
            httpd.server_close()

    def test_truncated_download_is_bad_response(self):
        """A download cut short of its Content-Length is WebrpcBadResponse,
        through UrllibTransport (sync and async) as through a custom transport."""
        import threading
        from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

        class Handler(BaseHTTPRequestHandler):
            def do_POST(self):
                self.rfile.read(int(self.headers["Content-Length"]))
                self.send_response(200)
                self.send_header("Content-Type", "application/octet-stream")
                self.send_header("Content-Length", "100")
                self.end_headers()
                self.wfile.write(b"abc")
                self.close_connection = True

            def log_message(self, *args):
                pass

        httpd = ThreadingHTTPServer(("127.0.0.1", 0), Handler)
        threading.Thread(target=httpd.serve_forever, daemon=True).start()
        try:
            base = f"http://127.0.0.1:{httpd.server_port}"
            with self.assertRaises(sf.WebrpcBadResponse):
                sf.ServerFilesClient(base).get(None, None, None, False)

            async def main():
                with self.assertRaises(sf.WebrpcBadResponse):
                    await sf.AsyncServerFilesClient(base).get(None, None, None, False)

            asyncio.run(main())
        finally:
            httpd.shutdown()
            httpd.server_close()
        custom = sf.ServerFilesClient("http://test", lambda request: sf.HTTPResponse(200, {"Content-Length": "100"}, stream=iter([b"abc"])))
        with self.assertRaises(sf.WebrpcBadResponse):
            custom.get(None, None, None, False)


if __name__ == "__main__":
    if sys.argv[1:2] == ["client"]:
        run_client_suite(api.FilesClient(sys.argv[2]))
        asyncio.run(run_async_client_suite(api.AsyncFilesClient(sys.argv[2])))
        print("PYTHON FILES CLIENT -> SERVER OK")
    elif sys.argv[1:2] == ["serve"]:
        serve(int(sys.argv[2]), sys.argv[3:] == ["asgi"])
    else:
        sf = load(sys.argv[1], "server_files_gen")
        unittest.main(argv=sys.argv[:1])
