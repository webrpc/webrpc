use std::collections::VecDeque;
use std::error::Error as StdError;
use std::io;
use std::pin::Pin;
use std::sync::{Arc, Mutex};
use std::task::{Context, Poll};

use bytes::Bytes;
use http::{HeaderMap, Method, Request, Response, StatusCode, Uri, header};
use http_body::{Body, Frame};
use http_body_util::BodyExt;
use serde_json::{Value, json};

#[rustfmt::skip]
#[path = "../src/test_client.gen.rs"]
mod api;

#[rustfmt::skip]
#[path = "../src/client_rest.gen.rs"]
mod slug_api;

struct CapturedRequest {
    method: Method,
    uri: Uri,
    headers: HeaderMap,
    body: Bytes,
}

struct ChunkBody(VecDeque<Bytes>);

impl Body for ChunkBody {
    type Data = Bytes;
    type Error = io::Error;

    fn poll_frame(
        self: Pin<&mut Self>,
        _cx: &mut Context<'_>,
    ) -> Poll<Option<Result<Frame<Self::Data>, Self::Error>>> {
        match self.get_mut().0.pop_front() {
            None => Poll::Ready(None),
            Some(b) => Poll::Ready(Some(Ok(Frame::data(b)))),
        }
    }
}

struct CaptureTransport {
    status: StatusCode,
    response_body: Bytes,
    captured: Mutex<Option<CapturedRequest>>,
}

impl CaptureTransport {
    fn new(status: StatusCode, body: impl Into<Bytes>) -> Arc<Self> {
        Arc::new(Self {
            status,
            response_body: body.into(),
            captured: Mutex::new(None),
        })
    }

    fn take_captured(&self) -> CapturedRequest {
        self.captured
            .lock()
            .unwrap()
            .take()
            .expect("expected captured request")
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
        let bytes = body.collect().await?.to_bytes();
        *self.0.captured.lock().unwrap() = Some(CapturedRequest {
            method: parts.method,
            uri: parts.uri,
            headers: parts.headers,
            body: bytes,
        });
        let mut chunks = VecDeque::new();
        if !self.0.response_body.is_empty() {
            chunks.push_back(self.0.response_body.clone());
        }
        let mut resp = Response::new(ChunkBody(chunks));
        *resp.status_mut() = self.0.status;
        Ok(resp)
    }
}

impl slug_api::Transport for SharedTransport {
    type ResponseBody = ChunkBody;

    async fn send(
        &self,
        request: Request<slug_api::RequestBody>,
    ) -> Result<Response<Self::ResponseBody>, slug_api::BoxError> {
        let (parts, body) = request.into_parts();
        let bytes = body.collect().await?.to_bytes();
        *self.0.captured.lock().unwrap() = Some(CapturedRequest {
            method: parts.method,
            uri: parts.uri,
            headers: parts.headers,
            body: bytes,
        });
        let mut chunks = VecDeque::new();
        if !self.0.response_body.is_empty() {
            chunks.push_back(self.0.response_body.clone());
        }
        let mut resp = Response::new(ChunkBody(chunks));
        *resp.status_mut() = self.0.status;
        Ok(resp)
    }
}

fn assert_send_sync_unpin<T: Send + Sync + Unpin>() {}

#[test]
fn rest_client_is_send_sync_unpin() {
    assert_send_sync_unpin::<api::TestApiRestClient<reqwest::Client>>();
    assert_send_sync_unpin::<api::TestApiRestClient<SharedTransport>>();
}

#[tokio::test]
async fn get_path_escaping_and_invalid_path_segments() {
    let cap = CaptureTransport::new(StatusCode::OK, r#"{"ok":true}"#);
    let client = slug_api::ClientRestClient::new(
        "http://127.0.0.1:9996/mounted/",
        SharedTransport(cap.clone()),
    );
    let ok = client
        .get_slug("a/b c?d#e✓".into(), Some("x&y=1".into()))
        .await
        .unwrap();
    assert!(ok);

    let req = cap.take_captured();
    assert_eq!(req.method, Method::GET);
    assert_eq!(
        req.uri.to_string(),
        "http://127.0.0.1:9996/mounted/rpc/slugs/a%2Fb%20c%3Fd%23e%E2%9C%93?q=x%26y%3D1"
    );
    assert!(req.body.is_empty());
    assert!(req.headers.get(header::CONTENT_TYPE).is_none());
    assert_eq!(req.headers.get(header::ACCEPT).unwrap(), "application/json");
    assert_eq!(
        req.headers.get(slug_api::WEBRPC_HEADER).unwrap(),
        slug_api::WEBRPC_HEADER_VALUE
    );

    // Invalid path params ("", ".", "..") fail before sending.
    for bad in ["", ".", ".."] {
        let cap = CaptureTransport::new(StatusCode::OK, r#"{"ok":true}"#);
        let client = slug_api::ClientRestClient::new("http://127.0.0.1:9996", SharedTransport(cap));
        let err = client.get_slug(bad.into(), None).await.unwrap_err();
        assert!(err.is(&slug_api::WebrpcError::WEBRPC_BAD_REQUEST));
        assert!(
            err.cause
                .as_deref()
                .unwrap_or("")
                .starts_with("invalid path param 'slug':")
        );
    }
}

#[tokio::test]
async fn query_repeated_and_absent_optional_parameters() {
    let cap = CaptureTransport::new(StatusCode::OK, r#"{"items":[]}"#);
    let client = api::TestApiRestClient::new("http://127.0.0.1:9996", SharedTransport(cap.clone()));
    let resp = client
        .list_items(api::ListItemsRequest {
            q: None,
            tags: vec!["a b".into(), "c".into()],
            limit: 5,
        })
        .await
        .unwrap();
    assert!(resp.items.is_empty());

    let req = cap.take_captured();
    assert_eq!(req.method, Method::GET);
    assert_eq!(
        req.uri.to_string(),
        "http://127.0.0.1:9996/rpc/items?tags=a%20b&tags=c&limit=5"
    );
    assert!(req.body.is_empty());
    assert!(req.headers.get(header::CONTENT_TYPE).is_none());
}

#[tokio::test]
async fn body_omits_url_bound_fields_and_supports_query_verb() {
    // PUT /rpc/items/{id} omits "id" from the JSON body.
    let cap = CaptureTransport::new(StatusCode::OK, r#"{"item":{"id":7,"name":"bob"}}"#);
    let client = api::TestApiRestClient::new("http://127.0.0.1:9996", SharedTransport(cap.clone()));
    let item = client.update_item(7, "bob".into()).await.unwrap();
    assert_eq!(item.name, "bob");

    let req = cap.take_captured();
    assert_eq!(req.method, Method::PUT);
    assert_eq!(req.uri.to_string(), "http://127.0.0.1:9996/rpc/items/7");
    assert_eq!(
        req.headers.get(header::CONTENT_TYPE).unwrap(),
        "application/json"
    );
    let body: Value = serde_json::from_slice(&req.body).unwrap();
    assert_eq!(body, json!({"name": "bob"}));

    // PATCH /rpc/items/{id} with None omits both "id" and "name".
    let cap = CaptureTransport::new(StatusCode::OK, r#"{"item":{"id":7,"name":"bob"}}"#);
    let client = api::TestApiRestClient::new("http://127.0.0.1:9996", SharedTransport(cap.clone()));
    client.patch_item(7, None).await.unwrap();
    let req = cap.take_captured();
    assert_eq!(req.method, Method::PATCH);
    assert_eq!(req.body.as_ref(), b"{}");

    // QUERY /rpc/items/search uses custom QUERY verb with JSON body.
    let cap = CaptureTransport::new(StatusCode::OK, r#"{"items":[{"id":7,"name":"bob"}]}"#);
    let client = api::TestApiRestClient::new("http://127.0.0.1:9996", SharedTransport(cap.clone()));
    let items = client.query_items("bob".into()).await.unwrap();
    assert_eq!(items.len(), 1);
    let req = cap.take_captured();
    assert_eq!(req.method.as_str(), "QUERY");
    assert_eq!(
        req.uri.to_string(),
        "http://127.0.0.1:9996/rpc/items/search"
    );
    assert_eq!(
        serde_json::from_slice::<Value>(&req.body).unwrap(),
        json!({"q": "bob"})
    );
}

#[tokio::test]
async fn handles_201_204_205_and_non_2xx_errors() {
    // 201 Created
    let cap = CaptureTransport::new(StatusCode::CREATED, r#"{"item":{"id":7,"name":"alice"}}"#);
    let client = api::TestApiRestClient::new("http://127.0.0.1:9996", SharedTransport(cap.clone()));
    let created = client
        .create_item(api::CreateItemRequest {
            item: api::Item {
                id: 7,
                name: "alice".into(),
            },
        })
        .await
        .unwrap();
    assert_eq!(created.item.name, "alice");
    assert_eq!(cap.take_captured().method, Method::POST);

    // 204 No Content on DELETE
    let cap = CaptureTransport::new(StatusCode::NO_CONTENT, "");
    let client = api::TestApiRestClient::new("http://127.0.0.1:9996", SharedTransport(cap.clone()));
    client.delete_item(7).await.unwrap();
    let req = cap.take_captured();
    assert_eq!(req.method, Method::DELETE);
    assert_eq!(req.uri.to_string(), "http://127.0.0.1:9996/rpc/items/7");
    assert!(req.body.is_empty());
    assert!(req.headers.get(header::CONTENT_TYPE).is_none());

    // 204 on bodyless POST /rpc/items/purge
    let cap = CaptureTransport::new(StatusCode::NO_CONTENT, "");
    let client = api::TestApiRestClient::new("http://127.0.0.1:9996", SharedTransport(cap.clone()));
    client.purge_items().await.unwrap();
    let req = cap.take_captured();
    assert_eq!(req.method, Method::POST);
    assert!(req.body.is_empty());
    assert!(req.headers.get(header::CONTENT_TYPE).is_none());

    // 205 Reset Content returns default even when method has outputs.
    let cap = CaptureTransport::new(StatusCode::RESET_CONTENT, "");
    let client = api::TestApiRestClient::new("http://127.0.0.1:9996", SharedTransport(cap));
    let got = client
        .get_item(api::GetItemRequest {
            id: 7,
            details: None,
        })
        .await
        .unwrap();
    assert_eq!(got, api::GetItemResponse::default());

    // Non-2xx error restores source().
    let err_json = json!({
        "error": "UserNotFound",
        "code": 200,
        "msg": "user not found",
        "cause": "item 7 gone",
        "status": 404
    });
    let cap = CaptureTransport::new(StatusCode::NOT_FOUND, err_json.to_string());
    let client = api::TestApiRestClient::new("http://127.0.0.1:9996", SharedTransport(cap));
    let err = client
        .get_item(api::GetItemRequest {
            id: 7,
            details: None,
        })
        .await
        .unwrap_err();
    assert!(err.is(&api::WebrpcError::USER_NOT_FOUND));
    assert_eq!(err.cause.as_deref(), Some("item 7 gone"));
    assert_eq!(
        err.source().map(ToString::to_string).as_deref(),
        Some("item 7 gone")
    );
}
