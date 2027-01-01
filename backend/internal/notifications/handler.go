package notifications

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"time"
)

var ErrNotFound = errors.New("notification not found")
var ownerID = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
var eventID = regexp.MustCompile(`^(salary|split|allocation):[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

type Preferences struct {
	SalaryReceived   bool `json:"salaryReceived"`
	SplitCompleted   bool `json:"splitCompleted"`
	AllocationAlerts bool `json:"allocationAlerts"`
}
type Event struct {
	ID               string     `json:"id"`
	Kind             string     `json:"kind"`
	Title            string     `json:"title"`
	Message          string     `json:"message"`
	Amount           *int64     `json:"amountKobo"`
	OccurredAt       time.Time  `json:"occurredAt"`
	SalaryPaymentID  string     `json:"salaryPaymentId"`
	SplitExecutionID *string    `json:"splitExecutionId"`
	AllocationID     *string    `json:"allocationId"`
	FinancialStatus  string     `json:"financialStatus"`
	ReadAt           *time.Time `json:"readAt"`
	Simulated        bool       `json:"simulated"`
}
type Page struct {
	Notifications []Event `json:"notifications"`
	UnreadCount   int64   `json:"unreadCount"`
	Limit         int     `json:"limit"`
	Offset        int     `json:"offset"`
	HasMore       bool    `json:"hasMore"`
	Scope         string  `json:"scope"`
}
type Filter struct {
	Limit, Offset int
	UnreadOnly    bool
}
type Store interface {
	List(context.Context, string, Filter) (Page, error)
	Preferences(context.Context, string) (Preferences, error)
	UpdatePreferences(context.Context, string, Preferences) (Preferences, error)
	MarkRead(context.Context, string, string) (time.Time, error)
	MarkAllRead(context.Context, string) (int64, error)
}
type Handler struct {
	store Store
	owner func(*http.Request) (string, bool)
}

func NewHandler(s Store, owner func(*http.Request) (string, bool)) *Handler {
	return &Handler{s, owner}
}
func reply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func reject(w http.ResponseWriter, status int, msg string) {
	reply(w, status, map[string]string{"error": msg})
}
func (h *Handler) user(w http.ResponseWriter, r *http.Request) (string, bool) {
	u, ok := h.owner(r)
	if !ok || !ownerID.MatchString(u) {
		reject(w, 401, "Authentication is required")
		return "", false
	}
	return u, true
}
func parseFilter(raw string) (Filter, error) {
	f := Filter{Limit: 20}
	q, e := url.ParseQuery(raw)
	if e != nil {
		return f, e
	}
	for k, v := range q {
		if len(v) != 1 {
			return f, errors.New("duplicate filter")
		}
		switch k {
		case "limit", "offset":
			n, e := strconv.Atoi(v[0])
			if e != nil {
				return f, e
			}
			if k == "limit" {
				f.Limit = n
			} else {
				f.Offset = n
			}
		case "unreadOnly":
			if v[0] != "true" && v[0] != "false" {
				return f, errors.New("invalid unread filter")
			}
			f.UnreadOnly = v[0] == "true"
		default:
			return f, errors.New("unknown filter")
		}
	}
	if f.Limit < 1 || f.Limit > 100 || f.Offset < 0 || f.Offset > 100000 {
		return f, errors.New("invalid pagination")
	}
	return f, nil
}

// Strict object decoder: exact keys, booleans only, no duplicates or trailing data.
func readBooleans(w http.ResponseWriter, r *http.Request, keys ...string) (map[string]bool, bool) {
	bad := func() (map[string]bool, bool) { reject(w, 400, "Invalid notification request"); return nil, false }
	mt, _, e := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if e != nil || mt != "application/json" {
		return bad()
	}
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
	tok, e := d.Token()
	if e != nil || tok != json.Delim('{') {
		return bad()
	}
	allowed := map[string]bool{}
	for _, k := range keys {
		allowed[k] = true
	}
	m := map[string]bool{}
	for d.More() {
		tok, e = d.Token()
		k, ok := tok.(string)
		_, dup := m[k]
		if e != nil || !ok || !allowed[k] || dup {
			return bad()
		}
		var b *bool
		if d.Decode(&b) != nil || b == nil {
			return bad()
		}
		m[k] = *b
	}
	tok, e = d.Token()
	if e != nil || tok != json.Delim('}') || len(m) != len(keys) {
		return bad()
	}
	var extra any
	if d.Decode(&extra) != io.EOF {
		return bad()
	}
	return m, true
}
func noQuery(w http.ResponseWriter, r *http.Request) bool {
	if r.URL.RawQuery != "" {
		reject(w, 400, "Unexpected query parameters")
		return false
	}
	return true
}
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	u, ok := h.user(w, r)
	if !ok {
		return
	}
	f, e := parseFilter(r.URL.RawQuery)
	if e != nil {
		reject(w, 400, "Invalid notification filters")
		return
	}
	p, e := h.store.List(r.Context(), u, f)
	if e != nil {
		reject(w, 500, "Unable to retrieve notifications")
		return
	}
	if p.Notifications == nil {
		p.Notifications = []Event{}
	}
	p.Limit = f.Limit
	p.Offset = f.Offset
	p.Scope = "current_local_synthetic_financial_events"
	reply(w, 200, p)
}
func (h *Handler) GetPreferences(w http.ResponseWriter, r *http.Request) {
	u, ok := h.user(w, r)
	if !ok || !noQuery(w, r) {
		return
	}
	p, e := h.store.Preferences(r.Context(), u)
	if e != nil {
		reject(w, 500, "Unable to retrieve preferences")
		return
	}
	reply(w, 200, p)
}
func (h *Handler) PutPreferences(w http.ResponseWriter, r *http.Request) {
	u, ok := h.user(w, r)
	if !ok || !noQuery(w, r) {
		return
	}
	m, ok := readBooleans(w, r, "salaryReceived", "splitCompleted", "allocationAlerts")
	if !ok {
		return
	}
	p, e := h.store.UpdatePreferences(r.Context(), u, Preferences{m["salaryReceived"], m["splitCompleted"], m["allocationAlerts"]})
	if e != nil {
		reject(w, 500, "Unable to update preferences")
		return
	}
	reply(w, 200, p)
}
func (h *Handler) Read(w http.ResponseWriter, r *http.Request, id string) {
	u, ok := h.user(w, r)
	if !ok || !noQuery(w, r) {
		return
	}
	if !eventID.MatchString(id) {
		reject(w, 404, "Notification not found")
		return
	}
	m, ok := readBooleans(w, r, "confirm")
	if !ok {
		return
	}
	if !m["confirm"] {
		reject(w, 400, "Explicit confirmation is required")
		return
	}
	at, e := h.store.MarkRead(r.Context(), u, id)
	if errors.Is(e, ErrNotFound) {
		reject(w, 404, "Notification not found")
		return
	}
	if e != nil {
		reject(w, 500, "Unable to mark notification read")
		return
	}
	reply(w, 200, map[string]any{"id": id, "readAt": at})
}

// Claim consumes an unread event once for this account, across all sessions.
// An already-read, hidden or foreign event never grants permission to announce.
func (h *Handler) Claim(w http.ResponseWriter, r *http.Request, id string) {
	u, ok := h.user(w, r)
	if !ok || !noQuery(w, r) {
		return
	}
	if !eventID.MatchString(id) {
		reject(w, 404, "Notification not found")
		return
	}
	m, ok := readBooleans(w, r, "confirm")
	if !ok {
		return
	}
	if !m["confirm"] {
		reject(w, 400, "Explicit confirmation is required")
		return
	}
	s, ok := h.store.(interface {
		Claim(context.Context, string, string) (bool, error)
	})
	if !ok {
		reject(w, 500, "Notification claim unavailable")
		return
	}
	claimed, err := s.Claim(r.Context(), u, id)
	if err != nil {
		reject(w, 500, "Unable to update notification")
		return
	}
	reply(w, 200, map[string]bool{"claimed": claimed})
}
func (h *Handler) ReadAll(w http.ResponseWriter, r *http.Request) {
	u, ok := h.user(w, r)
	if !ok || !noQuery(w, r) {
		return
	}
	m, ok := readBooleans(w, r, "confirm")
	if !ok {
		return
	}
	if !m["confirm"] {
		reject(w, 400, "Explicit confirmation is required")
		return
	}
	n, e := h.store.MarkAllRead(r.Context(), u)
	if e != nil {
		reject(w, 500, "Unable to mark notifications read")
		return
	}
	reply(w, 200, map[string]int64{"markedRead": n})
}
