package auth

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sync"
	"time"
)

const recoveryGeneric = "If the account is eligible, a recovery email will be sent. Check your inbox and spam folder. Google accounts should recover access through Google."

func recoveryTokenValid(s string) bool {
	if len(s) != 43 {
		return false
	}
	b, e := base64.RawURLEncoding.Strict().DecodeString(s)
	return e == nil && len(b) == 32 && base64.RawURLEncoding.EncodeToString(b) == s
}
func recoveryFingerprint(hash string) string {
	d := sha256.Sum256([]byte(hash))
	return hex.EncodeToString(d[:])
}

type recoveryRequest struct {
	Email string `json:"email"`
}
type recoveryReset struct {
	Token           string `json:"token"`
	NewPassword     string `json:"newPassword"`
	ConfirmPassword string `json:"confirmPassword"`
	Confirm         bool   `json:"confirm"`
}

func recoveryDecode(w http.ResponseWriter, r *http.Request, v any) error {
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	d.DisallowUnknownFields()
	if d.Decode(v) != nil {
		return errors.New("Invalid recovery request")
	}
	var extra any
	if d.Decode(&extra) != io.EOF {
		return errors.New("Invalid recovery request")
	}
	return nil
}
func recoveryResetValid(v recoveryReset) bool {
	return recoveryTokenValid(v.Token) && v.Confirm && v.NewPassword == v.ConfirmPassword && passwordChangeValid(v.NewPassword)
}

// Process-local global ceiling supplements the persistent per-account issuance limit.
// Local assessment only; production needs distributed abuse controls.
type recoveryBudget struct {
	mu    sync.Mutex
	start time.Time
	count int
}

func (b *recoveryBudget) allow(now time.Time) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.start.IsZero() || now.Sub(b.start) >= time.Minute {
		b.start = now
		b.count = 0
	}
	if b.count >= 30 {
		return false
	}
	b.count++
	return true
}
