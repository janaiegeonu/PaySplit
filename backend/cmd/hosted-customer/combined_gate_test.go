package main

import "testing"

func TestCombinedRouteScope(t *testing.T) {
	if !manualRoute("GET", "/api/split-executions/manual/status") || !manualRoute("POST", "/api/split-executions/manual/confirm") || manualRoute("GET", "/api/split-executions/manual/confirm") {
		t.Fatal("manual route scope")
	}
	if googleRoute("GET", "/api/auth/google/start", false) || !googleRoute("GET", "/api/auth/google/status", false) || !googleRoute("GET", "/api/auth/google/callback", true) || googleRoute("POST", "/api/auth/google/callback", true) {
		t.Fatal("Google route scope")
	}
	if !adminRoute("GET", "/api/admin/users", false) || adminRoute("POST", "/api/admin/flutterwave/payins", false) || !adminRoute("POST", "/api/admin/flutterwave/payins", true) || adminRoute("POST", "/api/admin/users", true) || adminRoute("GET", "/api/admin/users/not-a-uuid", true) {
		t.Fatal("admin route scope")
	}
}
