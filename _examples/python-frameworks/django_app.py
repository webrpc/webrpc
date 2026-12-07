"""Django with the Greeter service, two ways, in one file for brevity:

- mounted at /api: werkzeug's DispatcherMiddleware, in front of Django's WSGI
  application (in a project, in wsgi.py), sends the requests below /api to
  wsgi_app;
- a Django view at /rpc/ (the schema's basepath) that calls server.handle, so
  Django's middleware applies.

webrpc clients send no CSRF token, so the view is csrf_exempt. That is safe
only when callers authenticate with a credential the browser does not send
on its own, such as a bearer token or an API key header. If the session
cookie authenticates the calls, keep CSRF protection and send the token.

Run: python django_app.py (serves application on 127.0.0.1:8000)
Call: GreeterClient("http://127.0.0.1:8000/api") or GreeterClient("http://127.0.0.1:8000")
"""

from collections.abc import Iterator
from dataclasses import replace

from django.conf import settings
from django.core.wsgi import get_wsgi_application
from django.http import HttpRequest, HttpResponse, StreamingHttpResponse
from django.urls import re_path
from django.views.decorators.csrf import csrf_exempt
from werkzeug.middleware.dispatcher import DispatcherMiddleware

from example_gen import GreeterServer, HTTPRequest, wsgi_app
from service import Greeter

settings.configure(ROOT_URLCONF=__name__, ALLOWED_HOSTS=["127.0.0.1", "localhost"])

server = GreeterServer(Greeter())


@csrf_exempt  # only for bearer or API key auth: see the module docstring
def webrpc(request: HttpRequest) -> HttpResponse:
    # get_full_path_info() is the path below the script prefix, encoded again, and the query.
    head = HTTPRequest(request.method or "GET", request.get_full_path_info(), dict(request.headers))
    # A bad path or a declared length over the limit is answered unread. Else
    # read at most max_body_size + 1 bytes, which handle answers 400 to: not
    # request.body, which DATA_UPLOAD_MAX_MEMORY_SIZE (2.5 MiB) limits. If your
    # middleware reads the body, set DATA_UPLOAD_MAX_MEMORY_SIZE to
    # server.max_body_size and pass request.body instead.
    response = server.preflight(head)
    if response is None:
        response = server.handle(replace(head, body=request.read(server.max_body_size + 1)))
    if isinstance(response.stream, Iterator):
        # A stream method: Django sends each line as it is made, and closes
        # the stream when it ends or the client leaves.
        return StreamingHttpResponse(response.stream, status=response.status, headers=response.headers)
    return HttpResponse(response.body, status=response.status, headers=response.headers)


urlpatterns = [re_path(r"^rpc/", webrpc)]

application = DispatcherMiddleware(get_wsgi_application(), {"/api": wsgi_app(server)})

if __name__ == "__main__":
    from wsgiref.simple_server import make_server

    make_server("127.0.0.1", 8000, application).serve_forever()
