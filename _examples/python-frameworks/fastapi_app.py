"""FastAPI with the Greeter service mounted at /api, next to the app's own
routes. FastAPI passes the mount point to asgi_app as root_path.

Run: uvicorn fastapi_app:app
Call: AsyncGreeterClient("http://127.0.0.1:8000/api")
"""

from fastapi import FastAPI

from example_gen import GreeterServer, asgi_app
from service import AsyncGreeter

app = FastAPI()
app.mount("/api", asgi_app(GreeterServer(AsyncGreeter())))


@app.get("/health")
def health() -> dict[str, str]:
    return {"status": "ok"}
