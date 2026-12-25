package wallets

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// One statement gives configuration and accounting totals from the same MVCC
// snapshot. A missing association stays unknown, never a fabricated zero.
// Totals are gross historical posted movements, not net of later reversals.
// Reversals still affect posted balance through their actual entry sides.
const financialSelect = `
SELECT w.id::text, w.name, w.category, w.target_amount_kobo,
       w.description, w.status, w.created_at, w.updated_at, w.user_id::text,
       a.user_id::text, a.wallet_id::text, a.currency_code::text,
       sums.posted, sums.allocated, sums.moved_back
FROM wallets w
LEFT JOIN ledger_accounts a ON a.wallet_id = w.id
    AND a.account_role = 'wallet_balance'
LEFT JOIN LATERAL (
    SELECT COALESCE(SUM(CASE WHEN e.entry_side = a.normal_side
                         THEN e.amount_kobo ELSE -e.amount_kobo END), 0)::bigint AS posted,
           COALESCE(SUM(e.amount_kobo) FILTER (WHERE j.journal_type = 'wallet_allocation'
                         AND e.entry_side = 'credit'), 0)::bigint AS allocated,
           COALESCE(SUM(e.amount_kobo) FILTER (WHERE j.journal_type = 'wallet_to_salary'
                         AND e.entry_side = 'debit'), 0)::bigint AS moved_back
    FROM ledger_entries e
    JOIN ledger_journals j ON j.id = e.journal_id
    WHERE e.ledger_account_id = a.id AND j.status = 'posted'
) sums ON a.id IS NOT NULL
WHERE w.user_id = $1::text::uuid`

func scanFinancialRecord(row scanner) (FinancialRecord, error) {
	var r FinancialRecord
	w := &r.Wallet
	var owner, wallet, currency *string
	var posted, allocated, moved *int64
	err := row.Scan(&w.ID, &w.Name, &w.Category, &w.TargetAmountKobo, &w.Description,
		&w.Status, &w.CreatedAt, &w.UpdatedAt, &r.OwnerID, &owner, &wallet, &currency, &posted, &allocated, &moved)
	if errors.Is(err, pgx.ErrNoRows) {
		return FinancialRecord{}, ErrNotFound
	}
	if err != nil {
		return FinancialRecord{}, err
	}
	if owner == nil && wallet == nil && currency == nil && posted == nil && allocated == nil && moved == nil {
		return r, nil
	}
	if owner == nil || wallet == nil || currency == nil || posted == nil || allocated == nil || moved == nil {
		return FinancialRecord{}, ErrInvalidFinancialRecord
	}
	r.Ledger = &LedgerSnapshot{OwnerID: *owner, WalletID: *wallet, Currency: *currency, PostedBalanceKobo: *posted, TotalAllocatedKobo: allocated, TotalMovedBackKobo: moved}
	// Pending and spendable amounts require an authoritative reservation model.
	return r, nil
}

type financialQueryer interface {
	QueryRow(context.Context, string, ...any) pgx.Row
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

func readWalletFinancials(ctx context.Context, q financialQueryer, owner, id string) (FinancialRecord, error) {
	if !validID.MatchString(owner) || !validID.MatchString(id) {
		return FinancialRecord{}, ErrNotFound
	}
	return scanFinancialRecord(q.QueryRow(ctx, financialSelect+` AND w.id=$2::text::uuid`, owner, id))
}
func listWalletFinancials(ctx context.Context, q financialQueryer, owner string, limit, offset int) ([]FinancialRecord, error) {
	if !validID.MatchString(owner) {
		return nil, ErrNotFound
	}
	if limit < 1 || limit > 101 || offset < 0 || offset > 1000000 {
		return nil, ErrInvalidFinancialRecord
	}
	rows, err := q.Query(ctx, financialSelect+` ORDER BY w.created_at DESC,w.id DESC LIMIT $2 OFFSET $3`, owner, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]FinancialRecord, 0)
	for rows.Next() {
		r, err := scanFinancialRecord(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, r)
	}
	return result, rows.Err()
}
func (s postgresStore) ReadWalletFinancials(ctx context.Context, owner, id string) (FinancialRecord, error) {
	return readWalletFinancials(ctx, s.pool, owner, id)
}
func (s postgresStore) ListWalletFinancials(ctx context.Context, owner string, limit, offset int) ([]FinancialRecord, error) {
	return listWalletFinancials(ctx, s.pool, owner, limit, offset)
}
