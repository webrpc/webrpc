#!/bin/sh
set -eu

cd "$(dirname "$0")"
ROOT=${ROOT:-$(cd ../.. && pwd)}
OWN_TMP=""
if [ -z "${TMP:-}" ]; then
    TMP=$(mktemp -d "${TMPDIR:-/tmp}/webrpc-rust-client.XXXXXX")
    OWN_TMP="$TMP"
fi
WEBRPC_TEST=${WEBRPC_TEST:-"$TMP/webrpc-test"}
PIDS=""

cleanup() {
    for pid in $PIDS; do kill "$pid" 2>/dev/null || true; done
    if [ -n "$OWN_TMP" ]; then rm -rf "$OWN_TMP"; fi
}
trap cleanup EXIT INT TERM

. ./test-lib.sh

if [ ! -x "$WEBRPC_TEST" ]; then
    go build -o "$WEBRPC_TEST" "$ROOT/cmd/webrpc-test"
fi

GO_SERVER_PORT=9996

echo "Rust client -> Go server"
"$WEBRPC_TEST" -server -port=$GO_SERVER_PORT -timeout=10m &
rpc_pid=$!
PIDS="$PIDS $rpc_pid"
wait_for_port $GO_SERVER_PORT
cargo run --locked --bin client -- "http://127.0.0.1:$GO_SERVER_PORT"
kill "$rpc_pid" 2>/dev/null || true
wait "$rpc_pid" 2>/dev/null || true

echo "Rust REST client -> Go REST server"
"$WEBRPC_TEST" -server -rest -port=$GO_SERVER_PORT -timeout=10m &
rest_pid=$!
PIDS="$PIDS $rest_pid"
wait_for_port $GO_SERVER_PORT
cargo run --locked --bin client -- -rest "http://127.0.0.1:$GO_SERVER_PORT"
kill "$rest_pid" 2>/dev/null || true
wait "$rest_pid" 2>/dev/null || true

wait_for_addr_file() {
    pid=$1
    file=$2
    for _ in $(seq 1 100); do
        if [ -s "$file" ]; then
            return 0
        fi
        if ! kill -0 "$pid" 2>/dev/null; then
            echo "server pid $pid exited before publishing $file" >&2
            return 1
        fi
        sleep 0.05
    done
    echo "timed out waiting for server pid $pid to publish $file" >&2
    return 1
}

echo "Rust stream client -> Go stream server"
go build -o "$TMP/stream-go" ./go/stream
stream_addr=$(mktemp "$TMP/go-stream.XXXXXX.addr")
rm -f "$stream_addr"
"$TMP/stream-go" -port=0 -addr-file="$stream_addr" &
stream_pid=$!
PIDS="$PIDS $stream_pid"
wait_for_addr_file "$stream_pid" "$stream_addr"
stream_hostport=$(cat "$stream_addr")
rm -f "$stream_addr"
cargo run --locked --bin stream_client -- "http://$stream_hostport"
kill "$stream_pid" 2>/dev/null || true
wait "$stream_pid" 2>/dev/null || true
