package kyc

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"

	"github.com/janaiegeonu/PaySplit/backend/internal/auth"
)

// MatchIdentity accepts only an empty JSON object. All identity data is server-derived.
func (h *SessionHandler) MatchIdentity(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	user, ok := auth.UserFromContext(r.Context())
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Authentication is required"})
		return
	}
	// Require an empty JSON object. JSON-only requests help prevent simple
	// cross-origin form submissions, but are not full CSRF protection.
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		writeJSON(w, http.StatusUnsupportedMediaType, map[string]string{"error": "Content-Type must be application/json"})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1024)
	decoder := json.NewDecoder(r.Body)
	var body map[string]json.RawMessage
	if err := decoder.Decode(&body); err != nil || body == nil || len(body) != 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Identity matching requires an empty JSON object"})
		return
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Request must contain exactly one JSON object"})
		return
	}
	result, err := h.service.MatchIdentity(r.Context(), user.ID)
	if err != nil {
		status := http.StatusInternalServerError
		message := "Unable to compare account-holder identity"
		switch {
		case errors.Is(err, ErrUserUnavailable):
			status, message = http.StatusUnauthorized, "User account is unavailable"
		case errors.Is(err, ErrNoVerificationSession), errors.Is(err, ErrReconciliationRequired), errors.Is(err, ErrIdentityMatchNotReady):
			status, message = http.StatusConflict, err.Error()
		case errors.Is(err, ErrVerificationUnavailable):
			status, message = http.StatusServiceUnavailable, err.Error()
		}
		writeJSON(w, status, map[string]string{"error": message})
		return
	}
	writeJSON(w, http.StatusOK, result)
}
