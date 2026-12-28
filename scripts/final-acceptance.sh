#!/usr/bin/env bash
# Local build/test runner. No deployment, migrations, pay-ins or live credentials.
set -uo pipefail
umask 077
root=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)
cd "$root" || exit 1
mode=${1:---unit}
case "$mode" in --unit|--local-db) ;; *) echo 'Usage: bash scripts/final-acceptance.sh [--unit|--local-db]'; exit 2;; esac
out=$(mktemp -d "${TMPDIR:-/tmp}/paysplit-acceptance.XXXXXXXX") || exit 1
printf 'Evidence folder (private; redact before sharing): %s\n' "$out"
results="$out/results.tsv"
printf 'check\tstatus\n' > "$results"
failed=0
run(){ local label=$1; shift; printf '\n== %s ==\n' "$label"; "$@" > "$out/$label.log" 2>&1; local rc=$?; if ((rc==0)); then printf '%s\tPASS\n' "$label" >> "$results"; else printf '%s\tFAIL (%s)\n' "$label" "$rc" >> "$results"; failed=1; fi; printf 'Exit: %s (see %s.log)\n' "$rc" "$label"; }
# Deliberately isolate provider credentials from test subprocesses.
clean=(env -i "PATH=$PATH" "HOME=$HOME" "LANG=C.UTF-8" "TMPDIR=${TMPDIR:-/tmp}")
for bin in go node npm git python3; do command -v "$bin" >/dev/null || { echo "Missing prerequisite: $bin"; exit 2; }; done
for dir in backend frontend; do [[ -d "$dir" ]] || { echo "Missing $dir"; exit 2; }; done
{ date -u; git rev-parse HEAD; git status --porcelain; go version; node --version; npm --version; } > "$out/context.txt" 2>&1
if [[ "$mode" == --local-db ]]; then
  [[ -n ${TEST_DATABASE_URL:-} ]] || { echo 'Export a dedicated local TEST_DATABASE_URL first.'; exit 2; }
  # Reject remote hosts, unsafe query parameters and databases other than paysplit_test.
  python3 - <<'PY' || exit 2
import os, urllib.parse as u
try:
 p=u.urlsplit(os.environ['TEST_DATABASE_URL'])
 q=u.parse_qs(p.query,keep_blank_values=True)
 assert p.scheme in ('postgres','postgresql') and p.hostname in ('localhost','127.0.0.1','::1') and p.path=='/paysplit_test' and not p.fragment
 assert set(q)<= {'sslmode'} and all(v in ['disable','require','verify-ca','verify-full','prefer'] for v in q.get('sslmode',[]))
except Exception:
 print('Refusing database: use only a local PostgreSQL URI for paysplit_test.'); raise SystemExit(1)
PY
  command -v psql >/dev/null || { echo 'Missing psql'; exit 2; }
  db=$("${clean[@]}" psql "$TEST_DATABASE_URL" -XAt -v ON_ERROR_STOP=1 -c 'SELECT current_database()' 2>/dev/null) || { echo 'Cannot verify dedicated test database.'; exit 2; }
  [[ "$db" == paysplit_test ]] || { echo 'Refusing non-test database.'; exit 2; }
  clean+=("TEST_DATABASE_URL=$TEST_DATABASE_URL")
fi
( cd backend && "${clean[@]}" go test -v -count=1 -p 1 ./... ) > "$out/go-tests.log" 2> "$out/go-tests.stderr"; rc=$?
python3 "$root/scripts/acceptance-evidence.py" "$out/go-tests.log" "$out/go-test-summary.txt"; summary_rc=$?
if ((rc==0 && summary_rc==0)); then printf 'go-tests\tPASS (review skips)\n' >> "$results"; else printf 'go-tests\tFAIL or insufficient evidence (go=%s summary=%s)\n' "$rc" "$summary_rc" >> "$results"; failed=1; fi
cat "$out/go-test-summary.txt"
cd "$root/backend" || exit 1
run go-build-local "${clean[@]}" go build -o "$out/api" ./cmd/api
run go-build-hosted "${clean[@]}" go build -o "$out/hosted-customer" ./cmd/hosted-customer
run go-build-admin "${clean[@]}" go build -o "$out/admin-create" ./cmd/admin-create
cd "$root/frontend" || exit 1
if [[ ! -d node_modules ]]; then echo 'Install locked dependencies with npm ci in frontend first.'; printf 'frontend-dependencies\tBLOCKED\n' >> "$results"; failed=1; else
  run frontend-hosted-build "${clean[@]}" npm run build -- --config vite.paysplit.config.ts --mode hosted
  run route-regression "${clean[@]}" node tests/hosted-page-routes-check.cjs
  run admin-js-syntax "${clean[@]}" node --check public/admin/assets/hosted.js
  mkdir -p "$out/voice"
  printf '{"type":"commonjs"}\n' > "$out/voice/package.json"
  run voice-compile "${clean[@]}" ./node_modules/.bin/tsc --ignoreConfig --target ES2022 --module commonjs --strict --lib ES2022,DOM --rootDir src/dashboard --outDir "$out/voice" src/dashboard/voice-player.ts src/dashboard/voice.ts src/dashboard/personal-voice.ts src/dashboard/natural-clips.ts
  run voice-mobile-regression "${clean[@]}" node tests/dashboard-mobile-voice-check.cjs "$out/voice"
fi
# Audit only, never npm audit fix. A nonzero exit requires review of the output.
run npm-audit "${clean[@]}" npm audit
if command -v govulncheck >/dev/null; then
  cd "$root/backend" || exit 1
  run go-vulnerability-scan "${clean[@]}" govulncheck ./...
else
  printf 'go-vulnerability-scan\tNOT RUN (govulncheck missing)\n' >> "$results"; failed=1
fi
printf '\n'; cat "$results"
printf '\nEvidence: %s\n' "$out"
echo 'A passing automated run is not PRD acceptance. Review skipped tests and complete hosted/manual cases.'
exit "$failed"
