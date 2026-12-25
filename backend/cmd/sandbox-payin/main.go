// Local development operator command. Never deploy as an HTTP handler.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/janaiegeonu/PaySplit/backend/internal/salarypayments"
)

func run() error {
	user := flag.String("user", "", "target user UUID (not public ID)")
	ref := flag.String("reference", "", "unique sim- reference; reuse on retry")
	amount := flag.Int64("amount-kobo", 0, "synthetic amount in kobo")
	confirm := flag.Bool("confirm-synthetic", false, "explicitly confirm this is NOT real money")
	receiptOnly := flag.Bool("receipt-only", false, "record receipt without dispatching the local automatic split")
	flag.Parse()
	env := os.Getenv("APP_ENV")
	if !*confirm || os.Getenv("ENABLE_LOCAL_SANDBOX_PAYIN") != "1" || !salarypayments.AllowedEnvironment(env) {
		return salarypayments.ErrUnsafeEnvironment
	}
	id, e := uuid.Parse(*user)
	if e != nil || id == uuid.Nil || salarypayments.Validate(*ref, *amount) != nil {
		return salarypayments.ErrInvalid
	}
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		return salarypayments.ErrUnsafeEnvironment
	}
	cfg, e := pgxpool.ParseConfig(dsn)
	if e != nil {
		return salarypayments.ErrUnsafeEnvironment
	}
	if !salarypayments.AllowedDatabase(cfg.ConnConfig.Host, cfg.ConnConfig.Database) {
		return salarypayments.ErrUnsafeEnvironment
	}
	for _, f := range cfg.ConnConfig.Fallbacks {
		if !salarypayments.AllowedDatabase(f.Host, cfg.ConnConfig.Database) {
			return salarypayments.ErrUnsafeEnvironment
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	pool, e := pgxpool.NewWithConfig(ctx, cfg)
	if e != nil {
		return fmt.Errorf("database unavailable")
	}
	defer pool.Close()
	receipt, e := salarypayments.PostSyntheticReceipt(ctx, pool, env, id, *ref, *amount)
	if e != nil {
		return e
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if *receiptOnly {
		return enc.Encode(receipt)
	}
	payment, e := uuid.Parse(receipt.ID)
	if e != nil {
		return fmt.Errorf("receipt recorded; invalid payment ID")
	}
	result, e := salarypayments.RunSyntheticSplit(ctx, pool, env, id, payment)
	if e != nil {
		_ = enc.Encode(map[string]any{"receipt": receipt, "split": nil, "splitStatus": "unconfirmed", "retrySameReference": true})
		return fmt.Errorf("receipt recorded; split not confirmed; retry SAME reference: %w", e)
	}
	return enc.Encode(map[string]any{"receipt": receipt, "split": result})
}
func main() {
	if e := run(); e != nil {
		fmt.Fprintln(os.Stderr, "Synthetic pay-in rejected or incomplete:", e)
		os.Exit(1)
	}
}
