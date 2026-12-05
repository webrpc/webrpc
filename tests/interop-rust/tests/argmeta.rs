//! ArgMeta (argmeta.json): method arguments and return values that carry a
//! json meta. Only a JSON schema can declare one; RIDL has no syntax for it.
//! Go uses the json name on the wire, and so do the Rust server and client.
//! The arguments and return values of a method travel as a JSON object, never
//! as an array of the values in order.

#[rustfmt::skip]
#[path = "../src/argmeta.gen.rs"]
mod argmeta;
// The same kind of arguments on REST routes (argmeta-rest.json).
#[rustfmt::skip]
#[path = "../src/argmeta_rest.gen.rs"]
mod argmeta_rest;

use std::sync::{Arc, Mutex};

use argmeta::{ArgMeta, ArgMetaClient, ArgMetaServer, Pair, RequestContext, WebrpcError};
use bytes::Bytes;
use http::{Request, Response, StatusCode};
use http_body_util::{BodyExt, Full};
use serde_json::{Value, json};

struct Api;

impl ArgMeta for Api {
    async fn rename(
        &self,
        _ctx: &RequestContext,
        user_id: u64,
        note: Option<String>,
        pair: Pair,
    ) -> Result<(String, u32, Pair), WebrpcError> {
        let note = note.unwrap_or_else(|| "-".into());
        Ok((format!("{user_id}:{note}"), note.len() as u32, pair))
    }

    async fn one(&self, _ctx: &RequestContext, first_name: String) -> Result<String, WebrpcError> {
        Ok(format!("{first_name}!"))
    }
}

async fn post(path: &str, body: &str) -> (StatusCode, Value) {
    let request = Request::builder()
        .method("POST")
        .uri(path)
        .header("content-type", "application/json")
        .body(Full::new(Bytes::from(body.to_owned())))
        .unwrap();
    let response = ArgMetaServer::new(Api).handle(request).await;
    let status = response.status();
    let bytes = response.into_body().collect().await.unwrap().to_bytes();
    (status, serde_json::from_slice(&bytes).unwrap())
}

#[tokio::test]
async fn server_reads_and_writes_the_json_names() {
    let (status, body) = post(
        "/rpc/ArgMeta/Rename",
        r#"{"user_id":7,"n":"hi","pair":{"a":"x"}}"#,
    )
    .await;
    assert_eq!(status, StatusCode::OK);
    assert_eq!(
        body,
        json!({"display_name": "7:hi", "c": 2, "pair": {"a": "x"}})
    );

    let (status, body) = post("/rpc/ArgMeta/One", r#"{"first_name":"Ada"}"#).await;
    assert_eq!(status, StatusCode::OK);
    assert_eq!(body, json!({"full_name": "Ada!"}));

    // The schema names are not the wire names.
    let (status, body) = post(
        "/rpc/ArgMeta/Rename",
        r#"{"userId":7,"note":"hi","pair":{"a":"x"}}"#,
    )
    .await;
    assert_eq!(status, StatusCode::BAD_REQUEST);
    assert!(
        body["cause"]
            .as_str()
            .unwrap()
            .contains("missing field `user_id`"),
        "{body}"
    );
}

#[tokio::test]
async fn server_arguments_must_be_a_json_object() {
    for (body, want) in [
        // serde would read these values in field order.
        (r#"[7,"hi",{"a":"x"}]"#, "invalid type: sequence"),
        (r#"[7,{"a":"x"}]"#, "invalid type: sequence"),
        (r#"[]"#, "invalid type: sequence"),
        // A struct argument is an object too.
        (r#"{"user_id":7,"pair":["x"]}"#, "invalid type: sequence"),
        // Duplicate keys and missing arguments are still errors.
        (
            r#"{"user_id":7,"user_id":8,"pair":{"a":"x"}}"#,
            "duplicate field `user_id`",
        ),
        (r#"{"user_id":7}"#, "missing field `pair`"),
    ] {
        let (status, response) = post("/rpc/ArgMeta/Rename", body).await;
        assert_eq!(status, StatusCode::BAD_REQUEST, "{body}");
        assert_eq!(response["error"], "WebrpcBadRequest", "{body}");
        let cause = response["cause"].as_str().unwrap();
        assert!(
            cause.starts_with("failed to unmarshal request data:") && cause.contains(want),
            "{body}: {cause}"
        );
    }
    let (status, _) = post("/rpc/ArgMeta/One", r#"["Ada"]"#).await;
    assert_eq!(status, StatusCode::BAD_REQUEST);
}

/// Answers every request with one response and keeps the request body.
struct Canned {
    status: StatusCode,
    body: &'static str,
    sent: Arc<Mutex<Option<Bytes>>>,
}

impl argmeta::Transport for Canned {
    type ResponseBody = Full<Bytes>;

    async fn send(
        &self,
        request: Request<argmeta::RequestBody>,
    ) -> Result<Response<Self::ResponseBody>, argmeta::BoxError> {
        let bytes = request.into_body().collect().await?.to_bytes();
        *self.sent.lock().unwrap() = Some(bytes);
        Ok(Response::builder()
            .status(self.status)
            .body(Full::new(Bytes::from_static(self.body.as_bytes())))
            .unwrap())
    }
}

fn client(
    status: StatusCode,
    body: &'static str,
) -> (ArgMetaClient<Canned>, Arc<Mutex<Option<Bytes>>>) {
    let sent = Arc::new(Mutex::new(None));
    let transport = Canned {
        status,
        body,
        sent: sent.clone(),
    };
    (ArgMetaClient::new("http://127.0.0.1:1", transport), sent)
}

#[tokio::test]
async fn client_writes_and_reads_the_json_names() {
    let (api, sent) = client(
        StatusCode::OK,
        r#"{"display_name":"d","c":3,"pair":{"a":"y"}}"#,
    );
    let got = api
        .rename(7, Some("hi".into()), Pair { a: "x".into() })
        .await
        .unwrap();
    assert_eq!(got, ("d".to_string(), 3, Pair { a: "y".into() }));
    let body: Value = serde_json::from_slice(&sent.lock().unwrap().take().unwrap()).unwrap();
    assert_eq!(body, json!({"user_id": 7, "n": "hi", "pair": {"a": "x"}}));

    // An absent optional argument is left out under its json name too.
    let (api, sent) = client(
        StatusCode::OK,
        r#"{"display_name":"d","c":3,"pair":{"a":"y"}}"#,
    );
    api.rename(8, None, Pair::default()).await.unwrap();
    let body: Value = serde_json::from_slice(&sent.lock().unwrap().take().unwrap()).unwrap();
    assert_eq!(body, json!({"user_id": 8, "pair": {"a": ""}}));

    let (api, sent) = client(StatusCode::OK, r#"{"full_name":"Ada!"}"#);
    assert_eq!(api.one("Ada".into()).await.unwrap(), "Ada!");
    let body: Value = serde_json::from_slice(&sent.lock().unwrap().take().unwrap()).unwrap();
    assert_eq!(body, json!({"first_name": "Ada"}));

    // The schema names are not the wire names.
    let (api, _) = client(StatusCode::OK, r#"{"fullName":"Ada!"}"#);
    let err = api.one("Ada".into()).await.unwrap_err();
    assert!(err.is(&WebrpcError::WEBRPC_BAD_RESPONSE), "{err}");
}

#[tokio::test]
async fn client_return_values_and_errors_must_be_json_objects() {
    for (body, want) in [
        (r#"["d",3,{"a":"y"}]"#, "invalid type: sequence"),
        (r#"[]"#, "invalid type: sequence"),
        (
            r#"{"display_name":"d","c":3,"pair":["y"]}"#,
            "invalid type: sequence",
        ),
        (
            r#"{"display_name":"d","display_name":"e","c":3,"pair":{"a":"y"}}"#,
            "duplicate field `display_name`",
        ),
        (r#"{"display_name":"d","c":3}"#, "missing field `pair`"),
    ] {
        let (api, _) = client(StatusCode::OK, body);
        let err = api.rename(7, None, Pair::default()).await.unwrap_err();
        assert!(err.is(&WebrpcError::WEBRPC_BAD_RESPONSE), "{body}: {err}");
        let cause = err.cause.as_deref().unwrap();
        assert!(
            cause.starts_with("failed to unmarshal JSON response body:") && cause.contains(want),
            "{body}: {cause}"
        );
    }

    // An error envelope sent as an array of its values is not an error envelope.
    let (api, _) = client(
        StatusCode::BAD_REQUEST,
        r#"["WebrpcBadRequest",-4,"bad request",null,400]"#,
    );
    let err = api.one("Ada".into()).await.unwrap_err();
    assert!(err.is(&WebrpcError::WEBRPC_BAD_RESPONSE), "{err}");
    assert!(
        err.cause
            .as_deref()
            .unwrap()
            .starts_with("failed to unmarshal server error:"),
        "{err}"
    );
    let (api, _) = client(
        StatusCode::BAD_REQUEST,
        r#"{"error":"WebrpcBadRequest","code":-4,"msg":"bad request","status":400}"#,
    );
    let err = api.one("Ada".into()).await.unwrap_err();
    assert!(err.is(&WebrpcError::WEBRPC_BAD_REQUEST), "{err}");
}

struct RestCanned {
    body: &'static str,
    sent: Arc<Mutex<Option<(String, String, Bytes)>>>,
}

impl argmeta_rest::Transport for RestCanned {
    type ResponseBody = Full<Bytes>;

    async fn send(
        &self,
        request: Request<argmeta_rest::RequestBody>,
    ) -> Result<Response<Self::ResponseBody>, argmeta_rest::BoxError> {
        let (parts, body) = request.into_parts();
        let bytes = body.collect().await?.to_bytes();
        *self.sent.lock().unwrap() = Some((parts.method.to_string(), parts.uri.to_string(), bytes));
        Ok(Response::builder()
            .status(StatusCode::OK)
            .body(Full::new(Bytes::from_static(self.body.as_bytes())))
            .unwrap())
    }
}

type RestSent = Arc<Mutex<Option<(String, String, Bytes)>>>;

fn rest_client(body: &'static str) -> (argmeta_rest::ArgMetaRestClient<RestCanned>, RestSent) {
    let sent = Arc::new(Mutex::new(None));
    let transport = RestCanned {
        body,
        sent: sent.clone(),
    };
    (
        argmeta_rest::ArgMetaRestClient::new("http://h", transport),
        sent,
    )
}

// On a REST route the URL binds an argument by its schema name and the body
// uses its json name. An argument with json = - that the URL does not bind is
// not sent; the generated method still takes it and compiles without an
// unused-variable warning (clippy runs on this file with -D warnings).
#[tokio::test]
async fn rest_client_binds_by_schema_name_and_writes_json_names() {
    let (api, sent) = rest_client(r#"{"full_name":"Ada L"}"#);
    let profile = argmeta_rest::Inner {
        display_name: "ada".into(),
    };
    let got = api
        .update(
            7,
            "Ada".into(),
            Some("hi".into()),
            "s3cret".into(),
            Some(profile),
        )
        .await
        .unwrap();
    assert_eq!(got, "Ada L");
    let (method, uri, body) = sent.lock().unwrap().take().unwrap();
    assert_eq!(
        (method.as_str(), uri.as_str()),
        ("POST", "http://h/rpc/users/7")
    );
    let body: Value = serde_json::from_slice(&body).unwrap();
    assert_eq!(
        body,
        json!({"display_name": "Ada", "n": "hi", "p": {"display_name": "ada"}})
    );

    // Every argument is skipped: nothing of them reaches the request.
    let (api, sent) = rest_client("{}");
    api.hide("s3cret".into(), Some("t0ken".into()))
        .await
        .unwrap();
    let (method, uri, body) = sent.lock().unwrap().take().unwrap();
    assert_eq!(
        (method.as_str(), uri.as_str()),
        ("POST", "http://h/rpc/hide")
    );
    assert_eq!(body.as_ref(), b"{}");

    // A query parameter has the schema name; the return value its json name.
    let (api, sent) = rest_client(r#"{"c":3}"#);
    assert_eq!(api.find("Ada".into()).await.unwrap(), 3);
    let (method, uri, _) = sent.lock().unwrap().take().unwrap();
    assert_eq!(
        (method.as_str(), uri.as_str()),
        ("GET", "http://h/rpc/users?firstName=Ada")
    );
    let (api, _) = rest_client(r#"[3]"#);
    let err = api.find("Ada".into()).await.unwrap_err();
    assert!(
        err.is(&argmeta_rest::WebrpcError::WEBRPC_BAD_RESPONSE),
        "{err}"
    );
}

struct RestApi;

impl argmeta_rest::ArgMetaRest for RestApi {
    async fn update(
        &self,
        _ctx: &argmeta_rest::RequestContext,
        user_id: u64,
        display_name: String,
        note: Option<String>,
        secret: String,
        profile: Option<argmeta_rest::Inner>,
    ) -> Result<String, argmeta_rest::WebrpcError> {
        Ok(format!(
            "{user_id}|{display_name}|{}|{secret}|{}",
            note.unwrap_or_else(|| "-".into()),
            profile.map_or_else(|| "-".into(), |p| p.display_name),
        ))
    }

    async fn hide(
        &self,
        _ctx: &argmeta_rest::RequestContext,
        secret: String,
        token: Option<String>,
    ) -> Result<(), argmeta_rest::WebrpcError> {
        // json = - arguments never arrive.
        assert_eq!((secret.as_str(), token), ("", None));
        Ok(())
    }

    async fn find(
        &self,
        _ctx: &argmeta_rest::RequestContext,
        first_name: String,
    ) -> Result<u32, argmeta_rest::WebrpcError> {
        Ok(first_name.len() as u32)
    }

    async fn put_wrap(
        &self,
        _ctx: &argmeta_rest::RequestContext,
        req: argmeta_rest::Wrap,
    ) -> Result<argmeta_rest::Wrap, argmeta_rest::WebrpcError> {
        Ok(req)
    }
}

async fn rest(
    method: &str,
    path: &str,
    content_type: Option<&str>,
    body: &'static str,
) -> (StatusCode, Option<String>, Value) {
    let mut request = Request::builder().method(method).uri(path);
    if let Some(content_type) = content_type {
        request = request.header("content-type", content_type);
    }
    let request = request.body(Full::new(Bytes::from(body))).unwrap();
    let response = argmeta_rest::ArgMetaRestServer::new(RestApi)
        .handle(request)
        .await;
    let status = response.status();
    let content_type = response
        .headers()
        .get("content-type")
        .map(|v| v.to_str().unwrap().to_string());
    let bytes = response.into_body().collect().await.unwrap().to_bytes();
    (
        status,
        content_type,
        serde_json::from_slice(&bytes).unwrap(),
    )
}

async fn rest_json(method: &str, path: &str, body: &'static str) -> (StatusCode, Value) {
    let (status, _, value) = rest(method, path, Some("application/json"), body).await;
    (status, value)
}

async fn rest_rejects(method: &str, path: &str, body: &'static str, want: &str) {
    let (status, value) = rest_json(method, path, body).await;
    assert_eq!(status, StatusCode::BAD_REQUEST, "{body}: {value}");
    assert_eq!(value["error"], "WebrpcBadRequest", "{body}: {value}");
    let cause = value["cause"].as_str().unwrap();
    assert!(
        cause.starts_with("failed to unmarshal request data:") && cause.contains(want),
        "{body}: {cause}"
    );
}

// The body of a REST route is decoded into a private struct of the route. It
// keeps the serde attributes of the fields and arguments, and it is read from
// a JSON object only, like every other struct.
#[tokio::test]
async fn rest_server_reads_the_body_by_json_names_from_an_object() {
    // A succinct request struct: renamed fields, at the top and nested.
    let full = r#"{"id":1,"inner":{"display_name":"a"},"opt_inner":{"display_name":"b"},"list":[{"display_name":"c"}],"mode":"OFF"}"#;
    let (status, value) = rest_json("PUT", "/rpc/wraps/7", full).await;
    assert_eq!(status, StatusCode::OK, "{value}");
    assert_eq!(
        value,
        json!({
            "id": 7, // the path wins over the body
            "inner": {"display_name": "a"},
            "opt_inner": {"display_name": "b"},
            "list": [{"display_name": "c"}],
            "mode": "OFF",
        })
    );
    // The schema names are not the wire names.
    rest_rejects(
        "PUT",
        "/rpc/wraps/7",
        r#"{"inner":{"displayName":"a"},"list":[],"mode":"ON"}"#,
        "missing field `display_name`",
    )
    .await;
    let (status, value) = rest_json(
        "PUT",
        "/rpc/wraps/7",
        r#"{"inner":{"display_name":"a"},"optInner":{"display_name":"b"},"list":[],"mode":"ON"}"#,
    )
    .await;
    assert_eq!(status, StatusCode::OK, "{value}");
    assert_eq!(value.get("opt_inner"), None, "optInner is an unknown key");

    // null: a required struct or list is its default, an optional one is
    // absent, and a null body is the default request.
    let (status, value) = rest_json(
        "PUT",
        "/rpc/wraps/7",
        r#"{"inner":null,"opt_inner":null,"list":null,"mode":"ON"}"#,
    )
    .await;
    assert_eq!(status, StatusCode::OK, "{value}");
    assert_eq!(
        value,
        json!({"id": 7, "inner": {"display_name": ""}, "list": [], "mode": "ON"})
    );
    let (status, value) = rest_json("PUT", "/rpc/wraps/7", "null").await;
    assert_eq!(status, StatusCode::OK, "{value}");
    assert_eq!(
        value,
        json!({"id": 7, "inner": {"display_name": ""}, "list": [], "mode": "ON"})
    );
    // null is not a default for a scalar, an enum or a list element.
    rest_rejects(
        "PUT",
        "/rpc/wraps/7",
        r#"{"inner":{"display_name":null},"list":[],"mode":"ON"}"#,
        "invalid type: null, expected a string",
    )
    .await;
    rest_rejects(
        "PUT",
        "/rpc/wraps/7",
        r#"{"inner":{"display_name":"a"},"list":[],"mode":null}"#,
        "expected enum Mode",
    )
    .await;
    rest_rejects(
        "PUT",
        "/rpc/wraps/7",
        r#"{"inner":{"display_name":"a"},"list":[null],"mode":"ON"}"#,
        "expected struct Inner",
    )
    .await;

    // Duplicate keys, at the top and nested, also for the key the path binds.
    for (body, want) in [
        (
            r#"{"inner":{"display_name":"a"},"inner":{"display_name":"b"},"list":[],"mode":"ON"}"#,
            "duplicate field `inner`",
        ),
        (
            r#"{"inner":{"display_name":"a","display_name":"b"},"list":[],"mode":"ON"}"#,
            "duplicate field `display_name`",
        ),
        (
            r#"{"inner":{"display_name":"a"},"list":[{"display_name":"a","display_name":"b"}],"mode":"ON"}"#,
            "duplicate field `display_name`",
        ),
        (
            r#"{"id":1,"id":2,"inner":{"display_name":"a"},"list":[],"mode":"ON"}"#,
            "duplicate field `id`",
        ),
    ] {
        rest_rejects("PUT", "/rpc/wraps/7", body, want).await;
    }

    // Arrays in place of objects, at the top and nested; an enum as an object.
    for (body, want) in [
        (
            r#"[1,{"display_name":"a"},null,[],"ON"]"#,
            "invalid type: sequence",
        ),
        ("[]", "invalid type: sequence"),
        (
            r#"{"inner":["a"],"list":[],"mode":"ON"}"#,
            "invalid type: sequence, expected struct Inner",
        ),
        (
            r#"{"inner":{"display_name":"a"},"opt_inner":["b"],"list":[],"mode":"ON"}"#,
            "invalid type: sequence, expected struct Inner",
        ),
        (
            r#"{"inner":{"display_name":"a"},"list":[["c"]],"mode":"ON"}"#,
            "invalid type: sequence, expected struct Inner",
        ),
        (
            r#"{"inner":{"display_name":"a"},"list":[],"mode":{"ON":null}}"#,
            "invalid type: map, expected enum Mode",
        ),
    ] {
        rest_rejects("PUT", "/rpc/wraps/7", body, want).await;
    }
}

#[tokio::test]
async fn rest_server_reads_arguments_by_json_names_from_an_object() {
    let (status, value) = rest_json(
        "POST",
        "/rpc/users/7",
        r#"{"display_name":"Ada","n":"hi","p":{"display_name":"ada"}}"#,
    )
    .await;
    assert_eq!(status, StatusCode::OK, "{value}");
    assert_eq!(value, json!({"full_name": "7|Ada|hi||ada"}));

    // The path binds userId by its schema name and wins over the body, where
    // the key is the json name. A json = - argument cannot be sent.
    let (status, value) = rest_json(
        "POST",
        "/rpc/users/7",
        r#"{"user_id":9,"display_name":"Ada","secret":"x","-":"y","n":null,"p":null}"#,
    )
    .await;
    assert_eq!(status, StatusCode::OK, "{value}");
    assert_eq!(value, json!({"full_name": "7|Ada|-||-"}));

    for (body, want) in [
        // The schema names are not the wire names.
        (r#"{"displayName":"Ada"}"#, "missing field `display_name`"),
        (
            r#"{"display_name":"Ada","p":{"displayName":"ada"}}"#,
            "missing field `display_name`",
        ),
        (
            r#"{"display_name":"Ada","display_name":"Bob"}"#,
            "duplicate field `display_name`",
        ),
        (
            r#"{"user_id":1,"user_id":2,"display_name":"Ada"}"#,
            "duplicate field `user_id`",
        ),
        (
            r#"{"display_name":"Ada","n":"a","n":"b"}"#,
            "duplicate field `n`",
        ),
        (r#"[7,"Ada"]"#, "invalid type: sequence"),
        (
            r#"{"display_name":"Ada","p":["ada"]}"#,
            "invalid type: sequence, expected struct Inner",
        ),
    ] {
        rest_rejects("POST", "/rpc/users/7", body, want).await;
    }
    // An empty or null body is the default request: displayName is then "".
    for body in ["", "null"] {
        let (status, value) = rest_json("POST", "/rpc/users/7", body).await;
        assert_eq!(status, StatusCode::OK, "{value}");
        assert_eq!(value, json!({"full_name": "7||-||-"}));
    }

    // GET: the query parameter has the schema name, the return value its json name.
    let (status, value) = rest_json("GET", "/rpc/users?firstName=Ada", "").await;
    assert_eq!(status, StatusCode::OK, "{value}");
    assert_eq!(value, json!({"c": 3}));
    let (status, value) = rest_json("GET", "/rpc/users?first_name=Ada", "").await;
    assert_eq!(status, StatusCode::BAD_REQUEST, "{value}");
    assert_eq!(value["cause"], "missing query param 'firstName'");
}

// A route with a body whose arguments are all skipped or bound by the URL has
// no body field. The Rust client sends {} there, as Go does, and the server
// takes {}, no body at all, null, and any other JSON object.
#[tokio::test]
async fn rest_route_without_body_fields_takes_an_empty_object() {
    for (content_type, body) in [
        (Some("application/json"), "{}"),
        (None, ""),
        (Some("application/json"), "null"),
        (Some("application/json"), r#"{"secret":"x","token":"y"}"#),
    ] {
        let (status, _, value) = rest("POST", "/rpc/hide", content_type, body).await;
        assert_eq!(status, StatusCode::OK, "{body:?}: {value}");
        assert_eq!(value, json!({}));
    }
    // The schema counts a skipped argument as a body field, so the content
    // type is checked, as in Go.
    let (status, _, value) = rest("POST", "/rpc/hide", Some("text/plain"), "{}").await;
    assert_eq!(status, StatusCode::BAD_REQUEST, "{value}");
    assert!(
        value["cause"]
            .as_str()
            .unwrap()
            .starts_with("unsupported Content-Type"),
        "{value}"
    );
    // It is still an object or null.
    for body in ["[]", r#"["x"]"#, "1", r#""x""#] {
        rest_rejects("POST", "/rpc/hide", body, "invalid type: ").await;
    }
}

struct RestLoopback(argmeta_rest::ArgMetaRestServer<RestApi>);

impl argmeta_rest::Transport for RestLoopback {
    type ResponseBody = argmeta_rest::ResponseBody;

    async fn send(
        &self,
        request: Request<argmeta_rest::RequestBody>,
    ) -> Result<Response<Self::ResponseBody>, argmeta_rest::BoxError> {
        // What the client sends on a body route is what Go sends: JSON, never nothing.
        if request.method() != "GET" {
            assert_eq!(
                request.headers().get("content-type").unwrap(),
                "application/json"
            );
        }
        Ok(self.0.handle(request).await)
    }
}

#[tokio::test]
async fn rest_client_and_server_agree() {
    let api = argmeta_rest::ArgMetaRestClient::new(
        "http://h",
        RestLoopback(argmeta_rest::ArgMetaRestServer::new(RestApi)),
    );
    let inner = |s: &str| argmeta_rest::Inner {
        display_name: s.into(),
    };
    assert_eq!(
        api.update(7, "Ada".into(), None, "s3cret".into(), Some(inner("ada")))
            .await
            .unwrap(),
        "7|Ada|-||ada"
    );
    // Every argument is skipped: the client sends {} and the server takes it.
    api.hide("s3cret".into(), Some("t0ken".into()))
        .await
        .unwrap();
    assert_eq!(api.find("Ada".into()).await.unwrap(), 3);
    let wrap = argmeta_rest::Wrap {
        id: 7,
        inner: inner("a"),
        opt_inner: Some(inner("b")),
        list: vec![inner("c")],
        mode: argmeta_rest::Mode::Off,
    };
    assert_eq!(api.put_wrap(wrap.clone()).await.unwrap(), wrap);
}
