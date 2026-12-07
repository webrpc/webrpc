"""The Greeter service of example.ridl: sync for the WSGI frameworks (Flask,
Django), async for the ASGI ones (FastAPI)."""

from example_gen import EmptyName, RequestContext


def greeting(name: str) -> str:
    if not name:
        raise EmptyName()
    return f"Hello, {name}!"


class Greeter:
    """Implements the Greeter protocol, served by handle and wsgi_app."""

    def greet(self, ctx: RequestContext, name: str) -> str:
        return greeting(name)


class AsyncGreeter:
    """Implements the AsyncGreeter protocol, served by handle_async and asgi_app."""

    async def greet(self, ctx: RequestContext, name: str) -> str:
        return greeting(name)
