"""Typing fixture for the static checks in test.sh: implements the
ExampleService protocol and calls ExampleServiceClient, against the module
generated from example.ridl with -client and -server."""

from datetime import UTC, datetime
from typing import assert_type

from example_full import (
    CreateItemRequest,
    ExampleService,
    ExampleServiceClient,
    ExampleServiceServer,
    HTTPRequest,
    HTTPResponse,
    Item,
    ItemSummary,
    ItemTier,
    NoSuchItem,
    RequestContext,
    Transport,
    UrllibTransport,
    WebrpcError,
    wsgi_app,
)


class Service:
    def get_items(self, ctx: RequestContext) -> list[ItemSummary]:
        return [ItemSummary(id="1", name="one")]

    def get_item(self, ctx: RequestContext, item_id: str) -> Item | None:
        if item_id == "missing":
            raise NoSuchItem(f"no item {item_id}")
        ctx.response_headers["X-Item"] = item_id
        return Item(
            id=item_id,
            name="one",
            tier=ItemTier.PREMIUM,
            count=1,
            quantity=2,
            balance=10**20,
            tags=[],
            attributes={},
            class_="c",
            created_at=datetime(2020, 1, 1, tzinfo=UTC),
        )

    def create_item(self, ctx: RequestContext, item: CreateItemRequest | None) -> None:
        ctx.state["created"] = item

    def put_one(self, ctx: RequestContext, item_id: str) -> None:
        pass

    def take_one(self, ctx: RequestContext, item_id: str) -> None:
        pass

    def delete_item(self, ctx: RequestContext, item_id: str) -> None:
        pass

    def count_by_tier(self, ctx: RequestContext) -> dict[ItemTier, int]:
        return {ItemTier.REGULAR: 1}


def on_request(ctx: RequestContext) -> None:
    if ctx.headers.get("authorization") is None and "auth" in ctx.annotations:
        raise WebrpcError("unauthorized")


def on_error(ctx: RequestContext, err: WebrpcError) -> None:
    print(ctx.service, ctx.method, err.code)


def serve() -> None:
    service: ExampleService = Service()
    server = ExampleServiceServer(service, on_request=on_request, on_error=on_error, max_body_size=1 << 20)
    response = server.handle(HTTPRequest("POST", "/v1/ExampleService/GetItems", {"Content-Type": "application/json"}, b"{}"))
    assert_type(response, HTTPResponse)
    assert_type(server.matches(HTTPRequest("GET", "/")), bool)
    app = wsgi_app(server)
    assert callable(app)


def call() -> None:
    server = ExampleServiceServer(Service())
    transport: Transport = server.handle
    client = ExampleServiceClient("http://test", transport, headers={"Authorization": "Bearer x"})
    assert_type(client.get_items(), list[ItemSummary])
    assert_type(client.get_item("1"), Item | None)
    assert_type(client.create_item(CreateItemRequest(name="n", tier=ItemTier.REGULAR)), None)
    assert_type(client.count_by_tier(), dict[ItemTier, int])
    ExampleServiceClient("https://example.com/api", UrllibTransport(timeout=5.0))
