package flutterwavesandbox

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestPayoutFixtureAndFee(t *testing.T) {
	const ref = "ps-flw-abc_PMCKDU_1"
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer FLWSECK_TEST-example" {
			t.Error("missing auth")
		}
		switch r.URL.Path {
		case "/transfers/fee":
			if r.URL.Query().Get("amount") != "1001" {
				t.Error("fee quote must round up")
			}
			w.Write([]byte(`{"status":"success","data":[{"currency":"NGN","fee_type":"value","fee":10.75}]}`))
		case "/transfers":
			calls++
			var v struct {
				Amount  json.Number `json:"amount"`
				Ref     string      `json:"reference"`
				Account string      `json:"account_number"`
			}
			if r.Method != "POST" || json.NewDecoder(r.Body).Decode(&v) != nil || v.Amount != "1000.01" || v.Ref != ref || v.Account != "0690000032" {
				t.Error("wrong payout body")
			}
			w.Write([]byte(`{"status":"success","data":{"id":123,"reference":"ps-flw-abc_PMCKDU_1","status":"NEW","account_number":"0690000032","bank_code":"044","currency":"NGN","debit_currency":"NGN","amount":1000.01,"fee":10.75}}`))
		case "/accounts/resolve":
			w.Write([]byte(`{"status":"success","data":{"account_number":"0690000032","account_name":"Test recipient"}}`))
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	c, e := New("FLWSECK_TEST-example")
	if e != nil {
		t.Fatal(e)
	}
	c.base = srv.URL
	ctx := context.Background()
	if n, e := c.PayoutFee(ctx, 100001); e != nil || n != 1075 {
		t.Fatal(n, e)
	}
	if n, e := c.ResolvePayoutFixture(ctx, "044", "0690000032"); e != nil || n != "Test recipient" {
		t.Fatal(n, e)
	}
	if p, e := c.CreatePayout(ctx, ref, "044", "0690000032", 100001); e != nil || p.Status != "NEW" {
		t.Fatal(p, e)
	}
	if _, e = c.CreatePayout(ctx, ref, "044", "0123456789", 100001); e == nil || calls != 1 {
		t.Fatal("arbitrary account accepted")
	}
	if PayoutReference("abc", "0690000033") != "ps-flw-abc_PMCK_ST_FDU_1" {
		t.Fatal("failure fixture incorrect")
	}
}
