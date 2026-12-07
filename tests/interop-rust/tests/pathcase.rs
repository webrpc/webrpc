use std::process::Command;
use std::time::Duration;

use http_body_util::{BodyExt, Full};

#[rustfmt::skip]
#[path = "../src/pathcase.gen.rs"]
mod pathcase;

#[rustfmt::skip]
#[path = "../src/pathcase_rest.gen.rs"]
mod pathcase_rest;

struct PathCaseImpl;

impl pathcase::PathCase for PathCaseImpl {
    async fn get_user(
        &self,
        _ctx: &pathcase::RequestContext,
        id: u64,
    ) -> Result<String, pathcase::WebrpcError> {
        Ok(format!("user-{id}"))
    }

    async fn ping(&self, _ctx: &pathcase::RequestContext) -> Result<(), pathcase::WebrpcError> {
        Ok(())
    }
}

struct PathCaseRestImpl;

impl pathcase_rest::PathCaseRest for PathCaseRestImpl {
    async fn get_user(
        &self,
        _ctx: &pathcase_rest::RequestContext,
        id: u64,
    ) -> Result<String, pathcase_rest::WebrpcError> {
        Ok(format!("user-{id}"))
    }

    async fn ping(
        &self,
        _ctx: &pathcase_rest::RequestContext,
    ) -> Result<(), pathcase_rest::WebrpcError> {
        Ok(())
    }

    async fn list_users(
        &self,
        _ctx: &pathcase_rest::RequestContext,
    ) -> Result<Vec<String>, pathcase_rest::WebrpcError> {
        Ok(vec!["alice".into(), "bob".into()])
    }
}

fn json_post(path: &str, body: &'static [u8]) -> http::Request<Full<bytes::Bytes>> {
    http::Request::post(path)
        .header("content-type", "application/json")
        .body(Full::new(bytes::Bytes::from_static(body)))
        .unwrap()
}

#[tokio::test]
async fn pathcase_rest_mixed_in_memory() {
    let server = pathcase_rest::PathCaseRestServer::new(PathCaseRestImpl);

    // Unrouted RPC method answers on camelCase path.
    let resp = server
        .handle(json_post("/v1/pathCaseRest/getUser", br#"{"id":7}"#))
        .await;
    assert_eq!(resp.status(), http::StatusCode::OK);
    let body = resp.into_body().collect().await.unwrap().to_bytes();
    let v: serde_json::Value = serde_json::from_slice(&body).unwrap();
    assert_eq!(v, serde_json::json!({"name": "user-7"}));

    // Literal default path 404s.
    let resp = server
        .handle(json_post("/v1/PathCaseRest/GetUser", br#"{"id":7}"#))
        .await;
    assert_eq!(resp.status(), http::StatusCode::NOT_FOUND);

    // Routed method answers on GET /v1/Users exactly as written.
    let req = http::Request::get("/v1/Users")
        .body(Full::new(bytes::Bytes::new()))
        .unwrap();
    let resp = server.handle(req).await;
    assert_eq!(resp.status(), http::StatusCode::OK);
    let body = resp.into_body().collect().await.unwrap().to_bytes();
    let v: serde_json::Value = serde_json::from_slice(&body).unwrap();
    assert_eq!(v, serde_json::json!({"names": ["alice", "bob"]}));

    // Both spellings of the routed method's default path 404.
    for p in ["/v1/pathCaseRest/listUsers", "/v1/PathCaseRest/ListUsers"] {
        let resp = server.handle(json_post(p, b"{}")).await;
        assert_eq!(resp.status(), http::StatusCode::NOT_FOUND, "POST {p}");
    }
}

#[tokio::test(flavor = "multi_thread")]
async fn pathcase_interop_with_go() {
    let webrpc_test = match std::env::var("WEBRPC_TEST") {
        Ok(p) if !p.is_empty() => p,
        _ => return,
    };

    // 1. Go client -> Rust server.
    let listener = tokio::net::TcpListener::bind("127.0.0.1:0").await.unwrap();
    let rust_addr = listener.local_addr().unwrap();
    let server = pathcase::PathCaseServer::new(PathCaseImpl);
    tokio::spawn(async move {
        loop {
            let Ok((io, _)) = listener.accept().await else {
                break;
            };
            let svc = hyper_util::service::TowerToHyperService::new(server.clone());
            tokio::spawn(async move {
                let _ = hyper::server::conn::http1::Builder::new()
                    .serve_connection(hyper_util::rt::TokioIo::new(io), svc)
                    .await;
            });
        }
    });

    let status = Command::new(&webrpc_test)
        .args(["-client", "-pathcase", &format!("-url=http://{rust_addr}")])
        .status()
        .unwrap();
    assert!(status.success(), "Go client -> Rust pathcase server failed");

    // 2. Rust client -> Go server.
    let probe = std::net::TcpListener::bind("127.0.0.1:0").unwrap();
    let go_port = probe.local_addr().unwrap().port();
    drop(probe);

    struct ChildGuard(std::process::Child);
    impl Drop for ChildGuard {
        fn drop(&mut self) {
            let _ = self.0.kill();
            let _ = self.0.wait();
        }
    }

    let mut child = ChildGuard(
        Command::new(&webrpc_test)
            .args([
                "-server",
                "-pathcase",
                &format!("-port={go_port}"),
                "-timeout=2m",
            ])
            .spawn()
            .unwrap(),
    );

    let go_url = format!("http://127.0.0.1:{go_port}");
    for _ in 0..100 {
        assert!(
            child.0.try_wait().unwrap().is_none(),
            "Go pathcase server exited before accepting connections"
        );
        if std::net::TcpStream::connect(("127.0.0.1", go_port)).is_ok() {
            break;
        }
        tokio::time::sleep(Duration::from_millis(20)).await;
    }

    let client = pathcase::PathCaseClient::new(&go_url, reqwest::Client::new());
    let name = client.get_user(42).await.unwrap();
    assert_eq!(name, "user-42");
    client.ping().await.unwrap();
}
