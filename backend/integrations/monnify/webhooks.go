package monnify

import (
	"crypto/hmac"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
)

var ErrInvalidWebhookSignature = errors.New("invalid Monnify webhook signature")

// VerifyWebhookSignature checks HMAC-SHA512 on the bytes supplied to it.
// Use original request bytes, never re-marshal JSON. Production canonicalization
// must be confirmed against signed provider events before registering a route.
// Sandbox notifications may be unsigned; they must never be treated as verified.
func VerifyWebhookSignature(secret string, body []byte, signature string) error {
	if secret == "" || len(body) == 0 || len(body) > maxResponseBytes || len(signature) != sha512.Size*2 {
		return ErrInvalidWebhookSignature
	}
	supplied, err := hex.DecodeString(signature)
	if err != nil {
		return ErrInvalidWebhookSignature
	}
	mac := hmac.New(sha512.New, []byte(secret))
	mac.Write(body)
	if !hmac.Equal(mac.Sum(nil), supplied) {
		return ErrInvalidWebhookSignature
	}
	return nil
}

// CollectionHint extracts only the reference from a notification. It does not
// establish authenticity, payment status, ownership or eligibility for credit.
// Callers must independently query Monnify before doing anything financial.
func CollectionHint(body []byte) (string, error) {
	if len(body) == 0 || len(body) > maxResponseBytes {
		return "", ErrInvalidResponse
	}
	var event struct {
		Type string `json:"eventType"`
		Data struct {
			Reference string `json:"transactionReference"`
		} `json:"eventData"`
	}
	if json.Unmarshal(body, &event) != nil || event.Type != "SUCCESSFUL_TRANSACTION" || !transactionReferencePattern.MatchString(event.Data.Reference) {
		return "", ErrInvalidResponse
	}
	return event.Data.Reference, nil
}
