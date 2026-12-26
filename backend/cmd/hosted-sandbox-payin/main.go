package main

import (
	"context"
	"flag"
	"fmt"
	"github.com/janaiegeonu/PaySplit/backend/internal/flutterwavesandbox"
	"log"
	"os"
	"strings"
	"time"
)

func main() {
	ref := flag.String("provider-ref", "", "Flutterwave mock account reference from hosted binding")
	amount := flag.Int64("amount-kobo", 0, "sandbox gross amount in kobo (max 50000000)")
	confirm := flag.Bool("confirm-synthetic", false, "confirm one test-only provider request")
	flag.Parse()
	if !*confirm || !strings.HasPrefix(*ref, "MockFLWRef-") || *amount < 1 || *amount > 50000000 {
		log.Fatal("explicit synthetic confirmation, mock reference and valid amount required")
	}
	c, e := flutterwavesandbox.New(os.Getenv("FLUTTERWAVE_SECRET_KEY"))
	if e != nil {
		log.Fatal("Flutterwave V3 test key required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	charge, e := c.SimulateSalary(ctx, *ref, *amount)
	if e != nil {
		log.Fatal("Provider result not confirmed. Check Flutterwave test transactions before any new request; do not automatically retry.")
	}
	fmt.Printf("Test provider returned charge ID %d; this is not a ledger credit. Wait for verified webhook and check PaySplit history.\n", charge.ID)
}
