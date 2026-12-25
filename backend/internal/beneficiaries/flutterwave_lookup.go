package beneficiaries

import (
	"context"
	"github.com/janaiegeonu/PaySplit/backend/integrations/paystack"
	"github.com/janaiegeonu/PaySplit/backend/internal/flutterwavesandbox"
)

func lookupProvider(bank, acct string) string {
	if flutterwavesandbox.PayoutFixture(bank, acct) {
		return "flutterwave"
	}
	return "paystack"
}

type flutterwaveLookup struct {
	Provider
	client *flutterwavesandbox.Client
}

func (f flutterwaveLookup) ResolveBankAccount(ctx context.Context, bank, acct string) (paystack.BankResolution, error) {
	if !flutterwavesandbox.PayoutFixture(bank, acct) {
		return f.Provider.ResolveBankAccount(ctx, bank, acct)
	}
	name, e := f.client.ResolvePayoutFixture(ctx, bank, acct)
	if e != nil {
		return paystack.BankResolution{}, e
	}
	id, bankName, e := f.client.PayoutBank(ctx)
	if e != nil {
		return paystack.BankResolution{}, e
	}
	return paystack.BankResolution{Bank: paystack.Bank{ID: id, Code: bank, Name: bankName}, AccountName: name, AccountNumber: acct}, nil
}
func (f flutterwaveLookup) BankDirectorySource() string {
	if p, ok := f.Provider.(interface{ BankDirectorySource() string }); ok {
		return p.BankDirectorySource()
	}
	return "paystack_api"
}

func (f flutterwaveLookup) ListBanks(ctx context.Context) ([]paystack.Bank, error) {
	banks, e := f.Provider.ListBanks(ctx)
	if e != nil {
		return nil, e
	}
	for _, b := range banks {
		if b.Code == "044" {
			return banks, nil
		}
	}
	id, name, e := f.client.PayoutBank(ctx)
	if e != nil {
		return nil, e
	}
	return append(banks, paystack.Bank{ID: id, Code: "044", Name: name}), nil
}
