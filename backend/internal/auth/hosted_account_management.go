package auth

import (
	"context"
	"errors"
	"github.com/go-chi/chi/v5"
	"github.com/janaiegeonu/PaySplit/backend/internal/platform/hostedassessment"
	"net/http"
)

// Only this server-owned context key can authorize an explicit hosted origin.
type hostedAccountMutationKey struct{}

func hostedAccountMutation(origin string, fn http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !hostedassessment.SameOriginJSON(r, origin) {
			accountManagementHeaders(w)
			accountManagementFail(w, 403, "Same-origin JSON request required")
			return
		}
		fn(w, r.WithContext(context.WithValue(r.Context(), hostedAccountMutationKey{}, true)))
	}
}

// Reuse existing audited, password-confirmed operations. Do not register the
// local SMTP recovery routes or any administrator/financial operations here.
func (h *Handler) RegisterHostedAccountManagementRoutes(router chi.Router, env, origin string, requireAuth func(http.Handler) http.Handler) error {
	if h == nil || h.service == nil || router == nil || requireAuth == nil || !hostedassessment.Allowed(h.service.pool, env) || !hostedassessment.ValidOrigin(origin) {
		return errors.New("hosted assessment account management configuration required")
	}
	r := router.With(requireAuth)
	r.Get("/api/account-management", h.accountManagementGet)
	r.Put("/api/account-management/name", hostedAccountMutation(origin, h.accountManagementMutation(true)))
	r.Post("/api/account-management/revoke-sessions", hostedAccountMutation(origin, h.accountManagementMutation(false)))
	r.Post("/api/account-management/password", hostedAccountMutation(origin, h.changeAccountPassword))
	r.Get("/api/account-management/closure-review", h.closureReviewGet)
	r.Post("/api/account-management/closure-review", hostedAccountMutation(origin, h.closureReviewPost))
	return nil
}
