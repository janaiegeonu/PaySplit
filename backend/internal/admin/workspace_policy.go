package admin

import (
	"embed"
	"encoding/json"
	"io"
	"mime"
	"net"
	"net/http"
	"regexp"
)

//go:embed workspace/*
var workspaceFS embed.FS

// The existing local admin middleware is retained. The UI additionally refuses
// forwarded requests and unexpected hosts. Never expose admin APIs by proxy.
func workspaceDirect(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, e := net.SplitHostPort(r.Host)
		if e != nil {
			host = r.Host
		}
		if (host != "localhost" && host != "127.0.0.1" && host != "::1" && host != "[::1]") || r.Header.Get("Forwarded") != "" || r.Header.Get("X-Forwarded-For") != "" || r.Header.Get("X-Forwarded-Host") != "" || r.Header.Get("X-Forwarded-Proto") != "" {
			fail(w, 403, "Direct local admin access only")
			return
		}
		if o := r.Header.Get("Origin"); o != "" && o != "http://"+r.Host && o != "https://"+r.Host {
			fail(w, 403, "Cross-origin request rejected")
			return
		}
		next.ServeHTTP(w, r)
	})
}
func serveWorkspaceAsset(name, contentType string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", contentType)
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self'; connect-src 'self'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'")
		b, e := workspaceFS.ReadFile("workspace/" + name)
		if e != nil {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(b)
	}
}

var adminPhonePattern = regexp.MustCompile(`^\+[1-9][0-9]{7,14}$`)

type workspaceProfileInput struct {
	FirstName       string `json:"firstName"`
	LastName        string `json:"lastName"`
	Phone           string `json:"phone"`
	CurrentPassword string `json:"currentPassword"`
	Confirm         bool   `json:"confirm"`
}

func decodeWorkspaceProfile(w http.ResponseWriter, r *http.Request) (workspaceProfileInput, bool) {
	var v workspaceProfileInput
	mt, _, e := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if e != nil || mt != "application/json" {
		return v, false
	}
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	d.DisallowUnknownFields()
	if d.Decode(&v) != nil {
		return v, false
	}
	var extra any
	if d.Decode(&extra) != io.EOF {
		return v, false
	}
	return v, v.Confirm && ValidName(v.FirstName) && ValidName(v.LastName) && (v.Phone == "" || adminPhonePattern.MatchString(v.Phone)) && ValidPassword(v.CurrentPassword)
}
