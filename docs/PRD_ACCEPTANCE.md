# Requirements traceability & validation

**PaySplit v1.2 · Assessment build · 28 December 2026**

The application brings together identity, salary collection, allocation rules, financial history and an independent administrator workspace. This report maps the 33 functional requirements to the available demonstration evidence and records the operating boundaries of the deployed sandbox.

## Validation highlights

| Verification | Observed result |
|---|---|
| Local and hosted Go builds; administrator build | Passed |
| Frontend production build, route regression, administrator JavaScript | Passed |
| Voice compilation and mobile voice regression | Passed |
| npm audit and Go vulnerability scan | No known vulnerabilities reported at test time |
| Hosted routes and readiness | 12 HTTP 200 responses |
| OAuth availability and anonymous admin authorization | Two enabled checks; two HTTP 401 responses |
| Flutterwave client suite | Eight tests passed |
| Full backend test command | Developer-reported exit code 0; individual outcome counts and skips not retained in the reviewed evidence |

## Demonstrated financial outcome

| Recorded sandbox salary | NGN |
|---|---:|
| Gross receipt | 200,000.00 |
| Provider fee | 2,800.00 |
| Net ledger credit | 197,200.00 |
| Failed beneficiary allocation deducted | 0.00 |
| Remaining salary balance | 197,200.00 |

The receipt was recovered through independent Flutterwave API verification. The administrator inspection and customer dashboard agree on the confirmed amounts. The failed beneficiary allocation preserved the available funds because external payouts were disabled.

## Functional requirement mapping

The table describes the **evidence available**, not a binary implementation-completeness score. Demonstration of a capability does not certify every positive, negative or boundary test in its requirement.

| ID | PRD requirement | Demonstration or validation scope |
|---|---|---|
| FR-01 | Register an account and verify email | Registration and email flow previously reported working |
| FR-02 | Access the dashboard and continue onboarding | Dashboard and onboarding implemented; hosted page accessible |
| FR-03 | Set up profile and country | Profile and country setup — criterion-level verification remains open. |
| FR-04 | Complete regional identity verification and liveness | Sandbox KYC/liveness previously reported; regional scope unverified |
| FR-05 | Display and maintain verification status | Verification status — criterion-level verification remains open. |
| FR-06 | Enforce verification and financial eligibility | Identity mismatch previously blocked |
| FR-07 | Provision a dedicated salary collection account | Sandbox virtual account and salary receipt demonstrated |
| FR-08 | Set and manage expected salary date | Expected payday visible |
| FR-09 | Create and manage Wallets | Wallet management implemented; final allocation test pending |
| FR-10 | View Wallet details and activity | Wallet details and activity — criterion-level verification remains open. |
| FR-11 | Move money from a Wallet back to the salary account | Conditional Should-have capability; provider support and execution not established. |
| FR-12 | Add and manage Beneficiaries | Beneficiary configuration previously tested |
| FR-13 | View Beneficiary details | Beneficiary details — criterion-level verification remains open. |
| FR-14 | Create a split rule | Active fixed beneficiary rule visible |
| FR-15 | Configure allocation and priority | Fixed amount and priority visible; percentage acceptance pending |
| FR-16 | Review and activate a split rule | Active rule visible |
| FR-17 | View and manage split rules | Rule history and pause action visible |
| FR-18 | Execute automatic and manual splits | Automatic split attempt and failure history demonstrated; successful wallet allocation and manual execution remain to be verified. |
| FR-19 | Handle insufficient funds and remaining salary | Full net balance retained after failed transfer; insufficient-funds scenarios pending |
| FR-20 | View split execution history and details | Split history visible |
| FR-21 | View the dashboard | Dashboard net balance and gross chart verified |
| FR-22 | View transaction history | History previously reported working |
| FR-23 | View transaction details and receipts | Receipt previously reported working |
| FR-24 | Manage notification preferences | Preferences and announcer previously reported working; mobile runtime pending |
| FR-25 | Manage profile, salary account and settings | Password change previously reported working |
| FR-26 | Protect user data and enforce access controls | Two unauthorized admin endpoints returned 401; scans clear; broader review pending |
| FR-27 | Maintain an accurate double-entry ledger | Gross/fee/net consistent; full ledger audit pending |
| FR-28 | Prevent duplicate execution and handle transfer failures safely | Failed payout retained funds; duplicate tests pending |
| FR-29 | Authenticate and manage admin access | Admin login reported working; access recovery coverage pending |
| FR-30 | View platform users and user details | Admin customer views implemented; final acceptance pending |
| FR-31 | View salary transactions and destination configuration | Admin pay-in detail demonstrated |
| FR-32 | Initiate and review salary pay-ins | Administrator pay-in and processed receipt demonstrated through independent API recovery. |
| FR-33 | Manage admin profile and settings | Admin settings implemented; final acceptance pending |

## Operating scope and remaining validation

The hosted assessment is Nigeria-focused and uses sandbox funds. External beneficiary payouts are disabled; direct Flutterwave webhook delivery has not been demonstrated successfully. API recovery is a separate confirmation path, not evidence of webhook delivery. Successful hosted wallet allocation, full journal reconciliation and duplicate-event acceptance, regional KYC coverage and mobile voice runtime checks remain open in the reviewed evidence. These boundaries apply to the assessment release, not a production banking service.

The [original criteria](../acceptance/PRD_V1_2_CRITERIA.md), [verification checklist](../acceptance/PRD_CHECKLIST.md), [results worksheet](../acceptance/PRD_RESULTS.tsv) and [release record](../acceptance/SIGN_OFF.md) support reproducible criterion-level review.
