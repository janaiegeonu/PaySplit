package salaryschedule

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"mime"
	"net/http"
	"time"
)

// Store only reads or updates the schedule of the supplied authenticated user.
type Store interface {
	GetDay(ctx context.Context, userID string) (day *int, hasProfile bool, err error)
	SetDay(ctx context.Context, userID string, day int) (hasProfile bool, err error)
}

type Handler struct {
	store  Store
	userID func(*http.Request) (string, bool)
	now    func() time.Time
	loc    *time.Location
}

func NewHandler(store Store, userID func(*http.Request) (string, bool)) (*Handler, error) {
	if store == nil || userID == nil {
		return nil, errors.New("salary schedule dependencies are required")
	}
	loc, err := time.LoadLocation("Africa/Lagos")
	if err != nil {
		return nil, err
	}
	return &Handler{store: store, userID: userID, now: time.Now, loc: loc}, nil
}

func respond(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil {
		log.Print("salary schedule response encoding failed")
	}
}
func reject(w http.ResponseWriter, status int, message string) {
	respond(w, status, map[string]string{"error": message})
}
func internalError(w http.ResponseWriter, err error) {
	log.Printf("salary schedule operation failed: error_type=%T", err)
	reject(w, 500, "Unable to process salary schedule")
}

func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	id, ok := h.userID(r)
	if !ok || id == "" {
		reject(w, 401, "Authentication is required")
		return
	}
	day, exists, err := h.store.GetDay(r.Context(), id)
	if err != nil {
		internalError(w, err)
		return
	}
	result, err := makeSchedule(day, exists, h.now(), h.loc)
	if err != nil {
		internalError(w, err)
		return
	}
	respond(w, 200, result)
}

// Decode exactly one object with exactly one integer key, rejecting duplicate
// keys, null, fractional numbers, extra values, and client-supplied user IDs.
func decodeDay(r io.Reader) (int, error) {
	d := json.NewDecoder(r)
	token, err := d.Token()
	if err != nil || token != json.Delim('{') {
		return 0, ErrInvalidDay
	}
	token, err = d.Token()
	if err != nil || token != "expectedSalaryDay" {
		return 0, ErrInvalidDay
	}
	var day *int
	if err := d.Decode(&day); err != nil || day == nil {
		return 0, ErrInvalidDay
	}
	token, err = d.Token()
	if err != nil || token != json.Delim('}') {
		return 0, ErrInvalidDay
	}
	var extra any
	if err := d.Decode(&extra); err != io.EOF {
		return 0, ErrInvalidDay
	}
	if err := validateDay(*day); err != nil {
		return 0, err
	}
	return *day, nil
}

func (h *Handler) Put(w http.ResponseWriter, r *http.Request) {
	id, ok := h.userID(r)
	if !ok || id == "" {
		reject(w, 401, "Authentication is required")
		return
	}
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" {
		reject(w, 415, "Content-Type must be application/json")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1024)
	day, err := decodeDay(r.Body)
	if err != nil {
		reject(w, 400, ErrInvalidDay.Error())
		return
	}
	exists, err := h.store.SetDay(r.Context(), id, day)
	if err != nil {
		internalError(w, err)
		return
	}
	if !exists {
		reject(w, 409, "Complete your profile before setting your salary day")
		return
	}
	result, err := makeSchedule(&day, true, h.now(), h.loc)
	if err != nil {
		internalError(w, err)
		return
	}
	respond(w, 200, result)
}
