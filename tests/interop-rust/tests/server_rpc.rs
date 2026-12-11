//! Tests of the generated server, calling `handle` directly (plan section 3.6).

#[rustfmt::skip]
#[path = "../src/server_rpc.gen.rs"]
mod api;

use std::pin::Pin;
use std::sync::Arc;
use std::sync::atomic::{AtomicUsize, Ordering};
use std::task::{Context, Poll};

use api::{
    EchoRequest, EchoResponse, Item, RequestContext, ResponseBody, ServerOptions, ServerRpc,
    ServerRpcServer, WebrpcError,
};
use bytes::Bytes;
use http::{HeaderMap, Method, Request, StatusCode};
use http_body_util::{BodyExt, Full};
use serde_json::{Value, json};

struct Service;

impl ServerRpc for Service {
    async fn ping(&self, _ctx: &RequestContext) -> Result<(), WebrpcError> {
        Ok(())
    }

    async fn echo(
        &self,
        _ctx: &RequestContext,
        req: EchoRequest,
    ) -> Result<EchoResponse, WebrpcError> {
        Ok(EchoResponse {
            id: req.id,
            tags: req.tags,
        })
    }

    async fn multi(
        &self,
        _ctx: &RequestContext,
        item: Item,
        n: Option<i64>,
    ) -> Result<(String, Item, Option<i64>), WebrpcError> {
        Ok((item.name.clone(), item, n))
    }

    async fn one(&self, ctx: &RequestContext, s: String) -> Result<String, WebrpcError> {
        let agent = ctx
            .headers()
            .get("user-agent")
            .and_then(|v| v.to_str().ok())
            .unwrap_or("");
        Ok(format!("{s} {} {} {agent}", ctx.method(), ctx.uri().path()))
    }

    async fn new_(
        &self,
        _ctx: &RequestContext,
        ctx_: String,
        stream_: String,
    ) -> Result<String, WebrpcError> {
        Ok(format!("{ctx_}/{stream_}"))
    }

    // Panics before it returns its future when early is set, otherwise inside it.
    #[allow(clippy::manual_async_fn)]
    fn panic(
        &self,
        _ctx: &RequestContext,
        early: bool,
    ) -> impl Future<Output = Result<(), WebrpcError>> + Send {
        if early {
            panic!("early panic");
        }
        async { panic!("{}", String::from("late panic")) }
    }

    async fn fail(&self, _ctx: &RequestContext, code: i64) -> Result<(), WebrpcError> {
        Err(match code {
            0 => WebrpcError::WEBRPC_ENDPOINT.with_cause("internal error"),
            1 => WebrpcError::new(1, "Teapot", "teapot", 418),
            _ => WebrpcError::new(code, "Unknown", "invalid status", 0),
        })
    }
}

struct Reply {
    status: StatusCode,
    headers: HeaderMap,
    body: Bytes,
}

impl Reply {
    fn json(&self) -> Value {
        serde_json::from_slice(&self.body).unwrap_or_else(|err| panic!("{err}: {:?}", self.body))
    }

    fn assert_error(&self, status: u16, name: &str, cause: &str) {
        assert_eq!(self.status.as_u16(), status, "{:?}", self.body);
        let err = self.json();
        assert_eq!(err["error"], name, "{err}");
        assert_eq!(err["status"], status, "{err}");
        assert_eq!(err["cause"], cause, "{err}");
        assert_eq!(self.headers["content-type"], "application/json");
        assert_eq!(self.headers["webrpc"], api::WEBRPC_HEADER_VALUE);
    }
}

fn request(
    method: Method,
    path: &str,
    content_type: Option<&str>,
    body: &'static [u8],
) -> Request<Full<Bytes>> {
    let mut builder = Request::builder().method(method).uri(path);
    if let Some(content_type) = content_type {
        builder = builder.header("content-type", content_type);
    }
    builder.body(Full::new(Bytes::from_static(body))).unwrap()
}

async fn send<B>(server: &ServerRpcServer<Service>, request: Request<B>) -> Reply
where
    B: http_body::Body<Data = Bytes> + Send + 'static,
    B::Error: Into<api::BoxError>,
{
    let response = server.handle(request).await;
    let (parts, body) = response.into_parts();
    Reply {
        status: parts.status,
        headers: parts.headers,
        body: body.collect().await.unwrap().to_bytes(),
    }
}

async fn post(server: &ServerRpcServer<Service>, path: &str, body: &'static [u8]) -> Reply {
    send(
        server,
        request(Method::POST, path, Some("application/json"), body),
    )
    .await
}

fn server() -> ServerRpcServer<Service> {
    ServerRpcServer::new(Service)
}

#[tokio::test]
async fn success_responses() {
    let server = server();

    let reply = post(&server, "/rpc/ServerRpc/Ping", b"{}").await;
    assert_eq!(reply.status, StatusCode::OK);
    assert_eq!(reply.headers["content-type"], "application/json");
    assert_eq!(reply.headers["webrpc"], api::WEBRPC_HEADER_VALUE);
    assert_eq!(&reply.body[..], b"{}");

    // One key per output; an optional output that is None is omitted.
    let reply = post(
        &server,
        "/rpc/ServerRpc/Multi",
        br#"{"item":{"name":"a","labels":{"k":"v"}},"n":7}"#,
    )
    .await;
    assert_eq!(
        reply.json(),
        json!({"name": "a", "item": {"name": "a", "labels": {"k": "v"}}, "n": 7})
    );
    let reply = post(&server, "/rpc/ServerRpc/Multi", br#"{"item":null}"#).await;
    assert_eq!(
        reply.json(),
        json!({"name": "", "item": {"name": "", "labels": {}}})
    );

    let reply = post(&server, "/rpc/ServerRpc/One", br#"{"s":"hi"}"#).await;
    assert_eq!(reply.json(), json!({"s": "hi POST /rpc/ServerRpc/One "}));

    // A succinct method answers with the struct itself.
    let reply = post(&server, "/rpc/ServerRpc/Echo", br#"{"id":5,"tags":["x"]}"#).await;
    assert_eq!(reply.json(), json!({"id": 5, "tags": ["x"]}));

    // Escaped names keep their RIDL names on the wire.
    let reply = post(
        &server,
        "/rpc/ServerRpc/New",
        br#"{"ctx":"a","stream":"b"}"#,
    )
    .await;
    assert_eq!(reply.json(), json!({"out": "a/b"}));
}

#[tokio::test]
async fn bad_route() {
    let reply = post(&server(), "/rpc/ServerRpc/Nope", b"{}").await;
    reply.assert_error(
        404,
        "WebrpcBadRoute",
        "no webrpc method defined for path /rpc/ServerRpc/Nope",
    );
    // The path must match exactly.
    let reply = post(&server(), "/rpc/ServerRpc/Ping/", b"{}").await;
    reply.assert_error(
        404,
        "WebrpcBadRoute",
        "no webrpc method defined for path /rpc/ServerRpc/Ping/",
    );
}

#[tokio::test]
async fn bad_method() {
    let reply = send(
        &server(),
        request(
            Method::GET,
            "/rpc/ServerRpc/Ping",
            Some("application/json"),
            b"",
        ),
    )
    .await;
    reply.assert_error(
        405,
        "WebrpcBadMethod",
        "unsupported HTTP method GET (only POST is allowed)",
    );
    assert_eq!(reply.headers["allow"], "POST");
}

#[tokio::test]
async fn content_type() {
    let server = server();
    let reply = send(
        &server,
        request(
            Method::POST,
            "/rpc/ServerRpc/Ping",
            Some("text/plain"),
            b"{}",
        ),
    )
    .await;
    reply.assert_error(
        400,
        "WebrpcBadRequest",
        r#"unsupported Content-Type "text/plain" (only application/json is allowed)"#,
    );
    let reply = send(
        &server,
        request(Method::POST, "/rpc/ServerRpc/Ping", None, b"{}"),
    )
    .await;
    reply.assert_error(
        400,
        "WebrpcBadRequest",
        r#"unsupported Content-Type "" (only application/json is allowed)"#,
    );

    // Parameters are ignored, and the media type is compared without case.
    let reply = send(
        &server,
        request(
            Method::POST,
            "/rpc/ServerRpc/Ping",
            Some(" Application/JSON ; charset=utf-8"),
            b"{}",
        ),
    )
    .await;
    assert_eq!(reply.status, StatusCode::OK);
}

#[tokio::test]
async fn request_body() {
    let server = server();
    let reply = post(&server, "/rpc/ServerRpc/One", b"{").await;
    assert_eq!(reply.status, StatusCode::BAD_REQUEST);
    let cause = reply.json()["cause"].as_str().unwrap().to_owned();
    assert!(
        cause.starts_with("failed to unmarshal request data: "),
        "{cause}"
    );

    // A missing required argument and a wrong type are errors.
    for body in [&b"{}"[..], br#"{"s":1}"#, br#"{"s":null}"#] {
        let reply = send(
            &server,
            request(
                Method::POST,
                "/rpc/ServerRpc/One",
                Some("application/json"),
                body,
            ),
        )
        .await;
        assert_eq!(reply.status, StatusCode::BAD_REQUEST, "{body:?}");
    }

    // A method without inputs never reads the body: Go clients send null there.
    for body in [&b"null"[..], b"garbage", b""] {
        let reply = send(
            &server,
            request(
                Method::POST,
                "/rpc/ServerRpc/Ping",
                Some("application/json"),
                body,
            ),
        )
        .await;
        assert_eq!(reply.status, StatusCode::OK, "{body:?}");
    }

    // A succinct request sent as null is the default request.
    let reply = post(&server, "/rpc/ServerRpc/Echo", b"null").await;
    assert_eq!(reply.json(), json!({"id": 0, "tags": []}));
}

#[tokio::test]
async fn decoder_message_in_the_cause_is_cut() {
    // serde quotes a bad string whole; the cause holds the first 200
    // characters of its message and the length of the whole one (#743).
    let long = "\u{e9}".repeat(1000);
    let body = json!({"id": long, "tags": []}).to_string().into_bytes();
    let reply = post(&server(), "/rpc/ServerRpc/Echo", body.leak()).await;
    assert_eq!(reply.status, StatusCode::BAD_REQUEST);
    let cause = reply.json()["cause"].as_str().unwrap().to_owned();
    let rest = cause
        .strip_prefix("failed to unmarshal request data: invalid type: string \"")
        .unwrap_or_else(|| panic!("{cause}"));
    let (excerpt, marker) = rest.split_once('\u{2026}').unwrap();
    assert_eq!(excerpt.chars().count(), 200 - 22, "{cause}");
    // The total counts characters: a byte count would be about twice as large.
    assert_eq!(marker, " (1059 chars)", "{cause}");
}

#[tokio::test]
async fn body_limit() {
    let options = ServerOptions::default().max_body_size(10);
    let server = server().with_options(options);

    // {"s":"12"} is 10 bytes: at the limit.
    let reply = post(&server, "/rpc/ServerRpc/One", br#"{"s":"12"}"#).await;
    assert_eq!(reply.status, StatusCode::OK, "{:?}", reply.body);

    let reply = post(&server, "/rpc/ServerRpc/One", br#"{"s":"123"}"#).await;
    assert_eq!(reply.status, StatusCode::BAD_REQUEST);
    let cause = reply.json()["cause"].as_str().unwrap().to_owned();
    assert!(
        cause.starts_with("failed to read request data: "),
        "{cause}"
    );

    // A method without inputs is not limited, as it reads nothing.
    let reply = post(
        &server,
        "/rpc/ServerRpc/Ping",
        br#"{"padding":"0123456789"}"#,
    )
    .await;
    assert_eq!(reply.status, StatusCode::OK);
}

#[tokio::test]
async fn handler_errors() {
    let server = server();
    let reply = post(&server, "/rpc/ServerRpc/Fail", br#"{"code":0}"#).await;
    reply.assert_error(400, "WebrpcEndpoint", "internal error");
    assert_eq!(
        reply.json(),
        json!({"error": "WebrpcEndpoint", "code": 0, "msg": "endpoint error", "cause": "internal error", "status": 400})
    );

    let reply = post(&server, "/rpc/ServerRpc/Fail", br#"{"code":1}"#).await;
    assert_eq!(reply.status.as_u16(), 418);
    assert_eq!(
        reply.json(),
        json!({"error": "Teapot", "code": 1, "msg": "teapot", "status": 418})
    );

    // An error status that is not a valid HTTP status is sent as 500.
    let reply = post(&server, "/rpc/ServerRpc/Fail", br#"{"code":4294967296}"#).await;
    assert_eq!(reply.status, StatusCode::INTERNAL_SERVER_ERROR);
    assert_eq!(reply.json()["code"], 4294967296_i64);
}

#[tokio::test]
async fn panics() {
    let server = server();
    let reply = post(&server, "/rpc/ServerRpc/Panic", br#"{"early":false}"#).await;
    reply.assert_error(500, "WebrpcServerPanic", "late panic");
    let reply = post(&server, "/rpc/ServerRpc/Panic", br#"{"early":true}"#).await;
    reply.assert_error(500, "WebrpcServerPanic", "early panic");
}

#[tokio::test]
async fn on_error_is_called_once_per_error() {
    let calls = Arc::new(AtomicUsize::new(0));
    let seen = Arc::clone(&calls);
    let options = ServerOptions::default().on_error(move |ctx, err| {
        assert!(ctx.uri().path().starts_with("/rpc/"));
        assert!(err.code != 0 || err.cause.is_some());
        seen.fetch_add(1, Ordering::SeqCst);
    });
    let server = server().with_options(options);

    post(&server, "/rpc/ServerRpc/Ping", b"{}").await;
    assert_eq!(calls.load(Ordering::SeqCst), 0);
    post(&server, "/rpc/ServerRpc/Nope", b"{}").await;
    post(&server, "/rpc/ServerRpc/One", b"{").await;
    post(&server, "/rpc/ServerRpc/Fail", br#"{"code":0}"#).await;
    post(&server, "/rpc/ServerRpc/Panic", br#"{"early":true}"#).await;
    send(
        &server,
        request(Method::GET, "/rpc/ServerRpc/Ping", None, b""),
    )
    .await;
    assert_eq!(calls.load(Ordering::SeqCst), 5);
}

/// A request body that is not Unpin.
struct PinnedBody {
    data: Option<Bytes>,
    _pin: std::marker::PhantomPinned,
}

impl http_body::Body for PinnedBody {
    type Data = Bytes;
    type Error = std::convert::Infallible;

    fn poll_frame(
        self: Pin<&mut Self>,
        _cx: &mut Context<'_>,
    ) -> Poll<Option<Result<http_body::Frame<Bytes>, Self::Error>>> {
        // SAFETY: data is never pinned; only the PhantomPinned marker is structurally pinned.
        let data = unsafe { &mut self.get_unchecked_mut().data };
        Poll::Ready(data.take().map(|data| Ok(http_body::Frame::data(data))))
    }
}

#[tokio::test]
async fn request_body_need_not_be_unpin() {
    let body = PinnedBody {
        data: Some(Bytes::from_static(br#"{"s":"x"}"#)),
        _pin: std::marker::PhantomPinned,
    };
    let request = Request::builder()
        .method(Method::POST)
        .uri("/rpc/ServerRpc/One")
        .header("content-type", "application/json")
        .body(body)
        .unwrap();
    let reply = send(&server(), request).await;
    assert_eq!(reply.status, StatusCode::OK, "{:?}", reply.body);
}

#[test]
fn marker_traits() {
    fn assert_send_sync_unpin<T: Send + Sync + Unpin>() {}
    assert_send_sync_unpin::<ResponseBody>();
    assert_send_sync_unpin::<ServerRpcServer<Service>>();

    fn assert_send<T: Send>(_: &T) {}
    let server = server();
    assert_send(&server.handle(request(Method::POST, "/rpc/ServerRpc/Ping", None, b"")));
}

#[tokio::test]
async fn mounts_in_axum() {
    use tower_service::Service as _;

    let mut router = axum::Router::new().route_service("/rpc/ServerRpc/{*method}", server());
    let request = Request::builder()
        .method(Method::POST)
        .uri("/rpc/ServerRpc/Echo")
        .header("content-type", "application/json")
        .body(axum::body::Body::from(r#"{"id":1,"tags":null}"#))
        .unwrap();
    std::future::poll_fn(|cx| {
        <axum::Router as tower_service::Service<Request<axum::body::Body>>>::poll_ready(
            &mut router,
            cx,
        )
    })
    .await
    .unwrap();
    let response = router.call(request).await.unwrap();
    assert_eq!(response.status(), StatusCode::OK);
    let body = response.into_body().collect().await.unwrap().to_bytes();
    assert_eq!(
        serde_json::from_slice::<Value>(&body).unwrap(),
        json!({"id": 1, "tags": []})
    );
}

#[tokio::test]
async fn request_context_debug_does_not_leak_headers_or_query() {
    let seen = Arc::new(std::sync::Mutex::new(String::new()));
    let seen_hook = seen.clone();
    let srv = ServerRpcServer::new(Service).with_options(ServerOptions {
        on_error: Some(Arc::new(move |ctx, _err| {
            *seen_hook.lock().unwrap() = format!("{ctx:?}");
        })),
        ..ServerOptions::default()
    });
    let req = Request::builder()
        .method(Method::POST)
        .uri("/rpc/ServerRpc/NoSuchMethod?token=SECRET_QUERY")
        .header("authorization", "Bearer SECRET_AUTH")
        .body(Full::new(Bytes::new()))
        .unwrap();
    let _ = srv.handle(req).await;
    let dbg = seen.lock().unwrap().clone();
    assert!(dbg.contains("RequestContext"), "{dbg}");
    assert!(dbg.contains("POST"), "{dbg}");
    assert!(
        !dbg.contains("SECRET_AUTH"),
        "Debug leaked Authorization header: {dbg}"
    );
    assert!(
        !dbg.contains("SECRET_QUERY"),
        "Debug leaked query token: {dbg}"
    );
}

// A service method is a plain async function: call it without a server.
#[tokio::test]
async fn method_without_a_server() {
    let (parts, ()) = Request::builder()
        .method(Method::POST)
        .uri("/rpc/ServerRpc/One")
        .header("user-agent", "unit")
        .body(())
        .unwrap()
        .into_parts();
    let ctx = RequestContext::from(parts);
    let got = Service.one(&ctx, "hi".to_owned()).await.unwrap();
    assert_eq!(got, "hi POST /rpc/ServerRpc/One unit");
}
