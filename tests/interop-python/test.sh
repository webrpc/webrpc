#!/bin/sh
# Runs the Python generator tests: the generated example's roundtrip suite,
# checks of the generator's input validation, and the interoperability tests
# against the Go reference implementation (webrpc-test): the generated client
# against the Go server, and the Go client against the generated WSGI server.
# Requires go and Python 3.11+ with httpx (see `make venv`), or set $PYTHON.
set -eu

cd "$(dirname "$0")"
ROOT=$(cd ../.. && pwd)
PYTHON=${PYTHON:-python3}
TMP=$(mktemp -d "${TMPDIR:-/tmp}/webrpc-python.XXXXXX")
PIDS=""

cleanup() {
    for pid in $PIDS; do kill "$pid" 2>/dev/null || true; done
    rm -rf "$TMP"
}
trap cleanup EXIT INT TERM

gen() {
    "$ROOT/bin/webrpc-gen" -target=python "$@"
}

echo "example roundtrip"
"$PYTHON" test_example.py

expect_rejected() {
    if err=$(gen -schema="$1" -client -server -out="$TMP/rejected.py" 2>&1); then
        echo "FAIL: $1 was not rejected" >&2
        exit 1
    fi
    case "$err" in
    *"not supported"*) ;;
    *)
        echo "FAIL: $1 failed for another reason: $err" >&2
        exit 1
        ;;
    esac
}

echo "wire format"
"$PYTHON" test_wire.py

echo "streaming and file schemas are rejected"
for schema in streaming.ridl file.ridl file-field.ridl; do
    expect_rejected $schema
done

echo "keyword identifiers generate valid Python"
gen -schema=keywords.ridl -client -server -out="$TMP/keywords.py" >/dev/null
"$PYTHON" -m py_compile "$TMP/keywords.py"
"$PYTHON" - "$TMP/keywords.py" <<'PY'
import importlib.util
import sys

spec = importlib.util.spec_from_file_location("keywords_gen", sys.argv[1])
module = importlib.util.module_from_spec(spec)
sys.modules[spec.name] = module
spec.loader.exec_module(module)

assert module.Escaped.message == "a\nb\tc", repr(module.Escaped.message)
assert module.Label.Escaped.value == "a\nb\tc", repr(module.Label.Escaped.value)
assert module._status_line(200) == "200 OK"
PY

echo "service names that match stdlib modules don't shadow them"
gen -schema=shadow.ridl -client -server -out="$TMP/shadow.py" >/dev/null
"$PYTHON" - "$TMP/shadow.py" <<'PY'
import importlib.util
import io
import json
import logging
import sys

spec = importlib.util.spec_from_file_location("shadow_gen", sys.argv[1])
module = importlib.util.module_from_spec(spec)
sys.modules[spec.name] = module
spec.loader.exec_module(module)
logging.getLogger(spec.name).addHandler(logging.NullHandler())
assert module.math.__name__ == "math" and module.json.__name__ == "json" and module.logging.__name__ == "logging"


class Impl:
    def ratio(self, f):
        return f * 2

    def fail(self):
        raise KeyError("x")


def call(path, body):
    raw = json.dumps(body).encode()
    environ = {
        "REQUEST_METHOD": "POST",
        "PATH_INFO": path,
        "CONTENT_TYPE": "application/json",
        "CONTENT_LENGTH": str(len(raw)),
        "wsgi.input": io.BytesIO(raw),
    }
    status = []
    out = b"".join(module.mathServer(Impl())(environ, lambda s, h: status.append(s)))
    return status[0], json.loads(out)


assert call("/rpc/math/Ratio", {"f": 1.5}) == ("200 OK", {"f": 3.0})
status, body = call("/rpc/math/Fail", {})
assert (status, body["error"]) == ("500 Internal Server Error", "WebrpcServerPanic"), (status, body)
PY

GO_SERVER_PORT=9994
PY_SERVER_PORT=9995

wait_for_port() {
    tries=0
    until nc -z 127.0.0.1 "$1" 2>/dev/null; do
        tries=$((tries + 1))
        if [ $tries -gt 300 ]; then
            echo "test server on port $1 did not start" >&2
            exit 1
        fi
        sleep 0.1
    done
}

go build -o "$TMP/webrpc-test" "$ROOT/cmd/webrpc-test"

echo "Python client -> Go server"
"$TMP/webrpc-test" -server -port=$GO_SERVER_PORT -timeout=10m &
PIDS="$PIDS $!"
wait_for_port $GO_SERVER_PORT
"$PYTHON" test_interop.py "http://127.0.0.1:$GO_SERVER_PORT"

echo "Go client -> Python server"
"$PYTHON" serve.py $PY_SERVER_PORT &
PIDS="$PIDS $!"
wait_for_port $PY_SERVER_PORT
# The file type is not supported by the Python generator.
"$TMP/webrpc-test" -client -url="http://127.0.0.1:$PY_SERVER_PORT" -skip=files
echo "GO CLIENT OK"
