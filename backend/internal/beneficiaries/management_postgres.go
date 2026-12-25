package beneficiaries

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func (s postgresStore) UpdateMetadata(ctx context.Context, owner, id string, in MetadataInput) (Beneficiary, error) {
	if !uuidPattern.MatchString(owner) || !uuidPattern.MatchString(id) {
		return Beneficiary{}, ErrNotFound
	}
	return scan(s.pool.QueryRow(ctx, `UPDATE beneficiaries SET name=$3,category=$4,payment_narration=$5,updated_at=now() WHERE user_id=$1::text::uuid AND id=$2::text::uuid AND status='active' RETURNING `+columns, owner, id, in.Name, in.Category, in.Narration))
}
func archiveBeneficiaryInTx(ctx context.Context, tx pgx.Tx, owner, id string) (Beneficiary, error) {
	if !uuidPattern.MatchString(owner) || !uuidPattern.MatchString(id) {
		return Beneficiary{}, ErrNotFound
	}
	// Transactions have no beneficiary FK yet. Conservatively serialize unresolved activity checks.
	if _, err := tx.Exec(ctx, `LOCK TABLE transactions IN SHARE ROW EXCLUSIVE MODE`); err != nil {
		return Beneficiary{}, err
	}
	b, err := scan(tx.QueryRow(ctx, `SELECT `+columns+` FROM beneficiaries WHERE user_id=$1::text::uuid AND id=$2::text::uuid FOR UPDATE`, owner, id))
	if err != nil || b.Status == "archived" {
		return b, err
	}
	b, err = scan(tx.QueryRow(ctx, `UPDATE beneficiaries SET status='archived',updated_at=now() WHERE user_id=$1::text::uuid AND id=$2::text::uuid RETURNING `+columns, owner, id))
	var pe *pgconn.PgError
	if errors.As(err, &pe) && pe.Code == "23514" && pe.ConstraintName == "beneficiary_archive_safe" {
		return Beneficiary{}, ErrArchiveBlocked
	}
	return b, err
}
func (s postgresStore) ArchiveBeneficiary(ctx context.Context, owner, id string) (Beneficiary, error) {
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return Beneficiary{}, err
	}
	defer tx.Rollback(context.Background())
	b, err := archiveBeneficiaryInTx(ctx, tx, owner, id)
	if err != nil {
		return Beneficiary{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Beneficiary{}, err
	}
	return b, nil
}
func (s postgresStore) BeneficiaryActivity(ctx context.Context, owner, id string, limit, offset int) (ActivityPage, error) {
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return ActivityPage{}, err
	}
	defer tx.Rollback(context.Background())
	page, err := readBeneficiaryActivity(ctx, tx, owner, id, limit, offset)
	if err != nil {
		return ActivityPage{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return ActivityPage{}, err
	}
	return page, nil
}
func readBeneficiaryActivity(ctx context.Context, tx pgx.Tx, owner, id string, limit, offset int) (ActivityPage, error) {
	if !uuidPattern.MatchString(owner) || !uuidPattern.MatchString(id) {
		return ActivityPage{}, ErrNotFound
	}
	if limit < 1 || limit > 100 || offset < 0 || offset > 10000 {
		return ActivityPage{}, errors.New("invalid pagination")
	}
	page := ActivityPage{Limit: limit, Offset: offset, Scope: "split_allocations_only", Entries: []ActivityEntry{}}
	err := tx.QueryRow(ctx, `SELECT id::text FROM beneficiaries WHERE user_id=$1::text::uuid AND id=$2::text::uuid`, owner, id).Scan(&page.BeneficiaryID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ActivityPage{}, ErrNotFound
	}
	if err != nil {
		return ActivityPage{}, err
	}
	var rule LinkedRule
	err = tx.QueryRow(ctx, `SELECT id::text,name,status,allocation_type,fixed_amount_kobo,percentage_basis_points,priority FROM split_rules WHERE user_id=$1::text::uuid AND beneficiary_id=$2::text::uuid AND destination_type='beneficiary' AND status<>'deleted'`, owner, id).Scan(&rule.ID, &rule.Name, &rule.Status, &rule.AllocationType, &rule.FixedAmountKobo, &rule.PercentageBasisPoints, &rule.Priority)
	if err == nil {
		page.LinkedSplitRule = &rule
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return ActivityPage{}, err
	}
	rows, err := tx.Query(ctx, `SELECT a.id::text,a.rule_name_snapshot,a.status,a.requested_amount_kobo,a.allocated_amount_kobo,t.id::text,t.reference,t.status,t.currency_code::text,a.created_at FROM split_allocations a LEFT JOIN transactions t ON t.id=a.transaction_id AND t.user_id=a.user_id WHERE a.user_id=$1::text::uuid AND a.destination_type_snapshot='beneficiary' AND a.destination_id_snapshot=$2::text::uuid ORDER BY a.created_at DESC,a.id DESC LIMIT $3 OFFSET $4`, owner, id, limit+1, offset)
	if err != nil {
		return ActivityPage{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var a ActivityEntry
		if err = rows.Scan(&a.ID, &a.RuleName, &a.Status, &a.RequestedKobo, &a.AllocatedKobo, &a.TransactionID, &a.TransactionReference, &a.TransactionStatus, &a.Currency, &a.CreatedAt); err != nil {
			return ActivityPage{}, err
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
