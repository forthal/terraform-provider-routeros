#!/usr/bin/env bash
# Smoke test of the provider as users run it: builds the provider from this
# checkout, points Terraform at it (dev_overrides) and runs
# tools/testenv/smoke/main.tf against a test router, once over REST and once
# over the API: apply, plan (must show no changes), destroy. Any warning or
# error from Terraform fails the run.
#
#   tools/testenv/smoke.sh        (router: NAME, as for `testenv env`)
#
# Settings (environment): NAME, TERRAFORM (default: terraform), OUT (default:
# a new temporary directory).
set -euo pipefail

cd "$(dirname "$0")/../.."
tf=${TERRAFORM:-terraform}
out=${OUT:-$(mktemp -d "${TMPDIR:-/tmp}/smoke.XXXXXX")}
mkdir -p "$out/bin"

envs=$(go run ./tools/testenv env)
eval "$envs"
[ -n "${ROS_TEST_REST_PORT:-}" ] || { echo "smoke: no test router, run make testenv-up first" >&2; exit 1; }

go build -o "$out/bin/terraform-provider-routeros" .
cat >"$out/terraformrc" <<RC
provider_installation {
  dev_overrides {
    "terraform-routeros/routeros" = "$out/bin"
  }
  direct {}
}
RC
export TF_CLI_CONFIG_FILE="$out/terraformrc" TF_IN_AUTOMATION=1
echo "Terraform: $("$tf" version | head -1), RouterOS $ROS_VERSION_FULL"

# check LOG: fails on error or warning diagnostics in Terraform's JSON output.
check() {
	python3 -I - "$1" <<'PY'
import json, sys
problems = 0
for line in open(sys.argv[1]):
    try:
        m = json.loads(line)
    except ValueError:
        continue
    d = m.get("diagnostic")
    if m.get("type") != "diagnostic" or not d or "development overrides" in d.get("summary", ""):
        continue
    print(f"  {d['severity']}: {d['summary']}: {(d.get('detail') or '').strip()}")
    problems += 1
sys.exit(1 if problems else 0)
PY
}

failed=0
for transport in rest api; do
	work="$out/$transport"
	mkdir -p "$work"
	cp tools/testenv/smoke/main.tf "$work/"
	if [ "$transport" = api ]; then
		export ROS_HOSTURL="apis://127.0.0.1:$ROS_TEST_APIS_PORT"
	fi
	run() { # step, terraform arguments...
		local step=$1 rc=0
		shift
		(cd "$work" && "$tf" "$@" -json -no-color -var transport=$transport >"$work/$step.log" 2>&1) || rc=$?
		if ! check "$work/$step.log" || { [ $rc -ne 0 ] && [ "$step" != plan ]; }; then
			echo "$transport: $step failed (exit $rc), see $work/$step.log"
			failed=1
			return 1
		fi
		return $rc
	}
	if run apply apply -auto-approve; then
		rc=0
		run plan plan -detailed-exitcode || rc=$?
		if [ $rc -eq 2 ]; then
			echo "$transport: plan after apply is not empty, see $work/plan.log"
			failed=1
		fi
	fi
	# Always clean up, also after a failed apply.
	run destroy destroy -auto-approve || continue
	[ $failed -eq 0 ] && echo "$transport: apply, empty plan, destroy: OK"
done
exit $failed
