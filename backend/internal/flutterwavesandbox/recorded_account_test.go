package flutterwavesandbox

import (
	"encoding/json"
	"testing"
)

func TestRecordedAccountWithoutOptionalMetadata(t *testing.T) {
	var env struct {
		Data Charge `json:"data"`
	}
	if err := json.Unmarshal([]byte(chargeJSON), &env); err != nil {
		t.Fatal(err)
	}
	p := env.Data
	p.Meta.Account = ""
	account := VirtualAccount{OrderRef: "fixture-order", FlwRef: "fixture-account-flw", AccountNumber: "0000000001", AccountStatus: "active", BankName: "Mock Bank", Expiry: "N/A"}
	if _, err := p.Evidence(); err == nil {
		t.Fatal("ordinary incoming receipt must still require account metadata")
	}
	match := func(p Charge, v VirtualAccount, ref string, amount int64) (Evidence, error) {
		return p.MatchRecordedAccount(ref, "0000000001", "fixture-order", "fixture-account-flw", amount, v)
	}
	ev, err := match(p, account, "fixture-test", 30000000)
	if err != nil || !ev.ExpectedMatched || ev.SettledKobo == nil || *ev.SettledKobo != 29580000 {
		t.Fatal(ev, err)
	}
	for _, change := range []func(*Charge, *VirtualAccount){
		func(p *Charge, v *VirtualAccount) { p.Meta.Account = "0000000002" },
		func(p *Charge, v *VirtualAccount) { v.AccountNumber = "0000000002" },
		func(p *Charge, v *VirtualAccount) { v.OrderRef = "other-order" },
		func(p *Charge, v *VirtualAccount) { v.FlwRef = "other-flw" },
		func(p *Charge, v *VirtualAccount) { v.AccountStatus = "inactive" },
		func(p *Charge, v *VirtualAccount) { p.Status = "pending" },
		func(p *Charge, v *VirtualAccount) { p.Currency = "USD" },
		func(p *Charge, v *VirtualAccount) { p.Settled = "300000" },
	} {
		q, v := p, account
		change(&q, &v)
		if _, err := match(q, v, "fixture-test", 30000000); err == nil {
			t.Fatal("unsafe evidence accepted")
		}
	}
	// Reproduce the observed gross/fee/net values without real account details.
	p.Amount, p.Charged, p.Fee, p.MerchantFee, p.Settled = "200000", "200000", "2800", "0", "197200"
	ev, err = match(p, account, "fixture-test", 20000000)
	if err != nil || ev.SettledKobo == nil || *ev.SettledKobo != 19720000 || ev.FeeKobo != 280000 {
		t.Fatal(ev, err)
	}
	p = env.Data
	p.Meta.Account = ""
	if _, err := match(p, account, "wrong-reference", 30000000); err == nil {
		t.Fatal("wrong reference accepted")
	}
	if _, err := match(p, account, "fixture-test", 29999999); err == nil {
		t.Fatal("wrong amount accepted")
	}
}
