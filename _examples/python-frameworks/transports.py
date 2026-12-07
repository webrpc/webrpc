"""Transports for the generated clients over popular HTTP libraries, to reuse
connections, add retries or use a proxy. A transport raises only when it has
no response; it returns error statuses as responses. Like UrllibTransport, it
follows no redirect: a 3xx is the response, which the client refuses, rather
than a POST replayed elsewhere.

For a stream method the client sets request.stream_response: the transport
returns at the response headers, with the body in HTTPResponse.stream, read
as it arrives. The client closes it, which releases the connection.

Sync, for <Service>Client:

    client = GreeterClient("https://api.example.com", httpx_transport(httpx.Client(timeout=10)))
    client = GreeterClient("https://api.example.com", requests_transport(requests.Session()))

Async, for Async<Service>Client, for many concurrent calls (the default runs
one urllib call per worker thread). Cancelling a call cancels its request:

    async with aiohttp.ClientSession() as session:
        client = AsyncGreeterClient("https://api.example.com", aiohttp_transport(session))
"""

import inspect
from collections.abc import AsyncIterator, Callable, Iterator

import aiohttp
import httpx
import requests

from example_gen import AsyncTransport, HTTPRequest, HTTPResponse, Transport


class Chunks:
    """A live response body: its chunks as they arrive, and close() to release
    the connection, even before the first chunk is read."""

    def __init__(self, chunks: Iterator[bytes], close: Callable[[], object]) -> None:
        self._chunks = chunks
        self._close = close

    def __iter__(self) -> Iterator[bytes]:
        return self

    def __next__(self) -> bytes:
        return next(self._chunks)

    def close(self) -> None:
        self._close()


class AsyncChunks:
    """Chunks for an async transport: aclose() releases the connection."""

    def __init__(self, chunks: AsyncIterator[bytes], close: Callable[[], object]) -> None:
        self._chunks = chunks
        self._close = close

    def __aiter__(self) -> AsyncIterator[bytes]:
        return self

    async def __anext__(self) -> bytes:
        return await anext(self._chunks)

    async def aclose(self) -> None:
        result = self._close()
        if inspect.isawaitable(result):
            await result


def httpx_transport(client: httpx.Client) -> Transport:
    def send(request: HTTPRequest) -> HTTPResponse:
        built = client.build_request(request.method, request.url, headers=request.headers, content=request.body)
        response = client.send(built, stream=request.stream_response, follow_redirects=False)
        if request.stream_response:
            return HTTPResponse(response.status_code, dict(response.headers), stream=Chunks(response.iter_bytes(), response.close))
        return HTTPResponse(response.status_code, dict(response.headers), response.content)

    return send


def requests_transport(session: requests.Session, timeout: float = 30.0) -> Transport:
    def send(request: HTTPRequest) -> HTTPResponse:
        response = session.request(
            request.method, request.url, headers=request.headers, data=request.body, timeout=timeout, allow_redirects=False, stream=request.stream_response
        )
        if request.stream_response:
            # read1: each chunk as it arrives. Not iter_content(chunk_size=None),
            # which reads a body without a length or chunks to its end first.
            chunks = iter(lambda: response.raw.read1(64 << 10, decode_content=True), b"")
            return HTTPResponse(response.status_code, dict(response.headers), stream=Chunks(chunks, response.close))
        return HTTPResponse(response.status_code, dict(response.headers), response.content)

    return send


def httpx_async_transport(client: httpx.AsyncClient) -> AsyncTransport:
    async def send(request: HTTPRequest) -> HTTPResponse:
        built = client.build_request(request.method, request.url, headers=request.headers, content=request.body)
        response = await client.send(built, stream=request.stream_response, follow_redirects=False)
        if request.stream_response:
            return HTTPResponse(response.status_code, dict(response.headers), stream=AsyncChunks(response.aiter_bytes(), response.aclose))
        return HTTPResponse(response.status_code, dict(response.headers), response.content)

    return send


def aiohttp_transport(session: aiohttp.ClientSession) -> AsyncTransport:
    async def send(request: HTTPRequest) -> HTTPResponse:
        if request.stream_response:
            # Not "async with": the response stays open, and the client closes it.
            response = await session.request(request.method, request.url, headers=dict(request.headers), data=request.body, allow_redirects=False)
            return HTTPResponse(response.status, dict(response.headers), stream=AsyncChunks(response.content.iter_any(), response.release))
        async with session.request(request.method, request.url, headers=dict(request.headers), data=request.body, allow_redirects=False) as response:
            return HTTPResponse(response.status, dict(response.headers), await response.read())

    return send
