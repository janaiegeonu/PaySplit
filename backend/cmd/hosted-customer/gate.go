package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log"
	"mime"
	"net/http"
	"net/mail"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Hosted assessment gate: explicitly scoped sandbox capabilities only.
func httpsOrigin(raw string) (string, error) {
	u, e := url.Parse(raw)
	if e != nil || u == nil || u.Scheme != "https" || u.User != nil || u.Hostname() == "" || u.Port() != "" || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" || u.Host != strings.ToLower(u.Host) || !strings.Contains(u.Hostname(), ".") {
		return "", errors.New("HTTPS origin required (no trailing slash)")
	}
	return u.String(), nil
}
func allowedEmails(raw string) (map[string]bool, error) {
	m := map[string]bool{}
	for _, s := range strings.Split(raw, ",") {
		s = strings.ToLower(strings.TrimSpace(s))
		a, e := mail.ParseAddress(s)
		if e != nil || a.Address != s || len(s) > 254 {
			return nil, errors.New("valid assessment emails required")
		}
		m[s] = true
	}
	if len(m) == 0 || len(m) > 10 {
		return nil, errors.New("one to ten assessment emails required")
	}
	return m, nil
}

// Open registration is explicit; an empty or invalid allowlist never opens access.
func registrationEmails(mode, raw string) (map[string]bool, error) {
	switch mode {
	case "", "0":
		return allowedEmails(raw)
	case "1":
		return map[string]bool{"*": true}, nil
	default:
		return nil, errors.New("ASSESSMENT_OPEN_REGISTRATION must be 0 or 1")
	}
}

func emailPermitted(emails map[string]bool, raw string) bool {
	email := strings.ToLower(strings.TrimSpace(raw))
	if !emails["*"] {
		return emails[email]
	}
	a, err := mail.ParseAddress(email)
	return err == nil && a.Address == email && len(email) <= 254
}

// Bounded per-process daily budget for public signup and resend attempts.
// This limits abuse but is not a persistent or distributed quota.
type mailBudget struct {
	mu    sync.Mutex
	day   time.Time
	count int
}

func (b *mailBudget) allow(now time.Time) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.day.IsZero() || now.Sub(b.day) >= 24*time.Hour {
		b.day = now
		b.count = 0
	}
	if b.count >= 50 {
		return false
	}
	b.count++
	return true
}

var recordID = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func historyRead(method, path string) bool {
	if method != http.MethodGet {
		return false
	}
	switch path {
	case "/api/transactions", "/api/statements", "/api/salary-payments", "/api/split-executions", "/api/notifications":
		return true
	}
	if strings.HasPrefix(path, "/api/transactions/") {
		p := strings.Split(strings.TrimPrefix(path, "/api/transactions/"), "/")
		return recordID.MatchString(p[0]) && (len(p) == 1 || (len(p) == 2 && p[1] == "receipt"))
	}
	if strings.HasPrefix(path, "/api/split-executions/") {
		return recordID.MatchString(strings.TrimPrefix(path, "/api/split-executions/"))
	}
	return false
}

var notificationClaimID = regexp.MustCompile(`^(salary|split|allocation):[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func routeAllowed(method, path string) bool {
	if method == http.MethodPost && path == "/api/notifications/read-all" {
		return true
	}
	if method == http.MethodPost && strings.HasPrefix(path, "/api/notifications/") {
		parts := strings.Split(strings.TrimPrefix(path, "/api/notifications/"), "/")
		if len(parts) == 2 && parts[1] == "claim" && notificationClaimID.MatchString(parts[0]) {
			return true
		}
	}
	if historyRead(method, path) {
		return true
	}
	if path == "/api/salary-schedule" {
		return method == http.MethodGet || method == http.MethodPut
	}

	switch path {
	case "/api/notification-preferences", "/api/email-notification-preferences":
		return method == "GET" || method == "PUT"
	case "/api/account-management":
		return method == "GET"
	case "/api/account-management/name":
		return method == "PUT"
	case "/api/account-management/password", "/api/account-management/revoke-sessions":
		return method == "POST"
	case "/api/account-management/closure-review":
		return method == "GET" || method == "POST"
	case "/api/auth/register", "/api/auth/login", "/api/auth/logout", "/api/auth/resend-verification", "/api/auth/verify-email/confirm", "/api/auth/recovery/request", "/api/auth/recovery/reset":
		return method == "POST"
	case "/api/auth/verify-email":
		return method == "GET" || method == "POST"
	case "/api/auth/me":
		return method == "GET"
	case "/api/profile", "/api/profile/":
		return method == "GET" || method == "PUT"
	case "/api/wallets":
		return method == "GET" || method == "POST"
	}
	if strings.HasPrefix(path, "/api/wallets/") {
		p := strings.Split(strings.TrimPrefix(path, "/api/wallets/"), "/")
		if len(p) == 1 && len(p[0]) == 36 {
			return method == "GET" || method == "PUT"
		}
		if len(p) == 2 && len(p[0]) == 36 && p[1] == "activity" {
			return method == "GET"
		}
	}
	return false
}

type limiter struct {
	mu    sync.Mutex
	start time.Time
	count int
}

func (l *limiter) allow(now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.start.IsZero() || now.Sub(l.start) >= time.Minute {
		l.start = now
		l.count = 0
	}
	if l.count >= 15 {
		return false
	}
	l.count++
	return true
}

// Only the specific authenticated KYC routes can be enabled; no financial routes.
func kycRoute(method, path string) bool {
	switch path {
	case "/api/kyc/status", "/api/kyc/eligibility":
		return method == http.MethodGet
	case "/api/kyc/start", "/api/kyc/refresh", "/api/kyc/match-identity", "/api/kyc/finalize":
		return method == http.MethodPost
	}
	return false
}
func hostedKYCEnabled(raw string) (bool, error) {
	switch raw {
	case "", "0":
		return false, nil
	case "1":
		return true, nil
	default:
		return false, errors.New("ENABLE_HOSTED_BYTID_KYC must be 0 or 1")
	}
}
func gate(next http.Handler, health http.Handler, origins map[string]bool, emails map[string]bool, kycEnabled ...bool) http.Handler {
	lim := &limiter{}
	budget := &mailBudget{}
	kycLim := &limiter{}
	allowKYC := len(kycEnabled) >= 1 && kycEnabled[0]
	allowConfig := len(kycEnabled) >= 2 && allowKYC && kycEnabled[1]
	allowExecution := len(kycEnabled) >= 3 && allowConfig && kycEnabled[2]
	allowManual := len(kycEnabled) >= 4 && allowExecution && kycEnabled[3]
	allowAdmin := len(kycEnabled) >= 5 && kycEnabled[4]
	allowGoogle := len(kycEnabled) >= 6 && kycEnabled[5]
	googleLim := &limiter{}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store, private")
		w.Header().Set("CDN-Cache-Control", "no-store")
		w.Header().Set("Vercel-CDN-Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Robots-Tag", "noindex, nofollow")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'; form-action 'self'; base-uri 'none'")
		if r.URL.Path == "/health" || r.URL.Path == "/ready" {
			health.ServeHTTP(w, r)
			return
		}
		// Provider callbacks are not browser requests. Only the exact route bypasses
		// browser Origin checks; the flow verifies the provider secret before DB access.
		if r.URL.Path == "/webhooks/flutterwave" {
			if !allowExecution || r.Method != http.MethodPost || r.URL.RawPath != "" || r.URL.RawQuery != "" {
				log.Printf("Flutterwave webhook gate rejected: route_policy execution_enabled=%t post=%t rawpath=%t query=%t", allowExecution, r.Method == http.MethodPost, r.URL.RawPath != "", r.URL.RawQuery != "")
				http.NotFound(w, r)
				return
			}
			if len(r.Header.Values("Origin")) != 0 || r.Header.Get("Sec-Fetch-Site") == "cross-site" {
				log.Print("Flutterwave webhook gate rejected: browser_origin_policy")
				http.Error(w, "Provider callback required", 403)
				return
			}
			mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
			if r.Header.Get("Content-Type") != "" && (err != nil || (mt != "application/json" && mt != "text/plain")) {
				log.Print("Flutterwave webhook gate rejected: content_type")
				http.Error(w, "JSON required", 415)
				return
			}
			log.Print("Flutterwave webhook gate accepted")
			next.ServeHTTP(w, r)
			return
		}
		if (!routeAllowed(r.Method, r.URL.Path) && !(allowKYC && kycRoute(r.Method, r.URL.Path)) && !(allowConfig && financialConfigRoute(r.Method, r.URL.Path)) && !(allowManual && manualRoute(r.Method, r.URL.Path)) && !(allowAdmin && adminRoute(r.Method, r.URL.Path, allowExecution)) && !googleRoute(r.Method, r.URL.Path, allowGoogle)) || r.URL.RawPath != "" {
			http.NotFound(w, r)
			return
		}
		origin := r.Header.Values("Origin")
		if len(origin) > 1 || (len(origin) == 1 && !origins[origin[0]]) || (r.Method != "GET" && len(origin) != 1) {
			http.Error(w, "Origin not allowed", 403)
			return
		}
		if allowKYC && kycRoute(r.Method, r.URL.Path) && r.Method == http.MethodPost && !kycLim.allow(time.Now()) {
			http.Error(w, "Verification request limit reached; try again later", 429)
			return
		}
		if allowAdmin && adminRoute(r.Method, r.URL.Path, allowExecution) && r.Header.Get("Sec-Fetch-Site") == "cross-site" {
			http.Error(w, "Origin not allowed", 403)
			return
		}
		if allowGoogle && r.URL.Path == "/api/auth/google/start" && (!googleLim.allow(time.Now()) || r.URL.RawQuery != "") {
			http.Error(w, "Google sign-in unavailable; try again later", 429)
			return
		}
		if (allowConfig && financialConfigRoute(r.Method, r.URL.Path) || allowManual && manualRoute(r.Method, r.URL.Path) || allowAdmin && adminRoute(r.Method, r.URL.Path, allowExecution)) && r.Method != "GET" {
			if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
				http.Error(w, "Origin not allowed", 403)
				return
			}
			mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
			if err != nil || mt != "application/json" {
				http.Error(w, "JSON required", 415)
				return
			}
		}
		p := r.URL.Path
		if p == "/api/auth/recovery/reset" && !lim.allow(time.Now()) {
			http.Error(w, "Try again later", 429)
			return
		}
		if p == "/api/auth/register" || p == "/api/auth/login" || p == "/api/auth/resend-verification" || p == "/api/auth/recovery/request" {
			if !lim.allow(time.Now()) {
				http.Error(w, "Try again later", 429)
				return
			}
			mt, _, e := mime.ParseMediaType(r.Header.Get("Content-Type"))
			if e != nil || mt != "application/json" {
				http.Error(w, "JSON required", 415)
				return
			}
			raw, e := io.ReadAll(http.MaxBytesReader(w, r.Body, 16384))
			r.Body.Close()
			if e != nil {
				http.Error(w, "Invalid request", 400)
				return
			}
			d := json.NewDecoder(bytes.NewReader(raw))
			t, e := d.Token()
			if e != nil || t != json.Delim('{') {
				http.Error(w, "Invalid request", 400)
				return
			}
			seen := map[string]bool{}
			email := ""
			for d.More() {
				k, e := d.Token()
				s, ok := k.(string)
				if e != nil || !ok || seen[strings.ToLower(s)] {
					http.Error(w, "Invalid request", 400)
					return
				}
				seen[strings.ToLower(s)] = true
				var v json.RawMessage
				if d.Decode(&v) != nil {
					http.Error(w, "Invalid request", 400)
					return
				}
				if strings.EqualFold(s, "email") {
					if s != "email" || json.Unmarshal(v, &email) != nil {
						http.Error(w, "Invalid request", 400)
						return
					}
				}
			}
			if t, e = d.Token(); e != nil || t != json.Delim('}') {
				http.Error(w, "Invalid request", 400)
				return
			}
			var extra any
			if d.Decode(&extra) != io.EOF || !emailPermitted(emails, email) {
				http.Error(w, "Assessment access restricted", 403)
				return
			}
			if (emails["*"] || p == "/api/auth/recovery/request") && p != "/api/auth/login" && !budget.allow(time.Now()) {
				http.Error(w, "Registration or verification request limit reached; try again later", 429)
				return
			}
			r.Body = io.NopCloser(bytes.NewReader(raw))
		}
		next.ServeHTTP(w, r)
	})
}

func hostedFlag(raw string) (bool, error) {
	switch raw {
	case "", "0":
		return false, nil
	case "1":
		return true, nil
	default:
		return false, errors.New("Invalid hosted flag")
	}
}
func manualRoute(method, path string) bool {
	switch path {
	case "/api/split-executions/manual/status":
		return method == "GET"
	case "/api/split-executions/manual/preview", "/api/split-executions/manual/confirm":
		return method == "POST"
	}
	return false
}
func googleRoute(method, path string, enabled bool) bool {
	if method != "GET" {
		return false
	}
	switch path {
	case "/api/auth/google/status":
		return true
	case "/api/auth/google/start", "/api/auth/google/callback":
		return enabled
	}
	return false
}
func adminRoute(method, path string, execution bool) bool {
	switch path {
	case "/api/admin/login", "/api/admin/logout", "/api/admin/security/password", "/api/admin/security/recovery/request", "/api/admin/security/recovery/reset":
		return method == "POST"
	case "/api/admin/workspace/profile":
		return method == "GET" || method == "PUT"
	case "/api/admin/me", "/api/admin/overview", "/api/admin/users", "/api/admin/salary-payments", "/api/admin/audit", "/api/admin/analytics", "/api/admin/workspace/capabilities", "/api/admin/security/capability":
		return method == "GET"
	case "/api/admin/flutterwave/payins", "/api/admin/flutterwave/payins/preview", "/api/admin/flutterwave/payins/reconcile":
		return execution && method == "POST"
	}
	if method != "GET" {
		return false
	}
	for _, base := range []string{"/api/admin/users/", "/api/admin/salary-payments/", "/api/admin/split-executions/", "/api/admin/flutterwave/payins/"} {
		if !strings.HasPrefix(path, base) {
			continue
		}
		p := strings.Split(strings.TrimPrefix(path, base), "/")
		if !recordID.MatchString(p[0]) {
			return false
		}
		switch base {
		case "/api/admin/users/":
			if len(p) == 1 {
				return true
			}
			if len(p) != 2 {
				return false
			}
			switch p[1] {
			case "wallets", "beneficiaries", "split-rules", "transactions", "split-executions":
				return true
			}
		case "/api/admin/salary-payments/":
			return len(p) == 1
		case "/api/admin/split-executions/":
			return len(p) == 1 || (len(p) == 2 && p[1] == "allocations")
		case "/api/admin/flutterwave/payins/":
			return execution && len(p) == 1
		}
	}
	return false
}
