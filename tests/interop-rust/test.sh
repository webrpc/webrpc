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

for crate in crates/types-only crates/server-only crates/server-no-tower crates/client-custom; do
    echo "dependency isolation: $crate"
    (cd "$crate" && cargo check --locked)
done
(cd crates/server-no-tower && cargo fmt --check && cargo clippy --locked --all-targets -- $CLIPPY_FLAGS && cargo test --locked)

go build -o "$TMP/wire-go" ./go/wire
go build -o "$TMP/files-go" ./go/files
cargo build --locked --bin wire_server --bin files
TARGET_DIR=${CARGO_TARGET_DIR:-target}

echo "Rust wire client -> Go wire server"
go_wire_addr=$(new_addr_file go-wire)
"$TMP/wire-go" -port=0 -addr-file="$go_wire_addr" &
go_wire_pid=$!
PIDS="$PIDS $go_wire_pid"
wait_for_addr_file "$go_wire_pid" "$go_wire_addr"
go_wire_hostport=$(cat "$go_wire_addr")
rm -f "$go_wire_addr"
"$TARGET_DIR/debug/wire_server" -client "http://$go_wire_hostport"
kill "$go_wire_pid" 2>/dev/null || true
wait "$go_wire_pid" 2>/dev/null || true

echo "Go wire client -> Rust wire server"
rust_wire_addr=$(new_addr_file rust-wire)
"$TARGET_DIR/debug/wire_server" 0 -addr-file="$rust_wire_addr" &
rust_wire_pid=$!
PIDS="$PIDS $rust_wire_pid"
wait_for_addr_file "$rust_wire_pid" "$rust_wire_addr"
rust_wire_hostport=$(cat "$rust_wire_addr")
rm -f "$rust_wire_addr"
"$TMP/wire-go" -client -url="http://$rust_wire_hostport"
kill "$rust_wire_pid" 2>/dev/null || true
wait "$rust_wire_pid" 2>/dev/null || true

echo "Rust files client -> Go files server"
go_files_addr=$(new_addr_file go-files)
"$TMP/files-go" -port=0 -addr-file="$go_files_addr" &
go_files_pid=$!
PIDS="$PIDS $go_files_pid"
wait_for_addr_file "$go_files_pid" "$go_files_addr"
go_files_hostport=$(cat "$go_files_addr")
rm -f "$go_files_addr"
"$TARGET_DIR/debug/files" -client "http://$go_files_hostport"
kill "$go_files_pid" 2>/dev/null || true
wait "$go_files_pid" 2>/dev/null || true

echo "Go files client -> Rust files server"
rust_files_addr=$(new_addr_file rust-files)
"$TARGET_DIR/debug/files" 0 -addr-file="$rust_files_addr" &
rust_files_pid=$!
PIDS="$PIDS $rust_files_pid"
wait_for_addr_file "$rust_files_pid" "$rust_files_addr"
rust_files_hostport=$(cat "$rust_files_addr")
rm -f "$rust_files_addr"
"$TMP/files-go" -client -url="http://$rust_files_hostport"
kill "$rust_files_pid" 2>/dev/null || true
wait "$rust_files_pid" 2>/dev/null || true

if [ -f ./test-server.sh ]; then
    sh ./test-server.sh
fi

if [ -f ./test-client.sh ]; then
    sh ./test-client.sh
fi
