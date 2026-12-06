//! Tests of the generated REST server (plan section 3.9) with server-rest.ridl:
//! every route shape through the generated client in process, and the
//! binding, body, status and dispatch rules with raw requests to `handle`.

#[rustfmt::skip]
#[path = "../src/server_rest.gen.rs"]
mod api;

#[rustfmt::skip]
#[path = "../src/server_rest_client.gen.rs"]
mod client;

use std::collections::BTreeMap;
use std::pin::Pin;
use std::sync::Arc;
use std::sync::atomic::{AtomicUsize, Ordering};
use std::task::{Context, Poll};

use api::{
    Empty, Hidden, HiddenOnly, Kind, Node, Region, RequestContext, ResponseBody, Scalars,
    ServerOptions, ServerRest, ServerRestServer, Shapes, WebrpcError,
};
use bytes::Bytes;
use chrono::{DateTime, TimeZone, Utc};
use http::{HeaderMap, Method, Request, StatusCode};
use http_body::{Body, Frame, SizeHint};
use http_body_util::{BodyExt, Full};
use serde_json::{Value, json};

struct Service;

type Time = DateTime<Utc>;

impl ServerRest for Service {
    async fn root(&self, _ctx: &RequestContext) -> Result<bool, WebrpcError> {
        Ok(true)
    }

    async fn get_scalars(
        &self,
        _ctx: &RequestContext,
        req: Scalars,
    ) -> Result<Scalars, WebrpcError> {
        Ok(req)
    }

    async fn get_path(
        &self,
        _ctx: &RequestContext,
        i8: i8,
        u64: u64,
        f32: f32,
        flag: bool,
        kind: Kind,
        region: Region,
        at: Time,
    ) -> Result<(i8, u64, f32, bool, Kind, Region, Time), WebrpcError> {
        Ok((i8, u64, f32, flag, kind, region, at))
    }

    async fn get_lists(
        &self,
        _ctx: &RequestContext,
        ints: Vec<i32>,
        kinds: Vec<Kind>,
        ats: Option<Vec<Time>>,
        blob: api::Base64Bytes,
        opt_blob: Option<api::Base64Bytes>,
        flags: Option<Vec<bool>>,
    ) -> Result<
        (
            Vec<i32>,
            Vec<Kind>,
            Option<Vec<Time>>,
            api::Base64Bytes,
            Option<api::Base64Bytes>,
            Option<Vec<bool>>,
        ),
        WebrpcError,
    > {
        Ok((ints, kinds, ats, blob, opt_blob, flags))
    }

    async fn post_shapes(&self, _ctx: &RequestContext, req: Shapes) -> Result<Shapes, WebrpcError> {
        Ok(req)
    }

    async fn put_node(&self, _ctx: &RequestContext, req: Node) -> Result<Node, WebrpcError> {
        Ok(req)
    }

    async fn post_hidden(&self, _ctx: &RequestContext, req: Hidden) -> Result<Hidden, WebrpcError> {
        // A json=- field is never on the wire: the handler sees its default.
        assert_eq!(req.secret, "");
        Ok(req)
    }

    async fn get_hidden_only(
        &self,
        _ctx: &RequestContext,
        req: HiddenOnly,
    ) -> Result<HiddenOnly, WebrpcError> {
        assert_eq!(req.secret, "");
        Ok(req)
    }

    async fn get_thirteen(
        &self,
        _ctx: &RequestContext,
        a: u8,
    ) -> Result<(u8, u8, u8, u8, u8, u8, u8, u8, u8, u8, u8, u8, String), WebrpcError> {
        Ok((
            a,
            a + 1,
            a + 2,
            a + 3,
            a + 4,
            a + 5,
            a + 6,
            a + 7,
            a + 8,
            a + 9,
            a + 10,
            a + 11,
            format!("{a}+12"),
        ))
    }

    async fn delete_empty(&self, ctx: &RequestContext, id: u64) -> Result<Empty, WebrpcError> {
        if id != 0 {
            ctx.set_status(StatusCode::NO_CONTENT);
        }
        Ok(Empty {})
    }

    async fn reset(&self, _ctx: &RequestContext) -> Result<(), WebrpcError> {
        Ok(())
    }

    async fn reset_maybe(&self, _ctx: &RequestContext) -> Result<(), WebrpcError> {
        Ok(())
    }

    async fn reset_content(&self, _ctx: &RequestContext) -> Result<(), WebrpcError> {
        Ok(())
    }

    async fn create(
        &self,
        ctx: &RequestContext,
        name: String,
        node: Option<Node>,
    ) -> Result<(u64, Option<Node>), WebrpcError> {
        match name.as_str() {
            "accepted" => ctx.set_status(StatusCode::ACCEPTED),
            // Outside the declared 201|202: the first declared code wins.
            "teapot" => ctx.set_status(StatusCode::IM_A_TEAPOT),
            _ => {}
        }
        Ok((name.len() as u64, node))
    }

    async fn update(
        &self,
        _ctx: &RequestContext,
        id: u64,
        name: String,
        count: Option<i64>,
    ) -> Result<(u64, String, Option<i64>), WebrpcError> {
        Ok((id, name, count))
    }

    async fn get_item(
        &self,
        ctx: &RequestContext,
        id: u64,
        verbose: Option<bool>,
    ) -> Result<(u64, Option<bool>), WebrpcError> {
        // Ignored: the route declares only 200.
        ctx.set_status(StatusCode::CREATED);
        Ok((id, verbose))
    }

    async fn search(
        &self,
        _ctx: &RequestContext,
        q: String,
        limit: Option<u32>,
    ) -> Result<(String, Option<u32>), WebrpcError> {
        Ok((q, limit))
    }

    async fn keywords(
        &self,
        _ctx: &RequestContext,
        r#type: String,
        r#match: String,
    ) -> Result<(String, String), WebrpcError> {
        Ok((r#type, r#match))
    }

    async fn panic(&self, _ctx: &RequestContext) -> Result<(), WebrpcError> {
        panic!("rest panic")
    }

    async fn rpc(&self, _ctx: &RequestContext, id: u64) -> Result<u64, WebrpcError> {
        Ok(id)
    }
}

struct Reply {
    status: StatusCode,
    headers: HeaderMap,
    body: Bytes,
}

impl Reply {
    fn json(&self) -> Value {
        assert_eq!(self.headers["content-type"], "application/json");
        serde_json::from_slice(&self.body).unwrap_or_else(|err| panic!("{err}: {:?}", self.body))
    }

    fn assert_ok(&self, status: u16, body: Value) {
        assert_eq!(self.status.as_u16(), status, "{:?}", self.body);
        assert_eq!(self.json(), body);
        assert_eq!(self.headers["webrpc"], api::WEBRPC_HEADER_VALUE);
    }

    fn assert_bodyless(&self, status: u16) {
        assert_eq!(self.status.as_u16(), status, "{:?}", self.body);
        assert!(self.body.is_empty(), "{:?}", self.body);
        assert!(!self.headers.contains_key("content-type"));
        assert_eq!(self.headers["webrpc"], api::WEBRPC_HEADER_VALUE);
    }

    fn assert_error(&self, status: u16, name: &str, cause: &str) {
        assert_eq!(self.status.as_u16(), status, "{:?}", self.body);
        let err = self.json();
        assert_eq!(err["error"], name, "{err}");
        assert_eq!(err["cause"], cause, "{err}");
        assert_eq!(self.headers["webrpc"], api::WEBRPC_HEADER_VALUE);
    }
}

fn server() -> ServerRestServer<Service> {
    ServerRestServer::new(Service)
}

async fn send<B>(request: Request<B>) -> Reply
where
    B: Body<Data = Bytes> + Send + 'static,
    B::Error: Into<api::BoxError>,
{
    let response = server().handle(request).await;
    let (parts, body) = response.into_parts();
    Reply {
        status: parts.status,
        headers: parts.headers,
        body: body.collect().await.unwrap().to_bytes(),
    }
}

/// A request to path under the basepath, with a JSON body unless body is empty.
async fn call(method: &str, path: &str, body: &'static str) -> Reply {
    let content_type = if body.is_empty() {
        None
    } else {
        Some("application/json")
    };
    call_as(method, path, content_type, body).await
}

async fn call_as(
    method: &str,
    path: &str,
    content_type: Option<&str>,
    body: &'static str,
) -> Reply {
    let mut builder = Request::builder()
        .method(Method::from_bytes(method.as_bytes()).unwrap())
        .uri(format!("/api/v2{path}"));
    if let Some(content_type) = content_type {
        builder = builder.header("content-type", content_type);
    }
    send(
        builder
            .body(Full::new(Bytes::from_static(body.as_bytes())))
            .unwrap(),
    )
    .await
}

/// The Rust client of server-rest.ridl, calling the server in process.
struct Loopback(ServerRestServer<Service>);

impl client::Transport for Loopback {
    type ResponseBody = ResponseBody;

    async fn send(
        &self,
        request: Request<client::RequestBody>,
    ) -> Result<http::Response<ResponseBody>, client::BoxError> {
        Ok(self.0.handle(request).await)
    }
}

fn rust_client() -> client::ServerRestClient<Loopback> {
    client::ServerRestClient::new("http://loopback", Loopback(server()))
}

fn client_node() -> client::Node {
    client::Node {
        id: 1,
        label: "root/one two".into(),
        parent: Some(Box::new(client::Node {
            id: 0,
            label: "parent".into(),
            ..client::Node::default()
        })),
        children: vec![client::Node {
            id: 2,
            label: "child".into(),
            ..client::Node::default()
        }],
    }
}

#[tokio::test]
async fn loopback_every_shape() {
    let rust = rust_client();
    let at = Utc.with_ymd_and_hms(2026, 9, 3, 12, 30, 15).unwrap();

    assert!(rust.root().await.unwrap());

    let scalars = client::Scalars {
        i8: -8,
        i16: -16,
        i32: -32,
        i64: i64::MIN,
        int: -1,
        u8: 255,
        u16: 16,
        u32: 32,
        u64: u64::MAX,
        uint: 1,
        f32: 1.5,
        f64: -0.25,
        flag: true,
        str: "a b&c=d/e?f#g%h+i".into(),
        kind: client::Kind::Beta,
        region: client::Region::Eu,
        at,
        opt_str: Some(String::new()),
        opt_kind: Some(client::Kind::Alpha),
        opt_at: None,
        wire: "renamed".into(),
    };
    assert_eq!(rust.get_scalars(&scalars).await.unwrap(), scalars);

    assert_eq!(
        rust.get_path(
            -1,
            7,
            0.5,
            false,
            client::Kind::Alpha,
            client::Region::Us,
            at
        )
        .await
        .unwrap(),
        (
            -1,
            7,
            0.5,
            false,
            client::Kind::Alpha,
            client::Region::Us,
            at
        )
    );

    let lists = (
        vec![1, -2, 3],
        vec![client::Kind::Beta, client::Kind::Alpha],
        Some(vec![at, at]),
        client::Base64Bytes(vec![0, 255]),
        None,
        Some(vec![true, false]),
    );
    let got = rust
        .get_lists(
            &lists.0,
            &lists.1,
            lists.2.as_deref(),
            &lists.3,
            lists.4.as_ref(),
            lists.5.as_deref(),
        )
        .await
        .unwrap();
    assert_eq!(got, lists);
    // Empty lists send no keys: a required one is empty, an optional one None.
    let got = rust
        .get_lists(
            &[],
            &[],
            Some(&[]),
            &client::Base64Bytes::default(),
            Some(&client::Base64Bytes::default()),
            None,
        )
        .await
        .unwrap();
    assert_eq!(
        got,
        (
            vec![],
            vec![],
            None,
            client::Base64Bytes::default(),
            None,
            None
        )
    );

    let shapes = client::Shapes {
        id: 9,
        kind: client::Kind::Beta,
        region: client::Region::Eu,
        at,
        opt_at: Some(at),
        meta: BTreeMap::from([("m".into(), 1)]),
        opt_meta: Some(BTreeMap::new()),
        kinds: BTreeMap::from([(client::Kind::Alpha, client::Region::Us)]),
        blob: client::Base64Bytes(b"blob".to_vec()),
        opt_blob: Some(client::Base64Bytes(vec![])),
        node: client_node(),
        opt_node: None,
        tags: vec!["t".into()],
        big: "-123456789012345678901234567890".parse().unwrap(),
        extra: json!({"any": [1, "two", null]}),
        r#type: "keyword".into(),
        skipped: "not sent".into(),
    };
    let got = rust.post_shapes(&shapes).await.unwrap();
    assert_eq!(
        got,
        client::Shapes {
            skipped: String::new(),
            ..shapes
        }
    );

    assert_eq!(rust.put_node(&client_node()).await.unwrap(), client_node());

    let hidden = client::Hidden {
        id: 3,
        name: "n".into(),
        secret: "client only".into(),
    };
    assert_eq!(
        rust.post_hidden(&hidden).await.unwrap(),
        client::Hidden {
            id: 3,
            name: "n".into(),
            secret: String::new(),
        }
    );
    rust.get_hidden_only(&client::HiddenOnly {
        secret: "client only".into(),
    })
    .await
    .unwrap();

    let thirteen = rust.get_thirteen(1).await.unwrap();
    assert_eq!(thirteen.0, 1);
    assert_eq!(thirteen.11, 12);
    assert_eq!(thirteen.12, "1+12");

    assert_eq!(
        rust.delete_empty(0).await.unwrap(),
        client::Empty::default()
    );
    rust.delete_empty(1).await.unwrap();
    rust.reset().await.unwrap();
    rust.reset_maybe().await.unwrap();
    rust.reset_content().await.unwrap();

    assert_eq!(
        rust.create("accepted", Some(&client_node())).await.unwrap(),
        (8, Some(client_node()))
    );
    assert_eq!(
        rust.update(4, "four", Some(-4)).await.unwrap(),
        (4, "four".into(), Some(-4))
    );
    assert_eq!(rust.get_item(5, Some(true)).await.unwrap(), (5, Some(true)));
    assert_eq!(rust.get_item(5, None).await.unwrap(), (5, None));
    assert_eq!(
        rust.search("q q", Some(3)).await.unwrap(),
        ("q q".into(), Some(3))
    );
    assert_eq!(
        rust.keywords("a/b", "%2F").await.unwrap(),
        ("a/b".into(), "%2F".into())
    );
    let err = rust.panic().await.unwrap_err();
    assert!(err.is(&client::WebrpcError::WEBRPC_SERVER_PANIC), "{err}");
    assert_eq!(rust.rpc(6).await.unwrap(), 6);
}

#[tokio::test]
async fn path_param_wins_over_body() {
    // A body without the path-bound field.
    call("PUT", "/items/7", r#"{"name":"bob"}"#)
        .await
        .assert_ok(200, json!({"id": 7, "name": "bob"}));
    // A body whose value conflicts with the path: the path wins.
    call("PUT", "/items/7", r#"{"id":9,"name":"bob","count":2}"#)
        .await
        .assert_ok(200, json!({"id": 7, "name": "bob", "count": 2}));
    // The body value is still decoded with its type.
    call("PUT", "/items/7", r#"{"id":"9","name":"bob"}"#)
        .await
        .assert_error(
            400,
            "WebrpcBadRequest",
            "failed to unmarshal request data: invalid type: string \"9\", expected u64 at line 1 column 9",
        );
    // So is a succinct request: the path binds into the struct.
    call("PUT", "/nodes/4", r#"{"id":1,"label":"l","children":null}"#)
        .await
        .assert_ok(200, json!({"id": 4, "label": "l", "children": []}));
    call("POST", "/shapes/1/BETA/eu-west", r#"{"id":2,"kind":"alpha_wire","region":"us-east","at":"2026-01-02T03:04:05Z","meta":{},"kinds":{},"blob":"","node":{"id":0,"label":"","children":[]},"tags":[],"big":"0","extra":null,"type":""}"#)
        .await
        .assert_ok(
            200,
            json!({"id": 1, "kind": "BETA", "region": "eu-west", "at": "2026-01-02T03:04:05Z", "meta": {}, "kinds": {}, "blob": "", "node": {"id": 0, "label": "", "children": []}, "tags": [], "big": "0", "extra": null, "type": ""}),
        );
}

#[tokio::test]
async fn path_params() {
    call("GET", "/items/abc", "").await.assert_error(
        400,
        "WebrpcBadRequest",
        "invalid path param 'id': \"abc\" is not a valid uint64",
    );
    // Go's ParseUint: no sign, in range.
    for bad in ["+1", "-1", "18446744073709551616"] {
        call("GET", &format!("/items/{bad}/alias"), "")
            .await
            .assert_error(
                400,
                "WebrpcBadRequest",
                &format!("invalid path param 'id': {bad:?} is not a valid uint64"),
            );
    }
    // An empty segment is no param.
    call("GET", "/items//alias", "").await.assert_error(
        404,
        "WebrpcBadRoute",
        "no webrpc method defined for path /api/v2/items//alias",
    );
    // Segments are percent-decoded once; an escaped "/" stays in its segment.
    call("GET", "/kw/a%2Fb/c%20d+%2525", "")
        .await
        .assert_ok(200, json!({"type": "a/b", "match": "c d+%25"}));
    // An encoded literal segment still matches.
    call("GET", "/%6Bw/x/y", "")
        .await
        .assert_ok(200, json!({"type": "x", "match": "y"}));
    // An invalid escape matches no route.
    call("GET", "/kw/%zz/y", "").await.assert_error(
        404,
        "WebrpcBadRoute",
        "no webrpc method defined for path /api/v2/kw/%zz/y",
    );
    // A value that is not UTF-8 is not a valid string.
    call("GET", "/kw/%FF/y", "").await.assert_error(
        400,
        "WebrpcBadRequest",
        "invalid path param 'type': \"\\xff\" is not a valid string",
    );
    // The cause quotes the value as Go's %q does (output of Go's strconv.Quote).
    for (raw, quoted) in [
        ("%00", r#""\x00""#),
        ("a%01b%7F", r#""a\x01b\x7f""#),
        ("%09%0A%0D%0B%0C%07%08", r#""\t\n\r\v\f\a\b""#),
        ("%22%5C", r#""\"\\""#),
        ("%C3%A9%F0%9F%98%80%EF%BF%BD", "\"é😀\u{fffd}\""),
        (
            "%C2%A0%E2%80%8B%E3%80%80%C2%AD",
            r#""\u00a0\u200b\u3000\u00ad""#,
        ),
        // Go prints combining marks as they are (a known gap).
        ("%CC%81a%CC%81", r#""\u0301a\u0301""#),
        (
            "%EE%80%80%F3%A0%80%81%F4%8F%BF%BF",
            r#""\ue000\U000e0001\U0010ffff""#,
        ),
        ("a%C3%FF", r#""a\xc3\xff""#),
    ] {
        call("GET", &format!("/items/{raw}/alias"), "")
            .await
            .assert_error(
                400,
                "WebrpcBadRequest",
                &format!("invalid path param 'id': {quoted} is not a valid uint64"),
            );
    }
    call(
        "GET",
        "/path/-128/0/1e-3/T/alpha_wire/us-east/2026-01-02T03:04:05%2B01:00",
        "",
    )
    .await
    .assert_ok(
        200,
        json!({"i8": -128, "u64": 0, "f32": 0.001, "flag": true, "kind": "alpha_wire", "region": "us-east", "at": "2026-01-02T02:04:05Z"}),
    );
    for (path, name, raw, typ) in [
        (
            "/path/-129/0/1/true/BETA/us-east/2026-01-02T03:04:05Z",
            "i8",
            "-129",
            "int8",
        ),
        (
            "/path/1/0/1e39/true/BETA/us-east/2026-01-02T03:04:05Z",
            "f32",
            "1e39",
            "float32",
        ),
        (
            "/path/1/0/NaN/true/BETA/us-east/2026-01-02T03:04:05Z",
            "f32",
            "NaN",
            "float32",
        ),
        (
            "/path/1/0/inf/true/BETA/us-east/2026-01-02T03:04:05Z",
            "f32",
            "inf",
            "float32",
        ),
        (
            "/path/1/0/1/yes/BETA/us-east/2026-01-02T03:04:05Z",
            "flag",
            "yes",
            "bool",
        ),
        (
            "/path/1/0/1/true/GAMMA/us-east/2026-01-02T03:04:05Z",
            "kind",
            "GAMMA",
            "Kind",
        ),
        (
            "/path/1/0/1/true/BETA/US/2026-01-02T03:04:05Z",
            "region",
            "US",
            "Region",
        ),
        (
            "/path/1/0/1/true/BETA/us-east/yesterday",
            "at",
            "yesterday",
            "timestamp",
        ),
        (
            "/path/1/0/1__0/true/BETA/us-east/2026-01-02T03:04:05Z",
            "f32",
            "1__0",
            "float32",
        ),
        (
            "/path/1/0/1_.5/true/BETA/us-east/2026-01-02T03:04:05Z",
            "f32",
            "1_.5",
            "float32",
        ),
        (
            "/path/1/0/1/true/BETA/us-east/2026-01-02%2003:04:05Z",
            "at",
            "2026-01-02 03:04:05Z",
            "timestamp",
        ),
    ] {
        call("GET", path, "").await.assert_error(
            400,
            "WebrpcBadRequest",
            &format!("invalid path param '{name}': {raw:?} is not a valid {typ}"),
        );
    }
}

#[tokio::test]
async fn go_parsers() {
    // Go's strconv.ParseFloat: underscores between digits (Go's output).
    for (raw, want) in [
        ("1_0", 10.0),
        ("1.5_0", 1.5),
        ("1e1_0", 1e10),
        ("%2B1_0", 10.0),
        ("-1_0.0_1", -10.01),
        ("0_1", 1.0),
        (".5_0", 0.5),
        ("1_0.", 10.0),
    ] {
        let reply = call("GET", &format!("/scalars?{SCALARS}&f64={raw}&f64=0"), "").await;
        assert_eq!(reply.status, StatusCode::OK, "{raw}: {:?}", reply.body);
        let mut got = reply.json();
        assert_eq!(got["f64"], 2.5, "{raw}");
        got = call("GET", &format!("/scalars?f64={raw}&{SCALARS}"), "")
            .await
            .json();
        assert_eq!(got["f64"], want, "{raw}");
    }
    for raw in ["1__0", "_1", "1_", "1_.5", "1._5", "1e_1", "1_e5"] {
        call("GET", &format!("/scalars?f64={raw}&{SCALARS}"), "")
            .await
            .assert_error(
                400,
                "WebrpcBadRequest",
                &format!("invalid query param 'f64': {raw:?} is not a valid float64"),
            );
    }

    // Go's time.Time UnmarshalText (Go's output, in UTC).
    for (raw, want) in [
        ("2026-01-02T03:04:05.5Z", "2026-01-02T03:04:05.500Z"),
        ("2026-01-02T03:04:05,5Z", "2026-01-02T03:04:05.500Z"),
        ("2026-01-02T3:04:05Z", "2026-01-02T03:04:05Z"),
        ("2026-01-02T03:04:05%2B01:00", "2026-01-02T02:04:05Z"),
        ("2026-01-02T03:04:05-00:00", "2026-01-02T03:04:05Z"),
        ("2026-01-02T03:04:05%2B24:00", "2026-01-01T03:04:05Z"),
        ("2026-01-02T03:04:05%2B23:60", "2026-01-01T03:04:05Z"),
        ("2026-01-02T03:04:05%2B24:60", "2026-01-01T02:04:05Z"),
        ("2026-01-02T03:04:05%2B00:60", "2026-01-02T02:04:05Z"),
        ("2026-01-02T03:04:05-24:00", "2026-01-03T03:04:05Z"),
        ("2026-01-02T03:04:05-24:60", "2026-01-03T04:04:05Z"),
        ("2026-01-02T03:04:05-23:60", "2026-01-03T03:04:05Z"),
        (
            "2026-01-02T03:04:05.123456789123Z",
            "2026-01-02T03:04:05.123456789Z",
        ),
        ("2024-02-29T00:00:00Z", "2024-02-29T00:00:00Z"),
        ("0000-01-01T00:00:00Z", "0000-01-01T00:00:00Z"),
    ] {
        let got = call("GET", &format!("/scalars?{SCALARS}&optAt={raw}"), "")
            .await
            .json();
        assert_eq!(got["optAt"], want, "{raw}");
    }
    for raw in [
        "2026-01-02 03:04:05Z",
        "2026-01-02t03:04:05Z",
        "2026-01-02T03:04:05z",
        "2026-01-02T03:04:05+0100",
        // Offsets past 24 hours or 60 minutes, of either sign.
        "2026-01-02T03:04:05+25:00",
        "2026-01-02T03:04:05+23:61",
        "2026-01-02T03:04:05+00:61",
        "2026-01-02T03:04:05+99:00",
        "2026-01-02T03:04:05-25:00",
        "2026-01-02T03:04:05-00:61",
        "2026-01-02T03:04:05-99:99",
        "2026-01-02T03:04:60Z",
        "2026-02-30T00:00:00Z",
        "2025-02-29T00:00:00Z",
        "2026-01-02T03:04:05.Z",
        "2026-01-02T24:00:00Z",
        "+2026-01-02T03:04:05Z",
        "02026-01-02T03:04:05Z",
        "2026-01-02T03:04:05",
        "2026-1-02T03:04:05Z",
    ] {
        let escaped = raw.replace('+', "%2B").replace(' ', "%20");
        call("GET", &format!("/scalars?{SCALARS}&optAt={escaped}"), "")
            .await
            .assert_error(
                400,
                "WebrpcBadRequest",
                &format!("invalid query param 'optAt': {raw:?} is not a valid timestamp"),
            );
    }
}

// An empty enum param is the enum's first member, as "" is in a JSON body: Go
// writes "" for an enum that was never set. Any other unknown value is an
// error.
#[tokio::test]
async fn empty_enum_params_are_the_first_member() {
    let query = SCALARS
        .replace("kind=BETA", "kind=")
        .replace("region=eu-west", "region=");
    assert_ne!(query, SCALARS);
    let got = call("GET", &format!("/scalars?{query}&optKind="), "")
        .await
        .json();
    assert_eq!(got["kind"], "alpha_wire");
    assert_eq!(got["region"], "us-east");
    assert_eq!(got["optKind"], "alpha_wire");

    // A path param is never empty: an empty segment matches no route.
    call("GET", "/path/1/0/1/true//us-east/2026-01-02T03:04:05Z", "")
        .await
        .assert_error(
            404,
            "WebrpcBadRoute",
            "no webrpc method defined for path /api/v2/path/1/0/1/true//us-east/2026-01-02T03:04:05Z",
        );

    // In a list, each empty value.
    let got = call("GET", "/lists?ints=1&kinds=&kinds=BETA&kinds=&blob=1", "")
        .await
        .json();
    assert_eq!(got["kinds"], json!(["alpha_wire", "BETA", "alpha_wire"]));

    // In the JSON body of a body route, next to path params.
    let reply = call("POST", "/shapes/1/BETA/eu-west", r#"{"id":2,"kind":"","region":"","at":"2026-01-02T03:04:05Z","meta":{},"kinds":{"":""},"blob":"","node":{"id":0,"label":"","children":[]},"tags":[],"big":"0","extra":null,"type":""}"#).await;
    let got = reply.json();
    assert_eq!(got["kind"], "BETA");
    assert_eq!(got["region"], "eu-west");
    assert_eq!(got["kinds"], json!({"alpha_wire": "us-east"}));

    for (query, name, raw, typ) in [
        (query.replace("kind=", "kind=%20"), "kind", " ", "Kind"),
        (
            query.replace("region=", "region=us"),
            "region",
            "us",
            "Region",
        ),
    ] {
        call("GET", &format!("/scalars?{query}"), "")
            .await
            .assert_error(
                400,
                "WebrpcBadRequest",
                &format!("invalid query param '{name}': {raw:?} is not a valid {typ}"),
            );
    }
}

const SCALARS: &str = "i8=1&i16=2&i32=3&i64=4&int=5&u8=6&u16=7&u32=8&u64=9&uint=10&f32=1.5&f64=2.5&flag=1&str=s&kind=BETA&region=eu-west&at=2026-01-02T03:04:05Z&wire_name=w";

#[tokio::test]
async fn query_params() {
    let reply = call("GET", &format!("/scalars?{SCALARS}"), "").await;
    reply.assert_ok(
        200,
        json!({"i8": 1, "i16": 2, "i32": 3, "i64": 4, "int": 5, "u8": 6, "u16": 7, "u32": 8, "u64": 9, "uint": 10, "f32": 1.5, "f64": 2.5, "flag": true, "str": "s", "kind": "BETA", "region": "eu-west", "at": "2026-01-02T03:04:05Z", "wire_name": "w"}),
    );

    // The first value of a repeated key; "+" is a space; pairs with ";" or a
    // bad escape are skipped, as by Go's url.ParseQuery.
    let reply = call(
        "GET",
        &format!("/scalars?str=a+b%26c&str=no&optStr=%zz&optKind=x;y&{SCALARS}&optAt=2026-01-02T03:04:05.5%2B00:00"),
        "",
    )
    .await;
    let got = reply.json();
    assert_eq!(got["str"], "a b&c");
    assert_eq!(got.get("optStr"), None);
    assert_eq!(got.get("optKind"), None);
    assert_eq!(got["optAt"], "2026-01-02T03:04:05.500Z");

    // A missing required query param.
    call("GET", "/search", "").await.assert_error(
        400,
        "WebrpcBadRequest",
        "missing query param 'q'",
    );
    call("GET", "/search?q=&limit=", "").await.assert_error(
        400,
        "WebrpcBadRequest",
        "invalid query param 'limit': \"\" is not a valid uint32",
    );
    call("GET", "/search?q=&limit=%2B4", "").await.assert_error(
        400,
        "WebrpcBadRequest",
        "invalid query param 'limit': \"+4\" is not a valid uint32",
    );
    call("GET", "/search?q=x", "")
        .await
        .assert_ok(200, json!({"q": "x"}));
    call("GET", "/lists?ints=1&ints=x", "").await.assert_error(
        400,
        "WebrpcBadRequest",
        "invalid query param 'ints': \"x\" is not a valid int32",
    );
    call("GET", "/lists?blob=256", "").await.assert_error(
        400,
        "WebrpcBadRequest",
        "invalid query param 'blob': \"256\" is not a valid uint8",
    );
    // A json=- field is no query param.
    call("GET", "/hidden?secret=x", "")
        .await
        .assert_ok(200, json!({}));
}

#[tokio::test]
async fn bodies() {
    // Trailing data after the body.
    call("PUT", "/items/1", r#"{"name":"a"} {}"#)
        .await
        .assert_error(
            400,
            "WebrpcBadRequest",
            "failed to unmarshal request data: trailing characters at line 1 column 14",
        );
    // A duplicate key.
    call("PUT", "/items/1", r#"{"name":"a","name":"b"}"#)
        .await
        .assert_error(
            400,
            "WebrpcBadRequest",
            "failed to unmarshal request data: duplicate field `name` at line 1 column 18",
        );
    // A missing required body field.
    call("PUT", "/items/1", "{}").await.assert_error(
        400,
        "WebrpcBadRequest",
        "failed to unmarshal request data: missing field `name` at line 1 column 2",
    );
    // An empty or blank body is the default request.
    call("PUT", "/items/1", "")
        .await
        .assert_ok(200, json!({"id": 1, "name": ""}));
    call_as("PUT", "/items/1", Some("application/json"), " \r\n\t")
        .await
        .assert_ok(200, json!({"id": 1, "name": ""}));
    // So is null, as Go sends for a method without inputs.
    call("PUT", "/items/1", "null")
        .await
        .assert_ok(200, json!({"id": 1, "name": ""}));
    call("POST", "/reset", "null")
        .await
        .assert_ok(200, json!({}));
    // A route without body fields decodes any JSON body, ignoring unknown keys.
    call_as("POST", "/reset", Some("text/plain"), r#"{"x":1}"#)
        .await
        .assert_ok(200, json!({}));
    let reply = call("POST", "/reset", "[1]").await;
    assert_eq!(reply.status, StatusCode::BAD_REQUEST);
}

#[tokio::test]
async fn content_type() {
    let cause =
        |ct: &str| format!("unsupported Content-Type {ct:?} (only application/json is allowed)");
    call_as("POST", "/items", Some("text/plain"), r#"{"name":"x"}"#)
        .await
        .assert_error(400, "WebrpcBadRequest", &cause("text/plain"));
    call_as("POST", "/items", None, r#"{"name":"x"}"#)
        .await
        .assert_error(400, "WebrpcBadRequest", &cause(""));
    // Without a body there is nothing to check.
    call_as("POST", "/items", Some("text/plain"), "")
        .await
        .assert_ok(201, json!({"id": 0}));
    call_as(
        "POST",
        "/items",
        Some("Application/JSON; charset=utf-8"),
        r#"{"name":"x"}"#,
    )
    .await
    .assert_ok(201, json!({"id": 1}));
    // A body of unknown length is a payload, as in Go.
    let request = Request::builder()
        .method(Method::POST)
        .uri("/api/v2/items")
        .header("content-type", "text/plain")
        .body(Unsized(Some(Bytes::new())))
        .unwrap();
    send(request)
        .await
        .assert_error(400, "WebrpcBadRequest", &cause("text/plain"));
}

/// A body without a size hint, like a chunked request.
struct Unsized(Option<Bytes>);

impl Body for Unsized {
    type Data = Bytes;
    type Error = std::convert::Infallible;

    fn poll_frame(
        self: Pin<&mut Self>,
        _cx: &mut Context<'_>,
    ) -> Poll<Option<Result<Frame<Bytes>, Self::Error>>> {
        Poll::Ready(self.get_mut().0.take().map(|data| Ok(Frame::data(data))))
    }

    fn size_hint(&self) -> SizeHint {
        SizeHint::default()
    }
}

#[tokio::test]
async fn head_on_get() {
    let reply = call("HEAD", "/items/3", "").await;
    assert_eq!(reply.status, StatusCode::OK);
    assert!(reply.body.is_empty());
    assert_eq!(reply.headers["content-type"], "application/json");
    // HEAD is not served by other verbs. Error responses to HEAD keep their
    // status and headers, without a body.
    let reply = call("HEAD", "/reset", "").await;
    assert_eq!(reply.status, StatusCode::METHOD_NOT_ALLOWED);
    assert_eq!(reply.headers["allow"], "POST");
    for (path, status) in [
        ("/reset", 405),
        ("/items/abc", 400),
        ("/nope", 404),
        ("/panic", 500),
    ] {
        let reply = call("HEAD", path, "").await;
        assert_eq!(reply.status.as_u16(), status, "{path}");
        assert!(reply.body.is_empty(), "{path}: {:?}", reply.body);
        assert_eq!(reply.headers["content-type"], "application/json", "{path}");
        assert_eq!(reply.headers["webrpc"], api::WEBRPC_HEADER_VALUE, "{path}");
    }
}

#[tokio::test]
async fn misses() {
    call("GET", "/nope", "").await.assert_error(
        404,
        "WebrpcBadRoute",
        "no webrpc method defined for path /api/v2/nope",
    );
    call("GET", "/items/1/wrong", "").await.assert_error(
        404,
        "WebrpcBadRoute",
        "no webrpc method defined for path /api/v2/items/1/wrong",
    );
    // A routed method answers only on its routes.
    call("POST", "/ServerRest/Search", r#"{"q":"x"}"#)
        .await
        .assert_error(
            404,
            "WebrpcBadRoute",
            "no webrpc method defined for path /api/v2/ServerRest/Search",
        );

    for (method, path, allow) in [
        ("POST", "/items/1", "GET, HEAD, PUT"),
        ("DELETE", "/items", "POST"),
        ("PUT", "", "GET, HEAD"),
        ("PATCH", "/search", "GET, HEAD, QUERY"),
        ("GET", "/ServerRest/GetItem", "POST"),
        // Adjacent params are two segments.
        ("DELETE", "/kw/a/b", "GET, HEAD"),
    ] {
        let reply = call(method, path, "").await;
        reply.assert_error(
            405,
            "WebrpcBadMethod",
            &format!("unsupported HTTP method {method} (allowed: {allow})"),
        );
        assert_eq!(reply.headers["allow"], allow, "{method} {path}");
    }

    call("DELETE", "/kw/a", "").await.assert_error(
        404,
        "WebrpcBadRoute",
        "no webrpc method defined for path /api/v2/kw/a",
    );

    // The default path of a method without a route keeps its POST-only cause.
    let reply = call("GET", "/ServerRest/Rpc", "").await;
    reply.assert_error(
        405,
        "WebrpcBadMethod",
        "unsupported HTTP method GET (only POST is allowed)",
    );
    assert_eq!(reply.headers["allow"], "POST");
    call("POST", "/ServerRest/Rpc", r#"{"id":2}"#)
        .await
        .assert_ok(200, json!({"id": 2}));
    call_as("POST", "/ServerRest/Rpc", Some("text/plain"), r#"{"id":2}"#)
        .await
        .assert_error(
            400,
            "WebrpcBadRequest",
            "unsupported Content-Type \"text/plain\" (only application/json is allowed)",
        );
}

#[tokio::test]
async fn aliases() {
    call("GET", "/items/5/alias?verbose=false", "")
        .await
        .assert_ok(200, json!({"id": 5, "verbose": false}));
    // An alias on the method's default path reads the JSON body.
    call("POST", "/ServerRest/GetItem", r#"{"id":5,"verbose":true}"#)
        .await
        .assert_ok(200, json!({"id": 5, "verbose": true}));
    call("QUERY", "/search", r#"{"q":"x","limit":2}"#)
        .await
        .assert_ok(200, json!({"q": "x", "limit": 2}));
    call("GET", "", "")
        .await
        .assert_ok(200, json!({"ok": true}));
}

#[tokio::test]
async fn success_status() {
    // set_status inside the declared set.
    call("POST", "/items", r#"{"name":"accepted"}"#)
        .await
        .assert_ok(202, json!({"id": 8}));
    // Outside it: the first declared code.
    call("POST", "/items", r#"{"name":"teapot"}"#)
        .await
        .assert_ok(201, json!({"id": 6}));
    call("POST", "/items", r#"{"name":"x"}"#)
        .await
        .assert_ok(201, json!({"id": 1}));
    // On a route with one declared code, set_status is ignored.
    call("GET", "/items/1", "")
        .await
        .assert_ok(200, json!({"id": 1}));

    // An empty response on a 200|204 route has no body and no Content-Type,
    // at 200 too.
    call("DELETE", "/empty/0", "").await.assert_bodyless(200);
    call("DELETE", "/empty/1", "").await.assert_bodyless(204);
    call("POST", "/reset/maybe", "").await.assert_bodyless(200);
    call("PATCH", "/reset/content", "")
        .await
        .assert_bodyless(205);
    // An empty response on a route that declares only 200 answers {}.
    let reply = call("POST", "/reset", "").await;
    reply.assert_ok(200, json!({}));
    assert_eq!(&reply.body[..], b"{}");
}

#[tokio::test]
async fn errors_and_hooks() {
    let errors = Arc::new(AtomicUsize::new(0));
    let seen = Arc::clone(&errors);
    let server = ServerRestServer::new(Service).with_options(ServerOptions {
        max_body_size: 16,
        on_error: Some(Arc::new(
            move |_ctx: &RequestContext, _err: &WebrpcError| {
                seen.fetch_add(1, Ordering::SeqCst);
            },
        )),
    });
    let request = |method: Method, path: &str, body: &'static str| {
        Request::builder()
            .method(method)
            .uri(path)
            .header("content-type", "application/json")
            .body(Full::new(Bytes::from_static(body.as_bytes())))
            .unwrap()
    };
    let response = server
        .handle(request(Method::GET, "/api/v2/panic", ""))
        .await;
    assert_eq!(response.status(), StatusCode::INTERNAL_SERVER_ERROR);
    // Bodies are read up to max_body_size.
    let response = server
        .handle(request(
            Method::PUT,
            "/api/v2/items/1",
            r#"{"name":"0123456789"}"#,
        ))
        .await;
    assert_eq!(response.status(), StatusCode::BAD_REQUEST);
    let response = server
        .handle(request(Method::DELETE, "/api/v2/items/1", ""))
        .await;
    assert_eq!(response.status(), StatusCode::METHOD_NOT_ALLOWED);
    assert_eq!(response.headers()["allow"], "GET, HEAD, PUT");
    // The hook also sees errors answered to HEAD without a body.
    let response = server
        .handle(request(Method::HEAD, "/api/v2/reset", ""))
        .await;
    assert_eq!(response.status(), StatusCode::METHOD_NOT_ALLOWED);
    assert_eq!(response.headers()["allow"], "POST");
    assert!(
        response
            .into_body()
            .collect()
            .await
            .unwrap()
            .to_bytes()
            .is_empty()
    );
    assert_eq!(errors.load(Ordering::SeqCst), 4);
}

// RequestContext::default() is an empty GET /, and status() reads back set_status.
#[test]
fn request_context_default_and_status() {
    let ctx = RequestContext::default();
    assert_eq!(ctx.method(), Method::GET);
    assert_eq!(ctx.uri().path(), "/");
    assert_eq!(ctx.status(), None);
    ctx.set_status(StatusCode::CREATED);
    assert_eq!(ctx.status(), Some(StatusCode::CREATED));
}
