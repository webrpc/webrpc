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

export ROOT TMP
export WEBRPC_TEST="$TMP/webrpc-test"

go build -o "$WEBRPC_TEST" "$ROOT/cmd/webrpc-test"

CLIPPY_FLAGS=${CLIPPY_FLAGS--D warnings}

cargo fmt --check
# shellcheck disable=SC2086
cargo clippy --locked --all-targets -- $CLIPPY_FLAGS
cargo test --locked

if [ -f ./test-server.sh ]; then
    sh ./test-server.sh
fi

if [ -f ./test-client.sh ]; then
    sh ./test-client.sh
fi
