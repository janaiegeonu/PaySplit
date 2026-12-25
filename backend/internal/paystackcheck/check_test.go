package paystackcheck

import (
	"context"
	"crypto/hmac"
	"crypto/sha512"
	"encoding/hex"
	"testing"
)

func TestSignature(t *testing.T) {
	key := "sk_test_synthetic_fixture_only"
	body := []byte(`{"event":"charge.success"}`)
	m := hmac.New(sha512.New, []byte(key))
	m.Write(body)
	sig := hex.EncodeToString(m.Sum(nil))
	if !VerifySignature(key, sig, body) || VerifySignature(key, sig, append(body, ' ')) || VerifySignature("sk_live_synthetic_fixture_only", sig, body) || VerifySignature(key, "bad", body) {
		t.Fatal("signature validation failed")
	}
}
func TestRejectLiveKey(t *testing.T) {
	if _, e := Probe(context.Background(), "sk_live_synthetic_fixture_only"); e == nil {
		t.Fatal("live key accepted")
	}
}
