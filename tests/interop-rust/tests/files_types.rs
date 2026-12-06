//! The file types of plan section 3.8: the JSON form of each file field shape
//! and FileBody.

#[rustfmt::skip]
#[path = "../src/files_types.gen.rs"]
mod api;

use std::collections::VecDeque;
use std::pin::Pin;
use std::task::{Context, Poll};

use api::{FileBody, Upload, WebrpcFile};
use bytes::Bytes;
use http_body::{Body, Frame};
use serde_json::{Value, json};

fn files(n: usize) -> Vec<WebrpcFile> {
    (0..n).map(|_| WebrpcFile::default()).collect()
}

fn read(value: Value) -> Result<Upload, serde_json::Error> {
    serde_json::from_value(value)
}

#[test]
fn webrpc_file_is_null_and_reads_any_value() {
    let file = WebrpcFile {
        name: Some("a.txt".to_owned()),
        content_type: Some("text/plain".to_owned()),
        size: Some(5),
        body: FileBody::from_bytes("hello"),
    };
    assert_eq!(serde_json::to_value(&file).unwrap(), Value::Null);
    for value in [
        json!(null),
        json!({"name": "x"}),
        json!([1]),
        json!("s"),
        json!(7),
    ] {
        let file: WebrpcFile = serde_json::from_value(value).unwrap();
        assert!(file.name.is_none() && file.content_type.is_none() && file.size.is_none());
    }
}

#[test]
fn written_forms() {
    // file: null; file? None: omitted; []file: one null per file; []file? None: [].
    let upload = Upload {
        name: "a".to_owned(),
        files: files(2),
        ..Upload::default()
    };
    assert_eq!(
        serde_json::to_value(&upload).unwrap(),
        json!({"name": "a", "file": null, "files": [null, null], "moreFiles": []})
    );

    // file? Some: null; []file? Some: one null per file.
    let upload = Upload {
        maybe: Some(WebrpcFile::default()),
        more_files: Some(files(3)),
        ..Upload::default()
    };
    assert_eq!(
        serde_json::to_value(&upload).unwrap(),
        json!({"name": "", "file": null, "maybe": null, "files": [], "moreFiles": [null, null, null]})
    );
}

#[test]
fn read_forms() {
    // file: the key may be missing, and any value is a default file.
    read(json!({"name": "a", "files": []})).unwrap();
    read(json!({"name": "a", "file": {"x": 1}, "files": []})).unwrap();

    // file?: always None; the multipart part decides.
    for maybe in [json!(null), json!({}), json!("x")] {
        let upload = read(json!({"name": "a", "maybe": maybe, "files": []})).unwrap();
        assert!(upload.maybe.is_none());
    }

    // []file: an array whose length is the declared count.
    let upload = read(json!({"name": "a", "files": [null, {}, 3]})).unwrap();
    assert_eq!(upload.files.len(), 3);
    assert!(read(json!({"name": "a"})).is_err(), "missing []file");
    assert!(
        read(json!({"name": "a", "files": null})).is_err(),
        "null []file"
    );
    assert!(
        read(json!({"name": "a", "files": {}})).is_err(),
        "[]file not an array"
    );

    // []file?: missing or null is None, an array is Some with its count.
    let upload = read(json!({"name": "a", "files": []})).unwrap();
    assert!(upload.more_files.is_none());
    let upload = read(json!({"name": "a", "files": [], "moreFiles": null})).unwrap();
    assert!(upload.more_files.is_none());
    let upload = read(json!({"name": "a", "files": [], "moreFiles": []})).unwrap();
    assert_eq!(upload.more_files.map(|files| files.len()), Some(0));
    let upload = read(json!({"name": "a", "files": [], "moreFiles": [null, null]})).unwrap();
    assert_eq!(upload.more_files.map(|files| files.len()), Some(2));
}

/// A body that yields the given frames, then ends. It is not Unpin.
struct Frames {
    frames: VecDeque<Result<Frame<Bytes>, std::io::Error>>,
    _pin: std::marker::PhantomPinned,
}

fn frames(frames: Vec<Result<Frame<Bytes>, std::io::Error>>) -> Frames {
    Frames {
        frames: frames.into(),
        _pin: std::marker::PhantomPinned,
    }
}

impl Body for Frames {
    type Data = Bytes;
    type Error = std::io::Error;

    fn poll_frame(
        self: Pin<&mut Self>,
        _cx: &mut Context<'_>,
    ) -> Poll<Option<Result<Frame<Bytes>, Self::Error>>> {
        // SAFETY: frames is never pinned; only the PhantomPinned marker is.
        let frames = unsafe { &mut self.get_unchecked_mut().frames };
        Poll::Ready(frames.pop_front())
    }
}

fn data(s: &'static str) -> Result<Frame<Bytes>, std::io::Error> {
    Ok(Frame::data(Bytes::from_static(s.as_bytes())))
}

async fn chunks(mut body: FileBody) -> Vec<Bytes> {
    let mut out = Vec::new();
    while let Some(chunk) = body.chunk().await {
        out.push(chunk.unwrap());
    }
    out
}

#[tokio::test]
async fn file_body_from_bytes() {
    assert_eq!(chunks(FileBody::from_bytes("hello")).await, ["hello"]);
    assert!(chunks(FileBody::from_bytes("")).await.is_empty());
    assert!(chunks(FileBody::empty()).await.is_empty());
    assert!(chunks(FileBody::default()).await.is_empty());
    assert_eq!(
        FileBody::from_bytes(vec![1, 2]).bytes().await.unwrap(),
        [1, 2][..]
    );
    assert_eq!(FileBody::empty().bytes().await.unwrap(), Bytes::new());

    // As an http_body::Body.
    let body = FileBody::from_bytes("hello");
    assert_eq!(body.size_hint().exact(), Some(5));
    assert!(!body.is_end_stream());
    assert!(FileBody::empty().is_end_stream());
}

#[tokio::test]
async fn file_body_from_body() {
    // Empty data frames and trailers are skipped.
    let body = frames(vec![
        data("a"),
        data(""),
        Ok(Frame::trailers(http::HeaderMap::new())),
        data("b"),
    ]);
    assert_eq!(chunks(FileBody::from_body(body)).await, ["a", "b"]);

    let body = frames(vec![data("a"), data("b")]);
    assert_eq!(FileBody::from_body(body).bytes().await.unwrap(), "ab");

    // An error of the body is the error of chunk and bytes.
    let mut body = FileBody::from_body(frames(vec![data("a"), Err(std::io::Error::other("boom"))]));
    assert_eq!(body.chunk().await.unwrap().unwrap(), "a");
    assert_eq!(body.chunk().await.unwrap().unwrap_err().to_string(), "boom");
    let body = FileBody::from_body(frames(vec![data("a"), Err(std::io::Error::other("boom"))]));
    assert_eq!(body.bytes().await.unwrap_err().to_string(), "boom");

    // From another FileBody, and through http_body_util.
    let body = FileBody::from_body(FileBody::from_bytes("x"));
    let collected = http_body_util::BodyExt::collect(body).await.unwrap();
    assert_eq!(collected.to_bytes(), "x");
}

#[test]
fn marker_traits() {
    fn assert_send_sync_unpin<T: Send + Sync + Unpin + 'static>() {}
    assert_send_sync_unpin::<FileBody>();
    assert_send_sync_unpin::<WebrpcFile>();
    assert_send_sync_unpin::<Upload>();

    fn assert_send<T: Send>(_: &T) {}
    let mut body = FileBody::empty();
    assert_send(&body.chunk());
    assert_send(&FileBody::empty().bytes());

    assert_eq!(
        format!("{:?}", FileBody::from_bytes("abc")),
        "FileBody { len: 3 }"
    );
    assert_eq!(
        format!("{:?}", FileBody::from_body(FileBody::empty())),
        "FileBody { .. }"
    );
}

#[tokio::test]
async fn body_error_source_delegates() {
    #[derive(Debug)]
    struct InnerErr;
    impl std::fmt::Display for InnerErr {
        fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
            f.write_str("inner cause")
        }
    }
    impl std::error::Error for InnerErr {}

    #[derive(Debug)]
    struct OuterErr(InnerErr);
    impl std::fmt::Display for OuterErr {
        fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
            f.write_str("outer error")
        }
    }
    impl std::error::Error for OuterErr {
        fn source(&self) -> Option<&(dyn std::error::Error + 'static)> {
            Some(&self.0)
        }
    }

    let mut body =
        FileBody::from_body(frames(vec![Err(std::io::Error::other(OuterErr(InnerErr)))]));
    let frame = http_body_util::BodyExt::frame(&mut body)
        .await
        .expect("frame");
    let body_err = frame.expect_err("expected BodyError");
    assert_eq!(body_err.to_string(), "outer error");
    let source = std::error::Error::source(&body_err).expect("source should delegate");
    assert_eq!(source.to_string(), "inner cause");
}

#[test]
fn webrpc_file_from_bytes() {
    let file = WebrpcFile::from_bytes(&b"hello"[..])
        .with_name("a.txt")
        .with_content_type("text/plain");
    assert_eq!(file.name.as_deref(), Some("a.txt"));
    assert_eq!(file.content_type.as_deref(), Some("text/plain"));
    assert_eq!(file.size, Some(5));
    assert_eq!(file.body.size_hint().exact(), Some(5));
}
