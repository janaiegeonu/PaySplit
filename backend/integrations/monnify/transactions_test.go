package monnify

import (
	"context"
	"crypto/hmac"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"sync/atomic"
	"testing"
)

const paymentTestRef = "MNFY|76|20261222|000001"

func TestExactKobo(t *testing.T) {
	for _, tc := range []struct {
		raw   string
		value Kobo
		valid bool
	}{
		{`100000`, 10000000, true}, {`"123.45"`, 12345, true}, {`0.1`, 10, true}, {`0`, 0, true}, {`"92233720368547758.07"`, 9223372036854775807, true},
		{`"92233720368547758.08"`, 0, false}, {`-1`, 0, false}, {`1.001`, 0, false}, {`1e3`, 0, false}, {`" 1"`, 0, false}, {`null`, 0, false}, {`true`, 0, false}, {`""`, 0, false},
	} {
		var k Kobo
		err := json.Unmarshal([]byte(tc.raw), &k)
		if (err == nil) != tc.valid || tc.valid && k != tc.value {
			t.Errorf("amount %s: got %d, valid=%t", tc.raw, k, err == nil)
		}
	}
}
func paymentFixture() map[string]any {
	return map[string]any{"transactionReference": paymentTestRef, "paymentReference": "payment-123", "paymentStatus": "PAID", "currencyCode": "NGN", "paymentMethod": "ACCOUNT_TRANSFER", "amountPaid": "100000.00", "settlementAmount": "99950.00", "totalPayable": 100000}
}
func TestGetTransaction(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(map[string]any)
		valid  bool
	}{
		{"valid", func(map[string]any) {}, true},
		{"wrong_reference", func(m map[string]any) { m["transactionReference"] = "wrong" }, false},
		{"wrong_currency", func(m map[string]any) { m["currencyCode"] = "USD" }, false},
		{"missing_amount", func(m map[string]any) { delete(m, "amountPaid") }, false},
		{"fraction_of_kobo", func(m map[string]any) { m["amountPaid"] = "5.001" }, false},
		{"zero_paid", func(m map[string]any) { m["amountPaid"] = 0 }, false},
		{"pending", func(m map[string]any) { m["paymentStatus"] = "PENDING"; delete(m, "amountPaid") }, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := mockClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/api/v1/auth/login" {
					authReply(t, w, r)
					return
				}
				if r.Method != "GET" || r.URL.Path != transactionQueryPath || r.URL.Query().Get("transactionReference") != paymentTestRef || r.Header.Get("Authorization") != "Bearer mock-token" {
					t.Error("incorrect request")
				}
				v := paymentFixture()
				tc.change(v)
				reply(w, v)
			})
			p, err := c.GetTransaction(context.Background(), paymentTestRef)
			if (err == nil) != tc.valid {
				t.Fatalf("unexpected result: %v", err)
			}
			if tc.name == "valid" && (p.AmountPaid == nil || *p.AmountPaid != 10000000 || p.SettlementAmount == nil || *p.SettlementAmount != 9995000) {
				t.Fatal("incorrect conversion")
			}
		})
	}
}
func TestTransactionReadOnlyRetry(t *testing.T) {
	var auths, reads atomic.Int32
	c := mockClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/auth/login" {
			auths.Add(1)
			authReply(t, w, r)
			return
		}
		if reads.Add(1) == 1 {
			w.WriteHeader(401)
			return
		}
		reply(w, paymentFixture())
	})
	if _, err := c.GetTransaction(context.Background(), paymentTestRef); err != nil || auths.Load() != 2 || reads.Load() != 2 {
		t.Fatal("read retry failed")
	}
	if _, err := c.GetTransaction(context.Background(), "abc&other=evil"); !errors.Is(err, ErrInvalidInput) {
		t.Fatal("invalid reference accepted")
	}
}
func TestCheckProbeDeposit(t *testing.T) {
	r := reservation(testRef, "035", "232")
	amount := Kobo(10000000)
	for _, tc := range []struct {
		name    string
		change  func(*Transaction)
		want    DepositEvidence
		invalid bool
	}{
		{"match", func(*Transaction) {}, DepositEvidence{true, true, true}, false},
		{"missing_association", func(p *Transaction) { p.Product = nil; p.Destination = nil }, DepositEvidence{true, false, false}, false},
		{"masked_number", func(p *Transaction) { p.Destination.AccountNumber = "******0001" }, DepositEvidence{true, true, false}, false},
		{"wrong_reference", func(p *Transaction) { p.Product.Reference = "wrong" }, DepositEvidence{}, true},
		{"wrong_bank", func(p *Transaction) { p.Destination.BankCode = "232" }, DepositEvidence{}, true},
		{"wrong_account", func(p *Transaction) { p.Destination.AccountNumber = "0000000002" }, DepositEvidence{}, true},
		{"pending", func(p *Transaction) { p.Status = "PENDING" }, DepositEvidence{false, true, true}, false},
		{"wrong_amount", func(p *Transaction) { v := Kobo(1); p.AmountPaid = &v }, DepositEvidence{false, true, true}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := &Transaction{Status: "PAID", Currency: "NGN", Method: "ACCOUNT_TRANSFER", AmountPaid: &amount, Product: &TransactionProduct{testRef, "RESERVED_ACCOUNT"}, Destination: &TransactionDestination{"035", "0000000001"}}
			tc.change(p)
			result, err := CheckProbeDeposit(p, &r, "035", amount)
			if (err != nil) != tc.invalid || result != tc.want {
				t.Fatalf("unexpected result %v, %v", result, err)
			}
		})
	}
}
func TestWebhookSignatureAndHint(t *testing.T) {
	body := []byte(`{"eventType":"SUCCESSFUL_TRANSACTION","eventData":{"transactionReference":"MNFY|76|20261222|000001"}}`)
	mac := hmac.New(sha512.New, []byte("fixture-secret"))
	mac.Write(body)
	sig := hex.EncodeToString(mac.Sum(nil))
	if err := VerifyWebhookSignature("fixture-secret", body, sig); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"", sig[:126], "zz" + sig[2:]} {
		if VerifyWebhookSignature("fixture-secret", body, bad) == nil {
			t.Fatal("bad signature accepted")
		}
	}
	if VerifyWebhookSignature("fixture-secret", append(append([]byte(nil), body...), ' '), sig) == nil {
		t.Fatal("modified body accepted")
	}
	if VerifyWebhookSignature("different", body, sig) == nil {
		t.Fatal("wrong key accepted")
	}
	if ref, err := CollectionHint(body); err != nil || ref != paymentTestRef {
		t.Fatal("hint invalid")
	}
	if _, err := CollectionHint([]byte(`{"eventType":"SETTLEMENT","eventData":{"transactionReference":"abc"}}`)); err == nil {
		t.Fatal("wrong event type accepted")
	}
}
