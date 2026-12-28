# PaySplit — Technical documentation (16.15B)

**Scope:** current assessment architecture reconstructed from the uploaded repository and subsequent phase patches. Verify against the actual committed repository before submission. No new application behavior is introduced by these final-stage documents.

## Runtime boundaries

- Vercel serves the multi-entry React/Vite application and the separate hosted administrator HTML/CSS/JS interface; `frontend/vercel.json` controls clean routes, API proxy and security headers. Customer dashboard subviews retain hash routing.
- Render runs `cmd/hosted-customer`; `cmd/api` is for local development. Hosted gateway gates routes and mutating requests by capability, origin and content type. Each service also enforces its own authorization.
- Neon is the dedicated assessment PostgreSQL database (`paysplit_assessment`); local development and integration databases are `paysplit_dev` and `paysplit_test`. Existing migrations through 00031 were the last documented hosted schema; confirm readiness, do not blindly apply new migrations or force versions.
- Provider boundaries: Bytid test identity/liveness, Flutterwave sandbox virtual accounts/incoming events and gated payouts, Paystack lookup integration, Brevo transactional email, Google OAuth/OIDC. Provider availability and fee/settlement behavior must be verified separately.
- Kokoro natural clips and personalized greeting generation are optional; browser audio permissions and device voice support vary. Audio does not authorize or execute payments.

## Financial flow

```mermaid
sequenceDiagram
 participant A as Authorized admin / provider
 participant P as Flutterwave sandbox
 participant S as Go salary service
 participant D as PostgreSQL ledger
 participant U as Customer dashboard
 A->>P: Approved sandbox pay-in
 alt Webhook delivered
 P->>S: Incoming provider event
 else Webhook missing
 S->>P: Recover recorded charge via verification API
 end
 S->>P: Verify receipt and settlement evidence
 S->>D: Record confirmed receipt once
 S->>D: Claim eligible funding and evaluate active rules
 S->>D: Post balanced journals and allocation snapshots
 U->>S: Read balances, histories and notifications
 S-->>U: Authoritative status and amounts
```

Rule order is ascending priority, with earlier creation as tie-breaker. Percentage requests use original confirmed salary; insufficient full fixed allocations are skipped, not partially fulfilled. Use integer kobo and distinguish gross, provider fees, net available, allocated, pending and remaining amounts. Uncertain payouts are reconciled before retries; no duplicate funding. Manual Run Now must review eligible unallocated receipts, reject stale reviews and record a distinct execution. Never present an unconfirmed event as a successful deposit. Provider support for wallet-to-salary movements is conditional; do not expose unsupported actions.

## Configuration reference (names only)

Do not copy secrets into README, logs, screenshots, Git or submissions. Retain existing values from the working deployment. Flags are not a substitute for permissions or approved provider access.

| Area | Configuration |
|---|---|
| Hosted runtime | `APP_ENV=hosted_customer`, `APP_BASE_URL`, `HOSTED_CUSTOMER_DATABASE_URL`, `PORT` (Render) |
| Registration | `ASSESSMENT_OPEN_REGISTRATION`, `ASSESSMENT_ALLOWED_EMAILS` |
| Google | `ENABLE_HOSTED_GOOGLE_AUTH`, `GOOGLE_CLIENT_ID`, `GOOGLE_CLIENT_SECRET`, `GOOGLE_REDIRECT_URL` |
| Admin | `ENABLE_HOSTED_ADMIN`, `HOSTED_ADMIN_EMAIL`, `ENABLE_HOSTED_ADMIN_RECOVERY`, `ENABLE_HOSTED_ADMIN_PAYIN` |
| Identity | `ENABLE_HOSTED_BYTID_KYC`, `BYTID_ENV`, `BYTID_BASE_URL`, `BYTID_API_KEY`, `KYC_LINK_ENCRYPTION_KEY` |
| Financial | `ENABLE_HOSTED_FINANCIAL_CONFIG`, `ENABLE_HOSTED_MANUAL_SPLIT`, `ENABLE_HOSTED_FLUTTERWAVE_INCOMING`, `ENABLE_HOSTED_FLUTTERWAVE_PAYOUTS` |
| Providers | `FLUTTERWAVE_SECRET_KEY`, `FLUTTERWAVE_WEBHOOK_SECRET`, `FLUTTERWAVE_FEE_POLICY`, `FLUTTERWAVE_PAYOUT_FEE_CAP_KOBO`, `PAYSTACK_SECRET_KEY` |
| Encryption | `SALARY_ACCOUNT_ENCRYPTION_KEY`, `BENEFICIARY_ENCRYPTION_KEY` |
| Email | `BREVO_API_KEY`, `BREVO_SENDER_EMAIL`, `BREVO_SENDER_NAME`, `ENABLE_HOSTED_TRANSACTIONAL_EMAIL`, `HOSTED_TRANSACTIONAL_EMAIL_RECIPIENTS`, `HOSTED_TRANSACTIONAL_EMAIL_SINCE` |
| Local only | `DATABASE_URL`, `TEST_DATABASE_URL`, `ENABLE_GOOGLE_AUTH`, `COOKIE_SECURE`, `COOKIE_DOMAIN`, local provider and SMTP settings already configured in `cmd/api` |

Google Cloud: Web application OAuth client; exact HTTPS production origin and callback, testing audience/branding as approved. Never share the client secret. For hosted administrator permissions, follow `PHASE_16_14F3C_1A_ADMIN_COMPLETE.md`. Permission assignment updates the database, not Git. Admin pay-ins require both global enablement and individual permission, eligible customer and approved test provider.

## Security and operational controls

- Use separate customer and administrator sessions, server-side eligibility and ownership checks, password hashing, rate limits, expiring recovery tokens and session revocation. Eight-character minimum is the current product policy; use a stronger unique administrator password. Confirm negative authorization tests rather than relying on visible disabled buttons.
- Identity and banking data: avoid real documents in assessment, mask sensitive identifiers, restrict access, confirm applicable retention rules. Never export raw customer records into evidence.
- Use provider-confirmed events, exact kobo arithmetic, balanced posted journals, unique funding references and reconciliation. Investigate uncertain events before retrying.
- Review dependency findings (`npm audit`, `govulncheck`); do not run forced auto-upgrades without regression testing. Review tracked files for secrets and rotate any exposed credentials.
- Render and Vercel must deploy the same accepted commit. Confirm `/health`, `/ready` and production routes. Review logs privately for configuration warnings and redact before sharing.

## Data and endpoint orientation

Domain services live under `backend/internal`: auth, users, kyc, salaryaccounts, salarypayments, wallets, beneficiaries, splitrules, ledger, transactions, notifications, emailprefs, txmail, admin. Provider adapters live under `backend/integrations`. Inspect actual router registrations for a complete API inventory; no undocumented API contract is promised here.

| Endpoint | Purpose |
|---|---|
| `/health`, `/ready` | Process and database readiness |
| `/api/auth/google/status` | Hosted Google availability |
| `/api/auth/google/start`, `/api/auth/google/callback` | OAuth flow |
| `/api/admin/workspace/profile` | Authorized admin profile |
| `/api/admin/workspace/capabilities` | Admin capability state |
| `/api/admin/analytics` | Admin analytics |
| `/api/admin/security/recovery/request`, `/api/admin/security/recovery/reset` | Admin recovery |
| `/api/admin/security/password` | Admin password change |

## Release limitations and open decisions

- Sandbox is not proof of real-money settlement, commercial launch, international KYC, approved operating model or regulatory compliance.
- External payouts remain disabled unless the configured provider capability is explicitly verified. FR-11 is provider-dependent. FR-18/19/27/28/32 require real configured sandbox confirmation, not manufactured ledger entries.
- Verify international requirements against the PRD, fee policy, payout limits, salary identification, statement fields, email event coverage and metrics thresholds. Document board-approved exceptions explicitly.
- The final acceptance runner cannot certify authenticated flows, email delivery, mobile audio, provider results or every non-functional requirement. Those need evidence in the acceptance matrix.

## Build reproducibility

Use Node 24.x on Vercel and locally; `ONNXRUNTIME_NODE_INSTALL_CUDA=skip` avoids downloading unnecessary native GPU binaries for browser inference. The reported dependency overrides pin sharp 0.35.6 and tar 8.2.3; retain the committed lockfile. Both npm and Go scans reported no known vulnerabilities on December 28, 2026. Runtime Kokoro playback and the WASM asset warning still require browser verification.
