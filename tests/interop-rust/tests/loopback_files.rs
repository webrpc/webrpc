use std::collections::BTreeMap;
use std::future::Future;

use http_body_util::BodyExt;

#[rustfmt::skip]
#[path = "../src/combined.gen.rs"]
mod combined;

#[rustfmt::skip]
#[path = "../src/files.gen.rs"]
mod files;

#[rustfmt::skip]
#[path = "../src/files_shapes.gen.rs"]
mod shapes;

fn assert_send_sync_unpin<T: Send + Sync + Unpin>() {}

// ---------------------------------------------------------------------------
// 1. TestApi (combined.gen.rs): single, repeated, download, echo
// ---------------------------------------------------------------------------

struct CombinedTransport {
    server: combined::TestApiServer<TestApiService>,
}

impl combined::Transport for CombinedTransport {
    type ResponseBody = combined::ResponseBody;

    fn send(
        &self,
        request: http::Request<combined::RequestBody>,
    ) -> impl Future<Output = Result<http::Response<Self::ResponseBody>, combined::BoxError>> + Send
    {
        let server = self.server.clone();
        async move { Ok(server.handle(request).await) }
    }
}

struct TestApiService;

impl combined::TestApi for TestApiService {
    async fn get_empty(
        &self,
        _ctx: &combined::RequestContext,
    ) -> Result<(), combined::WebrpcError> {
        Ok(())
    }

    async fn get_error(
        &self,
        _ctx: &combined::RequestContext,
    ) -> Result<(), combined::WebrpcError> {
        Err(combined::WebrpcError::WEBRPC_BAD_REQUEST)
    }

    async fn get_one(
        &self,
        _ctx: &combined::RequestContext,
    ) -> Result<combined::Simple, combined::WebrpcError> {
        Ok(combined::Simple::default())
    }

    async fn send_one(
        &self,
        _ctx: &combined::RequestContext,
        _one: combined::Simple,
    ) -> Result<(), combined::WebrpcError> {
        Ok(())
    }

    async fn get_multi(
        &self,
        _ctx: &combined::RequestContext,
    ) -> Result<(combined::Simple, combined::Simple, combined::Simple), combined::WebrpcError> {
        Ok((
            combined::Simple::default(),
            combined::Simple::default(),
            combined::Simple::default(),
        ))
    }

    async fn send_multi(
        &self,
        _ctx: &combined::RequestContext,
        _one: combined::Simple,
        _two: combined::Simple,
        _three: combined::Simple,
    ) -> Result<(), combined::WebrpcError> {
        Ok(())
    }

    async fn get_complex(
        &self,
        _ctx: &combined::RequestContext,
    ) -> Result<combined::Complex, combined::WebrpcError> {
        Ok(combined::Complex::default())
    }

    async fn send_complex(
        &self,
        _ctx: &combined::RequestContext,
        _complex: combined::Complex,
    ) -> Result<(), combined::WebrpcError> {
        Ok(())
    }

    async fn get_enum_list(
        &self,
        _ctx: &combined::RequestContext,
    ) -> Result<Vec<combined::Status>, combined::WebrpcError> {
        Ok(vec![])
    }

    async fn get_enum_map(
        &self,
        _ctx: &combined::RequestContext,
    ) -> Result<BTreeMap<combined::Access, u64>, combined::WebrpcError> {
        Ok(BTreeMap::new())
    }

    async fn get_schema_error(
        &self,
        _ctx: &combined::RequestContext,
        _code: i64,
    ) -> Result<(), combined::WebrpcError> {
        Ok(())
    }

    async fn upload_file(
        &self,
        _ctx: &combined::RequestContext,
        name: String,
        data: combined::WebrpcFile,
    ) -> Result<u64, combined::WebrpcError> {
        assert_eq!(name, "sample.bin");
        assert_eq!(data.name.as_deref(), Some("sample.bin"));
        let bytes = data
            .body
            .collect()
            .await
            .map_err(|e| combined::WebrpcError::WEBRPC_BAD_REQUEST.with_cause(e))?
            .to_bytes();
        assert_eq!(&bytes[..], b"hello\x00\xffworld");
        Ok(bytes.len() as u64)
    }

    async fn upload_files(
        &self,
        _ctx: &combined::RequestContext,
        files: Vec<combined::WebrpcFile>,
    ) -> Result<u32, combined::WebrpcError> {
        let want: [(&str, &[u8]); 2] = [("a.bin", b"alpha"), ("b.bin", b"bravo")];
        assert_eq!(files.len(), want.len());
        for (f, (want_name, want_bytes)) in files.into_iter().zip(want) {
            assert_eq!(f.name.as_deref(), Some(want_name));
            let bytes = f
                .body
                .collect()
                .await
                .map_err(|e| combined::WebrpcError::WEBRPC_BAD_REQUEST.with_cause(e))?
                .to_bytes();
            assert_eq!(&bytes[..], want_bytes);
        }
        Ok(want.len() as u32)
    }

    async fn download_file(
        &self,
        _ctx: &combined::RequestContext,
        name: String,
    ) -> Result<combined::WebrpcFile, combined::WebrpcError> {
        let payload = format!("download:{name}").into_bytes();
        Ok(combined::WebrpcFile {
            name: Some(name),
            content_type: Some("application/octet-stream".into()),
            size: Some(payload.len() as u64),
            body: combined::FileBody::from_bytes(payload),
        })
    }

    async fn echo_file(
        &self,
        _ctx: &combined::RequestContext,
        data: combined::WebrpcFile,
    ) -> Result<combined::WebrpcFile, combined::WebrpcError> {
        Ok(data)
    }
}

#[tokio::test]
async fn combined_test_api_file_loopback() {
    assert_send_sync_unpin::<combined::RequestBody>();
    assert_send_sync_unpin::<combined::ResponseBody>();
    assert_send_sync_unpin::<combined::FileBody>();

    let transport = CombinedTransport {
        server: combined::TestApiServer::new(TestApiService),
    };
    let client = combined::TestApiClient::new("http://loopback.test", transport);

    // Single file upload.
    let size = client
        .upload_file(
            "sample.bin".into(),
            combined::WebrpcFile {
                name: Some("sample.bin".into()),
                content_type: Some("application/octet-stream".into()),
                size: Some(12),
                body: combined::FileBody::from_bytes(&b"hello\x00\xffworld"[..]),
            },
        )
        .await
        .expect("upload_file");
    assert_eq!(size, 12);

    // Repeated []file upload with same-length distinct items to check order and bytes.
    let count = client
        .upload_files(vec![
            combined::WebrpcFile {
                name: Some("a.bin".into()),
                content_type: Some("application/octet-stream".into()),
                size: Some(5),
                body: combined::FileBody::from_bytes(&b"alpha"[..]),
            },
            combined::WebrpcFile {
                name: Some("b.bin".into()),
                content_type: Some("application/octet-stream".into()),
                size: Some(5),
                body: combined::FileBody::from_bytes(&b"bravo"[..]),
            },
        ])
        .await
        .expect("upload_files");
    assert_eq!(count, 2);

    // File download (including non-ASCII filename).
    let dl = client
        .download_file("résumé.txt".into())
        .await
        .expect("download_file");
    assert_eq!(dl.name.as_deref(), Some("résumé.txt"));
    assert_eq!(dl.content_type.as_deref(), Some("application/octet-stream"));
    let dl_bytes = dl.body.collect().await.expect("dl body").to_bytes();
    assert_eq!(&dl_bytes[..], "download:résumé.txt".as_bytes());

    // Echo file (upload streamed straight through to download).
    let echoed = client
        .echo_file(combined::WebrpcFile {
            name: Some("echo.bin".into()),
            content_type: Some("application/octet-stream".into()),
            size: Some(7),
            body: combined::FileBody::from_bytes(&b"\x00\x01\x02echo"[..]),
        })
        .await
        .expect("echo_file");
    assert_eq!(echoed.name.as_deref(), Some("echo.bin"));
    let echoed_bytes = echoed.body.collect().await.expect("echo body").to_bytes();
    assert_eq!(&echoed_bytes[..], b"\x00\x01\x02echo");
}

// ---------------------------------------------------------------------------
// 2. Files (files.gen.rs): succinct, wrapped struct, optional file & []file
// ---------------------------------------------------------------------------

struct FilesTransport {
    server: files::FilesServer<FilesService>,
}

impl files::Transport for FilesTransport {
    type ResponseBody = files::ResponseBody;

    fn send(
        &self,
        request: http::Request<files::RequestBody>,
    ) -> impl Future<Output = Result<http::Response<Self::ResponseBody>, files::BoxError>> + Send
    {
        let server = self.server.clone();
        async move { Ok(server.handle(request).await) }
    }
}

struct FilesService;

async fn read_files_echo(file: files::WebrpcFile) -> Result<files::FileEcho, files::WebrpcError> {
    let name = file.name.unwrap_or_default();
    let bytes = file
        .body
        .collect()
        .await
        .map_err(|e| files::WebrpcError::WEBRPC_BAD_REQUEST.with_cause(e))?
        .to_bytes();
    Ok(files::FileEcho {
        name,
        content: files::Base64Bytes::from(bytes.to_vec()),
    })
}

impl files::Files for FilesService {
    async fn upload_succinct(
        &self,
        _ctx: &files::RequestContext,
        req: files::SuccinctUploadRequest,
    ) -> Result<files::SuccinctUploadResponse, files::WebrpcError> {
        let primary = read_files_echo(req.primary).await?;
        let optional = match req.optional {
            Some(f) => Some(read_files_echo(f).await?),
            None => None,
        };
        let mut extras = Vec::with_capacity(req.extras.len());
        for f in req.extras {
            extras.push(read_files_echo(f).await?);
        }
        Ok(files::SuccinctUploadResponse {
            label: req.label,
            count: req.count,
            primary,
            optional,
            extras,
        })
    }

    async fn upload_wrapped(
        &self,
        _ctx: &files::RequestContext,
        wrapper: files::Wrapper,
    ) -> Result<(String, files::FileEcho), files::WebrpcError> {
        let doc = read_files_echo(wrapper.doc).await?;
        Ok((wrapper.tag, doc))
    }

    async fn upload_optional(
        &self,
        _ctx: &files::RequestContext,
        note: String,
        data: Option<files::WebrpcFile>,
    ) -> Result<(String, Option<files::FileEcho>), files::WebrpcError> {
        let file = match data {
            Some(f) => Some(read_files_echo(f).await?),
            None => None,
        };
        Ok((note, file))
    }

    async fn upload_optional_list(
        &self,
        _ctx: &files::RequestContext,
        list: Option<Vec<files::WebrpcFile>>,
    ) -> Result<Vec<files::FileEcho>, files::WebrpcError> {
        let list = list.unwrap_or_default();
        let mut out = Vec::with_capacity(list.len());
        for f in list {
            out.push(read_files_echo(f).await?);
        }
        Ok(out)
    }
}

fn make_files_file(name: &str, data: &'static [u8]) -> files::WebrpcFile {
    files::WebrpcFile {
        name: Some(name.into()),
        content_type: Some("application/octet-stream".into()),
        size: Some(data.len() as u64),
        body: files::FileBody::from_bytes(data),
    }
}

fn expect_files_echo(got: &files::FileEcho, name: &str, content: &[u8]) {
    assert_eq!(got.name, name);
    assert_eq!(got.content.as_slice(), content);
}

#[tokio::test]
async fn files_schema_loopback() {
    assert_send_sync_unpin::<files::RequestBody>();
    assert_send_sync_unpin::<files::ResponseBody>();

    let transport = FilesTransport {
        server: files::FilesServer::new(FilesService),
    };
    let client = files::FilesClient::new("http://loopback.test", transport);

    let full = client
        .upload_succinct(files::SuccinctUploadRequest {
            label: "pack-1".into(),
            count: 2,
            primary: make_files_file("résumé-primary.bin", b"primary\x00\xff"),
            optional: Some(make_files_file("o.bin", b"opt")),
            extras: vec![
                make_files_file("e1.bin", b"alpha"),
                make_files_file("e2.bin", b"bravo"),
            ],
        })
        .await
        .expect("upload_succinct full");
    expect_files_echo(&full.primary, "résumé-primary.bin", b"primary\x00\xff");
    expect_files_echo(full.optional.as_ref().expect("optional"), "o.bin", b"opt");
    assert_eq!(full.extras.len(), 2);
    expect_files_echo(&full.extras[0], "e1.bin", b"alpha");
    expect_files_echo(&full.extras[1], "e2.bin", b"bravo");

    let min = client
        .upload_succinct(files::SuccinctUploadRequest {
            label: "pack-2".into(),
            count: 0,
            primary: make_files_file("p.bin", b"1234"),
            optional: None,
            extras: vec![],
        })
        .await
        .expect("upload_succinct minimal");
    expect_files_echo(&min.primary, "p.bin", b"1234");
    assert!(min.optional.is_none());
    assert!(min.extras.is_empty());

    let (tag, doc) = client
        .upload_wrapped(files::Wrapper {
            tag: "wrap".into(),
            doc: make_files_file("résumé-doc.bin", b"wrapped\x00bytes"),
        })
        .await
        .expect("upload_wrapped");
    assert_eq!(tag, "wrap");
    expect_files_echo(&doc, "résumé-doc.bin", b"wrapped\x00bytes");

    let (note, opt) = client
        .upload_optional("with".into(), Some(make_files_file("f.bin", b"hi")))
        .await
        .expect("upload_optional present");
    assert_eq!(note, "with");
    expect_files_echo(opt.as_ref().expect("opt"), "f.bin", b"hi");

    let (note, opt) = client
        .upload_optional("without".into(), None)
        .await
        .expect("upload_optional absent");
    assert_eq!(note, "without");
    assert!(opt.is_none());

    assert!(
        client
            .upload_optional_list(None)
            .await
            .expect("upload_optional_list None")
            .is_empty()
    );
    assert!(
        client
            .upload_optional_list(Some(vec![]))
            .await
            .expect("upload_optional_list Some([])")
            .is_empty()
    );
    let list = client
        .upload_optional_list(Some(vec![
            make_files_file("a.bin", b"1111"),
            make_files_file("b.bin", b"2222"),
        ]))
        .await
        .expect("upload_optional_list 2");
    assert_eq!(list.len(), 2);
    expect_files_echo(&list[0], "a.bin", b"1111");
    expect_files_echo(&list[1], "b.bin", b"2222");
}

// ---------------------------------------------------------------------------
// 3. ServerFiles (files_shapes.gen.rs): combined -client -server shape check
//    covering optional struct with files, renamed file fields, optional
//    download, and optional echo.
// ---------------------------------------------------------------------------

struct ShapesTransport {
    server: shapes::ServerFilesServer<ShapesService>,
}

impl shapes::Transport for ShapesTransport {
    type ResponseBody = shapes::ResponseBody;

    fn send(
        &self,
        request: http::Request<shapes::RequestBody>,
    ) -> impl Future<Output = Result<http::Response<Self::ResponseBody>, shapes::BoxError>> + Send
    {
        let server = self.server.clone();
        async move { Ok(server.handle(request).await) }
    }
}

struct ShapesService;

async fn read_shape_info(file: shapes::WebrpcFile) -> Result<shapes::Info, shapes::WebrpcError> {
    let name = file.name.clone();
    let content_type = file.content_type.clone();
    let bytes = file
        .body
        .collect()
        .await
        .map_err(|e| shapes::WebrpcError::WEBRPC_BAD_REQUEST.with_cause(e))?
        .to_bytes();
    Ok(shapes::Info {
        name,
        content_type,
        content: String::from_utf8_lossy(&bytes).into_owned(),
    })
}

impl shapes::ServerFiles for ShapesService {
    async fn only(
        &self,
        _ctx: &shapes::RequestContext,
        data: shapes::WebrpcFile,
    ) -> Result<shapes::Info, shapes::WebrpcError> {
        read_shape_info(data).await
    }

    async fn read(
        &self,
        _ctx: &shapes::RequestContext,
        _mode: String,
        data: shapes::WebrpcFile,
    ) -> Result<(u64, Option<String>), shapes::WebrpcError> {
        let info = read_shape_info(data).await?;
        Ok((info.content.len() as u64, None))
    }

    async fn maybe(
        &self,
        _ctx: &shapes::RequestContext,
        _note: String,
        data: Option<shapes::WebrpcFile>,
    ) -> Result<Option<shapes::Info>, shapes::WebrpcError> {
        match data {
            Some(f) => Ok(Some(read_shape_info(f).await?)),
            None => Ok(None),
        }
    }

    async fn two(
        &self,
        _ctx: &shapes::RequestContext,
        a: shapes::WebrpcFile,
        b: shapes::WebrpcFile,
    ) -> Result<(shapes::Info, shapes::Info), shapes::WebrpcError> {
        Ok((read_shape_info(a).await?, read_shape_info(b).await?))
    }

    async fn many(
        &self,
        _ctx: &shapes::RequestContext,
        list: Vec<shapes::WebrpcFile>,
    ) -> Result<Vec<shapes::Info>, shapes::WebrpcError> {
        let mut out = Vec::with_capacity(list.len());
        for f in list {
            out.push(read_shape_info(f).await?);
        }
        Ok(out)
    }

    async fn store(
        &self,
        _ctx: &shapes::RequestContext,
        req: shapes::Doc,
    ) -> Result<shapes::Stored, shapes::WebrpcError> {
        let main = read_shape_info(req.main).await?;
        let extra = match req.extra {
            Some(f) => Some(read_shape_info(f).await?),
            None => None,
        };
        let mut attachments = Vec::new();
        for f in req.attachments {
            attachments.push(read_shape_info(f).await?);
        }
        let more = match req.more {
            Some(list) => {
                let mut v = Vec::new();
                for f in list {
                    v.push(read_shape_info(f).await?);
                }
                Some(v)
            }
            None => None,
        };
        Ok(shapes::Stored {
            title: req.title,
            main,
            extra,
            attachments,
            more,
        })
    }

    async fn optional(
        &self,
        _ctx: &shapes::RequestContext,
        doc: Option<shapes::Doc>,
    ) -> Result<(String, shapes::Info), shapes::WebrpcError> {
        match doc {
            Some(d) => Ok((d.title, read_shape_info(d.main).await?)),
            None => Ok((String::new(), shapes::Info::default())),
        }
    }

    async fn rename(
        &self,
        _ctx: &shapes::RequestContext,
        req: shapes::Renamed,
    ) -> Result<shapes::RenamedInfo, shapes::WebrpcError> {
        let main = read_shape_info(req.main).await?;
        let docs = match req.docs {
            Some(list) => {
                let mut v = Vec::new();
                for f in list {
                    v.push(read_shape_info(f).await?);
                }
                Some(v)
            }
            None => None,
        };
        let mut parts = Vec::new();
        for f in req.parts {
            parts.push(read_shape_info(f).await?);
        }
        Ok(shapes::RenamedInfo {
            title: req.title,
            main,
            docs,
            parts,
        })
    }

    async fn rename_arg(
        &self,
        ctx: &shapes::RequestContext,
        doc: shapes::Renamed,
    ) -> Result<shapes::RenamedInfo, shapes::WebrpcError> {
        self.rename(ctx, doc).await
    }

    async fn get(
        &self,
        _ctx: &shapes::RequestContext,
        name: Option<String>,
        content_type: Option<String>,
        size: Option<u64>,
        _fail: bool,
    ) -> Result<shapes::WebrpcFile, shapes::WebrpcError> {
        Ok(shapes::WebrpcFile {
            name,
            content_type,
            size,
            body: shapes::FileBody::from_bytes(&b"get"[..]),
        })
    }

    async fn get_maybe(
        &self,
        _ctx: &shapes::RequestContext,
        present: bool,
    ) -> Result<Option<shapes::WebrpcFile>, shapes::WebrpcError> {
        if present {
            Ok(Some(shapes::WebrpcFile {
                name: Some("maybe.txt".into()),
                content_type: Some("text/plain".into()),
                size: Some(2),
                body: shapes::FileBody::from_bytes(&b"ok"[..]),
            }))
        } else {
            Ok(None)
        }
    }

    async fn echo_maybe(
        &self,
        _ctx: &shapes::RequestContext,
        keep: bool,
        data: shapes::WebrpcFile,
    ) -> Result<Option<shapes::WebrpcFile>, shapes::WebrpcError> {
        if keep { Ok(Some(data)) } else { Ok(None) }
    }
}

fn make_shape_file(name: &str, data: &'static [u8]) -> shapes::WebrpcFile {
    shapes::WebrpcFile {
        name: Some(name.into()),
        content_type: Some("text/plain".into()),
        size: Some(data.len() as u64),
        body: shapes::FileBody::from_bytes(data),
    }
}

#[tokio::test]
async fn combined_file_shapes_loopback() {
    assert_send_sync_unpin::<shapes::RequestBody>();
    assert_send_sync_unpin::<shapes::ResponseBody>();

    let transport = ShapesTransport {
        server: shapes::ServerFilesServer::new(ShapesService),
    };
    let client = shapes::ServerFilesClient::new("http://loopback.test", transport);

    // Optional struct containing required file fields: when absent, the server
    // (as in Go) requires the struct's required file part; when present, it succeeds.
    let err = client
        .optional(None)
        .await
        .expect_err("optional None with required file field fails");
    assert_eq!(err.code, shapes::WebrpcError::WEBRPC_BAD_REQUEST.code);

    let (title, info) = client
        .optional(Some(shapes::Doc {
            title: "opt-doc".into(),
            main: make_shape_file("m.txt", b"main"),
            extra: None,
            attachments: vec![],
            more: Some(vec![make_shape_file("more.txt", b"m")]),
        }))
        .await
        .expect("optional Some");
    assert_eq!(title, "opt-doc");
    assert_eq!(info.content, "main");

    // Renamed file field (+ json = mainFile).
    let renamed = client
        .rename(shapes::Renamed {
            title: "ren".into(),
            main: make_shape_file("m.txt", b"renamed"),
            docs: Some(vec![make_shape_file("d.txt", b"doc")]),
            parts: vec![make_shape_file("p.txt", b"part")],
        })
        .await
        .expect("rename");
    assert_eq!(renamed.main.content, "renamed");
    assert_eq!(renamed.docs.as_ref().map(Vec::len), Some(1));
    assert_eq!(renamed.parts.len(), 1);

    // Optional download (present and empty-body None).
    let dl = client
        .get_maybe(true)
        .await
        .expect("get_maybe true")
        .expect("expected file");
    assert_eq!(dl.name.as_deref(), Some("maybe.txt"));
    let bytes = dl.body.collect().await.expect("dl body").to_bytes();
    assert_eq!(&bytes[..], b"ok");

    // Optional echo (keep=true).
    let echoed = client
        .echo_maybe(true, make_shape_file("e.txt", b"echo"))
        .await
        .expect("echo_maybe true")
        .expect("expected echoed file");
    let bytes = echoed.body.collect().await.expect("echo body").to_bytes();
    assert_eq!(&bytes[..], b"echo");
}
