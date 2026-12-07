"""A basepath outside ASCII (basepath.ridl): the client percent-encodes it
as UTF-8, and the server matches the encoded and the raw form, as Go does.
Run by test.sh with the module generated from basepath.ridl."""
import importlib.util
import sys
import threading
from wsgiref.simple_server import WSGIRequestHandler, make_server

spec = importlib.util.spec_from_file_location("basepath", sys.argv[1])
api = importlib.util.module_from_spec(spec)
sys.modules[spec.name] = api
spec.loader.exec_module(api)


class Menu:
    def echo(self, ctx, note):
        return note


server = api.MenuServer(Menu())
sent = []


def transport(request):
    sent.append(request.url)
    return server.handle(request)


assert api.MenuClient("http://test", transport).echo("hi") == "hi"
assert sent == ["http://test/caf%C3%A9/Menu/Echo"], sent
for path in ("/caf%C3%A9/Menu/Echo", "/café/Menu/Echo"):
    response = server.handle(api.HTTPRequest("POST", path, {"Content-Type": "application/json"}, b'{"note": "x"}'))
    assert response.status == 200, (path, response)


class QuietHandler(WSGIRequestHandler):
    def log_message(self, *args):
        pass


httpd = make_server("127.0.0.1", 0, api.wsgi_app(server), handler_class=QuietHandler)
threading.Thread(target=httpd.serve_forever, daemon=True).start()
try:
    assert api.MenuClient("http://127.0.0.1:%d" % httpd.server_address[1]).echo("over urllib") == "over urllib"
finally:
    httpd.shutdown()
    httpd.server_close()
print("BASEPATH OK")
