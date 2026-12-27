package salarypayments

import (
	"context"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// ReadRecordedAdminSplit shares the validated customer history projection.
// Caller must authenticate the administrator and resolve the owner from the DB.
func ReadRecordedAdminSplit(ctx context.Context, tx pgx.Tx, owner, execution uuid.UUID) (SplitResult, error) {
	return readSplit(ctx, tx, owner, execution)
}
