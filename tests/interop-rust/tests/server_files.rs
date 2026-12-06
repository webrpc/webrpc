//! Uploads and downloads of the generated server (plan section 3.8), with
//! hand-built multipart bodies passed to `handle`.

#[rustfmt::skip]
#[path = "../src/server_files.gen.rs"]
mod api;

#[rustfmt::skip]
#[path = "../src/server_files_client.gen.rs"]
mod client;

use std::collections::VecDeque;
use std::pin::Pin;
use std::sync::{Arc, Mutex};
use std::task::{Context, Poll, Waker};

use api::{
    Doc, FileBody, Info, Renamed, RenamedInfo, RequestContext, ResponseBody, ServerFiles,
    ServerFilesServer, ServerOptions, Stored, WebrpcError, WebrpcFile,
};
use bytes::Bytes;
use http::{HeaderMap, Method, Request, StatusCode};
use http_body::Frame;
use http_body_util::BodyExt;
use serde_json::{Value, json};

struct Service;

async fn info(file: WebrpcFile) -> Result<Info, WebrpcError> {
    let content = file
        .body
        .bytes()
        .await
        .map_err(|err| WebrpcError::WEBRPC_BAD_REQUEST.with_cause(err))?;
    Ok(Info {
        name: file.name,
        content_type: file.content_type,
        content: String::from_utf8_lossy(&content).into_owned(),
    })
}

async fn infos(files: Vec<WebrpcFile>) -> Result<Vec<Info>, WebrpcError> {
    let mut infos = Vec::new();
    for file in files {
        infos.push(info(file).await?);
    }
    Ok(infos)
}

async fn renamed_info(doc: Renamed) -> Result<RenamedInfo, WebrpcError> {
    let docs = match doc.docs {
        Some(files) => Some(infos(files).await?),
        None => None,
    };
    Ok(RenamedInfo {
        title: doc.title,
        main: info(doc.main).await?,
        docs,
        parts: infos(doc.parts).await?,
    })
}

impl ServerFiles for Service {
    async fn rename(
        &self,
        _ctx: &RequestContext,
        req: Renamed,
    ) -> Result<RenamedInfo, WebrpcError> {
        renamed_info(req).await
    }

    async fn rename_arg(
        &self,
        _ctx: &RequestContext,
        doc: Renamed,
    ) -> Result<RenamedInfo, WebrpcError> {
        renamed_info(doc).await
    }

    async fn only(&self, _ctx: &RequestContext, data: WebrpcFile) -> Result<Info, WebrpcError> {
        info(data).await
    }

    async fn read(
        &self,
        _ctx: &RequestContext,
        mode: String,
        mut data: WebrpcFile,
    ) -> Result<(u64, Option<String>), WebrpcError> {
        let mut read = 0;
        if mode != "none" {
            loop {
                match data.body.chunk().await {
                    None => break,
                    Some(Ok(chunk)) => read += chunk.len() as u64,
                    Some(Err(err)) => return Ok((read, Some(err.to_string()))),
                }
                if mode == "part" {
                    break;
                }
            }
        }
        Ok((read, None))
    }

    async fn maybe(
        &self,
        _ctx: &RequestContext,
        note: String,
        data: Option<WebrpcFile>,
    ) -> Result<Option<Info>, WebrpcError> {
        assert_eq!(note, "n");
        match data {
            Some(data) => Ok(Some(info(data).await?)),
            None => Ok(None),
        }
    }

    async fn two(
        &self,
        _ctx: &RequestContext,
        a: WebrpcFile,
        b: WebrpcFile,
    ) -> Result<(Info, Info), WebrpcError> {
        Ok((info(a).await?, info(b).await?))
    }

    async fn many(
        &self,
        _ctx: &RequestContext,
        files: Vec<WebrpcFile>,
    ) -> Result<Vec<Info>, WebrpcError> {
        let mut infos = Vec::new();
        for file in files {
            infos.push(info(file).await?);
        }
        Ok(infos)
    }

    async fn store(&self, _ctx: &RequestContext, req: Doc) -> Result<Stored, WebrpcError> {
        let extra = match req.extra {
            Some(file) => Some(info(file).await?),
            None => None,
        };
        let mut attachments = Vec::new();
        for file in req.attachments {
            attachments.push(info(file).await?);
        }
        let more = match req.more {
            Some(files) => {
                let mut more = Vec::new();
                for file in files {
                    more.push(info(file).await?);
                }
                Some(more)
            }
            None => None,
        };
        Ok(Stored {
            title: req.title,
            main: info(req.main).await?,
            extra,
            attachments,
            more,
        })
    }

    async fn optional(
        &self,
        _ctx: &RequestContext,
        doc: Option<Doc>,
    ) -> Result<(String, Info), WebrpcError> {
        let doc = doc.expect("the file parts create the struct argument");
        Ok((doc.title, info(doc.main).await?))
    }

    async fn get_maybe(
        &self,
        _ctx: &RequestContext,
        present: bool,
    ) -> Result<Option<WebrpcFile>, WebrpcError> {
        Ok(present.then(WebrpcFile::default))
    }

    async fn echo_maybe(
        &self,
        _ctx: &RequestContext,
        keep: bool,
        data: WebrpcFile,
    ) -> Result<Option<WebrpcFile>, WebrpcError> {
        Ok(keep.then_some(data))
    }

    async fn get(
        &self,
        _ctx: &RequestContext,
        name: Option<String>,
        content_type: Option<String>,
        size: Option<u64>,
        fail: bool,
    ) -> Result<WebrpcFile, WebrpcError> {
        let body = if fail {
            FileBody::from_body(Frames::new(vec![
                data(b"partial"),
                Err(std::io::Error::other("disk on fire")),
            ]))
        } else {
            FileBody::from_bytes("file content")
        };
        Ok(WebrpcFile {
            name,
            content_type,
            size,
            body,
        })
    }
}

/// A request body that yields the given frames, then ends. It is not Unpin.
struct Frames {
    frames: VecDeque<Result<Frame<Bytes>, std::io::Error>>,
    _pin: std::marker::PhantomPinned,
}

impl Frames {
    fn new(frames: Vec<Result<Frame<Bytes>, std::io::Error>>) -> Self {
        Self {
            frames: frames.into(),
            _pin: std::marker::PhantomPinned,
        }
    }
}

impl http_body::Body for Frames {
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

fn data(bytes: &[u8]) -> Result<Frame<Bytes>, std::io::Error> {
    Ok(Frame::data(Bytes::copy_from_slice(bytes)))
}

const BOUNDARY: &str = "XXboundaryXX";

/// One multipart part: a json part when filename is None and the name is json.
fn part(name: &str, disposition: Option<&str>, content_type: Option<&str>, body: &[u8]) -> Vec<u8> {
    let mut out = format!("--{BOUNDARY}\r\nContent-Disposition: form-data; name=\"{name}\"");
    if let Some(disposition) = disposition {
        out.push_str("; ");
        out.push_str(disposition);
    }
    out.push_str("\r\n");
    if let Some(content_type) = content_type {
        out.push_str(&format!("Content-Type: {content_type}\r\n"));
    }
    out.push_str("\r\n");
    let mut out = out.into_bytes();
    out.extend_from_slice(body);
    out.extend_from_slice(b"\r\n");
    out
}

fn json_part(value: Value) -> Vec<u8> {
    part("json", None, None, value.to_string().as_bytes())
}

fn file(name: &str, body: &str) -> Vec<u8> {
    part(
        name,
        Some(&format!("filename=\"{name}.txt\"")),
        Some("text/plain"),
        body.as_bytes(),
    )
}

fn multipart(parts: Vec<Vec<u8>>) -> Vec<u8> {
    let mut body = parts.concat();
    body.extend_from_slice(format!("--{BOUNDARY}--\r\n").as_bytes());
    body
}

struct Reply {
    status: StatusCode,
    headers: HeaderMap,
    body: Bytes,
}

impl Reply {
    fn json(&self) -> Value {
        serde_json::from_slice(&self.body).unwrap_or_else(|err| panic!("{err}: {:?}", self.body))
    }

    fn cause(&self) -> String {
        assert_eq!(self.status, StatusCode::BAD_REQUEST, "{:?}", self.body);
        self.json()["cause"].as_str().unwrap().to_owned()
    }
}

fn server() -> ServerFilesServer<Service> {
    ServerFilesServer::new(Service)
}

fn limited(max_body_size: usize) -> ServerFilesServer<Service> {
    server().with_options(ServerOptions {
        max_body_size,
        ..ServerOptions::default()
    })
}

async fn send_frames(
    server: &ServerFilesServer<Service>,
    method: &str,
    length: Option<usize>,
    frames: Vec<Result<Frame<Bytes>, std::io::Error>>,
) -> Reply {
    let mut request = Request::builder()
        .method(Method::POST)
        .uri(format!("/rpc/ServerFiles/{method}"))
        .header(
            "content-type",
            format!("multipart/form-data; boundary={BOUNDARY}"),
        );
    if let Some(length) = length {
        request = request.header("content-length", length);
    }
    let response = server
        .handle(request.body(Frames::new(frames)).unwrap())
        .await;
    let (parts, body) = response.into_parts();
    Reply {
        status: parts.status,
        headers: parts.headers,
        body: body.collect().await.unwrap().to_bytes(),
    }
}

async fn upload(server: &ServerFilesServer<Service>, method: &str, body: Vec<u8>) -> Reply {
    let length = body.len();
    send_frames(server, method, Some(length), vec![data(&body)]).await
}

#[tokio::test]
async fn streamed_file() {
    let body = multipart(vec![json_part(json!({})), file("data", "hello")]);
    let reply = upload(&server(), "Only", body).await;
    assert_eq!(reply.status, StatusCode::OK, "{:?}", reply.body);
    assert_eq!(reply.headers["webrpc"], api::WEBRPC_HEADER_VALUE);
    assert_eq!(
        reply.json(),
        json!({"info": {"name": "data.txt", "contentType": "text/plain", "content": "hello"}})
    );

    // Without a filename or Content-Type the metadata is None.
    let body = multipart(vec![json_part(json!({})), part("data", None, None, b"x")]);
    let reply = upload(&server(), "Only", body).await;
    assert_eq!(reply.json(), json!({"info": {"content": "x"}}));
}

#[tokio::test]
async fn the_json_part() {
    // Missing, for a method without non-file arguments: the arguments decode from {}.
    let reply = upload(&server(), "Only", multipart(vec![file("data", "a")])).await;
    assert_eq!(reply.json()["info"]["content"], "a");

    // Missing, for a method with non-file arguments: a required one is missing.
    let reply = upload(&server(), "Read", multipart(vec![file("data", "a")])).await;
    assert!(
        reply
            .cause()
            .starts_with("failed to unmarshal request data: missing field `mode`"),
        "{}",
        reply.cause()
    );

    // After a file part, it is not the json part: it is skipped like any other part.
    let body = multipart(vec![file("data", "a"), json_part(json!({"mode": "all"}))]);
    let reply = upload(&server(), "Read", body).await;
    assert!(
        reply
            .cause()
            .starts_with("failed to unmarshal request data: ")
    );
    let body = multipart(vec![file("data", "a"), json_part(json!({}))]);
    let reply = upload(&server(), "Only", body).await;
    assert_eq!(reply.json()["info"]["content"], "a");

    // Malformed.
    let body = multipart(vec![part("json", None, None, b"{"), file("data", "a")]);
    let reply = upload(&server(), "Only", body).await;
    assert!(
        reply
            .cause()
            .starts_with("failed to unmarshal request data: ")
    );
}

#[tokio::test]
async fn request_checks() {
    let request = Request::builder()
        .method(Method::POST)
        .uri("/rpc/ServerFiles/Only")
        .header("content-type", "application/json")
        .body(http_body_util::Full::new(Bytes::from_static(b"{}")))
        .unwrap();
    let response = server().handle(request).await;
    assert_eq!(response.status(), StatusCode::BAD_REQUEST);
    let body = response.into_body().collect().await.unwrap().to_bytes();
    let cause = serde_json::from_slice::<Value>(&body).unwrap()["cause"].clone();
    assert_eq!(
        cause,
        r#"unsupported Content-Type "application/json" (only multipart/form-data is allowed)"#
    );

    let request = Request::builder()
        .method(Method::POST)
        .uri("/rpc/ServerFiles/Only")
        .header("content-type", "multipart/form-data")
        .body(http_body_util::Full::new(Bytes::new()))
        .unwrap();
    let response = server().handle(request).await;
    let body = response.into_body().collect().await.unwrap().to_bytes();
    let cause = serde_json::from_slice::<Value>(&body).unwrap()["cause"].clone();
    assert!(
        cause
            .as_str()
            .unwrap()
            .starts_with("failed to parse multipart form: "),
        "{cause}"
    );
}

#[tokio::test]
async fn missing_files() {
    // A missing required file.
    let reply = upload(&server(), "Only", multipart(vec![json_part(json!({}))])).await;
    assert_eq!(reply.cause(), r#"multipart part "data" is missing"#);

    // A missing optional file.
    let body = multipart(vec![json_part(json!({"note": "n"}))]);
    let reply = upload(&server(), "Maybe", body).await;
    assert_eq!(reply.status, StatusCode::OK);
    assert_eq!(reply.json(), json!({}));
    let body = multipart(vec![json_part(json!({"note": "n"})), file("data", "d")]);
    let reply = upload(&server(), "Maybe", body).await;
    assert_eq!(reply.json()["info"]["content"], "d");
}

#[tokio::test]
async fn repeated_files() {
    for n in 0..3 {
        let mut parts = vec![json_part(json!({"files": vec![Value::Null; n]}))];
        parts.extend((0..n).map(|i| file("files", &i.to_string())));
        let reply = upload(&server(), "Many", multipart(parts)).await;
        let contents: Vec<Value> = (0..n).map(|i| json!(i.to_string())).collect();
        let got: Vec<Value> = reply.json()["infos"]
            .as_array()
            .unwrap()
            .iter()
            .map(|info| info["content"].clone())
            .collect();
        assert_eq!(got, contents);
    }

    // Fewer parts than declared.
    let body = multipart(vec![
        json_part(json!({"files": [null, null]})),
        file("files", "0"),
    ]);
    let reply = upload(&server(), "Many", body).await;
    assert_eq!(reply.cause(), r#"multipart part "files" is missing"#);

    // Not declared in the json part.
    let body = multipart(vec![json_part(json!({})), file("files", "0")]);
    let reply = upload(&server(), "Many", body).await;
    assert!(
        reply
            .cause()
            .starts_with("failed to unmarshal request data: missing field `files`")
    );
    let body = multipart(vec![json_part(json!({"files": null})), file("files", "0")]);
    let reply = upload(&server(), "Many", body).await;
    assert!(
        reply
            .cause()
            .starts_with("failed to unmarshal request data: ")
    );
}

#[tokio::test]
async fn part_order() {
    // An unknown part between two files is skipped.
    let body = multipart(vec![
        json_part(json!({})),
        file("a", "A"),
        file("junk", "J"),
        file("b", "B"),
    ]);
    let reply = upload(&server(), "Two", body).await;
    assert_eq!(reply.json()["a"]["content"], "A");
    assert_eq!(reply.json()["b"]["content"], "B");

    // Parts after the last slot are ignored.
    let body = multipart(vec![
        json_part(json!({})),
        file("a", "A"),
        file("b", "B"),
        file("a", "X"),
    ]);
    assert_eq!(upload(&server(), "Two", body).await.status, StatusCode::OK);

    // Two file arguments in the wrong order: b belongs to a later slot, so a is missing.
    let body = multipart(vec![json_part(json!({})), file("b", "B"), file("a", "A")]);
    let reply = upload(&server(), "Two", body).await;
    assert_eq!(reply.cause(), r#"multipart part "a" is missing"#);
}

#[tokio::test]
async fn struct_arguments() {
    let body = multipart(vec![
        json_part(json!({"title": "t", "attachments": [null, null], "more": [null]})),
        file("main", "M"),
        file("extra", "E"),
        file("attachments", "A0"),
        file("attachments", "A1"),
        file("more", "R"),
    ]);
    let reply = upload(&server(), "Store", body).await;
    let stored = reply.json();
    assert_eq!(stored["title"], "t");
    assert_eq!(stored["main"]["content"], "M");
    assert_eq!(stored["extra"]["content"], "E");
    assert_eq!(stored["attachments"][1]["content"], "A1");
    assert_eq!(stored["more"][0]["content"], "R");

    // Optional parts left out; an absent optional []file is None.
    let body = multipart(vec![
        json_part(json!({"title": "t", "attachments": []})),
        file("main", "M"),
    ]);
    let stored = upload(&server(), "Store", body).await.json();
    assert!(
        stored.get("extra").is_none() && stored.get("more").is_none(),
        "{stored}"
    );

    // A succinct request sent as null declares no required []file, as in Go.
    let undeclared = r#"multipart part "json" must declare "attachments" as a JSON array with one null per file part"#;
    let body = multipart(vec![json_part(Value::Null), file("main", "M")]);
    let reply = upload(&server(), "Store", body).await;
    assert_eq!(reply.cause(), undeclared);

    // An optional struct argument that the json part leaves out is created for
    // its files, as in Go, so its required []file is undeclared too.
    let body = multipart(vec![json_part(json!({})), file("main", "M")]);
    assert_eq!(
        upload(&server(), "Optional", body).await.cause(),
        undeclared
    );
    let body = multipart(vec![
        json_part(json!({"doc": {"title": "t", "attachments": []}})),
        file("main", "M"),
    ]);
    let reply = upload(&server(), "Optional", body).await;
    assert_eq!(
        reply.json(),
        json!({"title": "t", "main": {"name": "main.txt", "contentType": "text/plain", "content": "M"}})
    );

    // The []file fields of a struct argument are counted where they are.
    let body = multipart(vec![
        json_part(json!({"doc": {"title": "t", "attachments": [null], "more": [null, null]}})),
        file("main", "M"),
        file("attachments", "A0"),
        file("more", "R0"),
    ]);
    let reply = upload(&server(), "Optional", body).await;
    assert_eq!(reply.cause(), r#"multipart part "more" is missing"#);
}

#[tokio::test]
async fn declared_counts() {
    // A large declaration costs nothing until its parts arrive.
    let nulls = vec![Value::Null; 200_000];
    let body = multipart(vec![json_part(json!({"files": nulls})), file("files", "0")]);
    let reply = upload(&server(), "Many", body).await;
    assert_eq!(reply.cause(), r#"multipart part "files" is missing"#);

    // The count ignores what the declared elements are, and other keys.
    let body = multipart(vec![
        json_part(json!({"other": [1, 2, 3], "files": [null, {"a": [1]}]})),
        file("files", "0"),
        file("files", "1"),
    ]);
    let reply = upload(&server(), "Many", body).await;
    assert_eq!(reply.json()["infos"].as_array().unwrap().len(), 2);

    // A succinct optional []file declared as null or left out binds no parts.
    for more in [Some(Value::Null), None] {
        let mut json = json!({"title": "t", "attachments": []});
        if let Some(more) = more {
            json["more"] = more;
        }
        let body = multipart(vec![json_part(json), file("main", "M"), file("more", "R")]);
        let stored = upload(&server(), "Store", body).await.json();
        assert!(stored.get("more").is_none(), "{stored}");
    }
}

#[tokio::test]
async fn file_names() {
    let cases = [
        (r#"filename="dir/sub/a.txt""#, Some("a.txt")),
        (r#"filename="C:\\dir\\b.txt""#, Some("b.txt")),
        (r#"filename="say \"hi\".txt""#, Some(r#"say "hi".txt"#)),
        ("filename=\"naïve.txt\"", Some("naïve.txt")),
        (
            r#"filename="fallback.txt"; filename*=UTF-8''na%C3%AFve%20%E2%82%AC.txt"#,
            Some("naïve €.txt"),
        ),
        ("filename*=utf-8'en'%2Fetc%2Fpasswd", Some("passwd")),
        ("filename=plain.txt", Some("plain.txt")),
        (r#"filename="""#, None),
        (r#"filename="dir/""#, None),
        (r#"filename=".""#, None),
        (r#"filename="a/..""#, None),
        (r#"FILENAME="upper.txt""#, Some("upper.txt")),
        (
            r#"filename="fallback.txt"; filename*=UTF-8''bad%zz"#,
            Some("fallback.txt"),
        ),
        (
            r#"filename="fallback.txt"; filename*="UTF-8''quoted.txt""#,
            Some("fallback.txt"),
        ),
        ("filename*=UTF-8''%2E%2E", None),
        // Exactly two hexadecimal digits: a sign is not one.
        (
            r#"filename="fallback.txt"; filename*=UTF-8''prefix%+F.txt"#,
            Some("fallback.txt"),
        ),
        (
            r#"filename="fallback.txt"; filename*=UTF-8''short%F"#,
            Some("fallback.txt"),
        ),
    ];
    for (disposition, want) in cases {
        let body = multipart(vec![
            json_part(json!({})),
            part("data", Some(disposition), None, b"x"),
        ]);
        let reply = upload(&server(), "Only", body).await;
        assert_eq!(
            reply.json()["info"].get("name").and_then(Value::as_str),
            want,
            "{disposition}"
        );
    }
}

#[tokio::test]
async fn dispositions() {
    let disposition = |value: &str| {
        let mut part =
            format!("--{BOUNDARY}\r\nContent-Disposition: {value}\r\n\r\nx\r\n").into_bytes();
        part.extend(format!("--{BOUNDARY}--\r\n").as_bytes());
        let mut body = json_part(json!({}));
        body.extend(part);
        body
    };
    // Parameter names and the disposition type are case-insensitive.
    for value in [
        r#"form-data; NAME="data""#,
        r#"Form-Data; Name=data; FileName="a.txt""#,
        r#"form-data; name="data";"#,
    ] {
        let reply = upload(&server(), "Only", disposition(value)).await;
        assert_eq!(reply.status, StatusCode::OK, "{value}: {:?}", reply.body);
    }
    // Unusable dispositions leave the part unnamed, so it is skipped, as in Go.
    for value in [
        r#"attachment; name="data""#,
        r#"form-data; name="data"; filename="evil"#,
        r#"form-data; name="data"; filename="a"; filename="b""#,
        r#"form-data; name="data"; name="data""#,
        r#"form-data; name="data"; filename*=UTF-8''a; FILENAME*=UTF-8''b"#,
        r#"form-data; name="data"; filename=dir/a.txt"#,
        r#"form-data; name="data";; filename="a""#,
        r#"form-data; name="data"; filename"#,
        r#"form-data; name="data"; filename="a" junk"#,
        "form-data",
    ] {
        let reply = upload(&server(), "Only", disposition(value)).await;
        assert_eq!(
            reply.cause(),
            r#"multipart part "data" is missing"#,
            "{value}"
        );
    }
    // Any number of other parameters is accepted, as in Go, even repeated
    // ones; an optional file with many of them still arrives.
    let extensions: String = (0..32).map(|i| format!("; x{i}=v{i}")).collect();
    let value = format!(r#"form-data; name="data"; filename="a.txt"{extensions}; x0=again"#);
    let mut body = json_part(json!({"note": "n"}));
    body.extend(
        format!("--{BOUNDARY}\r\nContent-Disposition: {value}\r\n\r\nx\r\n--{BOUNDARY}--\r\n")
            .as_bytes(),
    );
    let reply = upload(&server(), "Maybe", body).await;
    assert_eq!(
        reply.json(),
        json!({"info": {"name": "a.txt", "content": "x"}})
    );

    // The json part is found by the same rules.
    let mut body = format!(
        "--{BOUNDARY}\r\nContent-Disposition: form-data; NAME=json\r\n\r\n{{\"mode\":\"none\"}}\r\n"
    )
    .into_bytes();
    body.extend(multipart(vec![file("data", "x")]));
    let reply = upload(&server(), "Read", body).await;
    assert_eq!(reply.json(), json!({"read": 0}));
}

#[tokio::test]
async fn limits() {
    // A Content-Length over the limit is refused before reading.
    let body = multipart(vec![
        json_part(json!({"files": [null]})),
        file("files", "0123456789"),
    ]);
    let reply = send_frames(&limited(64), "Many", Some(body.len()), vec![data(&body)]).await;
    assert_eq!(
        reply.cause(),
        "failed to parse multipart form: request body too large"
    );

    // Without a Content-Length, buffered: a 400.
    let reply = send_frames(&limited(64), "Many", None, vec![data(&body)]).await;
    let cause = reply.cause();
    assert!(
        cause.starts_with("failed to parse multipart form: "),
        "{cause}"
    );
    assert!(cause.contains("length limit exceeded"), "{cause}");

    // At the limit, it is read.
    let reply = send_frames(&limited(body.len()), "Many", None, vec![data(&body)]).await;
    assert_eq!(reply.status, StatusCode::OK);

    // Multer-upgrade checks: the hand-off below relies on how multer 3.1
    // polls its stream (it parses its buffer after a Pending). Keep these
    // ready-frame, crossing-frame and delayed-frame cases when upgrading multer.
    //
    // Without a Content-Length, streamed: the handler runs once the file's
    // headers are in, however the bytes arrive, and sees the error when it
    // reads that far: in ready frames, in one frame that crosses the limit,
    // and below in frames that arrive once the handler runs.
    for crossing in [false, true] {
        for (mode, error) in [("none", false), ("part", false), ("all", true)] {
            let mut head = json_part(json!({"mode": mode}));
            head.extend(
                format!("--{BOUNDARY}\r\nContent-Disposition: form-data; name=\"data\"\r\n\r\n")
                    .as_bytes(),
            );
            head.extend([b'a'; 200]);
            let server = limited(head.len() + 10);
            let tail = [
                &[b'b'; 100][..],
                format!("\r\n--{BOUNDARY}--\r\n").as_bytes(),
            ]
            .concat();
            let frames = if crossing {
                vec![data(&[head, tail].concat())]
            } else {
                vec![data(&head), data(&tail)]
            };
            let reply = send_frames(&server, "Read", None, frames).await;
            assert_eq!(
                reply.status,
                StatusCode::OK,
                "{mode}, crossing {crossing}: {:?}",
                reply.body
            );
            let got = reply.json();
            match mode {
                "none" => assert_eq!(got["read"], 0),
                _ => assert!(got["read"].as_u64().unwrap() > 0, "{mode}: {got}"),
            }
            assert_eq!(
                got.get("error").is_some(),
                error,
                "{mode}, crossing {crossing}: {got}"
            );
            if error {
                // All of the allowed bytes are read before the error.
                assert_eq!(got["read"], 210, "{got}");
                assert!(
                    got["error"]
                        .as_str()
                        .unwrap()
                        .contains("length limit exceeded"),
                    "{got}"
                );
            }
        }
    }

    // A transport error after the headers, in a ready frame, also reaches the reader.
    let mut head = json_part(json!({"mode": "none"}));
    head.extend(
        format!("--{BOUNDARY}\r\nContent-Disposition: form-data; name=\"data\"\r\n\r\nabc")
            .as_bytes(),
    );
    let frames = vec![data(&head), Err(std::io::Error::other("reset"))];
    let reply = send_frames(&server(), "Read", None, frames).await;
    assert_eq!(reply.json(), json!({"read": 0}));

    // The same over-limit bytes arriving once the handler runs.
    for (mode, error) in [("none", false), ("part", false), ("all", true)] {
        let mut head = json_part(json!({"mode": mode}));
        head.extend(
            format!("--{BOUNDARY}\r\nContent-Disposition: form-data; name=\"data\"\r\n\r\n")
                .as_bytes(),
        );
        head.extend([b'a'; 200]);
        let server = limited(head.len() + 10);
        let feed = Feed::default();
        feed.push(data(&head));
        let request = Request::builder()
            .method(Method::POST)
            .uri("/rpc/ServerFiles/Read")
            .header(
                "content-type",
                format!("multipart/form-data; boundary={BOUNDARY}"),
            )
            .body(feed.clone())
            .unwrap();
        let task = tokio::spawn(async move {
            let response = server.handle(request).await;
            let status = response.status();
            (
                status,
                response.into_body().collect().await.unwrap().to_bytes(),
            )
        });
        for _ in 0..16 {
            tokio::task::yield_now().await;
        }
        feed.push(data(&[b'b'; 100]));
        feed.push(data(format!("\r\n--{BOUNDARY}--\r\n").as_bytes()));
        feed.close();
        let (status, body) = task.await.unwrap();
        assert_eq!(status, StatusCode::OK, "{mode}: {body:?}");
        let got: Value = serde_json::from_slice(&body).unwrap();
        match mode {
            "none" => assert_eq!(got["read"], 0),
            "all" => assert_eq!(got["read"], 210, "{mode}: {got}"),
            _ => assert!(got["read"].as_u64().unwrap() > 0, "{mode}: {got}"),
        }
        assert_eq!(got.get("error").is_some(), error, "{mode}: {got}");
        if error {
            assert!(
                got["error"]
                    .as_str()
                    .unwrap()
                    .contains("length limit exceeded"),
                "{got}"
            );
        }
    }
}

/// A request body that the test feeds while the request runs.
#[derive(Clone, Default)]
struct Feed(Arc<Mutex<FeedState>>);

#[derive(Default)]
struct FeedState {
    frames: VecDeque<Result<Frame<Bytes>, std::io::Error>>,
    closed: bool,
    waker: Option<Waker>,
}

impl Feed {
    fn push(&self, frame: Result<Frame<Bytes>, std::io::Error>) {
        let mut state = self.0.lock().unwrap();
        state.frames.push_back(frame);
        if let Some(waker) = state.waker.take() {
            waker.wake();
        }
    }

    fn close(&self) {
        let mut state = self.0.lock().unwrap();
        state.closed = true;
        if let Some(waker) = state.waker.take() {
            waker.wake();
        }
    }
}

impl http_body::Body for Feed {
    type Data = Bytes;
    type Error = std::io::Error;

    fn poll_frame(
        self: Pin<&mut Self>,
        cx: &mut Context<'_>,
    ) -> Poll<Option<Result<Frame<Bytes>, Self::Error>>> {
        let mut state = self.0.lock().unwrap();
        if let Some(frame) = state.frames.pop_front() {
            return Poll::Ready(Some(frame));
        }
        if state.closed {
            return Poll::Ready(None);
        }
        state.waker = Some(cx.waker().clone());
        Poll::Pending
    }
}

#[tokio::test]
async fn truncated_body() {
    // Buffered: a 400.
    let mut body = json_part(json!({"files": [null]}));
    body.extend(
        format!("--{BOUNDARY}\r\nContent-Disposition: form-data; name=\"files\"\r\n\r\nabc")
            .as_bytes(),
    );
    let reply = send_frames(&server(), "Many", None, vec![data(&body)]).await;
    assert!(
        reply
            .cause()
            .starts_with("failed to parse multipart form: "),
        "{}",
        reply.cause()
    );

    // Streamed: the handler that reads to the end sees the error; one that reads nothing succeeds.
    for (mode, error) in [("all", true), ("none", false)] {
        let mut body = json_part(json!({"mode": mode}));
        body.extend(
            format!("--{BOUNDARY}\r\nContent-Disposition: form-data; name=\"data\"\r\n\r\nabc")
                .as_bytes(),
        );
        let reply = send_frames(&server(), "Read", None, vec![data(&body)]).await;
        assert_eq!(reply.status, StatusCode::OK, "{mode}");
        assert_eq!(
            reply.json().get("error").is_some(),
            error,
            "{mode}: {}",
            reply.json()
        );
    }
}

async fn download(args: Value) -> http::Response<ResponseBody> {
    let request = Request::builder()
        .method(Method::POST)
        .uri("/rpc/ServerFiles/Get")
        .header("content-type", "application/json")
        .body(http_body_util::Full::new(Bytes::from(args.to_string())))
        .unwrap();
    server().handle(request).await
}

#[tokio::test]
async fn downloads() {
    let response = download(
        json!({"name": r#"a "b" \c.txt"#, "contentType": "text/plain", "size": 12, "fail": false}),
    )
    .await;
    assert_eq!(response.status(), StatusCode::OK);
    let headers = response.headers();
    assert_eq!(headers["content-type"], "text/plain");
    assert_eq!(headers["x-content-type-options"], "nosniff");
    assert_eq!(headers["content-length"], "12");
    assert_eq!(
        headers["content-disposition"],
        r#"inline; filename="a \"b\" \\c.txt""#
    );
    assert_eq!(headers["webrpc"], api::WEBRPC_HEADER_VALUE);
    let body = response.into_body().collect().await.unwrap().to_bytes();
    assert_eq!(body, "file content");

    // Unnamed, unknown size, default content type.
    let response = download(json!({"fail": false})).await;
    let headers = response.headers();
    assert_eq!(headers["content-type"], "application/octet-stream");
    assert!(headers.get("content-length").is_none());
    assert!(headers.get("content-disposition").is_none());

    // A non-ASCII name.
    let response = download(json!({"name": "naïve €.txt", "fail": false})).await;
    assert_eq!(
        response.headers()["content-disposition"],
        "inline; filename*=UTF-8''na%C3%AFve%20%E2%82%AC.txt"
    );

    // A content type that is not a header value.
    let response = download(json!({"contentType": "text/plain\n", "fail": false})).await;
    assert_eq!(response.status(), StatusCode::INTERNAL_SERVER_ERROR);
    let body = response.into_body().collect().await.unwrap().to_bytes();
    assert_eq!(
        serde_json::from_slice::<Value>(&body).unwrap()["error"],
        "WebrpcBadResponse"
    );

    // A name that is not a header value is percent-encoded, so nothing is injected.
    let response = download(json!({"name": "a\r\nX-Evil: 1", "fail": false})).await;
    assert_eq!(response.status(), StatusCode::OK);
    assert_eq!(
        response.headers()["content-disposition"],
        "inline; filename*=UTF-8''a%0D%0AX-Evil%3A%201"
    );
    assert!(response.headers().get("x-evil").is_none());

    // A body error after the headers ends the body with that error.
    let response = download(json!({"fail": true})).await;
    assert_eq!(response.status(), StatusCode::OK);
    let mut body = response.into_body();
    let frame = body.frame().await.unwrap().unwrap();
    assert_eq!(frame.into_data().unwrap(), "partial");
    let err = body.frame().await.unwrap().unwrap_err();
    assert_eq!(err.to_string(), "disk on fire");
}

#[tokio::test]
async fn optional_downloads() {
    let files = server();
    let call = |method: &str, args: Value| {
        let request = Request::builder()
            .method(Method::POST)
            .uri(format!("/rpc/ServerFiles/{method}"))
            .header("content-type", "application/json")
            .body(http_body_util::Full::new(Bytes::from(args.to_string())))
            .unwrap();
        files.handle(request)
    };
    // Some empty file: 200 with an empty body.
    let response = call("GetMaybe", json!({"present": true})).await;
    assert_eq!(response.status(), StatusCode::OK);
    assert_eq!(
        response.headers()["content-type"],
        "application/octet-stream"
    );
    assert!(
        response
            .into_body()
            .collect()
            .await
            .unwrap()
            .to_bytes()
            .is_empty()
    );

    // None: a 500 with Go's cause.
    let response = call("GetMaybe", json!({"present": false})).await;
    assert_eq!(response.status(), StatusCode::INTERNAL_SERVER_ERROR);
    let body = response.into_body().collect().await.unwrap().to_bytes();
    let err: Value = serde_json::from_slice(&body).unwrap();
    assert_eq!(err["error"], "WebrpcBadResponse");
    assert_eq!(err["cause"], "method GetMaybe returned a nil file");

    // Echo: the streamed part becomes the response body.
    let body = multipart(vec![
        json_part(json!({"keep": true})),
        file("data", "echoed"),
    ]);
    let reply = upload(&server(), "EchoMaybe", body).await;
    assert_eq!(reply.status, StatusCode::OK);
    assert_eq!(reply.headers["content-type"], "text/plain");
    assert_eq!(
        reply.headers["content-disposition"],
        r#"inline; filename="data.txt""#
    );
    assert_eq!(reply.body, "echoed");
    let body = multipart(vec![json_part(json!({"keep": false})), file("data", "x")]);
    let reply = upload(&server(), "EchoMaybe", body).await;
    assert_eq!(reply.status, StatusCode::INTERNAL_SERVER_ERROR);
    assert_eq!(
        reply.json()["cause"],
        "method EchoMaybe returned a nil file"
    );
}

/// A request body that is always ready with another empty frame.
struct Endless;

impl http_body::Body for Endless {
    type Data = Bytes;
    type Error = std::io::Error;

    fn poll_frame(
        self: Pin<&mut Self>,
        _cx: &mut Context<'_>,
    ) -> Poll<Option<Result<Frame<Bytes>, Self::Error>>> {
        Poll::Ready(Some(Ok(Frame::data(Bytes::new()))))
    }
}

#[tokio::test]
async fn endless_empty_frames_do_not_hold_the_task() {
    // On this single-threaded runtime the test task runs again only when the
    // server task yields.
    let request = Request::builder()
        .method(Method::POST)
        .uri("/rpc/ServerFiles/Only")
        .header(
            "content-type",
            format!("multipart/form-data; boundary={BOUNDARY}"),
        )
        .body(Endless)
        .unwrap();
    let task = tokio::spawn(async move { server().handle(request).await });
    for _ in 0..3 {
        tokio::task::yield_now().await;
    }
    assert!(!task.is_finished());
    task.abort();
}

/// The Rust client of server-files.ridl, calling the server in process.
struct Loopback(ServerFilesServer<Service>);

impl client::Transport for Loopback {
    type ResponseBody = ResponseBody;

    async fn send(
        &self,
        request: Request<client::RequestBody>,
    ) -> Result<http::Response<ResponseBody>, client::BoxError> {
        Ok(self.0.handle(request).await)
    }
}

#[tokio::test]
async fn loopback_renamed_fields() {
    let rust = client::ServerFilesClient::new("http://loopback", Loopback(server()));
    let file = |name: &str, body: &'static str| client::WebrpcFile {
        name: Some(name.into()),
        content_type: Some("text/plain".into()),
        size: None,
        body: client::FileBody::from_bytes(body),
    };
    let renamed = || client::Renamed {
        title: "t".into(),
        main: file("m.txt", "M"),
        docs: Some(vec![file("d.txt", "D")]),
        parts: vec![file("p0.txt", "P0"), file("p1.txt", "P1")],
    };
    let contents = |infos: &[client::Info]| {
        infos
            .iter()
            .map(|info| info.content.clone())
            .collect::<Vec<_>>()
    };
    for got in [
        rust.rename(renamed()).await.unwrap(),
        rust.rename_arg(renamed()).await.unwrap(),
    ] {
        assert_eq!(got.title, "t");
        assert_eq!(got.main.content, "M");
        assert_eq!(got.main.name.as_deref(), Some("m.txt"));
        assert_eq!(
            got.docs.as_deref().map(contents),
            Some(vec!["D".to_owned()])
        );
        assert_eq!(contents(&got.parts), ["P0", "P1"]);
    }
    // The client writes an optional []file that is None as [] (plan 3.8).
    let mut request = renamed();
    request.docs = None;
    let got = rust.rename(request).await.unwrap();
    assert_eq!(got.docs.as_deref().map(contents), Some(vec![]));
    assert_eq!(contents(&got.parts), ["P0", "P1"]);
}

#[test]
fn marker_traits() {
    fn assert_send_sync_unpin<T: Send + Sync + Unpin>() {}
    assert_send_sync_unpin::<ResponseBody>();
    assert_send_sync_unpin::<ServerFilesServer<Service>>();

    fn assert_send<T: Send>(_: &T) {}
    let server = server();
    let request = Request::new(Frames::new(vec![]));
    assert_send(&server.handle(request));
}
