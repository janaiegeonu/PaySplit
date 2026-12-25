package wallets

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Read the wallet, rule and journal activity in one consistent read snapshot.
func (s postgresStore) WalletActivity(ctx context.Context, owner, id string, limit, offset int) (ActivityPage, error) {
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return ActivityPage{}, err
	}
	defer tx.Rollback(context.Background())
	page, err := readActivity(ctx, tx, owner, id, limit, offset)
	if err != nil {
		return ActivityPage{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return ActivityPage{}, err
	}
	return page, nil
}
func readActivity(ctx context.Context, q financialQueryer, owner, id string, limit, offset int) (ActivityPage, error) {
	if !validID.MatchString(owner) || !validID.MatchString(id) {
		return ActivityPage{}, ErrNotFound
	}
	if limit < 1 || limit > 100 || offset < 0 || offset > 1000000 {
		return ActivityPage{}, ErrInvalidFinancialRecord
	}
	page := ActivityPage{Entries: make([]ActivityEntry, 0), Limit: limit, Offset: offset, Scope: "ledger_journals_only"}
	var account *string
	err := q.QueryRow(ctx, `SELECT w.id::text,a.id::text FROM wallets w LEFT JOIN ledger_accounts a ON a.wallet_id=w.id AND a.user_id=w.user_id AND a.account_role='wallet_balance' AND a.currency_code='NGN' WHERE w.user_id=$1::text::uuid AND w.id=$2::text::uuid`, owner, id).Scan(&page.WalletID, &account)
	if errors.Is(err, pgx.ErrNoRows) {
		return ActivityPage{}, ErrNotFound
	}
	if err != nil {
		return ActivityPage{}, err
	}
	if account == nil {
		return ActivityPage{}, ErrInvalidFinancialRecord
	}
	var rule LinkedRule
	err = q.QueryRow(ctx, `SELECT id::text,name,status,allocation_type,fixed_amount_kobo,percentage_basis_points,priority FROM split_rules WHERE user_id=$1::text::uuid AND wallet_id=$2::text::uuid AND destination_type='wallet' AND status<>'deleted'`, owner, id).Scan(&rule.ID, &rule.Name, &rule.Status, &rule.AllocationType, &rule.FixedAmountKobo, &rule.PercentageBasisPoints, &rule.Priority)
	if err == nil {
		page.LinkedSplitRule = &rule
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return ActivityPage{}, err
	}
	// A journal can have several entries for this wallet. Group them without
	// double-counting the full transaction amount or exposing another account.
	rows, err := q.Query(ctx, `SELECT j.id::text,t.id::text,t.reference,j.journal_type,t.transaction_type,t.status,j.status,j.currency_code::text,
 COALESCE(SUM(e.amount_kobo) FILTER (WHERE e.entry_side='debit'),0)::bigint,
 COALESCE(SUM(e.amount_kobo) FILTER (WHERE e.entry_side='credit'),0)::bigint,j.created_at,j.posted_at
 FROM ledger_entries e JOIN ledger_journals j ON j.id=e.journal_id JOIN transactions t ON t.id=j.transaction_id AND t.user_id=j.user_id
 WHERE e.ledger_account_id=$1::text::uuid AND j.user_id=$2::text::uuid
 GROUP BY j.id,t.id ORDER BY j.created_at DESC,j.id DESC LIMIT $3 OFFSET $4`, *account, owner, limit+1, offset)
	if err != nil {
		return ActivityPage{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var a ActivityEntry
		if err = rows.Scan(&a.JournalID, &a.TransactionID, &a.Reference, &a.JournalType, &a.TransactionType, &a.TransactionStatus, &a.JournalStatus, &a.Currency, &a.DebitKobo, &a.CreditKobo, &a.CreatedAt, &a.PostedAt); err != nil {
			return ActivityPage{}, err
		}
		if !safeMoney(a.DebitKobo) || !safeMoney(a.CreditKobo) || a.Currency != "NGN" {
			return ActivityPage{}, ErrInvalidFinancialRecord
		}
		page.Entries = append(page.Entries, a)
	}
	if err = rows.Err(); err != nil {
		return ActivityPage{}, err
	}
	page.HasMore = len(page.Entries) > limit
	if page.HasMore {
		page.Entries = page.Entries[:limit]
	}
	return page, nil
}

func archiveInTx(ctx context.Context, tx pgx.Tx, owner, id string) (Wallet, error) {
	if !validID.MatchString(owner) || !validID.MatchString(id) {
		return Wallet{}, ErrNotFound
	}
	// Serialize against new or updated unresolved transactions (which do not yet
	// have a wallet FK). Other wallet writers synchronize through migration 12.
	if _, err := tx.Exec(ctx, `LOCK TABLE transactions IN SHARE ROW EXCLUSIVE MODE`); err != nil {
		return Wallet{}, err
	}
	w, err := scanWallet(tx.QueryRow(ctx, `SELECT `+columns+` FROM wallets WHERE user_id=$1::text::uuid AND id=$2::text::uuid FOR UPDATE`, owner, id))
	if err != nil {
		return Wallet{}, err
	}
	if w.Status == "archived" {
		return w, nil
	}
	w, err = scanWallet(tx.QueryRow(ctx, `UPDATE wallets SET status='archived',updated_at=now() WHERE user_id=$1::text::uuid AND id=$2::text::uuid RETURNING `+columns, owner, id))
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23514" && pgErr.ConstraintName == "wallet_archive_safe" {
		return Wallet{}, ErrArchiveBlocked
	}
	return w, err
}
func (s postgresStore) ArchiveWallet(ctx context.Context, owner, id string) (Wallet, error) {
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return Wallet{}, err
	}
	defer tx.Rollback(context.Background())
	w, err := archiveInTx(ctx, tx, owner, id)
	if err != nil {
		return Wallet{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Wallet{}, err
	}
	return w, nil
}
