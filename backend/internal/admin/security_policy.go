package admin

import (
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"sync"
	"time"
)

// Only one direct-local server process is supported. The installer adds this
// same guard to the original login handler to serialize credential changes.
var adminCredentialGate sync.Mutex

type securityInput struct {
	Email           string `json:"email,omitempty"`
	Token           string `json:"token,omitempty"`
	CurrentPassword string `json:"currentPassword,omitempty"`
	NewPassword     string `json:"newPassword,omitempty"`
	ConfirmPassword string `json:"confirmPassword,omitempty"`
	Confirm         bool   `json:"confirm,omitempty"`
}

func decodeSecurity(w http.ResponseWriter, r *http.Request) (securityInput, bool) {
	var v securityInput
	mt, _, e := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if e != nil || mt != "application/json" || r.URL.RawQuery != "" {
		return v, false
	}
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	d.DisallowUnknownFields()
	if d.Decode(&v) != nil {
		return v, false
	}
	var extra any
	return v, d.Decode(&extra) == io.EOF
}
func newAdminPasswordOK(v securityInput) bool {
	return v.Confirm && ValidPassword(v.NewPassword) && v.NewPassword == v.ConfirmPassword
}
func validAdminResetToken(v string) bool {
	r, _ := http.NewRequest("GET", "http://localhost/", nil)
	r.Header.Set("Authorization", "Bearer "+v)
	_, ok := tokenFrom(r)
	return ok
}

type securityBudget struct {
	mu    sync.Mutex
	start time.Time
	count int
}

func (b *securityBudget) allow() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	now := time.Now()
	if now.Sub(b.start) >= time.Minute {
		b.start = now
		b.count = 0
	}
	if b.count >= 10 {
		return false
	}
	b.count++
	return true
}
