# Phase 16.15A.4–A.9 — Combined release acceptance

This bundle changes test/reporting files only. It does not replace the application, lockfile, deployed settings or database. No real funds, identity documents or live credentials. Do not enable external payouts merely to obtain a passing test.

## Run in one session

1. From the repository root run `bash scripts/combined-acceptance.sh`. This repeats the eleven automated checks and hosted smoke checks. The Go reporting now uses verbose test outcomes and rejects an empty pass count; skips must still be reviewed. The local database mode is optional and requires a dedicated migrated local `paysplit_test` database (never Neon or paysplit_dev): export `TEST_DATABASE_URL` privately, then run `bash scripts/combined-acceptance.sh --local-db`. The existing runner validates local host/database and isolates provider credentials. Integration fixtures may write to the dedicated test database. Do not point tests at a forwarded production database.
2. Run `acceptance/LEDGER_READ_ONLY.sql` in Neon privately; expect zero unbalanced posted journals, duplicate funding and duplicate charge counts; the known receipt should be processed, linked and gross 200000 / fee 2800 / net 197200. An API reconciliation record is not an authenticated webhook. Aggregate counts alone do not establish every ledger invariant.
3. Complete the manual checks below and the full FR checklist. Record PASS/FAIL/PARTIAL/BLOCKED/NOT RUN and evidence in the sign-off worksheet; use original criteria in `PRD_V1_2_CRITERIA.md`. No mandatory item is waived by this package.

## A.4 Identity / onboarding

Use approved sandbox test accounts: new registration, duplicate and invalid inputs, email delivery/expiry/replay/resend, login/logout, Google sign-in, password recovery/change, profile country/phone, supported KYC/liveness, identity mismatch, eligible account provisioning. Test restricted API access with unverified customer and cross-account access with two authorized test accounts. Never share tokens or identity data. Previously demonstrated outcomes can be referenced with commit/date and regression relevance; new outcomes must be recorded separately.

## A.5 Financial and architecture acceptance

Runtime: Vercel React/Vite + separate admin UI -> HTTPS/API proxy -> Render Go hosted-customer -> Neon PostgreSQL. Local Go API is a separate development runtime. Bytid test KYC, Flutterwave sandbox, Paystack lookup, transactional email and Google OAuth are separate provider boundaries. Confirm deployed commit and flags privately. Receipt flow: authenticated webhook OR bounded independent API recovery of recorded admin charge -> provider ownership/amount verification -> ledger receipt -> active rule snapshots -> allocation and history. No new charge during reconciliation. Confirm exactly one receipt/funding per original charge. Confirm direct webhook separately; failed delivery is still outstanding.

Wallet test: use eligible account, record starting salary and wallet balances, pause all other active rules; create 20% priority 1, fixed NGN 25,000 priority 2, 10% priority 3. Submit one new distinct NGN 100,000 sandbox receipt using approved admin permission. Expect NGN 20,000 + 25,000 + 10,000 = 55,000 if net funds suffice; salary delta = actual net minus 55,000. Compare gross, fee, net, wallet deltas, history, receipt and statement totals. Prior NGN 200,000 receipt must not be allocated again. Stop if pending/uncertain; reconcile rather than resend.

Insufficient funds: separate dedicated local integration fixture or approved distinct sandbox receipt; priority 1 fixed 30,000, priority 2 20%, priority 3 fixed 60,000, priority 4 10%, gross 100,000 and net sufficient for first, second and fourth but not third. Expected 30k + 20k + 0 + 10k; skipped reason and remainder net minus 60k. Equal priority earlier-created first; check paused rules and rounding. Manual Run Now: use a distinct eligible untouched receipt; review/cancel then confirm, verify duplicate denial and separate history. Never force previously processed funds. Check failed beneficiary protection already demonstrated; successful sandbox payout and actual webhook are open until provider evidence. FR-11 is conditional; document provider support.

## A.6 Administrator

Separate sign-in/session and recovery; ordinary customer and anonymous API denial; user search, verification/eligibility, salary totals and records, wallet/beneficiary/rule details, execution details, run audit, pay-in permission and ineligible-user rejection, admin profile/password change and audit. Preserve an approved recovery path. No real funds.

## A.7 Security

Review npm and Go scans; review skipped tests, ownership, eligibility and admin permissions at server boundary, session expiry/revocation, rate limits, HTTPS, masking, secrets in tracked files/history/build output, sensitive logs and retention. Rotate exposed credentials through provider controls; never put secret values in evidence. Review install-script warnings and reproducible npm ci with existing CUDA skip and Node 24 settings. Dependency scans are not a penetration test.

## A.8 Mobile and performance

Test actual deployed browser on desktop and phone (Safari/Chrome as available), 360/390/768/1440 CSS pixel widths. Check navigation, no horizontal overflow, form labels, keyboard focus, status/empty/loading/error states, compact transaction lists, receipt/statement downloads. Test Kokoro preview and personalized greeting, exact notification speech, toggle/stop, background/return, five repeated plays and device voice fallback. Inspect network for WASM/model errors; build warning is not proof of runtime failure. Record cold/warm page and API timings, browser/device/network, console errors, and agreed acceptance thresholds; do not invent PRD numeric thresholds. Note provider cold starts separately.

## A.9 Sign-off

Complete all 33 rows and nonfunctional gates, review PRD sections 10–15 including success metrics owners/windows/thresholds and regional/provider scope. 32 must-have requirements plus conditional FR-11. Mark partial or blocked where evidence is incomplete; mandatory exceptions require reviewer approval. No production launch authorization from this sandbox review. Next planned phase: 16.15B professional README and technical documentation; 16.15C submission follows. Documentation may proceed with transparent open issues, but do not claim full acceptance prematurely.
