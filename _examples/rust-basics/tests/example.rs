//! A port of _examples/golang-basics/example_test.go: the generated client
//! against the example server over loopback.

use std::collections::BTreeMap;
use std::time::Duration;

use rust_basics::example::{
    ExampleClient, GetUserRequest, Intent, Kind, SearchFilter, User, WebrpcError, WebrpcErrorKind,
};

/// Serves the example on a free loopback port and returns a client for it.
async fn client() -> ExampleClient<reqwest::Client> {
    let listener = tokio::net::TcpListener::bind("127.0.0.1:0").await.unwrap();
    let url = format!("http://{}", listener.local_addr().unwrap());
    tokio::spawn(async move { axum::serve(listener, rust_basics::router()).await });
    let http = reqwest::Client::builder()
        .timeout(Duration::from_secs(2))
        .build()
        .unwrap();
    ExampleClient::new(url, http)
}

#[tokio::test]
async fn ping() {
    client().await.ping().await.unwrap();
}

#[tokio::test]
async fn status() {
    assert!(client().await.status().await.unwrap());
}

#[tokio::test]
async fn version() {
    let version = client().await.version().await.unwrap();
    assert_eq!(version.webrpc_version, rust_basics::example::WEBRPC_VERSION);
    assert_eq!(version.schema_version, "v1.0.0");
    assert_eq!(
        version.schema_hash,
        rust_basics::example::WEBRPC_SCHEMA_HASH
    );
}

#[tokio::test]
async fn deprecated_user_endpoint() {
    let req = GetUserRequest {
        user_id: 42,
        prefs: BTreeMap::from([("a".to_owned(), "1".to_owned())]),
    };
    let err = client().await.get_user(req).await.unwrap_err();
    assert!(err.is(&WebrpcError::WEBRPC_BAD_REQUEST), "{err}");
}

#[tokio::test]
async fn get_user() {
    let client = client().await;

    let req = GetUserRequest {
        user_id: 12,
        prefs: BTreeMap::from([("a".to_owned(), "1".to_owned())]),
    };
    let resp = client.get_user_v2(req).await.unwrap();
    assert_eq!(resp.code, 200);
    assert_eq!(
        resp.user,
        User {
            id: 12,
            username: "hihi".to_owned(),
            role: String::new(),
            kind: Kind::Admin,
            intent: Intent::OpenSession,
        }
    );

    // A schema error arrives as that error.
    let req = GetUserRequest {
        user_id: 911,
        ..GetUserRequest::default()
    };
    let err = client.get_user_v2(req).await.unwrap_err();
    assert!(err.is(&WebrpcError::USER_NOT_FOUND));
    assert_eq!(err.kind(), Some(WebrpcErrorKind::UserNotFound));
    assert_eq!(err.http_status, 404);
    assert!(err.to_string().contains("not found"), "{err}");

    // With its cause.
    let req = GetUserRequest {
        user_id: 31337,
        ..GetUserRequest::default()
    };
    let err = client.get_user_v2(req).await.unwrap_err();
    assert!(err.is(&WebrpcError::USER_NOT_FOUND));
    assert_eq!(err.cause.as_deref(), Some("unknown user id 31337"));

    let (name, user) = client
        .find_user(SearchFilter {
            q: "joe".to_owned(),
        })
        .await
        .unwrap();
    assert_eq!(name, "joe");
    assert_eq!(
        user,
        User {
            id: 123,
            username: "joe".to_owned(),
            ..User::default()
        }
    );
}

#[tokio::test]
async fn intents() {
    let client = client().await;
    assert_eq!(
        client.get_intents().await.unwrap(),
        [
            Intent::OpenSession,
            Intent::CloseSession,
            Intent::ValidateSession
        ]
    );
    let count = client.count_intents(1).await.unwrap();
    assert_eq!(count[&Intent::CloseSession], 2);
    assert_eq!(count.len(), 3);
}
