package kyc

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/janaiegeonu/PaySplit/backend/internal/auth"
)

// Handler handles KYC-related HTTP requests.
type Handler struct {
	service *Service
}

// NewHandler creates a KYC HTTP handler.
func NewHandler(service *Service) *Handler {

	return &Handler{
		service: service,
	}
}

// RegisterRoutes registers the protected KYC endpoints.
func (h *Handler) RegisterRoutes(
	router chi.Router,
	requireAuth func(http.Handler) http.Handler,
) {

	router.With(requireAuth).Get(
		"/api/kyc/status",
		h.GetStatus,
	)
}

// writeJSON sends a JSON HTTP response.
func writeJSON(
	w http.ResponseWriter,
	status int,
	value any,
) {

	w.Header().Set(
		"Content-Type",
		"application/json",
	)

	w.Header().Set(
		"Cache-Control",
		"no-store",
	)

	w.WriteHeader(status)

	if err := json.NewEncoder(w).Encode(value); err != nil {

		log.Printf(
			"Failed to encode KYC response: %v",
			err,
		)
	}
}

// GetStatus returns the authenticated user's KYC status.
func (h *Handler) GetStatus(
	w http.ResponseWriter,
	r *http.Request,
) {

	user, ok := auth.UserFromContext(r.Context())

	if !ok {

		writeJSON(
			w,
			http.StatusUnauthorized,
			map[string]string{
				"error": "Authentication is required",
			},
		)

		return
	}

	result, err := h.service.GetStatus(
		r.Context(),
		user.ID,
	)

	if err != nil {

		if errors.Is(err, ErrUserUnavailable) {

			writeJSON(
				w,
				http.StatusUnauthorized,
				map[string]string{
					"error": "User account is unavailable",
				},
			)

			return
		}

		log.Printf(
			"KYC status retrieval failed: %v",
			err,
		)

		writeJSON(
			w,
			http.StatusInternalServerError,
			map[string]string{
				"error": "Unable to retrieve verification status",
			},
		)

		return
	}

	writeJSON(
		w,
		http.StatusOK,
		result,
	)
}
