use std::collections::BTreeMap;
use std::env;
use std::error::Error as StdError;
use std::fs;
use std::process::ExitCode;

use chrono::{DateTime, Utc};
use serde_json::json;
use webrpc_interop_rust::wire;

fn populated_wire_types() -> wire::WireTypes {
    let ts: DateTime<Utc> = "2026-12-05T08:00:00.123456789Z".parse().unwrap();
    wire::WireTypes {
        b: true,
        by: 7,
        u8: 8,
        u16: 16,
        u32: 32,
        u64: u64::MAX,
        u: 100,
        i8: -8,
        i16: -16,
        i32: -32,
        i64: i64::MIN,
        i: -100,
        f32: 1.5,
        f64: 0.30000000000000004,
        s: "hello-wire".into(),
        big: "-123456789012345678901234567890".parse().unwrap(),
        ts,
        any_val: json!({"nested": [1, true, "ok"]}),
        null_val: wire::Null,
        kind: wire::Kind::Admin,
        country: wire::Country::Us,
        enum_map: BTreeMap::from([(wire::Kind::Admin, 1), (wire::Kind::User, 2)]),
        raw_bytes: wire::Base64Bytes::from(vec![0, 1, 2, 255]),
        nested_bytes: vec![
            wire::Base64Bytes::from(vec![0, 1, 2, 255]),
            wire::Base64Bytes::from(vec![]),
        ],
        byte_alias_list: wire::Base64Bytes::from(vec![0, 1, 2, 255]),
        bytes_alias_list: vec![
            wire::Base64Bytes::from(vec![0, 1, 2, 255]),
            wire::Base64Bytes::from(vec![42]),
        ],
        req_list: vec!["a".into(), "b".into()],
        req_map: BTreeMap::from([("k1".into(), 10), ("k2".into(), 20)]),
        req_struct: wire::Item {
            id: 42,
            name: "forty-two".into(),
        },
        opt_int: Some(0),
        opt_string: Some("present".into()),
        opt_list: Some(vec!["x".into()]),
        opt_map: Some(BTreeMap::from([("m".into(), 7)])),
        opt_struct: Some(wire::Item {
            id: 9,
            name: "nine".into(),
        }),
        text_alias: "aliased".into(),
        items_alias: vec![wire::Item {
            id: 3,
            name: "three".into(),
        }],
        item_alias: wire::Item {
            id: 4,
            name: "four".into(),
        },
        keywords: wire::Keywords {
            r#type: "t".into(),
            self_: "s".into(),
            r#gen: "g".into(),
            r#match: "m".into(),
            renamed_field: "r".into(),
        },
        t: wire::T { v: "tv".into() },
        node: wire::Node {
            parent: Some(Box::new(wire::Node::default())),
            next: Some(Box::new(wire::Node::default())),
            children: vec![wire::Node::default()],
        },
        mutual: wire::MutualA {
            b: Some(Box::new(wire::MutualB {
                a: Some(Box::new(wire::MutualA { b: None })),
            })),
        },
    }
}

struct WireService;

impl wire::Wire for WireService {
    async fn get_zero(
        &self,
        _ctx: &wire::RequestContext,
    ) -> Result<wire::WireTypes, wire::WebrpcError> {
        Ok(wire::WireTypes::default())
    }

    async fn echo(
        &self,
        _ctx: &wire::RequestContext,
        w: wire::WireTypes,
    ) -> Result<wire::WireTypes, wire::WebrpcError> {
        Ok(w)
    }

    async fn echo_succinct(
        &self,
        _ctx: &wire::RequestContext,
        req: wire::EchoRequest,
    ) -> Result<wire::EchoResponse, wire::WebrpcError> {
        Ok(wire::EchoResponse { wire: req.wire })
    }

    async fn fail(&self, _ctx: &wire::RequestContext, code: i64) -> Result<(), wire::WebrpcError> {
        if code == 1000 {
            return Err(wire::WebrpcError::WIRE_NOT_FOUND.with_cause("wire not found"));
        }
        Err(
            wire::WebrpcError::new(code, "CustomError", "custom error", 400)
                .with_cause(format!("code {code}")),
        )
    }

    async fn new_(
        &self,
        _ctx: &wire::RequestContext,
        t: wire::T,
        node: wire::Node,
    ) -> Result<(wire::T, wire::Node), wire::WebrpcError> {
        Ok((t, node))
    }
}

async fn run_client(url: &str) -> Result<(), String> {
    let client = wire::WireClient::new(url, reqwest::Client::new());

    // GetZero from Go returns nil slices, maps and struct pointers as JSON null.
    let zero = client
        .get_zero()
        .await
        .map_err(|e| format!("GetZero failed: {e}"))?;
    if !zero.req_list.is_empty()
        || !zero.req_map.is_empty()
        || zero.req_struct != wire::Item::default()
        || !zero.enum_map.is_empty()
        || !zero.raw_bytes.is_empty()
        || !zero.nested_bytes.is_empty()
        || !zero.byte_alias_list.is_empty()
        || !zero.bytes_alias_list.is_empty()
        || zero.opt_int.is_some()
        || zero.node != wire::Node::default()
        || zero.mutual != wire::MutualA::default()
        || zero.kind != wire::Kind::Admin
        || zero.country != wire::Country::Ca
    {
        return Err(format!("GetZero mismatch: {zero:?}"));
    }

    // Echo with fully populated WireTypes.
    let populated = populated_wire_types();
    let echoed = client
        .echo(populated.clone())
        .await
        .map_err(|e| format!("Echo failed: {e}"))?;
    if echoed != populated || echoed.f64.to_bits() != populated.f64.to_bits() {
        return Err(format!(
            "Echo mismatch:\nwant: {populated:?}\ngot:  {echoed:?}"
        ));
    }

    // EchoSuccinct with populated payload.
    let succinct = client
        .echo_succinct(wire::EchoRequest {
            wire: populated.clone(),
        })
        .await
        .map_err(|e| format!("EchoSuccinct failed: {e}"))?;
    if succinct.wire != populated {
        return Err("EchoSuccinct mismatch".into());
    }

    // EchoSuccinct when Go returns a nil response (JSON null) -> default.
    let mut nil_req = wire::EchoRequest::default();
    nil_req.wire.s = "nil".into();
    let nil_resp = client
        .echo_succinct(nil_req)
        .await
        .map_err(|e| format!("EchoSuccinct(nil) failed: {e}"))?;
    if nil_resp != wire::EchoResponse::default() {
        return Err(format!("EchoSuccinct(nil) mismatch: {nil_resp:?}"));
    }

    // New method.
    let (t, node) = client
        .new_(wire::T { v: "ok".into() }, wire::Node::default())
        .await
        .map_err(|e| format!("New failed: {e}"))?;
    if t != (wire::T { v: "ok".into() }) || node != wire::Node::default() {
        return Err("New mismatch".into());
    }

    // Schema error 1000.
    match client.fail(1000).await {
        Ok(()) => return Err("Fail(1000): expected error".into()),
        Err(err) => {
            if !err.is(&wire::WebrpcError::WIRE_NOT_FOUND)
                || err.kind() != Some(wire::WebrpcErrorKind::WireNotFound)
                || err.cause.as_deref() != Some("wire not found")
                || err.source().map(ToString::to_string).as_deref() != Some("wire not found")
            {
                return Err(format!("Fail(1000) mismatch: {err:?}"));
            }
        }
    }

    // Large 64-bit unknown error code 8589934592.
    match client.fail(8_589_934_592).await {
        Ok(()) => return Err("Fail(8589934592): expected error".into()),
        Err(err) => {
            if err.code != 8_589_934_592 || err.kind().is_some() {
                return Err(format!("Fail(8589934592) mismatch: {err:?}"));
            }
        }
    }

    println!("RUST WIRE CLIENT -> GO WIRE SERVER OK");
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
    eprintln!("serving Wire at http://{bound}");
    let server = wire::WireServer::new(WireService);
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
            eprintln!("usage: wire_server -client <url>");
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
