package flutterwavesandbox

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

const chargeJSON = `{"status":"success","data":{"id":123,"tx_ref":"fixture-test","flw_ref":"fixture-flw","status":"successful","currency":"NGN","payment_type":"bank_transfer","amount":300000,"charged_amount":300000,"app_fee":4200,"merchant_fee":0,"amount_settled":295800,"meta":{"virtualaccountnumber":"0000000001"}}}`
const transferJSON = `{"status":"success","data":{"id":456,"reference":"fixture-payout","status":"NEW","currency":"NGN","debit_currency":"NGN","bank_code":"044","account_number":"0000000002","amount":1000,"fee":10.75}}`

func TestKobo(t *testing.T) {
	for _, v := range []struct {
		s string
		n int64
	}{{"0", 0}, {"1.2", 120}, {"10.75", 1075}, {"300000", 30000000}} {
		n, e := Kobo(json.Number(v.s))
		if e != nil || n != v.n {
			t.Fatal(v, n, e)
		}
	}
	for _, s := range []string{"-1", "1.001", "1e4", "", "1234567890123"} {
		if _, e := Kobo(json.Number(s)); e == nil {
			t.Fatal(s)
		}
	}
}
func TestChargeAndTransfer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer FLWSECK_TEST-fixture" || r.Method != "GET" {
			t.Error("request invalid")
		}
		switch r.URL.Path {
		case "/transactions/123/verify":
			fmt.Fprint(w, chargeJSON)
		case "/transfers/456":
			fmt.Fprint(w, transferJSON)
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	c, e := New("FLWSECK_TEST-fixture")
	if e != nil {
		t.Fatal(e)
	}
	c.base = srv.URL
	p, e := c.Charge(context.Background(), 123)
	if e != nil {
		t.Fatal(e)
	}
	v, e := p.Match("fixture-test", "0000000001", 30000000)
	if e != nil || v.LedgerPosted || !v.ExpectedMatched || *v.SettledKobo != 29580000 || v.FeeKobo != 420000 {
		t.Fatal(v, e)
	}
	for _, wrong := range []struct {
		ref, acct string
		amt       int64
	}{{"wrong", "0000000001", 30000000}, {"fixture-test", "0000000002", 30000000}, {"fixture-test", "0000000001", 29580000}} {
		if _, e := p.Match(wrong.ref, wrong.acct, wrong.amt); e == nil {
			t.Fatal("mismatch accepted")
		}
	}
	p.Settled = "300000"
	if _, e = p.Evidence(); e == nil {
		t.Fatal("unreconciled fee accepted")
	}
	p.Settled = "295800"
	p.Status = "pending"
	if _, e = p.Evidence(); e == nil {
		t.Fatal("pending charge accepted")
	}
	tr, e := c.Transfer(context.Background(), 456)
	if e != nil {
		t.Fatal(e)
	}
	v, e = tr.Match("fixture-payout", "044", "0000000002", 100000)
	if e != nil || v.Status != "NEW" || v.FeeKobo != 1075 || v.LedgerPosted {
		t.Fatal(v, e)
	}
	if _, e = tr.Match("fixture-payout", "033", "0000000002", 100000); e == nil {
		t.Fatal("wrong bank accepted")
	}
	tr.Status = "FAILED"
	v, e = tr.Evidence()
	if e != nil || v.Status != "FAILED" {
		t.Fatal(v, e)
	}
	tr.Account = "******0002"
	if _, e = tr.Match("fixture-payout", "044", "0000000002", 100000); e == nil {
		t.Fatal("masked match accepted")
	}
}
func TestRejectLiveAndRedirect(t *testing.T) {
	for _, s := range []string{"", "FLWSECK-live", "FLWSECK_TEST-", "FLWSECK_TEST-x\n"} {
		if _, e := New(s); e == nil {
			t.Fatal("unsafe key accepted")
		}
	}
	dest := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("redirect followed") }))
	defer dest.Close()
	src := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, dest.URL, 302) }))
	defer src.Close()
	c, _ := New("FLWSECK_TEST-fixture")
	c.base = src.URL
	if _, e := c.Charge(context.Background(), 123); e == nil {
		t.Fatal("redirect accepted")
	}
}
func TestInbox(t *testing.T) {
	i := Inbox{filepath.Join(t.TempDir(), "inbox"), strings.Repeat("s", 32)}
	if e := i.Init(); e != nil {
		t.Fatal(e)
	}
	body := `{"event":"charge.completed","data":{"id":123,"email":"discard@example.invalid","amount":1}}`
	send := func(secret, body string) int {
		r := httptest.NewRequest("POST", "/webhooks/flutterwave", strings.NewReader(body))
		r.Header.Set("verif-hash", secret)
		w := httptest.NewRecorder()
		i.ServeHTTP(w, r)
		return w.Code
	}
	if send("bad", body) != 401 || send(i.Secret, `{"event":"charge.completed","data":{"id":0}}`) != 400 || send(i.Secret, strings.Repeat("x", 65537)) != 400 {
		t.Fatal("bad webhook accepted")
	}
	var wg sync.WaitGroup
	for n := 0; n < 15; n++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if send(i.Secret, body) != 200 {
				t.Error("delivery failed")
			}
		}()
	}
	wg.Wait()
	events, e := i.Events()
	if e != nil || len(events) != 1 || events[0].ID != 123 {
		t.Fatal(events, e)
	}
	b, e := os.ReadFile(filepath.Join(i.Dir, "charge-123.json"))
	if e != nil || strings.Contains(string(b), "email") || strings.Contains(string(b), "amount") {
		t.Fatal("unexpected stored data")
	}
	if e = i.SaveEvidence(Evidence{Kind: "charge", ID: 123, Environment: "test", LedgerPosted: true}); e == nil {
		t.Fatal("ledger posted evidence allowed")
	}
	if e = i.SaveEvidence(Evidence{Kind: "charge", ID: 123, Environment: "test"}); e != nil {
		t.Fatal(e)
	}
}
