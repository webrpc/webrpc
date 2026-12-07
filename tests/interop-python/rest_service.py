"""The TestApiRest implementation, a port of the Go reference server's
(tests/server/rest.go), for the REST interop and in-process tests."""
import dataclasses
import threading
from datetime import UTC

from common import api


class TestApiRestImpl:
    def __init__(self):
        self.items = {}
        self.lock = threading.Lock()

    def _get(self, id):
        if id not in self.items:
            raise api.UnexpectedValue(cause=f"no item {id}")
        return self.items[id]

    def get_item(self, ctx, req):
        with self.lock:
            item = self._get(req.id)
            name = item.name + (" (details)" if req.details else "")
            return api.GetItemResponse(item=api.Item(id=item.id, name=name))

    def list_items(self, ctx, req):
        with self.lock:
            # Echo the decoded query params as a first item, as the Go server does.
            echo = f"q={'true' if req.q is not None else 'false'} tags=[{' '.join(req.tags)}] limit={req.limit}"
            return api.ListItemsResponse(items=[api.Item(id=0, name=echo), *self.items.values()])

    def create_item(self, ctx, req):
        with self.lock:
            if req.item is None:
                raise api.MissingArgument(cause="item is required")
            self.items[req.item.id] = req.item
            return api.CreateItemResponse(item=req.item)

    def update_item(self, ctx, id, name):
        with self.lock:
            item = self.items[id] = dataclasses.replace(self._get(id), name=name)
            return item

    def patch_item(self, ctx, id, name):
        with self.lock:
            item = self._get(id)
            if name is not None:
                item = self.items[id] = dataclasses.replace(item, name=name)
            return item

    def upsert_item(self, ctx, item):
        with self.lock:
            if item is None:
                raise api.MissingArgument(cause="item is required")
            # Declared 200|201: 201 on create, 200 on update.
            ctx.status = 200 if item.id in self.items else 201
            self.items[item.id] = item
            return item

    def delete_item(self, ctx, id):
        with self.lock:
            self._get(id)
            del self.items[id]
            # Declared 200|204 on an empty response: no body either way.
            ctx.status = 200 if id == 10 else 204

    def purge_items(self, ctx):
        with self.lock:
            self.items = {}

    def query_items(self, ctx, q):
        with self.lock:
            return [item for item in self.items.values() if q in item.name]

    def echo_params(self, ctx, str_, num, flag, fl, ts, status, tags, opt):
        # Formatted as Go's fmt does: 1.5, 2 (not 2.0), [a b], <nil>.
        fl_text = repr(fl).removesuffix(".0")
        at = ts.astimezone(UTC).strftime("%Y-%m-%dT%H:%M:%SZ")
        return (
            f"str={str_} num={num} flag={'true' if flag else 'false'} fl={fl_text} ts={at} "
            f"status={status.value} tags=[{' '.join(tags)}] opt={'<nil>' if opt is None else opt}"
        )

    def get_child(self, ctx, id, child_id):
        return f"/items/{id}/children/{child_id}"

    def get_item_status(self, ctx, id):
        with self.lock:
            return f"latest status of item {id}: {self._get(id).name}"

    def reset_items(self, ctx):
        with self.lock:
            self.items = {}

    def rpc_method(self, ctx, id):
        with self.lock:
            return self._get(id)

    def lookup_item(self, ctx, id):
        return self.rpc_method(ctx, id)

    def find_items(self, ctx, q):
        return self.query_items(ctx, q)

    def echo_big_int(self, ctx, id, n):
        return id, n
