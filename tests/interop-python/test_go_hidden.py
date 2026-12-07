"""Arguments and outputs with json = - (hidden.json) against the Go peer
(go/hidden): on the wire nowhere but as REST params, else Go's zero value.

python test_go_hidden.py <module> client <url>   the Python client against the Go server
python test_go_hidden.py <module> serve <port>   serves the Python server for the Go client
"""
import importlib.util
import sys
from datetime import UTC, datetime
from wsgiref.simple_server import WSGIRequestHandler, make_server

spec = importlib.util.spec_from_file_location("hidden_gen", sys.argv[1])
api = importlib.util.module_from_spec(spec)
sys.modules[spec.name] = api
spec.loader.exec_module(api)


class HiddenImpl:
    """The Go peer's implementation: its answers name what the method received."""

    def echo(self, ctx, name, secret, token, count, at, box, tags, mode):
        at_text = at.astimezone(UTC).isoformat().replace("+00:00", "Z")
        box_text = "<nil>" if box is None else str(box.id)
        token_text = "<nil>" if token is None else token
        echo = f'name={name} secret="{secret}" token={token_text} count={count} at={at_text} box={box_text} tags=[{" ".join(tags)}] mode={mode.value}'
        return echo, "never sent"

    def update(self, ctx, id, name, secret):
        return f'id={id} name={name} secret="{secret}"'

    def find(self, ctx, name, secret):
        return f"name={name} secret={'<nil>' if secret is None else secret}"


def run_client(client):
    echo, hidden = client.echo("n", "s", "t", 5, datetime.now(UTC), api.Box(id=1), ["x"], api.Mode.OFF)
    assert echo == 'name=n secret="" token=<nil> count=0 at=0001-01-01T00:00:00Z box=<nil> tags=[] mode=ON', echo
    assert hidden == "", hidden
    assert client.update(7, "n", "s") == 'id=7 name=n secret=""'
    assert client.find("n", "s") == "name=n secret=s"
    assert client.find("n", None) == "name=n secret=<nil>"


class QuietHandler(WSGIRequestHandler):
    def log_message(self, *args):
        pass


if __name__ == "__main__":
    if sys.argv[2] == "client":
        # The same calls in process first, then against the Go server.
        run_client(api.HiddenClient("http://test", api.HiddenServer(HiddenImpl()).handle))
        run_client(api.HiddenClient(sys.argv[3]))
        print("PYTHON HIDDEN CLIENT OK")
    else:
        make_server("127.0.0.1", int(sys.argv[3]), api.wsgi_app(api.HiddenServer(HiddenImpl())), handler_class=QuietHandler).serve_forever()
