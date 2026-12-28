# PaySplit

**Your salary. Your plan.**

Full-stack practical assessment · Talent Nation Build · December 2026

[Live application](https://pay-split-pied.vercel.app/) · [Technical architecture](docs/TECHNICAL.md) · [Tool-choice write-up](docs/TOOL_CHOICES.md) · [Demo guide](docs/ASSESSMENT_SUBMISSION.md) · [Acceptance evidence](docs/PRD_ACCEPTANCE.md)

PaySplit is a salary allocation and financial organization application built for the PaySplit v1.2 practical assessment. It helps salaried users configure fixed-amount and percentage-based rules that distribute confirmed salary receipts into goal-oriented wallets and external beneficiaries, while retaining any unallocated salary in their dedicated collection account.

> **Assessment environment:** Nigeria-focused sandbox. No real funds or identity documents should be submitted. Provider-dependent features are gated; this project is not a licensed or production-certified financial service. See the acceptance matrix for remaining evidence and limitations.

## Explore the application

| Surface | URL |
|---|---|
| Homepage | https://pay-split-pied.vercel.app/ |
| Register | https://pay-split-pied.vercel.app/register |
| Sign in | https://pay-split-pied.vercel.app/login |
| Customer dashboard | https://pay-split-pied.vercel.app/dashboard |
| Administrator portal (authorized reviewers only) | https://pay-split-pied.vercel.app/admin |
| Backend health | https://paysplit-api-veq0.onrender.com/health |
| Database readiness | https://paysplit-api-veq0.onrender.com/ready |

Render's free instance may take time to wake after inactivity. These URLs reflect the existing deployment configuration, not a claim of current uptime.

## Product capabilities

- Email registration and verification, Google OAuth, resumable profile setup and provider-hosted identity verification.
- Dedicated sandbox salary accounts, expected payday, wallet targets and beneficiary management.
- Rule creation, review, activation and lifecycle; priority-based automatic splitting and eligible manual Run Now.
- Ledger-derived dashboard, split and transaction history, receipts and statement tools.
- Email and in-app notifications, optional Kokoro natural voice and device speech, personalized greetings, privacy preferences.
- Separate administrator workspace for user and verification review, salary accounts and transactions, wallet/beneficiary/rule inspection, execution history, authorized test pay-ins, audit and settings.

The [requirements traceability report](docs/PRD_ACCEPTANCE.md) presents the validation evidence and sandbox scope.

## Architecture

```mermaid
flowchart LR
 U[Customer browser] --> V[Vercel React / TypeScript]
 A[Administrator browser] --> V
 V -->|Same-origin API proxy| G[Render Go / chi API]
 G --> D[(Neon PostgreSQL)]
 G --> K[Bytid test KYC]
 G --> F[Flutterwave sandbox]
 G --> P[Paystack integration]
 G --> B[Brevo transactional email]
 U --> O[Google OAuth]
 O --> V
 F -->|Webhook delivery| G
 G -->|Independent verification and recovery| F
```

Go 1.27.5, chi, pgx, PostgreSQL, goose, React, TypeScript, Vite, Kokoro, Vercel, Render and Neon. Monetary values are represented in integer kobo. Customer and administrator access are separated. Financial execution is gated by eligibility, available funds, provider permissions and idempotency.

## Repository layout

```text
backend/            Go API, provider integrations, internal domain services
  cmd/api/           Local development entry point
  cmd/hosted-customer/  Hosted assessment API
  cmd/admin-create/  Trusted operator administration utility
  database/migrations/  goose migrations
  checks/           Operator reconciliation queries
frontend/           React/TypeScript application and Vite configuration
  public/admin/      Hosted administrator UI
  src/dashboard/    Customer dashboard and announcer
  tests/            Frontend regression checks
acceptance/         Requirements traceability and verification procedures
scripts/            Final acceptance and hosted smoke checks
docs/               PRD acceptance, technical and submission documentation
```

## Local development

Prerequisites: Go matching `backend/go.mod`, Node.js 24.x and npm, PostgreSQL, goose, Git. Keep all provider credentials outside Git. Use local `paysplit_dev` and separate `paysplit_test` databases. Never use the hosted assessment or live database for destructive development or integration tests.

1. Clone `https://github.com/janaiegeonu/PaySplit` and open its root.
2. Configure the backend's existing local environment (see technical documentation). Set `APP_ENV=development`, a local `DATABASE_URL`, `APP_BASE_URL=http://localhost:5173`, and sandbox provider configuration as appropriate. Existing local configuration remains authoritative; no secrets are shipped here.
3. Verify that `DATABASE_URL` points to `paysplit_dev` before migrating. From `backend/`, run `goose -dir database/migrations postgres "$DATABASE_URL" up` and `go run ./cmd/api`.
4. In another terminal, from `frontend/`, run `ONNXRUNTIME_NODE_INSTALL_CUDA=skip npm ci` and `npm run dev -- --config vite.paysplit.config.ts`. Visit `http://localhost:5173/landing.html`. Local HTML entry points remain supported; hosted routes are clean URLs.
5. Run `bash scripts/combined-acceptance.sh` from the repository root. Review individual results and skips; use only an isolated, disposable local database for integration tests.

## Hosted deployment

Vercel root: `frontend`; Node 24.x; build environment `ONNXRUNTIME_NODE_INSTALL_CUDA=skip`; install: `npm ci`; build: `npm run build -- --config vite.paysplit.config.ts --mode hosted`; output: `dist`. The Vercel configuration rewrites clean routes and proxies `/api/*` to Render. Render builds and runs `backend/cmd/hosted-customer` with the dedicated TLS assessment database. Keep existing working build/start settings and credentials; do not deploy the local entry point as the hosted service.

Set Google OAuth callback to `https://pay-split-pied.vercel.app/api/auth/google/callback`. Keep external payouts disabled unless supported, explicitly authorized and accepted in the approved sandbox. Do not use live provider credentials.

## Quality & validation

| Check | Recorded result |
|---|---|
| Go and frontend builds | Passed |
| Routing and voice regression checks | Passed |
| npm audit and govulncheck | No known vulnerabilities reported on 28 December 2026 |
| Hosted smoke tests | 12 successful HTTP checks; two protected administrator endpoints denied anonymous access |
| Flutterwave client tests | Eight passed |
| Full backend test command | Exit 0 reported by the developer |

A sandbox salary receipt of NGN 200,000 was recovered through independent provider verification and credited at NGN 197,200 after fees. A disabled beneficiary allocation preserved the full net balance. This demonstrates receipt recovery, fee accounting and safe failure handling.

See [validation evidence](docs/PRD_ACCEPTANCE.md) for the detailed coverage, including unrecorded test counts and remaining end-to-end checks. The hosted sandbox has external payouts disabled and direct webhook delivery is unresolved. No real funds are moved.

## Project author

Janai Egeonu — Full-stack software developer.

No administrator credentials, connection strings, provider secrets or test customer identity documents belong in this repository.
