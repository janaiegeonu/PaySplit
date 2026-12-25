package auth

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestClosureReviewValidation(t *testing.T) {
	for _, c := range []struct {
		body string
		ok   bool
	}{{`{"currentPassword":"test-synthetic","confirm":true}`, true}, {`{"currentPassword":"test-synthetic","confirm":false}`, false}, {`{"currentPassword":"","confirm":true}`, false}, {`{"currentPassword":"test-synthetic","confirm":true,"userId":"other"}`, false}, {`{"currentPassword":"test-synthetic","confirm":true} {}`, false}} {
		r := httptest.NewRequest("POST", "http://localhost/review", strings.NewReader(c.body))
		r.Header.Set("Content-Type", "application/json")
		_, err := decodeClosureReview(httptest.NewRecorder(), r)
		if (err == nil) != c.ok {
			t.Fatalf("unexpected validation: %v", err)
		}
	}
}
