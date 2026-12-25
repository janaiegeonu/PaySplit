package main

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/janaiegeonu/PaySplit/backend/internal/salarypayments"
	"golang.org/x/crypto/bcrypt"
)

func main() {
	ctx := context.Background()

	cfg, err := pgxpool.ParseConfig(os.Getenv("DATABASE_URL"))

	if err != nil ||
		!salarypayments.AllowedEnvironment(os.Getenv("APP_ENV")) ||
		!salarypayments.AllowedDatabase(
			cfg.ConnConfig.Host,
			cfg.ConnConfig.Database,
		) || cfg.ConnConfig.Database != "paysplit_dev" {
		panic("Local development database required")
	}

	for _, f := range cfg.ConnConfig.Fallbacks {
		if !salarypayments.AllowedDatabase(f.Host, cfg.ConnConfig.Database) {
			panic("Unsafe database fallback")
		}
	}

	password, err := bufio.NewReader(os.Stdin).ReadString('\n')
	password = strings.TrimSuffix(password, "\n")

	if err != nil || len(password) < 8 || len(password) > 72 {
		panic("Password must contain 8-72 bytes")
	}

	hash, err := bcrypt.GenerateFromPassword(
		[]byte(password), 12,
	)
	if err != nil {
		panic("Password hashing failed")
	}

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		panic("Database connection failed")
	}
	defer pool.Close()

	tx, err := pool.Begin(ctx)
	if err != nil {
		panic("Transaction failed")
	}
	defer tx.Rollback(ctx)

	var id string

	err = tx.QueryRow(ctx, `
        UPDATE admin_accounts
        SET password_hash = $1
        WHERE email = $2 AND status = 'active'
        RETURNING id::text
    `, string(hash), "egeonujanai@gmail.com").Scan(&id)

	if err != nil {
		panic("Active administrator account not found or update failed")
	}

	_, err = tx.Exec(ctx, `
        UPDATE admin_sessions
        SET revoked_at = NOW()
        WHERE admin_id = $1::uuid
        AND revoked_at IS NULL
    `, id)

	if err != nil {
		panic("Session revocation failed")
	}

	_, err = tx.Exec(ctx, `
        INSERT INTO audit_logs
        (actor_type, action, entity_type, entity_id)
        VALUES (
            'system',
            'local_admin_password_reset',
            'admin_account',
            $1::uuid
        )
    `, id)

	if err != nil {
		panic("Audit recording failed")
	}

	if err = tx.Commit(ctx); err != nil {
		panic("Password reset commit failed")
	}

	fmt.Println("Administrator password successfully reset.")
	fmt.Println("Email: egeonujanai@gmail.com")
}
