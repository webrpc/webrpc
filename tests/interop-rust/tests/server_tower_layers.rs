//! tower-http layers that answer a request themselves, such as `CorsLayer` and
//! `TimeoutLayer`, need a response body that implements `Default`. The
//! generated `ResponseBody` does, so they wrap the generated server as it is,
//! without boxing its body.

#[rustfmt::skip]
#[path = "../src/argmeta.gen.rs"]
mod argmeta;

use std::future::poll_fn;
use std::time::Duration;

use argmeta::{ArgMeta, ArgMetaServer, Pair, RequestContext, ResponseBody, WebrpcError};
use bytes::Bytes;
use http::{Method, Request, Response, StatusCode};
use http_body::Body as _;
use http_body_util::{BodyExt, Full};
use tower_http::cors::CorsLayer;
use tower_http::timeout::TimeoutLayer;
use tower_layer::Layer;
use tower_service::Service;

struct Api;

impl ArgMeta for Api {
    async fn rename(
        &self,
        _ctx: &RequestContext,
        _user_id: u64,
        _note: Option<String>,
        pair: Pair,
    ) -> Result<(String, u32, Pair), WebrpcError> {
        Ok((String::new(), 0, pair))
    }

    async fn one(&self, _ctx: &RequestContext, first_name: String) -> Result<String, WebrpcError> {
        Ok(format!("{first_name}!"))
    }
}

async fn call<S, B>(
    service: &mut S,
    request: Request<Full<Bytes>>,
) -> (StatusCode, http::HeaderMap, Bytes)
where
    S: Service<Request<Full<Bytes>>, Response = Response<B>>,
    S::Error: std::fmt::Debug,
    B: http_body::Body<Data = Bytes>,
    B::Error: std::fmt::Debug,
{
    poll_fn(|cx| service.poll_ready(cx)).await.unwrap();
    let response = service.call(request).await.unwrap();
    let (parts, body) = response.into_parts();
    (
        parts.status,
        parts.headers,
        body.collect().await.unwrap().to_bytes(),
    )
}

fn one_request() -> Request<Full<Bytes>> {
    Request::post("/rpc/ArgMeta/One")
        .header("content-type", "application/json")
        .body(Full::new(Bytes::from_static(br#"{"first_name":"Ada"}"#)))
        .unwrap()
}

#[tokio::test]
async fn default_response_body_is_empty() {
    let body = ResponseBody::default();
    assert!(body.is_end_stream());
    assert!(body.collect().await.unwrap().to_bytes().is_empty());
}

#[tokio::test]
async fn cors_layer_wraps_the_server() {
    let mut service = CorsLayer::permissive().layer(ArgMetaServer::new(Api));

    // CorsLayer answers a preflight itself, with a default body.
    let preflight = Request::builder()
        .method(Method::OPTIONS)
        .uri("/rpc/ArgMeta/One")
        .header("origin", "https://example.com")
        .header("access-control-request-method", "POST")
        .body(Full::new(Bytes::new()))
        .unwrap();
    let (status, headers, body) = call(&mut service, preflight).await;
    assert_eq!(status, StatusCode::OK);
    assert_eq!(headers["access-control-allow-origin"], "*");
    assert!(body.is_empty());

    let (status, headers, body) = call(&mut service, one_request()).await;
    assert_eq!(status, StatusCode::OK);
    assert_eq!(headers["access-control-allow-origin"], "*");
    assert_eq!(&body[..], br#"{"full_name":"Ada!"}"#);
}

#[tokio::test]
async fn timeout_layer_wraps_the_server() {
    let mut service =
        TimeoutLayer::with_status_code(StatusCode::REQUEST_TIMEOUT, Duration::from_secs(5))
            .layer(ArgMetaServer::new(Api));
    let (status, _, body) = call(&mut service, one_request()).await;
    assert_eq!(status, StatusCode::OK);
    assert_eq!(&body[..], br#"{"full_name":"Ada!"}"#);
}
