#!/usr/bin/env bash
# Read-only unauthenticated smoke checks; no account creation, payment or login.
set -uo pipefail
base=https://pay-split-pied.vercel.app
api=https://paysplit-api-veq0.onrender.com
failed=0
for url in "$base/" "$base/register" "$base/login" "$base/dashboard" "$base/onboarding" "$base/verify-email" "$base/recover" "$base/admin" "$api/health" "$api/ready" "$base/health" "$base/ready"; do
 code=$(curl -sS --connect-timeout 15 --max-time 100 -o /dev/null -w '%{http_code}' "$url") || code=000
 printf '%s %s\n' "$code" "$url"
 [[ "$code" == 200 ]] || failed=1
done
for url in "$api/api/auth/google/status" "$base/api/auth/google/status"; do
 response=$(curl -fsS --connect-timeout 15 --max-time 100 "$url") || response='{}'
 if printf '%s' "$response" | python3 -c 'import json,sys; sys.exit(0 if json.load(sys.stdin).get("enabled") is True else 1)'; then echo "PASS Google enabled: $url"; else echo "FAIL Google unavailable: $url"; failed=1; fi
done
for endpoint in /api/admin/workspace/profile /api/admin/analytics; do
 code=$(curl -sS --connect-timeout 15 --max-time 100 -o /dev/null -w '%{http_code}' "$base$endpoint") || code=000
 case "$code" in 401|403) echo "PASS unauthenticated denial ($code): $endpoint";; *) echo "REVIEW unexpected status ($code): $endpoint"; failed=1;; esac
done
echo 'Smoke checks verify routing/status only, not authenticated behavior, KYC or financial processing.'
exit "$failed"
