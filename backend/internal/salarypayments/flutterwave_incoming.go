package salarypayments

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Process an ordinary provider-origin payment, never an admin test run. Only
// the provider's verified reference and full receiving account may choose an
// owner. No payer or customer ID from the webhook is trusted.
func (f *FlutterwaveFlow) processIncoming(ctx context.Context, event uuid.UUID, chargeID int64) error {
	if !f.AllowIncoming {
		return ErrUnsafeEnvironment
	}
	c, e := f.Client.Charge(ctx, chargeID)
	if e != nil {
		return e
	}
	ev, e := c.Evidence()
	if e != nil {
		return e
	}
	if ev.SettledKobo == nil || ev.AmountKobo > MaxPayinKobo {
		return ErrInvalid
	}
	tx, e := f.Pool.Begin(ctx)
	if e != nil {
		return e
	}
	defer rollback(tx)
	var user, salary uuid.UUID
	// An immutable binding is committed before any provider account is created.
	// A reference not issued by PaySplit cannot ever be adopted automatically.
	e = tx.QueryRow(ctx, `SELECT s.user_id,s.id FROM flutterwave_account_bindings b JOIN salary_accounts s ON s.id=b.salary_account_id WHERE b.request_reference=$1 AND s.provider='flutterwave' AND s.environment='test'`, c.Ref).Scan(&user, &salary)
	if errors.Is(e, pgx.ErrNoRows) {
		// Retain the event for audit but never credit unbound external payments.
		_, e = tx.Exec(ctx, `UPDATE provider_events SET processing_status='ignored',failure_reason='no_paysplit_account_binding',processed_at=NOW() WHERE id=$1 AND provider='flutterwave' AND environment='sandbox' AND external_event_id=$2 AND signature_verified AND processing_status='received'`, event, fmt.Sprintf("charge.completed:%d", chargeID))
		if e != nil {
			return e
		}
		return tx.Commit(ctx)
	}
	if e != nil {
		return e
	}
	a, e := flutterwaveAccount(ctx, tx, user) // locks owner, eligibility, account
	if e != nil {
		return e
	}
	if a.ID != salary || a.RequestRef != c.Ref {
		return ErrConflict
	}
	plain, e := f.Enc.Decrypt(a.Cipher, []byte("paysplit:salary-account:v1:"+user.String()+":"+a.ID.String()))
	if e != nil {
		return e
	}
	ev, e = c.Match(a.RequestRef, string(plain), ev.AmountKobo)
	if e != nil {
		return e
	}
	// All admin confirmation routes lock the same owner/account. Defer if an
	// admin intent is in flight, uncertain, or already claims this charge.
	var blocked bool
	e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM flutterwave_payin_runs WHERE salary_account_id=$1 AND state<>'processed') OR EXISTS(SELECT 1 FROM flutterwave_payin_runs WHERE charge_id=$2)`, salary, chargeID).Scan(&blocked)
	if e != nil {
		return e
	}
	if blocked {
		return ErrConflict
	}
	var status string
	e = tx.QueryRow(ctx, `SELECT processing_status FROM provider_events WHERE id=$1 AND provider='flutterwave' AND environment='sandbox' AND external_event_id=$2 AND signature_verified FOR UPDATE`, event, fmt.Sprintf("charge.completed:%d", chargeID)).Scan(&status)
	if e != nil {
		return e
	}
	if status == "processed" || status == "ignored" {
		return nil
	}
	if status != "received" {
		return ErrConflict
	}
	// Preserve the prior single-provider boundary, and never spend alongside
	// unresolved outgoing operations. Unique evidence and receipt constraints
	// are the final duplicate-credit guard even across worker instances.
	e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM transactions WHERE user_id=$1 AND (provider IS DISTINCT FROM 'flutterwave' OR provider_environment IS DISTINCT FROM 'sandbox' OR status IN ('pending','processing','requires_reconciliation')))`, user).Scan(&blocked)
	if e != nil {
		return e
	}
	if blocked {
		return ErrConflict
	}
	rules, e := loadSplitRules(ctx, tx, user)
	if e != nil {
		return e
	}
	if f.hostedAssessment {
		// Never silently consume a pay cycle with active beneficiary rules while payouts are off.
		// Leave its verified event pending until payout capability is explicitly enabled.
		if f.PayoutEnc == nil {
			for _, rule := range rules {
				if rule.DestinationType == "beneficiary" {
					return ErrUnsafeEnvironment
				}
			}
		}
		if ev.AmountKobo > hostedReceiptMaxKobo {
			return ErrInvalid
		}
		// Serialize the small assessment budget across workers, after the owner lock.
		if _, e = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(427531601434)`); e != nil {
			return e
		}
		var count int64
		if e = tx.QueryRow(ctx, `SELECT count(*) FROM salary_payments WHERE provider='flutterwave' AND environment='sandbox' AND payment_origin='provider'`).Scan(&count); e != nil {
			return e
		}
		if count >= hostedReceiptLimit {
			return ErrUnsafeEnvironment
		}
	}
	if e = f.preparePayoutRules(ctx, tx, user, rules); e != nil {
		return e
	}
	plan, e := planSplitAvailable(ev.AmountKobo, *ev.SettledKobo, rules)
	if e != nil {
		return e
	}
	payment, balance, e := postFlutterwaveReceiptOrigin(ctx, tx, user, salary, event, ev, true)
	if e != nil {
		return e
	}
	_, e = persistSplitProvider(ctx, tx, user, payment, balance, ev.AmountKobo, *ev.SettledKobo, rules, plan, "automatic", "flutterwave_verified_incoming", "", "flutterwave")
	if e != nil {
		return e
	}
	tag, e := tx.Exec(ctx, `UPDATE provider_events SET processing_status='processed',processed_at=NOW(),failure_reason=NULL WHERE id=$1 AND processing_status='received'`, event)
	if e != nil {
		return e
	}
	if tag.RowsAffected() != 1 {
		return ErrConflict
	}
	return tx.Commit(ctx)
}
