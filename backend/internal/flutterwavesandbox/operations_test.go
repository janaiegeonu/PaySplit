package flutterwavesandbox

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestProviderOperations(t *testing.T) {
	const acct = `{"status":"success","data":{"order_ref":"order1","flw_ref":"flw1","account_number":"1234567890","account_status":"active","bank_name":"Mock Bank","expiry_date":"N/A"}}`
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer FLWSECK_TEST-example" {
			t.Error("auth missing")
		}
		switch r.URL.Path {
		case "/virtual-account-numbers":
			n++
			var x map[string]any
			if r.Method != "POST" || json.NewDecoder(r.Body).Decode(&x) != nil || x["is_permanent"] != true || x["tx_ref"] != "ps-flw-test" {
				t.Error("invalid account request")
			}
			w.Write([]byte(acct))
		case "/virtual-account-numbers/order1":
			w.Write([]byte(acct))
		case "/mock/pwbt":
			var x struct {
				Amount json.Number `json:"amount"`
				Ref    string      `json:"flw_ref"`
			}
			if r.Method != "POST" || json.NewDecoder(r.Body).Decode(&x) != nil || x.Amount != "1000.01" || x.Ref != "flw1" {
				t.Error("wrong exact amount")
			}
			w.Write([]byte(`{"status":"success","data":{"id":12}}`))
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
	a, e := c.CreateTestAccount(context.Background(), "ps-flw-test")
	if e != nil || a.OrderRef != "order1" || n != 1 {
		t.Fatal(a, e, n)
	}
	p, e := c.SimulateSalary(context.Background(), a.FlwRef, 100001)
	if e != nil || p.ID != 12 {
		t.Fatal(p, e)
	}
	if _, e = c.SimulateSalary(context.Background(), a.FlwRef, 0); e == nil {
		t.Fatal("zero accepted")
	}
}
func TestPermanentAccountValidation(t *testing.T) {
	v := VirtualAccount{"order1", "flw1", "1234567890", "active", "Mock Bank", "N/A"}
	if !v.Valid() {
		t.Fatal("valid account rejected")
	}
	v.Expiry = "tomorrow"
	if v.Valid() {
		t.Fatal("temporary account accepted")
	}
}
