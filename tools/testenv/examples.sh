#!/usr/bin/env bash
# Validates every example under examples/ (they are the code shown in the
# documentation) with `terraform validate` against the provider built from
# this checkout. No router needed. Fails on any error or warning.
#
# Settings (environment): TERRAFORM (default: terraform), OUT (default: a new
# temporary directory), JOBS (default 8).
set -euo pipefail

cd "$(dirname "$0")/../.."
tf=${TERRAFORM:-terraform}
out=${OUT:-$(mktemp -d "${TMPDIR:-/tmp}/examples.XXXXXX")}
jobs=${JOBS:-8}
root=$(pwd)
mkdir -p "$out/bin" "$out/work"

go build -o "$out/bin/terraform-provider-routeros" .
cat >"$out/terraformrc" <<EOF
provider_installation {
  dev_overrides {
    "terraform-routeros/routeros" = "$out/bin"
  }
  direct {}
}
EOF
export TF_CLI_CONFIG_FILE="$out/terraformrc"

validate() { # example directory
	local dir=$1 work
	work="$out/work/$(echo "$dir" | tr / _)"
	mkdir -p "$work"
	cp "$root/$dir"/*.tf "$work/"
	if ! grep -q required_providers "$work"/*.tf; then
		printf 'terraform {\n  required_providers {\n    routeros = { source = "terraform-routeros/routeros" }\n  }\n}\n' >"$work/_provider.tf"
	fi
	(cd "$work" && "$tf" validate -json -no-color >"$work.json" 2>&1) || true
}

n=0
for dir in examples/provider examples/resources/* examples/data-sources/*; do
	ls "$dir"/*.tf >/dev/null 2>&1 || continue
	validate "$dir" &
	n=$((n + 1))
	if [ $((n % jobs)) -eq 0 ]; then wait; fi
done
wait

python3 -I - "$out/work" <<'EOF'
import glob, json, os, sys
problems = 0
files = sorted(glob.glob(os.path.join(sys.argv[1], "*.json")))
for f in files:
    name = os.path.basename(f)[:-5].replace("_", "/", 2)
    try:
        result = json.load(open(f))
    except ValueError:
        print(f"ERROR   {name}: {open(f).read().strip()[:300]}")
        problems += 1
        continue
    for d in result.get("diagnostics", []):
        if "development overrides" in d.get("summary", ""):
            continue  # the dev_overrides notice itself
        where = d.get("range", {}).get("filename", "")
        print(f"{d['severity'].upper():7} {name} {where}: {d['summary']}. {(d.get('detail') or '').splitlines()[0] if d.get('detail') else ''}")
        problems += 1
print(f"Examples: {len(files)} validated, {problems} problem(s)")
sys.exit(1 if problems else 0)
EOF
