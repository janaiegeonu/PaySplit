#!/usr/bin/env bash
# Local evidence + unauthenticated hosted checks; no deployments or payment requests.
set -uo pipefail
umask 077
cd "$(dirname "${BASH_SOURCE[0]}")/.." || exit 1
mode=${1:---unit}
case "$mode" in --unit|--local-db) ;; *) echo 'Use --unit or --local-db'; exit 2;; esac
out=$(mktemp -d "${TMPDIR:-/tmp}/paysplit-final.XXXXXXXX") || exit 1
printf 'Combined evidence: %s\n' "$out"
bash scripts/final-acceptance.sh "$mode" 2>&1 | tee "$out/regression.log"
a=${PIPESTATUS[0]}
bash scripts/hosted-smoke.sh 2>&1 | tee "$out/hosted.log"
b=${PIPESTATUS[0]}
printf 'Regression exit: %s\nHosted smoke exit: %s\nManual and PRD acceptance: NOT AUTOMATICALLY SIGNED OFF\n' "$a" "$b" | tee "$out/summary.txt"
((a==0 && b==0))
