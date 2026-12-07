"""An in-memory implementation of the Example and Admin services of
example.ridl, and the hooks that guard the methods annotated with @auth."""

import logging
from datetime import UTC, datetime

from example_gen import (
    WEBRPC_SCHEMA_HASH,
    WEBRPC_SCHEMA_VERSION,
    WEBRPC_VERSION,
    GetUserRequest,
    GetUserResponse,
    Intent,
    Kind,
    RequestContext,
    Unauthorized,
    User,
    UserNotFound,
    Version,
    WebrpcError,
)

logger = logging.getLogger(__name__)

# The key a client sends in X-Access-Key to call a method annotated with @auth.
ACCESS_KEY = "example-key"

USERS = {
    1: User(id=1, username="alice", kind=Kind.Admin, intent=Intent.openSession, created_at=datetime(2024, 1, 2, tzinfo=UTC)),
    2: User(id=2, username="bob", kind=Kind.User, intent=Intent.closeSession),
    3: User(id=3, username="carol", kind=Kind.User, intent=Intent.openSession),
}


def authenticate(ctx: RequestContext) -> None:
    """The on_request hook: a method annotated with @auth = X-Access-Key needs
    that header. It runs once the route is known, before the method."""
    header = ctx.annotations.get("auth")
    if header is None:
        return
    if ctx.headers.get(header.lower()) != ACCESS_KEY:
        raise Unauthorized(f"missing or wrong {header}")
    ctx.state["caller"] = "admin"


def log_error(ctx: RequestContext, err: WebrpcError) -> None:
    """The on_error hook: it sees every error response."""
    logger.info("%s.%s: %s %s: %s", ctx.service, ctx.method, err.status, err.name, err.cause or err.message)


def _user(user_id: int) -> User:
    user = USERS.get(user_id)
    if user is None:
        raise UserNotFound(f"no user {user_id}")
    return user


class ExampleService:
    """Implements the Example protocol of example_gen. Each method takes the
    request context first, then the arguments of the schema."""

    def ping(self, ctx: RequestContext) -> None:
        pass

    def status(self, ctx: RequestContext) -> bool:
        return True

    def version(self, ctx: RequestContext) -> Version | None:
        return Version(webrpc_version=WEBRPC_VERSION, schema_version=WEBRPC_SCHEMA_VERSION, schema_hash=WEBRPC_SCHEMA_HASH)

    def get_user(self, ctx: RequestContext, get_user_request: GetUserRequest) -> GetUserResponse | None:
        return self.get_user_v2(ctx, get_user_request)

    def get_user_v2(self, ctx: RequestContext, get_user_request: GetUserRequest) -> GetUserResponse | None:
        user = _user(get_user_request.user_id)
        ctx.response_headers["X-User-Id"] = str(user.id)
        return GetUserResponse(code=200, user=user, profile=f"profile of {user.username}")

    def find_users(self, ctx: RequestContext, q: str, limit: int | None) -> list[User]:
        found = [user for user in USERS.values() if q in user.username]
        return found if limit is None else found[:limit]

    def get_intents(self, ctx: RequestContext) -> list[Intent]:
        return list(Intent)

    def count_intents(self, ctx: RequestContext, user_id: int) -> dict[Intent, int]:
        intent = _user(user_id).intent
        return {intent: 1}


class AdminService:
    """Implements the Admin protocol of example_gen."""

    def auth(self, ctx: RequestContext) -> tuple[str, str]:
        return "jwt-for-" + ctx.state["caller"], ctx.state["caller"]

    def status(self, ctx: RequestContext) -> bool:
        return True
