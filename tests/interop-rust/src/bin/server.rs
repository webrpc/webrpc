//! The TestApi server for the Go interoperability client
//! (`webrpc-test -client`), with the fixtures of tests/server/server.go.
//!
//! Usage: server <port>

#[rustfmt::skip]
#[path = "../test_server.gen.rs"]
mod api;

use std::collections::BTreeMap;

use api::{
    Access, Complex, FileBody, RequestContext, Simple, Status, TestApi, TestApiServer, User,
    WebrpcError, WebrpcFile,
};
use hyper_util::rt::TokioIo;
use hyper_util::service::TowerToHyperService;

struct TestServer;

fn fixture_one() -> Simple {
    Simple {
        id: 1,
        name: "one".into(),
    }
}

fn fixture_two() -> Simple {
    Simple {
        id: 2,
        name: "two".into(),
    }
}

fn fixture_three() -> Simple {
    Simple {
        id: 3,
        name: "three".into(),
    }
}

fn fixture_user() -> User {
    User {
        id: 1,
        username: "John-Doe".into(),
        role: "admin".into(),
    }
}

fn fixture_complex() -> Complex {
    Complex {
        meta: BTreeMap::from([
            ("1".into(), serde_json::json!("23")),
            ("2".into(), serde_json::json!(24)),
        ]),
        meta_nested_example: BTreeMap::from([("1".into(), BTreeMap::from([("2".into(), 1)]))]),
        names_list: vec!["John".into(), "Alice".into(), "Jakob".into()],
        nums_list: vec![1, 2, 3, 4534643543],
        double_array: vec![vec!["testing".into()], vec!["api".into()]],
        list_of_maps: vec![BTreeMap::from([
            ("john".into(), 1),
            ("alice".into(), 2),
            ("Jakob".into(), 251),
        ])],
        list_of_users: vec![fixture_user()],
        map_of_users: BTreeMap::from([("admin".into(), fixture_user())]),
        user: fixture_user(),
        status: Status::Available,
    }
}

const FIXTURE_FILE_NAME: &str = "test.bin";
const FIXTURE_FILE_CONTENT: &[u8] = b"webrpc interop test file\x00\x01\x02\xff\xfe binary content";
const FIXTURE_FILES_CONTENT: [&[u8]; 2] = [b"first file", b"second file\x00\xff"];

/// Reads an uploaded file to its end.
async fn read_file(file: WebrpcFile) -> Result<bytes::Bytes, WebrpcError> {
    file.body.bytes().await.map_err(|err| {
        WebrpcError::WEBRPC_BAD_REQUEST.with_cause(format!("failed to read file: {err}"))
    })
}

fn expect<T: PartialEq + std::fmt::Debug>(
    name: &str,
    want: &T,
    got: &T,
) -> Result<(), WebrpcError> {
    if want == got {
        Ok(())
    } else {
        Err(WebrpcError::UNEXPECTED_VALUE
            .with_cause(format!("{name:?}: want {want:?}, got {got:?}")))
    }
}

impl TestApi for TestServer {
    async fn get_empty(&self, _ctx: &RequestContext) -> Result<(), WebrpcError> {
        Ok(())
    }

    async fn get_error(&self, _ctx: &RequestContext) -> Result<(), WebrpcError> {
        Err(WebrpcError::WEBRPC_ENDPOINT.with_cause("internal error"))
    }

    async fn get_one(&self, _ctx: &RequestContext) -> Result<Simple, WebrpcError> {
        Ok(fixture_one())
    }

    async fn send_one(&self, _ctx: &RequestContext, one: Simple) -> Result<(), WebrpcError> {
        expect("one", &fixture_one(), &one)
    }

    async fn get_multi(
        &self,
        _ctx: &RequestContext,
    ) -> Result<(Simple, Simple, Simple), WebrpcError> {
        Ok((fixture_one(), fixture_two(), fixture_three()))
    }

    async fn send_multi(
        &self,
        _ctx: &RequestContext,
        one: Simple,
        two: Simple,
        three: Simple,
    ) -> Result<(), WebrpcError> {
        expect("one", &fixture_one(), &one)?;
        expect("two", &fixture_two(), &two)?;
        expect("three", &fixture_three(), &three)
    }

    async fn get_complex(&self, _ctx: &RequestContext) -> Result<Complex, WebrpcError> {
        Ok(fixture_complex())
    }

    async fn send_complex(
        &self,
        _ctx: &RequestContext,
        complex: Complex,
    ) -> Result<(), WebrpcError> {
        expect("complex", &fixture_complex(), &complex)
    }

    async fn get_enum_list(&self, _ctx: &RequestContext) -> Result<Vec<Status>, WebrpcError> {
        Ok(vec![Status::Available, Status::NotAvailable])
    }

    async fn get_enum_map(
        &self,
        _ctx: &RequestContext,
    ) -> Result<BTreeMap<Access, u64>, WebrpcError> {
        Ok(BTreeMap::from([(Access::Read, 1), (Access::Write, 2)]))
    }

    async fn get_schema_error(&self, _ctx: &RequestContext, code: i64) -> Result<(), WebrpcError> {
        Err(match code {
            0 => WebrpcError::WEBRPC_ENDPOINT.with_cause("failed to read file: unexpected EOF"),
            1 => WebrpcError::UNAUTHORIZED.with_cause("failed to verify JWT token"),
            2 => WebrpcError::EXPIRED_TOKEN,
            3 => WebrpcError::INVALID_TOKEN,
            4 => WebrpcError::DEACTIVATED,
            5 => WebrpcError::CONFIRM_ACCOUNT,
            6 => WebrpcError::ACCESS_DENIED,
            7 => WebrpcError::MISSING_ARGUMENT,
            8 => WebrpcError::UNEXPECTED_VALUE,
            100 => WebrpcError::RATE_LIMITED.with_cause("1000 req/min exceeded"),
            101 => WebrpcError::DATABASE_DOWN,
            102 => WebrpcError::ELASTIC_DOWN,
            103 => WebrpcError::NOT_IMPLEMENTED,
            200 => WebrpcError::USER_NOT_FOUND,
            201 => WebrpcError::USER_BUSY,
            202 => WebrpcError::INVALID_USERNAME,
            300 => WebrpcError::FILE_TOO_BIG,
            301 => WebrpcError::FILE_INFECTED,
            302 => WebrpcError::FILE_TYPE.with_cause(".wav is not supported"),
            _ => return Ok(()),
        })
    }

    async fn upload_file(
        &self,
        _ctx: &RequestContext,
        name: String,
        data: WebrpcFile,
    ) -> Result<u64, WebrpcError> {
        expect("name", &FIXTURE_FILE_NAME, &name.as_str())?;
        let content = read_file(data).await?;
        expect("data", &FIXTURE_FILE_CONTENT, &&content[..])?;
        Ok(content.len() as u64)
    }

    async fn upload_files(
        &self,
        _ctx: &RequestContext,
        files: Vec<WebrpcFile>,
    ) -> Result<u32, WebrpcError> {
        expect("files", &FIXTURE_FILES_CONTENT.len(), &files.len())?;
        let count = files.len() as u32;
        for (i, (file, want)) in files.into_iter().zip(FIXTURE_FILES_CONTENT).enumerate() {
            let content = read_file(file).await?;
            expect(&format!("files[{i}]"), &want, &&content[..])?;
        }
        Ok(count)
    }

    async fn download_file(
        &self,
        _ctx: &RequestContext,
        name: String,
    ) -> Result<WebrpcFile, WebrpcError> {
        expect("name", &FIXTURE_FILE_NAME, &name.as_str())?;
        Ok(WebrpcFile {
            name: Some(name),
            content_type: Some("application/octet-stream".to_owned()),
            size: Some(FIXTURE_FILE_CONTENT.len() as u64),
            body: FileBody::from_bytes(FIXTURE_FILE_CONTENT),
        })
    }

    async fn echo_file(
        &self,
        _ctx: &RequestContext,
        data: WebrpcFile,
    ) -> Result<WebrpcFile, WebrpcError> {
        let name = data.name.clone();
        let content_type = data.content_type.clone();
        let content = read_file(data).await?;
        Ok(WebrpcFile {
            name,
            content_type,
            size: Some(content.len() as u64),
            body: FileBody::from_bytes(content),
        })
    }
}

#[tokio::main]
async fn main() -> Result<(), Box<dyn std::error::Error>> {
    let args: Vec<String> = std::env::args().collect();
    let mut port: Option<u16> = None;
    let mut addr_file: Option<String> = None;
    let mut i = 1;
    while i < args.len() {
        if let Some(p) = args[i].strip_prefix("-addr-file=") {
            addr_file = Some(p.to_string());
            i += 1;
        } else if args[i] == "-addr-file" {
            let p = args.get(i + 1).ok_or("-addr-file requires a path")?;
            addr_file = Some(p.clone());
            i += 2;
        } else if port.is_none() {
            port = Some(args[i].parse()?);
            i += 1;
        } else {
            return Err(format!("unknown argument: {}", args[i]).into());
        }
    }
    let port = port.ok_or("usage: server <port> [-addr-file=<path>]")?;
    let listener = tokio::net::TcpListener::bind(("127.0.0.1", port)).await?;
    let bound = listener.local_addr()?;
    if let Some(path) = addr_file {
        let tmp = format!("{path}.tmp");
        std::fs::write(&tmp, format!("{bound}\n"))?;
        std::fs::rename(&tmp, &path)?;
    }
    let server = TestApiServer::new(TestServer);
    println!("serving TestApi at http://{bound}");
    loop {
        let (stream, _) = listener.accept().await?;
        let service = TowerToHyperService::new(server.clone());
        tokio::spawn(async move {
            if let Err(err) = hyper::server::conn::http1::Builder::new()
                .serve_connection(TokioIo::new(stream), service)
                .await
            {
                eprintln!("connection error: {err}");
            }
        });
    }
}
