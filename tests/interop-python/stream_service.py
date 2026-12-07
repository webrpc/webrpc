"""The Stream service of ../interop-rust/stream.ridl, a port of the Go
fixture's (../interop-rust/go/stream/main.go), sync and async, for the
stream interop and in-process tests; and the items each method sends."""
import importlib.util
import pathlib
import sys
from datetime import UTC, datetime, timedelta

_path = pathlib.Path(__file__).parent / "stream.gen.py"
_spec = importlib.util.spec_from_file_location("stream_gen", _path)
api = importlib.util.module_from_spec(_spec)
sys.modules[_spec.name] = api
_spec.loader.exec_module(api)

BASE_TIME = datetime(2026, 1, 1, tzinfo=UTC)


def countdown_item(n):
    return n, BASE_TIME + timedelta(seconds=n)


def shape_item(i):
    """The i-th item of StreamShapes: (kind, state, data, opt_data, node, opt_node, note)."""
    if i % 2 == 0:
        node = api.StreamNode(id=i + 1, parent=api.StreamNode(id=100, parent=None), next=api.StreamNode(id=101, parent=None))
        return (api.StreamKind.Warn, api.StreamState.Open, b"\x00\x01\xfe\xff", b"\x42", node, api.StreamNode(id=200, parent=None), "present")
    return api.StreamKind.Error, None, b"", None, api.StreamNode(id=i + 1, parent=None), None, None


def shape_succinct_item(i):
    kind, state, data, opt_data, node, opt_node, note = shape_item(i)
    tags = ["t1", "t2"] if i % 2 == 0 else []
    return api.StreamShapesResponse(
        kind=kind, state=state, data=data, opt_data=opt_data, node=node, opt_node=opt_node, tags=tags, note=note
    )


class StreamImpl:
    def countdown(self, ctx, from_):
        for n in range(from_, 0, -1):
            yield countdown_item(n)

    def watch(self, ctx, req):
        for seq in range(1, req.count + 1):
            yield api.WatchResponse(key=req.key, seq=seq)

    def countdown_fail(self, ctx, from_):
        yield from_
        raise api.CountdownFailed(f"failed after {from_}")

    def pulse(self, ctx, count):
        for _ in range(count):
            yield None

    def fail_immediately(self, ctx):
        raise api.ImmediateFail("failed before first item")

    def null_list(self, ctx):
        yield []
        yield ["a", "b"]

    def stream_shapes(self, ctx, count):
        for i in range(count):
            yield shape_item(i)

    def stream_shapes_succinct(self, ctx, req):
        for i in range(req.count):
            yield shape_succinct_item(i)


class AsyncStreamImpl:
    """StreamImpl with async generators."""

    def __init__(self):
        self._sync = StreamImpl()

    def __getattr__(self, name):
        method = getattr(self._sync, name)

        async def stream(ctx, *args):
            for item in method(ctx, *args):
                yield item

        return stream
