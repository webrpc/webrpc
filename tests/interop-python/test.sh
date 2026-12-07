#!/bin/sh
# Runs the Python generator tests: the generated example's roundtrip suite,
# checks of the generator's input validation, and the interoperability tests
# against the Go reference implementation (webrpc-test): the generated client
# against the Go server, and the Go client against the generated WSGI server,
# for the RPC (TestApi, with its file methods) and the REST (TestApiRest)
# suites; and the output streams of ../interop-rust/stream.ridl and the file
# methods of ../interop-rust/files.ridl against their Go fixtures, both ways.
# Requires go and Python 3.13+; the static checks need the tools of
# requirements-dev.txt (see `make venv`). Set $PYTHON to pick the interpreter.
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

echo "client and server core"
"$PYTHON" test_core.py

echo "async client, handle_async and asgi_app"
"$PYTHON" test_async.py

echo "output streams in process"
"$PYTHON" test_stream.py

echo "file methods in process"
gen -schema=../interop-rust/server-files.ridl -client -server -out="$TMP/server-files.py" >/dev/null
"$PYTHON" test_files.py "$TMP/server-files.py"

echo "python-basics example"
"$PYTHON" -m unittest discover -s ../../_examples/python-basics -t ../../_examples/python-basics

expect_rejected() {
    # $1: the schema; $2: a part of the expected error.
    if err=$(gen -schema="$1" -client -server -out="$TMP/rejected.py" 2>&1); then
        echo "FAIL: $1 was not rejected" >&2
        exit 1
    fi
    case "$err" in
    *"$2"*) ;;
    *)
        echo "FAIL: $1 failed for another reason: $err" >&2
        exit 1
        ;;
    esac
}

echo "wire format"
"$PYTHON" test_wire.py

echo "REST routes in process (TestApiRest and the Rust interop's REST schemas)"
for schema in client-rest server-rest; do
    gen -schema=../interop-rust/$schema.ridl -client -server -out="$TMP/$schema.py" >/dev/null
done
gen -schema=../interop-rust/argmeta-rest.json -client -server -out="$TMP/argmeta-rest.py" >/dev/null
gen -schema=rest-empty.ridl -client -server -out="$TMP/rest-empty.py" >/dev/null
"$PYTHON" test_rest.py "$TMP/server-rest.py" "$TMP/client-rest.py" "$TMP/argmeta-rest.py" "$TMP/rest-empty.py"

# Requires the pinned tools of requirements-dev.txt (see `make venv`).
echo "static checks: ruff over the generated modules, mypy and pyright (strict) over generated modules and the typing fixtures"
STATIC="$TMP/static"
mkdir -p "$STATIC"
gen -schema=example.ridl -out="$STATIC/example_types.py" >/dev/null
gen -schema=../schema/test.ridl -out="$STATIC/test_types.py" >/dev/null
gen -schema=wire.ridl -out="$STATIC/wire_types.py" >/dev/null
gen -schema=../interop-rust/wire.ridl -out="$STATIC/go_wire_types.py" >/dev/null
gen -schema=../interop-rust/stream.ridl -out="$STATIC/stream_types.py" >/dev/null
gen -schema=../interop-rust/files.ridl -out="$STATIC/files_types.py" >/dev/null
for schema in example ../schema/test wire rest-empty ../interop-rust/client-rest ../interop-rust/server-rest ../interop-rust/stream ../interop-rust/files ../interop-rust/server-files; do
    name=$(basename $schema | tr - _)
    gen -schema=$schema.ridl -client -server -out="$STATIC/${name}_full.py" >/dev/null
    gen -schema=$schema.ridl -client -out="$STATIC/${name}_client.py" >/dev/null
    gen -schema=$schema.ridl -server -out="$STATIC/${name}_server.py" >/dev/null
done
for schema in ../interop-rust/argmeta-rest ../interop-rust/dr2-stream-shapes ../interop-rust/dr2-file-shapes hidden; do
    gen -schema=$schema.json -client -server -out="$STATIC/$(basename $schema | tr - _)_full.py" >/dev/null
done
cp typing_fixture.py typing_service.py typing_async_service.py typing_stream_service.py typing_files_service.py "$STATIC/"
# The example is typed too: its modules have names no other file here uses.
cp ../../_examples/python-basics/*.py "$STATIC/"
# pyright resolves the fixture's imports from its project root: make that $STATIC.
printf '{"extends": "%s/pyproject.toml"}\n' "$PWD" >"$STATIC/pyrightconfig.json"
"$PYTHON" -m ruff check --quiet --config pyproject.toml ./*.gen.py "$STATIC"
"$PYTHON" -m mypy --config-file pyproject.toml --no-error-summary "$STATIC"
# --pythonpath: resolve installed packages (uvicorn) from the interpreter under
# test; it needs a path, and PYTHON may be a bare name such as python3.
PYEXE=$("$PYTHON" -c "import sys; print(sys.executable)")
"$PYTHON" -m pyright --pythonpath "$PYEXE" --project "$STATIC"

echo "static checks: a service class mixing sync and async methods fits neither protocol"
NEGATIVE="$TMP/negative"
mkdir -p "$NEGATIVE"
cp "$STATIC/example_full.py" typing_async_service.py typing_mixed_service.py "$NEGATIVE/"
printf '{"extends": "%s/pyproject.toml"}\n' "$PWD" >"$NEGATIVE/pyrightconfig.json"
expect_type_errors() {
    # $1: the checker's name; the rest: the command. Both assignments must fail, nothing else.
    name=$1
    shift
    if out=$("$@" 2>&1); then
        echo "FAIL: $name accepted typing_mixed_service.py" >&2
        exit 1
    fi
    lines=$(printf '%s\n' "$out" | grep -o 'typing_mixed_service.py:[0-9]*' | sort -u | cut -d: -f2 | tr '\n' ' ')
    if [ "$lines" != "15 16 " ]; then
        echo "FAIL: $name: expected errors on lines 15 and 16 of typing_mixed_service.py, got: $out" >&2
        exit 1
    fi
}
expect_type_errors mypy "$PYTHON" -m mypy --config-file pyproject.toml --no-error-summary "$NEGATIVE/typing_mixed_service.py"
expect_type_errors pyright "$PYTHON" -m pyright --pythonpath "$PYEXE" --project "$NEGATIVE" "$NEGATIVE/typing_mixed_service.py"

echo "stream inputs and ambiguous stream outputs are rejected"
expect_rejected stream-input.json "streaming inputs are not supported"
expect_rejected stream-map.json "can't be told apart from a stream error"

echo "a basepath outside ASCII is percent-encoded"
gen -schema=basepath.ridl -client -server -out="$TMP/basepath.py" >/dev/null
"$PYTHON" test_basepath.py "$TMP/basepath.py"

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
assert module.Kind.class_.value == "class"
assert module.Thing(class_="c", from_="f", kind=module.Kind.normal).to_dict() == {"class": "c", "from": "f", "kind": "normal"}
assert module.Label.Escaped.value == "a\nb\tc", repr(module.Label.Escaped.value)
assert module._status_line(200) == "200 OK"
PY

GO_SERVER_PORT=9994
PY_SERVER_PORT=9995
GO_WIRE_PORT=9996
GO_REST_PORT=9999
GO_HIDDEN_PORT=9990
PY_ASGI_PORT=9988
PY_HIDDEN_PORT=9989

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

echo "Python client -> Go REST server"
"$TMP/webrpc-test" -server -rest -port=$GO_REST_PORT -timeout=10m &
PIDS="$PIDS $!"
wait_for_port $GO_REST_PORT
"$PYTHON" test_rest.py "http://127.0.0.1:$GO_REST_PORT"

echo "Python client -> Go wire server (every type both ways, json metas)"
go build -o "$TMP/wire-go" ../interop-rust/go/wire
gen -schema=../interop-rust/wire.ridl -client -out="$TMP/go_wire.py" >/dev/null
gen -schema=../interop-rust/argmeta.json -client -out="$TMP/go_argmeta.py" >/dev/null
"$TMP/wire-go" -port=$GO_WIRE_PORT 2>/dev/null &
PIDS="$PIDS $!"
wait_for_port $GO_WIRE_PORT
"$PYTHON" test_go_wire.py "$TMP/go_wire.py" "$TMP/go_argmeta.py" "http://127.0.0.1:$GO_WIRE_PORT"

echo "Python client -> Go server (json = - arguments, RPC and REST)"
go build -o "$TMP/hidden-go" ./go/hidden
gen -schema=hidden.json -client -server -out="$TMP/hidden.py" >/dev/null
"$TMP/hidden-go" -port=$GO_HIDDEN_PORT 2>/dev/null &
PIDS="$PIDS $!"
wait_for_port $GO_HIDDEN_PORT
"$PYTHON" test_go_hidden.py "$TMP/hidden.py" client "http://127.0.0.1:$GO_HIDDEN_PORT"

echo "Go client -> Python server (json = - arguments, RPC and REST)"
"$PYTHON" test_go_hidden.py "$TMP/hidden.py" serve $PY_HIDDEN_PORT &
PIDS="$PIDS $!"
wait_for_port $PY_HIDDEN_PORT
"$TMP/hidden-go" -client -url="http://127.0.0.1:$PY_HIDDEN_PORT"

echo "Go client -> Python server"
"$PYTHON" serve.py $PY_SERVER_PORT &
PIDS="$PIDS $!"
wait_for_port $PY_SERVER_PORT
"$TMP/webrpc-test" -client -url="http://127.0.0.1:$PY_SERVER_PORT"
echo "GO CLIENT OK"

echo "Go REST client -> Python server"
"$TMP/webrpc-test" -client -rest -url="http://127.0.0.1:$PY_SERVER_PORT"
echo "GO REST CLIENT OK"

echo "Go client -> Python async services over asgi_app under uvicorn (RPC and REST)"
"$PYTHON" serve.py $PY_ASGI_PORT asgi &
PIDS="$PIDS $!"
wait_for_port $PY_ASGI_PORT
"$TMP/webrpc-test" -client -url="http://127.0.0.1:$PY_ASGI_PORT"
"$TMP/webrpc-test" -client -rest -url="http://127.0.0.1:$PY_ASGI_PORT"
echo "GO CLIENT -> ASGI OK"

PY_STREAM_PORT=9986
PY_STREAM_ASGI_PORT=9987

echo "Python sync and async stream clients -> Go stream server"
go build -o "$TMP/stream-go" ../interop-rust/go/stream
"$TMP/stream-go" -port=0 -addr-file="$TMP/stream.addr" 2>/dev/null &
PIDS="$PIDS $!"
tries=0
until [ -s "$TMP/stream.addr" ]; do
    tries=$((tries + 1))
    if [ $tries -gt 300 ]; then
        echo "the Go stream server did not start" >&2
        exit 1
    fi
    sleep 0.1
done
"$PYTHON" test_stream.py client "http://$(cat "$TMP/stream.addr")"

echo "Go stream client -> Python WSGI and ASGI stream servers"
"$PYTHON" test_stream.py serve $PY_STREAM_PORT &
PIDS="$PIDS $!"
"$PYTHON" test_stream.py serve $PY_STREAM_ASGI_PORT asgi &
PIDS="$PIDS $!"
wait_for_port $PY_STREAM_PORT
wait_for_port $PY_STREAM_ASGI_PORT
"$TMP/stream-go" -client -url="http://127.0.0.1:$PY_STREAM_PORT"
"$TMP/stream-go" -client -url="http://127.0.0.1:$PY_STREAM_ASGI_PORT"

PY_FILES_PORT=9984
PY_FILES_ASGI_PORT=9985

echo "Python sync and async file clients -> Go files server"
go build -o "$TMP/files-go" ../interop-rust/go/files
"$TMP/files-go" -port=0 -addr-file="$TMP/files.addr" 2>/dev/null &
PIDS="$PIDS $!"
tries=0
until [ -s "$TMP/files.addr" ]; do
    tries=$((tries + 1))
    if [ $tries -gt 300 ]; then
        echo "the Go files server did not start" >&2
        exit 1
    fi
    sleep 0.1
done
"$PYTHON" test_files.py client "http://$(cat "$TMP/files.addr")"

echo "Go files client -> Python WSGI (werkzeug) and ASGI file servers"
"$PYTHON" test_files.py serve $PY_FILES_PORT &
PIDS="$PIDS $!"
"$PYTHON" test_files.py serve $PY_FILES_ASGI_PORT asgi &
PIDS="$PIDS $!"
wait_for_port $PY_FILES_PORT
wait_for_port $PY_FILES_ASGI_PORT
"$TMP/files-go" -client -url="http://127.0.0.1:$PY_FILES_PORT"
"$TMP/files-go" -client -url="http://127.0.0.1:$PY_FILES_ASGI_PORT"

GO_PATHCASE_PORT=9997
PY_PATHCASE_PORT=9998

echo "Python client -> Go server (pathcase)"
"$TMP/webrpc-test" -server -pathcase -port=$GO_PATHCASE_PORT -timeout=10m &
PIDS="$PIDS $!"
wait_for_port $GO_PATHCASE_PORT
"$PYTHON" - "http://127.0.0.1:$GO_PATHCASE_PORT" <<'PY'
import importlib.util
import sys

spec = importlib.util.spec_from_file_location("pathcase_gen", "pathcase.gen.py")
mod = importlib.util.module_from_spec(spec)
sys.modules[spec.name] = mod
spec.loader.exec_module(mod)

client = mod.PathCaseClient(sys.argv[1])
assert client.get_user(42) == "user-42"
client.ping()
print("PYTHON PATHCASE CLIENT OK")
PY

echo "Go client -> Python server (pathcase)"
"$PYTHON" - "$PY_PATHCASE_PORT" <<'PY' &
import importlib.util
import sys
from wsgiref.simple_server import make_server

spec = importlib.util.spec_from_file_location("pathcase_gen", "pathcase.gen.py")
mod = importlib.util.module_from_spec(spec)
sys.modules[spec.name] = mod
spec.loader.exec_module(mod)


class Impl:
    def get_user(self, ctx: mod.RequestContext, id: int) -> str:
        return f"user-{id}"

    def ping(self, ctx: mod.RequestContext) -> None:
        return None


make_server("127.0.0.1", int(sys.argv[1]), mod.wsgi_app(mod.PathCaseServer(Impl()))).serve_forever()
PY
PIDS="$PIDS $!"
wait_for_port $PY_PATHCASE_PORT
"$TMP/webrpc-test" -client -pathcase -url="http://127.0.0.1:$PY_PATHCASE_PORT"
echo "GO PATHCASE CLIENT OK"
