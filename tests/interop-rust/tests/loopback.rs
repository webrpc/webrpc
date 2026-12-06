use std::collections::BTreeMap;
use std::error::Error as StdError;
use std::future::Future;

use chrono::{DateTime, Utc};
use serde_json::json;
use webrpc_interop_rust::wire;

#[rustfmt::skip]
#[path = "../src/naming.gen.rs"]
mod naming;

fn populated_wire_types() -> wire::WireTypes {
    let ts: DateTime<Utc> = "2026-12-05T08:00:00.123456789Z".parse().unwrap();
    wire::WireTypes {
        b: true,
        by: 7,
        u8: 8,
        u16: 16,
        u32: 32,
        u64: u64::MAX,
        u: 100,
        i8: -8,
        i16: -16,
        i32: -32,
        i64: i64::MIN,
        i: -100,
        f32: 1.5,
        f64: 0.30000000000000004,
        s: "hello-wire".into(),
        big: "-123456789012345678901234567890".parse().unwrap(),
        ts,
        any_val: json!({"nested": [1, true, "ok"]}),
        null_val: wire::Null,
        kind: wire::Kind::Admin,
        country: wire::Country::Us,
        level: wire::Level::High,
        enum_map: BTreeMap::from([(wire::Kind::Admin, 1), (wire::Kind::User, 2)]),
        raw_bytes: wire::Base64Bytes::from(vec![0, 1, 2, 255]),
        nested_bytes: vec![
            wire::Base64Bytes::from(vec![0, 1, 2, 255]),
            wire::Base64Bytes::from(vec![]),
        ],
        byte_alias_list: wire::Base64Bytes::from(vec![0, 1, 2, 255]),
        bytes_alias_list: vec![
            wire::Base64Bytes::from(vec![0, 1, 2, 255]),
            wire::Base64Bytes::from(vec![42]),
        ],
        req_list: vec!["a".into(), "b".into()],
        req_map: BTreeMap::from([("k1".into(), 10), ("k2".into(), 20)]),
        req_struct: wire::Item {
            id: 42,
            name: "forty-two".into(),
        },
        opt_int: Some(0),
        opt_string: Some("present".into()),
        opt_list: Some(vec!["x".into()]),
        opt_map: Some(BTreeMap::from([("m".into(), 7)])),
        opt_struct: Some(wire::Item {
            id: 9,
            name: "nine".into(),
        }),
        text_alias: "aliased".into(),
        items_alias: vec![wire::Item {
            id: 3,
            name: "three".into(),
        }],
        item_alias: wire::Item {
            id: 4,
            name: "four".into(),
        },
        keywords: wire::Keywords {
            r#type: "t".into(),
            self_: "s".into(),
            r#gen: "g".into(),
            r#match: "m".into(),
            renamed_field: "r".into(),
        },
        t: wire::T { v: "tv".into() },
        node: wire::Node {
            parent: Some(Box::new(wire::Node::default())),
            next: Some(Box::new(wire::Node::default())),
            children: vec![wire::Node::default()],
        },
        mutual: wire::MutualA {
            b: Some(Box::new(wire::MutualB {
                a: Some(Box::new(wire::MutualA { b: None })),
            })),
        },
    }
}

struct WireApi;

impl wire::Wire for WireApi {
    async fn get_zero(
        &self,
        _ctx: &wire::RequestContext,
    ) -> Result<wire::WireTypes, wire::WebrpcError> {
        Ok(wire::WireTypes::default())
    }

    async fn echo(
        &self,
        _ctx: &wire::RequestContext,
        w: wire::WireTypes,
    ) -> Result<wire::WireTypes, wire::WebrpcError> {
        Ok(w)
    }

    async fn echo_succinct(
        &self,
        _ctx: &wire::RequestContext,
        req: wire::EchoRequest,
    ) -> Result<wire::EchoResponse, wire::WebrpcError> {
        Ok(wire::EchoResponse { wire: req.wire })
    }

    async fn fail(&self, _ctx: &wire::RequestContext, code: i64) -> Result<(), wire::WebrpcError> {
        if code == 1000 {
            return Err(wire::WebrpcError::WIRE_NOT_FOUND.with_cause("item 1000 missing"));
        }
        if code == 13 {
            panic!("async wire panic");
        }
        Err(
            wire::WebrpcError::new(code, "CustomError", "custom error", 400)
                .with_cause(format!("code {code}")),
        )
    }

    fn new_(
        &self,
        _ctx: &wire::RequestContext,
        t: wire::T,
        node: wire::Node,
    ) -> impl Future<Output = Result<(wire::T, wire::Node), wire::WebrpcError>> + Send {
        if t.v == "sync-boom" {
            panic!("sync wire panic");
        }
        async move { Ok((t, node)) }
    }
}

struct NamingApi;

impl naming::Naming for NamingApi {
    async fn new_(
        &self,
        _ctx: &naming::RequestContext,
        ctx_: String,
        stream_: String,
        self_: String,
        r#type: String,
        mut s: naming::S,
        mut b: naming::B,
        mut opt: naming::Option,
        mut str: naming::String,
    ) -> Result<(naming::S, naming::B, naming::Option, naming::String), naming::WebrpcError> {
        s.r#type = format!("{}:{ctx_}", s.r#type);
        s.self_ = format!("{}:{self_}", s.self_);
        b.r#match = format!("{}:{stream_}", b.r#match);
        opt.v = format!("{}:{}", opt.v, r#type);
        str.v = format!("{}:ok", str.v);
        Ok((s, b, opt, str))
    }

    // Implementing deprecated trait methods must not warn under -D warnings.
    async fn old_with_note(
        &self,
        _ctx: &naming::RequestContext,
    ) -> Result<bool, naming::WebrpcError> {
        Ok(true)
    }

    async fn old_bare(&self, _ctx: &naming::RequestContext) -> Result<bool, naming::WebrpcError> {
        Ok(true)
    }
}

fn assert_send_sync_unpin<T: Send + Sync + Unpin>() {}

#[test]
fn combined_marker_traits() {
    assert_send_sync_unpin::<wire::ResponseBody>();
    assert_send_sync_unpin::<wire::RequestBody>();
    assert_send_sync_unpin::<wire::WebrpcError>();
    assert_send_sync_unpin::<wire::WireServer<WireApi>>();
    assert_send_sync_unpin::<wire::WireClient<reqwest::Client>>();
    assert_send_sync_unpin::<naming::ResponseBody>();
    assert_send_sync_unpin::<naming::RequestBody>();
    assert_send_sync_unpin::<naming::NamingServer<NamingApi>>();
    assert_send_sync_unpin::<naming::NamingClient<reqwest::Client>>();
}

async fn spawn_service<S>(service: S) -> std::net::SocketAddr
where
    S: tower_service::Service<
            http::Request<hyper::body::Incoming>,
            Response = http::Response<wire::ResponseBody>,
            Error = std::convert::Infallible,
        > + Clone
        + Send
        + 'static,
    S::Future: Send + 'static,
{
    let listener = tokio::net::TcpListener::bind("127.0.0.1:0").await.unwrap();
    let addr = listener.local_addr().unwrap();
    tokio::spawn(async move {
        loop {
            let Ok((io, _)) = listener.accept().await else {
                break;
            };
            let svc = hyper_util::service::TowerToHyperService::new(service.clone());
            tokio::spawn(async move {
                let _ = hyper::server::conn::http1::Builder::new()
                    .serve_connection(hyper_util::rt::TokioIo::new(io), svc)
                    .await;
            });
        }
    });
    addr
}

#[tokio::test(flavor = "multi_thread")]
async fn wire_client_against_wire_server_loopback() {
    let addr = spawn_service(wire::WireServer::new(WireApi)).await;
    let client = wire::WireClient::new(format!("http://{addr}"), reqwest::Client::new());

    // GetZero
    let zero = client.get_zero().await.unwrap();
    assert_eq!(zero, wire::WireTypes::default());

    // Echo with fully populated WireTypes
    let populated = populated_wire_types();
    let echoed = client.echo(populated.clone()).await.unwrap();
    assert_eq!(echoed, populated);
    assert_eq!(echoed.f64.to_bits(), 0.30000000000000004_f64.to_bits());

    // EchoSuccinct
    let succinct = client
        .echo_succinct(wire::EchoRequest {
            wire: populated.clone(),
        })
        .await
        .unwrap();
    assert_eq!(succinct.wire, populated);

    // Escaped method name New
    let (t, node) = client
        .new_(wire::T { v: "ok".into() }, wire::Node::default())
        .await
        .unwrap();
    assert_eq!(t, wire::T { v: "ok".into() });
    assert_eq!(node, wire::Node::default());

    // Schema error with cause + source()
    let err = client.fail(1000).await.unwrap_err();
    assert!(err.is(&wire::WebrpcError::WIRE_NOT_FOUND));
    assert_eq!(err.kind(), Some(wire::WebrpcErrorKind::WireNotFound));
    assert_eq!(err.http_status, 404);
    assert_eq!(err.cause.as_deref(), Some("item 1000 missing"));
    assert_eq!(
        err.source().map(ToString::to_string).as_deref(),
        Some("item 1000 missing")
    );

    // Unknown 64-bit error code preserved with kind() == None
    let err = client.fail(8_589_934_592).await.unwrap_err();
    assert_eq!(err.code, 8_589_934_592);
    assert_eq!(err.kind(), None);
    assert_eq!(err.cause.as_deref(), Some("code 8589934592"));

    // Async panic inside handler
    let err = client.fail(13).await.unwrap_err();
    assert_eq!(err.kind(), Some(wire::WebrpcErrorKind::WebrpcServerPanic));
    assert_eq!(err.cause.as_deref(), Some("async wire panic"));

    // Sync panic before future returned
    let err = client
        .new_(
            wire::T {
                v: "sync-boom".into(),
            },
            wire::Node::default(),
        )
        .await
        .unwrap_err();
    assert_eq!(err.kind(), Some(wire::WebrpcErrorKind::WebrpcServerPanic));
    assert_eq!(err.cause.as_deref(), Some("sync wire panic"));
}

#[tokio::test(flavor = "multi_thread")]
async fn naming_escaped_identifiers_loopback_and_wire_names() {
    let listener = tokio::net::TcpListener::bind("127.0.0.1:0").await.unwrap();
    let addr = listener.local_addr().unwrap();
    let server = naming::NamingServer::new(NamingApi);
    tokio::spawn(async move {
        loop {
            let Ok((io, _)) = listener.accept().await else {
                break;
            };
            let svc = hyper_util::service::TowerToHyperService::new(server.clone());
            tokio::spawn(async move {
                let _ = hyper::server::conn::http1::Builder::new()
                    .serve_connection(hyper_util::rt::TokioIo::new(io), svc)
                    .await;
            });
        }
    });

    let client = naming::NamingClient::new(format!("http://{addr}"), reqwest::Client::new());
    let (s, b, opt, str_val) = client
        .new_(
            "c".into(),
            "st".into(),
            "se".into(),
            "ty".into(),
            naming::S {
                r#type: "t".into(),
                self_: "s".into(),
                r#gen: "g".into(),
            },
            naming::B {
                r#match: "m".into(),
            },
            naming::Option { v: "o".into() },
            naming::String { v: "str".into() },
        )
        .await
        .unwrap();
    assert_eq!(s.r#type, "t:c");
    assert_eq!(s.self_, "s:se");
    assert_eq!(s.r#gen, "g");
    assert_eq!(b.r#match, "m:st");
    assert_eq!(opt.v, "o:ty");
    assert_eq!(str_val.v, "str:ok");

    // Verify RIDL wire names directly with a raw HTTP POST.
    let raw_req = serde_json::to_vec(&json!({
        "ctx": "C",
        "stream": "ST",
        "self": "SE",
        "type": "TY",
        "s": {"type": "t", "self": "s", "gen": "g"},
        "b": {"match": "m"},
        "opt": {"v": "o"},
        "str": {"v": "str"}
    }))
    .unwrap();
    let resp = reqwest::Client::new()
        .post(format!("http://{addr}/rpc/Naming/New"))
        .header("content-type", "application/json")
        .body(raw_req)
        .send()
        .await
        .unwrap();
    assert_eq!(resp.status(), 200);
    let body: serde_json::Value = serde_json::from_slice(&resp.bytes().await.unwrap()).unwrap();
    assert_eq!(
        body,
        json!({
            "s": {"type": "t:C", "self": "s:SE", "gen": "g"},
            "b": {"match": "m:ST"},
            "opt": {"v": "o:TY"},
            "str": {"v": "str:ok"}
        })
    );
}

struct GenApi;

// A service named gen: the trait is the raw identifier, and the server, the
// client and the route keep the schema name.
impl naming::r#gen for GenApi {
    async fn ping(
        &self,
        _ctx: &naming::RequestContext,
        r#type: String,
    ) -> Result<String, naming::WebrpcError> {
        // A raw identifier can't be inlined in a format string.
        let value = r#type;
        Ok(format!("pong:{value}"))
    }

    // A REST route of the same service.
    async fn pong(
        &self,
        _ctx: &naming::RequestContext,
        r#match: String,
    ) -> Result<String, naming::WebrpcError> {
        let value = r#match;
        Ok(format!("ping:{value}"))
    }
}

#[tokio::test(flavor = "multi_thread")]
async fn service_named_like_a_keyword_loopback() {
    assert_send_sync_unpin::<naming::genServer<GenApi>>();
    assert_send_sync_unpin::<naming::genClient<reqwest::Client>>();

    let listener = tokio::net::TcpListener::bind("127.0.0.1:0").await.unwrap();
    let addr = listener.local_addr().unwrap();
    let server = naming::genServer::new(GenApi);
    tokio::spawn(async move {
        loop {
            let Ok((io, _)) = listener.accept().await else {
                break;
            };
            let svc = hyper_util::service::TowerToHyperService::new(server.clone());
            tokio::spawn(async move {
                let _ = hyper::server::conn::http1::Builder::new()
                    .serve_connection(hyper_util::rt::TokioIo::new(io), svc)
                    .await;
            });
        }
    });

    let client = naming::genClient::new(format!("http://{addr}"), reqwest::Client::new());
    assert_eq!(client.ping("t".into()).await.unwrap(), "pong:t");
    assert_eq!(client.pong("m".into()).await.unwrap(), "ping:m");

    // The route has the service name as the schema writes it.
    let resp = reqwest::Client::new()
        .post(format!("http://{addr}/rpc/gen/Ping"))
        .header("content-type", "application/json")
        .body(r#"{"type":"raw"}"#)
        .send()
        .await
        .unwrap();
    assert_eq!(resp.status(), 200);
    let body: serde_json::Value = serde_json::from_slice(&resp.bytes().await.unwrap()).unwrap();
    assert_eq!(body, json!({"match": "pong:raw"}));
}

#[tokio::test]
async fn deprecated_methods_warn_on_call_and_serve_cleanly() {
    let listener = tokio::net::TcpListener::bind("127.0.0.1:0").await.unwrap();
    let addr = listener.local_addr().unwrap();
    let server = naming::NamingServer::new(NamingApi);
    tokio::spawn(async move {
        loop {
            let Ok((io, _)) = listener.accept().await else {
                break;
            };
            let svc = hyper_util::service::TowerToHyperService::new(server.clone());
            tokio::spawn(async move {
                let _ = hyper::server::conn::http1::Builder::new()
                    .serve_connection(hyper_util::rt::TokioIo::new(io), svc)
                    .await;
            });
        }
    });
    let client = naming::NamingClient::new(format!("http://{addr}"), reqwest::Client::new());

    // #[expect(deprecated)] fails compilation under -D warnings if the
    // generated methods do not emit the deprecated lint.
    #[expect(deprecated)]
    let ok_note = client.old_with_note().await.unwrap();
    assert!(ok_note);

    #[expect(deprecated)]
    let ok_bare = client.old_bare().await.unwrap();
    assert!(ok_bare);
}
