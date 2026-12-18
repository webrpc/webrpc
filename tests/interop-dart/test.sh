#!/bin/sh
# Runs the Dart client interoperability tests against the webrpc REST test
# server (webrpc-test -server -rest). Requires go and the Dart SDK (dart, or
# set $DART). Set $WEBRPC_TEST to use a prebuilt webrpc-test binary.
set -eu

cd "$(dirname "$0")"
ROOT=$(cd ../.. && pwd)
DART=${DART:-dart}
TMP=$(mktemp -d)
PIDS=""

cleanup() {
    for pid in $PIDS; do kill "$pid" 2>/dev/null || true; done
    rm -rf "$TMP"
}
trap cleanup EXIT INT TERM

TESTAPI_REST_PORT=9992

# Build the server first, so the started process is the server itself.
if [ -z "${WEBRPC_TEST:-}" ]; then
    go build -o "$TMP/webrpc-test" "$ROOT/cmd/webrpc-test"
    WEBRPC_TEST="$TMP/webrpc-test"
fi

"$WEBRPC_TEST" -server -rest -port=$TESTAPI_REST_PORT -timeout=10m &
PIDS="$PIDS $!"

"$DART" pub get
# The generated code must analyze clean.
"$DART" analyze lib test
WEBRPC_REST_URL="http://127.0.0.1:$TESTAPI_REST_PORT" "$DART" test
