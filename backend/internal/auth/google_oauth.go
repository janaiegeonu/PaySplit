package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/mail"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/janaiegeonu/PaySplit/backend/internal/platform/hostedassessment"
)

const googleLocalRedirect = "http://localhost:5173/api/auth/google/callback"
const googleFlowCookie = "paysplit_google_flow"

// Hosted OAuth is restricted to the dedicated assessment database and a fixed HTTPS origin.
type GoogleConfig struct {
	Enabled                                     bool
	ClientID, ClientSecret, RedirectURL, AppEnv string
	HostedOrigin                                string
	EmailPermitted                              func(string) bool
}

type googleFlow struct {
	State, Nonce, Verifier string
	Expires                int64
}
type googleClaims struct {
	Email           string `json:"email"`
	Verified        bool   `json:"email_verified"`
	FirstName       string `json:"given_name"`
	LastName        string `json:"family_name"`
	HostedDomain    string `json:"hd"`
	AuthorizedParty string `json:"azp"`
}

func googleRandom() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}
func googleEqual(a, b string) bool {
	return a != "" && b != "" && subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}
func googleClaimsAllowed(c googleClaims) bool {
	e := strings.ToLower(strings.TrimSpace(c.Email))
	a, err := mail.ParseAddress(e)
	if err != nil || a.Address != e || len(e) > 254 || !c.Verified {
		return false
	}
	// Google is authoritative for Gmail and Workspace. Other email providers
	// need a separate proof of mailbox ownership, not yet implemented.
	return strings.HasSuffix(e, "@gmail.com") || strings.TrimSpace(c.HostedDomain) != ""
}
func googleHostedOrigin(raw string) bool {
	u, e := url.Parse(raw)
	return e == nil && u.Scheme == "https" && u.User == nil && u.Hostname() != "" && strings.Contains(u.Hostname(), ".") && u.Port() == "" && u.Path == "" && u.RawQuery == "" && !u.ForceQuery && u.Fragment == "" && u.Opaque == "" && u.Host == strings.ToLower(u.Host) && raw == u.String()
}
func googleNameValid(s string) bool {
	return strings.TrimSpace(s) != "" && utf8.RuneCountInString(s) <= 80
}

// RegisterGoogleRoutes is additive: the existing password endpoints and
// session middleware are unchanged. Call once, after RegisterRoutes.
func (h *Handler) RegisterGoogleRoutes(router chi.Router, c GoogleConfig) error {
	if !c.Enabled {
		router.Get("/api/auth/google/status", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			writeJSON(w, 200, map[string]bool{"enabled": false})
		})
		return nil
	}
	if h == nil || h.service == nil || h.service.pool == nil {
		return errors.New("Google authentication database unavailable")
	}
	hosted := c.AppEnv == "hosted_customer"
	if !strings.HasSuffix(c.ClientID, ".apps.googleusercontent.com") || strings.TrimSpace(c.ClientID) != c.ClientID {
		return errors.New("GOOGLE_CLIENT_ID missing or invalid")
	}
	if strings.TrimSpace(c.ClientSecret) == "" || strings.TrimSpace(c.ClientSecret) != c.ClientSecret {
		return errors.New("GOOGLE_CLIENT_SECRET missing or has surrounding whitespace")
	}
	if h.cookie.Domain != "" {
		return errors.New("Google OAuth cookie domain policy invalid")
	}
	cookieName, cookiePath := googleFlowCookie, "/api/auth/google/callback"
	if hosted {
		if !hostedassessment.Allowed(h.service.pool, c.AppEnv) {
			return errors.New("Hosted Google OAuth assessment database policy refused")
		}
		if !googleHostedOrigin(c.HostedOrigin) {
			return errors.New("APP_BASE_URL is not a valid hosted HTTPS origin")
		}
		if c.RedirectURL != c.HostedOrigin+"/api/auth/google/callback" {
			return errors.New("GOOGLE_REDIRECT_URL must equal APP_BASE_URL plus /api/auth/google/callback")
		}
		if !h.cookie.Secure || h.cookie.Name != "__Host-paysplit_session" || c.EmailPermitted == nil {
			return errors.New("Hosted Google OAuth cookie or email policy invalid")
		}
		cookieName, cookiePath = "__Host-paysplit_google_flow", "/"
	} else if (c.AppEnv != "development" && c.AppEnv != "local" && c.AppEnv != "test") || c.RedirectURL != googleLocalRedirect || h.cookie.Secure {
		return errors.New("Google OAuth requires the local redirect and local cookie policy")
	}
	httpClient := &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	keyset := oidc.NewRemoteKeySet(oidc.ClientContext(context.Background(), httpClient), "https://www.googleapis.com/oauth2/v3/certs")
	verifier := oidc.NewVerifier("https://accounts.google.com", keyset, &oidc.Config{ClientID: c.ClientID, SupportedSigningAlgs: []string{"RS256"}})
	router.Get("/api/auth/google/status", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, 200, map[string]bool{"enabled": true})
	})
	fail := func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/auth.html?mode=login&google_error=1", http.StatusSeeOther)
	}
	cookie := func(value string, age int) *http.Cookie {
		return &http.Cookie{Name: cookieName, Value: value, Path: cookiePath, HttpOnly: true, SameSite: http.SameSiteLaxMode, MaxAge: age, Secure: hosted}
	}
	router.Get("/api/auth/google/start", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		state, e := googleRandom()
		if e != nil {
			fail(w, r)
			return
		}
		nonce, e := googleRandom()
		if e != nil {
			fail(w, r)
			return
		}
		pkce, e := googleRandom()
		if e != nil {
			fail(w, r)
			return
		}
		f := googleFlow{State: state, Nonce: nonce, Verifier: pkce, Expires: time.Now().Add(10 * time.Minute).Unix()}
		raw, _ := json.Marshal(f)
		http.SetCookie(w, cookie(base64.RawURLEncoding.EncodeToString(raw), 600))
		hash := sha256.Sum256([]byte(pkce))
		q := url.Values{"client_id": {c.ClientID}, "redirect_uri": {c.RedirectURL}, "response_type": {"code"}, "scope": {"openid email profile"}, "state": {state}, "nonce": {nonce}, "code_challenge": {base64.RawURLEncoding.EncodeToString(hash[:])}, "code_challenge_method": {"S256"}, "prompt": {"select_account"}}
		http.Redirect(w, r, "https://accounts.google.com/o/oauth2/v2/auth?"+q.Encode(), http.StatusSeeOther)
	})
	router.Get("/api/auth/google/callback", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		http.SetCookie(w, cookie("", -1))
		ck, e := r.Cookie(cookieName)
		if e != nil || r.URL.Query().Get("error") != "" {
			fail(w, r)
			return
		}
		raw, e := base64.RawURLEncoding.DecodeString(ck.Value)
		if e != nil || len(raw) > 1024 {
			fail(w, r)
			return
		}
		var f googleFlow
		q := r.URL.Query()
		if json.Unmarshal(raw, &f) != nil || !googleEqual(f.State, q.Get("state")) || len(q["state"]) != 1 || len(q["code"]) != 1 || q.Get("code") == "" || f.Nonce == "" || f.Verifier == "" || f.Expires < time.Now().Unix() || f.Expires > time.Now().Add(10*time.Minute).Unix() {
			fail(w, r)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
		defer cancel()
		form := url.Values{"client_id": {c.ClientID}, "client_secret": {c.ClientSecret}, "redirect_uri": {c.RedirectURL}, "code": {q.Get("code")}, "grant_type": {"authorization_code"}, "code_verifier": {f.Verifier}}
		req, e := http.NewRequestWithContext(ctx, http.MethodPost, "https://oauth2.googleapis.com/token", strings.NewReader(form.Encode()))
		if e != nil {
			fail(w, r)
			return
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		resp, e := httpClient.Do(req)
		if e != nil {
			fail(w, r)
			return
		}
		defer resp.Body.Close()
		var result struct {
			IDToken string `json:"id_token"`
		}
		if resp.StatusCode != 200 || json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&result) != nil || result.IDToken == "" {
			fail(w, r)
			return
		}
		token, e := verifier.Verify(ctx, result.IDToken)
		if e != nil || !googleEqual(token.Nonce, f.Nonce) || token.Subject == "" || len(token.Subject) > 255 {
			fail(w, r)
			return
		}
		var claims googleClaims
		if token.Claims(&claims) != nil || !googleClaimsAllowed(claims) || (claims.AuthorizedParty != "" && claims.AuthorizedParty != c.ClientID) || (len(token.Audience) > 1 && claims.AuthorizedParty != c.ClientID) {
			fail(w, r)
			return
		}
		if hosted && !c.EmailPermitted(strings.ToLower(strings.TrimSpace(claims.Email))) {
			fail(w, r)
			return
		}
		sessionToken, expires, e := h.googleSession(ctx, token.Subject, claims)
		if e != nil {
			fail(w, r)
			return
		}
		h.setSessionCookie(w, sessionToken, expires)
		if hosted {
			http.Redirect(w, r, "/dashboard.html", http.StatusSeeOther)
			return
		}
		http.Redirect(w, r, "/auth.html?mode=login", http.StatusSeeOther)
	})
	return nil
}

// Link only by the verified, immutable Google subject. Never silently attach
// a Google identity to an existing password account by email.
func (h *Handler) googleSession(ctx context.Context, subject string, c googleClaims) (string, time.Time, error) {
	var zero time.Time
	email := strings.ToLower(strings.TrimSpace(c.Email))
	tx, e := h.service.pool.Begin(ctx)
	if e != nil {
		return "", zero, e
	}
	defer tx.Rollback(ctx)
	if _, e = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, "google:"+subject); e != nil {
		return "", zero, e
	}
	var uid uuid.UUID
	var storedEmail, status string
	var verified bool
	e = tx.QueryRow(ctx, `SELECT id,email,account_status,email_verified_at IS NOT NULL FROM users WHERE google_subject=$1 FOR UPDATE`, subject).Scan(&uid, &storedEmail, &status, &verified)
	if errors.Is(e, pgx.ErrNoRows) {
		if !googleNameValid(c.FirstName) || !googleNameValid(c.LastName) {
			return "", zero, errors.New("Google profile requires first and last name")
		}
		var exists bool
		if e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM users WHERE lower(btrim(email))=$1)`, email).Scan(&exists); e != nil {
			return "", zero, e
		}
		if exists {
			return "", zero, errors.New("existing email account requires original sign-in")
		}
		// Existing schema requires a password hash. Generate an unknown random
		// secret and hash it with the existing auth implementation, never a dummy
		// fixed password. No local password is issued to this federated account.
		secret, e := googleRandom()
		if e != nil {
			return "", zero, e
		}
		hash, e := HashPassword(secret)
		if e != nil {
			return "", zero, e
		}
		var b [12]byte
		if _, e = rand.Read(b[:]); e != nil {
			return "", zero, e
		}
		publicID := "PS" + strings.ToUpper(hex.EncodeToString(b[:]))
		e = tx.QueryRow(ctx, `INSERT INTO users(public_id,first_name,last_name,email,password_hash,email_verified_at,google_subject) VALUES($1,$2,$3,$4,$5,now(),$6) RETURNING id`, publicID, strings.TrimSpace(c.FirstName), strings.TrimSpace(c.LastName), email, hash, subject).Scan(&uid)
		if e != nil {
			return "", zero, e
		}
		if _, e = tx.Exec(ctx, `INSERT INTO user_profiles(user_id) VALUES($1) ON CONFLICT(user_id) DO NOTHING`, uid); e != nil {
			return "", zero, e
		}
		if _, e = tx.Exec(ctx, `INSERT INTO audit_logs(actor_type,actor_id,action,entity_type,entity_id) VALUES('user',$1,'google_account_created','user',$1)`, uid); e != nil {
			return "", zero, e
		}
	} else if e != nil {
		return "", zero, e
	} else if status != "active" || !verified || !strings.EqualFold(storedEmail, email) {
		return "", zero, errors.New("account unavailable or email changed")
	}
	raw, hashed, e := generateSessionToken()
	if e != nil {
		return "", zero, e
	}
	expires := time.Now().UTC().Add(sessionLifetime)
	if _, e = tx.Exec(ctx, `INSERT INTO user_sessions(user_id,token_hash,expires_at) VALUES($1,$2,$3)`, uid, hashed, expires); e != nil {
		return "", zero, e
	}
	if _, e = tx.Exec(ctx, `INSERT INTO audit_logs(actor_type,actor_id,action,entity_type,entity_id) VALUES('user',$1,'google_login','user',$1)`, uid); e != nil {
		return "", zero, e
	}
	if e = tx.Commit(ctx); e != nil {
		return "", zero, e
	}
	return raw, expires, nil
}
