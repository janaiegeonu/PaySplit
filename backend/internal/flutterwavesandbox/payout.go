package flutterwavesandbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// Only documented Access Bank sandbox fixtures, not arbitrary recipient accounts.
func PayoutFixture(bank, acct string) bool {
	return bank == "044" && (acct == "0690000032" || acct == "0690000033")
}
func PayoutReference(id, acct string) string {
	suffix := "_PMCKDU_1"
	if acct == "0690000033" {
		suffix = "_PMCK_ST_FDU_1"
	}
	return "ps-flw-" + id + suffix
}
func (c *Client) ResolvePayoutFixture(ctx context.Context, bank, acct string) (string, error) {
	if !PayoutFixture(bank, acct) {
		return "", errors.New("unsupported sandbox fixture")
	}
	var v struct {
		Account string `json:"account_number"`
		Name    string `json:"account_name"`
	}
	e := c.post(ctx, "/accounts/resolve", map[string]string{"account_bank": bank, "account_number": acct}, &v)
	if e != nil {
		return "", e
	}
	if v.Account != acct || strings.TrimSpace(v.Name) == "" || len(v.Name) > 160 {
		return "", errors.New("invalid resolution")
	}
	return v.Name, nil
}
func (c *Client) CreatePayout(ctx context.Context, ref, bank, acct string, amount int64) (Transfer, error) {
	var p Transfer
	if !PayoutFixture(bank, acct) || !reference.MatchString(ref) || !strings.HasPrefix(ref, "ps-flw-") || amount <= 0 || amount > 1000000000 {
		return p, errors.New("invalid sandbox payout")
	}
	e := c.post(ctx, "/transfers", map[string]any{"account_bank": bank, "account_number": acct, "amount": json.Number(fmt.Sprintf("%d.%02d", amount/100, amount%100)), "currency": "NGN", "debit_currency": "NGN", "reference": ref, "narration": "PaySplit sandbox beneficiary allocation"}, &p)
	if e != nil {
		return p, e
	}
	_, e = p.Match(ref, bank, acct, amount)
	return p, e
}

// Fee endpoint accepts integer naira; round up for a conservative quote.
func (c *Client) PayoutFee(ctx context.Context, amount int64) (int64, error) {
	if amount <= 0 || amount > 1000000000 {
		return 0, errors.New("invalid payout amount")
	}
	var rows []struct {
		Currency string      `json:"currency"`
		Type     string      `json:"fee_type"`
		Fee      json.Number `json:"fee"`
	}
	if e := c.get(ctx, fmt.Sprintf("/transfers/fee?amount=%d&currency=NGN&type=account", (amount+99)/100), &rows); e != nil {
		return 0, e
	}
	if len(rows) != 1 || rows[0].Currency != "NGN" || rows[0].Type != "value" {
		return 0, errors.New("unknown fee quote")
	}
	return Kobo(rows[0].Fee)
}

// Resolve the bank directory from Flutterwave, not a fabricated Paystack bank ID.
func (c *Client) PayoutBank(ctx context.Context) (int64, string, error) {
	var rows []struct {
		ID   int64  `json:"id"`
		Code string `json:"code"`
		Name string `json:"name"`
	}
	if e := c.get(ctx, "/banks/NG", &rows); e != nil {
		return 0, "", e
	}
	for _, b := range rows {
		if b.Code == "044" && b.ID > 0 && strings.TrimSpace(b.Name) != "" {
			return b.ID, b.Name, nil
		}
	}
	return 0, "", errors.New("test bank unavailable")
}
