> Administrator instructions in this historical document are superseded by `PHASE_16_14F3C_1A_ADMIN_COMPLETE.md`: canonical `/admin`, minimum 8-character password policy, hosted recovery and explicit pay-in permission.

# PaySplit — hosted administrator recovery and canonical page routes

Incremental update for Phase 16.14F3B.2B / F3C.1 / F3C.2 after the hosted Google startup fix. Back up or commit your current work before extraction. Do not overwrite unrelated local changes blindly. No new dependencies or migrations. Financial logic, voice, customer password logic, and backend API paths are unchanged.

## Local checks

From the repository root:

```bash
(cd backend && go test -count=1 ./... && go build -o /tmp/paysplit-hosted-check ./cmd/hosted-customer && go build -o /tmp/paysplit-admin-check ./cmd/admin-create)
(cd frontend && node tests/hosted-page-routes-check.cjs && npm run build -- --config vite.paysplit.config.ts --mode hosted)
```

## Hosted administrator account

Use the existing direct Neon URL for the dedicated `paysplit_assessment` database; never the local dev database or pooler URL. The email must be the exact lowercase `HOSTED_ADMIN_EMAIL` configured in Render. The operator command reads the password from stdin. Run in a Bash subshell and paste secrets only at the silent prompts, not into commands, source, logs or chat. The password must be 16–72 bytes, no control characters.

```bash
cd ~/PaySplit/backend
(
  export APP_ENV=hosted_customer
  read -rp 'Hosted administrator email: ' HOSTED_ADMIN_EMAIL
  export HOSTED_ADMIN_EMAIL
  read -rsp 'Direct hosted assessment database URL: ' HOSTED_CUSTOMER_DATABASE_URL; echo
  export HOSTED_CUSTOMER_DATABASE_URL
  read -rsp 'New admin password: ' ADMIN_PASSWORD; echo
  printf '%s\n' "$ADMIN_PASSWORD" | go run ./cmd/admin-create \
    -confirm-hosted -reset-existing -email "$HOSTED_ADMIN_EMAIL"
)
```

If this reports no active account, verify the email and database. If no account exists, run the same subshell but replace `-confirm-hosted -reset-existing -email "$HOSTED_ADMIN_EMAIL"` with `-confirm-hosted -email "$HOSTED_ADMIN_EMAIL" -first-name Janai -last-name Egeonu`. If creation reports duplicate email, do not delete or reactivate accounts; investigate the status and configured email. A password reset preserves role, account status and pay-in permission; revokes active administrator sessions and unused administrator recovery tokens; records a system audit event. Recent login throttling still applies (five failed attempts in the prior 15 minutes), so allow that interval to pass before retrying. No reset endpoint is exposed publicly.

## Deployment

Stage only the files in this ZIP. Review `git diff --cached --stat`, commit and push to the connected branch. Deploy Vercel first (new routes and legacy redirects), then Render. Old customer links redirect, so existing emails remain usable; test old verification query strings and old recovery token fragments in a real browser. Vercel rewrites retain existing API proxy, health and readiness, private-page cache policies and administrator CSP. Local development retains existing HTML entry points; dashboard subviews retain hash routes.

## Render settings

Keep existing APP_ENV, database, KYC, Flutterwave test receipt processing, encryption, transactional email and provider settings. Set ENABLE_HOSTED_ADMIN=1, ENABLE_HOSTED_MANUAL_SPLIT=1 (only with existing hosted execution enabled), ENABLE_HOSTED_ADMIN_PAYIN=0 during authentication verification. Keep payout disabled. Set HOSTED_ADMIN_EMAIL to the exact provisioned email. For Google, use existing APP_BASE_URL (canonical frontend HTTPS origin, no trailing slash). GOOGLE_REDIRECT_URL must be exactly APP_BASE_URL + /api/auth/google/callback. GOOGLE_CLIENT_ID must end in .apps.googleusercontent.com, GOOGLE_CLIENT_SECRET must match that web OAuth client. Register the exact callback in Google Cloud Console before setting ENABLE_HOSTED_GOOGLE_AUTH=1. Inspect startup diagnostics; invalid Google settings leave OAuth disabled without preventing API startup. Verify /api/auth/google/status via the frontend domain. Existing password-based accounts do not automatically merge with Google identities. Test using an approved sandbox account. Do not enable live funds. Hosted admin pay-in additionally requires per-admin permission and is not granted by password reset.

## Acceptance

Check direct navigation and reload on /, /login, /register, /verify, /verify-email, /onboarding, /dashboard, /recover and /admin. Check login/register toggles and back button, old auth links, email verification, recovery token fragments, Bytid return, Google callback, dashboard sign-out and admin sign-in. Verify admin wrong credentials and ordinary customer credentials remain rejected. Full Go and frontend builds, real Vercel routing, hosted database reset and OAuth are required before declaring acceptance. Authoring checks: Go formatted, TS/TSX syntax and route/config logic checked; Go 1.27.5 unavailable in authoring environment.
