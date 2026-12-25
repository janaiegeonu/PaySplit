package flutterwavesandbox

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
)

// Mutating requests are never retried automatically. A failed response may
// have occurred after the provider accepted the operation.
func (c *Client) post(ctx context.Context, path string, in, out any) error {
	b, e := json.Marshal(in)
	if e != nil {
		return e
	}
	req, e := http.NewRequestWithContext(ctx, http.MethodPost, c.base+path, bytes.NewReader(b))
	if e != nil {
		return e
	}
	req.Header.Set("Authorization", "Bearer "+c.key)
	req.Header.Set("Content-Type", "application/json")
	r, e := c.http.Do(req)
	if e != nil {
		return errors.New("provider mutation outcome uncertain")
	}
	defer r.Body.Close()
	if r.StatusCode != 200 && r.StatusCode != 201 {
		return fmt.Errorf("provider mutation HTTP %d; review before retry", r.StatusCode)
	}
	b, e = io.ReadAll(io.LimitReader(r.Body, 1<<20+1))
	if e != nil || len(b) > 1<<20 {
		return errors.New("provider mutation outcome uncertain")
	}
	var v struct {
		Status string          `json:"status"`
		Data   json.RawMessage `json:"data"`
	}
	if json.Unmarshal(b, &v) != nil || v.Status != "success" || json.Unmarshal(v.Data, out) != nil {
		return errors.New("provider mutation outcome uncertain")
	}
	return nil
}

type VirtualAccount struct {
	OrderRef      string `json:"order_ref"`
	FlwRef        string `json:"flw_ref"`
	AccountNumber string `json:"account_number"`
	AccountStatus string `json:"account_status"`
	BankName      string `json:"bank_name"`
	Expiry        string `json:"expiry_date"`
}

func (v VirtualAccount) Valid() bool {
	return reference.MatchString(v.OrderRef) && reference.MatchString(v.FlwRef) && account.MatchString(v.AccountNumber) && v.AccountStatus == "active" && v.Expiry == "N/A" && v.BankName != "" && len(v.BankName) <= 120
}

// Only documented synthetic fixture data is sent, not a customer's real BVN.
func (c *Client) CreateTestAccount(ctx context.Context, ref string) (VirtualAccount, error) {
	var v VirtualAccount
	if !reference.MatchString(ref) {
		return v, errors.New("invalid account reference")
	}
	e := c.post(ctx, "/virtual-account-numbers", map[string]any{"email": ref + "@example.com", "tx_ref": ref, "currency": "NGN", "is_permanent": true, "firstname": "Nibby", "lastname": "Certifier", "phonenumber": "08100000000", "narration": "PaySplit Sandbox", "bank_code": "090567", "bvn": "22222223883"}, &v)
	if e != nil {
		return v, e
	}
	if !v.Valid() {
		return v, errors.New("account not confirmed active and permanent")
	}
	got, e := c.GetTestAccount(ctx, v.OrderRef)
	if e != nil {
		return v, e
	}
	if got != v {
		return v, errors.New("virtual account retrieval mismatch")
	}
	return v, nil
}
func (c *Client) GetTestAccount(ctx context.Context, ref string) (VirtualAccount, error) {
	var v VirtualAccount
	if !reference.MatchString(ref) {
		return v, errors.New("invalid order reference")
	}
	e := c.get(ctx, "/virtual-account-numbers/"+url.PathEscape(ref), &v)
	if e == nil && (!v.Valid() || v.OrderRef != ref) {
		e = errors.New("invalid virtual account")
	}
	return v, e
}
func (c *Client) SimulateSalary(ctx context.Context, ref string, kobo int64) (Charge, error) {
	var p Charge
	if !reference.MatchString(ref) || kobo <= 0 || kobo > 1000000000 {
		return p, errors.New("invalid simulated pay-in")
	}
	amount := json.Number(fmt.Sprintf("%d.%02d", kobo/100, kobo%100))
	e := c.post(ctx, "/mock/pwbt", map[string]any{"flw_ref": ref, "amount": amount, "sender_name": "PaySplit Test Employer", "sender_account_number": "0690000031", "sender_bank_code": "044"}, &p)
	if e == nil && p.ID <= 0 {
		e = errors.New("missing charge ID; review before retry")
	}
	return p, e
}
