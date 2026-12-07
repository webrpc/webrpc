"""Negative typing fixture for test.sh: a class with sync and async methods
satisfies neither ExampleService nor AsyncExampleService. mypy and pyright must
each report both assignments below (handle_async still runs such a class)."""

from typing_async_service import AsyncService

from example_full import AsyncExampleService, ExampleService, ItemSummary, RequestContext


class MixedService(AsyncService):
    def get_items(self, ctx: RequestContext) -> list[ItemSummary]:  # type: ignore[override]  # pyright: ignore[reportIncompatibleMethodOverride]
        return []


sync_service: ExampleService = MixedService()  # error: not ExampleService
async_service: AsyncExampleService = MixedService()  # error: not AsyncExampleService
