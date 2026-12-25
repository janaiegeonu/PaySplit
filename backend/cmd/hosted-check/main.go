// Infrastructure-only entry point. Does not import the application handlers.
package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	if os.Getenv("APP_ENV") != "hosted_check" {
		log.Fatal("APP_ENV must be hosted_check for this entry point")
	}
	uri, e := normalizeURI(os.Getenv("HOSTED_CHECK_DATABASE_URL"))
	if e != nil {
		log.Fatal("Invalid hosted check database configuration")
	}
	cfg, e := pgxpool.ParseConfig(uri)
	if e != nil {
		log.Fatal("Cannot parse hosted database configuration")
	}
	c := cfg.ConnConfig
	if c.Database != assessmentDB || !neonHost.MatchString(c.Host) || c.Port != 5432 || c.TLSConfig == nil || c.TLSConfig.InsecureSkipVerify || c.TLSConfig.ServerName != c.Host || len(c.Fallbacks) != 0 {
		log.Fatal("Hosted database TLS or endpoint configuration refused")
	}
	cfg.MaxConns = 2
	cfg.MinConns = 0
	cfg.MaxConnIdleTime = 30 * time.Second
	c.ConnectTimeout = 3 * time.Second
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	pool, e := pgxpool.NewWithConfig(ctx, cfg)
	cancel()
	if e != nil {
		log.Fatal("Cannot create hosted database pool")
	}
	defer pool.Close()
	check := func(ctx context.Context) error {
		tx, e := pool.Begin(ctx)
		if e != nil {
			return e
		}
		defer func() {
			rctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			_ = tx.Rollback(rctx)
		}()
		if _, e = tx.Exec(ctx, "SET TRANSACTION READ ONLY"); e != nil {
			return e
		}
		var name string
		var version int64
		e = tx.QueryRow(ctx, `SELECT current_database(), COALESCE(MAX(version_id),0) FROM public.goose_db_version WHERE is_applied`).Scan(&name, &version)
		if e != nil || name != assessmentDB || version != assessmentVersion {
			return errors.New("schema readiness check failed")
		}
		return tx.Commit(ctx)
	}
	port, e := listenPort(os.Getenv("PORT"))
	if e != nil {
		log.Fatal("Invalid PORT")
	}
	srv := &http.Server{Addr: "0.0.0.0:" + port, Handler: hostedHandler(check), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 8 * time.Second, WriteTimeout: 8 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 8192}
	log.Print("PaySplit infrastructure-only check listening; application routes disabled")
	if e = srv.ListenAndServe(); e != nil && !errors.Is(e, http.ErrServerClosed) {
		log.Fatal("Hosted check server stopped")
	}
}
