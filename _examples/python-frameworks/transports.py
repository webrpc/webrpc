"""Transports for the generated clients over popular HTTP libraries, to reuse
connections, add retries or use a proxy. A transport raises only when it has
no response; it returns error statuses as responses. Like UrllibTransport, it
follows no redirect: a 3xx is the response, which the client refuses, rather
than a POST replayed elsewhere.

Sync, for <Service>Client:

    client = GreeterClient("https://api.example.com", httpx_transport(httpx.Client(timeout=10)))
    client = GreeterClient("https://api.example.com", requests_transport(requests.Session()))

Async, for Async<Service>Client, for many concurrent calls (the default runs
one urllib call per worker thread). Cancelling a call cancels its request:

    async with aiohttp.ClientSession() as session:
        client = AsyncGreeterClient("https://api.example.com", aiohttp_transport(session))
"""

import aiohttp
import httpx
import requests

from example_gen import AsyncTransport, HTTPRequest, HTTPResponse, Transport


def httpx_transport(client: httpx.Client) -> Transport:
    def send(request: HTTPRequest) -> HTTPResponse:
        response = client.request(request.method, request.url, headers=request.headers, content=request.body, follow_redirects=False)
        return HTTPResponse(response.status_code, dict(response.headers), response.content)

    return send


def requests_transport(session: requests.Session, timeout: float = 30.0) -> Transport:
    def send(request: HTTPRequest) -> HTTPResponse:
        response = session.request(request.method, request.url, headers=request.headers, data=request.body, timeout=timeout, allow_redirects=False)
        return HTTPResponse(response.status_code, dict(response.headers), response.content)

    return send


def httpx_async_transport(client: httpx.AsyncClient) -> AsyncTransport:
    async def send(request: HTTPRequest) -> HTTPResponse:
        response = await client.request(request.method, request.url, headers=request.headers, content=request.body, follow_redirects=False)
        return HTTPResponse(response.status_code, dict(response.headers), response.content)

    return send


def aiohttp_transport(session: aiohttp.ClientSession) -> AsyncTransport:
    async def send(request: HTTPRequest) -> HTTPResponse:
        async with session.request(request.method, request.url, headers=dict(request.headers), data=request.body, allow_redirects=False) as response:
            return HTTPResponse(response.status, dict(response.headers), await response.read())

    return send
