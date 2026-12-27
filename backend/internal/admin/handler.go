// Package admin exposes local, read-only administrative oversight. Admin
// sessions are independent of customer sessions and never authorize pay-ins.
package admin

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/mail"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

var ErrUnauthorized = errors.New("invalid admin credentials or session")
var ErrNotFound = errors.New("admin resource not found")
var ErrInvalid = errors.New("invalid admin input")
var idPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

type Identity struct {
	ID        string `json:"id"`
	Email     string `json:"email"`
	FirstName string `json:"firstName"`
	LastName  string `json:"lastName"`
	Role      string `json:"role"`
}
type LoginResult struct {
	Admin       Identity  `json:"admin"`
	AccessToken string    `json:"accessToken"`
	ExpiresAt   time.Time `json:"expiresAt"`
	TokenType   string    `json:"tokenType"`
}
type Query struct {
	Resource, ID, Search, UserID string
	Status, DateFrom, DateTo     string
	Limit, Offset                int
}
type Store interface {
	Login(context.Context, string, string, string) (Identity, time.Time, error)
	Read(context.Context, string, Query) (any, error)
	Logout(context.Context, string) error
}
type Handler struct {
	store  Store
	mu     sync.Mutex
	window time.Time
	count  int
}

func NewHandler(s Store) *Handler { return &Handler{store: s} }
func ValidEmail(v string) bool {
	a, e := mail.ParseAddress(v)
	return e == nil && a.Address == v && len(v) <= 254 && v == strings.ToLower(strings.TrimSpace(v))
}

// bcrypt supports at most 72 bytes, not 72 Unicode characters.
func ValidPassword(v string) bool {
	return utf8.ValidString(v) && utf8.RuneCountInString(v) >= 8 && len(v) <= 72 && strings.IndexFunc(v, unicode.IsControl) < 0
}
func ValidName(v string) bool {
	return v == strings.TrimSpace(v) && v != "" && utf8.ValidString(v) && utf8.RuneCountInString(v) <= 80 && strings.IndexFunc(v, unicode.IsControl) < 0
}
func hashToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}
func newToken() (string, error) {
	b := make([]byte, 32)
	if _, e := rand.Read(b); e != nil {
		return "", e
	}
	return "psadm_" + base64.RawURLEncoding.EncodeToString(b), nil
}
func tokenFrom(r *http.Request) (string, bool) {
	if len(r.Header.Values("Authorization")) != 1 {
		return "", false
	}
	header := r.Header.Get("Authorization")
	if !strings.HasPrefix(header, "Bearer ") {
		return "", false
	}
	v := strings.TrimPrefix(header, "Bearer ")
	if !strings.HasPrefix(v, "psadm_") || len(v) != 49 {
		return "", false
	}
	b, e := base64.RawURLEncoding.DecodeString(v[6:])
	if e != nil || len(b) != 32 || base64.RawURLEncoding.EncodeToString(b) != v[6:] {
		return "", false
	}
	return hashToken(v), true
}
func reply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func fail(w http.ResponseWriter, status int, message string) {
	reply(w, status, map[string]string{"error": message})
}
func handleError(w http.ResponseWriter, e error) {
	switch {
	case errors.Is(e, ErrUnauthorized):
		fail(w, 401, "Admin authentication required or invalid credentials")
	case errors.Is(e, ErrNotFound):
		fail(w, 404, "Admin resource not found")
	case errors.Is(e, ErrInvalid):
		fail(w, 400, "Invalid admin request")
	default:
		fail(w, 500, "Admin operation unavailable")
	}
}
func loginInput(w http.ResponseWriter, r *http.Request) (string, string, bool) {
	mt, _, e := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if e != nil || mt != "application/json" {
		return "", "", false
	}
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	t, e := d.Token()
	if e != nil || t != json.Delim('{') {
		return "", "", false
	}
	m := map[string]string{}
	for d.More() {
		t, e = d.Token()
		k, ok := t.(string)
		if e != nil || !ok || (k != "email" && k != "password") {
			return "", "", false
		}
		if _, ok = m[k]; ok {
			return "", "", false
		}
		var v *string
		if d.Decode(&v) != nil || v == nil {
			return "", "", false
		}
		m[k] = *v
	}
	t, e = d.Token()
	if e != nil || t != json.Delim('}') {
		return "", "", false
	}
	var extra any
	if d.Decode(&extra) != io.EOF {
		return "", "", false
	}
	email := strings.ToLower(strings.TrimSpace(m["email"]))
	p := m["password"]
	return email, p, ValidEmail(email) && ValidPassword(p)
}

// Global local-process rate limit. Deliberately bounded; production needs a
// distributed limiter and stronger admin authentication such as MFA.
func (h *Handler) permitLogin() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	now := time.Now()
	if now.Sub(h.window) >= time.Minute {
		h.window = now
		h.count = 0
	}
	if h.count >= 10 {
		return false
	}
	h.count++
	return true
}
func (h *Handler) Login(w http.ResponseWriter, r *http.Request) {
	adminCredentialGate.Lock()
	defer adminCredentialGate.Unlock()
	if !h.permitLogin() {
		w.Header().Set("Retry-After", "60")
		fail(w, 429, "Too many admin login attempts")
		return
	}
	email, p, ok := loginInput(w, r)
	if !ok {
		fail(w, 400, "Invalid admin login request")
		return
	}
	raw, e := newToken()
	if e != nil {
		handleError(w, e)
		return
	}
	a, expires, e := h.store.Login(r.Context(), email, p, hashToken(raw))
	if e != nil {
		handleError(w, e)
		return
	}
	reply(w, 200, LoginResult{a, raw, expires, "Bearer"})
}
func parseQuery(r *http.Request, resource, id string) (Query, error) {
	q := Query{Resource: resource, ID: id, Limit: 20}
	if id != "" && !idPattern.MatchString(id) {
		return q, ErrNotFound
	}
	v, e := url.ParseQuery(r.URL.RawQuery)
	if e != nil {
		return q, ErrInvalid
	}
	for k, values := range v {
		if len(values) != 1 {
			return q, ErrInvalid
		}
		x := values[0]
		switch k {
		case "limit", "offset":
			if resource == "me" || resource == "overview" || resource == "user" || resource == "salary-payment" || resource == "split-execution" || resource == "analytics" {
				return q, ErrInvalid
			}
			n, e := strconv.Atoi(x)
			if e != nil || n < 0 {
				return q, ErrInvalid
			}
			if k == "limit" {
				if n < 1 || n > 100 {
					return q, ErrInvalid
				}
				q.Limit = n
			} else {
				if n > 10000 {
					return q, ErrInvalid
				}
				q.Offset = n
			}
		case "q":
			if (resource != "users" && resource != "salary-payments") || len(x) > 100 || strings.IndexFunc(x, unicode.IsControl) >= 0 {
				return q, ErrInvalid
			}
			q.Search = strings.TrimSpace(x)
		case "userId":
			if resource != "salary-payments" || !idPattern.MatchString(x) {
				return q, ErrInvalid
			}
			q.UserID = x
		case "status":
			if resource != "salary-payments" {
				return q, ErrInvalid
			}
			switch x {
			case "pending", "confirmed", "failed", "reversed", "requires_reconciliation":
				q.Status = x
			default:
				return q, ErrInvalid
			}
		case "from", "to":
			if resource != "salary-payments" {
				return q, ErrInvalid
			}
			d, err := time.Parse("2006-01-02", x)
			if err != nil || d.Format("2006-01-02") != x || d.Year() < 2000 || d.Year() > 9999 {
				return q, ErrInvalid
			}
			if k == "from" {
				q.DateFrom = x
			} else {
				q.DateTo = x
			}
		default:
			return q, ErrInvalid
		}
	}
	if q.DateFrom != "" && q.DateTo != "" && q.DateFrom > q.DateTo {
		return q, ErrInvalid
	}
	return q, nil
}
func (h *Handler) Read(w http.ResponseWriter, r *http.Request, resource, id string) {
	token, ok := tokenFrom(r)
	if !ok {
		handleError(w, ErrUnauthorized)
		return
	}
	q, e := parseQuery(r, resource, id)
	if e != nil {
		handleError(w, e)
		return
	}
	result, e := h.store.Read(r.Context(), token, q)
	if e != nil {
		handleError(w, e)
		return
	}
	reply(w, 200, result)
}
func (h *Handler) Logout(w http.ResponseWriter, r *http.Request) {
	token, ok := tokenFrom(r)
	if !ok {
		handleError(w, ErrUnauthorized)
		return
	}
	if e := h.store.Logout(r.Context(), token); e != nil {
		handleError(w, e)
		return
	}
	reply(w, 200, map[string]bool{"loggedOut": true})
}

// Only direct loopback requests are supported by this local admin module.
// Do not put the local API behind a public reverse proxy.
func localOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, e := net.SplitHostPort(r.RemoteAddr)
		ip := net.ParseIP(host)
		if e != nil || ip == nil || !ip.IsLoopback() {
			fail(w, 403, "Local admin access only")
			return
		}
		next.ServeHTTP(w, r)
	})
}
