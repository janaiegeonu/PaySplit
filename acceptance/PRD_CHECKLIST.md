# PaySplit v1.2 — Criterion-level verification checklist

**Source:** PaySplit PRD v1.2, §8.1–8.9 (FR-01–33), §10–11, §14–15. This is a traceability and test worksheet, not a replacement for the original PRD. The checklist covers the main acceptance cases; use the original PRD for every criterion at sign-off. FR-11 is Should-have, subject to provider support; the other 32 are Must-have.

## Evidence rules

Record commit, environment, test account alias, test date, expected/actual outcome and redacted evidence. Each row begins as **Pending** for the final release; historical observations are context, not fresh evidence. Set PASS only after all applicable original criteria pass on the accepted build. FAIL = tested and incorrect; BLOCKED = external prerequisite missing; NOT RUN = not executed; PARTIAL = some cases pass. A skipped automated test is not a pass. Any Must-have failure/blocker needs remediation or documented reviewer-approved scope, not silent relabeling. No real-money or real identity tests are authorized by this guide.

| FR | Requirement / test cases | Historical context or key risk | Final result / evidence |
|---|---|---|---|
| FR-01 | Register and verify email: required fields, email validation, 8-character boundary, mismatch, duplicate registration; delivery, valid/expired/replayed link, resend rate limit, pre-verification denial. | Email and Google flow previously reported working; verify actual delivery and negative cases. | Pending — evidence TBD |
| FR-02 | After verification, open dashboard or setup; resume without repeating steps; permitted configuration remains accessible; restricted actions explain eligibility. | Onboarding and dashboard previously exercised. | Pending — evidence TBD |
| FR-03 | Required country and phone, country-specific formatting, invalid input and persisted values. | Nigeria focus; confirm supported jurisdictions. | Pending — evidence TBD |
| FR-04 | Nigeria BVN or NIN only, provider-required code, invalid/expired code, liveness/camera, retry/pending, all required checks before approval; international configured fields and jurisdiction scope. | Bytid test KYC shown approved for a test customer; international scope and hosted field equivalence unresolved. | Pending — evidence TBD |
| FR-05 | Check provider status mapping (not started/in progress/pending/action required/approved/rejected/reverification where applicable), next action, masked data and eligibility change. | Provider authoritative outcome and uncertain creation recovery need acceptance. | Pending — evidence TBD |
| FR-06 | Unverified user may view/configure drafts; direct API requests cannot activate, execute, provision restricted accounts, transfer or move funds; verify eligibility, limits and available funds independently. | Negative access tests essential; no client-only gating. | Pending — evidence TBD |
| FR-07 | Eligible provider-backed test account provisioned, correct owner, name/number/bank displayed and copy/share; pending/failure states; confirmed receipt, ledger availability and duplicate webhook handling. | Hosted test account displayed provisioned in user screenshot; provider event acceptance pending. | Pending — evidence TBD |
| FR-08 | Set/edit payday 1–31, invalid values, February/month-end clamping, expected salary and split labels; date alone never triggers execution. | Previously implemented; verify time zone and boundary. | Pending — evidence TBD |
| FR-09 | Wallet required name/category, optional positive target/description, zero starting balance; Save and Save+rule; edit target; one rule per destination; refuse silent deletion with balance/pending activity; owner isolation. | Existing wallet feature; retest hosted CRUD and constraints. | Pending — evidence TBD |
| FR-10 | Wallet name/category, target progress, available/pending amounts, allocated and returned totals, linked rule, activity/full history, edit/remove target; reconcile with ledger; target is informational. | Check actual ledger and empty/unknown values. | Pending — evidence TBD |
| FR-11 | Conditional wallet-to-salary: review amount/source/destination/fees, available funds and provider authorization, duplicate protection, ledger and status; if unsupported, capability unavailable and clearly explained. | Should-have only; keep disabled unless approved provider support or approved alternative exists. | Pending — evidence TBD |
| FR-12 | Beneficiary form name/category/bank/account, provider lookup and confirmed name, optional narration; invalid/unsupported account rejected; Save+rule; one rule; edit/revalidate critical details, mask account, preserve history, no transfer on create. | Provider lookup limits and payout support need verification. | Pending — evidence TBD |
| FR-13 | Beneficiary detail category, masked number, bank/name, date/narration, linked rule and reconfigure, edit/remove, transfer history/detail/receipt; no internal wallet balance. | Inspect hosted data and unavailable states. | Pending — evidence TBD |
| FR-14 | Rule required fields, exactly one saved own destination, fixed or percentage, value and priority; preselect from destination, reject invalid/duplicate/cross-owner creation; review before activation. | Existing split builder; repeat positive and negative cases. | Pending — evidence TBD |
| FR-15 | Fixed/percentage, original confirmed salary base, priorities 1–10, stable creation tie, reorder, no overspend or eligibility bypass. | Use controlled test receipt and record exact expected amounts. | Pending — evidence TBD |
| FR-16 | Review all rule fields/category, explicit activation, edit/cancel, invalid or ineligible denied; draft causes no transaction. | Verify server enforcement and no ledger side effects. | Pending — evidence TBD |
| FR-17 | All/active/paused/draft filters; detail/config/history; edit/pause/resume/delete permitted lifecycle; paused rules excluded, history survives, blocked rules not mislabeled. | Use prior historical execution then change rule; compare snapshot. | Pending — evidence TBD |
| FR-18 | Confirmed available receipt triggers automatic split once; active rules in order; review Run Now using untouched eligible funds, stale/replay/concurrent rejection, separate manual record; pending/failure not successful; reconcile uncertain provider retries. | Hosted execution/manual candidate; provider-backed proof outstanding. | Pending — evidence TBD |
| FR-19 | Skip fixed requests that cannot be fully funded, continue later rules; percentage base original salary, consistent rounding; requested/available reasons; overall successful/partial/failed/pending, remainder stays in salary account. | Check fee-adjusted available funds and exact conservation. | Pending — evidence TBD |
| FR-20 | History list date/received/allocated wallet/beneficiary/remainder/status; open immutable rule/destination/requested/actual/priority/status/reason, linked transactions and receipts; preserve edited/deleted history. | Compare history to ledger, provider and actual records. | Pending — evidence TBD |
| FR-21 | Account details/copy/share, balance, labelled period received, successful allocations, wallet balances, remaining salary, next expected dates, recent splits/transactions, setup prompts, eligible Run Now; no double-counting or false pending credit. | Dashboard present; reconcile values and unknown/empty states. | Pending — evidence TBD |
| FR-22 | Central history types including salary/wallet/beneficiary/conditional moves/fees/refunds/reversals/failures/pending/retry, all references/details; filter type/status/destination/date, search, receipts and CSV/PDF statements; no duplicate events. | User previously accepted redesign; verify hosted coverage. | Pending — evidence TBD |
| FR-23 | Transaction detail reference/type/amount/status/date/source/destination/rule/provider/fees, failure reason and uncertainty; downloadable/shareable supported receipt; CSV/PDF selected-period totals reconcile. | Receipt and statement tools previously exercised; test live sandbox records. | Pending — evidence TBD |
| FR-24 | Preferences, welcome/verification/result/salary/successful disbursement/failed transfer/monthly summary email coverage, mandatory vs optional notices, dedup, privacy, no effect on financial state; actual inbox delivery. | Brevo delivery previously reported; allowlist and individual event coverage remain. | Pending — evidence TBD |
| FR-25 | View/update permitted profile, KYC next step, account details/copy, payday; confirmation for sensitive edits, explain consequences, closure policy and retained financial history. | Password and account settings implemented in prior patches; verify closure and policy. | Pending — evidence TBD |
| FR-26 | Customer cross-account denial, admin separation, protected transit/storage, masked IDs, restricted access and audit; no exposed credentials or sensitive logs; retention and privacy review. | Security acceptance and dependency review required. | Pending — evidence TBD |
| FR-27 | Unique transaction references; balanced double-entry journals for each supported movement, correct pending/failed/reversed/refund treatment, compensating entries, balances and history reconcile; retained records. | Use read-only reconciliation; no invented credit. | Pending — evidence TBD |
| FR-28 | Unique receipt/pay-cycle/funding and payout idempotency; replay/concurrent/duplicate/out-of-order event tests; uncertain timeout reconciliation before retry; failure does not leave incorrect deductions; trace attempts and outcomes. | Test only controlled fixtures and approved sandbox; payouts disabled pending support. | Pending — evidence TBD |
| FR-29 | Separate admin sign-in, recovery email, valid/expired/single-use reset, session expiry/revocation and sign-out; audit and customer/anonymous denial. | User confirmed hosted admin login; new recovery needs inbox and security tests. | Pending — evidence TBD |
| FR-30 | Total users, verified/unverified and confirmed salary; searchable users, eligibility reasons, detail profile/account/receipts/wallets/beneficiaries/rules/executions according to permission. | Redesigned hosted UI visible; check count accuracy and records. | Pending — evidence TBD |
| FR-31 | Platform salary transaction search/filter by user/date/status, detail/provider ref; customer destinations/categories/masked fields, rule allocation/priority/status, execution outcomes/reasons and historical retention. | New navigation visible; inspect actual stored records and query filters. | Pending — evidence TBD |
| FR-32 | Authorized admin selects only verified provisioned test customer, review amount/account/active rules, submit through provider, confirmed incoming event uses same split engine; inspect requested/confirmed/allocated/remainder/status/reasons; run history admin/time/reference/result, no false success. | Permission assignment reported; charge 10695477 recovered via verified API; direct webhook and successful split remain open. | Pending — evidence TBD |
| FR-33 | Admin profile first/last name/phone edit, password change/recovery, confirmation and audit; old password/sessions rejected as appropriate. | Settings screen present in new sidebar; actual sensitive changes not yet tested. | Pending — evidence TBD |

## Focused end-to-end test sequence

Use an approved sandbox user, a second verified test account for cross-account negatives, an unverified test account and the existing authorized admin. Do not use real bank accounts, identity documents or live provider keys. Record actual confirmed gross, fees and net; the following numbers are illustrative **net available** fixtures, not a guarantee of the provider result.

### E2E-01: Identity and access

Register by email, verify, try expired/replayed verification, resume onboarding; test Google sign-up and sign-in for a separate test account. Confirm an unverified user cannot call restricted endpoints directly. For an approved sandbox identity, verify matching account holder, provisioning and dashboard prompts. Ensure customer A cannot read or mutate B's records; ordinary customer tokens cannot access admin APIs. Record both expected denial and actual response without tokens.

### E2E-02: Automatic split and ledger

On an eligible account, create wallet Rent (priority 1, fixed ₦30,000), wallet Savings (priority 2, 20%), wallet Bills (priority 3, fixed ₦60,000), wallet Education (priority 4, 10%). Activate after review. If the confirmed percentage base and available amount are both ₦100,000, expect ₦30,000, ₦20,000, skipped ₦60,000 (only ₦50,000 remains), ₦10,000, then ₦40,000 remainder. If provider fees alter available funds, use actual recorded base and fee policy; recalculate expected outcomes before comparison. Keep external payouts disabled during this wallet-only test.

Use one authorized provider-backed test pay-in; check pending until confirmed; inspect provider run, receipt, allocation records, transaction history and wallet balances. Confirm all amounts conserve and split status reflects skipped rule. Compare against existing `backend/checks/phase16_14f3b2_reconciliation.sql` (read-only operator review, run privately with dedicated approved database credentials). Never publish raw IDs, email addresses, provider references or account details. Expect unbalanced posted journals = 0 and duplicate funding = 0; investigate any uncertain payouts/emails and untouched receipts rather than deleting rows or force-retrying.

### E2E-03: Manual Run Now

Use a separate eligible untouched confirmed receipt through the approved sandbox flow (e.g. no active rules at receipt time, if current implementation supports deferring). Activate rules, review expected allocations, cancel without side effects, then review and confirm. Verify distinct manual history, exact conservation and rejection of already-allocated receipts. Use dedicated local integration fixtures for concurrent and stale-review testing; do not repeatedly submit a provider charge. If no eligible receipt can be created, record the blocker instead of editing financial tables.

### E2E-04: Records, notifications and settings

Compare dashboard/transaction/split history to E2E-02/03. Download successful receipt and selected-period CSV/PDF statements. Confirm transaction references, status and totals. Test email preference changes, mandatory notices, welcome, KYC result, salary, disbursement, failed-transfer and monthly summary events as applicable. Inspect actual delivery and deduplication; no real payouts to trigger a test. Verify account settings and closure policy. Test mobile announcer five times without refresh, switch engines, background/return, retry and stop, privacy/quiet hours and personalized first name; respect browser activation rules.

### E2E-05: Admin and security

Confirm unauthorized access denial, search and eligibility, customer and financial details, provider run history and audit. Test admin settings and password recovery using the approved mailbox; check expiry, single use, session revocation and old-password rejection. Retain an approved operator recovery path before changing admin credentials. Ensure test pay-in cannot be submitted for unverified, unprovisioned or unauthorized users. Record results, not passwords or links.

## Non-functional and Definition of Done gates

| Area | Acceptance evidence needed | Final result |
|---|---|---|
| UX §10 | Desktop/mobile forms, navigation, loading/empty/error states, clear status and dates/amounts; accessibility keyboard/focus/labels; clean URLs and old link compatibility | Pending |
| Security/privacy §11.1 | Secret audit, TLS, least privilege, masked identifiers, session/ownership tests, recovery, retention policy | Pending |
| Reliability §11.2 | Ledger and provider reconciliation, duplicate/out-of-order events, no state regression, timeout/retry and failures | Pending |
| Performance/accessibility §11.3 | Record cold/warm page and API timings, mobile layouts, announcer resource loading, accessibility observations; agree thresholds with board | Pending |
| Regional adaptability §11.4 | Supported jurisdictions, currencies, identity fields, provider capabilities/limits/fees and legal disclosures | Pending |
| Open decisions §14 | Document approved salary provider, confirmation and identification, wallet movement, tie-breaker, Nigeria/international KYC, limits/fees, statement format | Pending |
| Definition of Done §15 | All Must-have criteria accepted, conditional scope documented, metrics instrumentation/windows/owners and reliability thresholds, security and compliance review | Pending |

## Sign-off record

- Final commit: TBD
- Render deployment: TBD
- Vercel deployment: TBD
- Test date / reviewer: TBD
- Must-have passed / failed / blocked / partial / not run: TBD (total 32)
- Conditional FR-11 status: TBD
- Approved exceptions, scope owner and date: TBD
- Release decision: **Not yet accepted**
