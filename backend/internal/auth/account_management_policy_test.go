package auth

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAccountManagementPolicy(t *testing.T) {
	for _, s := range []string{"Janai", "O'Connor", "Ada-Eze", "Élodie", "李"} {
		if !accountManagementName(s) {
			t.Fatalf("valid name rejected: %q", s)
		}
	}
	for _, s := range []string{"", "---", " a ", "a1", "<b>", "a\nB", strings.Repeat("a", 101)} {
		if accountManagementName(s) {
			t.Fatalf("invalid name accepted: %q", s)
		}
	}
	for _, c := range []struct {
		body      string
		names, ok bool
	}{
		{`{"firstName":" Ada ","lastName":"Eze","currentPassword":"example","confirm":true}`, true, true},
		{`{"currentPassword":"example","confirm":true}`, false, true},
		{`{"currentPassword":"example","confirm":false}`, false, false},
		{`{"currentPassword":"example","confirm":true,"userId":"foreign"}`, false, false},
		{`{"firstName":"Ada","currentPassword":"example","confirm":true}`, false, false},
		{`{"firstName":"Ada","lastName":"2","currentPassword":"example","confirm":true}`, true, false},
		{`{"currentPassword":"example","confirm":true} {}`, false, false},
		{`{"currentPassword":"","confirm":true}`, false, false},
	} {
		r := httptest.NewRequest("POST", "http://localhost:8080/", strings.NewReader(c.body))
		_, e := decodeAccountManagement(httptest.NewRecorder(), r, c.names)
		if (e == nil) != c.ok {
			t.Fatalf("unexpected result: %v", e)
		}
	}
	r := httptest.NewRequest("POST", "http://localhost:8080/", nil)
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Origin", "http://localhost:5173")
	if !accountManagementOrigin(r) {
		t.Fatal("local rejected")
	}
	r.Header.Set("Origin", "https://example.invalid")
	if accountManagementOrigin(r) {
		t.Fatal("external origin accepted")
	}
	r.Header.Set("Origin", "http://localhost:5173")
	r.Header.Set("Sec-Fetch-Site", "cross-site")
	if accountManagementOrigin(r) {
		t.Fatal("cross-site accepted")
	}
}
