package auth

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
)

type closureReviewInput struct {
	CurrentPassword string `json:"currentPassword"`
	Confirm         bool   `json:"confirm"`
}

func decodeClosureReview(w http.ResponseWriter, r *http.Request) (closureReviewInput, error) {
	var v closureReviewInput
	mt, _, e := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if e != nil || mt != "application/json" {
		return v, errors.New("JSON required")
	}
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	d.DisallowUnknownFields()
	if e = d.Decode(&v); e != nil || !v.Confirm || len(v.CurrentPassword) < 1 || len(v.CurrentPassword) > 512 {
		return v, errors.New("Enter your current password and confirm the review request")
	}
	var extra any
	if d.Decode(&extra) != io.EOF {
		return v, errors.New("Invalid request")
	}
	return v, nil
}
