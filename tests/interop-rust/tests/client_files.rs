use std::collections::VecDeque;
use std::error::Error as StdError;
use std::io;
use std::pin::Pin;
use std::sync::{Arc, Mutex};
use std::task::{Context, Poll};

use bytes::Bytes;
use http::{HeaderMap, HeaderName, HeaderValue, Request, Response, StatusCode, header};
use http_body::{Body, Frame};
use http_body_util::BodyExt;
use serde_json::json;

#[rustfmt::skip]
#[path = "../src/client_files.gen.rs"]
mod api;

struct CapturedRequest {
    content_type: String,
    body: Bytes,
}

enum MockResponse {
    Ok {
        status: StatusCode,
        headers: Vec<(HeaderName, HeaderValue)>,
        body: Bytes,
    },
    Stream {
        status: StatusCode,
        headers: Vec<(HeaderName, HeaderValue)>,
        chunks: VecDeque<Result<Bytes, &'static str>>,
    },
}

struct ChunkBody(VecDeque<Result<Bytes, &'static str>>);

impl Body for ChunkBody {
    type Data = Bytes;
    type Error = io::Error;

    fn poll_frame(
        self: Pin<&mut Self>,
        _cx: &mut Context<'_>,
    ) -> Poll<Option<Result<Frame<Self::Data>, Self::Error>>> {
        match self.get_mut().0.pop_front() {
            None => Poll::Ready(None),
            Some(Ok(bytes)) => Poll::Ready(Some(Ok(Frame::data(bytes)))),
            Some(Err(msg)) => Poll::Ready(Some(Err(io::Error::other(msg)))),
        }
    }
}

struct CaptureTransport {
    response: Mutex<Option<MockResponse>>,
    captured: Mutex<Option<CapturedRequest>>,
}

impl CaptureTransport {
    fn ok_json(body: &str) -> Arc<Self> {
        Arc::new(Self {
            response: Mutex::new(Some(MockResponse::Ok {
                status: StatusCode::OK,
                headers: vec![(
                    header::CONTENT_TYPE,
                    HeaderValue::from_static("application/json"),
                )],
                body: Bytes::from(body.to_owned()),
            })),
            captured: Mutex::new(None),
        })
    }

    fn with_response(
        status: StatusCode,
        headers: Vec<(HeaderName, HeaderValue)>,
        body: impl Into<Bytes>,
    ) -> Arc<Self> {
        Arc::new(Self {
            response: Mutex::new(Some(MockResponse::Ok {
                status,
                headers,
                body: body.into(),
            })),
            captured: Mutex::new(None),
        })
    }

    fn with_stream(
        status: StatusCode,
        headers: Vec<(HeaderName, HeaderValue)>,
        chunks: Vec<Result<Bytes, &'static str>>,
    ) -> Arc<Self> {
        Arc::new(Self {
            response: Mutex::new(Some(MockResponse::Stream {
                status,
                headers,
                chunks: chunks.into(),
            })),
            captured: Mutex::new(None),
        })
    }

    fn take_captured(&self) -> CapturedRequest {
        self.captured
            .lock()
            .unwrap()
            .take()
            .expect("expected a captured request")
    }

    fn was_called(&self) -> bool {
        self.captured.lock().unwrap().is_some()
    }
}

#[derive(Clone)]
struct SharedTransport(Arc<CaptureTransport>);

impl api::Transport for SharedTransport {
    type ResponseBody = ChunkBody;

    async fn send(
        &self,
        request: Request<api::RequestBody>,
    ) -> Result<Response<Self::ResponseBody>, api::BoxError> {
        let (parts, body) = request.into_parts();
        let content_type = parts
            .headers
            .get(header::CONTENT_TYPE)
            .and_then(|v| v.to_str().ok())
            .unwrap_or("")
            .to_owned();
        let bytes = body.collect().await?.to_bytes();
        *self.0.captured.lock().unwrap() = Some(CapturedRequest {
            content_type,
            body: bytes,
        });
        let resp = self
            .0
            .response
            .lock()
            .unwrap()
            .take()
            .expect("no scripted response");
        match resp {
            MockResponse::Ok {
                status,
                headers,
                body,
            } => {
                let mut chunks = VecDeque::new();
                if !body.is_empty() {
                    chunks.push_back(Ok(body));
                }
                let mut out = Response::new(ChunkBody(chunks));
                *out.status_mut() = status;
                let map: &mut HeaderMap = out.headers_mut();
                for (k, v) in headers {
                    map.insert(k, v);
                }
                Ok(out)
            }
            MockResponse::Stream {
                status,
                headers,
                chunks,
            } => {
                let mut out = Response::new(ChunkBody(chunks));
                *out.status_mut() = status;
                let map: &mut HeaderMap = out.headers_mut();
                for (k, v) in headers {
                    map.insert(k, v);
                }
                Ok(out)
            }
        }
    }
}

fn boundary_from(content_type: &str) -> &str {
    content_type
        .strip_prefix("multipart/form-data; boundary=")
        .expect("multipart content type")
}

fn assert_send_sync_unpin<T: Send + Sync + Unpin>() {}

#[test]
fn request_body_and_client_stay_send_sync_unpin() {
    assert_send_sync_unpin::<api::RequestBody>();
    assert_send_sync_unpin::<api::FileBody>();
    assert_send_sync_unpin::<api::WebrpcFile>();
    assert_send_sync_unpin::<api::ClientFilesClient<reqwest::Client>>();
    assert_send_sync_unpin::<api::ClientFilesClient<SharedTransport>>();
}

#[tokio::test]
async fn upload_direct_exact_multipart_bytes_and_escaping() {
    let cap = CaptureTransport::ok_json(r#"{"ok":true}"#);
    let client = api::ClientFilesClient::new("http://127.0.0.1:9996", SharedTransport(cap.clone()));

    let ok = client
        .upload_direct(
            "doc".into(),
            api::WebrpcFile {
                name: Some(r#"a"b\c.txt"#.into()),
                content_type: Some("text/plain".into()),
                size: Some(5),
                body: api::FileBody::from_bytes("hello"),
            },
        )
        .await
        .unwrap();
    assert!(ok);

    let req = cap.take_captured();
    let b = boundary_from(&req.content_type);
    assert_eq!(b.len(), 32);
    let expected = format!(
        "--{b}\r\n\
Content-Disposition: form-data; name=\"json\"\r\n\r\n\
{{\"name\":\"doc\",\"data\":null}}\r\n\
--{b}\r\n\
Content-Disposition: form-data; name=\"data\"; filename=\"a\\\"b\\\\c.txt\"\r\n\
Content-Type: text/plain\r\n\r\n\
hello\r\n\
--{b}--\r\n"
    );
    assert_eq!(req.body.as_ref(), expected.as_bytes());
}

#[tokio::test]
async fn upload_filename_and_content_type_fallback() {
    let cap = CaptureTransport::ok_json(r#"{"ok":true}"#);
    let client = api::ClientFilesClient::new("http://127.0.0.1:9996", SharedTransport(cap.clone()));

    client
        .upload_direct(
            "x".into(),
            api::WebrpcFile {
                name: None,
                content_type: None,
                size: None,
                body: api::FileBody::from_bytes(&[0_u8, 255][..]),
            },
        )
        .await
        .unwrap();

    let req = cap.take_captured();
    let b = boundary_from(&req.content_type);
    let mut expected = Vec::new();
    expected.extend_from_slice(
        format!(
            "--{b}\r\n\
Content-Disposition: form-data; name=\"json\"\r\n\r\n\
{{\"name\":\"x\",\"data\":null}}\r\n\
--{b}\r\n\
Content-Disposition: form-data; name=\"data\"; filename=\"data\"\r\n\
Content-Type: application/octet-stream\r\n\r\n"
        )
        .as_bytes(),
    );
    expected.extend_from_slice(&[0_u8, 255]);
    expected.extend_from_slice(format!("\r\n--{b}--\r\n").as_bytes());
    assert_eq!(req.body.as_ref(), expected.as_slice());
}

#[tokio::test]
async fn upload_many_zero_and_two_files() {
    // 0 files
    let cap = CaptureTransport::ok_json(r#"{"ok":true}"#);
    let client = api::ClientFilesClient::new("http://127.0.0.1:9996", SharedTransport(cap.clone()));
    client.upload_many(vec![]).await.unwrap();
    let req = cap.take_captured();
    let b = boundary_from(&req.content_type);
    let expected = format!(
        "--{b}\r\n\
Content-Disposition: form-data; name=\"json\"\r\n\r\n\
{{\"files\":[]}}\r\n\
--{b}--\r\n"
    );
    assert_eq!(req.body.as_ref(), expected.as_bytes());

    // 2 files
    let cap = CaptureTransport::ok_json(r#"{"ok":true}"#);
    let client = api::ClientFilesClient::new("http://127.0.0.1:9996", SharedTransport(cap.clone()));
    client
        .upload_many(vec![
            api::WebrpcFile {
                name: Some("f1.bin".into()),
                content_type: None,
                size: None,
                body: api::FileBody::from_bytes("one"),
            },
            api::WebrpcFile {
                name: Some("f2.bin".into()),
                content_type: Some("text/plain".into()),
                size: None,
                body: api::FileBody::from_bytes("two"),
            },
        ])
        .await
        .unwrap();
    let req = cap.take_captured();
    let b = boundary_from(&req.content_type);
    let expected = format!(
        "--{b}\r\n\
Content-Disposition: form-data; name=\"json\"\r\n\r\n\
{{\"files\":[null,null]}}\r\n\
--{b}\r\n\
Content-Disposition: form-data; name=\"files\"; filename=\"f1.bin\"\r\n\
Content-Type: application/octet-stream\r\n\r\n\
one\r\n\
--{b}\r\n\
Content-Disposition: form-data; name=\"files\"; filename=\"f2.bin\"\r\n\
Content-Type: text/plain\r\n\r\n\
two\r\n\
--{b}--\r\n"
    );
    assert_eq!(req.body.as_ref(), expected.as_bytes());
}

#[tokio::test]
async fn upload_optional_file_and_optional_file_list() {
    // opt = None (omitted), list = None (written as [] in JSON, no parts).
    let cap = CaptureTransport::ok_json(r#"{"ok":true}"#);
    let client = api::ClientFilesClient::new("http://127.0.0.1:9996", SharedTransport(cap.clone()));
    client.upload_optional(None, None).await.unwrap();
    let req = cap.take_captured();
    let b = boundary_from(&req.content_type);
    let expected = format!(
        "--{b}\r\n\
Content-Disposition: form-data; name=\"json\"\r\n\r\n\
{{\"list\":[]}}\r\n\
--{b}--\r\n"
    );
    assert_eq!(req.body.as_ref(), expected.as_bytes());

    // opt = None, list = Some(vec![]) -> same wire form.
    let cap = CaptureTransport::ok_json(r#"{"ok":true}"#);
    let client = api::ClientFilesClient::new("http://127.0.0.1:9996", SharedTransport(cap.clone()));
    client.upload_optional(None, Some(vec![])).await.unwrap();
    let req = cap.take_captured();
    let b = boundary_from(&req.content_type);
    let expected = format!(
        "--{b}\r\n\
Content-Disposition: form-data; name=\"json\"\r\n\r\n\
{{\"list\":[]}}\r\n\
--{b}--\r\n"
    );
    assert_eq!(req.body.as_ref(), expected.as_bytes());
}

#[tokio::test]
async fn upload_succinct_struct_with_file_fields() {
    let cap = CaptureTransport::ok_json(r#"{"ok":true}"#);
    let client = api::ClientFilesClient::new("http://127.0.0.1:9996", SharedTransport(cap.clone()));
    let resp = client
        .upload_succinct(api::SuccinctUpload {
            label: "pack".into(),
            main: api::WebrpcFile {
                name: Some("m.bin".into()),
                content_type: None,
                size: None,
                body: api::FileBody::from_bytes("M"),
            },
            extra: None,
            attachments: vec![api::WebrpcFile {
                name: Some("a.bin".into()),
                content_type: None,
                size: None,
                body: api::FileBody::from_bytes("A"),
            }],
        })
        .await
        .unwrap();
    assert!(resp.ok);
    let req = cap.take_captured();
    let b = boundary_from(&req.content_type);
    let expected = format!(
        "--{b}\r\n\
Content-Disposition: form-data; name=\"json\"\r\n\r\n\
{{\"label\":\"pack\",\"main\":null,\"attachments\":[null]}}\r\n\
--{b}\r\n\
Content-Disposition: form-data; name=\"main\"; filename=\"m.bin\"\r\n\
Content-Type: application/octet-stream\r\n\r\n\
M\r\n\
--{b}\r\n\
Content-Disposition: form-data; name=\"attachments\"; filename=\"a.bin\"\r\n\
Content-Type: application/octet-stream\r\n\r\n\
A\r\n\
--{b}--\r\n"
    );
    assert_eq!(req.body.as_ref(), expected.as_bytes());
}

#[tokio::test]
async fn upload_rejects_cr_lf_nul_before_sending() {
    for (name, ct) in [
        (Some("bad\rname"), None),
        (Some("bad\nname"), None),
        (Some("bad\0name"), None),
        (Some("ok.txt"), Some("text/plain\r\nX-Injected: 1")),
    ] {
        let cap = CaptureTransport::ok_json(r#"{"ok":true}"#);
        let client =
            api::ClientFilesClient::new("http://127.0.0.1:9996", SharedTransport(cap.clone()));
        let err = client
            .upload_direct(
                "x".into(),
                api::WebrpcFile {
                    name: name.map(str::to_owned),
                    content_type: ct.map(str::to_owned),
                    size: None,
                    body: api::FileBody::from_bytes("hi"),
                },
            )
            .await
            .unwrap_err();
        assert!(err.is(&api::WebrpcError::WEBRPC_REQUEST_FAILED));
        assert_eq!(err.cause.as_deref(), Some("invalid multipart header value"));
        assert!(
            !cap.was_called(),
            "transport must not be called on bad header"
        );
    }
}

#[tokio::test]
async fn upload_streamed_body_and_midstream_failure() {
    // Streamed multi-chunk body succeeds.
    let cap = CaptureTransport::ok_json(r#"{"ok":true}"#);
    let client = api::ClientFilesClient::new("http://127.0.0.1:9996", SharedTransport(cap.clone()));
    let body = api::FileBody::from_body(ChunkBody(VecDeque::from([
        Ok(Bytes::from_static(b"part-1-")),
        Ok(Bytes::from_static(b"part-2")),
    ])));
    client
        .upload_direct(
            "stream".into(),
            api::WebrpcFile {
                name: Some("s.bin".into()),
                content_type: None,
                size: None,
                body,
            },
        )
        .await
        .unwrap();
    let req = cap.take_captured();
    assert!(
        req.body
            .windows(b"part-1-part-2".len())
            .any(|w| w == b"part-1-part-2")
    );

    // Body that fails midway ends the request body with that error.
    let cap = CaptureTransport::ok_json(r#"{"ok":true}"#);
    let client = api::ClientFilesClient::new("http://127.0.0.1:9996", SharedTransport(cap.clone()));
    let failing_body = api::FileBody::from_body(ChunkBody(VecDeque::from([
        Ok(Bytes::from_static(b"prefix")),
        Err("disk read failed"),
    ])));
    let err = client
        .upload_direct(
            "fail".into(),
            api::WebrpcFile {
                name: Some("f.bin".into()),
                content_type: None,
                size: None,
                body: failing_body,
            },
        )
        .await
        .unwrap_err();
    assert!(err.is(&api::WebrpcError::WEBRPC_REQUEST_FAILED));
    assert_eq!(err.cause.as_deref(), Some("disk read failed"));
}

#[tokio::test]
async fn download_content_disposition_forms_missing_header_and_error() {
    // 1. filename* wins over filename (UTF-8 percent-decoded).
    let cap = CaptureTransport::with_stream(
        StatusCode::OK,
        vec![
            (
                header::CONTENT_TYPE,
                HeaderValue::from_static("text/plain; charset=utf-8"),
            ),
            (header::CONTENT_LENGTH, HeaderValue::from_static("11")),
            (
                header::CONTENT_DISPOSITION,
                HeaderValue::from_static(
                    "inline; filename=\"fallback.txt\"; filename*=UTF-8''%E2%9C%93%20ok.txt",
                ),
            ),
        ],
        vec![
            Ok(Bytes::from_static(b"hello ")),
            Ok(Bytes::from_static(b"world")),
        ],
    );
    let client = api::ClientFilesClient::new("http://127.0.0.1:9996", SharedTransport(cap));
    let file = client.download("x".into()).await.unwrap();
    assert_eq!(file.name.as_deref(), Some("✓ ok.txt"));
    assert_eq!(
        file.content_type.as_deref(),
        Some("text/plain; charset=utf-8")
    );
    assert_eq!(file.size, Some(11));
    assert_eq!(file.body.bytes().await.unwrap().as_ref(), b"hello world");

    // 2. Token filename.
    let cap = CaptureTransport::with_response(
        StatusCode::OK,
        vec![(
            header::CONTENT_DISPOSITION,
            HeaderValue::from_static("attachment; filename=report.bin"),
        )],
        "abc",
    );
    let client = api::ClientFilesClient::new("http://127.0.0.1:9996", SharedTransport(cap));
    let file = client.download("x".into()).await.unwrap();
    assert_eq!(file.name.as_deref(), Some("report.bin"));

    // 3. Quoted filename with backslash escapes.
    let cap = CaptureTransport::with_response(
        StatusCode::OK,
        vec![(
            header::CONTENT_DISPOSITION,
            HeaderValue::from_static(r#"inline; filename="a\"b\\c;d.txt""#),
        )],
        "abc",
    );
    let client = api::ClientFilesClient::new("http://127.0.0.1:9996", SharedTransport(cap));
    let file = client.download("x".into()).await.unwrap();
    assert_eq!(file.name.as_deref(), Some(r#"a"b\c;d.txt"#));

    // 4. Missing Content-Disposition -> None.
    let cap = CaptureTransport::with_response(StatusCode::OK, vec![], "raw");
    let client = api::ClientFilesClient::new("http://127.0.0.1:9996", SharedTransport(cap));
    let file = client.download("x".into()).await.unwrap();
    assert_eq!(file.name, None);
    assert_eq!(file.size, None);
    assert_eq!(file.body.bytes().await.unwrap().as_ref(), b"raw");

    // 5. Unparseable Content-Disposition headers -> None.
    for bad in [
        "inline; filename=\"unterminated",
        "inline; filename=\"first.txt\"; filename=\"second.txt\"",
        "inline; bare; filename=\"ok.txt\"",
        "inline; bad key=1; filename=\"ok.txt\"",
        "; filename=\"ok.txt\"",
    ] {
        let cap = CaptureTransport::with_response(
            StatusCode::OK,
            vec![(header::CONTENT_DISPOSITION, HeaderValue::from_static(bad))],
            "raw",
        );
        let client = api::ClientFilesClient::new("http://127.0.0.1:9996", SharedTransport(cap));
        let file = client.download("x".into()).await.unwrap();
        assert_eq!(file.name, None, "header {bad:?} must give None");
    }

    // 5b. Syntactically valid filename* with bad percent encoding falls back to filename.
    let cap = CaptureTransport::with_response(
        StatusCode::OK,
        vec![(
            header::CONTENT_DISPOSITION,
            HeaderValue::from_static("inline; filename=\"fallback.txt\"; filename*=UTF-8''%ZZbad"),
        )],
        "raw",
    );
    let client = api::ClientFilesClient::new("http://127.0.0.1:9996", SharedTransport(cap));
    let file = client.download("x".into()).await.unwrap();
    assert_eq!(file.name.as_deref(), Some("fallback.txt"));

    // 6. Non-2xx error status decoded as WebrpcError with source().
    let err_json = json!({
        "error": "WebrpcBadRequest",
        "code": -4,
        "msg": "bad request",
        "cause": "missing file",
        "status": 400
    });
    let cap = CaptureTransport::with_response(
        StatusCode::BAD_REQUEST,
        vec![(
            header::CONTENT_TYPE,
            HeaderValue::from_static("application/json"),
        )],
        err_json.to_string(),
    );
    let client = api::ClientFilesClient::new("http://127.0.0.1:9996", SharedTransport(cap));
    let err = client.download("x".into()).await.unwrap_err();
    assert!(err.is(&api::WebrpcError::WEBRPC_BAD_REQUEST));
    assert_eq!(err.cause.as_deref(), Some("missing file"));
    assert_eq!(
        err.source().map(ToString::to_string).as_deref(),
        Some("missing file")
    );
}

#[tokio::test]
async fn optional_download_and_echo_return_some_file() {
    // DownloadOpt with zero-byte body still returns Some(file).
    let cap = CaptureTransport::with_response(
        StatusCode::OK,
        vec![(
            header::CONTENT_DISPOSITION,
            HeaderValue::from_static("inline; filename=\"empty.bin\""),
        )],
        "",
    );
    let client = api::ClientFilesClient::new("http://127.0.0.1:9996", SharedTransport(cap));
    let file = client
        .download_opt("empty".into())
        .await
        .unwrap()
        .expect("optional download returns Some");
    assert_eq!(file.name.as_deref(), Some("empty.bin"));
    assert_eq!(file.body.bytes().await.unwrap().as_ref(), b"");

    // EchoOpt returns Some(file).
    let cap = CaptureTransport::with_response(
        StatusCode::OK,
        vec![(
            header::CONTENT_DISPOSITION,
            HeaderValue::from_static("inline; filename=\"echo.bin\""),
        )],
        "echoed",
    );
    let client = api::ClientFilesClient::new("http://127.0.0.1:9996", SharedTransport(cap));
    let file = client
        .echo_opt(api::WebrpcFile {
            name: Some("in.bin".into()),
            content_type: None,
            size: None,
            body: api::FileBody::from_bytes("in"),
        })
        .await
        .unwrap()
        .expect("optional echo returns Some");
    assert_eq!(file.name.as_deref(), Some("echo.bin"));
    assert_eq!(file.body.bytes().await.unwrap().as_ref(), b"echoed");
}

struct FrameCheckTransport {
    trailer_count: Arc<Mutex<usize>>,
    captured_body: Arc<Mutex<Vec<u8>>>,
    captured_ct: Arc<Mutex<String>>,
}

impl api::Transport for FrameCheckTransport {
    type ResponseBody = ChunkBody;

    async fn send(
        &self,
        request: Request<api::RequestBody>,
    ) -> Result<Response<Self::ResponseBody>, api::BoxError> {
        let (parts, mut body) = request.into_parts();
        *self.captured_ct.lock().unwrap() = parts
            .headers
            .get(header::CONTENT_TYPE)
            .and_then(|v| v.to_str().ok())
            .unwrap_or("")
            .to_owned();
        let mut all = Vec::new();
        while let Some(frame) = body.frame().await {
            let frame = frame?;
            if frame.is_trailers() {
                *self.trailer_count.lock().unwrap() += 1;
            }
            if let Ok(data) = frame.into_data() {
                all.extend_from_slice(&data);
            }
        }
        *self.captured_body.lock().unwrap() = all;
        let mut chunks = VecDeque::new();
        chunks.push_back(Ok(Bytes::from_static(br#"{"ok":true}"#)));
        Ok(Response::new(ChunkBody(chunks)))
    }
}

#[tokio::test]
async fn upload_strips_inner_file_trailers_and_continues_to_next_part() {
    let trailer_count = Arc::new(Mutex::new(0));
    let captured_body = Arc::new(Mutex::new(Vec::new()));
    let captured_ct = Arc::new(Mutex::new(String::new()));
    let transport = FrameCheckTransport {
        trailer_count: trailer_count.clone(),
        captured_body: captured_body.clone(),
        captured_ct: captured_ct.clone(),
    };
    let client = api::ClientFilesClient::new("http://127.0.0.1:9996", transport);

    let mut trailers = HeaderMap::new();
    trailers.insert(
        HeaderName::from_static("x-checksum"),
        HeaderValue::from_static("abc123"),
    );
    let trailed_body = http_body_util::Full::new(Bytes::from_static(b"first-part"))
        .with_trailers(async move { Some(Ok(trailers)) });

    let ok = client
        .upload_many(vec![
            api::WebrpcFile {
                name: Some("first.bin".into()),
                content_type: None,
                size: None,
                body: api::FileBody::from_body(trailed_body),
            },
            api::WebrpcFile {
                name: Some("second.bin".into()),
                content_type: None,
                size: None,
                body: api::FileBody::from_bytes("second-part"),
            },
        ])
        .await
        .unwrap();
    assert!(ok);
    assert_eq!(
        *trailer_count.lock().unwrap(),
        0,
        "RequestBody must not forward inner trailers"
    );

    let ct = captured_ct.lock().unwrap().clone();
    let b = boundary_from(&ct);
    let expected = format!(
        "--{b}\r\n\
Content-Disposition: form-data; name=\"json\"\r\n\r\n\
{{\"files\":[null,null]}}\r\n\
--{b}\r\n\
Content-Disposition: form-data; name=\"files\"; filename=\"first.bin\"\r\n\
Content-Type: application/octet-stream\r\n\r\n\
first-part\r\n\
--{b}\r\n\
Content-Disposition: form-data; name=\"files\"; filename=\"second.bin\"\r\n\
Content-Type: application/octet-stream\r\n\r\n\
second-part\r\n\
--{b}--\r\n"
    );
    assert_eq!(
        captured_body.lock().unwrap().as_slice(),
        expected.as_bytes()
    );
}

#[tokio::test]
async fn malformed_base_url_escape_fails_file_calls_before_transport() {
    let cap = CaptureTransport::ok_json(r#"{"ok":true}"#);
    let client =
        api::ClientFilesClient::new("http://h/bad%ZZ/../good", SharedTransport(cap.clone()));

    let err = client
        .upload_direct(
            "a.txt".into(),
            api::WebrpcFile {
                name: Some("a.txt".into()),
                content_type: None,
                size: None,
                body: api::FileBody::from_bytes("x"),
            },
        )
        .await
        .expect_err("upload with malformed base URL must fail");
    assert!(err.is(&api::WebrpcError::WEBRPC_REQUEST_FAILED));
    assert!(
        err.cause
            .as_deref()
            .unwrap_or("")
            .contains("invalid URL escape"),
        "unexpected upload cause: {:?}",
        err.cause
    );

    let err = client
        .download("a.txt".into())
        .await
        .expect_err("download with malformed base URL must fail");
    assert!(err.is(&api::WebrpcError::WEBRPC_REQUEST_FAILED));
    assert!(
        err.cause
            .as_deref()
            .unwrap_or("")
            .contains("invalid URL escape"),
        "unexpected download cause: {:?}",
        err.cause
    );

    let err = client
        .echo(api::WebrpcFile {
            name: Some("a.txt".into()),
            content_type: None,
            size: None,
            body: api::FileBody::from_bytes("x"),
        })
        .await
        .expect_err("upload+download with malformed base URL must fail");
    assert!(err.is(&api::WebrpcError::WEBRPC_REQUEST_FAILED));
    assert!(
        err.cause
            .as_deref()
            .unwrap_or("")
            .contains("invalid URL escape"),
        "unexpected echo cause: {:?}",
        err.cause
    );

    assert!(!cap.was_called(), "transport must not be called");
}
