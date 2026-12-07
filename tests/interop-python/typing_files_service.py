"""Typing fixture for the static checks in test.sh: implements the ServerFiles
and AsyncServerFiles protocols, and calls the file methods of the clients,
against the module generated from ../interop-rust/server-files.ridl with
-client and -server."""

from typing import assert_type

from server_files_full import (
    AsyncServerFiles,
    AsyncServerFilesClient,
    Doc,
    Info,
    Renamed,
    RenamedInfo,
    RequestContext,
    ServerFiles,
    ServerFilesClient,
    ServerFilesServer,
    Stored,
    WebrpcFile,
    asgi_app,
    wsgi_app,
)


def info(file: WebrpcFile) -> Info:
    return Info(name=file.name, content_type=file.content_type, content=file.data.decode("latin-1"))


class SyncService:
    def only(self, ctx: RequestContext, data: WebrpcFile) -> Info:
        return info(data)

    def read(self, ctx: RequestContext, mode: str, data: WebrpcFile) -> tuple[int, str | None]:
        return len(data.data), None

    def maybe(self, ctx: RequestContext, note: str, data: WebrpcFile | None) -> Info | None:
        return None if data is None else info(data)

    def two(self, ctx: RequestContext, a: WebrpcFile, b: WebrpcFile) -> tuple[Info, Info]:
        return info(a), info(b)

    def many(self, ctx: RequestContext, files: list[WebrpcFile]) -> list[Info]:
        return [info(f) for f in files]

    def store(self, ctx: RequestContext, doc: Doc) -> Stored:
        return Stored(title=doc.title, main=info(doc.main), extra=None, attachments=[info(f) for f in doc.attachments], more=None)

    def optional(self, ctx: RequestContext, doc: Doc | None) -> tuple[str, Info]:
        assert doc is not None
        return doc.title, info(doc.main)

    def rename(self, ctx: RequestContext, renamed: Renamed) -> RenamedInfo:
        return RenamedInfo(title=renamed.title, main=info(renamed.main), docs=None, parts=[])

    def rename_arg(self, ctx: RequestContext, doc: Renamed | None) -> RenamedInfo | None:
        # A struct argument may be null; with file fields, it never is: its files bind as those of an empty one.
        return None if doc is None else self.rename(ctx, doc)

    def get(self, ctx: RequestContext, name: str | None, content_type: str | None, size: int | None, fail: bool) -> WebrpcFile:
        return WebrpcFile(b"x" * (size or 0), name, content_type)

    def get_maybe(self, ctx: RequestContext, present: bool) -> WebrpcFile | None:
        return WebrpcFile(b"") if present else None

    def echo_maybe(self, ctx: RequestContext, keep: bool, data: WebrpcFile) -> WebrpcFile | None:
        return data if keep else None


class AsyncService:
    def __init__(self) -> None:
        self._sync = SyncService()

    async def only(self, ctx: RequestContext, data: WebrpcFile) -> Info:
        return info(data)

    async def read(self, ctx: RequestContext, mode: str, data: WebrpcFile) -> tuple[int, str | None]:
        return len(data.data), None

    async def maybe(self, ctx: RequestContext, note: str, data: WebrpcFile | None) -> Info | None:
        return None

    async def two(self, ctx: RequestContext, a: WebrpcFile, b: WebrpcFile) -> tuple[Info, Info]:
        return info(a), info(b)

    async def many(self, ctx: RequestContext, files: list[WebrpcFile]) -> list[Info]:
        return []

    async def store(self, ctx: RequestContext, doc: Doc) -> Stored:
        return self._sync.store(ctx, doc)

    async def optional(self, ctx: RequestContext, doc: Doc | None) -> tuple[str, Info]:
        return self._sync.optional(ctx, doc)

    async def rename(self, ctx: RequestContext, renamed: Renamed) -> RenamedInfo:
        return self._sync.rename(ctx, renamed)

    async def rename_arg(self, ctx: RequestContext, doc: Renamed | None) -> RenamedInfo | None:
        return self._sync.rename_arg(ctx, doc)

    async def get(self, ctx: RequestContext, name: str | None, content_type: str | None, size: int | None, fail: bool) -> WebrpcFile:
        return WebrpcFile(b"")

    async def get_maybe(self, ctx: RequestContext, present: bool) -> WebrpcFile | None:
        return None

    async def echo_maybe(self, ctx: RequestContext, keep: bool, data: WebrpcFile) -> WebrpcFile | None:
        return data


sync_service: ServerFiles = SyncService()
async_service: AsyncServerFiles = AsyncService()
wsgi = wsgi_app(ServerFilesServer(sync_service, max_body_size=1 << 20))
asgi = asgi_app(ServerFilesServer(async_service))


def call(client: ServerFilesClient) -> bytes:
    file = WebrpcFile(b"data", name="a.txt", content_type="text/plain")
    assert_type(client.only(file), Info | None)
    assert_type(client.maybe("n", None), Info | None)
    assert_type(client.many([file, file]), list[Info])
    assert_type(client.store(Doc(title="t", main=file, extra=None, attachments=[], more=None)), Stored | None)
    # A download returns a file, even when the method's output is optional.
    assert_type(client.get_maybe(True), WebrpcFile)
    assert_type(client.max_body_size, int)
    return client.get(None, None, 3, False).data


async def call_async(client: AsyncServerFilesClient) -> str | None:
    downloaded = await client.echo_maybe(True, WebrpcFile(b""))
    assert_type(downloaded, WebrpcFile)
    return downloaded.name


client = ServerFilesClient("http://localhost", max_body_size=64 << 20)
async_client = AsyncServerFilesClient("http://localhost", max_body_size=64 << 20)
