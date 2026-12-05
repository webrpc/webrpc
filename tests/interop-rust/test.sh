#!/bin/sh
set -eu

cd "$(dirname "$0")"
ROOT=$(cd ../.. && pwd)
TMP=$(mktemp -d "${TMPDIR:-/tmp}/webrpc-rust.XXXXXX")
PIDS=""

cleanup() {
    for pid in $PIDS; do kill "$pid" 2>/dev/null || true; done
    rm -rf "$TMP"
}
trap cleanup EXIT INT TERM

. ./test-lib.sh

export ROOT TMP
export WEBRPC_TEST="$TMP/webrpc-test"

go build -o "$WEBRPC_TEST" "$ROOT/cmd/webrpc-test"

CLIPPY_FLAGS=${CLIPPY_FLAGS--D warnings}

cargo fmt --check
# shellcheck disable=SC2086
cargo clippy --locked --all-targets -- $CLIPPY_FLAGS
cargo test --locked

for crate in crates/types-only crates/server-only crates/client-custom; do
    echo "dependency isolation: $crate"
    (cd "$crate" && cargo check --locked)
done

go build -o "$TMP/wire-go" ./go/wire
cargo build --locked --bin wire_server

echo "Rust wire client -> Go wire server"
"$TMP/wire-go" -port=9999 &
go_wire_pid=$!
PIDS="$PIDS $go_wire_pid"
wait_for_port 9999
./target/debug/wire_server -client "http://127.0.0.1:9999"
kill "$go_wire_pid" 2>/dev/null || true
wait "$go_wire_pid" 2>/dev/null || true

echo "Go wire client -> Rust wire server"
./target/debug/wire_server 9998 &
rust_wire_pid=$!
PIDS="$PIDS $rust_wire_pid"
wait_for_port 9998
"$TMP/wire-go" -client -url="http://127.0.0.1:9998"
kill "$rust_wire_pid" 2>/dev/null || true
wait "$rust_wire_pid" 2>/dev/null || true

if [ -f ./test-server.sh ]; then
    sh ./test-server.sh
fi

if [ -f ./test-client.sh ]; then
    sh ./test-client.sh
fi
