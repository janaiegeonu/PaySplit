package kyc

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/janaiegeonu/PaySplit/backend/internal/auth"
)

type SessionHandler struct {
	service *SessionService
}

func NewSessionHandler(
	service *SessionService,
) *SessionHandler {

	return &SessionHandler{
		service: service,
	}
}

func (h *SessionHandler) RegisterRoutes(
	router chi.Router,
	requireAuth func(http.Handler) http.Handler,
) {

	router.With(requireAuth).Post(
		"/api/kyc/start",
		h.Start,
	)

	router.With(requireAuth).Post(
		"/api/kyc/refresh",
		h.Refresh,
	)

	router.With(requireAuth).Post(
		"/api/kyc/match-identity",
		h.MatchIdentity,
	)

	router.With(requireAuth).Post(
		"/api/kyc/finalize",
		h.Finalize,
	)

	router.With(requireAuth).Get(
		"/api/kyc/eligibility",
		h.Eligibility,
	)
}

type startVerificationRequest struct {
	IdentityType string `json:"identityType"`
}

// Start initiates or resumes an authenticated user's KYC session.
func (h *SessionHandler) Start(
	w http.ResponseWriter,
	r *http.Request,
) {

	user, ok := auth.UserFromContext(r.Context())

	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]string{
			"error": "Authentication is required",
		})

		return
	}

	contentType, _, err := mime.ParseMediaType(
		r.Header.Get("Content-Type"),
	)

	if err != nil || contentType != "application/json" {

		writeJSON(w, http.StatusUnsupportedMediaType, map[string]string{
			"error": "Content-Type must be application/json",
		})

		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 16*1024)

	var request startVerificationRequest

	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()

	if err := decoder.Decode(&request); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{
			"error": "Invalid verification request",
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

	result, err := h.service.Start(
		r.Context(),
		user.ID,
		request.IdentityType,
	)

	if err != nil {

		switch {

		case errors.Is(err, ErrUserUnavailable):

			writeJSON(w, http.StatusUnauthorized, map[string]string{
				"error": "User account is unavailable",
			})

		case errors.Is(err, ErrProfileIncomplete),
			errors.Is(err, ErrUnsupportedCountry),
			errors.Is(err, ErrIdentityTypeRequired),
			errors.Is(err, ErrUnsupportedIdentityType):

			writeJSON(w, http.StatusBadRequest, map[string]string{
				"error": err.Error(),
			})

		case errors.Is(err, ErrVerificationAlreadyApproved),
			errors.Is(err, ErrActiveAttempt),
			errors.Is(err, ErrReconciliationRequired):

			writeJSON(w, http.StatusConflict, map[string]string{
				"error": err.Error(),
			})

		case errors.Is(err, ErrHostedAttemptLimit):
			writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": err.Error()})

		case errors.Is(err, ErrVerificationUnavailable):

			writeJSON(w, http.StatusServiceUnavailable, map[string]string{
				"error": err.Error(),
			})

		default:

			writeJSON(w, http.StatusInternalServerError, map[string]string{
				"error": "Unable to start identity verification",
			})
		}

		return
	}

	status := http.StatusCreated

	if result.Resumed {
		status = http.StatusOK
	}

	writeJSON(w, status, result)
}
