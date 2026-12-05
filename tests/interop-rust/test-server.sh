#!/bin/sh
# The Go TestApi client against the Rust TestApi server (lane A).
set -eu

cd "$(dirname "$0")"
. ./test-lib.sh

ROOT=${ROOT:-$(cd ../.. && pwd)}
TMP=${TMP:-$(mktemp -d "${TMPDIR:-/tmp}/webrpc-rust.XXXXXX")}
WEBRPC_TEST=${WEBRPC_TEST:-$TMP/webrpc-test}
[ -x "$WEBRPC_TEST" ] || go build -o "$WEBRPC_TEST" "$ROOT/cmd/webrpc-test"

cargo build --locked --bin server
TARGET_DIR=${CARGO_TARGET_DIR:-target}

SERVER_PID=""
cleanup() {
    if [ -n "$SERVER_PID" ]; then kill "$SERVER_PID" 2>/dev/null || true; fi
}
trap cleanup EXIT INT TERM

echo "==> Go client -> Rust server"
"$TARGET_DIR/debug/server" 9997 &
SERVER_PID=$!
wait_for_port 9997
"$WEBRPC_TEST" -client -url=http://127.0.0.1:9997 -skip=files
echo "    OK"
