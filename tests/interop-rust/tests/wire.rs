use std::collections::BTreeMap;
use std::error::Error as StdError;
use std::io;

use chrono::{DateTime, Timelike, Utc};
use serde_json::{Value, json};
use webrpc_interop_rust::wire;

#[rustfmt::skip]
#[path = "../src/bigcode.gen.rs"]
mod bigcode;

fn base_wire_json() -> Value {
    json!({
        "b": true,
        "by": 7,
        "u8": 8,
        "u16": 16,
        "u32": 32,
        "u64": 64,
        "u": 100,
        "i8": -8,
        "i16": -16,
        "i32": -32,
        "i64": -64,
        "i": -100,
        "f32": 1.5,
        "f64": 2.5,
        "s": "hello",
        "big": "12345",
        "ts": "2026-12-05T08:00:00Z",
        "anyVal": {"k": "v"},
        "nullVal": null,
        "kind": "ADMIN",
        "country": "Canada",
        "enumMap": {"ADMIN": 1, "User": 2},
        "rawBytes": "AAEC/w==",
        "nestedBytes": ["AAEC/w==", ""],
        "byteAliasList": "AAEC/w==",
        "bytesAliasList": ["AAEC/w==", "AQ=="],
        "reqList": ["a", "b"],
        "reqMap": {"x": 1},
        "reqStruct": {"id": 1, "name": "item"},
        "textAlias": "aliased",
        "itemsAlias": [{"id": 2, "name": "two"}],
        "itemAlias": {"id": 3, "name": "three"},
        "keywords": {
            "type": "t",
            "self": "s",
            "gen": "g",
            "match": "m",
            "renamed_wire": "r"
        },
        "t": {"v": "tv"},
        "node": {"parent": null, "children": []},
        "mutual": {"b": null}
    })
}

#[test]
fn required_null_collections_and_structs_decode_to_default_while_missing_fails() {
    let mut v = base_wire_json();
    let obj = v.as_object_mut().unwrap();
    obj.insert("reqList".into(), Value::Null);
    obj.insert("reqMap".into(), Value::Null);
    obj.insert("reqStruct".into(), Value::Null);
    obj.insert("enumMap".into(), Value::Null);
    obj.insert("rawBytes".into(), Value::Null);
    obj.insert("nestedBytes".into(), Value::Null);
    obj.insert("byteAliasList".into(), Value::Null);
    obj.insert("bytesAliasList".into(), Value::Null);
    obj.insert("itemsAlias".into(), Value::Null);
    obj.insert("itemAlias".into(), Value::Null);

    let decoded: wire::WireTypes = serde_json::from_value(v).expect("nulls should decode");
    assert!(decoded.req_list.is_empty());
    assert!(decoded.req_map.is_empty());
    assert_eq!(decoded.req_struct, wire::Item::default());
    assert!(decoded.enum_map.is_empty());
    assert!(decoded.raw_bytes.is_empty());
    assert!(decoded.nested_bytes.is_empty());
    assert!(decoded.byte_alias_list.is_empty());
    assert!(decoded.bytes_alias_list.is_empty());
    assert!(decoded.items_alias.is_empty());
    assert_eq!(decoded.item_alias, wire::Item::default());

    for missing_key in ["s", "reqList", "reqMap", "reqStruct", "u64"] {
        let mut missing = base_wire_json();
        missing.as_object_mut().unwrap().remove(missing_key);
        assert!(
            serde_json::from_value::<wire::WireTypes>(missing).is_err(),
            "missing required field {missing_key} must fail"
        );
    }
}

#[test]
fn optional_fields_absent_null_omitted_and_zero_written() {
    let absent: wire::WireTypes = serde_json::from_value(base_wire_json()).unwrap();
    assert_eq!(absent.opt_int, None);
    assert_eq!(absent.opt_string, None);
    assert_eq!(absent.opt_list, None);
    assert_eq!(absent.opt_map, None);
    assert_eq!(absent.opt_struct, None);

    let serialized = serde_json::to_value(&absent).unwrap();
    let obj = serialized.as_object().unwrap();
    for key in ["optInt", "optString", "optList", "optMap", "optStruct"] {
        assert!(!obj.contains_key(key), "None field {key} must be omitted");
    }

    let mut with_nulls = base_wire_json();
    {
        let m = with_nulls.as_object_mut().unwrap();
        m.insert("optInt".into(), Value::Null);
        m.insert("optString".into(), Value::Null);
        m.insert("optList".into(), Value::Null);
        m.insert("optMap".into(), Value::Null);
        m.insert("optStruct".into(), Value::Null);
    }
    let decoded_nulls: wire::WireTypes = serde_json::from_value(with_nulls).unwrap();
    assert_eq!(decoded_nulls.opt_int, None);
    assert_eq!(decoded_nulls.opt_string, None);
    assert_eq!(decoded_nulls.opt_list, None);
    assert_eq!(decoded_nulls.opt_map, None);
    assert_eq!(decoded_nulls.opt_struct, None);

    let mut with_zero = absent;
    with_zero.opt_int = Some(0);
    let out = serde_json::to_value(&with_zero).unwrap();
    assert_eq!(out.get("optInt"), Some(&json!(0)));
}

#[test]
fn bigint_wire_format_normalization_and_validation() {
    let from_i64 = wire::BigInt::from(-42_i64);
    assert_eq!(serde_json::to_string(&from_i64).unwrap(), "\"-42\"");

    let from_u64 = wire::BigInt::from(u64::MAX);
    assert_eq!(
        serde_json::to_string(&from_u64).unwrap(),
        "\"18446744073709551615\""
    );

    let from_i128 = wire::BigInt::from(-170_141_183_460_469_231_731_687_303_715_884_105_728_i128);
    assert_eq!(
        from_i128.as_str(),
        "-170141183460469231731687303715884105728"
    );

    let from_u128 = wire::BigInt::from(340_282_366_920_938_463_463_374_607_431_768_211_455_u128);
    assert_eq!(
        from_u128.as_str(),
        "340282366920938463463374607431768211455"
    );

    // Reads string and bare integer.
    let s: wire::BigInt = serde_json::from_str("\"999999999999999999999999999999\"").unwrap();
    assert_eq!(s.as_str(), "999999999999999999999999999999");

    let bare_pos: wire::BigInt = serde_json::from_str("42").unwrap();
    assert_eq!(bare_pos.as_str(), "42");

    let bare_neg: wire::BigInt = serde_json::from_str("-9223372036854775808").unwrap();
    assert_eq!(bare_neg.as_str(), "-9223372036854775808");

    let bare_u64: wire::BigInt = serde_json::from_str("18446744073709551615").unwrap();
    assert_eq!(bare_u64.as_str(), "18446744073709551615");

    // Canonical normalization.
    for (input, expected) in [("-0", "0"), ("007", "7"), ("+5", "5"), ("-010", "-10")] {
        let parsed: wire::BigInt = serde_json::from_value(json!(input)).unwrap();
        assert_eq!(parsed.as_str(), expected, "input {input:?}");
        assert_eq!(serde_json::to_value(&parsed).unwrap(), json!(expected));
    }

    // Rejected inputs.
    for bad in ["\"1.5\"", "\" 1\"", "\"\"", "\"+\"", "\"-\"", "1.5", "null"] {
        assert!(
            serde_json::from_str::<wire::BigInt>(bad).is_err(),
            "bigint input {bad} must be rejected"
        );
    }
}

#[test]
fn bytes_and_byte_alias_lists() {
    let raw: wire::Base64Bytes = serde_json::from_str("\"AAEC/w==\"").unwrap();
    assert_eq!(&*raw, &[0_u8, 1, 2, 255]);
    assert_eq!(serde_json::to_string(&raw).unwrap(), "\"AAEC/w==\"");

    // Unpadded base64 must be rejected.
    assert!(serde_json::from_str::<wire::Base64Bytes>("\"AAEC/w\"").is_err());

    let decoded: wire::WireTypes = serde_json::from_value(base_wire_json()).unwrap();
    assert_eq!(&*decoded.raw_bytes, &[0, 1, 2, 255]);
    assert_eq!(
        decoded.nested_bytes,
        vec![
            wire::Base64Bytes::from(vec![0, 1, 2, 255]),
            wire::Base64Bytes::from(vec![]),
        ]
    );
    // List of alias of byte -> single base64 string (Base64Bytes).
    assert_eq!(&*decoded.byte_alias_list, &[0, 1, 2, 255]);
    // List of alias of []byte -> array of base64 strings.
    assert_eq!(
        decoded.bytes_alias_list,
        vec![
            wire::Base64Bytes::from(vec![0, 1, 2, 255]),
            wire::Base64Bytes::from(vec![1]),
        ]
    );

    let encoded = serde_json::to_value(&decoded).unwrap();
    assert_eq!(encoded["rawBytes"], json!("AAEC/w=="));
    assert_eq!(encoded["nestedBytes"], json!(["AAEC/w==", ""]));
    assert_eq!(encoded["byteAliasList"], json!("AAEC/w=="));
    assert_eq!(encoded["bytesAliasList"], json!(["AAEC/w==", "AQ=="]));
}

#[test]
fn null_type_reads_null_and_empty_object_and_writes_null() {
    let from_null: wire::Null = serde_json::from_str("null").unwrap();
    let from_obj: wire::Null = serde_json::from_str("{}").unwrap();
    assert_eq!(from_null, wire::Null);
    assert_eq!(from_obj, wire::Null);
    assert_eq!(serde_json::to_string(&wire::Null).unwrap(), "null");
    assert!(serde_json::from_str::<wire::Null>("{\"a\":1}").is_err());
    assert!(serde_json::from_str::<wire::Null>("0").is_err());
}

#[test]
fn numeric_extremes_and_float_roundtrip() {
    let mut v = base_wire_json();
    v["u64"] = json!(u64::MAX);
    v["i64"] = json!(i64::MIN);
    v["f64"] = json!(0.30000000000000004_f64);

    let decoded: wire::WireTypes = serde_json::from_value(v).unwrap();
    assert_eq!(decoded.u64, 18_446_744_073_709_551_615_u64);
    assert_eq!(decoded.i64, -9_223_372_036_854_775_808_i64);
    assert_eq!(decoded.f64.to_bits(), 0.30000000000000004_f64.to_bits());

    let encoded = serde_json::to_string(&decoded).unwrap();
    let roundtripped: wire::WireTypes = serde_json::from_str(&encoded).unwrap();
    assert_eq!(roundtripped.u64, u64::MAX);
    assert_eq!(roundtripped.i64, i64::MIN);
    assert_eq!(
        roundtripped.f64.to_bits(),
        0.30000000000000004_f64.to_bits()
    );
}

#[test]
fn timestamp_preserves_instant_and_nanoseconds() {
    let mut v = base_wire_json();
    v["ts"] = json!("2026-12-05T10:00:00.123456789+02:00");

    let decoded: wire::WireTypes = serde_json::from_value(v).unwrap();
    let expected: DateTime<Utc> = "2026-12-05T08:00:00.123456789Z".parse().unwrap();
    assert_eq!(decoded.ts, expected);
    assert_eq!(decoded.ts.nanosecond(), 123_456_789);
    assert_eq!(
        decoded.ts.timestamp_nanos_opt(),
        expected.timestamp_nanos_opt()
    );

    let encoded = serde_json::to_string(&decoded).unwrap();
    let roundtripped: wire::WireTypes = serde_json::from_str(&encoded).unwrap();
    assert_eq!(roundtripped.ts, expected);
    assert_eq!(roundtripped.ts.nanosecond(), 123_456_789);
}

#[test]
fn enums_as_strings_map_keys_and_rejections() {
    // Int-backed enum with json rename ("ADMIN") and without ("User").
    assert_eq!(
        serde_json::to_string(&wire::Kind::Admin).unwrap(),
        "\"ADMIN\""
    );
    assert_eq!(
        serde_json::to_string(&wire::Kind::User).unwrap(),
        "\"User\""
    );
    assert_eq!(
        serde_json::from_str::<wire::Kind>("\"ADMIN\"").unwrap(),
        wire::Kind::Admin
    );
    assert_eq!(
        serde_json::from_str::<wire::Kind>("\"User\"").unwrap(),
        wire::Kind::User
    );
    // Numeric JSON values must be rejected for int-backed enums.
    assert!(serde_json::from_str::<wire::Kind>("0").is_err());
    assert!(serde_json::from_str::<wire::Kind>("1").is_err());
    assert!(serde_json::from_str::<wire::Kind>("\"Admin\"").is_err());
    assert!(serde_json::from_str::<wire::Kind>("\"UNKNOWN\"").is_err());

    // String-backed enum uses its values.
    assert_eq!(
        serde_json::to_string(&wire::Country::Ca).unwrap(),
        "\"Canada\""
    );
    assert_eq!(
        serde_json::to_string(&wire::Country::Us).unwrap(),
        "\"USA\""
    );
    assert_eq!(
        serde_json::from_str::<wire::Country>("\"Canada\"").unwrap(),
        wire::Country::Ca
    );
    assert_eq!(
        serde_json::from_str::<wire::Country>("\"USA\"").unwrap(),
        wire::Country::Us
    );
    assert!(serde_json::from_str::<wire::Country>("\"CA\"").is_err());
    assert!(serde_json::from_str::<wire::Country>("\"UNKNOWN\"").is_err());

    // Enum as map key.
    let mut map = BTreeMap::new();
    map.insert(wire::Kind::Admin, 10_u32);
    map.insert(wire::Kind::User, 20_u32);
    let encoded = serde_json::to_value(&map).unwrap();
    assert_eq!(encoded, json!({"ADMIN": 10, "User": 20}));
    let decoded: BTreeMap<wire::Kind, u32> = serde_json::from_value(encoded).unwrap();
    assert_eq!(decoded, map);
}

#[test]
fn keyword_fields_and_struct_named_t() {
    let kw = wire::Keywords {
        r#type: "a".into(),
        self_: "b".into(),
        r#gen: "c".into(),
        r#match: "d".into(),
        renamed_field: "e".into(),
    };
    let encoded = serde_json::to_value(&kw).unwrap();
    assert_eq!(
        encoded,
        json!({
            "type": "a",
            "self": "b",
            "gen": "c",
            "match": "d",
            "renamed_wire": "e"
        })
    );
    let decoded: wire::Keywords = serde_json::from_value(encoded).unwrap();
    assert_eq!(decoded, kw);

    let t = wire::T { v: "ok".into() };
    let t_json = serde_json::to_value(&t).unwrap();
    assert_eq!(t_json, json!({"v": "ok"}));
    let t_decoded: wire::T = serde_json::from_value(t_json).unwrap();
    assert_eq!(t_decoded, t);
}

#[test]
fn recursive_and_mutually_recursive_structs() {
    let node = wire::Node::default();
    assert_eq!(node.parent, None);
    assert_eq!(node.next, None);
    assert!(node.children.is_empty());

    // Required recursive edge is written as null; optional next is omitted.
    let node_json = serde_json::to_value(&node).unwrap();
    assert_eq!(node_json, json!({"parent": null, "children": []}));

    let decoded_node: wire::Node =
        serde_json::from_str("{\"parent\":null,\"children\":null}").unwrap();
    assert_eq!(decoded_node, node);

    // Mutually recursive pair (through alias).
    let mutual_a = wire::MutualA::default();
    assert_eq!(mutual_a.b, None);
    assert_eq!(serde_json::to_value(&mutual_a).unwrap(), json!({"b": null}));

    let decoded_mutual: wire::MutualA =
        serde_json::from_str("{\"b\":{\"a\":{\"b\":null}}}").unwrap();
    let expected = wire::MutualA {
        b: Some(Box::new(wire::MutualB {
            a: Some(Box::new(wire::MutualA { b: None })),
        })),
    };
    assert_eq!(decoded_mutual, expected);
    assert_eq!(
        serde_json::to_value(&decoded_mutual).unwrap(),
        json!({"b": {"a": {"b": null}}})
    );
}

#[test]
fn error_envelope_bigcode_unknown_code_and_traits() {
    // Exact JSON without cause.
    let err = wire::WebrpcError::WIRE_NOT_FOUND;
    assert_eq!(
        serde_json::to_value(&err).unwrap(),
        json!({
            "error": "WireNotFound",
            "code": 1000,
            "msg": "wire item not found",
            "status": 404
        })
    );
    assert_eq!(err.to_string(), "WireNotFound 1000: wire item not found");
    assert!(err.source().is_none());

    // Exact JSON with cause and source().
    let io_err = io::Error::other("disk full");
    let with_cause = wire::WebrpcError::WIRE_NOT_FOUND.with_cause(io_err);
    assert_eq!(
        serde_json::to_value(&with_cause).unwrap(),
        json!({
            "error": "WireNotFound",
            "code": 1000,
            "msg": "wire item not found",
            "cause": "disk full",
            "status": 404
        })
    );
    assert_eq!(
        with_cause.to_string(),
        "WireNotFound 1000: wire item not found: disk full"
    );
    assert_eq!(with_cause.source().unwrap().to_string(), "disk full");

    // is() compares by code.
    assert!(with_cause.is(&wire::WebrpcError::WIRE_NOT_FOUND));
    assert!(!with_cause.is(&wire::WebrpcError::WEBRPC_BAD_REQUEST));
    assert_eq!(with_cause.kind(), Some(wire::WebrpcErrorKind::WireNotFound));

    // Decoding {} gives code 0.
    let empty: wire::WebrpcError = serde_json::from_str("{}").unwrap();
    assert_eq!(empty.code, 0);
    assert!(empty.is(&wire::WebrpcError::WEBRPC_ENDPOINT));

    // 64-bit known code from bigcode.gen.rs.
    let big = bigcode::WebrpcError::BIG_CODE;
    assert_eq!(big.code, 4_294_967_296);
    assert_eq!(big.kind(), Some(bigcode::WebrpcErrorKind::BigCode));
    let big_roundtrip: bigcode::WebrpcError =
        serde_json::from_str(&serde_json::to_string(&big).unwrap()).unwrap();
    assert_eq!(big_roundtrip.code, 4_294_967_296);
    assert_eq!(
        big_roundtrip.kind(),
        Some(bigcode::WebrpcErrorKind::BigCode)
    );

    // Unknown 64-bit code is preserved with kind() == None.
    let unknown: wire::WebrpcError = serde_json::from_str(
        "{\"error\":\"FutureError\",\"code\":8589934592,\"msg\":\"future\",\"status\":500}",
    )
    .unwrap();
    assert_eq!(unknown.code, 8_589_934_592);
    assert_eq!(unknown.name, "FutureError");
    assert_eq!(unknown.kind(), None);
}
