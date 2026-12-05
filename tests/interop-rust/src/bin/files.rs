use std::env;
use std::fs;
use std::process::ExitCode;

use http_body_util::BodyExt;

#[rustfmt::skip]
#[path = "../files.gen.rs"]
mod api;

async fn read_echo(file: api::WebrpcFile) -> Result<api::FileEcho, api::WebrpcError> {
    let name = file.name.unwrap_or_default();
    let bytes = file
        .body
        .collect()
        .await
        .map_err(|e| api::WebrpcError::WEBRPC_BAD_REQUEST.with_cause(e))?
        .to_bytes();
    Ok(api::FileEcho {
        name,
        content: api::Base64Bytes::from(bytes.to_vec()),
    })
}

struct FilesService;

impl api::Files for FilesService {
    async fn upload_succinct(
        &self,
        _ctx: &api::RequestContext,
        req: api::SuccinctUploadRequest,
    ) -> Result<api::SuccinctUploadResponse, api::WebrpcError> {
        let primary = read_echo(req.primary).await?;
        let optional = match req.optional {
            Some(f) => Some(read_echo(f).await?),
            None => None,
        };
        let mut extras = Vec::with_capacity(req.extras.len());
        for f in req.extras {
            extras.push(read_echo(f).await?);
        }
        Ok(api::SuccinctUploadResponse {
            label: req.label,
            count: req.count,
            primary,
            optional,
            extras,
        })
    }

    async fn upload_wrapped(
        &self,
        _ctx: &api::RequestContext,
        wrapper: api::Wrapper,
    ) -> Result<(String, api::FileEcho), api::WebrpcError> {
        let doc = read_echo(wrapper.doc).await?;
        Ok((wrapper.tag, doc))
    }

    async fn upload_optional(
        &self,
        _ctx: &api::RequestContext,
        note: String,
        data: Option<api::WebrpcFile>,
    ) -> Result<(String, Option<api::FileEcho>), api::WebrpcError> {
        let file = match data {
            Some(f) => Some(read_echo(f).await?),
            None => None,
        };
        Ok((note, file))
    }

    async fn upload_optional_list(
        &self,
        _ctx: &api::RequestContext,
        files: Option<Vec<api::WebrpcFile>>,
    ) -> Result<Vec<api::FileEcho>, api::WebrpcError> {
        let files = files.unwrap_or_default();
        let mut out = Vec::with_capacity(files.len());
        for f in files {
            out.push(read_echo(f).await?);
        }
        Ok(out)
    }
}

fn make_file(name: &str, data: &'static [u8]) -> api::WebrpcFile {
    api::WebrpcFile {
        name: Some(name.into()),
        content_type: Some("application/octet-stream".into()),
        size: Some(data.len() as u64),
        body: api::FileBody::from_bytes(data),
    }
}

fn expect_echo(label: &str, got: &api::FileEcho, name: &str, content: &[u8]) -> Result<(), String> {
    if got.name != name || got.content.as_slice() != content {
        return Err(format!(
            "{label} mismatch: got (name={:?}, content={:?}), want (name={:?}, content={:?})",
            got.name,
            got.content.as_slice(),
            name,
            content
        ));
    }
    Ok(())
}

async fn run_client(url: &str) -> Result<(), String> {
    let client = api::FilesClient::new(url, reqwest::Client::new());

    // 1. Succinct upload with renamed primaryFile, non-ASCII filename, binary bytes,
    // optional present, and two same-length distinct extras to catch swaps/corruption.
    let resp = client
        .upload_succinct(api::SuccinctUploadRequest {
            label: "pack-1".into(),
            count: 2,
            primary: make_file("résumé-primary.bin", b"primary\x00\xff"),
            optional: Some(make_file("opt.bin", b"opt")),
            extras: vec![make_file("e1.bin", b"alpha"), make_file("e2.bin", b"bravo")],
        })
        .await
        .map_err(|e| format!("UploadSuccinct(full): {e}"))?;
    if resp.label != "pack-1" || resp.count != 2 || resp.extras.len() != 2 {
        return Err(format!("UploadSuccinct(full) metadata mismatch: {resp:?}"));
    }
    expect_echo(
        "UploadSuccinct(full).primary",
        &resp.primary,
        "résumé-primary.bin",
        b"primary\x00\xff",
    )?;
    let opt = resp
        .optional
        .as_ref()
        .ok_or_else(|| "UploadSuccinct(full).optional missing".to_string())?;
    expect_echo("UploadSuccinct(full).optional", opt, "opt.bin", b"opt")?;
    expect_echo(
        "UploadSuccinct(full).extras[0]",
        &resp.extras[0],
        "e1.bin",
        b"alpha",
    )?;
    expect_echo(
        "UploadSuccinct(full).extras[1]",
        &resp.extras[1],
        "e2.bin",
        b"bravo",
    )?;

    // 2. Succinct upload with optional absent and 0 extras.
    let resp = client
        .upload_succinct(api::SuccinctUploadRequest {
            label: "pack-2".into(),
            count: 0,
            primary: make_file("p.bin", b"1234"),
            optional: None,
            extras: vec![],
        })
        .await
        .map_err(|e| format!("UploadSuccinct(minimal): {e}"))?;
    if resp.label != "pack-2" || resp.optional.is_some() || !resp.extras.is_empty() {
        return Err(format!("UploadSuccinct(minimal) mismatch: {resp:?}"));
    }
    expect_echo(
        "UploadSuccinct(minimal).primary",
        &resp.primary,
        "p.bin",
        b"1234",
    )?;

    // 3. Non-succinct upload with struct argument containing renamed docFile + non-ASCII name.
    let (tag, doc) = client
        .upload_wrapped(api::Wrapper {
            tag: "wrapped".into(),
            doc: make_file("résumé-doc.bin", b"wrapped\x00bytes"),
        })
        .await
        .map_err(|e| format!("UploadWrapped: {e}"))?;
    if tag != "wrapped" {
        return Err(format!("UploadWrapped tag mismatch: {tag:?}"));
    }
    expect_echo(
        "UploadWrapped.doc",
        &doc,
        "résumé-doc.bin",
        b"wrapped\x00bytes",
    )?;

    // 4. Optional file argument: present and absent.
    let (note, file) = client
        .upload_optional("with".into(), Some(make_file("f.bin", b"hello")))
        .await
        .map_err(|e| format!("UploadOptional(present): {e}"))?;
    if note != "with" {
        return Err(format!("UploadOptional(present) note mismatch: {note:?}"));
    }
    let file = file.ok_or_else(|| "UploadOptional(present) file missing".to_string())?;
    expect_echo("UploadOptional(present).file", &file, "f.bin", b"hello")?;

    let (note, file) = client
        .upload_optional("without".into(), None)
        .await
        .map_err(|e| format!("UploadOptional(absent): {e}"))?;
    if note != "without" || file.is_some() {
        return Err(format!(
            "UploadOptional(absent) mismatch: note={note:?} file={file:?}"
        ));
    }

    // 5. Optional []file argument: None, Some([]), and two same-length distinct files.
    let list = client
        .upload_optional_list(None)
        .await
        .map_err(|e| format!("UploadOptionalList(None): {e}"))?;
    if !list.is_empty() {
        return Err(format!("UploadOptionalList(None) mismatch: {list:?}"));
    }

    let list = client
        .upload_optional_list(Some(vec![]))
        .await
        .map_err(|e| format!("UploadOptionalList(Some([])): {e}"))?;
    if !list.is_empty() {
        return Err(format!("UploadOptionalList(Some([])) mismatch: {list:?}"));
    }

    let list = client
        .upload_optional_list(Some(vec![
            make_file("a.bin", b"1111"),
            make_file("b.bin", b"2222"),
        ]))
        .await
        .map_err(|e| format!("UploadOptionalList(2): {e}"))?;
    if list.len() != 2 {
        return Err(format!("UploadOptionalList(2) len mismatch: {list:?}"));
    }
    expect_echo("UploadOptionalList(2)[0]", &list[0], "a.bin", b"1111")?;
    expect_echo("UploadOptionalList(2)[1]", &list[1], "b.bin", b"2222")?;

    println!("RUST FILES CLIENT -> GO FILES SERVER OK");
    Ok(())
}

async fn run_server(port: u16, addr_file: Option<&str>) -> Result<(), String> {
    let addr = format!("127.0.0.1:{port}");
    let listener = tokio::net::TcpListener::bind(&addr)
        .await
        .map_err(|e| format!("bind {addr}: {e}"))?;
    let bound = listener
        .local_addr()
        .map_err(|e| format!("local_addr: {e}"))?;
    if let Some(path) = addr_file {
        let tmp = format!("{path}.tmp");
        fs::write(&tmp, format!("{bound}\n")).map_err(|e| format!("write {tmp}: {e}"))?;
        fs::rename(&tmp, path).map_err(|e| format!("rename {tmp} -> {path}: {e}"))?;
    }
    eprintln!("serving Files at http://{bound}");
    let server = api::FilesServer::new(FilesService);
    loop {
        let (io, _) = listener
            .accept()
            .await
            .map_err(|e| format!("accept: {e}"))?;
        let svc = hyper_util::service::TowerToHyperService::new(server.clone());
        tokio::spawn(async move {
            let _ = hyper::server::conn::http1::Builder::new()
                .serve_connection(hyper_util::rt::TokioIo::new(io), svc)
                .await;
        });
    }
}

#[tokio::main]
async fn main() -> ExitCode {
    let args: Vec<String> = env::args().collect();
    if args.get(1).map(String::as_str) == Some("-client") {
        let Some(url) = args.get(2) else {
            eprintln!("usage: files -client <url>");
            return ExitCode::FAILURE;
        };
        if let Err(err) = run_client(url).await {
            eprintln!("FAIL: {err}");
            return ExitCode::FAILURE;
        }
        return ExitCode::SUCCESS;
    }

    let mut port: u16 = 9998;
    let mut addr_file: Option<String> = None;
    let mut i = 1;
    while i < args.len() {
        if let Some(p) = args[i].strip_prefix("-addr-file=") {
            addr_file = Some(p.to_string());
            i += 1;
        } else if args[i] == "-addr-file" {
            let Some(p) = args.get(i + 1) else {
                eprintln!("-addr-file requires a path");
                return ExitCode::FAILURE;
            };
            addr_file = Some(p.clone());
            i += 2;
        } else if let Ok(p) = args[i].parse::<u16>() {
            port = p;
            i += 1;
        } else {
            eprintln!("unknown argument: {}", args[i]);
            return ExitCode::FAILURE;
        }
    }
    if let Err(err) = run_server(port, addr_file.as_deref()).await {
        eprintln!("FAIL: {err}");
        return ExitCode::FAILURE;
    }
    ExitCode::SUCCESS
}
