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
        "level": "Low",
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

// Go writes "" for an enum that was never set, when it is string-backed
// (Country) or has no member with the value 0 (Level), and reads "" as the
// value 0 of an int-backed one (Kind). Every enum reads "" as its first
// member, wherever it is; any other unknown string is still an error.
#[test]
fn enums_read_the_empty_string_as_their_first_member() {
    fn de<T: serde::de::DeserializeOwned>(json: &str) -> Result<T, serde_json::Error> {
        serde_json::from_str(json)
    }

    // String-backed, int-backed from 1, int-backed from 0.
    assert_eq!(de::<wire::Country>(r#""""#).unwrap(), wire::Country::Ca);
    assert_eq!(de::<wire::Level>(r#""""#).unwrap(), wire::Level::Low);
    assert_eq!(de::<wire::Kind>(r#""""#).unwrap(), wire::Kind::Admin);
    assert_eq!(wire::Country::default(), wire::Country::Ca);
    assert_eq!(wire::Level::default(), wire::Level::Low);
    assert_eq!(wire::Kind::default(), wire::Kind::Admin);

    // An int-backed enum is its names on the wire, whatever its values.
    assert_eq!(
        serde_json::to_string(&wire::Level::Low).unwrap(),
        r#""Low""#
    );
    assert_eq!(de::<wire::Level>(r#""High""#).unwrap(), wire::Level::High);
    assert!(de::<wire::Level>(r#""1""#).is_err());
    assert!(de::<wire::Level>("1").is_err());

    // Lists, optional values, map values and map keys.
    assert_eq!(
        de::<Vec<wire::Country>>(r#"["", "USA", ""]"#).unwrap(),
        vec![wire::Country::Ca, wire::Country::Us, wire::Country::Ca]
    );
    assert_eq!(
        de::<Option<wire::Level>>(r#""""#).unwrap(),
        Some(wire::Level::Low)
    );
    assert_eq!(de::<Option<wire::Level>>("null").unwrap(), None);
    assert_eq!(
        de::<BTreeMap<String, wire::Kind>>(r#"{"a": ""}"#).unwrap(),
        BTreeMap::from([("a".to_string(), wire::Kind::Admin)])
    );
    assert_eq!(
        de::<BTreeMap<wire::Country, u32>>(r#"{"": 1, "USA": 2}"#).unwrap(),
        BTreeMap::from([(wire::Country::Ca, 1), (wire::Country::Us, 2)])
    );
    assert_eq!(
        de::<BTreeMap<wire::Level, u32>>(r#"{"": 1}"#).unwrap(),
        BTreeMap::from([(wire::Level::Low, 1)])
    );

    // Struct fields, at the top level and inside a succinct request. The
    // round trip turns "" into the first member.
    let mut json = base_wire_json();
    json["kind"] = json!("");
    json["country"] = json!("");
    json["level"] = json!("");
    let wire: wire::WireTypes = serde_json::from_value(json.clone()).unwrap();
    assert_eq!(
        (wire.kind, wire.country, wire.level),
        (wire::Kind::Admin, wire::Country::Ca, wire::Level::Low)
    );
    let back = serde_json::to_value(&wire).unwrap();
    assert_eq!(
        (&back["kind"], &back["country"], &back["level"]),
        (&json!("ADMIN"), &json!("Canada"), &json!("Low"))
    );
    let req: wire::EchoRequest = serde_json::from_value(json!({ "wire": json })).unwrap();
    assert_eq!(req.wire.country, wire::Country::Ca);

    // Only the empty string: other unknown strings, and other JSON types,
    // are errors as before.
    for bad in [
        r#"" ""#,
        r#""canada""#,
        r#""UNKNOWN""#,
        "null",
        "0",
        r#"[""]"#,
        r#"{"":null}"#,
    ] {
        assert!(de::<wire::Country>(bad).is_err(), "Country from {bad}");
        assert!(de::<wire::Level>(bad).is_err(), "Level from {bad}");
        assert!(de::<wire::Kind>(bad).is_err(), "Kind from {bad}");
    }
    let err = de::<wire::Level>(r#""low""#).unwrap_err().to_string();
    assert!(
        err.starts_with("unknown variant `low`, expected `Low` or `High`"),
        "{err}"
    );
}

// A generated type has one way in: its Deserialize impl, which reads Go's
// shape only. There is no other deserialize function on it that a path call
// or a deserialize_with attribute of a downstream crate could reach.
#[test]
fn a_path_call_and_a_deserialize_with_adapter_use_the_checked_deserialize() {
    use serde::{Deserialize, Serialize};

    fn de(json: &str) -> serde_json::Deserializer<serde_json::de::StrRead<'_>> {
        serde_json::Deserializer::from_str(json)
    }

    // Called by path.
    assert_eq!(
        wire::Item::deserialize(&mut de(r#"{"id":1,"name":"x"}"#)).unwrap(),
        wire::Item {
            id: 1,
            name: "x".into()
        }
    );
    let msg = wire::Item::deserialize(&mut de(r#"[1,"x"]"#))
        .unwrap_err()
        .to_string();
    assert!(
        msg.starts_with("invalid type: sequence, expected struct Item"),
        "{msg}"
    );
    assert_eq!(
        wire::Kind::deserialize(&mut de(r#""ADMIN""#)).unwrap(),
        wire::Kind::Admin
    );
    let msg = wire::Kind::deserialize(&mut de(r#"{"ADMIN":null}"#))
        .unwrap_err()
        .to_string();
    assert!(
        msg.starts_with("invalid type: map, expected enum Kind"),
        "{msg}"
    );
    assert!(wire::WebrpcError::deserialize(&mut de(r#"{"code":-4}"#)).is_ok());
    let msg = wire::WebrpcError::deserialize(&mut de(r#"["WebrpcBadRequest",-4]"#))
        .unwrap_err()
        .to_string();
    assert!(
        msg.starts_with("invalid type: sequence, expected struct WebrpcError"),
        "{msg}"
    );
    assert_eq!(
        wire::Item::serialize(&wire::Item::default(), serde_json::value::Serializer).unwrap(),
        json!({"id": 0, "name": ""})
    );
    assert_eq!(
        wire::Kind::serialize(&wire::Kind::User, serde_json::value::Serializer).unwrap(),
        json!("User")
    );

    // Named in the deserialize_with attribute of another type.
    #[derive(Debug, Deserialize)]
    struct Adapter {
        #[serde(deserialize_with = "wire::Item::deserialize")]
        item: wire::Item,
        #[serde(deserialize_with = "wire::Kind::deserialize")]
        kind: wire::Kind,
        #[serde(deserialize_with = "wire::WebrpcError::deserialize")]
        err: wire::WebrpcError,
    }
    let ok: Adapter =
        serde_json::from_str(r#"{"item":{"id":1,"name":"x"},"kind":"User","err":{"code":7}}"#)
            .unwrap();
    assert_eq!((ok.item.id, ok.kind, ok.err.code), (1, wire::Kind::User, 7));
    for (json, want) in [
        (
            r#"{"item":[1,"x"],"kind":"User","err":{}}"#,
            "expected struct Item",
        ),
        (
            r#"{"item":{"id":1,"name":"x"},"kind":{"User":null},"err":{}}"#,
            "expected enum Kind",
        ),
        (
            r#"{"item":{"id":1,"name":"x"},"kind":"User","err":["E",7]}"#,
            "expected struct WebrpcError",
        ),
    ] {
        let msg = serde_json::from_str::<Adapter>(json)
            .unwrap_err()
            .to_string();
        assert!(
            msg.starts_with("invalid type: ") && msg.contains(want),
            "{json}: {msg}"
        );
    }
}

// serde's derive also reads a unit variant from an object with the member as
// its key ({"ADMIN": null}); Go reads an enum from a string only.
#[test]
fn enums_decode_from_strings_only() {
    fn message<T: serde::de::DeserializeOwned + std::fmt::Debug>(json: &str) -> String {
        serde_json::from_str::<T>(json).unwrap_err().to_string()
    }

    for json in [
        r#"{"ADMIN":null}"#,
        r#"{"ADMIN":[]}"#,
        r#"{"ADMIN":{}}"#,
        r#"{"User":null}"#,
        r#"{}"#,
        r#"["ADMIN"]"#,
        "null",
        "true",
        "1.5",
    ] {
        let msg = message::<wire::Kind>(json);
        assert!(
            msg.starts_with("invalid type: ") && msg.contains("expected enum Kind"),
            "{json}: {msg}"
        );
    }
    let msg = message::<wire::Country>(r#"{"Canada":null}"#);
    assert!(
        msg.starts_with("invalid type: map, expected enum Country"),
        "{msg}"
    );
    // An unknown string is still the derive's error, with the known values.
    let msg = message::<wire::Kind>(r#""UNKNOWN""#);
    assert!(
        msg.starts_with("unknown variant `UNKNOWN`, expected `ADMIN` or `User`"),
        "{msg}"
    );

    // Every input form of serde_json: a borrowed string, an owned string (an
    // escape forces one), a reader and a Value.
    assert_eq!(
        serde_json::from_str::<wire::Kind>(r#""ADMIN""#).unwrap(),
        wire::Kind::Admin
    );
    assert_eq!(
        serde_json::from_str::<wire::Kind>(r#""\u0041DMIN""#).unwrap(),
        wire::Kind::Admin
    );
    assert_eq!(
        serde_json::from_reader::<_, wire::Kind>(&br#""User""#[..]).unwrap(),
        wire::Kind::User
    );
    assert_eq!(
        serde_json::from_value::<wire::Kind>(json!("User")).unwrap(),
        wire::Kind::User
    );
    assert!(serde_json::from_value::<wire::Kind>(json!({"ADMIN": null})).is_err());

    // In a list, as a map value and as a map key.
    assert_eq!(
        serde_json::from_str::<Vec<wire::Kind>>(r#"["ADMIN","User"]"#).unwrap(),
        vec![wire::Kind::Admin, wire::Kind::User]
    );
    assert!(serde_json::from_str::<Vec<wire::Kind>>(r#"["ADMIN",{"User":null}]"#).is_err());
    assert_eq!(
        serde_json::from_str::<BTreeMap<String, wire::Country>>(r#"{"a":"USA"}"#).unwrap(),
        BTreeMap::from([("a".to_string(), wire::Country::Us)])
    );
    assert!(
        serde_json::from_str::<BTreeMap<String, wire::Country>>(r#"{"a":{"USA":null}}"#).is_err()
    );
    assert_eq!(
        serde_json::from_str::<BTreeMap<wire::Kind, u32>>(r#"{"ADMIN":1,"User":2}"#).unwrap(),
        BTreeMap::from([(wire::Kind::Admin, 1), (wire::Kind::User, 2)])
    );
    assert_eq!(
        serde_json::from_reader::<_, BTreeMap<wire::Kind, u32>>(&br#"{"User":2}"#[..]).unwrap(),
        BTreeMap::from([(wire::Kind::User, 2)])
    );
    let msg = message::<BTreeMap<wire::Kind, u32>>(r#"{"Admin":1}"#);
    assert!(msg.starts_with("unknown variant `Admin`"), "{msg}");

    // As the field of a struct.
    let mut value = serde_json::to_value(wire::WireTypes::default()).unwrap();
    assert!(serde_json::from_value::<wire::WireTypes>(value.clone()).is_ok());
    value["kind"] = json!({"ADMIN": null});
    let msg = serde_json::from_value::<wire::WireTypes>(value.clone())
        .unwrap_err()
        .to_string();
    assert!(msg.contains("expected enum Kind"), "{msg}");
    value["kind"] = json!("User");
    value["enumMap"] = json!({"User": 3});
    let decoded = serde_json::from_value::<wire::WireTypes>(value).unwrap();
    assert_eq!(decoded.kind, wire::Kind::User);
    assert_eq!(decoded.enum_map, BTreeMap::from([(wire::Kind::User, 3)]));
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

// serde's derived Deserialize would also read a struct from an array of its
// field values in order. Go rejects that, and so do the generated structs.
#[test]
fn structs_and_error_envelopes_decode_from_objects_only() {
    let item = wire::Item {
        id: 42,
        name: "x".into(),
    };
    assert_eq!(
        serde_json::from_str::<wire::Item>(r#"{"id":42,"name":"x"}"#).unwrap(),
        item
    );
    assert_eq!(
        serde_json::to_string(&item).unwrap(),
        r#"{"id":42,"name":"x"}"#
    );
    for (input, want) in [
        (
            r#"[42,"x"]"#,
            "invalid type: sequence, expected struct Item",
        ),
        (r#"[]"#, "invalid type: sequence, expected struct Item"),
        (r#""x""#, "invalid type: string"),
        // The checks of the derived visitor still apply.
        (r#"{"id":1,"id":2,"name":"x"}"#, "duplicate field `id`"),
        (r#"{"id":1}"#, "missing field `name`"),
    ] {
        let err = serde_json::from_str::<wire::Item>(input).unwrap_err();
        assert!(err.to_string().contains(want), "{input}: {err}");
    }
    // The same from a serde_json::Value.
    assert!(serde_json::from_value::<wire::Item>(json!([42, "x"])).is_err());
    assert_eq!(
        serde_json::from_value::<wire::Item>(json!({"id": 42, "name": "x"})).unwrap(),
        item
    );

    // Nested structs: a required field, an optional field, a list element, an
    // alias and a recursive edge.
    for (key, value) in [
        ("reqStruct", json!([1, "item"])),
        ("optStruct", json!([1, "item"])),
        ("itemsAlias", json!([[2, "two"]])),
        ("itemAlias", json!([3, "three"])),
        ("t", json!(["tv"])),
        ("node", json!([null, []])),
        ("mutual", json!([null])),
    ] {
        let mut v = base_wire_json();
        v[key] = value;
        let err = serde_json::from_value::<wire::WireTypes>(v).unwrap_err();
        assert!(
            err.to_string().contains("invalid type: sequence"),
            "{key}: {err}"
        );
    }
    let mut v = base_wire_json();
    v["node"] = json!({"parent": [null, []], "children": []});
    assert!(serde_json::from_value::<wire::WireTypes>(v).is_err());
    assert!(serde_json::from_value::<wire::WireTypes>(base_wire_json()).is_ok());

    // The error envelope.
    let err = serde_json::from_str::<wire::WebrpcError>(r#"["WireNotFound",1000,"m",null,404]"#)
        .unwrap_err();
    assert!(err.to_string().contains("invalid type: sequence"), "{err}");
    let ok: wire::WebrpcError =
        serde_json::from_str(r#"{"error":"WireNotFound","code":1000,"msg":"m","status":404}"#)
            .unwrap();
    assert!(ok.is(&wire::WebrpcError::WIRE_NOT_FOUND));
}

#[test]
fn enum_as_str_display_and_repr() {
    assert_eq!(wire::Kind::User.as_str(), "User");
    assert_eq!(wire::Kind::Admin.as_str(), "ADMIN");
    assert_eq!(wire::Kind::User.to_string(), "User");
    assert_eq!(wire::Kind::Admin.to_string(), "ADMIN");
    assert_eq!(wire::Kind::Admin as u32, 0);
    assert_eq!(wire::Kind::User as u32, 1);

    assert_eq!(wire::Country::Ca.as_str(), "Canada");
    assert_eq!(wire::Country::Us.as_str(), "USA");
    assert_eq!(wire::Country::Ca.to_string(), "Canada");
    assert_eq!(wire::Country::Us.to_string(), "USA");
}

#[test]
fn structs_without_floats_any_or_files_impl_eq_and_hash() {
    let mut items = std::collections::HashSet::new();
    items.insert(wire::Item {
        id: 1,
        name: "a".into(),
    });
    items.insert(wire::Item {
        id: 1,
        name: "a".into(),
    });
    items.insert(wire::Item {
        id: 2,
        name: "b".into(),
    });
    assert_eq!(items.len(), 2);

    let mut nodes = std::collections::HashSet::new();
    nodes.insert(wire::Node {
        parent: Some(Box::new(wire::Node::default())),
        children: vec![wire::Node::default()],
        ..wire::Node::default()
    });
    assert_eq!(nodes.len(), 1);
}

#[test]
fn bigint_and_base64_conversions() {
    let err: wire::ParseBigIntError = "not-a-bigint".parse::<wire::BigInt>().unwrap_err();
    assert_eq!(err, wire::ParseBigIntError);
    assert_eq!(err.to_string(), "invalid BigInt");
    let _: &dyn std::error::Error = &err;
    let rpc_err: wire::WebrpcError = err.into();
    assert!(rpc_err.is(&wire::WebrpcError::WEBRPC_BAD_REQUEST));
    assert_eq!(rpc_err.cause.as_deref(), Some("invalid BigInt"));

    let neg = wire::BigInt::from(-42_i64);
    assert_eq!(<wire::BigInt as AsRef<str>>::as_ref(&neg), "-42");
    assert_eq!(i64::try_from(&neg).unwrap(), -42);
    assert_eq!(i128::try_from(&neg).unwrap(), -42);
    assert!(u64::try_from(&neg).is_err());
    assert!(u128::try_from(&neg).is_err());
    let s: String = neg.into();
    assert_eq!(s, "-42");

    let big_u128 = wire::BigInt::from(u128::MAX);
    assert_eq!(u128::try_from(&big_u128).unwrap(), u128::MAX);
    assert!(i64::try_from(&big_u128).is_err());
    assert!(u64::try_from(&big_u128).is_err());
    assert!(i128::try_from(&big_u128).is_err());

    let mut b = wire::Base64Bytes::from(&b"hi"[..]);
    assert_eq!(<wire::Base64Bytes as AsRef<[u8]>>::as_ref(&b), b"hi");
    b.push(b'!');
    assert_eq!(&*b, b"hi!");
    let v: Vec<u8> = b.into();
    assert_eq!(v, b"hi!");
}
