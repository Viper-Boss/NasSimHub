#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
command -v asterisk >/dev/null
command -v python3 >/dev/null
fixture_dir=$(mktemp -d)
test -n "$fixture_dir"
export SIP_TEST_ROOT="$fixture_dir/fixture"
export SIP_CONFIG_TOOL="$fixture_dir/siphub-config"
export NASSIMHUB_SIP_TEST_ROOT="$SIP_TEST_ROOT"
export NASSIMHUB_SIP_TEST_CLIENT="$PWD/internal/siphub/testdata/sip_cellular_client.py"
fixture_pid=
cleanup() {
    result=$?
    if [[ -n "$fixture_pid" ]]; then
        touch "$SIP_TEST_ROOT/stop"
        wait "$fixture_pid" || true
    fi
    if [[ "$result" == 0 ]]; then
        rm -r -- "$fixture_dir"
    else
        printf 'SIP test logs retained in %s\n' "$fixture_dir" >&2
        tail -60 "$SIP_TEST_ROOT/asterisk.log" >&2 || true
    fi
    exit "$result"
}
trap cleanup EXIT
go build -o "$SIP_CONFIG_TOOL" ./cmd/siphub-config
python3 internal/siphub/testdata/asterisk_fixture.py >"$fixture_dir/startup.log" 2>&1 &
fixture_pid=$!
for i in $(seq 1 40); do
    if grep -q 'ARI READY' "$fixture_dir/startup.log"; then break; fi
    kill -0 "$fixture_pid"
    sleep 0.5
done
grep -q 'ARI READY' "$fixture_dir/startup.log"
python3 internal/siphub/testdata/sip_test_client.py
go test -race -count=1 -run TestAsteriskCellularGateway -v ./internal/siphub
