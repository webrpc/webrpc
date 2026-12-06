//! The generated stream server (plan section 3.10), called through handle and
//! read frame by frame.

#[rustfmt::skip]
#[path = "../src/stream_server.gen.rs"]
mod api;

#[rustfmt::skip]
#[path = "../src/dr2_stream_shapes.gen.rs"]
mod dr2;

use std::future::Future;
use std::pin::{Pin, pin};
use std::sync::atomic::{AtomicBool, AtomicUsize, Ordering};
use std::sync::{Arc, Mutex};
use std::task::{Context, Poll, Waker};
use std::time::Duration;

use api::{
    Base64Bytes, KeepAlive, RequestContext, ResponseBody, ServerOptions, Stream,
    StreamCountdownFailWriter, StreamCountdownWriter, StreamFailImmediatelyWriter, StreamKind,
    StreamNode, StreamNullListWriter, StreamPulseWriter, StreamServer, StreamShapesRequest,
    StreamShapesResponse, StreamState, StreamStreamShapesSuccinctWriter, StreamStreamShapesWriter,
    StreamWatchWriter, WatchRequest, WatchResponse, WebrpcError,
};
use bytes::Bytes;
use chrono::{TimeZone, Utc};
use http::{Method, Request, Response, StatusCode};
use http_body::Body;
use http_body_util::{BodyExt, Full};
use serde_json::{Value, json};

/// A request extension that counts its clones.
struct Tracker(Arc<AtomicUsize>);

impl Clone for Tracker {
    fn clone(&self) -> Self {
        self.0.fetch_add(1, Ordering::SeqCst);
        Tracker(Arc::clone(&self.0))
    }
}

/// Sets its flag when dropped.
struct DropGuard(Arc<AtomicBool>);

impl Drop for DropGuard {
    fn drop(&mut self) {
        self.0.store(true, Ordering::SeqCst);
    }
}

#[derive(Default)]
struct Service {
    /// Counts the sends that returned, for "backpressure".
    sent: Arc<AtomicUsize>,
    /// Set when the "drop" handler is dropped.
    dropped: Arc<AtomicBool>,
    /// The writer "stash" keeps after it returns.
    stash: Arc<Mutex<Option<StreamWatchWriter>>>,
}

fn node(id: u32) -> StreamNode {
    StreamNode {
        id,
        parent: None,
        next: None,
    }
}

fn shape_item(i: u32) -> StreamShapesResponse {
    if i.is_multiple_of(2) {
        StreamShapesResponse {
            kind: StreamKind::Warn,
            state: Some(StreamState::Open),
            data: Base64Bytes(vec![0x00, 0x01, 0xfe, 0xff]),
            opt_data: Some(Base64Bytes(vec![0x42])),
            node: StreamNode {
                id: i + 1,
                parent: Some(Box::new(node(100))),
                next: Some(Box::new(node(101))),
            },
            opt_node: Some(node(200)),
            tags: vec!["t1".into(), "t2".into()],
            note: Some("present".into()),
        }
    } else {
        StreamShapesResponse {
            kind: StreamKind::Error,
            data: Base64Bytes(vec![]),
            node: node(i + 1),
            ..StreamShapesResponse::default()
        }
    }
}

impl Stream for Service {
    async fn countdown(
        &self,
        _ctx: &RequestContext,
        from: u32,
        mut stream: StreamCountdownWriter,
    ) -> Result<(), WebrpcError> {
        for n in (1..=from).rev() {
            let at = Utc.with_ymd_and_hms(2026, 1, 1, 0, 0, n).unwrap();
            stream.send(n, at).await?;
        }
        Ok(())
    }

    async fn watch(
        &self,
        ctx: &RequestContext,
        req: WatchRequest,
        mut stream: StreamWatchWriter,
    ) -> Result<(), WebrpcError> {
        let item = |seq| WatchResponse {
            key: req.key.clone(),
            seq,
        };
        match req.key.as_str() {
            "backpressure" => {
                for seq in 1..=req.count {
                    stream.send(&item(seq)).await?;
                    self.sent.fetch_add(1, Ordering::SeqCst);
                }
            }
            "keepalive" => {
                stream.send(&item(1)).await?;
                tokio::time::sleep(Duration::from_millis(130)).await;
                stream.send(&item(2)).await?;
            }
            "drop" => {
                let _guard = DropGuard(Arc::clone(&self.dropped));
                stream.send(&item(1)).await?;
                std::future::pending::<()>().await;
            }
            "stash" => {
                stream.send(&item(1)).await?;
                *self.stash.lock().unwrap() = Some(stream);
            }
            "hook" => {
                // Keep the writer for the error hook, and fail without an item.
                *self.stash.lock().unwrap() = Some(stream);
                return Err(WebrpcError::WEBRPC_ENDPOINT.with_cause("hook"));
            }
            "ext" => {
                // The clones of the request's extension seen by the method.
                let tracker = ctx.extensions().get::<Tracker>().unwrap();
                let clones = tracker.0.load(Ordering::SeqCst);
                stream
                    .send(&WatchResponse {
                        key: "ext".into(),
                        seq: u32::try_from(clones).unwrap(),
                    })
                    .await?;
            }
            "header" => {
                let value = ctx.headers()["x-test"].to_str().unwrap().to_string();
                stream.send(&WatchResponse { key: value, seq: 0 }).await?;
            }
            _ => {
                for seq in 1..=req.count {
                    stream.send(&item(seq)).await?;
                }
            }
        }
        Ok(())
    }

    async fn countdown_fail(
        &self,
        _ctx: &RequestContext,
        from: u32,
        mut stream: StreamCountdownFailWriter,
    ) -> Result<(), WebrpcError> {
        stream.send(from).await?;
        Err(WebrpcError::COUNTDOWN_FAILED.with_cause(format!("failed after {from}")))
    }

    async fn pulse(
        &self,
        _ctx: &RequestContext,
        count: u32,
        mut stream: StreamPulseWriter,
    ) -> Result<(), WebrpcError> {
        for i in 0..count {
            if i == 2 {
                panic!("pulse {i}");
            }
            stream.send().await?;
        }
        Ok(())
    }

    async fn fail_immediately(
        &self,
        _ctx: &RequestContext,
        _stream: StreamFailImmediatelyWriter,
    ) -> Result<(), WebrpcError> {
        Err(WebrpcError::IMMEDIATE_FAIL.with_cause("failed before first item"))
    }

    async fn null_list(
        &self,
        _ctx: &RequestContext,
        mut stream: StreamNullListWriter,
    ) -> Result<(), WebrpcError> {
        stream.send(&[]).await?;
        stream.send(&["a".to_owned(), "b".to_owned()]).await
    }

    async fn stream_shapes(
        &self,
        _ctx: &RequestContext,
        count: u32,
        mut stream: StreamStreamShapesWriter,
    ) -> Result<(), WebrpcError> {
        for i in 0..count {
            let item = shape_item(i);
            stream
                .send(
                    item.kind,
                    item.state,
                    &item.data,
                    item.opt_data.as_ref(),
                    &item.node,
                    item.opt_node.as_ref(),
                    item.note.as_deref(),
                )
                .await?;
        }
        Ok(())
    }

    async fn stream_shapes_succinct(
        &self,
        _ctx: &RequestContext,
        req: StreamShapesRequest,
        mut stream: StreamStreamShapesSuccinctWriter,
    ) -> Result<(), WebrpcError> {
        for i in 0..req.count {
            stream.send(&shape_item(i)).await?;
        }
        Ok(())
    }
}

fn request(method: &str, body: &'static str) -> Request<Full<Bytes>> {
    Request::builder()
        .method(Method::POST)
        .uri(format!("/rpc/Stream/{method}"))
        .header("content-type", "application/json")
        .header("x-test", "from the request")
        .body(Full::new(Bytes::from_static(body.as_bytes())))
        .unwrap()
}

async fn open(
    server: &StreamServer<Service>,
    method: &str,
    body: &'static str,
) -> Response<ResponseBody> {
    let response = server.handle(request(method, body)).await;
    assert_eq!(response.status(), StatusCode::OK);
    response
}

/// Every line of a body, in order, until it ends.
async fn lines(mut body: ResponseBody) -> Vec<String> {
    let mut lines = Vec::new();
    while let Some(frame) = body.frame().await {
        let data = frame.unwrap().into_data().unwrap();
        lines.push(String::from_utf8(data.to_vec()).unwrap());
    }
    assert!(body.is_end_stream());
    lines
}

/// The next line of a body.
async fn next_line(body: &mut ResponseBody) -> Option<String> {
    let frame = body.frame().await?;
    Some(String::from_utf8(frame.unwrap().into_data().unwrap().to_vec()).unwrap())
}

fn json_line(line: &str) -> Value {
    assert!(line.ends_with('\n'), "{line:?}");
    assert_eq!(line.matches('\n').count(), 1, "{line:?}");
    serde_json::from_str(line).unwrap()
}

/// Polls body once without waiting.
fn poll_once(body: &mut ResponseBody) -> Poll<Option<Bytes>> {
    let mut cx = Context::from_waker(Waker::noop());
    Pin::new(body)
        .poll_frame(&mut cx)
        .map(|frame| frame.map(|frame| frame.unwrap().into_data().unwrap()))
}

#[tokio::test]
async fn items() {
    let server = StreamServer::new(Service::default());
    let response = open(&server, "Countdown", r#"{"from":2}"#).await;
    let headers = response.headers();
    assert_eq!(headers["content-type"], "application/x-ndjson");
    assert_eq!(headers["cache-control"], "no-store");
    assert_eq!(headers["x-content-type-options"], "nosniff");
    assert_eq!(headers["webrpc"], api::WEBRPC_HEADER_VALUE);
    assert!(!headers.contains_key("connection"));
    assert!(!headers.contains_key("content-length"));
    // The initial line, then one object per item.
    assert_eq!(
        lines(response.into_body()).await,
        [
            "\n",
            "{\"n\":2,\"at\":\"2026-01-01T00:00:02Z\"}\n",
            "{\"n\":1,\"at\":\"2026-01-01T00:00:01Z\"}\n",
        ]
    );

    // A succinct item is the struct itself; no outputs is {}; an empty stream
    // is the initial line alone.
    let response = open(&server, "Watch", r#"{"key":"k","count":2}"#).await;
    assert_eq!(
        lines(response.into_body()).await,
        [
            "\n",
            "{\"key\":\"k\",\"seq\":1}\n",
            "{\"key\":\"k\",\"seq\":2}\n"
        ]
    );
    let response = open(&server, "Pulse", r#"{"count":2}"#).await;
    assert_eq!(lines(response.into_body()).await, ["\n", "{}\n", "{}\n"]);
    let response = open(&server, "Countdown", r#"{"from":0}"#).await;
    assert_eq!(lines(response.into_body()).await, ["\n"]);
    // The method reads the request.
    let response = open(&server, "Watch", r#"{"key":"header","count":0}"#).await;
    assert_eq!(
        lines(response.into_body()).await[1],
        "{\"key\":\"from the request\",\"seq\":0}\n"
    );
}

#[tokio::test]
async fn shapes() {
    let server = StreamServer::new(Service::default());
    let even = json!({"kind": "Warn", "state": "Open", "data": "AAH+/w==", "optData": "Qg==", "node": {"id": 1, "parent": {"id": 100, "parent": null}, "next": {"id": 101, "parent": null}}, "optNode": {"id": 200, "parent": null}, "note": "present"});
    let odd = json!({"kind": "Error", "data": "", "node": {"id": 2, "parent": null}});
    let response = open(&server, "StreamShapes", r#"{"count":2}"#).await;
    let got = lines(response.into_body()).await;
    assert_eq!(got.len(), 3);
    assert_eq!(json_line(&got[1]), even);
    assert_eq!(json_line(&got[2]), odd);

    let response = open(&server, "StreamShapesSuccinct", r#"{"count":2}"#).await;
    let got = lines(response.into_body()).await;
    let mut even = even;
    even["tags"] = json!(["t1", "t2"]);
    let mut odd = odd;
    odd["tags"] = json!([]);
    assert_eq!(json_line(&got[1]), even);
    assert_eq!(json_line(&got[2]), odd);

    let response = open(&server, "NullList", "{}").await;
    assert_eq!(
        lines(response.into_body()).await,
        ["\n", "{\"items\":[]}\n", "{\"items\":[\"a\",\"b\"]}\n"]
    );
}

fn counting_server(errors: &Arc<AtomicUsize>) -> StreamServer<Service> {
    let seen = Arc::clone(errors);
    StreamServer::new(Service::default()).with_options(ServerOptions {
        on_error: Some(Arc::new(move |ctx: &RequestContext, _err: &WebrpcError| {
            assert!(ctx.uri().path().starts_with("/rpc/Stream/"));
            seen.fetch_add(1, Ordering::SeqCst);
        })),
        ..ServerOptions::default()
    })
}

#[tokio::test]
async fn errors() {
    let errors = Arc::new(AtomicUsize::new(0));
    let server = counting_server(&errors);

    // An error before the first item: the initial line, then the error line.
    let got = lines(open(&server, "FailImmediately", "null").await.into_body()).await;
    assert_eq!(got.len(), 2);
    assert_eq!(got[0], "\n");
    assert_eq!(
        json_line(&got[1]),
        json!({"webrpcError": {"error": "ImmediateFail", "code": 1001, "msg": "immediate fail", "cause": "failed before first item", "status": 400}})
    );
    assert_eq!(errors.load(Ordering::SeqCst), 1);

    // An error mid-stream: the items sent, then the error line, last.
    let got = lines(
        open(&server, "CountdownFail", r#"{"from":5}"#)
            .await
            .into_body(),
    )
    .await;
    assert_eq!(got[..2], ["\n", "{\"n\":5}\n"]);
    assert_eq!(
        json_line(&got[2]),
        json!({"webrpcError": {"error": "CountdownFailed", "code": 1000, "msg": "countdown failed", "cause": "failed after 5", "status": 500}})
    );
    assert_eq!(got.len(), 3);
    assert_eq!(errors.load(Ordering::SeqCst), 2);

    // A panic after the headers is a terminal error line.
    let got = lines(open(&server, "Pulse", r#"{"count":5}"#).await.into_body()).await;
    assert_eq!(got[..3], ["\n", "{}\n", "{}\n"]);
    assert_eq!(
        json_line(&got[3]),
        json!({"webrpcError": {"error": "WebrpcServerPanic", "code": -6, "msg": "server panic", "cause": "pulse 2", "status": 500}})
    );
    assert_eq!(got.len(), 4);
    assert_eq!(errors.load(Ordering::SeqCst), 3);

    // Errors before the stream starts are JSON error responses.
    let response = server
        .handle(
            Request::builder()
                .method(Method::GET)
                .uri("/rpc/Stream/Countdown")
                .body(Full::new(Bytes::new()))
                .unwrap(),
        )
        .await;
    assert_eq!(response.status(), StatusCode::METHOD_NOT_ALLOWED);
    assert_eq!(response.headers()["content-type"], "application/json");
    let response = server.handle(request("Countdown", r#"{"from":"x"}"#)).await;
    assert_eq!(response.status(), StatusCode::BAD_REQUEST);
    assert_eq!(response.headers()["content-type"], "application/json");
    let body = response.into_body().collect().await.unwrap().to_bytes();
    let err: Value = serde_json::from_slice(&body).unwrap();
    assert_eq!(err["error"], "WebrpcBadRequest");
    assert_eq!(errors.load(Ordering::SeqCst), 5);
}

#[tokio::test]
async fn keep_alive() {
    let server = StreamServer::new(Service::default()).with_options(ServerOptions {
        keep_alive: Some(KeepAlive {
            interval: Duration::from_millis(50),
            sleep: Arc::new(|interval| Box::pin(tokio::time::sleep(interval))),
        }),
        ..ServerOptions::default()
    });
    let mut body = open(&server, "Watch", r#"{"key":"keepalive","count":0}"#)
        .await
        .into_body();
    assert_eq!(next_line(&mut body).await.unwrap(), "\n");
    assert_eq!(
        next_line(&mut body).await.unwrap(),
        "{\"key\":\"keepalive\",\"seq\":1}\n"
    );
    // The method waits 130 ms between its items: about two keep-alive lines.
    let mut blanks = 0;
    let last = loop {
        let line = next_line(&mut body).await.unwrap();
        if line != "\n" {
            break line;
        }
        blanks += 1;
    };
    assert!((1..=3).contains(&blanks), "{blanks} keep-alive lines");
    assert_eq!(last, "{\"key\":\"keepalive\",\"seq\":2}\n");
    // Nothing after the end, however long the body is polled.
    assert_eq!(next_line(&mut body).await, None);
    tokio::time::sleep(Duration::from_millis(120)).await;
    assert_eq!(poll_once(&mut body), Poll::Ready(None));
    assert!(body.is_end_stream());

    // Without KeepAlive only the initial line is blank.
    let server = StreamServer::new(Service::default());
    let response = open(&server, "Watch", r#"{"key":"keepalive","count":0}"#).await;
    assert_eq!(
        lines(response.into_body()).await,
        [
            "\n",
            "{\"key\":\"keepalive\",\"seq\":1}\n",
            "{\"key\":\"keepalive\",\"seq\":2}\n",
        ]
    );
}

#[tokio::test]
async fn send_waits_for_the_previous_item() {
    let service = Service::default();
    let sent = Arc::clone(&service.sent);
    let server = StreamServer::new(service);
    let mut body = open(&server, "Watch", r#"{"key":"backpressure","count":3}"#)
        .await
        .into_body();
    // Headers do not run the method.
    assert_eq!(sent.load(Ordering::SeqCst), 0);
    assert_eq!(
        poll_once(&mut body),
        Poll::Ready(Some(Bytes::from_static(b"\n")))
    );
    assert_eq!(sent.load(Ordering::SeqCst), 0);
    // The first send returns once its item is queued; the second waits until
    // the body has taken the first.
    for seq in 1..=3 {
        let Poll::Ready(Some(item)) = poll_once(&mut body) else {
            panic!("item {seq} not ready");
        };
        assert_eq!(
            item,
            format!("{{\"key\":\"backpressure\",\"seq\":{seq}}}\n")
        );
        assert_eq!(sent.load(Ordering::SeqCst), seq);
    }
    assert_eq!(poll_once(&mut body), Poll::Ready(None));
}

#[tokio::test]
async fn dropping_the_body_drops_the_method() {
    let service = Service::default();
    let dropped = Arc::clone(&service.dropped);
    let server = StreamServer::new(service);
    let mut body = open(&server, "Watch", r#"{"key":"drop","count":0}"#)
        .await
        .into_body();
    assert_eq!(
        poll_once(&mut body),
        Poll::Ready(Some(Bytes::from_static(b"\n")))
    );
    assert_eq!(
        poll_once(&mut body),
        Poll::Ready(Some(Bytes::from_static(b"{\"key\":\"drop\",\"seq\":1}\n")))
    );
    assert_eq!(poll_once(&mut body), Poll::Pending);
    assert!(!dropped.load(Ordering::SeqCst));
    drop(body);
    assert!(dropped.load(Ordering::SeqCst));
}

#[tokio::test]
async fn send_after_the_end() {
    let service = Service::default();
    let stash = Arc::clone(&service.stash);
    let server = StreamServer::new(service);
    let response = open(&server, "Watch", r#"{"key":"stash","count":0}"#).await;
    assert_eq!(
        lines(response.into_body()).await,
        ["\n", "{\"key\":\"stash\",\"seq\":1}\n"]
    );
    let mut stream = stash.lock().unwrap().take().unwrap();
    let item = WatchResponse::default();
    let mut send = pin!(stream.send(&item));
    let mut cx = Context::from_waker(Waker::noop());
    let Poll::Ready(Err(err)) = send.as_mut().poll(&mut cx) else {
        panic!("send after the end did not fail");
    };
    assert_eq!(err.code, WebrpcError::WEBRPC_STREAM_FINISHED.code);
}

#[tokio::test]
async fn hook_runs_after_the_writer_closes() {
    let service = Service::default();
    let stash = Arc::clone(&service.stash);
    let hook_send = Arc::new(Mutex::new(None));
    let seen = Arc::clone(&hook_send);
    let server = StreamServer::new(service).with_options(ServerOptions {
        on_error: Some(Arc::new(
            move |_ctx: &RequestContext, _err: &WebrpcError| {
                // A send from the hook, with the writer the method kept.
                let mut stream = stash.lock().unwrap().take().unwrap();
                let item = WatchResponse::default();
                let mut send = pin!(stream.send(&item));
                let mut cx = Context::from_waker(Waker::noop());
                *seen.lock().unwrap() = Some(send.as_mut().poll(&mut cx));
            },
        )),
        ..ServerOptions::default()
    });
    let got = lines(
        open(&server, "Watch", r#"{"key":"hook","count":0}"#)
            .await
            .into_body(),
    )
    .await;
    assert_eq!(got.len(), 2, "{got:?}");
    assert_eq!(got[0], "\n");
    assert_eq!(json_line(&got[1])["webrpcError"]["cause"], "hook");
    let Some(Poll::Ready(Err(err))) = hook_send.lock().unwrap().take() else {
        panic!("the hook's send did not fail at once");
    };
    assert_eq!(err.code, WebrpcError::WEBRPC_STREAM_FINISHED.code);
}

#[tokio::test]
async fn busy_stream_still_pings() {
    let server = StreamServer::new(Service::default()).with_options(ServerOptions {
        keep_alive: Some(KeepAlive {
            interval: Duration::from_millis(1),
            sleep: Arc::new(|interval| Box::pin(tokio::time::sleep(interval))),
        }),
        ..ServerOptions::default()
    });
    let mut body = open(&server, "Watch", r#"{"key":"busy","count":20}"#)
        .await
        .into_body();
    assert_eq!(next_line(&mut body).await.unwrap(), "\n");
    assert_eq!(
        next_line(&mut body).await.unwrap(),
        "{\"key\":\"busy\",\"seq\":1}\n"
    );
    // The method is always ready to send: a due keep-alive still goes out.
    tokio::time::sleep(Duration::from_millis(20)).await;
    let mut blanks = 0;
    let mut seq = 1;
    while let Some(line) = next_line(&mut body).await {
        if line == "\n" {
            blanks += 1;
            continue;
        }
        seq += 1;
        assert_eq!(line, format!("{{\"key\":\"busy\",\"seq\":{seq}}}\n"));
    }
    assert_eq!(seq, 20);
    assert!(blanks >= 1, "no keep-alive line among the items");
}

#[tokio::test]
async fn the_method_gets_the_original_context() {
    let clones = Arc::new(AtomicUsize::new(0));
    let server = StreamServer::new(Service::default());
    let mut request = request("Watch", r#"{"key":"ext","count":0}"#);
    request
        .extensions_mut()
        .insert(Tracker(Arc::clone(&clones)));
    let got = lines(server.handle(request).await.into_body()).await;
    assert_eq!(got[1], "{\"key\":\"ext\",\"seq\":0}\n");
    assert_eq!(clones.load(Ordering::SeqCst), 0);
}

#[test]
fn marker_traits() {
    fn assert_send_sync_unpin<T: Send + Sync + Unpin>() {}
    assert_send_sync_unpin::<ResponseBody>();
    assert_send_sync_unpin::<StreamServer<Service>>();
    assert_send_sync_unpin::<StreamWatchWriter>();
}

/// Dr2Stream (dr2-stream-shapes.json): succinct streams of a scalar and of
/// no outputs.
struct Dr2Service;

impl dr2::Dr2Stream for Dr2Service {
    async fn scalar_stream(
        &self,
        _ctx: &dr2::RequestContext,
        mut stream: dr2::Dr2StreamScalarStreamWriter,
    ) -> Result<(), dr2::WebrpcError> {
        for val in [42, 0, -7, i64::MAX] {
            stream.send(val).await?;
        }
        Err(dr2::WebrpcError::WEBRPC_ENDPOINT.with_cause("after the scalars"))
    }

    async fn empty_succinct_stream(
        &self,
        _ctx: &dr2::RequestContext,
        mut stream: dr2::Dr2StreamEmptySuccinctStreamWriter,
    ) -> Result<(), dr2::WebrpcError> {
        stream.send().await?;
        stream.send().await
    }
}

/// Every line of a Dr2Stream method's body.
async fn dr2_lines(method: &str) -> Vec<String> {
    let request = Request::builder()
        .method(Method::POST)
        .uri(format!("/rpc/Dr2Stream/{method}"))
        .header("content-type", "application/json")
        .body(Full::new(Bytes::from_static(b"{}")))
        .unwrap();
    let response = dr2::Dr2StreamServer::new(Dr2Service).handle(request).await;
    assert_eq!(response.status(), StatusCode::OK);
    let mut body = response.into_body();
    let mut lines = Vec::new();
    while let Some(frame) = body.frame().await {
        lines.push(String::from_utf8(frame.unwrap().into_data().unwrap().to_vec()).unwrap());
    }
    lines
}

#[tokio::test]
async fn succinct_scalar_and_empty_lines() {
    // A succinct scalar is written as is, not wrapped in an object.
    assert_eq!(
        dr2_lines("ScalarStream").await,
        [
            "\n",
            "42\n",
            "0\n",
            "-7\n",
            "9223372036854775807\n",
            "{\"webrpcError\":{\"error\":\"WebrpcEndpoint\",\"code\":0,\"msg\":\"endpoint error\",\"cause\":\"after the scalars\",\"status\":400}}\n",
        ]
    );
    // A succinct method without outputs sends {} as a method without outputs does.
    assert_eq!(
        dr2_lines("EmptySuccinctStream").await,
        ["\n", "{}\n", "{}\n"]
    );
}

#[test]
fn server_stream_types_implement_debug() {
    struct NoDebug;
    fn assert_debug<T: std::fmt::Debug>() {}
    assert_debug::<api::RequestContext>();
    assert_debug::<api::ServerOptions>();
    assert_debug::<api::KeepAlive>();
    assert_debug::<api::ResponseBody>();
    assert_debug::<api::StreamServer<NoDebug>>();
    assert_debug::<api::StreamCountdownWriter>();

    let opts = api::ServerOptions {
        keep_alive: Some(api::KeepAlive {
            interval: Duration::from_secs(5),
            sleep: Arc::new(|d| Box::pin(tokio::time::sleep(d))),
        }),
        ..api::ServerOptions::default()
    };
    let s = format!("{opts:?}");
    assert!(s.contains("ServerOptions"), "{s}");
    assert!(s.contains("KeepAlive"), "{s}");
    assert!(s.contains(".."), "{s}");
}
