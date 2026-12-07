"""Typing fixture for the static checks in test.sh: implements the
AsyncExampleService protocol and calls AsyncExampleServiceClient, against the
module generated from example.ridl with -client and -server."""

from datetime import UTC, datetime
from typing import assert_type

from uvicorn._types import ASGI3Application

from example_full import (
    AsyncExampleService,
    AsyncExampleServiceClient,
    AsyncTransport,
    CreateItemRequest,
    ExampleServiceServer,
    HTTPRequest,
    HTTPResponse,
    Item,
    ItemSummary,
    ItemTier,
    NoSuchItem,
    RequestContext,
    WebrpcError,
    asgi_app,
)


class AsyncService:
    async def get_items(self, ctx: RequestContext) -> list[ItemSummary]:
        return [ItemSummary(id="1", name="one")]

    async def get_item(self, ctx: RequestContext, item_id: str) -> Item | None:
        if item_id == "missing":
            raise NoSuchItem(f"no item {item_id}")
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

    async def create_item(self, ctx: RequestContext, item: CreateItemRequest | None) -> None:
        ctx.state["created"] = item

    async def put_one(self, ctx: RequestContext, item_id: str) -> None:
        pass

    async def take_one(self, ctx: RequestContext, item_id: str) -> None:
        pass

    async def delete_item(self, ctx: RequestContext, item_id: str) -> None:
        pass

    async def count_by_tier(self, ctx: RequestContext) -> dict[ItemTier, int]:
        return {ItemTier.REGULAR: 1}


async def on_request(ctx: RequestContext) -> None:
    if ctx.headers.get("authorization") is None and "auth" in ctx.annotations:
        raise WebrpcError("unauthorized")


async def serve() -> None:
    service: AsyncExampleService = AsyncService()
    server = ExampleServiceServer(service, on_request=on_request)
    response = await server.handle_async(HTTPRequest("POST", "/v1/ExampleService/GetItems", {"Content-Type": "application/json"}, b"{}"))
    assert_type(response, HTTPResponse)
    app: ASGI3Application = asgi_app(server)
    assert callable(app)


async def call() -> None:
    server = ExampleServiceServer(AsyncService())
    transport: AsyncTransport = server.handle_async
    client = AsyncExampleServiceClient("http://test", transport, headers={"Authorization": "Bearer x"})
    assert_type(await client.get_items(), list[ItemSummary])
    assert_type(await client.get_item("1"), Item | None)
    assert_type(await client.create_item(CreateItemRequest(name="n", tier=ItemTier.REGULAR)), None)
    assert_type(await client.count_by_tier(), dict[ItemTier, int])
    AsyncExampleServiceClient("https://example.com/api")
