# PRD v1.2 — Acceptance evidence

Status as of December 28, 2026. This is not a signed compliance certificate. The matrix uses original requirement titles from the supplied acceptance package. Partial means some evidence exists, not that every criterion passed. Unverified means no sufficient acceptance evidence reviewed.

| ID | Requirement | Status | Evidence / gap |
|---|---|---|---|
| FR-01 | Register an account and verify email | Partial | Registration and email flow previously reported working |
| FR-02 | Access the dashboard and continue onboarding | Partial | Dashboard and onboarding implemented; hosted page accessible |
| FR-03 | Set up profile and country | Unverified | Final criterion-level evidence not reviewed |
| FR-04 | Complete regional identity verification and liveness | Partial | Sandbox KYC/liveness previously reported; regional scope unverified |
| FR-05 | Display and maintain verification status | Unverified | Final criterion-level evidence not reviewed |
| FR-06 | Enforce verification and financial eligibility | Partial | Identity mismatch previously blocked |
| FR-07 | Provision a dedicated salary collection account | Partial | Sandbox virtual account and salary receipt demonstrated |
| FR-08 | Set and manage expected salary date | Partial | Expected payday visible |
| FR-09 | Create and manage Wallets | Partial | Wallet management implemented; final allocation test pending |
| FR-10 | View Wallet details and activity | Unverified | Final criterion-level evidence not reviewed |
| FR-11 | Move money from a Wallet back to the salary account | Conditional / unverified | Provider-dependent Should-have requirement |
| FR-12 | Add and manage Beneficiaries | Partial | Beneficiary configuration previously tested |
| FR-13 | View Beneficiary details | Unverified | Final criterion-level evidence not reviewed |
| FR-14 | Create a split rule | Partial | Active fixed beneficiary rule visible |
| FR-15 | Configure allocation and priority | Partial | Fixed amount and priority visible; percentage acceptance pending |
| FR-16 | Review and activate a split rule | Partial | Active rule visible |
| FR-17 | View and manage split rules | Partial | Rule history and pause action visible |
| FR-18 | Execute automatic and manual splits | Partial | Failed beneficiary split recorded; successful automatic wallet and manual execution evidence pending |
| FR-19 | Handle insufficient funds and remaining salary | Partial | Full net balance retained after failed transfer; insufficient-funds scenarios pending |
| FR-20 | View split execution history and details | Partial | Split history visible |
| FR-21 | View the dashboard | Partial | Dashboard net balance and gross chart verified |
| FR-22 | View transaction history | Partial | History previously reported working |
| FR-23 | View transaction details and receipts | Partial | Receipt previously reported working |
| FR-24 | Manage notification preferences | Partial | Preferences and announcer previously reported working; mobile runtime pending |
| FR-25 | Manage profile, salary account and settings | Partial | Password change previously reported working |
| FR-26 | Protect user data and enforce access controls | Partial | Two unauthorized admin endpoints returned 401; scans clear; broader review pending |
| FR-27 | Maintain an accurate double-entry ledger | Partial | Gross/fee/net consistent; full ledger audit pending |
| FR-28 | Prevent duplicate execution and handle transfer failures safely | Partial | Failed payout retained funds; duplicate tests pending |
| FR-29 | Authenticate and manage admin access | Partial | Admin login reported working; access recovery coverage pending |
| FR-30 | View platform users and user details | Partial | Admin customer views implemented; final acceptance pending |
| FR-31 | View salary transactions and destination configuration | Partial | Admin pay-in detail demonstrated |
| FR-32 | Initiate and review salary pay-ins | Partial | Processed sandbox receipt verified via API recovery; webhook and payout acceptance pending |
| FR-33 | Manage admin profile and settings | Partial | Admin settings implemented; final acceptance pending |

## Automated evidence

- December 28: frontend/backend builds, routes, voice compilation, mobile voice regression, npm audit and govulncheck reported passing.
- Hosted smoke: 12 HTTP 200 checks, two Google-enabled checks and two HTTP 401 admin denials.
- Eight Flutterwave client tests visibly passed. Author later reported direct full Go test exit 0; detailed counts/skips not supplied. Earlier capture returned empty results, so do not represent the combined runner as signed off.
- Original salary receipt: NGN 200,000 gross, NGN 2,800 fee, NGN 197,200 net posted, failed beneficiary allocation NGN 0.

## Release limitations

Direct Flutterwave webhook delivery unresolved; external payouts disabled; successful wallet split, full ledger audit, duplicate protection, regional KYC and mobile runtime acceptance not independently confirmed. No claim of production certification.

For exact criterion-level review, consult `acceptance/PRD_V1_2_CRITERIA.md` and update `acceptance/PRD_RESULTS.tsv` with redacted evidence.
