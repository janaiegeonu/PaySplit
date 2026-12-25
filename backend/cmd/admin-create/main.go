// Local-only operator command. Password is read from stdin, never argv.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/janaiegeonu/PaySplit/backend/internal/admin"
	"github.com/janaiegeonu/PaySplit/backend/internal/salarypayments"
	"io"
	"os"
	"strings"
	"time"
)

func run() error {
	email := flag.String("email", "", "admin email")
	first := flag.String("first-name", "", "first name")
	last := flag.String("last-name", "", "last name")
	confirm := flag.Bool("confirm-local", false, "confirm local observer creation")
	flag.Parse()
	env := os.Getenv("APP_ENV")
	if !*confirm || !salarypayments.AllowedEnvironment(env) {
		return fmt.Errorf("Invalid APP_ENV or missing confirm-local flag")
	}
	cfg, e := pgxpool.ParseConfig(os.Getenv("DATABASE_URL"))
	if e != nil || !salarypayments.AllowedDatabase(cfg.ConnConfig.Host, cfg.ConnConfig.Database) {
		return fmt.Errorf("Database configuration is invalid or not local")
	}
	for _, f := range cfg.ConnConfig.Fallbacks {
		if !salarypayments.AllowedDatabase(f.Host, cfg.ConnConfig.Database) {
			return fmt.Errorf("Database fallback configuration is not allowed")
		}
	}
	if os.Getenv("DATABASE_URL") == "" {
		return fmt.Errorf("DATABASE_URL is missing")
	}
	p, e := bufio.NewReader(io.LimitReader(os.Stdin, 74)).ReadString('\n')
	if e != nil || !admin.ValidPassword(strings.TrimSuffix(p, "\n")) {
		return fmt.Errorf("Password input failed validation")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, e := pgxpool.NewWithConfig(ctx, cfg)
	if e != nil {
		return e
	}
	defer pool.Close()
	a, e := admin.CreateAccount(ctx, pool, env, strings.ToLower(strings.TrimSpace(*email)), strings.TrimSpace(*first), strings.TrimSpace(*last), strings.TrimSuffix(p, "\n"))
	if e != nil {
		return e
	}
	return json.NewEncoder(os.Stdout).Encode(a)
}
func main() {
	if e := run(); e != nil {
		fmt.Fprintf(os.Stderr, "Admin creation failed: %T\n", e)
		if !strings.Contains(e.Error(), "://") {
			fmt.Fprintln(os.Stderr, e.Error())
		}
		os.Exit(1)
	}
}
