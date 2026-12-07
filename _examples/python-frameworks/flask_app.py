"""Flask with the Greeter service, two ways:

- mounted at /api: werkzeug's DispatcherMiddleware sends the requests below
  /api to wsgi_app, outside Flask's router;
- a Flask view at /rpc/ (the schema's basepath) that calls server.handle, so
  Flask's request hooks, sessions and error handlers apply.

Run: flask --app flask_app run
Call: GreeterClient("http://127.0.0.1:5000/api") or GreeterClient("http://127.0.0.1:5000")
"""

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
    response = server.handle(HTTPRequest(request.method, url, dict(request.headers), request.get_data()))
    return Response(response.body, response.status, response.headers)


app.wsgi_app = DispatcherMiddleware(app.wsgi_app, {"/api": wsgi_app(server)})
