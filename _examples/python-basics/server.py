"""Serves the Example and Admin services over HTTP with wsgiref, from the
standard library: python3 server.py serves on 127.0.0.1:4242, or on $PORT.
Any WSGI server (gunicorn, uWSGI, waitress, ...) can serve `app` instead."""

import logging
import os
from wsgiref.simple_server import make_server

from example_gen import AdminServer, ExampleServer, wsgi_app
from service import AdminService, ExampleService, authenticate, log_error

# One WSGI app for both services: a request goes to the server with a route
# for its path, and an unknown path gets the first server's 404.
app = wsgi_app(
    ExampleServer(ExampleService(), on_request=authenticate, on_error=log_error),
    AdminServer(AdminService(), on_request=authenticate, on_error=log_error),
)


def main() -> None:
    logging.basicConfig(level=logging.INFO)
    port = int(os.environ.get("PORT", "4242"))
    with make_server("127.0.0.1", port, app) as httpd:
        print(f"serving on http://127.0.0.1:{port}")
        httpd.serve_forever()


if __name__ == "__main__":
    main()
