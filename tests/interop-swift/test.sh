#!/bin/sh
# Runs the Swift client against the webrpc REST test server (webrpc-test
# -server -rest). Requires go and Swift 6 (swift test).
set -eu

cd "$(dirname "$0")"
ROOT=$(cd ../.. && pwd)
TMP=$(mktemp -d)
PIDS=""

cleanup() {
    for pid in $PIDS; do kill "$pid" 2>/dev/null || true; done
    rm -rf "$TMP"
}
trap cleanup EXIT INT TERM

REST_PORT=9994

# Build the server first, so the started process is the server itself.
go build -o "$TMP/webrpc-test" "$ROOT/cmd/webrpc-test"

"$TMP/webrpc-test" -server -rest -port=$REST_PORT -timeout=10m &
PIDS="$PIDS $!"

tries=0
until nc -z 127.0.0.1 $REST_PORT 2>/dev/null; do
    tries=$((tries + 1))
    if [ $tries -gt 300 ]; then
        echo "test server on port $REST_PORT did not start" >&2
        exit 1
    fi
    sleep 0.1
done

WEBRPC_REST_URL="http://127.0.0.1:$REST_PORT" swift test
