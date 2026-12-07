"""Serves the generated TestApi and TestApiRest, for the Go reference client
(webrpc-test -client, and -client -rest): over WSGI under wsgiref, or with
"asgi" as async services over ASGI under uvicorn (a test dependency).

Usage: python serve.py <port> [asgi]
"""
import sys
from wsgiref.simple_server import WSGIRequestHandler, make_server

from common import COMPLEX, ENUM_LIST, ENUM_MAP, ONE, SCHEMA_ERRORS, THREE, TWO, api, asynced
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


class QuietHandler(WSGIRequestHandler):
    def log_message(self, format, *args):
        pass


if __name__ == "__main__":
    port = int(sys.argv[1])
    if sys.argv[2:] == ["asgi"]:
        import uvicorn

        app = api.asgi_app(api.TestApiServer(asynced(TestApiImpl())), api.TestApiRestServer(asynced(TestApiRestImpl())))
        uvicorn.run(app, host="127.0.0.1", port=port, log_level="warning", lifespan="off")
    else:
        app = api.wsgi_app(api.TestApiServer(TestApiImpl()), api.TestApiRestServer(TestApiRestImpl()))
        make_server("127.0.0.1", port, app, handler_class=QuietHandler).serve_forever()
