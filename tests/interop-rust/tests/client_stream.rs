use std::collections::VecDeque;
use std::error::Error as StdError;
use std::future::Future;
use std::marker::PhantomPinned;
use std::pin::Pin;
use std::sync::Mutex;
use std::task::{Context, Poll};

use bytes::Bytes;
use http::{HeaderMap, HeaderValue, StatusCode};
use http_body::{Body, Frame};
use http_body_util::BodyExt;

#[rustfmt::skip]
#[path = "../src/stream_client.gen.rs"]
mod api;

#[rustfmt::skip]
#[path = "../src/dr2_file_shapes.gen.rs"]
mod dr2_files;

#[rustfmt::skip]
#[path = "../src/dr2_stream_shapes.gen.rs"]
mod dr2_stream;

fn assert_send_sync_unpin<T: Send + Sync + Unpin>() {}

#[derive(Debug)]
struct StreamTestError(String);

impl std::fmt::Display for StreamTestError {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.write_str(&self.0)
    }
}

impl StdError for StreamTestError {}

enum ScriptItem {
    Data(Bytes),
    Trailers,
    Err(String),
}

/// A scripted, deliberately `!Unpin` HTTP response body to verify both
/// chunk-by-chunk framing and non-`Unpin` `ResponseBody` compatibility.
struct ScriptBody {
    items: VecDeque<ScriptItem>,
    _pinned: PhantomPinned,
}

impl ScriptBody {
    fn new(items: Vec<ScriptItem>) -> Self {
        Self {
            items: items.into(),
            _pinned: PhantomPinned,
        }
    }
}

impl Body for ScriptBody {
    type Data = Bytes;
    type Error = StreamTestError;

    fn poll_frame(
        self: Pin<&mut Self>,
        _cx: &mut Context<'_>,
    ) -> Poll<Option<Result<Frame<Self::Data>, Self::Error>>> {
        // SAFETY: `items` is never structurally pinned; only `_pinned` makes Self !Unpin.
        let this = unsafe { self.get_unchecked_mut() };
        match this.items.pop_front() {
            None => Poll::Ready(None),
            Some(ScriptItem::Data(b)) => Poll::Ready(Some(Ok(Frame::data(b)))),
            Some(ScriptItem::Trailers) => {
                let mut map = HeaderMap::new();
                map.insert("x-trailer", HeaderValue::from_static("ignored"));
                Poll::Ready(Some(Ok(Frame::trailers(map))))
            }
            Some(ScriptItem::Err(msg)) => Poll::Ready(Some(Err(StreamTestError(msg)))),
        }
    }
}

struct CapturedRequest {
    method: http::Method,
    uri: http::Uri,
    headers: HeaderMap,
    body: Bytes,
}

struct ScriptTransport {
    status: StatusCode,
    items: Mutex<Option<Vec<ScriptItem>>>,
    captured: Mutex<Option<CapturedRequest>>,
}

impl ScriptTransport {
    fn ok(items: Vec<ScriptItem>) -> Self {
        Self {
            status: StatusCode::OK,
            items: Mutex::new(Some(items)),
            captured: Mutex::new(None),
        }
    }

    fn with_status(status: StatusCode, body: &'static [u8]) -> Self {
        Self {
            status,
            items: Mutex::new(Some(vec![ScriptItem::Data(Bytes::from_static(body))])),
            captured: Mutex::new(None),
        }
    }

    fn take_captured(&self) -> CapturedRequest {
        self.captured
            .lock()
            .unwrap()
            .take()
            .expect("request not captured")
    }
}

impl api::Transport for ScriptTransport {
    type ResponseBody = ScriptBody;

    fn send(
        &self,
        request: http::Request<api::RequestBody>,
    ) -> impl Future<Output = Result<http::Response<Self::ResponseBody>, api::BoxError>> + Send
    {
        let status = self.status;
        let items = self.items.lock().unwrap().take().unwrap_or_default();
        async move {
            let (parts, body) = request.into_parts();
            let collected = body.collect().await?.to_bytes();
            *self.captured.lock().unwrap() = Some(CapturedRequest {
                method: parts.method,
                uri: parts.uri,
                headers: parts.headers,
                body: collected,
            });
            let resp = http::Response::builder()
                .status(status)
                .header(http::header::CONTENT_TYPE, "application/x-ndjson")
                .body(ScriptBody::new(items))?;
            Ok(resp)
        }
    }
}

fn data(s: &'static str) -> ScriptItem {
    ScriptItem::Data(Bytes::from_static(s.as_bytes()))
}

#[test]
fn stream_reader_marker_traits() {
    // Even though ScriptBody is !Unpin, the generated reader is Send + Sync + Unpin.
    assert_send_sync_unpin::<api::StreamCountdownReader<ScriptBody>>();
    assert_send_sync_unpin::<api::StreamPulseReader<ScriptBody>>();
    assert_send_sync_unpin::<api::StreamStreamShapesReader<ScriptBody>>();
    assert_send_sync_unpin::<api::StreamStreamShapesSuccinctReader<ScriptBody>>();
}

#[tokio::test]
async fn fragmented_coalesced_keepalive_and_request_headers() {
    let transport = ScriptTransport::ok(vec![
        data("\n"),                            // initial ping
        data(""),                              // empty chunk
        data("{\"n\":3,\"at\":"),              // split line part 1
        ScriptItem::Trailers,                  // ignored trailer frame
        data("\"2026-01-01T00:00:03Z\"}\n\n"), // split line part 2 + keep-alive
        data(
            "{\"n\":2,\"at\":\"2026-01-01T00:00:02Z\"}\n{\"n\":1,\"at\":\"2026-01-01T00:00:01Z\"}\n\n",
        ), // coalesced + trailing keep-alive
    ]);
    let client = api::StreamClient::new("http://stream.test/", transport);
    let mut reader = client.countdown(3).await.expect("open countdown");

    let (n, at) = reader.next().await.unwrap().unwrap();
    assert_eq!(n, 3);
    assert_eq!(at.to_rfc3339(), "2026-01-01T00:00:03+00:00");

    let (n, _) = reader.next().await.unwrap().unwrap();
    assert_eq!(n, 2);

    let (n, _) = reader.next().await.unwrap().unwrap();
    assert_eq!(n, 1);

    assert!(reader.next().await.is_none());
    assert!(reader.next().await.is_none());
}

#[tokio::test]
async fn reader_is_a_stream() {
    let transport = ScriptTransport::ok(vec![data(
        "\n{\"n\":2,\"at\":\"2026-01-01T00:00:02Z\"}\n{\"n\":1,\"at\":\"2026-01-01T00:00:01Z\"}\n",
    )]);
    let client = api::StreamClient::new("http://stream.test/", transport);
    let mut reader = client.countdown(2).await.expect("open countdown");
    let mut seen = Vec::new();
    while let Some(item) =
        std::future::poll_fn(|cx| futures_core::Stream::poll_next(Pin::new(&mut reader), cx)).await
    {
        seen.push(item.unwrap().0);
    }
    assert_eq!(seen, [2, 1]);
}

#[tokio::test]
async fn request_wire_format_for_args_and_zero_args() {
    let transport = ScriptTransport::ok(vec![data("\n")]);
    let client = api::StreamClient::new("http://stream.test", transport);
    let mut reader = client.countdown(3).await.expect("open");
    assert!(reader.next().await.is_none());

    // Zero-argument stream method sends {}.
    let transport2 = ScriptTransport::ok(vec![data("\n")]);
    let client2 = api::StreamClient::new("http://stream.test", transport2);
    let mut reader2 = client2.fail_immediately().await.expect("open");
    assert!(reader2.next().await.is_none());

    // Capture check via shared transport wrapper.
    struct RefTransport<'a>(&'a ScriptTransport);
    impl api::Transport for RefTransport<'_> {
        type ResponseBody = ScriptBody;
        fn send(
            &self,
            request: http::Request<api::RequestBody>,
        ) -> impl Future<Output = Result<http::Response<Self::ResponseBody>, api::BoxError>> + Send
        {
            self.0.send(request)
        }
    }

    let raw = ScriptTransport::ok(vec![data("\n")]);
    let c = api::StreamClient::new("http://stream.test", RefTransport(&raw));
    let _ = c.fail_immediately().await.expect("open");
    let req = raw.take_captured();
    assert_eq!(req.method, http::Method::POST);
    assert_eq!(req.uri.path(), "/rpc/Stream/FailImmediately");
    assert_eq!(
        req.headers.get(http::header::CONTENT_TYPE).unwrap(),
        "application/json"
    );
    assert_eq!(
        req.headers.get(api::WEBRPC_HEADER).unwrap(),
        api::WEBRPC_HEADER_VALUE
    );
    assert_eq!(&req.body[..], b"{}");
}

#[tokio::test]
async fn null_required_list_is_accepted() {
    let transport = ScriptTransport::ok(vec![
        data("\n"),
        data("{\"items\":null}\n"),
        data("{\"items\":[\"x\",\"y\"]}\n"),
    ]);
    let client = api::StreamClient::new("http://stream.test", transport);
    let mut reader = client.null_list().await.expect("open");

    assert_eq!(reader.next().await.unwrap().unwrap(), Vec::<String>::new());
    assert_eq!(
        reader.next().await.unwrap().unwrap(),
        vec!["x".to_string(), "y".to_string()]
    );
    assert!(reader.next().await.is_none());
}

#[tokio::test]
async fn missing_required_output_and_duplicate_key_fail_with_bad_response() {
    // Missing required output `at`.
    let transport = ScriptTransport::ok(vec![
        data("{\"n\":1}\n"),
        data("{\"n\":2,\"at\":\"2026-01-01T00:00:02Z\"}\n"),
    ]);
    let client = api::StreamClient::new("http://stream.test", transport);
    let mut reader = client.countdown(2).await.expect("open");

    let err = reader.next().await.unwrap().unwrap_err();
    assert_eq!(err.code, api::WebrpcError::WEBRPC_BAD_RESPONSE.code);
    assert!(
        err.cause
            .as_deref()
            .unwrap_or("")
            .starts_with("reading stream: "),
        "unexpected cause: {:?}",
        err.cause
    );
    assert!(reader.next().await.is_none());

    // Duplicate key `n` in an item.
    let transport = ScriptTransport::ok(vec![data(
        "{\"n\":1,\"n\":2,\"at\":\"2026-01-01T00:00:01Z\"}\n",
    )]);
    let client = api::StreamClient::new("http://stream.test", transport);
    let mut reader = client.countdown(2).await.expect("open");

    let err = reader.next().await.unwrap().unwrap_err();
    assert_eq!(err.code, api::WebrpcError::WEBRPC_BAD_RESPONSE.code);
    assert!(
        err.cause
            .as_deref()
            .unwrap_or("")
            .contains("duplicate field"),
        "unexpected cause: {:?}",
        err.cause
    );
    assert!(reader.next().await.is_none());
}

#[tokio::test]
async fn decoder_message_in_the_cause_is_cut() {
    // serde quotes a bad string whole; the cause holds the first 200
    // characters of its message and the length of the whole one (#743).
    let line = format!(
        "{{\"n\":\"{}\",\"at\":\"2026-01-01T00:00:01Z\"}}\n",
        "\u{e9}".repeat(1000)
    );
    let transport = ScriptTransport::ok(vec![data(line.leak())]);
    let client = api::StreamClient::new("http://stream.test", transport);
    let mut reader = client.countdown(1).await.expect("open");
    let err = reader.next().await.unwrap().unwrap_err();
    assert_eq!(err.code, api::WebrpcError::WEBRPC_BAD_RESPONSE.code);
    let cause = err.cause.unwrap();
    let rest = cause
        .strip_prefix("reading stream: invalid type: string \"")
        .unwrap_or_else(|| panic!("{cause}"));
    let (excerpt, marker) = rest.split_once('\u{2026}').unwrap();
    assert_eq!(excerpt.chars().count(), 200 - 22, "{cause}");
    // The total counts characters: a byte count would be about twice as large.
    assert_eq!(marker, " (1059 chars)", "{cause}");
}

#[tokio::test]
async fn malformed_and_duplicate_webrpc_error_probe_failures() {
    // Even on a zero-output stream (Pulse), {"webrpcError":"invalid"} must fail
    // with WEBRPC_BAD_RESPONSE and NEVER become an empty Ok(()) item.
    let transport =
        ScriptTransport::ok(vec![data("{\"webrpcError\":\"invalid\"}\n"), data("{}\n")]);
    let client = api::StreamClient::new("http://stream.test", transport);
    let mut reader = client.pulse(1).await.expect("open");

    let err = reader.next().await.unwrap().unwrap_err();
    assert_eq!(err.code, api::WebrpcError::WEBRPC_BAD_RESPONSE.code);
    assert!(
        err.cause
            .as_deref()
            .unwrap_or("")
            .starts_with("reading stream: "),
        "unexpected cause: {:?}",
        err.cause
    );
    assert!(reader.next().await.is_none());

    // Two `webrpcError` keys must fail with WEBRPC_BAD_RESPONSE, then None.
    let dup = concat!(
        "{\"webrpcError\":{\"name\":\"CountdownFailed\",\"code\":1000,\"msg\":\"m\",\"status\":500},",
        "\"webrpcError\":{\"name\":\"CountdownFailed\",\"code\":1000,\"msg\":\"m\",\"status\":500}}\n"
    );
    let transport = ScriptTransport::ok(vec![data(dup), data("{}\n")]);
    let client = api::StreamClient::new("http://stream.test", transport);
    let mut reader = client.pulse(1).await.expect("open");

    let err = reader.next().await.unwrap().unwrap_err();
    assert_eq!(err.code, api::WebrpcError::WEBRPC_BAD_RESPONSE.code);
    assert!(
        err.cause
            .as_deref()
            .unwrap_or("")
            .contains("duplicate field"),
        "unexpected cause: {:?}",
        err.cause
    );
    assert!(reader.next().await.is_none());

    // Non-object non-null line (array / number) fails probe.
    let transport = ScriptTransport::ok(vec![data("123\n")]);
    let client = api::StreamClient::new("http://stream.test", transport);
    let mut reader = client.pulse(1).await.expect("open");
    let err = reader.next().await.unwrap().unwrap_err();
    assert_eq!(err.code, api::WebrpcError::WEBRPC_BAD_RESPONSE.code);
    assert!(reader.next().await.is_none());
}

#[tokio::test]
async fn immediate_and_midstream_error_lines_end_stream() {
    // Immediate error line.
    let err_line = "{\"webrpcError\":{\"name\":\"ImmediateFail\",\"code\":1001,\"msg\":\"immediate fail\",\"cause\":\"boom\",\"status\":400}}\n";
    let transport = ScriptTransport::ok(vec![
        data("\n"),
        data(err_line),
        data("{\"n\":99}\n"), // must never be read after error
    ]);
    let client = api::StreamClient::new("http://stream.test", transport);
    let mut reader = client.fail_immediately().await.expect("open");

    let err = reader.next().await.unwrap().unwrap_err();
    assert_eq!(err.code, api::WebrpcError::IMMEDIATE_FAIL.code);
    assert_eq!(err.cause.as_deref(), Some("boom"));
    assert_eq!(
        err.source().map(ToString::to_string).as_deref(),
        Some("boom")
    );
    assert!(reader.next().await.is_none());

    // Mid-stream error line.
    let mid_err = "{\"webrpcError\":{\"name\":\"CountdownFailed\",\"code\":1000,\"msg\":\"countdown failed\",\"cause\":\"after 5\",\"status\":500}}\n";
    let transport = ScriptTransport::ok(vec![
        data("{\"n\":5}\n"),
        data(mid_err),
        data("{\"n\":4}\n"),
    ]);
    let client = api::StreamClient::new("http://stream.test", transport);
    let mut reader = client.countdown_fail(5).await.expect("open");

    assert_eq!(reader.next().await.unwrap().unwrap(), 5);
    let err = reader.next().await.unwrap().unwrap_err();
    assert_eq!(err.code, api::WebrpcError::COUNTDOWN_FAILED.code);
    assert_eq!(err.cause.as_deref(), Some("after 5"));
    assert!(reader.next().await.is_none());
}

#[tokio::test]
async fn truncated_eof_and_body_error_return_stream_lost_then_none() {
    // End inside a line (no trailing '\n').
    let transport = ScriptTransport::ok(vec![data("{\"n\":1}\n"), data("{\"n\":2}")]);
    let client = api::StreamClient::new("http://stream.test", transport);
    let mut reader = client.countdown_fail(1).await.expect("open");

    assert_eq!(reader.next().await.unwrap().unwrap(), 1);
    let err = reader.next().await.unwrap().unwrap_err();
    assert_eq!(err.code, api::WebrpcError::WEBRPC_STREAM_LOST.code);
    assert!(reader.next().await.is_none());

    // Body error mid-stream.
    let transport = ScriptTransport::ok(vec![
        data("{\"n\":1}\n"),
        ScriptItem::Err("connection reset".into()),
    ]);
    let client = api::StreamClient::new("http://stream.test", transport);
    let mut reader = client.countdown_fail(1).await.expect("open");

    assert_eq!(reader.next().await.unwrap().unwrap(), 1);
    let err = reader.next().await.unwrap().unwrap_err();
    assert_eq!(err.code, api::WebrpcError::WEBRPC_STREAM_LOST.code);
    assert!(
        err.cause
            .as_deref()
            .unwrap_or("")
            .contains("connection reset"),
        "unexpected cause: {:?}",
        err.cause
    );
    assert!(reader.next().await.is_none());
}

#[tokio::test]
async fn non_2xx_status_returns_error_before_stream() {
    let body = br#"{"name":"ImmediateFail","code":1001,"msg":"immediate fail","cause":"pre-stream","status":400}"#;
    let transport = ScriptTransport::with_status(StatusCode::BAD_REQUEST, body);
    let client = api::StreamClient::new("http://stream.test", transport);

    let err = match client.fail_immediately().await {
        Ok(_) => panic!("expected non-2xx error"),
        Err(err) => err,
    };
    assert_eq!(err.code, api::WebrpcError::IMMEDIATE_FAIL.code);
    assert_eq!(err.cause.as_deref(), Some("pre-stream"));
    assert_eq!(
        err.source().map(ToString::to_string).as_deref(),
        Some("pre-stream")
    );
}

// Go writes "" for an enum that was never set, when it is string-backed or has
// no member with the value 0: a stream item reads it as the first member.
#[tokio::test]
async fn empty_enum_strings_in_stream_items_are_the_first_member() {
    let transport = ScriptTransport::ok(vec![
        data("{\"kind\":\"\",\"state\":\"\",\"data\":\"\",\"node\":{\"id\":0,\"parent\":null}}\n"),
        data("{\"kind\":\"\",\"data\":\"\",\"node\":{\"id\":0,\"parent\":null}}\n"),
        data("{\"kind\":\"info\",\"data\":\"\",\"node\":{\"id\":0,\"parent\":null}}\n"),
    ]);
    let client = api::StreamClient::new("http://stream.test", transport);
    let mut reader = client.stream_shapes(3).await.expect("open");

    let (kind, state, ..) = reader.next().await.unwrap().unwrap();
    assert_eq!(kind, api::StreamKind::Info);
    assert_eq!(state, Some(api::StreamState::Open));
    let (kind, state, ..) = reader.next().await.unwrap().unwrap();
    assert_eq!(kind, api::StreamKind::Info);
    assert_eq!(state, None);
    // Any other unknown string is still an error.
    let err = reader.next().await.unwrap().unwrap_err();
    assert_eq!(err.code, api::WebrpcError::WEBRPC_BAD_RESPONSE.code);
    assert!(reader.next().await.is_none());

    let transport = ScriptTransport::ok(vec![data(
        "{\"kind\":\"\",\"state\":\"\",\"data\":\"\",\"node\":{\"id\":0,\"parent\":null},\"tags\":[]}\n",
    )]);
    let client = api::StreamClient::new("http://stream.test", transport);
    let mut reader = client
        .stream_shapes_succinct(&api::StreamShapeQuery { count: 1 })
        .await
        .expect("open");
    let item = reader.next().await.unwrap().unwrap();
    assert_eq!(item.kind, api::StreamKind::Info);
    assert_eq!(item.state, Some(api::StreamState::Open));
    assert!(reader.next().await.is_none());
}

#[tokio::test]
async fn succinct_null_item_and_zero_output_stream_contract() {
    // Succinct method accepts null as Default::default().
    let transport = ScriptTransport::ok(vec![data("null\n"), data("{\"key\":\"k\",\"seq\":7}\n")]);
    let client = api::StreamClient::new("http://stream.test", transport);
    let mut reader = client
        .watch(&api::WatchRequest {
            key: "k".into(),
            count: 2,
        })
        .await
        .expect("open");

    assert_eq!(
        reader.next().await.unwrap().unwrap(),
        api::WatchResponse::default()
    );
    assert_eq!(
        reader.next().await.unwrap().unwrap(),
        api::WatchResponse {
            key: "k".into(),
            seq: 7,
        }
    );
    assert!(reader.next().await.is_none());

    // Zero-output non-succinct stream accepts {} and rejects null.
    let transport = ScriptTransport::ok(vec![data("{}\n"), data("null\n")]);
    let client = api::StreamClient::new("http://stream.test", transport);
    let mut reader = client.pulse(2).await.expect("open");

    reader.next().await.unwrap().unwrap();
    let err = reader.next().await.unwrap().unwrap_err();
    assert_eq!(err.code, api::WebrpcError::WEBRPC_BAD_RESPONSE.code);
    assert!(reader.next().await.is_none());
}

#[tokio::test]
async fn reader_pulls_body_lazily_for_backpressure() {
    use std::sync::Arc;
    use std::sync::atomic::{AtomicUsize, Ordering};

    struct CountingBody {
        chunks: VecDeque<Bytes>,
        polls: Arc<AtomicUsize>,
    }

    impl Body for CountingBody {
        type Data = Bytes;
        type Error = StreamTestError;

        fn poll_frame(
            mut self: Pin<&mut Self>,
            _cx: &mut Context<'_>,
        ) -> Poll<Option<Result<Frame<Self::Data>, Self::Error>>> {
            self.polls.fetch_add(1, Ordering::SeqCst);
            match self.chunks.pop_front() {
                Some(b) => Poll::Ready(Some(Ok(Frame::data(b)))),
                None => Poll::Ready(None),
            }
        }
    }

    struct CountingTransport {
        polls: Arc<AtomicUsize>,
    }

    impl api::Transport for CountingTransport {
        type ResponseBody = CountingBody;

        fn send(
            &self,
            _request: http::Request<api::RequestBody>,
        ) -> impl Future<Output = Result<http::Response<Self::ResponseBody>, api::BoxError>> + Send
        {
            let polls = Arc::clone(&self.polls);
            async move {
                let body = CountingBody {
                    chunks: VecDeque::from([
                        Bytes::from_static(b"{\"n\":1}\n{\"n\":2}\n"),
                        Bytes::from_static(b"{\"n\":3}\n"),
                    ]),
                    polls,
                };
                Ok(http::Response::builder()
                    .status(StatusCode::OK)
                    .body(body)?)
            }
        }
    }

    let polls = Arc::new(AtomicUsize::new(0));
    let client = api::StreamClient::new(
        "http://stream.test",
        CountingTransport {
            polls: Arc::clone(&polls),
        },
    );
    let mut reader = client.countdown_fail(3).await.expect("open");
    assert_eq!(polls.load(Ordering::SeqCst), 0);

    // First next() polls chunk 1 (which holds two lines).
    assert_eq!(reader.next().await.unwrap().unwrap(), 1);
    assert_eq!(polls.load(Ordering::SeqCst), 1);

    // Second next() serves line 2 from buffer without polling chunk 2 yet.
    assert_eq!(reader.next().await.unwrap().unwrap(), 2);
    assert_eq!(polls.load(Ordering::SeqCst), 1);

    // Third next() polls chunk 2.
    assert_eq!(reader.next().await.unwrap().unwrap(), 3);
    assert_eq!(polls.load(Ordering::SeqCst), 2);

    assert!(reader.next().await.is_none());
}

#[tokio::test]
async fn json_arrays_are_rejected_at_both_levels_of_probe() {
    // 1. Empty JSON array on zero-output Pulse must fail, never return Ok(()).
    let transport = ScriptTransport::ok(vec![data("[]\n"), data("{}\n")]);
    let client = api::StreamClient::new("http://stream.test", transport);
    let mut reader = client.pulse(1).await.expect("open");
    let err = reader.next().await.unwrap().unwrap_err();
    assert_eq!(err.code, api::WebrpcError::WEBRPC_BAD_RESPONSE.code);
    assert!(
        err.cause
            .as_deref()
            .unwrap_or("")
            .starts_with("reading stream: "),
        "unexpected cause: {:?}",
        err.cause
    );
    assert!(reader.next().await.is_none());

    // 2. Empty-array and positional-array webrpcError must fail with WEBRPC_BAD_RESPONSE.
    for payload in [
        "{\"webrpcError\":[]}\n",
        "{\"webrpcError\":[0,\"E\",\"m\",\"\",500]}\n",
    ] {
        let transport = ScriptTransport::ok(vec![data(payload), data("{}\n")]);
        let client = api::StreamClient::new("http://stream.test", transport);
        let mut reader = client.pulse(1).await.expect("open");
        let err = reader.next().await.unwrap().unwrap_err();
        assert_eq!(err.code, api::WebrpcError::WEBRPC_BAD_RESPONSE.code);
        assert!(
            err.cause
                .as_deref()
                .unwrap_or("")
                .starts_with("reading stream: "),
            "unexpected cause for {payload:?}: {:?}",
            err.cause
        );
        assert!(reader.next().await.is_none());
    }

    // 3. Top-level array containing an error object must fail with WEBRPC_BAD_RESPONSE, never code 777.
    let transport = ScriptTransport::ok(vec![data(
        "[{\"name\":\"E\",\"code\":777,\"msg\":\"m\",\"status\":500}]\n",
    )]);
    let client = api::StreamClient::new("http://stream.test", transport);
    let mut reader = client.countdown_fail(1).await.expect("open");
    let err = reader.next().await.unwrap().unwrap_err();
    assert_eq!(err.code, api::WebrpcError::WEBRPC_BAD_RESPONSE.code);
    assert!(
        err.cause
            .as_deref()
            .unwrap_or("")
            .starts_with("reading stream: "),
        "unexpected cause: {:?}",
        err.cause
    );
    assert!(reader.next().await.is_none());
}

#[tokio::test]
async fn manual_poll_budgets_work_yields_and_cancel_resume_keeps_partial_item() {
    use std::sync::Arc;
    use std::sync::atomic::{AtomicUsize, Ordering};
    use std::task::{Wake, Waker};

    struct CountWaker(AtomicUsize);
    impl Wake for CountWaker {
        fn wake(self: Arc<Self>) {
            self.0.fetch_add(1, Ordering::SeqCst);
        }
        fn wake_by_ref(self: &Arc<Self>) {
            self.0.fetch_add(1, Ordering::SeqCst);
        }
    }

    // Case A: 2,000 separate keep-alive frames followed by an item.
    // One poll must yield Pending (self-woken) rather than draining all 2,000 frames.
    let mut frames: Vec<ScriptItem> = (0..2000).map(|_| data("\n")).collect();
    frames.push(data("{\"n\":42}\n"));
    let transport = ScriptTransport::ok(frames);
    let client = api::StreamClient::new("http://stream.test", transport);
    let mut reader = client.countdown_fail(1).await.expect("open");

    let wakes = Arc::new(CountWaker(AtomicUsize::new(0)));
    let waker = Waker::from(Arc::clone(&wakes));
    let mut cx = Context::from_waker(&waker);

    {
        let mut fut = Box::pin(reader.next());
        assert!(
            matches!(fut.as_mut().poll(&mut cx), Poll::Pending),
            "expected first poll to yield after budget"
        );
        assert!(
            wakes.0.load(Ordering::SeqCst) >= 1,
            "expected yielded poll to self-wake"
        );
        // Cancel (drop) fut here.
    }
    assert_eq!(reader.next().await.unwrap().unwrap(), 42);
    assert!(reader.next().await.is_none());

    // Case B: Coalesced keep-alives + partial item split across chunks; cancel after
    // budget yield, then resume without losing the partial item.
    let mut coalesced = vec![b'\n'; 200];
    coalesced.extend_from_slice(b"{\"n\":");
    let transport = ScriptTransport::ok(vec![
        ScriptItem::Data(Bytes::from(coalesced)),
        data("99}\n"),
    ]);
    let client = api::StreamClient::new("http://stream.test", transport);
    let mut reader = client.countdown_fail(1).await.expect("open");

    let wakes = Arc::new(CountWaker(AtomicUsize::new(0)));
    let waker = Waker::from(Arc::clone(&wakes));
    let mut cx = Context::from_waker(&waker);
    {
        let mut fut = Box::pin(reader.next());
        assert!(matches!(fut.as_mut().poll(&mut cx), Poll::Pending));
        assert!(wakes.0.load(Ordering::SeqCst) >= 1);
        // Drop fut mid-stream.
    }
    assert_eq!(reader.next().await.unwrap().unwrap(), 99);
    assert!(reader.next().await.is_none());
}

#[tokio::test]
async fn large_fragmented_and_coalesced_streams_are_linear() {
    // 1. Single ~100 KiB JSON line fragmented into ~10,000 10-byte chunks.
    let big_key = "k".repeat(100_000);
    let line = format!("{{\"key\":\"{big_key}\",\"seq\":7}}\n");
    let chunks: Vec<ScriptItem> = line
        .as_bytes()
        .chunks(10)
        .map(|c| ScriptItem::Data(Bytes::copy_from_slice(c)))
        .collect();
    let transport = ScriptTransport::ok(chunks);
    let client = api::StreamClient::new("http://stream.test", transport);
    let mut reader = client
        .watch(&api::WatchRequest {
            key: "big".into(),
            count: 1,
        })
        .await
        .expect("open");
    let item = reader.next().await.unwrap().unwrap();
    assert_eq!(item.seq, 7);
    assert_eq!(item.key.len(), 100_000);
    assert!(reader.next().await.is_none());

    // 2. Single coalesced chunk containing 5,000 JSON lines.
    let mut coalesced = String::with_capacity(5000 * 28);
    for seq in 1..=5000u32 {
        coalesced.push_str(&format!("{{\"key\":\"c\",\"seq\":{seq}}}\n"));
    }
    let transport = ScriptTransport::ok(vec![ScriptItem::Data(Bytes::from(coalesced))]);
    let client = api::StreamClient::new("http://stream.test", transport);
    let mut reader = client
        .watch(&api::WatchRequest {
            key: "c".into(),
            count: 5000,
        })
        .await
        .expect("open");
    for want in 1..=5000u32 {
        let item = reader.next().await.unwrap().unwrap();
        assert_eq!(item.seq, want);
    }
    assert!(reader.next().await.is_none());
}

#[tokio::test]
async fn terminal_finish_releases_body_immediately() {
    use std::sync::Arc;
    use std::sync::atomic::{AtomicBool, Ordering};

    struct DropFlagBody {
        chunks: VecDeque<Bytes>,
        dropped: Arc<AtomicBool>,
    }

    impl Drop for DropFlagBody {
        fn drop(&mut self) {
            self.dropped.store(true, Ordering::SeqCst);
        }
    }

    impl Body for DropFlagBody {
        type Data = Bytes;
        type Error = StreamTestError;

        fn poll_frame(
            mut self: Pin<&mut Self>,
            _cx: &mut Context<'_>,
        ) -> Poll<Option<Result<Frame<Self::Data>, Self::Error>>> {
            match self.chunks.pop_front() {
                Some(b) => Poll::Ready(Some(Ok(Frame::data(b)))),
                None => Poll::Ready(None),
            }
        }
    }

    struct DropFlagTransport {
        dropped: Arc<AtomicBool>,
    }

    impl api::Transport for DropFlagTransport {
        type ResponseBody = DropFlagBody;

        fn send(
            &self,
            _request: http::Request<api::RequestBody>,
        ) -> impl Future<Output = Result<http::Response<Self::ResponseBody>, api::BoxError>> + Send
        {
            let dropped = Arc::clone(&self.dropped);
            async move {
                let body = DropFlagBody {
                    chunks: VecDeque::from([Bytes::from_static(
                        b"{\"webrpcError\":\"invalid\"}\n{\"n\":1}\n",
                    )]),
                    dropped,
                };
                Ok(http::Response::builder()
                    .status(StatusCode::OK)
                    .body(body)?)
            }
        }
    }

    let dropped = Arc::new(AtomicBool::new(false));
    let client = api::StreamClient::new(
        "http://stream.test",
        DropFlagTransport {
            dropped: Arc::clone(&dropped),
        },
    );
    let mut reader = client.countdown_fail(1).await.expect("open");
    assert!(!dropped.load(Ordering::SeqCst));

    let err = reader.next().await.unwrap().unwrap_err();
    assert_eq!(err.code, api::WebrpcError::WEBRPC_BAD_RESPONSE.code);
    // Body must already be dropped even though `reader` is still alive.
    assert!(dropped.load(Ordering::SeqCst));
    assert!(reader.next().await.is_none());
}

#[tokio::test]
async fn dr2_optional_succinct_file_shapes_and_scalar_succinct_stream() {
    // Compile-check both JSON optional succinct file shapes (client + server).
    assert_send_sync_unpin::<dr2_files::RequestBody>();
    assert_send_sync_unpin::<dr2_files::ResponseBody>();
    assert_send_sync_unpin::<dr2_stream::Dr2StreamScalarStreamReader<ScriptBody>>();

    struct ScalarTransport(Mutex<Option<Vec<ScriptItem>>>);
    impl dr2_stream::Transport for ScalarTransport {
        type ResponseBody = ScriptBody;

        fn send(
            &self,
            _request: http::Request<dr2_stream::RequestBody>,
        ) -> impl Future<Output = Result<http::Response<Self::ResponseBody>, dr2_stream::BoxError>> + Send
        {
            let items = self.0.lock().unwrap().take().unwrap_or_default();
            async move {
                Ok(http::Response::builder()
                    .status(StatusCode::OK)
                    .body(ScriptBody::new(items))?)
            }
        }
    }

    // Scalar succinct stream: reads 42, null (-> 0), then terminal webrpcError, then None.
    let transport = ScalarTransport(Mutex::new(Some(vec![
        data("\n"),
        data("42\n"),
        data("null\n"),
        data(
            "{\"webrpcError\":{\"name\":\"WebrpcInternalError\",\"code\":-7,\"msg\":\"boom\",\"cause\":\"stop\",\"status\":500}}\n",
        ),
        data("99\n"),
    ])));
    let client = dr2_stream::Dr2StreamClient::new("http://stream.test", transport);
    let mut reader = client.scalar_stream().await.expect("open");
    assert_eq!(reader.next().await.unwrap().unwrap(), 42);
    assert_eq!(reader.next().await.unwrap().unwrap(), 0);
    let err = reader.next().await.unwrap().unwrap_err();
    assert_eq!(
        err.code,
        dr2_stream::WebrpcError::WEBRPC_INTERNAL_ERROR.code
    );
    assert_eq!(err.cause.as_deref(), Some("stop"));
    assert!(reader.next().await.is_none());

    // Malformed error object on scalar succinct stream still fails probe with WEBRPC_BAD_RESPONSE.
    for bad in ["{\"webrpcError\":[]}\n", "{\"webrpcError\":\"invalid\"}\n"] {
        let transport = ScalarTransport(Mutex::new(Some(vec![data(bad)])));
        let client = dr2_stream::Dr2StreamClient::new("http://stream.test", transport);
        let mut reader = client.scalar_stream().await.expect("open");
        let err = reader.next().await.unwrap().unwrap_err();
        assert_eq!(err.code, dr2_stream::WebrpcError::WEBRPC_BAD_RESPONSE.code);
        assert!(
            err.cause
                .as_deref()
                .unwrap_or("")
                .starts_with("reading stream: "),
            "unexpected cause for {bad:?}: {:?}",
            err.cause
        );
        assert!(reader.next().await.is_none());
    }

    // Succinct stream with zero outputs falls through to the unit () reader.
    let transport = ScalarTransport(Mutex::new(Some(vec![data("{}\n"), data("[]\n")])));
    let client = dr2_stream::Dr2StreamClient::new("http://stream.test", transport);
    let mut reader = client.empty_succinct_stream().await.expect("open");
    reader.next().await.unwrap().unwrap();
    let err = reader.next().await.unwrap().unwrap_err();
    assert_eq!(err.code, dr2_stream::WebrpcError::WEBRPC_BAD_RESPONSE.code);
    assert!(reader.next().await.is_none());
}

#[tokio::test]
async fn malformed_base_url_escape_fails_stream_call_before_transport() {
    struct SharedScript(std::sync::Arc<ScriptTransport>);
    impl api::Transport for SharedScript {
        type ResponseBody = ScriptBody;
        fn send(
            &self,
            request: http::Request<api::RequestBody>,
        ) -> impl Future<Output = Result<http::Response<Self::ResponseBody>, api::BoxError>> + Send
        {
            self.0.send(request)
        }
    }

    let cap = std::sync::Arc::new(ScriptTransport::ok(vec![data("\n")]));
    let client = api::StreamClient::new("http://h/bad%ZZ/../good", SharedScript(cap.clone()));
    let err = match client.countdown(1).await {
        Ok(_) => panic!("malformed base URL escape must fail stream call"),
        Err(err) => err,
    };
    assert!(err.is(&api::WebrpcError::WEBRPC_REQUEST_FAILED));
    assert!(
        err.cause
            .as_deref()
            .unwrap_or("")
            .contains("invalid URL escape"),
        "unexpected stream cause: {:?}",
        err.cause
    );
    assert!(
        cap.captured.lock().unwrap().is_none(),
        "transport must not be called"
    );
}

#[test]
fn stream_reader_and_request_body_implement_debug() {
    fn assert_debug<T: std::fmt::Debug>() {}
    assert_debug::<api::RequestBody>();
    assert_debug::<api::StreamClient<ScriptTransport>>();
    assert_debug::<api::StreamCountdownReader<ScriptBody>>();
}
