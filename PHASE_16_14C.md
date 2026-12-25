# Phase 16.14C — Render infrastructure check

This increment verifies Go hosting and the migrated Neon schema. It is deliberately NOT a public deployment of the PaySplit application. It adds only `backend/cmd/hosted-check` and leaves `cmd/api`, local settings and migration files unchanged. There are no customer, admin, webhook or payment routes. It performs a read-only schema check; no local data or cloud financial records are imported or changed.

## Local test

From `~/PaySplit/backend`:

```
go test -count=1 -race ./cmd/hosted-check
go build -o /tmp/paysplit-hosted-check ./cmd/hosted-check
```

The full build needs the project's Go toolchain and pgx dependency versions. The four standard-library policy tests were executed under Go 1.23.2 in the packaging environment; the pgx-backed entry point was not built or connected to Neon there.

## Git and Render

Review `git status --short`, `git ls-files`, and existing staged changes before pushing. Never stage `.env`, database backups, secret files, private keys, or identity documents. Commit the new files plus the already-reviewed module manifests if needed. Do not automatically stage the entire checkout. Ensure the repository contains `backend/go.mod`, `backend/go.sum`, and `backend/cmd/hosted-check/*.go` on the branch selected for Render.

Create a Render Web Service from that GitHub repository. Select Go runtime, Root Directory `backend`, Build Command `go build -trimpath -o hosted-check ./cmd/hosted-check`, Start Command `./hosted-check`, health check path `/ready`. Free instance is adequate for this connectivity check (it can sleep); it is not suitable as a reliable financial worker. Set `APP_ENV=hosted_check`, and `HOSTED_CHECK_DATABASE_URL` to a direct URI for the dedicated Neon `paysplit_assessment` database, privately in Render's environment settings. No other API keys or SMTP credentials are required for this check. Prefer a separate least-privilege role with CONNECT, USAGE on public, and SELECT on public.goose_db_version only; do not use a privileged role in a public service if a dedicated role is available. The service requires validated Neon host and certificate/hostname verification regardless of the URI's sslmode; it uses system roots. Do not add this URI to Git. Do not replace your local DATABASE_URL. Do not set APP_ENV=local/development to bypass existing checks.

After deploy, visit `/health` and `/ready`. Readiness should report `schemaVersion:31` and `mode:infrastructure_only`. `/admin/` and `/api/auth/login` must return 404. Do not point Flutterwave webhooks or Vercel customer API calls at this service. No actual payment functionality is exposed.

## Next combined application deployment changes

The customer frontend archive remains required. Export using the existing `deployment/phase16_14a.py --export-frontend` utility and inspect it for secrets before upload. Full application launch requires explicit hosted DB policy, cookie and origin policy, HTTPS URLs, remote administrator authorization, hosted provider event handling, payout IP allowlisting and durable background workers. Render free SMTP restrictions mean Brevo HTTPS API or paid service is required. Provider manual Run Now and wallet-to-salary remain tracked acceptance gaps. A successful infrastructure check is not full financial or application acceptance.
