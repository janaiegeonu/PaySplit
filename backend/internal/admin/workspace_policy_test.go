package admin

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWorkspaceDirect(t *testing.T) {
	for _, c := range []struct {
		host, origin, forward string
		want                  int
	}{{"localhost:8080", "http://localhost:8080", "", 204}, {"127.0.0.1:8080", "", "", 204}, {"evil.invalid", "", "", 403}, {"localhost:8080", "https://evil.invalid", "", 403}, {"localhost:8080", "", "1.2.3.4", 403}} {
		r := httptest.NewRequest("GET", "http://"+c.host+"/admin", nil)
		r.Header.Set("Origin", c.origin)
		r.Header.Set("X-Forwarded-For", c.forward)
		w := httptest.NewRecorder()
		workspaceDirect(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })).ServeHTTP(w, r)
		if w.Code != c.want {
			t.Fatalf("%+v: %d", c, w.Code)
		}
	}
}
func TestWorkspaceProfileValidation(t *testing.T) {
	for _, c := range []struct {
		body string
		ok   bool
	}{{`{"firstName":"Test","lastName":"Admin","phone":"+2348012345678","currentPassword":"Synthetic-42!","confirm":true}`, true}, {`{"firstName":"Test","lastName":"Admin","phone":"123","currentPassword":"Synthetic-42!","confirm":true}`, false}, {`{"firstName":"Test","lastName":"Admin","phone":"","currentPassword":"Synthetic-42!","confirm":false}`, false}, {`{"firstName":"Test","lastName":"Admin","phone":"","currentPassword":"Synthetic-42!","confirm":true,"role":"owner"}`, false}} {
		r := httptest.NewRequest("PUT", "http://localhost/profile", strings.NewReader(c.body))
		r.Header.Set("Content-Type", "application/json")
		_, ok := decodeWorkspaceProfile(httptest.NewRecorder(), r)
		if ok != c.ok {
			t.Fatalf("unexpected validation %t", ok)
		}
	}
}
func TestWorkspaceAssets(t *testing.T) {
	w := httptest.NewRecorder()
	serveWorkspaceAsset("index.html", "text/html")(w, httptest.NewRequest("GET", "http://localhost/admin", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), "PaySplit") || w.Header().Get("Cache-Control") != "no-store" || !strings.Contains(w.Header().Get("Content-Security-Policy"), "frame-ancestors 'none'") {
		t.Fatal("asset headers or contents invalid")
	}
}
