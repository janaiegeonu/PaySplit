# PaySplit v1.2 — PRD release acceptance tracker

Source: project PRD v1.2, §8.1–8.9 (FR-01–33), §10–11, §14–15. This tracker is deliberately conservative. “Implemented / verify” means prior source or current implementation supports the stated subset, not that every acceptance criterion passed. “Partial” and “Open” are release gaps. Sandbox proof is not live/provider proof. The user's prior local test reports are historical evidence; re-run integrated tests before release.

| PRD | Core feature | Status / existing evidence | Remaining acceptance work |
|---|---|---|---|
| FR-01 | Registration and email verification | Implemented / verify; auth tests and user-reported verified email flow | Re-test invalid/expired/resend, duplicate handling, delivery reliability and welcome email |
| FR-02 | Dashboard and resume onboarding | Implemented / verify | Verify all resumable and pre-KYC routes in full app |
| FR-03 | Country and phone | Partial; Nigeria profile flow | Supported countries, validation and configuration beyond Nigeria |
| FR-04 | Regional identity and liveness | Partial; hosted Bytid Nigeria sandbox approved in reported test | Required regional fields, supported jurisdictions, provider-required liveness and compliance; confirm hosted UX against PRD |
| FR-05 | Verification status | Partial; status and eligibility APIs | Robust uncertain provider creation recovery and status reconciliation |
| FR-06 | Financial eligibility | Implemented for local sandbox / verify | Negative tests for all financial endpoints, provider authorization and live eligibility not established |
| FR-07 | Dedicated salary collection account | Partial; local synthetic reference only | Provider-backed virtual account, actual copy/share and safe eligibility |
| FR-08 | Expected salary date | Implemented / verify | Month-end clamping, clear expected status, no date-triggered execution |
| FR-09 | Wallet CRUD and create-rule handoff | Phase 16.8 and 16.9A implementation / verify | End-to-end target edits, archive restrictions, direct rule flow |
| FR-10 | Wallet details and activity | Partial; posted ledger evidence, target/activity | Authoritative available/pending amounts; full transaction links and wallet transfer capability |
| FR-11 | Wallet to salary movement (Should have, provider-dependent) | Disabled | Approved provider support or approved alternative, validation, review, journal, idempotency; do not enable until safe |
| FR-12 | Beneficiary creation and management | Partial; Paystack single synthetic fixture lookup | Supported actual bank directory, account verification, metadata management and live provider permissions |
| FR-13 | Beneficiary details | Partial; masked details and activity | Complete related transaction navigation and payout evidence |
| FR-14 | Rule creation | Phase 16.9A implementation / verify | Live destination handoff, duplicate and invalid value tests |
| FR-15 | Allocation and priority | Phase 16.9A implementation / verify; integer estimate and previous synthetic planner | Go integration test priority ties, original-salary basis, no overspend |
| FR-16 | Review and activate | Phase 16.9A implementation / verify | Explicit confirmation, invalid/ineligible cases, review edit/cancel |
| FR-17 | Manage rule lifecycle | Phase 16.9A implementation / verify | Active/pause/resume/edit/delete, historical snapshots and stale timestamp test |
| FR-18 | Automatic and manual split | Partial; automatic local synthetic pay-in + Phase 16.9B single untouched receipt manual implementation (local tests pending) | **Must-have blocker: live integration acceptance; provider confirmation, retry/reconciliation, payout support and pay-cycle funding policy** |
| FR-19 | Insufficient funds and remainder | Local synthetic planner and new estimate / verify | End-to-end ledger cases including pending/failed external transfers; skip reason and rounding |
| FR-20 | Execution history and details | Phase 16.9A local synthetic history, separate detail fetch and linked CSV receipt / verify | Phase 16.9B adds manual history via funding link; confirm live response and provider/pending history |
| FR-21 | Dashboard | Partial; financial summaries and expected payday | Phase 16.9B adds manual review entry; verify live integration, provider-backed account, authoritative available amounts |
| FR-22 | Transaction history | Partial; Go filter API and limited customer table | Search/filter/pagination and all supported movement types in customer UI |
| FR-23 | Transaction details and receipts | Partial; Go CSV receipt/statement APIs; linked split transaction details in 16.9A | Full transaction detail workspace, CSV and **PDF** statements, reconciliation |
| FR-24 | Notification preferences | Partial; in-app settings and optional voice | Mandatory notices; transactional emails for welcome/verification, verification result, salary, successful disbursement receipts, failed transfers, monthly summary; dedup and delivery |
| FR-25 | Profile, salary account and settings | Partial; settings, expected payday, verification and simulator | Supported profile edits, sensitive change confirmation, account closure policy and record retention |
| FR-26 | Access controls and privacy | Partial; existing owner checks and frontend restrictions | End-to-end cross-account negatives, audit, secrets, session and deployment security review |
| FR-27 | Double-entry ledger | Partial; local receipt and wallet journal tests | All enabled financial movements, pending/reversed/refund handling, reconciliation, retention |
| FR-28 | Duplicate execution and failures | Partial; synthetic receipt idempotency | Manual/automatic race, external attempt idempotency, uncertain provider outcomes, retry records and reversal coverage |
| FR-29 | Admin authentication | Hosted sign-in user-confirmed; recovery and password management implemented in 16.14F3C.1A candidate | Verify email delivery, expiry/replay, revoked sessions, cross-account denial and audit |
| FR-30 | Admin user overview | Hosted overview user-confirmed; expanded analytics, search and eligibility/detail views in candidate | Compare hosted records, counts, salary totals and ineligible reasons |
| FR-31 | Admin financial and destination inspection | Candidate: receipt filters, customer destinations, rules, historical execution and allocation views | Verify hosted SQL, pagination, masking and recorded outcomes |
| FR-32 | Admin pay-in and review | Candidate: existing Flutterwave sandbox flow exposed with eligibility checks, explicit permission and run history | End-to-end provider event, confirmation, ledger/split reconciliation and duplicate prevention; no live money |
| FR-33 | Admin profile and settings | Candidate: hosted profile and password management, confirmation and audit | Verify actual hosted edits, password change, session revocation and audit |

## Release gates beyond the FR table

- UX: consistent mobile and desktop page routes, accessibility, navigation and actionable status/error states; real browser testing across devices and reduced motion.
- Security/privacy: no client-side secrets, masked sensitive identifiers, owner and admin authorization, provider credential management, audit and reconciliation; review account closure/record retention and compliance.
- Financial reliability: confirmed payment evidence, exact integer arithmetic, double-entry reconciliation, idempotency across automatic/manual/provider events, pending and failure/reversal correctness; exercise real configured provider sandbox, not merely local synthetic records.
- Performance and regional adaptability: supported jurisdictions, device/browser testing, bounded requests, clear loading states and measured performance.
- Success metrics: defined instrumentation, reporting windows, accountable owners, reliability thresholds; verify actual launch metrics (PRD §15).
- Full Definition of Done: every Must-have criterion passing applicable functional/integration/end-to-end tests; document any board-approved conditional scope. No enhancement (voice, themes, illustration, animation) counts in place of a core requirement.

## Core-first sequence from this point

16.9A: rule lifecycle / history — apply and validate this patch. 16.9B: secure manual Run Now and automatic/provider funding integration. 16.10: transactions, filters, receipts, CSV/PDF statements. 16.11: transactional email and account settings. 16.12: admin workflow and provider-event pay-in. 16.13: cross-feature/provider/security/metrics tests and final PRD reconciliation. These are required implementation gates, not claims of completion. Provider selection/availability and board-approved conditional scope must be resolved rather than inventing success.
