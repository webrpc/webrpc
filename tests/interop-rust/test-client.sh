#!/bin/sh
set -eu

cd "$(dirname "$0")"
ROOT=${ROOT:-$(cd ../.. && pwd)}
OWN_TMP=""
if [ -z "${TMP:-}" ]; then
    TMP=$(mktemp -d "${TMPDIR:-/tmp}/webrpc-rust-client.XXXXXX")
    OWN_TMP="$TMP"
fi
TESTAPI_GO="$TMP/testapi-go"
PIDS=""

cleanup() {
    for pid in $PIDS; do kill "$pid" 2>/dev/null || true; done
    if [ -n "$OWN_TMP" ]; then rm -rf "$OWN_TMP"; fi
}
trap cleanup EXIT INT TERM

. ./test-lib.sh

go build -o "$TESTAPI_GO" ./go/testapi

echo "Rust client -> Go server"
rpc_addr=$(new_addr_file go-testapi-rpc)
"$TESTAPI_GO" -port=0 -addr-file="$rpc_addr" &
rpc_pid=$!
PIDS="$PIDS $rpc_pid"
wait_for_addr_file "$rpc_pid" "$rpc_addr"
rpc_hostport=$(cat "$rpc_addr")
rm -f "$rpc_addr"
cargo run --locked --bin client -- "http://$rpc_hostport"
kill "$rpc_pid" 2>/dev/null || true
wait "$rpc_pid" 2>/dev/null || true

echo "Rust REST client -> Go REST server"
rest_addr=$(new_addr_file go-testapi-rest)
"$TESTAPI_GO" -port=0 -rest -addr-file="$rest_addr" &
rest_pid=$!
PIDS="$PIDS $rest_pid"
wait_for_addr_file "$rest_pid" "$rest_addr"
rest_hostport=$(cat "$rest_addr")
rm -f "$rest_addr"
cargo run --locked --bin client -- -rest "http://$rest_hostport"
kill "$rest_pid" 2>/dev/null || true
wait "$rest_pid" 2>/dev/null || true

echo "Rust stream client -> Go stream server"
go build -o "$TMP/stream-go" ./go/stream
stream_addr=$(new_addr_file go-stream)
"$TMP/stream-go" -port=0 -addr-file="$stream_addr" &
stream_pid=$!
PIDS="$PIDS $stream_pid"
wait_for_addr_file "$stream_pid" "$stream_addr"
stream_hostport=$(cat "$stream_addr")
rm -f "$stream_addr"
cargo run --locked --bin stream_client -- "http://$stream_hostport"
kill "$stream_pid" 2>/dev/null || true
wait "$stream_pid" 2>/dev/null || true
