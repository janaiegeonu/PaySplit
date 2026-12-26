package salaryaccounts

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/janaiegeonu/PaySplit/backend/internal/flutterwavesandbox"
	"github.com/janaiegeonu/PaySplit/backend/internal/kyc"
	"github.com/janaiegeonu/PaySplit/backend/internal/platform/hostedassessment"
	"github.com/janaiegeonu/PaySplit/backend/internal/platform/security"
)

const flutterwaveNotice = "Flutterwave provider sandbox only. Do not send real funds or share with an employer. Existing simulator accounts are retained."

func NewFlutterwaveService(pool *pgxpool.Pool, enc *security.Encryptor, env, key string, c *flutterwavesandbox.Client) (*Service, error) {
	s, e := NewService(pool, enc, env)
	if e != nil {
		return nil, e
	}
	cfg := pool.Config().ConnConfig
	allowed := func(host string) bool {
		return host == "localhost" || host == "127.0.0.1" || host == "::1" || host == "/var/run/postgresql"
	}
	if !allowed(cfg.Host) || (cfg.Database != "paysplit_dev" && cfg.Database != "paysplit_test") || c == nil || len(key) < 32 {
		return nil, ErrUnavailable
	}
	for _, f := range cfg.Fallbacks {
		if !allowed(f.Host) {
			return nil, ErrUnavailable
		}
	}
	s.provider = c
	s.fingerprintKey = []byte(key)
	return s, nil
}
func (s *Service) presentFlutterwave(user uuid.UUID, a *storedAccount, eligible bool) (*Account, error) {
	r := &Account{ID: &a.ID, Status: a.Status, Provider: "flutterwave", Environment: "test", Currency: "NGN", SandboxEligible: eligible, Simulated: true, Notice: flutterwaveNotice, AccountName: a.Name, BankName: a.Bank, AccountNumberLast4: a.Last4, ProvisionedAt: a.ProvisionedAt}
	if a.Environment != "test" || a.Currency != "NGN" {
		return nil, ErrAccountConflict
	}
	if a.Status != "provisioned" || !eligible {
		return r, nil
	}
	b, e := s.encryptor.Decrypt(a.Ciphertext, accountContext(user.String(), a.ID.String()))
	if e != nil || len(b) != 10 || string(b[6:]) != a.Last4 {
		return nil, ErrAccountConflict
	}
	r.AccountNumber = string(b)
	return r, nil
}
func (s *Service) provisionFlutterwave(ctx context.Context, tx pgx.Tx, user uuid.UUID) (*Account, bool, error) {
	if s.hostedAssessment {
		// Count all durable intents, including uncertain requests. Never reuse a failed intent.
		if _, e := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(427531601433)`); e != nil {
			return nil, false, e
		}
		var total int64
		if e := tx.QueryRow(ctx, `SELECT COUNT(*) FROM salary_accounts WHERE provider='flutterwave' AND environment='test'`).Scan(&total); e != nil {
			return nil, false, e
		}
		if total >= 20 {
			return nil, false, ErrHostedProvisionLimit
		}
	}
	id := uuid.New()
	ref := "ps-flw-" + id.String()
	// Durable intent before provider mutation; uncertain requests cannot be repeated.
	_, e := tx.Exec(ctx, `INSERT INTO salary_accounts(id,user_id,provider,environment,currency_code,status) VALUES($1,$2,'flutterwave','test','NGN','provisioning')`, id, user)
	if e != nil {
		return nil, false, e
	}
	_, e = tx.Exec(ctx, `INSERT INTO flutterwave_account_bindings(salary_account_id,request_reference,state) VALUES($1,$2,'requesting')`, id, ref)
	if e != nil {
		return nil, false, e
	}
	if e = tx.Commit(ctx); e != nil {
		return nil, false, e
	}
	v, e := s.provider.CreateTestAccount(ctx, ref)
	if e != nil {
		return nil, false, ErrAccountConflict
	} // requesting is durable; operator reconciliation, no automatic retry.
	finish, e := s.pool.Begin(ctx)
	if e != nil {
		return nil, false, e
	}
	defer rollback(finish)
	// Recheck the same eligibility and account after the network call.
	if e = kyc.RequireSandboxFinancialEligibility(ctx, finish, user, "test"); e != nil {
		return nil, false, e
	}
	a, e := readAccount(ctx, finish, user)
	if e != nil {
		return nil, false, e
	}
	if a == nil || a.ID != id || a.Status != "provisioning" || a.Provider != "flutterwave" {
		return nil, false, ErrAccountConflict
	}
	b, e := s.encryptor.Encrypt([]byte(v.AccountNumber), accountContext(user.String(), id.String()))
	if e != nil {
		return nil, false, e
	}
	mac := hmac.New(sha256.New, s.fingerprintKey)
	mac.Write([]byte("flutterwave:test:" + v.AccountNumber))
	fingerprint := hex.EncodeToString(mac.Sum(nil))
	tag, e := finish.Exec(ctx, `UPDATE flutterwave_account_bindings SET provider_order_ref=$2,provider_flw_ref=$3,account_fingerprint=$4,state='active' WHERE salary_account_id=$1 AND state='requesting'`, id, v.OrderRef, v.FlwRef, fingerprint)
	if e != nil {
		return nil, false, e
	}
	if tag.RowsAffected() != 1 {
		return nil, false, ErrAccountConflict
	}
	_, e = finish.Exec(ctx, `UPDATE salary_accounts SET provider_account_id=$2,account_name=$3,account_number_ciphertext=$4,account_number_last4=$5,bank_name=$6,bank_code='090567',status='provisioned',provisioned_at=NOW(),updated_at=NOW() WHERE id=$1`, id, v.OrderRef, "PaySplit Flutterwave test / "+id.String()[:8], b, v.AccountNumber[6:], v.BankName)
	if e != nil {
		return nil, false, e
	}
	_, e = finish.Exec(ctx, `INSERT INTO audit_logs(actor_type,action,entity_type,entity_id,metadata) VALUES('system','flutterwave_sandbox_account_provisioned','salary_account',$1,jsonb_build_object('userId',$2::uuid::text,'test',true))`, id, user)
	if e != nil {
		return nil, false, e
	}
	a, e = readAccount(ctx, finish, user)
	if e != nil || a == nil {
		return nil, false, errors.New("account unavailable")
	}
	r, e := s.presentFlutterwave(user, a, true)
	if e != nil {
		return nil, false, e
	}
	if e = finish.Commit(ctx); e != nil {
		return nil, false, fmt.Errorf("account outcome requires reconciliation")
	}
	return r, true, nil
}

// NewHostedFlutterwaveService does not relax the local simulator constructor.
func NewHostedFlutterwaveService(pool *pgxpool.Pool, enc *security.Encryptor, env, key string, c *flutterwavesandbox.Client) (*Service, error) {
	if !hostedassessment.Allowed(pool, env) || enc == nil || c == nil || len(key) < 32 {
		return nil, ErrUnavailable
	}
	return &Service{pool: pool, encryptor: enc, provider: c, fingerprintKey: []byte(key), hostedAssessment: true}, nil
}
