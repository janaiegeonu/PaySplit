> Administrator instructions in this historical document are superseded by `PHASE_16_14F3C_1A_ADMIN_COMPLETE.md`: canonical `/admin`, minimum 8-character password policy, hosted recovery and explicit pay-in permission.

# PaySplit — 16.14F3B.2B + 16.14F3C.1 + 16.14F3C.2

Candidate incremental update based on PaySplit-current-source.zip. No new migration or dependency is intended. Do not enable real-money operation. Existing migration history, provider permissions and sandbox controls remain required.

## Install and validate before deployment

From repository root, back up or commit current changes, inspect archive paths with `unzip -l`, then extract at root. Review `git diff` and new files. Do not overwrite newer changes blindly. Stop if a build/test fails. Do not force migrations or clear financial history.

Backend (using your existing Go toolchain and test configuration):

    cd backend
    go test -count=1 ./...
    go build ./cmd/api
    go build ./cmd/hosted-customer
    go build ./cmd/admin-create

Frontend:

    cd ../frontend
    npm ci
    npm run build -- --config vite.paysplit.config.ts

Check the existing Vercel build command as well. Use a dedicated assessment database, never real funds. Existing hosted database must already have all previously required migrations.

## Render configuration — staged, off by default

Keep existing working settings unchanged. Use the existing HTTPS frontend APP_BASE_URL and dedicated Neon paysplit_assessment database. Add flags individually after local checks:

- ENABLE_HOSTED_MANUAL_SPLIT=1 (requires existing hosted KYC, financial config and Flutterwave incoming execution enabled).
- ENABLE_HOSTED_ADMIN=1 and HOSTED_ADMIN_EMAIL=<exact lowercase operator email>.
- ENABLE_HOSTED_ADMIN_PAYIN=1 only after admin sign-in/read-only acceptance, existing hosted incoming enabled, and explicit account pay-in permission. Otherwise omit or set 0.
- ENABLE_HOSTED_GOOGLE_AUTH=1 only after configuring GOOGLE_CLIENT_ID, GOOGLE_CLIENT_SECRET, and GOOGLE_REDIRECT_URL (exact APP_BASE_URL + /api/auth/google/callback). Add the same HTTPS callback in Google Cloud's web OAuth client. Add authorized test users if using testing consent mode. Keep secrets in Render, never frontend or git.

Deploy backend and frontend through existing Render/Vercel pipeline. Check health/readiness before toggling any feature. Disable the relevant flag if unexpected behavior occurs; do not discard pending provider records.

## Manual Run Now

Only new, verified sandbox receipts arriving without active rules while manual mode is enabled may be deferred for a later manual run. Prior executed or claimed receipts are not reopened; one untouched receipt per review. With active rules at arrival, automatic execution remains. Review uses gross salary as percentage base, actual settled net for funding, applicable fee reservations and the same server-side plan on confirmation. An identical committed review returns the recorded execution. No unresolved/mixed-provider funds accepted. External payouts remain subject to independently configured provider permissions and reconciliation. Verify a no-rule receipt, then activate a wallet rule, review, confirm, inspect ledger/history/receipt, repeat identical confirmation, and verify no duplicate. Verify a changed review and cross-user attempt fail. Verify automatic execution on a new receipt with active rules. Confirm insufficient funds and pending/failed allocation status. Existing receipts are not retroactively made available.

## Hosted administrator

The new page is APP_BASE_URL/admin/index.html. Create an operator account using the existing operator CLI against the dedicated hosted assessment database, not your local database. In a trusted local terminal, privately export the existing HOSTED_CUSTOMER_DATABASE_URL and set APP_ENV=hosted_customer and HOSTED_ADMIN_EMAIL to the same lowercase email configured in Render. Do not print credentials. For a new read-only operator:

    cd backend
    read -rsp 'Administrator password (16-72 bytes): ' PS_ADMIN_PASSWORD; echo
    printf '%s\n' "$PS_ADMIN_PASSWORD" | go run ./cmd/admin-create -confirm-hosted -email "$HOSTED_ADMIN_EMAIL" -first-name Admin -last-name Operator
    unset PS_ADMIN_PASSWORD

For a new operator authorized to initiate sandbox pay-ins, include `-allow-hosted-payins` at creation (and later enable the Render pay-in flag). Do not recreate an existing account or directly update its credentials/permissions. Duplicate accounts are rejected; no existing-account privilege elevation is provided. Hosted recovery/settings/MFA are not included. Admin session is separate from customer sessions; no Google admin login. Verify ordinary customers and other administrators cannot access protected hosted admin routes; verify failed login throttling, logout, user records, wallets, beneficiaries, rules, transactions, salary records, allocations and audits. Test pay-in preview/confirm only with eligible test user and permitted operator; check provider evidence before considering any funds posted. Never retry a new request on an uncertain result.

## Google OAuth

Test successful new signup, returning Google account, expired/mismatched state, cancellation and existing password-account email collision (no automatic linking). Verify ordinary password login still works and Google login cannot bypass KYC. New Google users enter the existing dashboard/onboarding reminder flow. The same configured registration email policy applies. Do not publish Google secrets in Vite environment variables.

## Verification status

The authoring environment ran standalone Go gateway tests including new route-scope cases, TypeScript manual-response helper tests, JavaScript syntax check, changed TSX syntax transpilation and Vercel JSON parsing. Full backend build/tests blocked by unavailable required Go 1.27.5 toolchain; frontend dependency build, actual PostgreSQL financial transaction testing, browser and live hosted provider/OAuth acceptance not performed. This is a candidate patch, not a verified deployment or final PRD sign-off. No live provider or hosting configuration was changed.
