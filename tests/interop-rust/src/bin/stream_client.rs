use std::env;
use std::error::Error as StdError;
use std::process::ExitCode;

use chrono::{DateTime, Duration, Utc};

#[rustfmt::skip]
#[path = "../stream_client.gen.rs"]
mod api;

async fn run_client(url: &str) -> Result<(), String> {
    let client = api::StreamClient::new(url, reqwest::Client::new());
    let base: DateTime<Utc> = "2026-01-01T00:00:00Z".parse().unwrap();

    // 1. Countdown(3)
    {
        let mut stream = client
            .countdown(3)
            .await
            .map_err(|e| format!("Countdown(3) open: {e}"))?;
        for want_n in [3u32, 2, 1] {
            let (n, at) = stream
                .next()
                .await
                .ok_or_else(|| format!("Countdown(3) ended early before {want_n}"))?
                .map_err(|e| format!("Countdown(3) item {want_n}: {e}"))?;
            let want_at = base + Duration::seconds(i64::from(want_n));
            if n != want_n || at != want_at {
                return Err(format!(
                    "Countdown(3) mismatch: got ({n}, {at}), want ({want_n}, {want_at})"
                ));
            }
        }
        if let Some(extra) = stream.next().await {
            return Err(format!("Countdown(3) expected EOF, got {extra:?}"));
        }
    }

    // 2. Countdown(0) — empty stream
    {
        let mut stream = client
            .countdown(0)
            .await
            .map_err(|e| format!("Countdown(0) open: {e}"))?;
        if let Some(extra) = stream.next().await {
            return Err(format!("Countdown(0) expected EOF, got {extra:?}"));
        }
    }

    // 3. Watch (succinct)
    {
        let mut stream = client
            .watch(&api::WatchRequest {
                key: "alpha".into(),
                count: 2,
            })
            .await
            .map_err(|e| format!("Watch open: {e}"))?;
        for want_seq in [1u32, 2] {
            let resp = stream
                .next()
                .await
                .ok_or_else(|| format!("Watch ended early before {want_seq}"))?
                .map_err(|e| format!("Watch item {want_seq}: {e}"))?;
            if resp.key != "alpha" || resp.seq != want_seq {
                return Err(format!("Watch mismatch: got {resp:?}, want seq {want_seq}"));
            }
        }
        if let Some(extra) = stream.next().await {
            return Err(format!("Watch expected EOF, got {extra:?}"));
        }
    }

    // 4. CountdownFail (error mid-stream)
    {
        let mut stream = client
            .countdown_fail(5)
            .await
            .map_err(|e| format!("CountdownFail open: {e}"))?;
        let first = stream
            .next()
            .await
            .ok_or_else(|| "CountdownFail ended before first item".to_string())?
            .map_err(|e| format!("CountdownFail first item: {e}"))?;
        if first != 5 {
            return Err(format!("CountdownFail first item: got {first}, want 5"));
        }
        let err = stream
            .next()
            .await
            .ok_or_else(|| "CountdownFail ended before error".to_string())?
            .expect_err("CountdownFail expected error");
        if err.code != api::WebrpcError::COUNTDOWN_FAILED.code
            || err.cause.as_deref() != Some("failed after 5")
            || err.source().is_none()
        {
            return Err(format!("CountdownFail error mismatch: {err:?}"));
        }
        if let Some(extra) = stream.next().await {
            return Err(format!(
                "CountdownFail expected None after error, got {extra:?}"
            ));
        }
    }

    // 5. Pulse (no outputs)
    {
        let mut stream = client
            .pulse(3)
            .await
            .map_err(|e| format!("Pulse open: {e}"))?;
        for i in 0..3 {
            stream
                .next()
                .await
                .ok_or_else(|| format!("Pulse ended early at {i}"))?
                .map_err(|e| format!("Pulse item {i}: {e}"))?;
        }
        if let Some(extra) = stream.next().await {
            return Err(format!("Pulse expected EOF, got {extra:?}"));
        }
    }

    // 6. FailImmediately (error before first item)
    {
        let mut stream = client
            .fail_immediately()
            .await
            .map_err(|e| format!("FailImmediately open: {e}"))?;
        let err = stream
            .next()
            .await
            .ok_or_else(|| "FailImmediately ended before error".to_string())?
            .expect_err("FailImmediately expected error");
        if err.code != api::WebrpcError::IMMEDIATE_FAIL.code
            || err.cause.as_deref() != Some("failed before first item")
            || err.source().is_none()
        {
            return Err(format!("FailImmediately error mismatch: {err:?}"));
        }
        if let Some(extra) = stream.next().await {
            return Err(format!(
                "FailImmediately expected None after error, got {extra:?}"
            ));
        }
    }

    // 7. NullList (Go server sends {"items":null} then {"items":["a","b"]})
    {
        let mut stream = client
            .null_list()
            .await
            .map_err(|e| format!("NullList open: {e}"))?;
        let first = stream
            .next()
            .await
            .ok_or_else(|| "NullList ended before first item".to_string())?
            .map_err(|e| format!("NullList first item: {e}"))?;
        if !first.is_empty() {
            return Err(format!(
                "NullList first item: expected empty, got {first:?}"
            ));
        }
        let second = stream
            .next()
            .await
            .ok_or_else(|| "NullList ended before second item".to_string())?
            .map_err(|e| format!("NullList second item: {e}"))?;
        if second != vec!["a", "b"] {
            return Err(format!("NullList second item mismatch: {second:?}"));
        }
        if let Some(extra) = stream.next().await {
            return Err(format!("NullList expected EOF, got {extra:?}"));
        }
    }

    // 8. StreamShapes (multi-output: optional, recursive, bytes, enum)
    {
        let mut stream = client
            .stream_shapes(2)
            .await
            .map_err(|e| format!("StreamShapes open: {e}"))?;

        let (kind, state, data, opt_data, node, opt_node, note) = stream
            .next()
            .await
            .ok_or_else(|| "StreamShapes ended before item 0".to_string())?
            .map_err(|e| format!("StreamShapes item 0: {e}"))?;
        if kind != api::StreamKind::Warn
            || state != Some(api::StreamState::Open)
            || data.as_slice() != [0x00, 0x01, 0xfe, 0xff]
            || opt_data.as_ref().map(|b| b.as_slice()) != Some(&[0x42][..])
            || node.id != 1
            || node.parent.as_deref().map(|n| n.id) != Some(100)
            || node.next.as_deref().map(|n| n.id) != Some(101)
            || opt_node.as_ref().map(|n| n.id) != Some(200)
            || note.as_deref() != Some("present")
        {
            return Err(format!(
                "StreamShapes item 0 mismatch: kind={kind:?} state={state:?} data={data:?} opt_data={opt_data:?} node={node:?} opt_node={opt_node:?} note={note:?}"
            ));
        }

        let (kind, state, data, opt_data, node, opt_node, note) = stream
            .next()
            .await
            .ok_or_else(|| "StreamShapes ended before item 1".to_string())?
            .map_err(|e| format!("StreamShapes item 1: {e}"))?;
        if kind != api::StreamKind::Error
            || state.is_some()
            || !data.is_empty()
            || opt_data.is_some()
            || node.id != 2
            || node.parent.is_some()
            || node.next.is_some()
            || opt_node.is_some()
            || note.is_some()
        {
            return Err(format!(
                "StreamShapes item 1 mismatch: kind={kind:?} state={state:?} data={data:?} opt_data={opt_data:?} node={node:?} opt_node={opt_node:?} note={note:?}"
            ));
        }

        if let Some(extra) = stream.next().await {
            return Err(format!("StreamShapes expected EOF, got {extra:?}"));
        }
    }

    // 9. StreamShapesSuccinct (succinct)
    {
        let mut stream = client
            .stream_shapes_succinct(&api::StreamShapesRequest { count: 2 })
            .await
            .map_err(|e| format!("StreamShapesSuccinct open: {e}"))?;

        let item0 = stream
            .next()
            .await
            .ok_or_else(|| "StreamShapesSuccinct ended before item 0".to_string())?
            .map_err(|e| format!("StreamShapesSuccinct item 0: {e}"))?;
        if item0.kind != api::StreamKind::Warn
            || item0.state != Some(api::StreamState::Open)
            || item0.data.as_slice() != [0x00, 0x01, 0xfe, 0xff]
            || item0.opt_data.as_ref().map(|b| b.as_slice()) != Some(&[0x42][..])
            || item0.node.id != 1
            || item0.node.parent.as_deref().map(|n| n.id) != Some(100)
            || item0.node.next.as_deref().map(|n| n.id) != Some(101)
            || item0.opt_node.as_ref().map(|n| n.id) != Some(200)
            || item0.tags != vec!["t1", "t2"]
            || item0.note.as_deref() != Some("present")
        {
            return Err(format!("StreamShapesSuccinct item 0 mismatch: {item0:?}"));
        }

        let item1 = stream
            .next()
            .await
            .ok_or_else(|| "StreamShapesSuccinct ended before item 1".to_string())?
            .map_err(|e| format!("StreamShapesSuccinct item 1: {e}"))?;
        if item1.kind != api::StreamKind::Error
            || item1.state.is_some()
            || !item1.data.is_empty()
            || item1.opt_data.is_some()
            || item1.node.id != 2
            || item1.node.parent.is_some()
            || item1.node.next.is_some()
            || item1.opt_node.is_some()
            || !item1.tags.is_empty()
            || item1.note.is_some()
        {
            return Err(format!("StreamShapesSuccinct item 1 mismatch: {item1:?}"));
        }

        if let Some(extra) = stream.next().await {
            return Err(format!("StreamShapesSuccinct expected EOF, got {extra:?}"));
        }
    }

    println!("RUST STREAM CLIENT -> GO STREAM SERVER OK");
    Ok(())
}

#[tokio::main]
async fn main() -> ExitCode {
    let args: Vec<String> = env::args().collect();
    let Some(url) = args.get(1) else {
        eprintln!("usage: stream_client <url>");
        return ExitCode::FAILURE;
    };
    if let Err(err) = run_client(url).await {
        eprintln!("FAIL: {err}");
        return ExitCode::FAILURE;
    }
    ExitCode::SUCCESS
}
