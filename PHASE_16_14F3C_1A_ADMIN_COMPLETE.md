# Phase 16.14F3C.1A — Hosted administrator workspace

Incremental update for the existing PaySplit hosted assessment deployment. Keep the customer application, Google OAuth, voice system, eight-character password policy and canonical `/admin` route. This is an integration candidate, not a certification of PRD completion.

## Installation (one patch)

Back up your working tree and review `git status` before extracting the archive at the PaySplit repository root. No new dependency or migration is introduced; existing migrations through 00031, including 00027/00028 administrator profile and recovery tables, must already be applied to the assessment database.

```bash
cd ~/PaySplit
unzip -o ~/Downloads/paysplit_phase_16_14f3c1a_admin_complete.zip -d "$PWD"
(cd backend && go test -count=1 ./... && go build -o /tmp/paysplit-hosted-check ./cmd/hosted-customer && go build -o /tmp/paysplit-admin-check ./cmd/admin-create)
(cd frontend && node --check public/admin/assets/hosted.js && npm run build -- --config vite.paysplit.config.ts --mode hosted)
git add --pathspec-from-file=PAYSPLIT_ADMIN_COMPLETE_PATCH_FILES.txt
git diff --cached --stat
git commit -m "Complete hosted administrator workspace and PRD acceptance coverage"
git push origin main
```

Stop if any test/build fails. Run database integration tests only against a dedicated test database; a passing test suite may contain skipped database integration cases. Deploy the same commit to Render and Vercel; confirm Render is ready before testing the new frontend. Sign in again at your production `/admin` URL.

## Render and permissions

Keep the existing `APP_BASE_URL`, hosted database, Google, Bytid, Flutterwave and Brevo settings. Keep `ENABLE_HOSTED_ADMIN=1` and `HOSTED_ADMIN_EMAIL` set to the existing authorized lowercase email. To enable administrator email recovery, set `ENABLE_HOSTED_ADMIN_RECOVERY=1` using the existing configured Brevo HTTPS sender. Save and deploy. Recovery links expire after 15 minutes, are single-use, bind to the current credential and revoke prior administrator sessions and outstanding links after reset. The request response does not prove delivery. Verify actual inbox delivery, expiration and replay rejection. Disable email link rewriting/tracking for these security messages if your provider rewrites recovery links.

Keep `ENABLE_HOSTED_ADMIN_PAYIN=0` during initial read-only acceptance. A role of `observer` is intentional: account permission is an independent boolean. Check Overview / System Health for the current capability. If you explicitly want to permit test pay-ins for your existing administrator, run this trusted local operator command against the direct TLS `paysplit_assessment` database, not a pooled or live database:

```bash
cd ~/PaySplit/backend
(
  export APP_ENV=hosted_customer
  read -rp 'Hosted administrator email: ' HOSTED_ADMIN_EMAIL
  export HOSTED_ADMIN_EMAIL
  read -rsp 'Direct hosted assessment database URL: ' HOSTED_CUSTOMER_DATABASE_URL; echo
  export HOSTED_CUSTOMER_DATABASE_URL
  read -rsp 'Current administrator password: ' ADMIN_PASSWORD; echo
  printf '%s\n' "$ADMIN_PASSWORD" | go run ./cmd/admin-create \
    -confirm-hosted -set-hosted-payin-permission=enable \
    -email "$HOSTED_ADMIN_EMAIL"
)
```

This verifies your current password, changes only the account's sandbox pay-in permission, records the change and revokes admin sessions. Use `disable` in place of `enable` to revoke. It does not create an account or reset a password. Never paste database URLs or passwords into chat, git or logs. Then set `ENABLE_HOSTED_ADMIN_PAYIN=1` in Render only if the existing hosted financial configuration and Flutterwave incoming receipt processing are already enabled and approved. Do not enable payouts or real money for this update. Sign in again after the permission change.

## PRD acceptance checklist

- FR-29: confirm admin login, sign-out, expired/revoked sessions, customer token rejection and cross-origin rejection. Request a recovery link, use it once, reject replay/expired link and verify old sessions are revoked. Confirm security actions appear in audit logs.
- FR-30: compare platform counts with database records; inspect verified/unverified customers, salary account, masked phone and eligibility. Search and page records.
- FR-31: search salary receipts by customer/reference/status/date (WAT), inspect provider reference and confirmed fee/net; inspect wallet posted balances, beneficiaries, rule configuration and historical allocation snapshots, including failed/skipped/pending outcomes.
- FR-32: use only an eligible verified customer with provisioned Flutterwave test account and supported mock binding. Inspect reasons for ineligibility. Review a sandbox amount (maximum NGN 500,000 per receipt), confirm explicitly once, observe actual provider run and verified incoming event. Inspect receipt, allocation statuses, remainder and audit. An awaiting/uncertain run is not success. Reconcile before retrying; retry only the identical request if response is uncertain. No simulated credit is invented by the UI. If provider credentials or simulator cannot exercise this path, record the blocker rather than marking FR-32 passed.
- FR-33: edit administrator first/last name and optional international phone with current password and confirmation. Change password (minimum 8 characters, maximum 72 UTF-8 bytes), confirm old password and sessions no longer work, and review audit records.

## Design and limits

Navigation is customer-scoped for wallets, beneficiaries, rules and executions rather than a global unbounded table. The dashboard reads actual records; empty periods show zero only when the aggregate query succeeds. Gross confirmed salary is separate from net settled amount. System Health shows configuration and a successful database query, not continuous independent provider probes. The hosted administrator remains an observer except for explicitly granted sandbox pay-ins. Public administrator registration, real-money transfers, manual KYC approval, unrestricted balance editing and new payout functionality are not added. The current session token is held in memory only; sign in again after a full refresh. Admin CSS and JS remain external to respect the existing CSP.

Full Go build, database acceptance, Vite production build, provider test pay-in and actual email delivery must be verified on the user's deployment. The authoring environment has Go 1.23.2 while this project requires Go 1.27.5. See the PRD tracker for conservative status.
