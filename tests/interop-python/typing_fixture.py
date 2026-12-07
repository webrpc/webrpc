"""Typing fixture for the static checks in test.sh: builds, encodes and decodes
each kind of value of the types-only module generated from wire.ridl, so mypy
and pyright check the generated signatures from the caller's side."""

from datetime import UTC, datetime
from typing import Any, assert_type

from wire_types import (
    AliasHolder,
    Big,
    Blob,
    Bytes,
    Country,
    Data,
    Kind,
    Opt,
    Scalars,
    Team,
    TextAlias,
    Tree,
    User,
    Users,
    WebrpcBadRequest,
    WebrpcError,
)


def build() -> list[dict[str, Any]]:
    scalars = Scalars(
        i8=-8,
        u8=8,
        u64=2**64 - 1,
        f32=1.5,
        f64=0.1,
        at=datetime(2020, 1, 1, tzinfo=UTC),
        big=10**30,
        country=Country.CA,
        kind=Kind.Admin,
        by_country={Country.US: 1},
        by_id={-7: "x"},
        by_code={7: "x"},
        anything={"nested": [1, None]},
    )
    blob: Blob = b"\x00"
    users: Users = [User(id=1)]
    text: TextAlias = "t"
    return [
        scalars.to_dict(),
        Bytes(raw=b"", u8s=b"", octets=b"", blob=blob, blobs=[blob], by_name={"k": b""}).to_dict(),
        Tree(parent=None, children=[], by_name={}).to_dict(),
        Team(users=users, nested=users, kind=Kind.User).to_dict(),
        Opt(need=text).to_dict(),
        Big(n=1).to_dict(),
        AliasHolder(user=None).to_dict(),
        Data(k=Kind.Admin, c=Country.US).to_dict(),
    ]


def decode(wire: dict[str, Any]) -> None:
    scalars = Scalars.from_dict(wire)
    assert_type(scalars, Scalars)
    assert_type(scalars.u64, int)
    assert_type(scalars.f32, float)
    assert_type(scalars.at, datetime)
    assert_type(scalars.big, int)
    assert_type(scalars.country, Country)
    assert_type(scalars.by_country, dict[Country, int])
    assert_type(scalars.by_id, dict[int, str])
    assert_type(scalars.by_code, dict[int, str])
    assert_type(scalars.anything, Any)
    tree = Tree.from_dict(wire)
    assert_type(tree.parent, Tree | None)
    assert_type(tree.children, list[Tree])
    assert_type(Bytes.from_dict(wire).raw, bytes)
    assert_type(Bytes.from_dict(wire).opt, bytes | None)
    assert_type(Opt.from_dict(wire).may, str | None)
    wire_value: str = Kind.Admin.value
    assert wire_value


def fail() -> None:
    try:
        raise WebrpcBadRequest("cause")
    except WebrpcError as err:
        assert_type(err.cause, str | None)
        assert_type(err.code, int)
        assert_type(err.to_dict(), dict[str, Any])
