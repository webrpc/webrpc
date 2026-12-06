//! A port of _examples/golang-basics/example_test.go: the generated client
//! against the example server over loopback.

use std::collections::BTreeMap;
use std::time::Duration;

use rust_basics::example::{
    DownloadAvatarRequest, ExampleClient, FileBody, GetUserRequest, Intent, Kind, SearchFilter,
    ServerOptions, UploadAvatarRequest, User, WebrpcError, WebrpcErrorKind, WebrpcFile,
};

/// Serves the example on a free loopback port and returns a client for it.
async fn client() -> ExampleClient<reqwest::Client> {
    serve(rust_basics::router(), Duration::from_secs(2)).await
}

async fn serve(router: axum::Router, timeout: Duration) -> ExampleClient<reqwest::Client> {
    let listener = tokio::net::TcpListener::bind("127.0.0.1:0").await.unwrap();
    let url = format!("http://{}", listener.local_addr().unwrap());
    tokio::spawn(async move { axum::serve(listener, router).await });
    let http = reqwest::Client::builder().timeout(timeout).build().unwrap();
    ExampleClient::new(url, http)
}

fn avatar(content: impl Into<bytes::Bytes>) -> WebrpcFile {
    let content = content.into();
    WebrpcFile {
        name: Some("me.png".to_owned()),
        content_type: Some("image/png".to_owned()),
        size: Some(content.len() as u64),
        body: FileBody::from_bytes(content),
    }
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
    #[expect(deprecated)]
    let err = client().await.get_user(&req).await.unwrap_err();
    assert!(err.is(&WebrpcError::WEBRPC_ENDPOINT), "{err}");
}

#[tokio::test]
async fn get_user() {
    let client = client().await;

    let req = GetUserRequest {
        user_id: 12,
        prefs: BTreeMap::from([("a".to_owned(), "1".to_owned())]),
    };
    let resp = client.get_user_v2(&req).await.unwrap();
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
    let err = client.get_user_v2(&req).await.unwrap_err();
    assert!(err.is(&WebrpcError::USER_NOT_FOUND));
    assert_eq!(err.kind(), Some(WebrpcErrorKind::UserNotFound));
    assert_eq!(err.http_status, 404);
    assert!(err.to_string().contains("not found"), "{err}");

    // With its cause.
    let req = GetUserRequest {
        user_id: 31337,
        ..GetUserRequest::default()
    };
    let err = client.get_user_v2(&req).await.unwrap_err();
    assert!(err.is(&WebrpcError::USER_NOT_FOUND));
    assert_eq!(err.cause.as_deref(), Some("unknown user id 31337"));

    let (name, user) = client
        .find_user(&SearchFilter {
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

#[tokio::test]
async fn upload_download_avatar() {
    let client = client().await;
    let content: &[u8] = b"not really a png \x00\x01\xff";

    let req = UploadAvatarRequest {
        user_id: 77,
        avatar: avatar(content),
    };
    let resp = client.upload_avatar(req).await.unwrap();
    assert_eq!(resp.size, content.len() as u64);

    let file = client
        .download_avatar(&DownloadAvatarRequest { user_id: 77 })
        .await
        .unwrap();
    assert_eq!(file.name.as_deref(), Some("me.png"));
    assert_eq!(file.content_type.as_deref(), Some("image/png"));
    assert_eq!(file.size, Some(content.len() as u64));
    assert_eq!(file.body.bytes().await.unwrap(), content);

    // Errors on download methods still arrive as the webrpc JSON error envelope.
    let err = client
        .download_avatar(&DownloadAvatarRequest { user_id: 999_999 })
        .await
        .unwrap_err();
    assert!(err.is(&WebrpcError::USER_NOT_FOUND), "{err}");
}

/// A port of TestLargeStreamingUpload: an upload above the default 32 MiB
/// limit is refused, and accepted once max_body_size is raised.
#[tokio::test]
async fn large_streaming_upload() {
    const SIZE: usize = 40 << 20;
    let payload: bytes::Bytes = (0..SIZE)
        .map(|i| (i * 31) as u8)
        .collect::<Vec<u8>>()
        .into();
    let timeout = Duration::from_secs(60);

    // The streamed avatar's handler sees the limit as a read error.
    let client = serve(rust_basics::router(), timeout).await;
    let req = UploadAvatarRequest {
        user_id: 1,
        avatar: avatar(payload.clone()),
    };
    let err = client.upload_avatar(req).await.unwrap_err();
    assert!(err.is(&WebrpcError::WEBRPC_BAD_REQUEST), "{err}");

    let options = ServerOptions {
        max_body_size: SIZE + (1 << 20),
        ..ServerOptions::default()
    };
    let client = serve(rust_basics::router_with_options(options), timeout).await;
    let req = UploadAvatarRequest {
        user_id: 1,
        avatar: avatar(payload.clone()),
    };
    assert_eq!(client.upload_avatar(req).await.unwrap().size, SIZE as u64);
    let file = client
        .download_avatar(&DownloadAvatarRequest { user_id: 1 })
        .await
        .unwrap();
    assert!(file.body.bytes().await.unwrap() == payload);
}
