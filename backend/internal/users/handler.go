package users

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"mime"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/janaiegeonu/PaySplit/backend/internal/auth"
)

// Handler handles profile-related HTTP requests.
type Handler struct {
	service *Service
}

// NewHandler creates a profile HTTP handler.
func NewHandler(service *Service) *Handler {
	return &Handler{
		service: service,
	}
}

// RegisterRoutes registers protected profile routes.
func (h *Handler) RegisterRoutes(
	router chi.Router,
	requireAuth func(http.Handler) http.Handler,
) {

	router.Route("/api/profile", func(r chi.Router) {

		// Every profile endpoint requires authentication.
		r.Use(requireAuth)

		r.Get("/", h.GetProfile)
		r.Put("/", h.UpdateProfile)
	})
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

	// Profile information should not be cached.
	w.Header().Set(
		"Cache-Control",
		"no-store",
	)

	w.WriteHeader(status)

	if err := json.NewEncoder(w).Encode(value); err != nil {
		log.Printf(
			"Failed to encode profile response: %v",
			err,
		)
	}
}

// updateProfileRequest defines the accepted JSON fields.
type updateProfileRequest struct {
	CountryCode string `json:"countryCode"`
	PhoneNumber string `json:"phoneNumber"`
}

// ==========================================
// GET USER PROFILE
// ==========================================

func (h *Handler) GetProfile(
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

	profile, err := h.service.GetProfile(
		r.Context(),
		user.ID,
	)

	if err != nil {

		if errors.Is(err, ErrProfileUserUnavailable) {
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
			"Profile retrieval failed: %v",
			err,
		)

		writeJSON(
			w,
			http.StatusInternalServerError,
			map[string]string{
				"error": "Unable to retrieve profile",
			},
		)

		return
	}

	writeJSON(
		w,
		http.StatusOK,
		profile,
	)
}

// ==========================================
// CREATE OR UPDATE USER PROFILE
// ==========================================

func (h *Handler) UpdateProfile(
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

	// Only accept JSON request bodies.
	contentType, _, err := mime.ParseMediaType(
		r.Header.Get("Content-Type"),
	)

	if err != nil || contentType != "application/json" {
		writeJSON(
			w,
			http.StatusUnsupportedMediaType,
			map[string]string{
				"error": "Content-Type must be application/json",
			},
		)

		return
	}

	// Limit request size.
	r.Body = http.MaxBytesReader(
		w,
		r.Body,
		16*1024,
	)

	var request updateProfileRequest

	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()

	if err := decoder.Decode(&request); err != nil {
		writeJSON(
			w,
			http.StatusBadRequest,
			map[string]string{
				"error": "Invalid profile request",
			},
		)

		return
	}

	// Reject additional JSON values.
	var extra any

	if err := decoder.Decode(&extra); err != io.EOF {
		writeJSON(
			w,
			http.StatusBadRequest,
			map[string]string{
				"error": "Request must contain exactly one JSON object",
			},
		)

		return
	}

	profile, err := h.service.UpdateProfile(
		r.Context(),
		user.ID,
		UpdateProfileInput{
			CountryCode: request.CountryCode,
			PhoneNumber: request.PhoneNumber,
		},
	)

	if err != nil {

		switch {

		case errors.Is(err, ErrCountryRequired),
			errors.Is(err, ErrUnsupportedCountry),
			errors.Is(err, ErrPhoneRequired),
			errors.Is(err, ErrInvalidPhone):

			writeJSON(
				w,
				http.StatusBadRequest,
				map[string]string{
					"error": err.Error(),
				},
			)

		case errors.Is(err, ErrProfileUserUnavailable):

			writeJSON(
				w,
				http.StatusUnauthorized,
				map[string]string{
					"error": "User account is unavailable",
				},
			)

		default:

			log.Printf(
				"Profile update failed: %v",
				err,
			)

			writeJSON(
				w,
				http.StatusInternalServerError,
				map[string]string{
					"error": "Unable to save profile",
				},
			)
		}

		return
	}

	writeJSON(
		w,
		http.StatusOK,
		map[string]any{
			"message": "Profile saved successfully",
			"profile": profile,
		},
	)
}
