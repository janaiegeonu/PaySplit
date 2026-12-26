package salaryaccounts

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"mime"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/janaiegeonu/PaySplit/backend/internal/auth"
	"github.com/janaiegeonu/PaySplit/backend/internal/kyc"
)

type Handler struct{ service *Service }

func NewHandler(service *Service) *Handler { return &Handler{service: service} }
func (h *Handler) RegisterRoutes(router chi.Router, requireAuth func(http.Handler) http.Handler) {
	router.With(requireAuth).Get("/api/salary-account", h.Get)
	router.With(requireAuth).Post("/api/salary-account/provision", h.Provision)
}
func respond(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil {
		log.Print("salary account response encoding failed")
	}
}
func fail(w http.ResponseWriter, err error) {
	status, message := http.StatusInternalServerError, "Unable to process salary account"
	switch {
	case errors.Is(err, kyc.ErrUserUnavailable):
		status, message = http.StatusUnauthorized, "User account is unavailable"
	case errors.Is(err, kyc.ErrFinancialEligibilityRequired):
		status, message = http.StatusForbidden, "Sandbox financial eligibility is required"
	case errors.Is(err, kyc.ErrReconciliationRequired), errors.Is(err, ErrAccountConflict):
		status, message = http.StatusConflict, "Salary account or KYC requires review"
	case errors.Is(err, ErrHostedProvisionLimit):
		status, message = http.StatusTooManyRequests, err.Error()
	case errors.Is(err, ErrConsentRequired):
		status, message = http.StatusBadRequest, err.Error()
	case errors.Is(err, ErrUnavailable):
		status, message = http.StatusServiceUnavailable, err.Error()
	default:
		log.Printf("salary account operation failed: error_type=%T", err)
	}
	respond(w, status, map[string]string{"error": message})
}
func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	user, ok := auth.UserFromContext(r.Context())
	if !ok {
		respond(w, http.StatusUnauthorized, map[string]string{"error": "Authentication is required"})
		return
	}
	result, err := h.service.Get(r.Context(), user.ID)
	if err != nil {
		fail(w, err)
		return
	}
	respond(w, http.StatusOK, result)
}
func (h *Handler) Provision(w http.ResponseWriter, r *http.Request) {
	user, ok := auth.UserFromContext(r.Context())
	if !ok {
		respond(w, http.StatusUnauthorized, map[string]string{"error": "Authentication is required"})
		return
	}
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		respond(w, http.StatusUnsupportedMediaType, map[string]string{"error": "Content-Type must be application/json"})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1024)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	var body struct {
		Consent bool `json:"consent"`
	}
	if err = decoder.Decode(&body); err != nil {
		respond(w, http.StatusBadRequest, map[string]string{"error": "Invalid provisioning request"})
		return
	}
	var extra any
	if err = decoder.Decode(&extra); err != io.EOF {
		respond(w, http.StatusBadRequest, map[string]string{"error": "Expected one JSON object"})
		return
	}
	result, created, err := h.service.Provision(r.Context(), user.ID, body.Consent)
	if err != nil {
		fail(w, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	respond(w, status, result)
}
