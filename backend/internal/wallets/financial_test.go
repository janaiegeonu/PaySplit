package wallets

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func amount(n int64) *int64 { return &n }
func financialRecord() FinancialRecord {
	return FinancialRecord{OwnerID: userA, Wallet: Wallet{ID: walletID, Name: "Emergency", TargetAmountKobo: amount(50000000)}, Ledger: &LedgerSnapshot{OwnerID: userA, WalletID: walletID, Currency: "NGN", PostedBalanceKobo: 12500000, AvailableBalanceKobo: amount(10000000), TotalAllocatedKobo: amount(15000000), TotalMovedBackKobo: amount(2500000), PendingOutgoingKobo: amount(2500000)}}
}
func TestFinancialProgress(t *testing.T) {
	for _, tc := range []struct {
		balance, target, want int64
		reached               bool
	}{
		{0, 100, 0, false}, {25, 100, 2500, false}, {1, 3, 3333, false}, {100, 100, 10000, true}, {200, 100, 10000, true}, {MaxTargetKobo - 1, MaxTargetKobo, 9999, false}, {MaxTargetKobo, MaxTargetKobo, 10000, true},
	} {
		r := financialRecord()
		r.Wallet.TargetAmountKobo = amount(tc.target)
		r.Ledger.PostedBalanceKobo = tc.balance
		r.Ledger.AvailableBalanceKobo = nil
		got, err := BuildFinancialView(userA, walletID, r)
		if err != nil || got.TargetProgressBasisPoints == nil || *got.TargetProgressBasisPoints != tc.want || got.TargetReached == nil || *got.TargetReached != tc.reached {
			t.Fatalf("case %+v: got %+v, err %v", tc, got, err)
		}
	}
}
func TestFinancialAvailableDistinctFromPosted(t *testing.T) {
	r := financialRecord()
	got, err := BuildFinancialView(userA, walletID, r)
	if err != nil || got.BalanceStatus != "available_verified" || *got.PostedBalanceKobo != 12500000 || *got.AvailableBalanceKobo != 10000000 || *got.TargetProgressBasisPoints != 2500 || *got.TotalAllocatedKobo != 15000000 || *got.TotalMovedBackKobo != 2500000 || *got.PendingOutgoingKobo != 2500000 {
		t.Fatalf("got %+v, %v", got, err)
	}
	// Output must not expose internal owner or ledger account credentials.
	b, _ := json.Marshal(got)
	if strings.Contains(string(b), userA) || strings.Contains(string(b), "OwnerID") {
		t.Fatal("owner exposed")
	}
	*got.AvailableBalanceKobo = 0
	if *r.Ledger.AvailableBalanceKobo != 10000000 {
		t.Fatal("snapshot pointer aliased")
	}
}
func TestFinancialUnknownIsNotZero(t *testing.T) {
	r := financialRecord()
	r.Ledger = nil
	got, err := BuildFinancialView(userA, walletID, r)
	if err != nil || got.BalanceStatus != "ledger_not_linked" || got.PostedBalanceKobo != nil || got.AvailableBalanceKobo != nil || got.TargetProgressBasisPoints != nil {
		t.Fatalf("got %+v %v", got, err)
	}
	r = financialRecord()
	r.Ledger.PostedBalanceKobo = 0
	r.Ledger.AvailableBalanceKobo = nil
	r.Ledger.TotalAllocatedKobo = nil
	r.Ledger.TotalMovedBackKobo = nil
	r.Ledger.PendingOutgoingKobo = nil
	got, err = BuildFinancialView(userA, walletID, r)
	if err != nil || got.BalanceStatus != "posted_only" || got.PostedBalanceKobo == nil || *got.PostedBalanceKobo != 0 || got.AvailableBalanceKobo != nil || got.TotalAllocatedKobo != nil || got.PendingOutgoingKobo != nil || *got.TargetProgressBasisPoints != 0 {
		t.Fatalf("got %+v %v", got, err)
	}
	r.Wallet.TargetAmountKobo = nil
	got, err = BuildFinancialView(userA, walletID, r)
	if err != nil || got.TargetProgressBasisPoints != nil || got.TargetReached != nil {
		t.Fatal("target absent but progress returned")
	}
}
func TestFinancialRejectsInvalidEvidence(t *testing.T) {
	for name, mutate := range map[string]func(*FinancialRecord){
		"foreign wallet owner":     func(r *FinancialRecord) { r.OwnerID = userB },
		"foreign wallet":           func(r *FinancialRecord) { r.Wallet.ID = userB },
		"foreign ledger owner":     func(r *FinancialRecord) { r.Ledger.OwnerID = userB },
		"foreign ledger wallet":    func(r *FinancialRecord) { r.Ledger.WalletID = userB },
		"currency":                 func(r *FinancialRecord) { r.Ledger.Currency = "USD" },
		"negative posted":          func(r *FinancialRecord) { r.Ledger.PostedBalanceKobo = -1 },
		"too large":                func(r *FinancialRecord) { r.Ledger.PostedBalanceKobo = MaxTargetKobo + 1 },
		"negative available":       func(r *FinancialRecord) { r.Ledger.AvailableBalanceKobo = amount(-1) },
		"available exceeds posted": func(r *FinancialRecord) { r.Ledger.AvailableBalanceKobo = amount(r.Ledger.PostedBalanceKobo + 1) },
		"negative total":           func(r *FinancialRecord) { r.Ledger.TotalMovedBackKobo = amount(-1) },
		"negative pending":         func(r *FinancialRecord) { r.Ledger.PendingOutgoingKobo = amount(-1) },
		"zero target":              func(r *FinancialRecord) { r.Wallet.TargetAmountKobo = amount(0) },
	} {
		t.Run(name, func(t *testing.T) {
			r := financialRecord()
			mutate(&r)
			if _, err := BuildFinancialView(userA, walletID, r); err == nil {
				t.Fatal("invalid evidence accepted")
			}
		})
	}
}

type fakeFinancialReader struct {
	record    FinancialRecord
	err       error
	owner, id string
	calls     int
}

func (f *fakeFinancialReader) ReadWalletFinancials(_ context.Context, owner, id string) (FinancialRecord, error) {
	f.owner, f.id = owner, id
	f.calls++
	return f.record, f.err
}
func TestFinancialReaderBoundary(t *testing.T) {
	f := &fakeFinancialReader{record: financialRecord()}
	if _, err := ReadFinancialView(context.Background(), f, userA, walletID); err != nil || f.owner != userA || f.id != walletID || f.calls != 1 {
		t.Fatal("reader scope incorrect", err)
	}
	if _, err := ReadFinancialView(context.Background(), f, "invalid", walletID); !errors.Is(err, ErrNotFound) || f.calls != 1 {
		t.Fatal("invalid request reached reader")
	}
	f.record.OwnerID = userB
	if _, err := ReadFinancialView(context.Background(), f, userA, walletID); !errors.Is(err, ErrNotFound) {
		t.Fatal("foreign record accepted")
	}
	f.err = errors.New("database unavailable")
	if _, err := ReadFinancialView(context.Background(), f, userA, walletID); !errors.Is(err, f.err) {
		t.Fatal("database error concealed")
	}
}
