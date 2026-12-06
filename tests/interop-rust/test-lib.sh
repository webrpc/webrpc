# Shared shell helpers for test.sh, test-server.sh and test-client.sh.
# Every interop server binds port 0 and atomically publishes its bound host:port
# to a fresh per-invocation -addr-file only after listen/bind succeeds.

new_addr_file() {
    f=$(mktemp "$TMP/${1}.XXXXXX.addr")
    rm -f "$f"
    printf '%s\n' "$f"
}

wait_for_addr_file() {
    pid="$1"
    file="$2"
    tries=0
    while [ "$tries" -lt 300 ]; do
        if [ -s "$file" ]; then
            return 0
        fi
        if ! kill -0 "$pid" 2>/dev/null; then
            echo "server pid $pid exited before publishing $file" >&2
            return 1
        fi
        tries=$((tries + 1))
        sleep 0.05
    done
    echo "timed out waiting for server pid $pid to publish $file" >&2
    return 1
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
