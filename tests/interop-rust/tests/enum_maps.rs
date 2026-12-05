//! Maps keyed by an enum (enum-maps.ridl, enum-map-shapes.json). Every enum
//! reads "" as its first member, because Go writes "" for an enum that was
//! never set. Go keeps "" and the first member's name as two keys of a map;
//! in Rust they are one member, so a map with both is refused, in either
//! order and wherever the map is. An empty key on its own is the first member.

#[rustfmt::skip]
#[path = "../src/enum_maps.gen.rs"]
mod api;
// Whole JSON values that hold such a map: only a JSON schema can declare them.
#[rustfmt::skip]
#[path = "../src/enum_map_shapes.gen.rs"]
mod shapes;

use std::collections::BTreeMap;

use api::{Color, EnumMaps, EnumMapsClient, EnumMapsServer, Kind, Level, Maps};
use bytes::Bytes;
use http::{Request, Response, StatusCode};
use http_body_util::{BodyExt, Full};
use serde_json::{Value, json};

const DUPLICATE: &str = "duplicate map key after normalization: \"\" is the first member of the enum, which is another key of the map";

/// The first member's wire name of each enum, and a key order: "" first or last.
const COLLISIONS: [&str; 6] = [
    r#"{"":1,"Red":2}"#,
    r#"{"Red":1,"":2}"#,
    r#"{"":1,"Low":2}"#,
    r#"{"Low":1,"":2}"#,
    r#"{"":1,"Plain":2}"#,
    r#"{"Plain":1,"":2}"#,
];

fn maps_json() -> Value {
    json!({"byColor": {}, "byLevel": {}, "nested": [], "aliased": {}, "inner": {}, "plain": {}})
}

/// A Maps object with one field replaced. The value goes in as raw text: a
/// serde_json::Value would sort its keys and drop a key written twice.
fn maps_with(field: &str, value: &str) -> String {
    let mut json = maps_json();
    json[field] = json!("@value@");
    let json = json.to_string();
    assert!(json.contains("\"@value@\""));
    json.replace("\"@value@\"", value)
}

#[test]
fn a_map_with_the_empty_key_and_the_first_member_is_refused() {
    // String-backed (Color), int-backed from 1 (Level) and int-backed from 0
    // (Kind), with "" first and last, in every place of a struct.
    for (field, value) in [
        ("byColor", r#"{"":1,"Red":2}"#),
        ("byColor", r#"{"Red":1,"":2}"#),
        ("byColor", r#"{"Blue":0,"Red":1,"":2}"#),
        ("byLevel", r#"{"":1,"Low":2}"#),
        ("byLevel", r#"{"Low":1,"":2}"#),
        // An optional field.
        ("optByKind", r#"{"":"a","Plain":"b"}"#),
        ("optByKind", r#"{"Plain":"a","":"b"}"#),
        // An alias of a map.
        ("aliased", r#"{"":1,"Low":2}"#),
        ("aliased", r#"{"Low":1,"High":3,"":2}"#),
        // A map inside a list and a map keyed by a string.
        ("nested", r#"[{"a":{}},{"b":{"":1,"Red":2}}]"#),
        ("nested", r#"[{"a":{"Red":1,"":2}}]"#),
        // A map keyed by an enum inside another: the inner keys, the outer keys.
        ("inner", r#"{"Blue":{"":1,"Low":2}}"#),
        ("inner", r#"{"Blue":{"Low":1,"":2}}"#),
        ("inner", r#"{"":{},"Red":{}}"#),
        ("inner", r#"{"Red":{},"":{}}"#),
    ] {
        let json = maps_with(field, value);
        let err = serde_json::from_str::<Maps>(&json).unwrap_err().to_string();
        assert!(err.starts_with(DUPLICATE), "{json}: {err}");
    }
}

#[test]
fn an_empty_key_alone_and_a_repeated_key_are_accepted() {
    // "" alone is the first member.
    let json = json!({
        "byColor": {"": 1, "Blue": 2},
        "byLevel": {"": 3},
        "optByKind": {"": "a", "Fancy": "b"},
        "nested": [{"a": {"": 4}}, {"b": {"Blue": 5}, "": {"": 6}}],
        "aliased": {"High": 7, "": 8},
        "inner": {"": {"": 9}, "Blue": {"": 10, "High": 11}},
        "plain": {"": 12, "a": 13},
    });
    let maps: Maps = serde_json::from_value(json).unwrap();
    assert_eq!(
        maps.by_color,
        BTreeMap::from([(Color::Red, 1), (Color::Blue, 2)])
    );
    assert_eq!(maps.by_level, BTreeMap::from([(Level::Low, 3)]));
    assert_eq!(
        maps.opt_by_kind,
        Some(BTreeMap::from([
            (Kind::Plain, "a".to_string()),
            (Kind::Fancy, "b".to_string())
        ]))
    );
    assert_eq!(
        maps.nested,
        vec![
            BTreeMap::from([("a".to_string(), BTreeMap::from([(Color::Red, 4)]))]),
            BTreeMap::from([
                ("".to_string(), BTreeMap::from([(Color::Red, 6)])),
                ("b".to_string(), BTreeMap::from([(Color::Blue, 5)])),
            ]),
        ]
    );
    assert_eq!(
        maps.aliased,
        BTreeMap::from([(Level::Low, 8), (Level::High, 7)])
    );
    assert_eq!(
        maps.inner,
        BTreeMap::from([
            (Color::Red, BTreeMap::from([(Level::Low, 9)])),
            (
                Color::Blue,
                BTreeMap::from([(Level::Low, 10), (Level::High, 11)])
            ),
        ])
    );
    // The check is in the generated field and call decoders. A bare map, or an
    // alias of one, that a caller decodes with serde is serde's own map: the
    // later key wins.
    assert_eq!(
        serde_json::from_str::<api::LevelCounts>(r#"{"":11,"Low":22}"#).unwrap(),
        BTreeMap::from([(Level::Low, 22)])
    );
    // A map keyed by a string keeps "" as a key of its own.
    assert_eq!(
        maps.plain,
        BTreeMap::from([("".to_string(), 12), ("a".to_string(), 13)])
    );
    // Rust writes the first member's name.
    assert_eq!(
        serde_json::to_value(&maps).unwrap()["byLevel"],
        json!({"Low": 3})
    );

    // The same key written twice keeps its last value, as in a map keyed by a
    // string and as in Go.
    for (json, want) in [
        (r#"{"Red":1,"Red":2}"#, 2),
        (r#"{"":1,"":2}"#, 2),
        (r#"{"":1,"Blue":5,"":3}"#, 3),
    ] {
        let maps: Maps = serde_json::from_str(&maps_with("byColor", json)).unwrap();
        assert_eq!(maps.by_color[&Color::Red], want, "{json}");
    }
    let maps: Maps = serde_json::from_str(&maps_with("plain", r#"{"a":1,"a":2}"#)).unwrap();
    assert_eq!(maps.plain, BTreeMap::from([("a".to_string(), 2)]));

    // null is the default of a required map and None of an optional one; a
    // missing required map, another unknown key and another JSON type are
    // errors as before.
    let mut json = maps_json();
    for field in [
        "byColor",
        "byLevel",
        "nested",
        "aliased",
        "inner",
        "optByKind",
    ] {
        json[field] = Value::Null;
    }
    assert_eq!(
        serde_json::from_value::<Maps>(json).unwrap(),
        Maps::default()
    );
    let mut json = maps_json();
    json.as_object_mut().unwrap().remove("byColor");
    let err = serde_json::from_value::<Maps>(json)
        .unwrap_err()
        .to_string();
    assert!(err.starts_with("missing field `byColor`"), "{err}");
    for (field, value, want) in [
        ("byColor", r#"{"red":1}"#, "unknown variant `red`"),
        ("byLevel", r#"{" ":1}"#, "unknown variant ` `"),
        (
            "byColor",
            r#"[["Red",1]]"#,
            "invalid type: sequence, expected a map",
        ),
        (
            "nested",
            r#"{"a":{}}"#,
            "invalid type: map, expected a sequence",
        ),
        ("nested", r#"[{"a":{"":"x"}}]"#, "invalid type: string"),
        (
            "optByKind",
            r#"[]"#,
            "invalid type: sequence, expected a map",
        ),
    ] {
        let json = maps_with(field, value);
        let err = serde_json::from_str::<Maps>(&json).unwrap_err().to_string();
        assert!(err.starts_with(want), "{json}: {err}");
    }
}

struct Api;

type ByKind = Vec<BTreeMap<String, BTreeMap<Kind, u32>>>;

impl EnumMaps for Api {
    async fn fields(
        &self,
        _ctx: &api::RequestContext,
        by_color: BTreeMap<Color, u32>,
        by_level: Option<BTreeMap<Level, u32>>,
        nested: ByKind,
    ) -> Result<(BTreeMap<Color, u32>, Option<BTreeMap<Level, u32>>, ByKind), api::WebrpcError>
    {
        Ok((by_color, by_level, nested))
    }

    async fn succinct(
        &self,
        _ctx: &api::RequestContext,
        req: Maps,
    ) -> Result<Maps, api::WebrpcError> {
        Ok(req)
    }

    async fn put(
        &self,
        _ctx: &api::RequestContext,
        _id: u64,
        by_color: BTreeMap<Color, u32>,
        by_level: Option<BTreeMap<Level, u32>>,
    ) -> Result<(BTreeMap<Color, u32>, Option<BTreeMap<Level, u32>>), api::WebrpcError> {
        Ok((by_color, by_level))
    }

    async fn items(
        &self,
        _ctx: &api::RequestContext,
        _n: u32,
        _stream: api::EnumMapsItemsStream,
    ) -> Result<(), api::WebrpcError> {
        Ok(())
    }

    async fn succinct_items(
        &self,
        _ctx: &api::RequestContext,
        _req: Maps,
        _stream: api::EnumMapsSuccinctItemsStream,
    ) -> Result<(), api::WebrpcError> {
        Ok(())
    }
}

async fn call(method: &str, path: &str, body: &str) -> (StatusCode, Value) {
    let request = Request::builder()
        .method(method)
        .uri(path)
        .header("content-type", "application/json")
        .body(Full::new(Bytes::from(body.to_owned())))
        .unwrap();
    let response = EnumMapsServer::new(Api).handle(request).await;
    let status = response.status();
    let bytes = response.into_body().collect().await.unwrap().to_bytes();
    (status, serde_json::from_slice(&bytes).unwrap())
}

fn assert_duplicate(context: &str, status: StatusCode, body: &Value) {
    assert_eq!(status, StatusCode::BAD_REQUEST, "{context}: {body}");
    assert_eq!(body["error"], "WebrpcBadRequest", "{context}");
    let cause = body["cause"].as_str().unwrap();
    assert!(
        cause.starts_with(&format!("failed to unmarshal request data: {DUPLICATE}")),
        "{context}: {cause}"
    );
}

#[tokio::test]
async fn server_refuses_the_collision_in_arguments_a_succinct_body_and_a_rest_body() {
    for order in COLLISIONS {
        let (color, level, kind) = (
            order.contains("Red"),
            order.contains("Low"),
            order.contains("Plain"),
        );
        let one = |hit: bool| if hit { order } else { "{}" };

        // Arguments: a required map, an optional map, a map inside a list and a map.
        let body = format!(
            r#"{{"byColor":{},"byLevel":{},"nested":[{{"a":{}}}]}}"#,
            one(color),
            one(level),
            one(kind)
        );
        let (status, response) = call("POST", "/rpc/EnumMaps/Fields", &body).await;
        assert_duplicate(&body, status, &response);

        // A succinct body.
        let field = if color {
            "byColor"
        } else if level {
            "byLevel"
        } else {
            "optByKind"
        };
        let body = maps_with(
            field,
            &order.replace(":1", ":\"1\"").replace(":2", ":\"2\""),
        );
        let body = if kind {
            body
        } else {
            body.replace("\"1\"", "1").replace("\"2\"", "2")
        };
        let (status, response) = call("POST", "/rpc/EnumMaps/Succinct", &body).await;
        assert_duplicate(&body, status, &response);

        // The body of a REST route.
        if !kind {
            let body = format!(r#"{{"byColor":{},"byLevel":{}}}"#, one(color), one(level));
            let (status, response) = call("PUT", "/rpc/maps/7", &body).await;
            assert_duplicate(&body, status, &response);
        }
    }

    // An empty key alone is the first member, everywhere.
    let (status, response) = call(
        "POST",
        "/rpc/EnumMaps/Fields",
        r#"{"byColor":{"":1},"byLevel":{"":2,"High":3},"nested":[{"a":{"":4}}]}"#,
    )
    .await;
    assert_eq!(status, StatusCode::OK, "{response}");
    assert_eq!(
        response,
        json!({"byColor": {"Red": 1}, "byLevel": {"Low": 2, "High": 3}, "nested": [{"a": {"Plain": 4}}]})
    );
    let (status, response) = call(
        "POST",
        "/rpc/EnumMaps/Succinct",
        &maps_with("byLevel", r#"{"":1}"#),
    )
    .await;
    assert_eq!(status, StatusCode::OK, "{response}");
    assert_eq!(response["byLevel"], json!({"Low": 1}));
    let (status, response) =
        call("PUT", "/rpc/maps/7", r#"{"byColor":{"":1},"byLevel":null}"#).await;
    assert_eq!(status, StatusCode::OK, "{response}");
    assert_eq!(response, json!({"byColor": {"Red": 1}}));
    // null is still the default of a required map argument.
    let (status, response) = call(
        "POST",
        "/rpc/EnumMaps/Fields",
        r#"{"byColor":null,"nested":null}"#,
    )
    .await;
    assert_eq!(status, StatusCode::OK, "{response}");
    assert_eq!(response, json!({"byColor": {}, "nested": []}));
}

/// Answers every request with one 200 response.
struct Canned(String);

impl api::Transport for Canned {
    type ResponseBody = Full<Bytes>;

    async fn send(
        &self,
        _request: Request<api::RequestBody>,
    ) -> Result<Response<Self::ResponseBody>, api::BoxError> {
        Ok(Response::new(Full::new(Bytes::from(self.0.clone()))))
    }
}

fn client(body: impl Into<String>) -> EnumMapsClient<Canned> {
    EnumMapsClient::new("http://enum-maps.test", Canned(body.into()))
}

fn assert_bad_response(context: &str, err: &api::WebrpcError) {
    assert_eq!(
        err.code,
        api::WebrpcError::WEBRPC_BAD_RESPONSE.code,
        "{context}: {err:?}"
    );
    assert!(
        format!("{err:?}").contains("duplicate map key after normalization"),
        "{context}: {err:?}"
    );
}

#[tokio::test]
async fn client_refuses_the_collision_in_return_values_and_stream_items() {
    for order in COLLISIONS {
        let (color, level, kind) = (
            order.contains("Red"),
            order.contains("Low"),
            order.contains("Plain"),
        );
        let one = |hit: bool| if hit { order } else { "{}" };

        // Return values, of an RPC call and of a REST call.
        let body = format!(
            r#"{{"byColor":{},"byLevel":{},"nested":[{{"a":{}}}]}}"#,
            one(color),
            one(level),
            one(kind)
        );
        let err = client(body.as_str())
            .fields(BTreeMap::new(), None, Vec::new())
            .await
            .unwrap_err();
        assert_bad_response(&body, &err);
        if !kind {
            let err = client(body.as_str())
                .put(7, BTreeMap::new(), None)
                .await
                .unwrap_err();
            assert_bad_response(&body, &err);
        }

        // A succinct return value.
        let field = if color {
            "byColor"
        } else if level {
            "byLevel"
        } else {
            "optByKind"
        };
        let succinct = maps_with(
            field,
            &order.replace(":1", ":\"1\"").replace(":2", ":\"2\""),
        );
        let succinct = if kind {
            succinct
        } else {
            succinct.replace("\"1\"", "1").replace("\"2\"", "2")
        };
        let err = client(succinct.as_str())
            .succinct(Maps::default())
            .await
            .unwrap_err();
        assert_bad_response(&succinct, &err);

        // Stream items: the item before the bad one arrives, then the stream ends.
        if !kind {
            let item = format!(r#"{{"byColor":{},"byLevel":{}}}"#, one(color), one(level));
            let lines = format!("\n{{\"byColor\":{{\"\":1}}}}\n{item}\n{{\"byColor\":{{}}}}\n");
            let mut reader = client(lines).items(3).await.unwrap();
            let (by_color, by_level) = reader.next().await.unwrap().unwrap();
            assert_eq!(by_color, BTreeMap::from([(Color::Red, 1)]));
            assert_eq!(by_level, None);
            assert_bad_response(&item, &reader.next().await.unwrap().unwrap_err());
            assert!(reader.next().await.is_none());
        }
        let lines = format!("{}\n{succinct}\n", maps_with("byLevel", r#"{"":1}"#));
        let mut reader = client(lines).succinct_items(Maps::default()).await.unwrap();
        let first = reader.next().await.unwrap().unwrap();
        assert_eq!(first.by_level, BTreeMap::from([(Level::Low, 1)]));
        assert_bad_response(&succinct, &reader.next().await.unwrap().unwrap_err());
        assert!(reader.next().await.is_none());
    }

    // An empty key alone is the first member.
    let (by_color, by_level, nested) =
        client(r#"{"byColor":{"":1},"byLevel":{"":2},"nested":[{"a":{"":3}}]}"#)
            .fields(BTreeMap::new(), None, Vec::new())
            .await
            .unwrap();
    assert_eq!(by_color, BTreeMap::from([(Color::Red, 1)]));
    assert_eq!(by_level, Some(BTreeMap::from([(Level::Low, 2)])));
    assert_eq!(
        nested,
        vec![BTreeMap::from([(
            "a".to_string(),
            BTreeMap::from([(Kind::Plain, 3)])
        )])]
    );
    let (by_color, by_level) = client(r#"{"byColor":{"":1,"Blue":2}}"#)
        .put(7, BTreeMap::new(), None)
        .await
        .unwrap();
    assert_eq!(
        by_color,
        BTreeMap::from([(Color::Red, 1), (Color::Blue, 2)])
    );
    assert_eq!(by_level, None);
}

// A whole JSON value that is a list of such maps: the request and the return
// value of a succinct method and the item of a succinct stream.
struct ShapesApi;

impl shapes::EnumMapShapes for ShapesApi {
    async fn lists(
        &self,
        _ctx: &shapes::RequestContext,
        req: Vec<BTreeMap<shapes::Color, u32>>,
    ) -> Result<Vec<BTreeMap<shapes::Level, u32>>, shapes::WebrpcError> {
        Ok(vec![BTreeMap::from([(
            shapes::Level::High,
            req.len() as u32,
        )])])
    }

    async fn list_items(
        &self,
        _ctx: &shapes::RequestContext,
        _stream: shapes::EnumMapShapesListItemsStream,
    ) -> Result<(), shapes::WebrpcError> {
        Ok(())
    }
}

struct ShapesCanned(&'static str);

impl shapes::Transport for ShapesCanned {
    type ResponseBody = Full<Bytes>;

    async fn send(
        &self,
        _request: Request<shapes::RequestBody>,
    ) -> Result<Response<Self::ResponseBody>, shapes::BoxError> {
        Ok(Response::new(Full::new(Bytes::from_static(
            self.0.as_bytes(),
        ))))
    }
}

#[tokio::test]
async fn whole_values_that_hold_such_a_map() {
    async fn lists(body: &'static str) -> (StatusCode, Value) {
        let request = Request::builder()
            .method("POST")
            .uri("/rpc/EnumMapShapes/Lists")
            .header("content-type", "application/json")
            .body(Full::new(Bytes::from_static(body.as_bytes())))
            .unwrap();
        let response = shapes::EnumMapShapesServer::new(ShapesApi)
            .handle(request)
            .await;
        let status = response.status();
        let bytes = response.into_body().collect().await.unwrap().to_bytes();
        (status, serde_json::from_slice(&bytes).unwrap())
    }

    for body in [r#"[{"Blue":1},{"":1,"Red":2}]"#, r#"[{"Red":1,"":2}]"#] {
        let (status, response) = lists(body).await;
        assert_duplicate(body, status, &response);
    }
    for (body, len) in [(r#"[{"":1},{"":2,"Blue":3}]"#, 2), ("null", 0), ("[]", 0)] {
        let (status, response) = lists(body).await;
        assert_eq!(status, StatusCode::OK, "{body}: {response}");
        assert_eq!(response, json!([{"High": len}]), "{body}");
    }
    let (status, _) = lists(r#"{"Red":1}"#).await;
    assert_eq!(status, StatusCode::BAD_REQUEST);

    let client =
        |body| shapes::EnumMapShapesClient::new("http://enum-maps.test", ShapesCanned(body));
    for body in [r#"[{"":1,"Low":2}]"#, r#"[{"High":1},{"Low":1,"":2}]"#] {
        let err = client(body).lists(Vec::new()).await.unwrap_err();
        assert_eq!(
            err.code,
            shapes::WebrpcError::WEBRPC_BAD_RESPONSE.code,
            "{body}"
        );
        assert!(
            format!("{err:?}").contains("duplicate map key after normalization"),
            "{body}: {err:?}"
        );
    }
    assert_eq!(
        client(r#"[{"":1},{"High":2}]"#)
            .lists(Vec::new())
            .await
            .unwrap(),
        vec![
            BTreeMap::from([(shapes::Level::Low, 1)]),
            BTreeMap::from([(shapes::Level::High, 2)])
        ]
    );
    assert_eq!(client("null").lists(Vec::new()).await.unwrap(), Vec::new());

    for bad in [r#"[{"":1,"Red":2}]"#, r#"[{"Red":1,"":2}]"#] {
        let lines: &'static str =
            Box::leak(format!("[{{\"\":1}}]\nnull\n{bad}\n[]\n").into_boxed_str());
        let mut reader = client(lines).list_items().await.unwrap();
        assert_eq!(
            reader.next().await.unwrap().unwrap(),
            vec![BTreeMap::from([(shapes::Color::Red, 1)])]
        );
        assert_eq!(reader.next().await.unwrap().unwrap(), Vec::new());
        let err = reader.next().await.unwrap().unwrap_err();
        assert_eq!(
            err.code,
            shapes::WebrpcError::WEBRPC_BAD_RESPONSE.code,
            "{bad}"
        );
        assert!(
            format!("{err:?}").contains("duplicate map key after normalization"),
            "{bad}: {err:?}"
        );
        assert!(reader.next().await.is_none());
    }
}
