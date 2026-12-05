#!/bin/sh
# The Go TestApi, TestApiRest and Stream clients against the Rust servers (lane A).
set -eu

cd "$(dirname "$0")"
. ./test-lib.sh

ROOT=${ROOT:-$(cd ../.. && pwd)}
TMP=${TMP:-$(mktemp -d "${TMPDIR:-/tmp}/webrpc-rust.XXXXXX")}
WEBRPC_TEST=${WEBRPC_TEST:-$TMP/webrpc-test}
[ -x "$WEBRPC_TEST" ] || go build -o "$WEBRPC_TEST" "$ROOT/cmd/webrpc-test"

cargo build --locked --bin server --bin stream_server
TARGET_DIR=${CARGO_TARGET_DIR:-target}

SERVER_PID=""
cleanup() {
    if [ -n "$SERVER_PID" ]; then kill "$SERVER_PID" 2>/dev/null || true; fi
}
trap cleanup EXIT INT TERM

echo "==> Go client -> Rust server"
server_addr=$(new_addr_file rust-server)
"$TARGET_DIR/debug/server" 0 -addr-file="$server_addr" &
SERVER_PID=$!
wait_for_addr_file "$SERVER_PID" "$server_addr"
server_hostport=$(cat "$server_addr")
rm -f "$server_addr"
"$WEBRPC_TEST" -client -url="http://$server_hostport"
echo "    OK"
kill "$SERVER_PID" 2>/dev/null || true
wait "$SERVER_PID" 2>/dev/null || true

echo "==> Go REST client -> Rust REST server"
rest_addr=$(new_addr_file rust-rest-server)
"$TARGET_DIR/debug/server" -rest 0 -addr-file="$rest_addr" &
SERVER_PID=$!
wait_for_addr_file "$SERVER_PID" "$rest_addr"
rest_hostport=$(cat "$rest_addr")
rm -f "$rest_addr"
"$WEBRPC_TEST" -client -rest -url="http://$rest_hostport"
echo "    OK"
kill "$SERVER_PID" 2>/dev/null || true
wait "$SERVER_PID" 2>/dev/null || true

echo "==> Go stream client -> Rust stream server"
go build -o "$TMP/stream-go" ./go/stream
stream_addr=$(new_addr_file rust-stream-server)
"$TARGET_DIR/debug/stream_server" 0 -addr-file="$stream_addr" &
SERVER_PID=$!
wait_for_addr_file "$SERVER_PID" "$stream_addr"
stream_hostport=$(cat "$stream_addr")
rm -f "$stream_addr"
"$TMP/stream-go" -client -url="http://$stream_hostport"
echo "    OK"
