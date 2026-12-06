//! Every method of stream.ridl, generated with -client -server into one file
//! (src/stream.gen.rs): the Rust client against the Rust server, in process
//! and over TCP.

use std::future::Future;
use std::sync::Arc;
use std::sync::atomic::{AtomicBool, AtomicUsize, Ordering};
use std::time::Duration;

use chrono::{DateTime, TimeDelta, TimeZone, Utc};

#[rustfmt::skip]
#[path = "../src/stream.gen.rs"]
mod api;

#[rustfmt::skip]
#[path = "../src/dr2_stream_shapes.gen.rs"]
mod dr2;

use api::{
    Base64Bytes, KeepAlive, RequestContext, ServerOptions, Stream, StreamClient,
    StreamCountdownFailWriter, StreamCountdownWriter, StreamFailImmediatelyWriter, StreamKind,
    StreamNode, StreamNullListWriter, StreamPulseWriter, StreamServer, StreamShapesRequest,
    StreamShapesResponse, StreamState, StreamStreamShapesSuccinctWriter, StreamStreamShapesWriter,
    StreamWatchWriter, WatchRequest, WatchResponse, WebrpcError,
};

fn countdown_at(n: u32) -> DateTime<Utc> {
    Utc.with_ymd_and_hms(2026, 1, 1, 0, 0, 0).unwrap() + TimeDelta::seconds(i64::from(n))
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
            state: None,
            data: Base64Bytes(vec![]),
            opt_data: None,
            node: node(i + 1),
            opt_node: None,
            tags: vec![],
            note: None,
        }
    }
}

/// Sets its flag when dropped.
struct DropGuard(Arc<AtomicBool>);

impl Drop for DropGuard {
    fn drop(&mut self) {
        self.0.store(true, Ordering::SeqCst);
    }
}

/// Pulse(PANIC_PULSE) sends one item, then panics.
const PANIC_PULSE: u32 = 99;

#[derive(Default)]
struct StreamService {
    /// Set when the Watch method with key "drop" is dropped.
    dropped: Arc<AtomicBool>,
    /// The sends that returned, for the Watch method with key "count".
    sent: Arc<AtomicUsize>,
}

impl Stream for StreamService {
    async fn countdown(
        &self,
        _ctx: &RequestContext,
        from: u32,
        mut stream: StreamCountdownWriter,
    ) -> Result<(), WebrpcError> {
        for n in (1..=from).rev() {
            stream.send(n, countdown_at(n)).await?;
        }
        Ok(())
    }

    async fn watch(
        &self,
        _ctx: &RequestContext,
        req: WatchRequest,
        mut stream: StreamWatchWriter,
    ) -> Result<(), WebrpcError> {
        let _guard = (req.key == "drop").then(|| DropGuard(Arc::clone(&self.dropped)));
        for seq in 1..=req.count {
            if req.key == "slow" {
                tokio::time::sleep(Duration::from_millis(60)).await;
            }
            stream
                .send(&WatchResponse {
                    key: req.key.clone(),
                    seq,
                })
                .await?;
            if req.key == "count" {
                self.sent.fetch_add(1, Ordering::SeqCst);
            }
        }
        if req.key == "drop" {
            std::future::pending::<()>().await;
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
        if count == PANIC_PULSE {
            stream.send().await?;
            panic!("pulse panic");
        }
        for _ in 0..count {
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

/// Calls the server's handle directly: the client reads the server's body.
struct InProcess {
    server: StreamServer<StreamService>,
}

impl api::Transport for InProcess {
    type ResponseBody = api::ResponseBody;

    fn send(
        &self,
        request: http::Request<api::RequestBody>,
    ) -> impl Future<Output = Result<http::Response<Self::ResponseBody>, api::BoxError>> + Send
    {
        let server = self.server.clone();
        async move { Ok(server.handle(request).await) }
    }
}

fn keep_alive(interval: Duration) -> ServerOptions {
    ServerOptions {
        keep_alive: Some(KeepAlive {
            interval,
            sleep: Arc::new(|interval| Box::pin(tokio::time::sleep(interval))),
        }),
        ..ServerOptions::default()
    }
}

async fn serve(server: StreamServer<StreamService>) -> std::net::SocketAddr {
    let listener = tokio::net::TcpListener::bind("127.0.0.1:0").await.unwrap();
    let addr = listener.local_addr().unwrap();
    tokio::spawn(async move {
        while let Ok((io, _)) = listener.accept().await {
            let svc = hyper_util::service::TowerToHyperService::new(server.clone());
            tokio::spawn(async move {
                let _ = hyper::server::conn::http1::Builder::new()
                    .serve_connection(hyper_util::rt::TokioIo::new(io), svc)
                    .await;
            });
        }
    });
    addr
}

/// Every method of the Stream service, read to the end.
async fn every_method<T: api::Transport>(client: &StreamClient<T>) {
    // Countdown: multiple outputs.
    let mut stream = client.countdown(3).await.unwrap();
    for n in [3, 2, 1] {
        assert_eq!(stream.next().await.unwrap().unwrap(), (n, countdown_at(n)));
    }
    assert!(stream.next().await.is_none());

    // An empty stream.
    let mut stream = client.countdown(0).await.unwrap();
    assert!(stream.next().await.is_none());

    // Watch: succinct.
    let mut stream = client
        .watch(&WatchRequest {
            key: "alpha".into(),
            count: 2,
        })
        .await
        .unwrap();
    for seq in [1, 2] {
        let item = stream.next().await.unwrap().unwrap();
        assert_eq!((item.key.as_str(), item.seq), ("alpha", seq));
    }
    assert!(stream.next().await.is_none());

    // CountdownFail: an error after an item, then the end.
    let mut stream = client.countdown_fail(5).await.unwrap();
    assert_eq!(stream.next().await.unwrap().unwrap(), 5);
    let err = stream.next().await.unwrap().unwrap_err();
    assert_eq!(err.code, WebrpcError::COUNTDOWN_FAILED.code);
    assert_eq!(err.cause.as_deref(), Some("failed after 5"));
    assert!(stream.next().await.is_none());

    // Pulse: no outputs.
    let mut stream = client.pulse(3).await.unwrap();
    for _ in 0..3 {
        stream.next().await.unwrap().unwrap();
    }
    assert!(stream.next().await.is_none());

    // Pulse: a panic after an item is the last error.
    let mut stream = client.pulse(PANIC_PULSE).await.unwrap();
    stream.next().await.unwrap().unwrap();
    let err = stream.next().await.unwrap().unwrap_err();
    assert_eq!(err.code, WebrpcError::WEBRPC_SERVER_PANIC.code);
    assert_eq!(err.cause.as_deref(), Some("pulse panic"));
    assert!(stream.next().await.is_none());

    // FailImmediately: an error before the first item.
    let mut stream = client.fail_immediately().await.unwrap();
    let err = stream.next().await.unwrap().unwrap_err();
    assert_eq!(err.code, WebrpcError::IMMEDIATE_FAIL.code);
    assert_eq!(err.cause.as_deref(), Some("failed before first item"));
    assert!(stream.next().await.is_none());

    // NullList.
    let mut stream = client.null_list().await.unwrap();
    assert!(stream.next().await.unwrap().unwrap().is_empty());
    assert_eq!(stream.next().await.unwrap().unwrap(), ["a", "b"]);
    assert!(stream.next().await.is_none());

    // StreamShapes: every output of each item comes back as sent.
    let mut stream = client.stream_shapes(2).await.unwrap();
    for i in 0..2 {
        let want = shape_item(i);
        let (kind, state, data, opt_data, node, opt_node, note) =
            stream.next().await.unwrap().unwrap();
        assert_eq!(kind, want.kind);
        assert_eq!(state, want.state);
        assert_eq!(data.as_slice(), want.data.as_slice());
        assert_eq!(
            opt_data.as_ref().map(|b| b.as_slice()),
            want.opt_data.as_ref().map(|b| b.as_slice())
        );
        assert_eq!(format!("{node:?}"), format!("{:?}", want.node));
        assert_eq!(format!("{opt_node:?}"), format!("{:?}", want.opt_node));
        assert_eq!(note, want.note);
    }
    assert!(stream.next().await.is_none());

    // StreamShapesSuccinct: the whole struct comes back as sent.
    let mut stream = client
        .stream_shapes_succinct(&StreamShapesRequest { count: 2 })
        .await
        .unwrap();
    for i in 0..2 {
        let item = stream.next().await.unwrap().unwrap();
        assert_eq!(format!("{item:?}"), format!("{:?}", shape_item(i)));
    }
    assert!(stream.next().await.is_none());
}

#[tokio::test]
async fn in_process() {
    let server = StreamServer::new(StreamService::default());
    let client = StreamClient::new("http://loopback", InProcess { server });
    every_method(&client).await;
}

#[tokio::test]
async fn in_process_send_waits_for_next() {
    // In process nothing buffers ahead: a send returns only once the client
    // has taken the item before it.
    let service = StreamService::default();
    let sent = Arc::clone(&service.sent);
    let client = StreamClient::new(
        "http://loopback",
        InProcess {
            server: StreamServer::new(service),
        },
    );
    let mut stream = client
        .watch(&WatchRequest {
            key: "count".into(),
            count: 3,
        })
        .await
        .unwrap();
    assert_eq!(sent.load(Ordering::SeqCst), 0);
    for seq in 1..=3 {
        assert_eq!(stream.next().await.unwrap().unwrap().seq, seq);
        assert_eq!(sent.load(Ordering::SeqCst), seq as usize);
    }
    assert!(stream.next().await.is_none());
    assert_eq!(sent.load(Ordering::SeqCst), 3);
}

#[tokio::test(flavor = "multi_thread")]
async fn over_tcp_with_keep_alive() {
    // Keep-alive lines between and before items are skipped by the client.
    let server = StreamServer::new(StreamService::default())
        .with_options(keep_alive(Duration::from_millis(10)));
    let addr = serve(server).await;
    let client = StreamClient::new(format!("http://{addr}"), reqwest::Client::new());
    every_method(&client).await;

    let mut stream = client
        .watch(&WatchRequest {
            key: "slow".into(),
            count: 3,
        })
        .await
        .unwrap();
    for seq in 1..=3 {
        assert_eq!(stream.next().await.unwrap().unwrap().seq, seq);
    }
    assert!(stream.next().await.is_none());
}

#[tokio::test(flavor = "multi_thread")]
async fn dropping_the_reader_drops_the_method() {
    let service = StreamService::default();
    let dropped = Arc::clone(&service.dropped);
    let addr = serve(StreamServer::new(service)).await;
    let client = StreamClient::new(format!("http://{addr}"), reqwest::Client::new());
    let mut stream = client
        .watch(&WatchRequest {
            key: "drop".into(),
            count: 1,
        })
        .await
        .unwrap();
    assert_eq!(stream.next().await.unwrap().unwrap().seq, 1);
    assert!(!dropped.load(Ordering::SeqCst));
    // The reader's connection closes, hyper drops the response body, and with
    // it the method waiting forever. The client stays usable.
    drop(stream);
    let mut waited = 0;
    while !dropped.load(Ordering::SeqCst) {
        assert!(waited < 200, "the method was not dropped within 2 s");
        tokio::time::sleep(Duration::from_millis(10)).await;
        waited += 1;
    }
    let mut stream = client.countdown(0).await.unwrap();
    assert!(stream.next().await.is_none());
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

struct Dr2InProcess {
    server: dr2::Dr2StreamServer<Dr2Service>,
}

impl dr2::Transport for Dr2InProcess {
    type ResponseBody = dr2::ResponseBody;

    fn send(
        &self,
        request: http::Request<dr2::RequestBody>,
    ) -> impl Future<Output = Result<http::Response<Self::ResponseBody>, dr2::BoxError>> + Send
    {
        let server = self.server.clone();
        async move { Ok(server.handle(request).await) }
    }
}

async fn dr2_methods<T: dr2::Transport>(client: &dr2::Dr2StreamClient<T>) {
    let mut stream = client.scalar_stream().await.unwrap();
    for val in [42, 0, -7, i64::MAX] {
        assert_eq!(stream.next().await.unwrap().unwrap(), val);
    }
    let err = stream.next().await.unwrap().unwrap_err();
    assert_eq!(err.code, dr2::WebrpcError::WEBRPC_ENDPOINT.code);
    assert_eq!(err.cause.as_deref(), Some("after the scalars"));
    assert!(stream.next().await.is_none());

    let mut stream = client.empty_succinct_stream().await.unwrap();
    stream.next().await.unwrap().unwrap();
    stream.next().await.unwrap().unwrap();
    assert!(stream.next().await.is_none());
}

#[tokio::test(flavor = "multi_thread")]
async fn succinct_scalar_and_empty_streams() {
    let server = dr2::Dr2StreamServer::new(Dr2Service);
    dr2_methods(&dr2::Dr2StreamClient::new(
        "http://loopback",
        Dr2InProcess {
            server: server.clone(),
        },
    ))
    .await;

    let listener = tokio::net::TcpListener::bind("127.0.0.1:0").await.unwrap();
    let addr = listener.local_addr().unwrap();
    tokio::spawn(async move {
        while let Ok((io, _)) = listener.accept().await {
            let svc = hyper_util::service::TowerToHyperService::new(server.clone());
            tokio::spawn(async move {
                let _ = hyper::server::conn::http1::Builder::new()
                    .serve_connection(hyper_util::rt::TokioIo::new(io), svc)
                    .await;
            });
        }
    });
    dr2_methods(&dr2::Dr2StreamClient::new(
        format!("http://{addr}"),
        reqwest::Client::new(),
    ))
    .await;
}
