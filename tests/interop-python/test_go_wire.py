"""Interoperability test of a generated Python client against the Go wire peer
(tests/interop-rust/go/wire), which serves tests/interop-rust/wire.ridl and
argmeta.json. Every value goes from Python to Go and back, so each type is
encoded by Python and decoded by Go, then encoded by Go and decoded by Python.

Usage: python test_go_wire.py <wire module> <argmeta module> <url>
"""
import importlib.util
import struct
import sys
from datetime import UTC, datetime


def _load(name, path):
    spec = importlib.util.spec_from_file_location(name, path)
    module = importlib.util.module_from_spec(spec)
    sys.modules[name] = module
    spec.loader.exec_module(module)
    return module


wire = _load("go_wire", sys.argv[1])
argmeta = _load("go_argmeta", sys.argv[2])
URL = sys.argv[3]


def populated():
    raw = bytes([0, 1, 2, 255])
    return wire.WireTypes(
        b=True,
        by=7,
        u8=8,
        u16=16,
        u32=32,
        u64=2**64 - 1,
        u=100,
        i8=-8,
        i16=-16,
        i32=-32,
        i64=-(2**63),
        i=-100,
        f32=1.5,
        f64=0.30000000000000004,
        s="hello-wire",
        big=-123456789012345678901234567890,
        ts=datetime(2026, 12, 5, 8, 0, 0, 123456, tzinfo=UTC),
        any_val={"nested": [1, True, "ok"]},
        null_val=None,
        kind=wire.Kind.Admin,
        country=wire.Country.US,
        level=wire.Level.High,
        enum_map={wire.Kind.Admin: 1, wire.Kind.User: 2},
        raw_bytes=raw,
        nested_bytes=[raw, b""],
        byte_alias_list=raw,
        bytes_alias_list=[raw, b"*"],
        req_list=["a", "b"],
        req_map={"k1": 10, "k2": 20},
        req_struct=wire.Item(id=42, name="forty-two"),
        opt_int=0,
        opt_string="present",
        opt_list=["x"],
        opt_map={"m": 7},
        opt_struct=wire.Item(id=9, name="nine"),
        text_alias="aliased",
        items_alias=[wire.Item(id=3, name="three")],
        item_alias=wire.Item(id=4, name="four"),
        keywords=wire.Keywords(type="t", self_="s", gen="g", match="m", renamed_field="r"),
        t=wire.T(v="tv"),
        node=wire.Node(
            parent=wire.Node(parent=None, children=[]),
            next=wire.Node(parent=None, children=[]),
            children=[wire.Node(parent=None, children=[])],
        ),
        mutual=wire.MutualA(b=wire.MutualB(a=wire.MutualA(b=None))),
    )


def main():
    client = wire.WireClient(URL)

    # Go's zero value: null lists, maps, bytes and structs, and "" for enums
    # without a member of value 0, which reads as the first member.
    zero = client.get_zero()
    assert (zero.kind, zero.country, zero.level) == (wire.Kind.Admin, wire.Country.CA, wire.Level.Low), zero
    assert (zero.raw_bytes, zero.nested_bytes, zero.req_list, zero.req_map, zero.enum_map) == (b"", [], [], {}, {}), zero
    assert (zero.req_struct, zero.item_alias, zero.keywords, zero.t, zero.node, zero.mutual) == (None,) * 6, zero
    assert zero.any_val is None and zero.null_val is None, zero
    assert zero.opt_int is None and zero.opt_list is None and zero.opt_struct is None, zero
    assert zero.ts == datetime(1, 1, 1, tzinfo=UTC) and zero.big == 0, zero

    want = populated()
    assert client.echo(want) == want
    assert client.echo(None) is None

    response = client.echo_succinct(wire.EchoRequest(wire=want))
    assert response == wire.EchoResponse(wire=want), response
    nil = populated()
    nil.s = "nil"
    assert client.echo_succinct(wire.EchoRequest(wire=nil)) is None  # Go returns a nil *EchoResponse

    assert client.new(wire.T(v="ok"), None) == (wire.T(v="ok"), None)

    # Go writes the largest float32 as 3.4028235e+38, above it as a float64:
    # it comes back as the largest float32.
    float32_max = struct.unpack("<f", bytes.fromhex("ffff7f7f"))[0]
    for sign in (1, -1):
        value = populated()
        value.f32 = sign * 3.4028235e38
        assert client.echo(value).f32 == sign * float32_max

    try:
        client.fail(1000)
    except wire.WireNotFound as err:
        assert (err.code, err.status, err.cause) == (1000, 404, "wire not found"), err
    else:
        raise AssertionError("expected WireNotFound")
    try:
        client.fail(2**33)
    except wire.WebrpcError as err:
        assert (type(err), err.name, err.code, err.cause) == (wire.WebrpcError, "CustomError", 2**33, f"code {2**33}"), err
    else:
        raise AssertionError("expected CustomError")

    # ArgMeta: json metas rename the arguments and outputs on the wire.
    meta = argmeta.ArgMetaClient(URL)
    assert meta.rename(7, "hi", argmeta.Pair(a="a")) == ("7:hi", 2, argmeta.Pair(a="a"))
    assert meta.rename(8, None, None) == ("8:-", 1, None)
    assert meta.one("Ada") == "Ada!"

    print("PYTHON CLIENT -> GO WIRE SERVER OK")


if __name__ == "__main__":
    main()
