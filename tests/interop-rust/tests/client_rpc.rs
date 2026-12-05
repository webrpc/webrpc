use std::error::Error as StdError;
use std::future::Future;
use std::io;
use std::pin::Pin;
use std::sync::Mutex;
use std::task::{Context, Poll};

use bytes::Bytes;
use http::{HeaderMap, Method, Request, Response, StatusCode, Uri, header};
use http_body::{Body, Frame};
use http_body_util::BodyExt;
use serde_json::json;

#[rustfmt::skip]
#[path = "../src/test_client.gen.rs"]
mod api;

#[rustfmt::skip]
#[path = "../src/wire_client.gen.rs"]
mod wire_api;

#[derive(Debug)]
struct CapturedRequest {
    method: Method,
    uri: Uri,
    headers: HeaderMap,
    body: Bytes,
}

enum ScriptedResponse {
    Ok {
        status: StatusCode,
        body: Bytes,
    },
    TransportErr(&'static str),
    BodyErr {
        status: StatusCode,
        msg: &'static str,
    },
}

enum MockBody {
    Full(Option<Bytes>),
    Err(Option<&'static str>),
}

impl Body for MockBody {
    type Data = Bytes;
    type Error = io::Error;

    fn poll_frame(
        self: Pin<&mut Self>,
        _cx: &mut Context<'_>,
    ) -> Poll<Option<Result<Frame<Self::Data>, Self::Error>>> {
        match self.get_mut() {
            MockBody::Full(data) => Poll::Ready(data.take().map(|b| Ok(Frame::data(b)))),
            MockBody::Err(msg) => Poll::Ready(msg.take().map(|m| Err(io::Error::other(m)))),
        }
    }
}

struct CaptureTransport {
    next: Mutex<Option<ScriptedResponse>>,
    captured: Mutex<Option<CapturedRequest>>,
}

impl CaptureTransport {
    fn ok(status: StatusCode, body: impl Into<Bytes>) -> Self {
        Self {
            next: Mutex::new(Some(ScriptedResponse::Ok {
                status,
                body: body.into(),
            })),
            captured: Mutex::new(None),
        }
    }

    fn transport_err(msg: &'static str) -> Self {
        Self {
            next: Mutex::new(Some(ScriptedResponse::TransportErr(msg))),
            captured: Mutex::new(None),
        }
    }

    fn body_err(status: StatusCode, msg: &'static str) -> Self {
        Self {
            next: Mutex::new(Some(ScriptedResponse::BodyErr { status, msg })),
            captured: Mutex::new(None),
        }
    }

    fn take_captured(&self) -> CapturedRequest {
        self.captured
            .lock()
            .unwrap()
            .take()
            .expect("expected a captured request")
    }
}

impl api::Transport for CaptureTransport {
    type ResponseBody = MockBody;

    async fn send(
        &self,
        request: Request<api::RequestBody>,
    ) -> Result<Response<Self::ResponseBody>, api::BoxError> {
        let (parts, body) = request.into_parts();
        let bytes = body.collect().await?.to_bytes();
        *self.captured.lock().unwrap() = Some(CapturedRequest {
            method: parts.method,
            uri: parts.uri,
            headers: parts.headers,
            body: bytes,
        });
        let scripted = self
            .next
            .lock()
            .unwrap()
            .take()
            .expect("no scripted response");
        match scripted {
            ScriptedResponse::Ok { status, body } => {
                let mut resp = Response::new(MockBody::Full(Some(body)));
                *resp.status_mut() = status;
                Ok(resp)
            }
            ScriptedResponse::TransportErr(msg) => Err(Box::new(io::Error::other(msg))),
            ScriptedResponse::BodyErr { status, msg } => {
                let mut resp = Response::new(MockBody::Err(Some(msg)));
                *resp.status_mut() = status;
                Ok(resp)
            }
        }
    }
}

impl wire_api::Transport for CaptureTransport {
    type ResponseBody = MockBody;

    async fn send(
        &self,
        request: Request<wire_api::RequestBody>,
    ) -> Result<Response<Self::ResponseBody>, wire_api::BoxError> {
        let (parts, body) = request.into_parts();
        let bytes = body.collect().await?.to_bytes();
        *self.captured.lock().unwrap() = Some(CapturedRequest {
            method: parts.method,
            uri: parts.uri,
            headers: parts.headers,
            body: bytes,
        });
        let scripted = self
            .next
            .lock()
            .unwrap()
            .take()
            .expect("no scripted response");
        match scripted {
            ScriptedResponse::Ok { status, body } => {
                let mut resp = Response::new(MockBody::Full(Some(body)));
                *resp.status_mut() = status;
                Ok(resp)
            }
            ScriptedResponse::TransportErr(msg) => Err(Box::new(io::Error::other(msg))),
            ScriptedResponse::BodyErr { status, msg } => {
                let mut resp = Response::new(MockBody::Err(Some(msg)));
                *resp.status_mut() = status;
                Ok(resp)
            }
        }
    }
}

fn assert_send_sync_unpin<T: Send + Sync + Unpin>() {}
fn assert_future_send<F: Future + Send>(_: &F) {}

#[test]
fn client_and_request_body_marker_traits() {
    assert_send_sync_unpin::<api::RequestBody>();
    assert_send_sync_unpin::<api::TestApiClient<reqwest::Client>>();
    assert_send_sync_unpin::<api::TestApiClient<CaptureTransport>>();
    assert_send_sync_unpin::<wire_api::RequestBody>();
    assert_send_sync_unpin::<wire_api::WireClient<reqwest::Client>>();

    let client = api::TestApiClient::new(
        "http://127.0.0.1:9996",
        CaptureTransport::ok(StatusCode::OK, "{}"),
    );
    let fut = client.get_empty();
    assert_future_send(&fut);
}

struct SharedCapture(std::sync::Arc<CaptureTransport>);

impl api::Transport for SharedCapture {
    type ResponseBody = MockBody;

    async fn send(
        &self,
        request: Request<api::RequestBody>,
    ) -> Result<Response<Self::ResponseBody>, api::BoxError> {
        self.0.send(request).await
    }
}

impl wire_api::Transport for SharedCapture {
    type ResponseBody = MockBody;

    async fn send(
        &self,
        request: Request<wire_api::RequestBody>,
    ) -> Result<Response<Self::ResponseBody>, wire_api::BoxError> {
        self.0.send(request).await
    }
}

#[tokio::test]
async fn method_uri_headers_base_url_and_zero_input_body() {
    let cap = std::sync::Arc::new(CaptureTransport::ok(StatusCode::OK, "{}"));
    let client = api::TestApiClient::new(
        "https://example.com:8443/mounted/api///?foo=bar#section",
        SharedCapture(cap.clone()),
    );

    client.get_empty().await.expect("GetEmpty should succeed");

    let req = cap.take_captured();
    assert_eq!(req.method, Method::POST);
    assert_eq!(
        req.uri.to_string(),
        "https://example.com:8443/mounted/api/rpc/TestApi/GetEmpty"
    );
    assert_eq!(req.headers.get(header::ACCEPT).unwrap(), "application/json");
    assert_eq!(
        req.headers.get(header::CONTENT_TYPE).unwrap(),
        "application/json"
    );
    assert_eq!(
        req.headers.get(api::WEBRPC_HEADER).unwrap(),
        api::WEBRPC_HEADER_VALUE
    );
    assert_eq!(req.body.as_ref(), b"{}");

    // Fragment before query is also stripped.
    let cap2 = std::sync::Arc::new(CaptureTransport::ok(StatusCode::OK, "{}"));
    let client2 = api::TestApiClient::new(
        "http://127.0.0.1:9996/#frag?q=1",
        SharedCapture(cap2.clone()),
    );
    client2.get_empty().await.unwrap();
    assert_eq!(
        cap2.take_captured().uri.to_string(),
        "http://127.0.0.1:9996/rpc/TestApi/GetEmpty"
    );
}

#[tokio::test]
async fn bad_base_urls_fail_with_request_failed() {
    for bad in [
        "127.0.0.1:9996",
        "/relative/path",
        "",
        "http://bad host with spaces",
    ] {
        let client = api::TestApiClient::new(bad, CaptureTransport::ok(StatusCode::OK, "{}"));
        let err = client
            .get_empty()
            .await
            .expect_err("bad base URL must fail");
        assert!(
            err.is(&api::WebrpcError::WEBRPC_REQUEST_FAILED),
            "bad URL {bad:?}: got {err}"
        );
        assert!(
            err.cause
                .as_deref()
                .unwrap_or("")
                .starts_with("could not build request:"),
            "bad URL {bad:?}: unexpected cause {:?}",
            err.cause
        );
    }
}

#[tokio::test]
async fn zero_output_ignores_any_2xx_body_including_204_and_unreadable_body() {
    for (status, body) in [
        (StatusCode::NO_CONTENT, ""),
        (StatusCode::OK, "not even json"),
        (StatusCode::CREATED, "null"),
    ] {
        let client =
            api::TestApiClient::new("http://127.0.0.1:9996", CaptureTransport::ok(status, body));
        client
            .get_empty()
            .await
            .expect("zero-output 2xx must succeed");
    }

    // Successful no-output call must not read the response body.
    let client = api::TestApiClient::new(
        "http://127.0.0.1:9996",
        CaptureTransport::body_err(StatusCode::OK, "reset by peer"),
    );
    client
        .get_empty()
        .await
        .expect("zero-output 2xx must not fail on unreadable body");

    // Non-2xx no-output call must still read the error body.
    let client = api::TestApiClient::new(
        "http://127.0.0.1:9996",
        CaptureTransport::body_err(StatusCode::INTERNAL_SERVER_ERROR, "reset by peer"),
    );
    let err = client.get_empty().await.unwrap_err();
    assert!(err.is(&api::WebrpcError::WEBRPC_BAD_RESPONSE));
    assert!(
        err.cause
            .as_deref()
            .unwrap_or("")
            .starts_with("failed to read response body:")
    );
}

#[tokio::test]
async fn outputs_with_empty_204_fail_with_bad_response() {
    let client = api::TestApiClient::new(
        "http://127.0.0.1:9996",
        CaptureTransport::ok(StatusCode::NO_CONTENT, ""),
    );
    let err = client
        .get_one()
        .await
        .expect_err("204 with outputs must fail");
    assert!(err.is(&api::WebrpcError::WEBRPC_BAD_RESPONSE));
    assert!(
        err.cause
            .as_deref()
            .unwrap_or("")
            .starts_with("failed to unmarshal JSON response body:")
    );
}

#[tokio::test]
async fn succinct_null_response_decodes_to_default() {
    let client = wire_api::WireClient::new(
        "http://127.0.0.1:9996",
        CaptureTransport::ok(StatusCode::OK, "null"),
    );
    let resp = client
        .echo_succinct(wire_api::EchoRequest::default())
        .await
        .expect("succinct null response should decode to default");
    assert_eq!(resp, wire_api::EchoResponse::default());
}

#[tokio::test]
async fn error_table_transport_body_server_and_decode_failures() {
    // Transport error -> WEBRPC_REQUEST_FAILED with source().
    let client = api::TestApiClient::new(
        "http://127.0.0.1:9996",
        CaptureTransport::transport_err("connection refused"),
    );
    let err = client.get_empty().await.unwrap_err();
    assert!(err.is(&api::WebrpcError::WEBRPC_REQUEST_FAILED));
    assert_eq!(err.cause.as_deref(), Some("connection refused"));
    assert_eq!(err.source().unwrap().to_string(), "connection refused");

    // Response body read error on a method with outputs -> WEBRPC_BAD_RESPONSE.
    let client = api::TestApiClient::new(
        "http://127.0.0.1:9996",
        CaptureTransport::body_err(StatusCode::OK, "reset by peer"),
    );
    let err = client.get_one().await.unwrap_err();
    assert!(err.is(&api::WebrpcError::WEBRPC_BAD_RESPONSE));
    assert!(
        err.cause
            .as_deref()
            .unwrap_or("")
            .starts_with("failed to read response body:")
    );

    // Non-2xx with valid webrpc error (known code and cause restores source()).
    let server_err = json!({
        "error": "UserNotFound",
        "code": 200,
        "msg": "user not found",
        "cause": "id 7",
        "status": 404
    });
    let client = api::TestApiClient::new(
        "http://127.0.0.1:9996",
        CaptureTransport::ok(StatusCode::NOT_FOUND, server_err.to_string()),
    );
    let err = client.get_one().await.unwrap_err();
    assert!(err.is(&api::WebrpcError::USER_NOT_FOUND));
    assert_eq!(err.kind(), Some(api::WebrpcErrorKind::UserNotFound));
    assert_eq!(err.cause.as_deref(), Some("id 7"));
    assert_eq!(
        err.source().map(ToString::to_string).as_deref(),
        Some("id 7")
    );

    // Non-2xx without cause leaves source() as None.
    let server_err_no_cause = json!({
        "error": "UserNotFound",
        "code": 200,
        "msg": "user not found",
        "status": 404
    });
    let client = api::TestApiClient::new(
        "http://127.0.0.1:9996",
        CaptureTransport::ok(StatusCode::NOT_FOUND, server_err_no_cause.to_string()),
    );
    let err = client.get_one().await.unwrap_err();
    assert!(err.is(&api::WebrpcError::USER_NOT_FOUND));
    assert_eq!(err.cause, None);
    assert!(err.source().is_none());

    // Non-2xx with unknown 64-bit code is kept as-is.
    let unknown_err = json!({
        "error": "FutureCode",
        "code": 8589934592_i64,
        "msg": "from newer server",
        "status": 502
    });
    let client = api::TestApiClient::new(
        "http://127.0.0.1:9996",
        CaptureTransport::ok(StatusCode::BAD_GATEWAY, unknown_err.to_string()),
    );
    let err = client.get_one().await.unwrap_err();
    assert_eq!(err.code, 8_589_934_592);
    assert_eq!(err.name, "FutureCode");
    assert_eq!(err.kind(), None);

    // Non-2xx with invalid JSON -> WEBRPC_BAD_RESPONSE.
    let client = api::TestApiClient::new(
        "http://127.0.0.1:9996",
        CaptureTransport::ok(StatusCode::INTERNAL_SERVER_ERROR, "<html>500</html>"),
    );
    let err = client.get_one().await.unwrap_err();
    assert!(err.is(&api::WebrpcError::WEBRPC_BAD_RESPONSE));
    assert!(
        err.cause
            .as_deref()
            .unwrap_or("")
            .starts_with("failed to unmarshal server error:")
    );

    // 2xx with invalid JSON -> WEBRPC_BAD_RESPONSE.
    let client = api::TestApiClient::new(
        "http://127.0.0.1:9996",
        CaptureTransport::ok(StatusCode::OK, "{not json"),
    );
    let err = client.get_one().await.unwrap_err();
    assert!(err.is(&api::WebrpcError::WEBRPC_BAD_RESPONSE));
    assert!(
        err.cause
            .as_deref()
            .unwrap_or("")
            .starts_with("failed to unmarshal JSON response body:")
    );
}
