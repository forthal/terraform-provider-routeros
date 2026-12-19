#!/usr/bin/env bash
# Runs the acceptance suite on the newest release of every RouterOS channel
# at the same time (tools/testenv/shards.sh per version; a version shared by
# two channels runs once). Used by `make check`.
#
# Support policy (README, "Supported RouterOS versions"): failures on
# long-term or stable fail the run; failures on testing or development are
# reported but do not.
#
# Settings (environment): SHARDS per version (default 2), RUN,
# TESTACC_TIMEOUT, ARCH, ACCEL, PACKAGES as for shards.sh; OUT (default: a
# new temporary directory) gets one subdirectory per version.
set -uo pipefail

cd "$(dirname "$0")/../.."
out=${OUT:-$(mktemp -d "${TMPDIR:-/tmp}/check.XXXXXX")}
mkdir -p "$out"
unset CHANNEL VERSION NAME

versions=$(go run ./tools/testenv versions) || exit 1
order=() # unique versions, in channel order
labels=() # channels of each version, comma-separated
while read -r channel version; do
	[ -n "$version" ] || continue
	i=0
	while [ $i -lt ${#order[@]} ] && [ "${order[$i]}" != "$version" ]; do i=$((i + 1)); done
	if [ $i -eq ${#order[@]} ]; then
		order+=("$version")
		labels+=("$channel")
	else
		labels[$i]="${labels[$i]},$channel"
	fi
done <<<"$versions"

echo "Acceptance tests on ${#order[@]} versions in parallel, ${SHARDS:-2} routers each, logs in $out"
for version in "${order[@]}"; do
	(
		VERSION=$version NAME="check-${version//./-}" SHARDS=${SHARDS:-2} OUT="$out/$version" \
			tools/testenv/shards.sh >"$out/$version.log" 2>&1
		echo $? >"$out/$version.status"
	) &
	sleep 5 # stagger the downloads and boots
done
wait

failed=0
printf '\n%-22s %-10s %-16s %s\n' CHANNEL VERSION STATUS TESTS
for i in "${!order[@]}"; do
	version=${order[$i]}
	result=$(grep -h 'passed,' "$out/$version.log" | tail -1 | sed 's/^Acceptance tests: //')
	[ -n "$result" ] || result="no result, see $out/$version.log"
	smoke=$(grep -h '^Smoke test:' "$out/$version.log" | sed 's/, see .*//')
	result="$result${smoke:+; $smoke}"
	status=$(cat "$out/$version.status" 2>/dev/null || echo 1)
	mark=ok
	if [ "$status" != 0 ]; then
		case ",${labels[$i]}," in
		*,long-term,* | *,stable,*) mark=FAIL; failed=1 ;;
		*) mark="fail (allowed)" ;;
		esac
	fi
	printf '%-22s %-10s %-16s %s\n' "${labels[$i]}" "$version" "$mark" "$result"
done
for i in "${!order[@]}"; do
	version=${order[$i]}
	if [ "$(cat "$out/$version.status" 2>/dev/null || echo 1)" != 0 ]; then
		echo
		echo "== $version (${labels[$i]})"
		sed -n '/passed,/,$p' "$out/$version.log" | tail -n +2
	fi
done
exit $failed
