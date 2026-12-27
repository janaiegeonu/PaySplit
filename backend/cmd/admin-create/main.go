// Explicit local or dedicated hosted assessment operator command. Password is read from stdin, never argv.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/janaiegeonu/PaySplit/backend/internal/admin"
	"github.com/janaiegeonu/PaySplit/backend/internal/platform/hostedassessment"
	"github.com/janaiegeonu/PaySplit/backend/internal/salarypayments"
	"io"
	"net/url"
	"os"
	"strings"
	"time"
)

func run() error {
	email := flag.String("email", "", "admin email")
	first := flag.String("first-name", "", "first name")
	last := flag.String("last-name", "", "last name")
	confirm := flag.Bool("confirm-local", false, "confirm local observer creation")
	hosted := flag.Bool("confirm-hosted", false, "confirm dedicated hosted assessment observer creation")
	reset := flag.Bool("reset-existing", false, "reset an existing active hosted observer password and revoke sessions")
	permitPayins := flag.Bool("allow-hosted-payins", false, "grant only this new hosted administrator sandbox pay-in permission")
	permission := flag.String("set-hosted-payin-permission", "", "enable or disable sandbox pay-ins for an existing hosted admin; reads current password from stdin")
	flag.Parse()
	if *permission != "" && (!*hosted || *reset || *permitPayins || (*permission != "enable" && *permission != "disable")) {
		return fmt.Errorf("Choose a single hosted permission operation: enable or disable")
	}
	if *reset && (!*hosted || *permitPayins) {
		return fmt.Errorf("Password reset requires confirm-hosted and cannot change pay-in permissions")
	}
	if *permitPayins && !*hosted {
		return fmt.Errorf("Hosted pay-in permission requires confirm-hosted")
	}
	env := os.Getenv("APP_ENV")
	if *hosted == *confirm {
		return fmt.Errorf("Choose exactly one explicit environment confirmation")
	}
	raw := os.Getenv("DATABASE_URL")
	if *hosted {
		if env != "hosted_customer" || strings.ToLower(strings.TrimSpace(*email)) != os.Getenv("HOSTED_ADMIN_EMAIL") {
			return fmt.Errorf("Hosted environment or configured admin email mismatch")
		}
		raw = os.Getenv("HOSTED_CUSTOMER_DATABASE_URL")
		u, err := url.Parse(raw)
		if err != nil || u == nil || u.User == nil || u.Fragment != "" || u.Path != "/paysplit_assessment" || (u.Scheme != "postgres" && u.Scheme != "postgresql") {
			return fmt.Errorf("Dedicated assessment database URL required")
		}
		u.RawQuery = "sslmode=verify-full"
		raw = u.String()
	} else if !salarypayments.AllowedEnvironment(env) {
		return fmt.Errorf("Invalid local environment")
	}
	if raw == "" {
		return fmt.Errorf("Database URL missing")
	}
	cfg, e := pgxpool.ParseConfig(raw)
	if e != nil {
		return fmt.Errorf("Database configuration invalid")
	}
	if !*hosted {
		if !salarypayments.AllowedDatabase(cfg.ConnConfig.Host, cfg.ConnConfig.Database) {
			return fmt.Errorf("Database not local")
		}
		for _, f := range cfg.ConnConfig.Fallbacks {
			if !salarypayments.AllowedDatabase(f.Host, cfg.ConnConfig.Database) {
				return fmt.Errorf("Database fallback not allowed")
			}
		}
	}
	p, e := bufio.NewReader(io.LimitReader(os.Stdin, 74)).ReadString('\n')
	if e != nil || !admin.ValidPassword(strings.TrimSuffix(p, "\n")) {
		return fmt.Errorf("Password must contain at least 8 characters and at most 72 UTF-8 bytes, with no control characters")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, e := pgxpool.NewWithConfig(ctx, cfg)
	if e != nil {
		return e
	}
	defer pool.Close()
	if *hosted && !hostedassessment.Allowed(pool, env) {
		return fmt.Errorf("Hosted administrator requires a direct dedicated Neon assessment database with verified TLS")
	}
	var a admin.Identity
	if *permission != "" {
		a, e = admin.SetHostedPayinPermission(ctx, pool, env, strings.ToLower(strings.TrimSpace(*email)), strings.TrimSuffix(p, "\n"), *permission == "enable")
	} else if *reset {
		a, e = admin.ResetHostedPassword(ctx, pool, env, strings.ToLower(strings.TrimSpace(*email)), strings.TrimSuffix(p, "\n"))
	} else if *hosted {
		a, e = admin.CreateHostedAccount(ctx, pool, env, strings.ToLower(strings.TrimSpace(*email)), strings.TrimSpace(*first), strings.TrimSpace(*last), strings.TrimSuffix(p, "\n"), *permitPayins)
	} else {
		a, e = admin.CreateAccount(ctx, pool, env, strings.ToLower(strings.TrimSpace(*email)), strings.TrimSpace(*first), strings.TrimSpace(*last), strings.TrimSuffix(p, "\n"))
	}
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
