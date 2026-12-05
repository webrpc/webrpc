# Shared shell helpers for test-server.sh and test-client.sh.
# Ports reserved for interop-rust:
#   9996: Go TestApi server
#   9997: Rust TestApi server
#   9998, 9999: wire, files and stream programs

wait_for_port() {
    tries=0
    until nc -z 127.0.0.1 "$1" 2>/dev/null; do
        tries=$((tries + 1))
        if [ "$tries" -gt 300 ]; then
            echo "test server on port $1 did not start" >&2
            exit 1
        fi
        sleep 0.1
    done
}

expect_rejected() {
    schema="$1"
    shift
    if err=$("$ROOT/bin/webrpc-gen" -target=rust -schema="$schema" "$@" -out="$TMP/rejected.rs" 2>&1); then
        echo "FAIL: $schema was not rejected" >&2
        exit 1
    fi
    case "$err" in
    *"not supported"*) ;;
    *)
        echo "FAIL: $schema failed for another reason: $err" >&2
        exit 1
        ;;
    esac
}
