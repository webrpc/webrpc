"""Typing fixture for the static checks in test.sh: implements the Stream and
AsyncStream protocols with generators and async generators, and reads the
streams of StreamClient and AsyncStreamClient, against the module generated
from ../interop-rust/stream.ridl with -client and -server."""

from collections.abc import AsyncIterator, Iterator
from datetime import UTC, datetime
from typing import assert_type

from stream_full import (
    AsyncStream,
    AsyncStreamClient,
    AsyncStreamReader,
    CountdownFailed,
    RequestContext,
    Stream,
    StreamClient,
    StreamKind,
    StreamNode,
    StreamReader,
    StreamServer,
    StreamShapesRequest,
    StreamShapesResponse,
    StreamState,
    WatchRequest,
    WatchResponse,
    asgi_app,
    wsgi_app,
)

AT = datetime(2026, 1, 1, tzinfo=UTC)
Shape = tuple[StreamKind, StreamState | None, bytes, bytes | None, StreamNode | None, StreamNode | None, str | None]


class SyncService:
    def countdown(self, ctx: RequestContext, from_: int) -> Iterator[tuple[int, datetime]]:
        for n in range(from_, 0, -1):
            yield n, AT

    def watch(self, ctx: RequestContext, watch_request: WatchRequest) -> Iterator[WatchResponse | None]:
        yield WatchResponse(key=watch_request.key, seq=1)

    def countdown_fail(self, ctx: RequestContext, from_: int) -> Iterator[int]:
        yield from_
        raise CountdownFailed("failed")

    def pulse(self, ctx: RequestContext, count: int) -> Iterator[None]:
        for _ in range(count):
            yield

    def fail_immediately(self, ctx: RequestContext) -> Iterator[int]:
        return iter(())

    def null_list(self, ctx: RequestContext) -> Iterator[list[str]]:
        yield []

    def stream_shapes(self, ctx: RequestContext, count: int) -> Iterator[Shape]:
        yield StreamKind.Info, None, b"", None, StreamNode(id=1, parent=None), None, None

    def stream_shapes_succinct(self, ctx: RequestContext, stream_shapes_request: StreamShapesRequest) -> Iterator[StreamShapesResponse | None]:
        yield None


class AsyncService:
    async def countdown(self, ctx: RequestContext, from_: int) -> AsyncIterator[tuple[int, datetime]]:
        yield from_, AT

    async def watch(self, ctx: RequestContext, watch_request: WatchRequest) -> AsyncIterator[WatchResponse | None]:
        yield WatchResponse(key=watch_request.key, seq=1)

    async def countdown_fail(self, ctx: RequestContext, from_: int) -> AsyncIterator[int]:
        yield from_

    async def pulse(self, ctx: RequestContext, count: int) -> AsyncIterator[None]:
        yield

    async def fail_immediately(self, ctx: RequestContext) -> AsyncIterator[int]:
        raise CountdownFailed("failed")
        yield 0

    async def null_list(self, ctx: RequestContext) -> AsyncIterator[list[str]]:
        yield []

    async def stream_shapes(self, ctx: RequestContext, count: int) -> AsyncIterator[Shape]:
        yield StreamKind.Info, None, b"", None, None, None, None

    async def stream_shapes_succinct(self, ctx: RequestContext, stream_shapes_request: StreamShapesRequest) -> AsyncIterator[StreamShapesResponse | None]:
        yield None


sync_service: Stream = SyncService()
async_service: AsyncStream = AsyncService()
wsgi = wsgi_app(StreamServer(sync_service, stream_keep_alive=None))
asgi = asgi_app(StreamServer(async_service, stream_keep_alive=30.0))


def read(client: StreamClient) -> list[str]:
    keys: list[str] = []
    with client.watch(WatchRequest(key="k", count=2)) as events:
        assert_type(events, StreamReader[WatchResponse | None])
        for event in events:
            if event is not None:
                keys.append(event.key)
    for n, at in client.countdown(3):
        assert_type(n, int)
        assert_type(at, datetime)
    for pulse in client.pulse(1):
        assert_type(pulse, None)
    return keys


async def read_async(client: AsyncStreamClient) -> list[int]:
    seqs: list[int] = []
    async with client.watch(WatchRequest(key="k", count=2)) as events:
        assert_type(events, AsyncStreamReader[WatchResponse | None])
        async for event in events:
            if event is not None:
                seqs.append(event.seq)
    async for n, _ in client.countdown(3):
        seqs.append(n)
    return seqs
