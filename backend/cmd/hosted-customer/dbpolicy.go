package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const assessmentDB = "paysplit_assessment"
const assessmentVersion int64 = 31

var neonHost = regexp.MustCompile(`^ep-[a-z0-9-]+(?:\.[a-z0-9-]+)+\.neon\.tech$`)

// Only a dedicated direct Neon endpoint, with verified TLS. Do not accept
// arbitrary libpq parameters, alternate hosts, or environment fallbacks.
func normalizeURI(raw string) (string, error) {
	bad := errors.New("dedicated direct Neon assessment URI required")
	u, e := url.Parse(strings.TrimSpace(raw))
	if e != nil || u == nil || (u.Scheme != "postgresql" && u.Scheme != "postgres") || u.User == nil || u.User.Username() == "" || u.Fragment != "" || u.Opaque != "" {
		return "", bad
	}
	p, ok := u.User.Password()
	if !ok || p == "" {
		return "", bad
	}
	if !neonHost.MatchString(u.Hostname()) || strings.Contains(u.Hostname(), "-pooler") || (u.Port() != "" && u.Port() != "5432") || u.Path != "/"+assessmentDB {
		return "", bad
	}
	q, e := url.ParseQuery(u.RawQuery)
	if e != nil {
		return "", bad
	}
	for k, v := range q {
		if len(v) != 1 || (k != "sslmode" && k != "channel_binding" && k != "sslrootcert") {
			return "", bad
		}
	}
	// Force hostname + CA verification. pgx uses the OS roots when no
	// custom root CA is supplied. No user-provided certificate file paths.
	u.RawQuery = "sslmode=verify-full"
	return u.String(), nil
}

func listenPort(raw string) (string, error) {
	if raw == "" {
		raw = "10000"
	}
	n, e := strconv.Atoi(raw)
	if e != nil || n < 1 || n > 65535 {
		return "", errors.New("invalid PORT")
	}
	return strconv.Itoa(n), nil
}

type databaseCheck func(context.Context) error

func hostedHandler(check databaseCheck) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Robots-Tag", "noindex, nofollow")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
		reply := func(code int, body map[string]any) { w.WriteHeader(code); _ = json.NewEncoder(w).Encode(body) }
		if r.URL.Path != "/health" && r.URL.Path != "/ready" {
			reply(404, map[string]any{"status": "not_found"})
			return
		}
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", "GET")
			reply(405, map[string]any{"status": "method_not_allowed"})
			return
		}
		if r.URL.RawQuery != "" {
			reply(400, map[string]any{"status": "invalid_request"})
			return
		}
		if r.URL.Path == "/health" {
			reply(200, map[string]any{"status": "ok", "service": "paysplit-hosted-customer", "mode": "hosted_customer_limited"})
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		if check == nil || check(ctx) != nil {
			reply(503, map[string]any{"status": "unavailable", "mode": "hosted_customer_limited"})
			return
		}
		reply(200, map[string]any{"status": "ready", "database": "connected", "schemaVersion": assessmentVersion, "mode": "hosted_customer_limited"})
	})
}
