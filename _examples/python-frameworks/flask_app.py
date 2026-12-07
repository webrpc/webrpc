"""Flask with the Greeter service, two ways:

- mounted at /api: werkzeug's DispatcherMiddleware sends the requests below
  /api to wsgi_app, outside Flask's router;
- a Flask view at /rpc/ (the schema's basepath) that calls server.handle, so
  Flask's request hooks, sessions and error handlers apply.

Run: flask --app flask_app run
Call: GreeterClient("http://127.0.0.1:5000/api") or GreeterClient("http://127.0.0.1:5000")
"""

from collections.abc import Iterator
from dataclasses import replace
from urllib.parse import quote

from flask import Flask, Response, request
from werkzeug.middleware.dispatcher import DispatcherMiddleware

from example_gen import GreeterServer, HTTPRequest, wsgi_app
from service import Greeter

server = GreeterServer(Greeter())
app = Flask(__name__)


@app.get("/health")
def health() -> dict[str, str]:
    return {"status": "ok"}


@app.route("/rpc/<path:method>", methods=["GET", "POST", "PUT", "PATCH", "DELETE"])
def webrpc(method: str) -> Response:
    # request.path is decoded: the server takes the path encoded again.
    url = quote(request.path) + ("?" + request.query_string.decode("latin-1") if request.query_string else "")
    head = HTTPRequest(request.method, url, dict(request.headers))
    # A bad path or a declared length over the limit is answered unread. Else
    # read at most max_body_size + 1 bytes: handle answers 400 to more. If your
    # hooks read the body, set MAX_CONTENT_LENGTH to server.max_body_size and
    # pass request.get_data() instead.
    response = server.preflight(head)
    if response is None:
        response = server.handle(replace(head, body=request.stream.read(server.max_body_size + 1)))
    if isinstance(response.stream, Iterator):
        # A stream method: Flask sends each line as it is made, and closes
        # the stream when it ends or the client leaves.
        return Response(response.stream, response.status, response.headers)
    return Response(response.body, response.status, response.headers)


app.wsgi_app = DispatcherMiddleware(app.wsgi_app, {"/api": wsgi_app(server)})
