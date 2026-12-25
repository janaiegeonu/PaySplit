package wallets

import (
	"context"
	"errors"
	"math/big"
	"strings"
)

var ErrInvalidFinancialRecord = errors.New("invalid wallet financial record")

// LedgerSnapshot contains only values obtained from authoritative records.
// Nil optional amounts mean unavailable evidence, never an assumed zero.
// The adapter must verify the ledger account belongs to this wallet and owner.
type LedgerSnapshot struct {
	OwnerID              string
	WalletID             string
	Currency             string
	PostedBalanceKobo    int64
	AvailableBalanceKobo *int64
	TotalAllocatedKobo   *int64
	TotalMovedBackKobo   *int64
	PendingOutgoingKobo  *int64
}

// FinancialRecord must be read with one consistent database snapshot. A nil
// Ledger means no verified wallet-to-ledger account association exists yet.
type FinancialRecord struct {
	OwnerID string
	Wallet  Wallet
	Ledger  *LedgerSnapshot
}

// FinancialReader is the read-only adapter boundary. Implement it using the
// existing ledger's account associations and authoritative posting state.
// It must scope the query to ownerID and walletID, and return ErrNotFound
// for inaccessible wallets. Do not create accounts or ledger entries here.
type FinancialReader interface {
	ReadWalletFinancials(ctx context.Context, ownerID, walletID string) (FinancialRecord, error)
}

type FinancialView struct {
	Wallet
	PostedBalanceKobo         *int64 `json:"postedBalanceKobo"`
	TotalAllocatedKobo        *int64 `json:"totalAllocatedKobo"`
	TotalMovedBackKobo        *int64 `json:"totalMovedBackKobo"`
	PendingOutgoingKobo       *int64 `json:"pendingOutgoingKobo"`
	TargetProgressBasisPoints *int64 `json:"targetProgressBasisPoints"`
	TargetReached             *bool  `json:"targetReached"`
}

func safeMoney(n int64) bool { return n >= 0 && n <= MaxTargetKobo }
func copyMoney(n *int64) *int64 {
	if n == nil {
		return nil
	}
	v := *n
	return &v
}
func sameID(a, b string) bool {
	return validID.MatchString(a) && validID.MatchString(b) && strings.EqualFold(a, b)
}

// targetProgress returns a capped display percentage in basis points, rounded
// down. 2500 means 25.00%. The target itself never changes available funds.
// big.Int prevents overflow near the JavaScript-safe integer limit.
func targetProgress(balance, target int64) (int64, bool) {
	if balance >= target {
		return 10000, true
	}
	n := new(big.Int).Mul(big.NewInt(balance), big.NewInt(10000))
	n.Quo(n, big.NewInt(target))
	return n.Int64(), false
}

// BuildFinancialView fails closed on inconsistent or invalid evidence. The
// existing configuration response stays unchanged until a real adapter is wired.
func BuildFinancialView(ownerID, walletID string, record FinancialRecord) (FinancialView, error) {
	if !sameID(ownerID, record.OwnerID) || !sameID(walletID, record.Wallet.ID) {
		return FinancialView{}, ErrNotFound
	}
	w := record.Wallet.response()
	if w.TargetAmountKobo != nil && (*w.TargetAmountKobo <= 0 || !safeMoney(*w.TargetAmountKobo)) {
		return FinancialView{}, ErrInvalidFinancialRecord
	}
	w.TargetAmountKobo = copyMoney(w.TargetAmountKobo)
	view := FinancialView{Wallet: w}
	s := record.Ledger
	if s == nil {
		view.BalanceStatus = "ledger_not_linked"
		return view, nil
	}
	if !sameID(ownerID, s.OwnerID) || !sameID(walletID, s.WalletID) || s.Currency != "NGN" || !safeMoney(s.PostedBalanceKobo) {
		return FinancialView{}, ErrInvalidFinancialRecord
	}
	for _, n := range []*int64{s.AvailableBalanceKobo, s.TotalAllocatedKobo, s.TotalMovedBackKobo, s.PendingOutgoingKobo} {
		if n != nil && !safeMoney(*n) {
			return FinancialView{}, ErrInvalidFinancialRecord
		}
	}
	if s.AvailableBalanceKobo != nil && *s.AvailableBalanceKobo > s.PostedBalanceKobo {
		return FinancialView{}, ErrInvalidFinancialRecord
	}
	posted := s.PostedBalanceKobo
	view.PostedBalanceKobo = &posted
	view.AvailableBalanceKobo = copyMoney(s.AvailableBalanceKobo)
	view.TotalAllocatedKobo = copyMoney(s.TotalAllocatedKobo)
	view.TotalMovedBackKobo = copyMoney(s.TotalMovedBackKobo)
	view.PendingOutgoingKobo = copyMoney(s.PendingOutgoingKobo)
	view.BalanceStatus = "posted_only"
	if view.AvailableBalanceKobo != nil {
		view.BalanceStatus = "available_verified"
	}
	if w.TargetAmountKobo != nil {
		progress, reached := targetProgress(posted, *w.TargetAmountKobo)
		view.TargetProgressBasisPoints, view.TargetReached = &progress, &reached
	}
	return view, nil
}

// ReadFinancialView provides the service boundary for the future database
// adapter and authenticated handler. Never accept ownerID from request JSON.
func ReadFinancialView(ctx context.Context, reader FinancialReader, ownerID, walletID string) (FinancialView, error) {
	if reader == nil {
		return FinancialView{}, ErrInvalidFinancialRecord
	}
	if !validID.MatchString(ownerID) || !validID.MatchString(walletID) {
		return FinancialView{}, ErrNotFound
	}
	record, err := reader.ReadWalletFinancials(ctx, ownerID, walletID)
	if err != nil {
		return FinancialView{}, err
	}
	return BuildFinancialView(ownerID, walletID, record)
}
