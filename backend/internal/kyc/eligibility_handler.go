package kyc

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"mime"
	"net/http"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/janaiegeonu/PaySplit/backend/internal/auth"
)

func (h *SessionHandler) Eligibility(w http.ResponseWriter, r *http.Request) {
	h.handleEligibility(w, r, false)
}

func (h *SessionHandler) Finalize(w http.ResponseWriter, r *http.Request) {
	h.handleEligibility(w, r, true)
}

func (h *SessionHandler) handleEligibility(
	w http.ResponseWriter,
	r *http.Request,
	finalize bool,
) {
	w.Header().Set("Cache-Control", "no-store")

	user, ok := auth.UserFromContext(r.Context())
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]string{
			"error": "Authentication is required",
		})
		return
	}

	if finalize {
		mediaType, _, err := mime.ParseMediaType(
			r.Header.Get("Content-Type"),
		)

		if err != nil || mediaType != "application/json" {
			writeJSON(w, http.StatusUnsupportedMediaType, map[string]string{
				"error": "Content-Type must be application/json",
			})
			return
		}

		r.Body = http.MaxBytesReader(w, r.Body, 1024)
		decoder := json.NewDecoder(r.Body)

		var body map[string]json.RawMessage

		if err := decoder.Decode(&body); err != nil ||
			body == nil || len(body) != 0 {

			writeJSON(w, http.StatusBadRequest, map[string]string{
				"error": "Finalization requires an empty JSON object",
			})
			return
		}

		var extra any

		if err := decoder.Decode(&extra); err != io.EOF {
			writeJSON(w, http.StatusBadRequest, map[string]string{
				"error": "Request must contain exactly one JSON object",
			})
			return
		}
	}

	var result *EligibilityResult
	var err error

	if finalize {
		result, err = h.service.Finalize(r.Context(), user.ID)
	} else {
		result, err = h.service.GetEligibility(r.Context(), user.ID)
	}

	// Log and handle genuine evaluation errors only.
	if err != nil {
		var pgErr *pgconn.PgError

		if errors.As(err, &pgErr) {
			log.Printf(
				"[KYC] Eligibility evaluation failed: finalize=%t sqlstate=%s constraint=%s",
				finalize,
				pgErr.Code,
				pgErr.ConstraintName,
			)
		} else {
			log.Printf(
				"[KYC] Eligibility evaluation failed: finalize=%t error_type=%T",
				finalize,
				err,
			)
		}

		status := http.StatusInternalServerError
		message := "Unable to evaluate financial eligibility"

		switch {
		case errors.Is(err, ErrUserUnavailable):
			status = http.StatusUnauthorized
			message = "User account is unavailable"

		case errors.Is(err, ErrReconciliationRequired):
			status = http.StatusConflict
			message = err.Error()

		case errors.Is(err, ErrVerificationUnavailable):
			status = http.StatusServiceUnavailable
			message = err.Error()
		}

		writeJSON(w, status, map[string]string{
			"error": message,
		})
		return
	}

	// A successful evaluation does not necessarily grant eligibility.
	// Clients must inspect sandboxEligible and reason.
	writeJSON(w, http.StatusOK, result)
}
