#!/usr/bin/env bash
# Runs the whole acceptance suite on fresh test routers, split into shards
# that run in parallel, one router each. Used by `make check`.
#
#   tools/testenv/shards.sh
#
# Settings (environment):
#   SHARDS   number of routers/shards (default 4)
#   NAME     prefix of the router names (default check): NAME-1 .. NAME-SHARDS
#   RUN      regex of the tests to run (default: every TestAcc test)
#   OUT      directory for logs (default: a new temporary directory)
#   CHANNEL, VERSION, ARCH, ACCEL, PACKAGES   as for `testenv up`
#   TESTACC_TIMEOUT   go test timeout per shard (default 120m)
#
# The tests run with ROS_STRICT_SCHEMA=1 (set it empty to allow fields
# missing from the schema). Without RUN, shard 1 also runs
# tools/testenv/smoke.sh on its router after its tests. The routers are
# removed at the end, also when the run is interrupted. Exit status 1 when a
# test or the smoke test failed.
set -euo pipefail

cd "$(dirname "$0")/../.."
shards=${SHARDS:-4}
prefix=${NAME:-check}
run=${RUN:-^TestAcc}
timeout=${TESTACC_TIMEOUT:-120m}
out=${OUT:-$(mktemp -d "${TMPDIR:-/tmp}/testacc.XXXXXX")}
mkdir -p "$out"
unset NAME

# One build of each, shared by the shards.
go build -o "$out/testenv" ./tools/testenv
go test -c -o "$out/routeros.test" ./routeros

down() {
	for i in $(seq 1 "$shards"); do
		NAME="$prefix-$i" "$out/testenv" down >/dev/null 2>&1 || true
	done
}
trap down EXIT

# Round-robin the tests over the shards.
(cd routeros && "$out/routeros.test" -test.list "$run") | grep '^TestAcc' |
	awk -v d="$out" -v n="$shards" '{print > (d "/shard-" ((NR-1)%n+1) ".tests")}'

echo "Acceptance tests: $(cat "$out"/shard-*.tests | wc -l | tr -d ' ') in $shards shards, logs in $out"
start=$(date +%s)
for i in $(seq 1 "$shards"); do
	[ -s "$out/shard-$i.tests" ] || continue
	(
		if ! NAME="$prefix-$i" "$out/testenv" up >"$out/shard-$i.up.log" 2>&1; then
			echo "shard $i: test router did not start, see $out/shard-$i.up.log"
			echo "--- FAIL: router $prefix-$i did not start" >"$out/shard-$i.log"
			exit 0
		fi
		if ! envs=$(NAME="$prefix-$i" "$out/testenv" env 2>&1); then
			echo "--- FAIL: router $prefix-$i: $envs" >"$out/shard-$i.log"
			NAME="$prefix-$i" "$out/testenv" down >/dev/null 2>&1 || true
			exit 0
		fi
		eval "$envs"
		export TF_ACC=1 ROS_STRICT_SCHEMA=${ROS_STRICT_SCHEMA-1}
		rc=0
		(cd routeros && "$out/routeros.test" -test.v -test.count=1 -test.timeout "$timeout" \
			-test.run "^($(paste -sd'|' "$out/shard-$i.tests"))\$") >"$out/shard-$i.log" 2>&1 || rc=$?
		# A timeout or crash ends the run without a final FAIL line, and the
		# tests that did not run report nothing: count it as a failure.
		if [ $rc -ne 0 ] && ! grep -qx FAIL "$out/shard-$i.log"; then
			echo "--- FAIL: shard $i: test binary exited with status $rc (timeout or crash)" >>"$out/shard-$i.log"
		fi
		if [ "$i" -eq 1 ] && [ -z "${RUN:-}" ]; then
			NAME="$prefix-$i" OUT="$out/smoke" tools/testenv/smoke.sh >"$out/smoke.log" 2>&1 || true
		fi
		NAME="$prefix-$i" "$out/testenv" down >/dev/null 2>&1 || true
		echo "shard $i: done (RouterOS $ROS_VERSION_FULL)"
	) &
	sleep 2 # stagger the boots
done
wait

pass=$(cat "$out"/shard-*.log | grep -c '^--- PASS' || true)
skip=$(cat "$out"/shard-*.log | grep -c '^--- SKIP' || true)
fail=$(cat "$out"/shard-*.log | grep -c '^--- FAIL' || true)
echo "Acceptance tests: $pass passed, $fail failed, $skip skipped in $(($(date +%s) - start))s"
status=0
if [ "$fail" -gt 0 ]; then
	grep -h -- '--- FAIL' "$out"/shard-*.log || true
	status=1
fi
if [ -f "$out/smoke.log" ]; then
	if grep -q 'destroy: OK' "$out/smoke.log" && ! grep -q 'failed\|not empty' "$out/smoke.log"; then
		echo "Smoke test: OK"
	else
		echo "Smoke test: FAILED, see $out/smoke.log"
		grep -v '^Terraform:' "$out/smoke.log" | head -20
		status=1
	fi
fi
exit $status
