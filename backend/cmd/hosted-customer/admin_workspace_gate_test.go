package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHostedAdminWorkspaceGateway(t *testing.T) {
	const origin = "https://assessment.example.com"
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })
	for _, c := range []struct {
		method, path, origin, media, site string
		enabled                           bool
		want                              int
	}{
		{"GET", "/api/admin/workspace/profile", "", "", "same-origin", true, 204},
		{"PUT", "/api/admin/workspace/profile", origin, "application/json", "same-origin", true, 204},
		{"GET", "/api/admin/analytics", "", "", "same-origin", true, 204},
		{"GET", "/api/admin/workspace/capabilities", "", "", "same-origin", true, 204},
		{"GET", "/api/admin/security/capability", "", "", "same-origin", true, 204},
		{"POST", "/api/admin/security/recovery/request", origin, "application/json", "same-origin", true, 204},
		{"POST", "/api/admin/security/recovery/reset", origin, "application/json", "same-origin", true, 204},
		{"POST", "/api/admin/security/password", origin, "application/json", "same-origin", true, 204},
		{"GET", "/api/admin/split-executions/12345678-1234-1234-1234-123456789abc", "", "", "same-origin", true, 204},
		{"PUT", "/api/admin/workspace/profile", "https://wrong.example.com", "application/json", "same-origin", true, 403},
		{"PUT", "/api/admin/workspace/profile", "", "application/json", "same-origin", true, 403},
		{"POST", "/api/admin/security/password", origin, "text/plain", "same-origin", true, 415},
		{"GET", "/api/admin/workspace/profile", "", "", "cross-site", true, 403},
		{"GET", "/api/admin/workspace/profile", "", "", "same-origin", false, 404},
		{"DELETE", "/api/admin/workspace/profile", origin, "application/json", "same-origin", true, 404},
		{"POST", "/api/admin/workspace/capabilities", origin, "application/json", "same-origin", true, 404},
	} {
		r := httptest.NewRequest(c.method, c.path, nil)
		if c.origin != "" {
			r.Header.Set("Origin", c.origin)
		}
		if c.media != "" {
			r.Header.Set("Content-Type", c.media)
		}
		r.Header.Set("Sec-Fetch-Site", c.site)
		w := httptest.NewRecorder()
		gate(next, next, map[string]bool{origin: true}, nil, false, false, false, false, c.enabled, false).ServeHTTP(w, r)
		if w.Code != c.want {
			t.Errorf("%s %s: got %d want %d", c.method, c.path, w.Code, c.want)
		}
	}
}
