"""Serves the generated TestApi and TestApiRest, for the Go reference client
(webrpc-test -client, and -client -rest): over WSGI under werkzeug's server,
which reads the chunked uploads of Go's client (wsgiref reads none), or with
"asgi" as async services over ASGI under uvicorn (both test dependencies).

Usage: python serve.py <port> [asgi]
"""
import sys
from common import COMPLEX, ENUM_LIST, ENUM_MAP, FILE_CONTENT, FILE_NAME, FILES_CONTENT, ONE, SCHEMA_ERRORS, THREE, TWO, api, asynced
from rest_service import TestApiRestImpl


def _expect(name, want, got):
    if want != got:
        raise api.UnexpectedValue(cause=f"{name}: want {want!r}, got {got!r}")


class TestApiImpl:
    def get_empty(self, ctx):
        return None

    def get_error(self, ctx):
        # The Go reference server returns a plain error: a 400 WebrpcEndpoint.
        raise api.WebrpcEndpoint(cause="internal error")

    def get_one(self, ctx):
        return ONE

    def send_one(self, ctx, one):
        _expect("one", ONE, one)

    def get_multi(self, ctx):
        return ONE, TWO, THREE

    def send_multi(self, ctx, one, two, three):
        _expect("one", ONE, one)
        _expect("two", TWO, two)
        _expect("three", THREE, three)

    def get_complex(self, ctx):
        return COMPLEX

    def send_complex(self, ctx, complex):
        _expect("complex", COMPLEX, complex)

    def get_enum_list(self, ctx):
        return ENUM_LIST

    def get_enum_map(self, ctx):
        return ENUM_MAP

    def get_schema_error(self, ctx, code):
        for want, cls, cause in SCHEMA_ERRORS:
            if want == code:
                raise cls(cause=cause)

    def upload_file(self, ctx, name, data):
        _expect("name", FILE_NAME, name)
        _expect("data", FILE_CONTENT, data.data)
        return len(data.data)

    def upload_files(self, ctx, files):
        _expect("files", FILES_CONTENT, [file.data for file in files])
        return len(files)

    def download_file(self, ctx, name):
        _expect("name", FILE_NAME, name)
        return api.WebrpcFile(FILE_CONTENT, name=name, content_type="application/octet-stream")

    def echo_file(self, ctx, data):
        return data


if __name__ == "__main__":
    port = int(sys.argv[1])
    if sys.argv[2:] == ["asgi"]:
        import uvicorn

        app = api.asgi_app(api.TestApiServer(asynced(TestApiImpl())), api.TestApiRestServer(asynced(TestApiRestImpl())))
        uvicorn.run(app, host="127.0.0.1", port=port, log_level="warning", lifespan="off")
    else:
        import logging

        from werkzeug.serving import make_server

        logging.getLogger("werkzeug").setLevel(logging.ERROR)
        app = api.wsgi_app(api.TestApiServer(TestApiImpl()), api.TestApiRestServer(TestApiRestImpl()))
        make_server("127.0.0.1", port, app, threaded=True).serve_forever()
