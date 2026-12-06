//! Serves the Stream service of stream.ridl with the generated Rust server, as
//! go/stream does, for the Go stream client (test-server.sh).
//!
//! Usage: stream_server <port> [-addr-file=<path>]

#[rustfmt::skip]
#[path = "../stream_server.gen.rs"]
mod api;

use std::sync::Arc;
use std::time::Duration;

use api::{
    Base64Bytes, KeepAlive, RequestContext, ServerOptions, Stream, StreamCountdownFailWriter,
    StreamCountdownWriter, StreamFailImmediatelyWriter, StreamKind, StreamNode,
    StreamNullListWriter, StreamPulseWriter, StreamServer, StreamShapesRequest,
    StreamShapesResponse, StreamState, StreamStreamShapesSuccinctWriter, StreamStreamShapesWriter,
    StreamWatchWriter, WatchRequest, WatchResponse, WebrpcError,
};
use chrono::{DateTime, TimeDelta, TimeZone, Utc};
use hyper_util::rt::TokioIo;
use hyper_util::service::TowerToHyperService;

fn countdown_at(n: u32) -> DateTime<Utc> {
    Utc.with_ymd_and_hms(2026, 1, 1, 0, 0, 0).unwrap() + TimeDelta::seconds(i64::from(n))
}

fn node(id: u32) -> StreamNode {
    StreamNode {
        id,
        parent: None,
        next: None,
    }
}

/// The item i of StreamShapes and StreamShapesSuccinct, as go/stream expects.
fn shape_item(i: u32) -> StreamShapesResponse {
    if i.is_multiple_of(2) {
        StreamShapesResponse {
            kind: StreamKind::Warn,
            state: Some(StreamState::Open),
            data: Base64Bytes(vec![0x00, 0x01, 0xfe, 0xff]),
            opt_data: Some(Base64Bytes(vec![0x42])),
            node: StreamNode {
                id: i + 1,
                parent: Some(Box::new(node(100))),
                next: Some(Box::new(node(101))),
            },
            opt_node: Some(node(200)),
            tags: vec!["t1".into(), "t2".into()],
            note: Some("present".into()),
        }
    } else {
        StreamShapesResponse {
            kind: StreamKind::Error,
            state: None,
            data: Base64Bytes(vec![]),
            opt_data: None,
            node: node(i + 1),
            opt_node: None,
            tags: vec![],
            note: None,
        }
    }
}

struct StreamService;

impl Stream for StreamService {
    async fn countdown(
        &self,
        _ctx: &RequestContext,
        from: u32,
        mut stream: StreamCountdownWriter,
    ) -> Result<(), WebrpcError> {
        for n in (1..=from).rev() {
            stream.send(n, countdown_at(n)).await?;
        }
        Ok(())
    }

    async fn watch(
        &self,
        _ctx: &RequestContext,
        req: WatchRequest,
        mut stream: StreamWatchWriter,
    ) -> Result<(), WebrpcError> {
        for seq in 1..=req.count {
            stream
                .send(&WatchResponse {
                    key: req.key.clone(),
                    seq,
                })
                .await?;
        }
        Ok(())
    }

    async fn countdown_fail(
        &self,
        _ctx: &RequestContext,
        from: u32,
        mut stream: StreamCountdownFailWriter,
    ) -> Result<(), WebrpcError> {
        stream.send(from).await?;
        Err(WebrpcError::COUNTDOWN_FAILED.with_cause(format!("failed after {from}")))
    }

    async fn pulse(
        &self,
        _ctx: &RequestContext,
        count: u32,
        mut stream: StreamPulseWriter,
    ) -> Result<(), WebrpcError> {
        for _ in 0..count {
            stream.send().await?;
        }
        Ok(())
    }

    async fn fail_immediately(
        &self,
        _ctx: &RequestContext,
        _stream: StreamFailImmediatelyWriter,
    ) -> Result<(), WebrpcError> {
        Err(WebrpcError::IMMEDIATE_FAIL.with_cause("failed before first item"))
    }

    async fn null_list(
        &self,
        _ctx: &RequestContext,
        mut stream: StreamNullListWriter,
    ) -> Result<(), WebrpcError> {
        // Go sends null here; the Rust server sends an empty list.
        stream.send(&[]).await?;
        stream.send(&["a".to_owned(), "b".to_owned()]).await
    }

    async fn stream_shapes(
        &self,
        _ctx: &RequestContext,
        count: u32,
        mut stream: StreamStreamShapesWriter,
    ) -> Result<(), WebrpcError> {
        for i in 0..count {
            let item = shape_item(i);
            stream
                .send(
                    item.kind,
                    item.state,
                    &item.data,
                    item.opt_data.as_ref(),
                    &item.node,
                    item.opt_node.as_ref(),
                    item.note.as_deref(),
                )
                .await?;
        }
        Ok(())
    }

    async fn stream_shapes_succinct(
        &self,
        _ctx: &RequestContext,
        req: StreamShapesRequest,
        mut stream: StreamStreamShapesSuccinctWriter,
    ) -> Result<(), WebrpcError> {
        for i in 0..req.count {
            stream.send(&shape_item(i)).await?;
        }
        Ok(())
    }
}

#[tokio::main]
async fn main() -> Result<(), Box<dyn std::error::Error>> {
    let args: Vec<String> = std::env::args().collect();
    let mut port: Option<u16> = None;
    let mut addr_file: Option<String> = None;
    for arg in &args[1..] {
        if let Some(path) = arg.strip_prefix("-addr-file=") {
            addr_file = Some(path.to_string());
        } else if port.is_none() {
            port = Some(arg.parse()?);
        } else {
            return Err(format!("unknown argument: {arg}").into());
        }
    }
    let port = port.ok_or("usage: stream_server <port> [-addr-file=<path>]")?;
    let listener = tokio::net::TcpListener::bind(("127.0.0.1", port)).await?;
    let bound = listener.local_addr()?;
    if let Some(path) = addr_file {
        let tmp = format!("{path}.tmp");
        std::fs::write(&tmp, format!("{bound}\n"))?;
        std::fs::rename(&tmp, &path)?;
    }
    let server = StreamServer::new(StreamService).with_options(ServerOptions {
        keep_alive: Some(KeepAlive {
            interval: Duration::from_secs(10),
            sleep: Arc::new(|interval| Box::pin(tokio::time::sleep(interval))),
        }),
        ..ServerOptions::default()
    });
    println!("serving Stream at http://{bound}");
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
