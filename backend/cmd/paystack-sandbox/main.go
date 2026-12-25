package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"github.com/janaiegeonu/PaySplit/backend/internal/paystacksandbox"
	"os"
	"time"
)

func run() error {
	action := flag.String("action", "", "create, fetch, verify")
	customer := flag.String("customer", "", "existing Paystack test customer code")
	id := flag.Uint64("account-id", 0, "Paystack dedicated account ID")
	ref := flag.String("reference", "", "test transaction reference")
	amount := flag.Int64("amount-kobo", 0, "expected positive amount in kobo")
	confirm := flag.Bool("confirm-test-create", false, "explicitly authorize a test account creation")
	flag.Parse()
	c, e := paystacksandbox.New(os.Getenv("PAYSTACK_SECRET_KEY"))
	if e != nil {
		return e
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	var result any
	switch *action {
	case "create":
		result, e = c.CreateAccount(ctx, *customer, *confirm)
	case "fetch":
		result, e = c.FetchAccount(ctx, *id, *customer)
	case "verify":
		result, e = c.Verify(ctx, *id, *customer, *ref, *amount)
	default:
		return fmt.Errorf("choose -action create, fetch or verify")
	}
	if e != nil {
		return e
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(result)
}
func main() {
	if e := run(); e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}
