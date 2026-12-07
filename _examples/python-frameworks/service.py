"""The Greeter service of example.ridl: sync for the WSGI frameworks (Flask,
Django), async for the ASGI ones (FastAPI)."""

from collections.abc import AsyncIterator, Iterator

from example_gen import EmptyName, RequestContext, WebrpcFile


def greeting(name: str) -> str:
    if not name:
        raise EmptyName()
    return f"Hello, {name}!"


class Greeter:
    """Implements the Greeter protocol, served by handle and wsgi_app."""

    def greet(self, ctx: RequestContext, name: str) -> str:
        return greeting(name)

    def count(self, ctx: RequestContext, n: int) -> Iterator[int]:
        # Each yield is one item of the stream, sent as the client reads it.
        yield from range(1, n + 1)

    def echo(self, ctx: RequestContext, data: WebrpcFile) -> WebrpcFile:
        # An upload is whole in memory, as is the file a method returns.
        return data


class AsyncGreeter:
    """Implements the AsyncGreeter protocol, served by handle_async and asgi_app."""

    async def greet(self, ctx: RequestContext, name: str) -> str:
        return greeting(name)

    async def count(self, ctx: RequestContext, n: int) -> AsyncIterator[int]:
        for number in range(1, n + 1):
            yield number

    async def echo(self, ctx: RequestContext, data: WebrpcFile) -> WebrpcFile:
        return data
