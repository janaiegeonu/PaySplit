# Phase 16.15A.2 — Hosted sandbox receipt recovery

Apply after the combined admin, reconciliation and Flutterwave diagnostic patches. Backend-only; no migrations, credentials or frontend build changes. The original PRD remains unchanged. FR-18, FR-27, FR-28 and FR-32 remain acceptance-pending until hosted receipt, ledger and split evidence have been inspected, and actual authenticated webhook delivery is demonstrated separately.

## Changes

- Flutterwave's documented static virtual account attribution uses the unique account request `tx_ref`. For recorded admin sandbox runs only, if `meta.virtualaccountnumber` is absent, the processor independently retrieves the original virtual account using the saved order reference and verifies full account number, order reference, account `flw_ref`, active/permanent status, exact transaction reference and gross amount. Charge ID is from the existing provider-issued run, never supplied by the administrator. Test key, eligibility, ownership, fee and settlement checks remain required. Conflicting metadata is rejected; ordinary unrecorded incoming receipts retain their stricter policy. See https://developer.flutterwave.com/docs/virtual-accounts/introduction and https://developer.flutterwave.com/docs/transaction-verification.
- Worker attempts independent verification of recorded `awaiting_event` hosted runs older than 45 seconds. One run per worker iteration, two-minute durable attempt spacing and ten automatic attempts per run; explicit authorized reconciliation remains available. A successful API reconciliation is recorded as `charge.api_reconciled`, with `signature_verified=false`, and separate system or administrator audit attribution. Original webhooks are still authenticated, persisted and processed; late notifications cannot double-credit a receipt. No new charge is sent.
- Webhook gateway permits JSON text with missing or plain-text content type, on the exact existing POST provider route only. Secret verification, body limit, browser-origin restrictions, JSON validation, and event/ID checks remain. Numeric string IDs are accepted as well as JSON integers. The provider's actual delivery issue is not proven resolved by these compatibility changes. V3 documentation: https://developer.flutterwave.com/docs/webhooks.
- Recorded admin runs can credit confirmed net salary even if external payouts are disabled; the existing planner records disabled beneficiary allocations as failed (zero debit) and processes supported wallets. This deliberately changes the prior all-or-nothing restriction for recorded admin runs, not the ordinary incoming flow. Review the run history and allocation failure reasons. No external payout capability is enabled.
- The admin endpoint returns a fixed diagnostic stage label on a failed reconciliation, without exposing provider secrets, account numbers, SQL text or raw payloads. No new frontend code required because the current admin UI displays the API error message.

## Install and test

From project root, extract the ZIP, then:

```
cd backend
go test -count=1 ./...
go build -o /tmp/paysplit-hosted-check ./cmd/hosted-customer
cd ..
git add --pathspec-from-file=PAYSPLIT_FLUTTERWAVE_RECOVERY_FILES.txt
git diff --cached --check
git diff --cached --stat
git commit -m 'Recover verified Flutterwave sandbox salary receipts safely'
git push origin main
```

Deploy latest commit on Render. Existing sandbox environment, secret, webhook URL, account keys and flags stay unchanged. Do not switch to live keys or enable payouts for this test. No Vercel build necessary for this backend-only patch. Once backend is healthy, inspect the original run; if still pending click Reconcile existing payment once. Do not create another payment. The background worker can also recover it while Render is running.

## Read-only evidence

```
SELECT r.state,r.charge_id,r.amount_kobo,r.salary_payment_id,r.split_execution_id,
       e.gross_kobo,e.fee_kobo,e.settled_kobo
FROM flutterwave_payin_runs r
LEFT JOIN flutterwave_salary_evidence e ON e.salary_payment_id=r.salary_payment_id
WHERE r.charge_id=10695477;

SELECT event_type,provider_reference,signature_verified,processing_status,processed_at
FROM provider_events WHERE provider='flutterwave' AND provider_reference='10695477';

SELECT count(*) AS receipt_count FROM flutterwave_salary_evidence WHERE charge_id=10695477;
```

Expected exactly one evidence record with gross 20000000 kobo, fee 280000 kobo, net 19720000 kobo, run processed and linked salary receipt. Customer available balance plus net allocations should reflect the receipt; other existing balances or pending transactions may affect totals. Retrying reconciliation must not add another receipt. Check wallet and salary transaction history and split outcomes. Genuine late webhook should be recorded separately and not cause a second credit. Actual signed webhook delivery must be proven with provider delivery logs and recorded authenticated event before marking webhook acceptance complete. If admin still shows a failure stage, preserve the run and investigate that stage; don't bypass validation or manually edit balances.

## Tests and limitations

Provider-client package tests and standalone hosted gateway tests executed with Go 1.23.2. The full module requires Go 1.27.5 and did not compile in this environment; new worker and handler changes are formatted but their PostgreSQL integration, provider lookup compatibility, and actual hosted execution remain unverified. The missing receiving-account field is a concrete code compatibility issue, but its absence in the specific live transaction has not been established. No external payment or database mutation was performed in authoring this patch.
