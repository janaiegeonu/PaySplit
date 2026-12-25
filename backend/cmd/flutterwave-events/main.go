package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"time"

	fw "github.com/janaiegeonu/PaySplit/backend/internal/flutterwavesandbox"
)

func run() error {
	action := flag.String("action", "", "verify-charge, verify-transfer, serve, reconcile")
	id := flag.Int64("id", 0, "provider transaction ID")
	ref := flag.String("reference", "", "expected reference")
	acct := flag.String("account", "", "expected test account number")
	bank := flag.String("bank", "", "expected test bank code (transfer)")
	amount := flag.Int64("amount-kobo", 0, "expected gross amount in kobo")
	dir := flag.String("inbox", "", "private local evidence directory (required for serve/reconcile)")
	flag.Parse()
	env := os.Getenv("APP_ENV")
	if env != "local" && env != "development" && env != "test" {
		return errors.New("local development environment required")
	}
	c, e := fw.New(os.Getenv("FLUTTERWAVE_SECRET_KEY"))
	if e != nil {
		return e
	}
	i := fw.Inbox{Dir: *dir, Secret: os.Getenv("FLUTTERWAVE_WEBHOOK_SECRET")}
	ctx := context.Background()
	enc := json.NewEncoder(os.Stdout)
	switch *action {
	case "verify-charge":
		p, e := c.Charge(ctx, *id)
		if e != nil {
			return e
		}
		v, e := p.Match(*ref, *acct, *amount)
		if e != nil {
			return e
		}
		return enc.Encode(v)
	case "verify-transfer":
		p, e := c.Transfer(ctx, *id)
		if e != nil {
			return e
		}
		v, e := p.Match(*ref, *bank, *acct, *amount)
		if e != nil {
			return e
		}
		return enc.Encode(v)
	case "serve":
		if e := i.Init(); e != nil {
			return e
		}
		m := http.NewServeMux()
		m.Handle("/webhooks/flutterwave", i)
		s := http.Server{Addr: "127.0.0.1:8091", Handler: m, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 10 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 8192}
		fmt.Println("Local webhook inbox listening on 127.0.0.1:8091; no ledger writes")
		return s.ListenAndServe()
	case "reconcile":
		events, e := i.Events()
		if e != nil {
			return e
		}
		failed := 0
		for _, ev := range events {
			var v fw.Evidence
			var err error
			if ev.Kind == "charge" {
				p, x := c.Charge(ctx, ev.ID)
				err = x
				if err == nil {
					v, err = p.Evidence()
				}
			} else {
				p, x := c.Transfer(ctx, ev.ID)
				err = x
				if err == nil {
					v, err = p.Evidence()
				}
			}
			if err == nil {
				err = i.SaveEvidence(v)
			}
			if err != nil {
				failed++
				fmt.Fprintf(os.Stderr, "%s %d: %s\n", ev.Kind, ev.ID, err)
				continue
			}
			if err = enc.Encode(v); err != nil {
				return err
			}
		}
		if failed > 0 {
			return fmt.Errorf("%d event(s) not verified; retained for reconciliation", failed)
		}
		return nil
	default:
		return errors.New("choose -action verify-charge, verify-transfer, serve or reconcile")
	}
}
func main() {
	if e := run(); e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}
