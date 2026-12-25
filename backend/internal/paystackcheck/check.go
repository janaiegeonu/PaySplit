// Package paystackcheck is a test-only provider readiness diagnostic. It does
// not create accounts, initiate transfers, register webhooks, or post ledger entries.
package paystackcheck

import (
	"context"
	"crypto/hmac"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

func TestKey(key string) bool {
	return strings.HasPrefix(key, "sk_test_") && len(key) > 16 && strings.TrimSpace(key) == key
}
func VerifySignature(key, signature string, body []byte) bool {
	if !TestKey(key) || len(body) > 1048576 || len(signature) != 128 {
		return false
	}
	got, e := hex.DecodeString(signature)
	if e != nil {
		return false
	}
	mac := hmac.New(sha512.New, []byte(key))
	mac.Write(body)
	return hmac.Equal(got, mac.Sum(nil))
}

type Report struct {
	HTTPStatus     int  `json:"httpStatus"`
	Accepted       bool `json:"accepted"`
	Providers      int  `json:"providers"`
	TestBankListed bool `json:"testBankListed"`
}

func Probe(ctx context.Context, key string) (Report, error) {
	if !TestKey(key) {
		return Report{}, errors.New("a Paystack test secret key is required")
	}
	req, e := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.paystack.co/dedicated_account/available_providers", nil)
	if e != nil {
		return Report{}, e
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Accept", "application/json")
	c := http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, e := c.Do(req)
	if e != nil {
		return Report{}, errors.New("provider network request failed")
	}
	defer res.Body.Close()
	out := Report{HTTPStatus: res.StatusCode}
	if res.StatusCode != 200 {
		return out, fmt.Errorf("provider returned HTTP %d; inspect sandbox account permissions", res.StatusCode)
	}
	raw, e := io.ReadAll(io.LimitReader(res.Body, 1048577))
	if e != nil || len(raw) > 1048576 {
		return out, errors.New("invalid provider response size")
	}
	var v struct {
		Status bool `json:"status"`
		Data   []struct {
			ProviderSlug string `json:"provider_slug"`
			Slug         string `json:"slug"`
		} `json:"data"`
	}
	if json.Unmarshal(raw, &v) != nil || !v.Status || v.Data == nil {
		return out, errors.New("provider did not confirm list request")
	}
	out.Accepted = true
	out.Providers = len(v.Data)
	for _, p := range v.Data {
		if p.ProviderSlug == "test-bank" || p.Slug == "test-bank" {
			out.TestBankListed = true
		}
	}
	return out, nil
}
