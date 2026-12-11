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

use webrpc_interop_rust::wire as wire_api;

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

// The base URL path is cleaned as Go's serviceURL does with url.JoinPath. The
// expected URLs are what a Go client sends for the same base URL.
#[tokio::test]
async fn base_url_path_is_cleaned_like_go_join_path() {
    for (base, want) in [
        ("http://h", "http://h/rpc/TestApi/GetEmpty"),
        ("http://h/", "http://h/rpc/TestApi/GetEmpty"),
        ("http://h//", "http://h/rpc/TestApi/GetEmpty"),
        ("http://h/api/", "http://h/api/rpc/TestApi/GetEmpty"),
        // Doubled separators.
        (
            "http://h//api//v1//",
            "http://h/api/v1/rpc/TestApi/GetEmpty",
        ),
        (
            "http://[::1]:9/a//b",
            "http://[::1]:9/a/b/rpc/TestApi/GetEmpty",
        ),
        // Dot segments.
        (
            "http://h/api/./v1/.",
            "http://h/api/v1/rpc/TestApi/GetEmpty",
        ),
        ("http://h/api/../v1", "http://h/v1/rpc/TestApi/GetEmpty"),
        ("http://h/a/b/../../c/", "http://h/c/rpc/TestApi/GetEmpty"),
        ("http://h/../..", "http://h/rpc/TestApi/GetEmpty"),
        ("http://h/a/..", "http://h/rpc/TestApi/GetEmpty"),
        (
            "https://user:pw@h/x/./y?q=1#f",
            "https://user:pw@h/x/y/rpc/TestApi/GetEmpty",
        ),
        // Not dot segments: three dots, and percent-encoded dots and slashes.
        ("http://h/a/.../b", "http://h/a/.../b/rpc/TestApi/GetEmpty"),
        (
            "http://h/a%2Fb/%2e%2e/c",
            "http://h/a%2Fb/%2e%2e/c/rpc/TestApi/GetEmpty",
        ),
        // A path of valid URL characters is kept as written.
        (
            "http://h/a!b(c)*'",
            "http://h/a!b(c)*'/rpc/TestApi/GetEmpty",
        ),
        // Raw text is escaped: a space, non-ASCII letters, other characters.
        ("http://h/a b", "http://h/a%20b/rpc/TestApi/GetEmpty"),
        ("http://h/café", "http://h/caf%C3%A9/rpc/TestApi/GetEmpty"),
        (
            "http://h/日本/x y",
            "http://h/%E6%97%A5%E6%9C%AC/x%20y/rpc/TestApi/GetEmpty",
        ),
        ("http://h/\"x\"", "http://h/%22x%22/rpc/TestApi/GetEmpty"),
        (
            "http://h/a|b^c{d}",
            "http://h/a%7Cb%5Ec%7Bd%7D/rpc/TestApi/GetEmpty",
        ),
        ("http://h/a<b>", "http://h/a%3Cb%3E/rpc/TestApi/GetEmpty"),
        ("http://h/a\\b", "http://h/a%5Cb/rpc/TestApi/GetEmpty"),
        (
            "http://h/a b/../c d/",
            "http://h/c%20d/rpc/TestApi/GetEmpty",
        ),
        // Go then escapes the whole path again: "!" too, and an existing
        // escape is decoded first, so it comes back in upper case, and %2F
        // comes back as a slash.
        ("http://h/a b!", "http://h/a%20b%21/rpc/TestApi/GetEmpty"),
        (
            "http://h/a%20b c",
            "http://h/a%20b%20c/rpc/TestApi/GetEmpty",
        ),
        (
            "http://h/a%c3%a9 b",
            "http://h/a%C3%A9%20b/rpc/TestApi/GetEmpty",
        ),
        ("http://h/a%2Fb c", "http://h/a/b%20c/rpc/TestApi/GetEmpty"),
        // Raw query escapes are accepted as in Go's url.Parse.
        ("http://h/p?x=%zz", "http://h/p/rpc/TestApi/GetEmpty"),
        // Valid IPv6 zone percent escape (%25) is accepted.
        (
            "http://[fe80::1%25eth0]/p",
            "http://[fe80::1%25eth0]/p/rpc/TestApi/GetEmpty",
        ),
    ] {
        let cap = std::sync::Arc::new(CaptureTransport::ok(StatusCode::OK, "{}"));
        let client = api::TestApiClient::new(base, SharedCapture(cap.clone()));
        client.get_empty().await.expect("GetEmpty should succeed");
        assert_eq!(cap.take_captured().uri.to_string(), want, "base {base:?}");
    }

    // REST routes are appended to the same cleaned base URL.
    for (base, want) in [
        ("http://h//api/./v1/../", "http://h/api/rpc/items/7"),
        ("http://h/", "http://h/rpc/items/7"),
    ] {
        let cap = std::sync::Arc::new(CaptureTransport::ok(StatusCode::OK, "null"));
        let client = api::TestApiRestClient::new(base, SharedCapture(cap.clone()));
        client
            .get_item(&api::GetItemRequest {
                id: 7,
                ..Default::default()
            })
            .await
            .expect("GetItem should succeed");
        assert_eq!(cap.take_captured().uri.to_string(), want, "base {base:?}");
    }
}

#[tokio::test]
async fn bad_base_urls_fail_with_request_failed() {
    for bad in [
        "127.0.0.1:9996",
        "/relative/path",
        "",
        "http://bad host with spaces",
        "http://h/bad%ZZ/../good",
        "http://h/bad%2/../good",
        "http://h/bad%",
        "http://h/bad%ZZ/café",
        "http://user%zz@h/p",
        "http://h/p#%zz",
        "http://user:secretpass@h/p?tok=secrettok#%zz",
        "http://[fe80::1%zz]/p",
        "http://[fe80::1%25en%zz]/p",
        "http://[fe80::1%25en%4]/p",
    ] {
        let cap = std::sync::Arc::new(CaptureTransport::ok(StatusCode::OK, "{}"));
        let client = api::TestApiClient::new(bad, SharedCapture(cap.clone()));
        let err = client
            .get_empty()
            .await
            .expect_err("bad base URL must fail");
        assert!(
            err.is(&api::WebrpcError::WEBRPC_REQUEST_FAILED),
            "bad URL {bad:?}: got {err}"
        );
        let cause = err.cause.as_deref().unwrap_or("");
        assert!(
            cause.starts_with("could not build request:"),
            "bad URL {bad:?}: unexpected cause {:?}",
            err.cause
        );
        if bad.contains('%') {
            assert!(
                cause.contains("invalid URL escape"),
                "bad URL {bad:?}: expected invalid URL escape cause, got {:?}",
                err.cause
            );
            assert!(
                !cause.contains("secretpass") && !cause.contains("secrettok"),
                "bad URL {bad:?}: cause must not leak credentials or query token: {cause:?}"
            );
        }
        assert!(
            cap.captured.lock().unwrap().is_none(),
            "bad URL {bad:?}: transport must not be called"
        );
    }
}

// A malformed escape is never echoed: it can be the whole password.
#[tokio::test]
async fn bad_escape_cause_omits_the_escape() {
    for (bad, want) in [
        (
            "http://user:%zz@h/p",
            "invalid URL escape in base URL userinfo",
        ),
        (
            "http://user:%zz@h/p#%zz",
            "invalid URL escape in base URL fragment",
        ),
        (
            "http://user:%zz@[fe80::1%zz]/p",
            "invalid URL escape in base URL userinfo",
        ),
        (
            "http://user:pw@[fe80::1%zz]/p",
            "invalid URL escape in base URL host \"http://[fe80::1%zz]/p\"",
        ),
        (
            "http://user:pw@h/a%zz",
            "invalid URL escape in base URL path \"http://h/a%zz\"",
        ),
    ] {
        let cap = std::sync::Arc::new(CaptureTransport::ok(StatusCode::OK, "{}"));
        let client = api::TestApiClient::new(bad, SharedCapture(cap.clone()));
        let err = client
            .get_empty()
            .await
            .expect_err("bad base URL must fail");
        let cause = err.cause.unwrap_or_default();
        assert_eq!(cause, format!("could not build request: {want}"), "{bad:?}");
        assert!(!cause.contains("pw"), "{cause}");
    }
}

// The cause names the base URL, without its userinfo.
#[tokio::test]
async fn bad_base_url_cause_names_it() {
    for (bad, shown) in [
        ("localhost:1", "\"localhost:1\""),
        ("http://user:secretpass@bad host/p", "\"http://bad host/p\""),
    ] {
        let cap = std::sync::Arc::new(CaptureTransport::ok(StatusCode::OK, "{}"));
        let client = api::TestApiClient::new(bad, SharedCapture(cap.clone()));
        let err = client
            .get_empty()
            .await
            .expect_err("bad base URL must fail");
        let cause = err.cause.unwrap_or_default();
        assert!(
            cause.starts_with("could not build request: base URL "),
            "{cause}"
        );
        assert!(cause.contains(shown), "{bad:?}: {cause}");
        assert!(!cause.contains("secretpass"), "{cause}");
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
        .echo_succinct(&wire_api::EchoInput::default())
        .await
        .expect("succinct null response should decode to default");
    assert_eq!(resp, wire_api::EchoOutput::default());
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

// Checks a cause cut by the 200-character rule (#743): the prefix, then the
// first 200 characters of serde's message, then the length of the whole one.
fn assert_excerpt(cause: Option<&str>, prefix: &str, start: &str, total: usize) {
    let cause = cause.expect("a cause");
    let rest = cause
        .strip_prefix(prefix)
        .unwrap_or_else(|| panic!("{cause}"));
    let (excerpt, marker) = rest
        .split_once('\u{2026}')
        .unwrap_or_else(|| panic!("{cause}"));
    assert_eq!(excerpt.chars().count(), 200, "{cause}");
    assert!(excerpt.starts_with(start), "{cause}");
    let count: usize = marker
        .strip_prefix(" (")
        .and_then(|m| m.strip_suffix(" chars)"))
        .and_then(|n| n.parse().ok())
        .unwrap_or_else(|| panic!("{cause}"));
    // The total counts characters: a byte count would be about twice as large.
    assert_eq!(count, total, "{cause}");
}

#[tokio::test]
async fn decoder_message_in_the_cause_is_cut() {
    // Two bytes a character: a cut by bytes would panic or split one.
    let long = "\u{e9}".repeat(1000);
    let quoted = "\"\u{e9}\u{e9}";

    // A string where a number belongs: serde quotes the whole string.
    let body = json!({"one": {"id": long, "name": "x"}}).to_string();
    let client = api::TestApiClient::new(
        "http://127.0.0.1:9996",
        CaptureTransport::ok(StatusCode::OK, body),
    );
    let err = client.get_one().await.unwrap_err();
    assert!(err.is(&api::WebrpcError::WEBRPC_BAD_RESPONSE));
    assert_excerpt(
        err.cause.as_deref(),
        "failed to unmarshal JSON response body: ",
        &format!("invalid type: string {quoted}"),
        1059,
    );

    // An unknown enum value: serde quotes it whole too.
    let body = json!({"list": [long]}).to_string();
    let client = api::TestApiClient::new(
        "http://127.0.0.1:9996",
        CaptureTransport::ok(StatusCode::OK, body),
    );
    let err = client.get_enum_list().await.unwrap_err();
    assert_excerpt(
        err.cause.as_deref(),
        "failed to unmarshal JSON response body: ",
        "unknown variant `\u{e9}\u{e9}",
        1081,
    );

    // An error body.
    let body = json!({"error": long, "code": long, "msg": "m", "status": 500}).to_string();
    let client = api::TestApiClient::new(
        "http://127.0.0.1:9996",
        CaptureTransport::ok(StatusCode::INTERNAL_SERVER_ERROR, body),
    );
    let err = client.get_one().await.unwrap_err();
    assert!(err.is(&api::WebrpcError::WEBRPC_BAD_RESPONSE));
    assert_excerpt(
        err.cause.as_deref(),
        "failed to unmarshal server error: ",
        &format!("invalid type: string {quoted}"),
        1059,
    );

    // A message of 200 characters or fewer stays whole.
    let client = api::TestApiClient::new(
        "http://127.0.0.1:9996",
        CaptureTransport::ok(StatusCode::OK, r#"{"one":{"id":"x","name":"x"}}"#),
    );
    let err = client.get_one().await.unwrap_err();
    assert_eq!(
        err.cause.as_deref(),
        Some(
            "failed to unmarshal JSON response body: invalid type: string \"x\", expected i64 at line 1 column 16"
        )
    );
}

#[tokio::test]
async fn transport_for_ref_and_arc_and_client_debug() {
    let t = CaptureTransport::ok(StatusCode::OK, "{}");
    let by_ref = api::TestApiClient::new(
        "https://user:SECRET_PASS@127.0.0.1:9996/api?tok=SECRET_QUERY",
        &t,
    );
    let dbg = format!("{by_ref:?}");
    assert_eq!(dbg, "TestApiClient { .. }");
    assert!(!dbg.contains("SECRET_PASS"), "Debug leaked password: {dbg}");
    assert!(
        !dbg.contains("SECRET_QUERY"),
        "Debug leaked query token: {dbg}"
    );
    by_ref.get_empty().await.unwrap();

    let arc = std::sync::Arc::new(CaptureTransport::ok(StatusCode::OK, "{}"));
    let by_arc = api::TestApiClient::new("http://127.0.0.1:9996", arc.clone());
    by_arc.get_empty().await.unwrap();
    assert_eq!(
        arc.take_captured().uri.to_string(),
        "http://127.0.0.1:9996/rpc/TestApi/GetEmpty"
    );
}
