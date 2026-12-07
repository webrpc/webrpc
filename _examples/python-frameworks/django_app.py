"""Django with the Greeter service, two ways, in one file for brevity:

- mounted at /api: werkzeug's DispatcherMiddleware, in front of Django's WSGI
  application (in a project, in wsgi.py), sends the requests below /api to
  wsgi_app;
- a Django view at /rpc/ (the schema's basepath) that calls server.handle, so
  Django's middleware applies. webrpc has no CSRF token: exempt the view, and
  authenticate in on_request or in middleware.

Run: python django_app.py (serves application on 127.0.0.1:8000)
Call: GreeterClient("http://127.0.0.1:8000/api") or GreeterClient("http://127.0.0.1:8000")
"""

from django.conf import settings
from django.core.wsgi import get_wsgi_application
from django.http import HttpRequest, HttpResponse
from django.urls import re_path
from django.views.decorators.csrf import csrf_exempt
from werkzeug.middleware.dispatcher import DispatcherMiddleware

from example_gen import GreeterServer, HTTPRequest, wsgi_app
from service import Greeter

settings.configure(ROOT_URLCONF=__name__, ALLOWED_HOSTS=["127.0.0.1", "localhost"])

server = GreeterServer(Greeter())


@csrf_exempt
def webrpc(request: HttpRequest) -> HttpResponse:
    # get_full_path() is the path, encoded again, and the query.
    response = server.handle(HTTPRequest(request.method or "GET", request.get_full_path(), dict(request.headers), request.body))
    return HttpResponse(response.body, status=response.status, headers=response.headers)


urlpatterns = [re_path(r"^rpc/", webrpc)]

application = DispatcherMiddleware(get_wsgi_application(), {"/api": wsgi_app(server)})

if __name__ == "__main__":
    from wsgiref.simple_server import make_server

    make_server("127.0.0.1", 8000, application).serve_forever()
