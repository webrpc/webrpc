#!/bin/sh
# Runs the Kotlin client against the REST routes suite (TestApiRest) of the
# webrpc test server (webrpc-test -server -rest). Requires go, a JDK (17+) and
# gradle (or set $GRADLE, eg. a wrapper). Set $WEBRPC_REST_URL to test against
# a server that is already running, eg. one outside a docker container.
set -eu

cd "$(dirname "$0")"
ROOT=$(cd ../.. && pwd)
GRADLE=${GRADLE:-gradle}
TMP=$(mktemp -d)
PID=""

cleanup() {
    if [ -n "$PID" ]; then kill "$PID" 2>/dev/null || true; fi
    rm -rf "$TMP"
}
trap cleanup EXIT INT TERM

if [ -z "${WEBRPC_REST_URL:-}" ]; then
    PORT=9975
    go build -o "$TMP/webrpc-test" "$ROOT/cmd/webrpc-test"
    "$TMP/webrpc-test" -server -rest -port=$PORT -timeout=10m &
    PID=$!
    tries=0
    until nc -z 127.0.0.1 $PORT 2>/dev/null; do
        tries=$((tries + 1))
        if [ $tries -gt 300 ]; then
            echo "test server on port $PORT did not start" >&2
            exit 1
        fi
        sleep 0.1
    done
    export WEBRPC_REST_URL="http://127.0.0.1:$PORT"
fi

"$GRADLE" --no-daemon --console=plain test
