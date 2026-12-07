"""Async transports for Async<Service>Client, over aiohttp and httpx: for many
concurrent calls, as the default runs one urllib call per worker thread.
Cancelling a call cancels its HTTP request.

    async with aiohttp.ClientSession() as session:
        client = AsyncGreeterClient("https://api.example.com", aiohttp_transport(session))
"""

import aiohttp
import httpx

from example_gen import AsyncTransport, HTTPRequest, HTTPResponse


def aiohttp_transport(session: aiohttp.ClientSession) -> AsyncTransport:
    async def send(request: HTTPRequest) -> HTTPResponse:
        async with session.request(request.method, request.url, headers=dict(request.headers), data=request.body) as response:
            return HTTPResponse(response.status, dict(response.headers), await response.read())

    return send


def httpx_transport(client: httpx.AsyncClient) -> AsyncTransport:
    async def send(request: HTTPRequest) -> HTTPResponse:
        response = await client.request(request.method, request.url, headers=request.headers, content=request.body)
        return HTTPResponse(response.status_code, dict(response.headers), response.content)

    return send
