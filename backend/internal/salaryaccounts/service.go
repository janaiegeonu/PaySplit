package salaryaccounts

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/janaiegeonu/PaySplit/backend/internal/flutterwavesandbox"
	"github.com/janaiegeonu/PaySplit/backend/internal/kyc"
	"github.com/janaiegeonu/PaySplit/backend/internal/platform/security"
)

// Service is sandbox-only; provider mode is explicitly configured.
type Service struct {
	pool             *pgxpool.Pool
	encryptor        *security.Encryptor
	provider         *flutterwavesandbox.Client
	fingerprintKey   []byte
	hostedAssessment bool
}

func NewService(pool *pgxpool.Pool, encryptor *security.Encryptor, appEnv string) (*Service, error) {
	if pool == nil || encryptor == nil || !simulatorEnabled(appEnv) {
		return nil, ErrUnavailable
	}
	return &Service{pool: pool, encryptor: encryptor}, nil
}

// Account exposes only the authenticated owner's simulator account.
// AccountNumber is omitted when eligibility is missing or the account is inactive.
type Account struct {
	ID                  *uuid.UUID `json:"id,omitempty"`
	Status              string     `json:"status"`
	Provider            string     `json:"provider"`
	Environment         string     `json:"environment"`
	AccountName         string     `json:"accountName,omitempty"`
	AccountNumber       string     `json:"accountNumber,omitempty"`
	AccountNumberLast4  string     `json:"accountNumberLast4,omitempty"`
	BankName            string     `json:"bankName,omitempty"`
	Currency            string     `json:"currency"`
	ProvisionedAt       *time.Time `json:"provisionedAt,omitempty"`
	SandboxEligible     bool       `json:"sandboxEligible"`
	Simulated           bool       `json:"simulated"`
	CanReceiveRealFunds bool       `json:"canReceiveRealFunds"`
	Notice              string     `json:"notice"`
}

type storedAccount struct {
	ID                                                                               uuid.UUID
	Provider, Environment, Status, Name, Last4, Bank, BankCode, Currency, ProviderID string
	Ciphertext                                                                       []byte
	ProvisionedAt                                                                    *time.Time
}

func rollback(tx pgx.Tx) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = tx.Rollback(ctx)
}

func readAccount(ctx context.Context, tx pgx.Tx, userID uuid.UUID) (*storedAccount, error) {
	a := &storedAccount{}
	err := tx.QueryRow(ctx, `SELECT id, provider, COALESCE(environment,''), status,
        COALESCE(account_name,''), COALESCE(account_number_last4::text,''),
        COALESCE(bank_name,''), COALESCE(bank_code,''), currency_code::text,
        COALESCE(provider_account_id,''), account_number_ciphertext, provisioned_at
        FROM salary_accounts WHERE user_id=$1 FOR UPDATE`, userID).Scan(
		&a.ID, &a.Provider, &a.Environment, &a.Status, &a.Name, &a.Last4, &a.Bank, &a.BankCode,
		&a.Currency, &a.ProviderID, &a.Ciphertext, &a.ProvisionedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return a, nil
}

func (s *Service) present(userID uuid.UUID, a *storedAccount, eligible bool) (*Account, error) {
	result := &Account{Status: "not_provisioned", Provider: simulatorProvider, Environment: "test", Currency: "NGN", SandboxEligible: eligible, Simulated: true, Notice: simulatorNotice}
	if a == nil {
		if s.provider != nil {
			result.Provider = "flutterwave"
			result.Notice = flutterwaveNotice
		}
		return result, nil
	}
	if a.Provider == "flutterwave" {
		return s.presentFlutterwave(userID, a, eligible)
	}
	if a.Provider != simulatorProvider || a.Environment != "test" || a.BankCode != simulatorBankCode || a.Currency != "NGN" {
		return nil, ErrAccountConflict
	}
	result.ID = &a.ID
	result.Status = a.Status
	result.AccountName = a.Name
	result.BankName = a.Bank
	result.AccountNumberLast4 = a.Last4
	result.ProvisionedAt = a.ProvisionedAt
	if a.Status != "provisioned" || !eligible {
		return result, nil
	}
	if a.ProviderID != "local-salary-"+a.ID.String() || a.ProvisionedAt == nil || len(a.Ciphertext) == 0 {
		return nil, ErrAccountConflict
	}
	plaintext, err := s.encryptor.Decrypt(a.Ciphertext, accountContext(userID.String(), a.ID.String()))
	if err != nil {
		return nil, ErrAccountConflict
	}
	number := string(plaintext)
	if !validSyntheticAccountNumber(number) || number[6:] != a.Last4 {
		return nil, ErrAccountConflict
	}
	result.AccountNumber = number
	return result, nil
}

// Get does not provision or grant eligibility. It can show setup status before KYC.
func (s *Service) Get(ctx context.Context, userID uuid.UUID) (*Account, error) {
	if s == nil || s.pool == nil || s.encryptor == nil {
		return nil, ErrUnavailable
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer rollback(tx)
	// Same lock order as financial writes. Denied users may see status, not a full number.
	err = kyc.RequireSandboxFinancialEligibility(ctx, tx, userID, "test")
	eligible := err == nil
	if err != nil && !errors.Is(err, kyc.ErrFinancialEligibilityRequired) {
		return nil, err
	}
	a, err := readAccount(ctx, tx, userID)
	if err != nil {
		return nil, err
	}
	result, err := s.present(userID, a, eligible)
	if err != nil {
		return nil, err
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, err
	}
	return result, nil
}

// Provision creates exactly one local simulator account per eligible user.
// The eligibility locks remain held through the database write. No balance
// is credited, and no external provider operation is performed here.
func (s *Service) Provision(ctx context.Context, userID uuid.UUID, consent bool) (*Account, bool, error) {
	if s == nil || s.pool == nil || s.encryptor == nil {
		return nil, false, ErrUnavailable
	}
	if !consent {
		return nil, false, ErrConsentRequired
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, false, err
	}
	defer rollback(tx)
	if err = kyc.RequireSandboxFinancialEligibility(ctx, tx, userID, "test"); err != nil {
		return nil, false, err
	}
	a, err := readAccount(ctx, tx, userID)
	if err != nil {
		return nil, false, err
	}
	if a != nil {
		if a.Status != "provisioned" {
			return nil, false, ErrAccountConflict
		}
		result, err := s.present(userID, a, true)
		if err != nil {
			return nil, false, err
		}
		if err = tx.Commit(ctx); err != nil {
			return nil, false, err
		}
		return result, false, nil
	}
	if s.provider != nil {
		return s.provisionFlutterwave(ctx, tx, userID)
	}
	var sequence int64
	if err = tx.QueryRow(ctx, `SELECT nextval('salary_account_simulator_number_seq')`).Scan(&sequence); err != nil {
		return nil, false, err
	}
	number, err := syntheticAccountNumber(sequence)
	if err != nil {
		return nil, false, err
	}
	id, err := uuid.NewRandom()
	if err != nil {
		return nil, false, ErrUnavailable
	}
	ciphertext, err := s.encryptor.Encrypt([]byte(number), accountContext(userID.String(), id.String()))
	if err != nil {
		return nil, false, ErrUnavailable
	}
	// Non-bank branding and a synthetic identifier make this unmistakably test-only.
	name := fmt.Sprintf("PaySplit Sandbox / %s", id.String()[:8])
	_, err = tx.Exec(ctx, `INSERT INTO salary_accounts
        (id,user_id,provider,environment,provider_account_id,account_name,
        account_number_ciphertext,account_number_last4,bank_name,bank_code,currency_code,status,provisioned_at)
        VALUES ($1,$2,$3,'test',$4,$5,$6,$7,$8,$9,'NGN','provisioned',NOW())`,
		id, userID, simulatorProvider, "local-salary-"+id.String(), name, ciphertext, number[6:], simulatorBankName, simulatorBankCode)
	if err != nil {
		return nil, false, err
	}
	a, err = readAccount(ctx, tx, userID)
	if err != nil {
		return nil, false, err
	}
	if a == nil {
		return nil, false, ErrUnavailable
	}
	result, err := s.present(userID, a, true)
	if err != nil {
		return nil, false, err
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, false, err
	}
	return result, true, nil
}
