package main

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/janaiegeonu/PaySplit/backend/internal/paystackcheck"
	"os"
)

func main() {
	r, e := paystackcheck.Probe(context.Background(), os.Getenv("PAYSTACK_SECRET_KEY"))
	_ = json.NewEncoder(os.Stdout).Encode(r)
	if e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
	fmt.Println("Read-only probe completed; virtual account creation and payment execution are NOT verified.")
}
