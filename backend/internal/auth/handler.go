package auth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"log"
	"net"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
)

type VerificationMailer interface {
	SendVerification(
		ctx context.Context,
		recipient string,
		token string,
	) error
}

type CookieConfig struct {
	Name   string
	Domain string
	Secure bool
}

type Handler struct {
	service *Service
	mailer  VerificationMailer
	cookie  CookieConfig
}

func NewHandler(
	service *Service,
	mailer VerificationMailer,
	cookie CookieConfig,
) *Handler {
	if cookie.Name == "" {
		cookie.Name = "paysplit_session"
	}

	return &Handler{
		service: service,
		mailer:  mailer,
		cookie:  cookie,
	}
}

func (h *Handler) RegisterRoutes(router chi.Router) {
	router.Route("/api/auth", func(r chi.Router) {
		r.Post("/register", h.Register)
		r.Post("/verify-email", h.VerifyEmail)
		r.Get("/verify-email", h.VerifyEmailLink)
		r.Post("/verify-email/confirm", h.VerifyEmailConfirm)
		r.Post("/resend-verification", h.ResendVerification)
		r.Post("/login", h.Login)
		r.Post("/logout", h.Logout)

		r.With(h.RequireAuth).Get("/me", h.Me)
	})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)

	if err := json.NewEncoder(w).Encode(value); err != nil {
		log.Printf("Failed to encode HTTP response: %v", err)
	}
}

func decodeJSON(
	w http.ResponseWriter,
	r *http.Request,
	destination any,
) error {
	r.Body = http.MaxBytesReader(w, r.Body, 16*1024)

	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()

	if err := decoder.Decode(destination); err != nil {
		return fmt.Errorf("invalid request body: %w", err)
	}

	// Reject additional JSON values after the first object.
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return fmt.Errorf("request must contain exactly one JSON object")
	}

	return nil
}

// ==========================================
// REGISTRATION
// ==========================================

type registerRequest struct {
	FirstName       string `json:"firstName"`
	LastName        string `json:"lastName"`
	Email           string `json:"email"`
	Password        string `json:"password"`
	ConfirmPassword string `json:"confirmPassword"`
}

func (h *Handler) Register(w http.ResponseWriter, r *http.Request) {
	if h.mailer == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{
			"error": "Email verification is temporarily unavailable",
		})
		return
	}

	var request registerRequest

	if err := decodeJSON(w, r, &request); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{
			"error": "Invalid registration request",
		})
		return
	}

	// Validate before asking the service to perform password hashing.
	if _, err := validateName(request.FirstName); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{
			"error": "A valid first name is required",
		})
		return
	}

	if _, err := validateName(request.LastName); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{
			"error": "A valid last name is required",
		})
		return
	}

	if _, err := normalizeEmail(request.Email); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{
			"error": "A valid email address is required",
		})
		return
	}

	if request.Password != request.ConfirmPassword {
		writeJSON(w, http.StatusBadRequest, map[string]string{
			"error": "Passwords do not match",
		})
		return
	}

	if err := validatePassword(request.Password); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{
			"error": err.Error(),
		})
		return
	}

	result, err := h.service.Register(r.Context(), RegisterInput{
		FirstName:       request.FirstName,
		LastName:        request.LastName,
		Email:           request.Email,
		Password:        request.Password,
		ConfirmPassword: request.ConfirmPassword,
	})

	if err != nil {
		if errors.Is(err, ErrEmailAlreadyRegistered) {
			writeJSON(w, http.StatusConflict, map[string]string{
				"error": "An account with this email already exists",
			})
			return
		}

		log.Printf("Registration failed: %v", err)

		writeJSON(w, http.StatusInternalServerError, map[string]string{
			"error": "Account registration could not be completed",
		})
		return
	}

	// Send the raw token only through the verification email.
	// It is never included in the API response.
	if err := h.mailer.SendVerification(
		r.Context(),
		request.Email,
		result.VerificationToken,
	); err != nil {
		log.Printf(
			"Verification email delivery failed for public ID %s: %v",
			result.PublicID,
			err,
		)

		writeJSON(w, http.StatusServiceUnavailable, map[string]string{
			"message": "Your account was created, but the verification email could not be sent. Please request another verification email.",
		})
		return
	}

	writeJSON(w, http.StatusAccepted, map[string]string{
		"message":  "Account created. Please check your email to verify your address.",
		"publicId": result.PublicID,
	})
}

// ==========================================
// RESEND VERIFICATION
// ==========================================

type resendVerificationRequest struct {
	Email string `json:"email"`
}

func (h *Handler) ResendVerification(
	w http.ResponseWriter,
	r *http.Request,
) {
	var request resendVerificationRequest

	if err := decodeJSON(w, r, &request); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{
			"error": "Invalid request",
		})
		return
	}

	if _, err := normalizeEmail(request.Email); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{
			"error": "A valid email address is required",
		})
		return
	}

	if h.mailer == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{
			"error": "Email verification is temporarily unavailable",
		})
		return
	}

	token, err := h.service.ResendVerification(
		r.Context(),
		request.Email,
	)

	if err != nil {
		log.Printf("Verification resend failed: %v", err)

		writeJSON(w, http.StatusInternalServerError, map[string]string{
			"error": "Verification request could not be processed",
		})
		return
	}

	// Do not disclose whether the supplied address has an account.
	if token != "" {
		if err := h.mailer.SendVerification(
			r.Context(),
			request.Email,
			token,
		); err != nil {
			log.Printf("Verification resend email delivery failed: %v", err)
		}
	}

	writeJSON(w, http.StatusAccepted, map[string]string{
		"message": "If an eligible unverified account exists, a verification email will be sent.",
	})
}

// ==========================================
// EMAIL VERIFICATION
// ==========================================

type verifyEmailRequest struct {
	Token string `json:"token"`
}

func (h *Handler) VerifyEmail(w http.ResponseWriter, r *http.Request) {
	var request verifyEmailRequest

	if err := decodeJSON(w, r, &request); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{
			"error": "Invalid verification request",
		})
		return
	}

	if err := h.service.VerifyEmail(r.Context(), request.Token); err != nil {
		if errors.Is(err, ErrInvalidVerificationToken) {
			writeJSON(w, http.StatusBadRequest, map[string]string{
				"error": "This verification link is invalid, expired, or already used",
			})
			return
		}

		log.Printf("Email verification failed: %v", err)

		writeJSON(w, http.StatusInternalServerError, map[string]string{
			"error": "Email verification could not be completed",
		})
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{
		"message": "Email verified successfully. You can now sign in.",
	})
}

// VerifyEmailLink handles the link sent through email.
var verificationPage = template.Must(
	template.New("verification").Parse(`
<!doctype html>
<html>
<head>
    <meta charset="utf-8">
    <meta name="viewport" content="width=device-width, initial-scale=1">
    <title>Verify your PaySplit email</title>
</head>
<body>
    <main>
        <h2>Verify your email address</h2>
        <p>Click the button below to confirm your email address.</p>

        <form method="POST" action="/api/auth/verify-email/confirm">
            <input type="hidden" name="token" value="{{.Token}}">
            <button type="submit">Verify my email</button>
        </form>
    </main>
</body>
</html>
`),
)

func (h *Handler) VerifyEmailLink(
	w http.ResponseWriter,
	r *http.Request,
) {
	token := r.URL.Query().Get("token")

	if _, err := hashVerificationToken(token); err != nil {
		http.Error(
			w,
			"This verification link is invalid.",
			http.StatusBadRequest,
		)
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; form-action 'self'")

	err := verificationPage.Execute(w, struct {
		Token string
	}{
		Token: token,
	})

	if err != nil {
		log.Printf("Failed to render verification page: %v", err)
	}
}

// VerifyEmailConfirm processes the user's explicit confirmation.
func (h *Handler) VerifyEmailConfirm(
	w http.ResponseWriter,
	r *http.Request,
) {
	r.Body = http.MaxBytesReader(w, r.Body, 16*1024)

	if err := r.ParseForm(); err != nil {
		http.Error(w, "Invalid verification request.", http.StatusBadRequest)
		return
	}

	token := r.FormValue("token")

	err := h.service.VerifyEmail(r.Context(), token)

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")

	if errors.Is(err, ErrInvalidVerificationToken) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `
			<h2>Verification link unavailable</h2>
			<p>This link is invalid, expired, or has already been used.</p>
		`)
		return
	}

	if err != nil {
		log.Printf("Email confirmation failed: %v", err)
		http.Error(w, "Verification could not be completed.", http.StatusInternalServerError)
		return
	}

	_, _ = io.WriteString(w, `
		<h2>Email verified successfully!</h2>
		<p>Your PaySplit account is now ready for sign-in.</p>
	`)
}

// ==========================================
// LOGIN
// ==========================================

type loginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

func remoteIPAddress(remoteAddress string) string {
	host, _, err := net.SplitHostPort(remoteAddress)
	if err != nil {
		return ""
	}

	return host
}

func (h *Handler) setSessionCookie(
	w http.ResponseWriter,
	token string,
	expiresAt time.Time,
) {
	http.SetCookie(w, &http.Cookie{
		Name:     h.cookie.Name,
		Value:    token,
		Path:     "/",
		Domain:   h.cookie.Domain,
		Expires:  expiresAt,
		MaxAge:   int(time.Until(expiresAt).Seconds()),
		HttpOnly: true,
		Secure:   h.cookie.Secure,
		SameSite: http.SameSiteLaxMode,
	})
}

func (h *Handler) clearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     h.cookie.Name,
		Value:    "",
		Path:     "/",
		Domain:   h.cookie.Domain,
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   h.cookie.Secure,
		SameSite: http.SameSiteLaxMode,
	})
}

func (h *Handler) Login(w http.ResponseWriter, r *http.Request) {
	var request loginRequest

	if err := decodeJSON(w, r, &request); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{
			"error": "Invalid login request",
		})
		return
	}

	result, err := h.service.Login(r.Context(), LoginInput{
		Email:     request.Email,
		Password:  request.Password,
		IPAddress: remoteIPAddress(r.RemoteAddr),
		UserAgent: r.UserAgent(),
	})

	if err != nil {
		switch {
		case errors.Is(err, ErrInvalidCredentials):
			writeJSON(w, http.StatusUnauthorized, map[string]string{
				"error": "Invalid email or password",
			})

		case errors.Is(err, ErrEmailNotVerified):
			writeJSON(w, http.StatusForbidden, map[string]string{
				"error": "Please verify your email before signing in",
			})

		case errors.Is(err, ErrAccountUnavailable):
			writeJSON(w, http.StatusForbidden, map[string]string{
				"error": "This account is currently unavailable",
			})

		default:
			log.Printf("Login failed: %v", err)

			writeJSON(w, http.StatusInternalServerError, map[string]string{
				"error": "Login could not be completed",
			})
		}

		return
	}

	// The session token is delivered only through the HttpOnly cookie.
	h.setSessionCookie(w, result.SessionToken, result.ExpiresAt)

	writeJSON(w, http.StatusOK, map[string]string{
		"message":  "Login successful",
		"publicId": result.PublicID,
	})
}

// ==========================================
// AUTHENTICATION MIDDLEWARE
// ==========================================

type userContextKey struct{}

func (h *Handler) RequireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(h.cookie.Name)

		if err != nil {
			writeJSON(w, http.StatusUnauthorized, map[string]string{
				"error": "Authentication is required",
			})
			return
		}

		user, err := h.service.AuthenticateSession(
			r.Context(),
			cookie.Value,
		)

		if err != nil {
			h.clearSessionCookie(w)

			writeJSON(w, http.StatusUnauthorized, map[string]string{
				"error": "Your session is invalid or expired",
			})
			return
		}

		ctx := context.WithValue(r.Context(), userContextKey{}, user)

		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// ==========================================
// CURRENT USER
// ==========================================

func (h *Handler) Me(w http.ResponseWriter, r *http.Request) {
	user, ok := r.Context().Value(userContextKey{}).(*SessionUser)

	if !ok || user == nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{
			"error": "Authentication is required",
		})
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"publicId":  user.PublicID,
		"email":     user.Email,
		"firstName": user.FirstName,
		"lastName":  user.LastName,
	})
}

// ==========================================
// LOGOUT
// ==========================================

func (h *Handler) Logout(w http.ResponseWriter, r *http.Request) {
	cookie, err := r.Cookie(h.cookie.Name)

	if err == nil {
		err = h.service.RevokeSession(r.Context(), cookie.Value)

		if err != nil && !errors.Is(err, ErrInvalidSession) {
			log.Printf("Session revocation failed: %v", err)

			writeJSON(w, http.StatusInternalServerError, map[string]string{
				"error": "Logout could not be completed",
			})
			return
		}
	}

	h.clearSessionCookie(w)
	w.WriteHeader(http.StatusNoContent)
}
