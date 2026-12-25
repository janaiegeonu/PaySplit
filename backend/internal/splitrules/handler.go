// Package splitrules manages configuration only. It never posts money.
package splitrules

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

var (
	ErrNotFound    = errors.New("Split rule not found")
	ErrConflict    = errors.New("Rule or destination is unavailable, already linked, or changed; refresh and try again")
	ErrEligibility = errors.New("Sandbox financial eligibility is required")
	ErrSetup       = errors.New("Provision a sandbox salary account before activation")
	ErrPending     = errors.New("Resolve outstanding allocations before changing this rule")
)
var idPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

type Input struct {
	Name                  string `json:"name"`
	DestinationType       string `json:"destinationType"`
	DestinationID         string `json:"destinationId"`
	AllocationType        string `json:"allocationType"`
	FixedAmountKobo       *int64 `json:"fixedAmountKobo"`
	PercentageBasisPoints *int   `json:"percentageBasisPoints"`
	Priority              int    `json:"priority"`
}
type Rule struct {
	ID string `json:"id"`
	Input
	DestinationName     string     `json:"destinationName"`
	DestinationCategory string     `json:"destinationCategory"`
	Status              string     `json:"status"`
	CreatedSequence     int64      `json:"createdSequence"`
	CreatedAt           time.Time  `json:"createdAt"`
	UpdatedAt           time.Time  `json:"updatedAt"`
	ActivatedAt         *time.Time `json:"activatedAt"`
	DeletedAt           *time.Time `json:"deletedAt"`
	ExecutionEnabled    bool       `json:"executionEnabled"`
}
type Change struct {
	Action            string
	Input             Input
	ExpectedUpdatedAt time.Time
}
type Store interface {
	Create(context.Context, string, Input) (Rule, error)
	Get(context.Context, string, string) (Rule, error)
	List(context.Context, string, string, int, int) ([]Rule, error)
	Change(context.Context, string, string, Change) (Rule, error)
	History(context.Context, string, string, int, int) ([]Allocation, error)
}
type Handler struct {
	store  Store
	userID func(*http.Request) (string, bool)
}

func NewHandler(s Store, user func(*http.Request) (string, bool)) (*Handler, error) {
	if s == nil || user == nil {
		return nil, errors.New("rule dependencies required")
	}
	return &Handler{s, user}, nil
}
func validInput(in *Input) bool {
	in.Name = strings.TrimSpace(in.Name)
	in.DestinationID = strings.ToLower(in.DestinationID)
	if in.Name == "" || !utf8.ValidString(in.Name) || utf8.RuneCountInString(in.Name) > 100 || strings.IndexFunc(in.Name, unicode.IsControl) >= 0 || !idPattern.MatchString(in.DestinationID) || in.DestinationID == "00000000-0000-0000-0000-000000000000" || in.Priority < 1 || in.Priority > 10 {
		return false
	}
	if in.DestinationType != "wallet" && in.DestinationType != "beneficiary" {
		return false
	}
	switch in.AllocationType {
	case "fixed":
		return in.FixedAmountKobo != nil && *in.FixedAmountKobo > 0 && in.PercentageBasisPoints == nil
	case "percentage":
		return in.FixedAmountKobo == nil && in.PercentageBasisPoints != nil && *in.PercentageBasisPoints >= 1 && *in.PercentageBasisPoints <= 10000
	}
	return false
}
func reply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func reject(w http.ResponseWriter, status int, msg string) {
	reply(w, status, map[string]string{"error": msg})
}
func failure(w http.ResponseWriter, e error) {
	switch {
	case errors.Is(e, ErrNotFound):
		reject(w, 404, ErrNotFound.Error())
	case errors.Is(e, ErrConflict):
		reject(w, 409, ErrConflict.Error())
	case errors.Is(e, ErrEligibility):
		reject(w, 403, ErrEligibility.Error())
	case errors.Is(e, ErrSetup):
		reject(w, 409, ErrSetup.Error())
	case errors.Is(e, ErrPending):
		reject(w, 409, ErrPending.Error())
	default:
		reject(w, 500, "Unable to manage split rule")
	}
}
func (h *Handler) user(w http.ResponseWriter, r *http.Request) (string, bool) {
	id, ok := h.userID(r)
	if !ok || !idPattern.MatchString(id) {
		reject(w, 401, "Authentication is required")
		return "", false
	}
	return id, true
}

// Flat JSON object with exact allowed keys; duplicate or unknown fields rejected.
func read(w http.ResponseWriter, r *http.Request, allowed ...string) (map[string]json.RawMessage, bool) {
	media, _, e := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if e != nil || media != "application/json" {
		reject(w, 415, "Content-Type must be application/json")
		return nil, false
	}
	bad := func() (map[string]json.RawMessage, bool) {
		reject(w, 400, "Invalid split rule request")
		return nil, false
	}
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	tok, e := d.Token()
	if e != nil || tok != json.Delim('{') {
		return bad()
	}
	m := map[string]json.RawMessage{}
	keys := map[string]bool{}
	for _, k := range allowed {
		keys[k] = true
	}
	for d.More() {
		tok, e = d.Token()
		k, ok := tok.(string)
		if e != nil || !ok || !keys[k] || m[k] != nil {
			return bad()
		}
		var v json.RawMessage
		if d.Decode(&v) != nil {
			return bad()
		}
		m[k] = v
	}
	tok, e = d.Token()
	if e != nil || tok != json.Delim('}') {
		return bad()
	}
	var extra any
	if d.Decode(&extra) != io.EOF {
		return bad()
	}
	return m, true
}

var inputKeys = []string{"name", "destinationType", "destinationId", "allocationType", "fixedAmountKobo", "percentageBasisPoints", "priority"}

func parseInput(m map[string]json.RawMessage) (Input, bool) {
	var in Input
	for _, k := range []string{"name", "destinationType", "destinationId", "allocationType", "priority"} {
		if m[k] == nil || string(m[k]) == "null" {
			return in, false
		}
	}
	raw, e := json.Marshal(m)
	if e != nil || json.Unmarshal(raw, &in) != nil {
		return in, false
	}
	return in, validInput(&in)
}
func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	u, ok := h.user(w, r)
	if !ok {
		return
	}
	m, ok := read(w, r, inputKeys...)
	if !ok {
		return
	}
	in, ok := parseInput(m)
	if !ok {
		reject(w, 400, "Invalid destination, allocation, name or priority")
		return
	}
	v, e := h.store.Create(r.Context(), u, in)
	if e != nil {
		failure(w, e)
		return
	}
	reply(w, 201, v)
}
func (h *Handler) Get(w http.ResponseWriter, r *http.Request, id string) {
	u, ok := h.user(w, r)
	if !ok {
		return
	}
	if !idPattern.MatchString(id) {
		failure(w, ErrNotFound)
		return
	}
	v, e := h.store.Get(r.Context(), u, id)
	if e != nil {
		failure(w, e)
		return
	}
	reply(w, 200, v)
}
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	u, ok := h.user(w, r)
	if !ok {
		return
	}
	status := "all"
	limit, offset := 50, 0
	for k, v := range r.URL.Query() {
		if len(v) != 1 {
			reject(w, 400, "Invalid filter")
			return
		}
		var e error
		switch k {
		case "status":
			status = v[0]
		case "limit":
			limit, e = strconv.Atoi(v[0])
		case "offset":
			offset, e = strconv.Atoi(v[0])
		default:
			e = errors.New("unknown filter")
		}
		if e != nil {
			reject(w, 400, "Invalid filter")
			return
		}
	}
	if limit < 1 || limit > 100 || offset < 0 || offset > 10000 || (status != "all" && status != "draft" && status != "active" && status != "paused" && status != "deleted") {
		reject(w, 400, "Invalid filter")
		return
	}
	v, e := h.store.List(r.Context(), u, status, limit+1, offset)
	if e != nil {
		failure(w, e)
		return
	}
	more := len(v) > limit
	if more {
		v = v[:limit]
	}
	if v == nil {
		v = []Rule{}
	}
	reply(w, 200, map[string]any{"rules": v, "hasMore": more, "limit": limit, "offset": offset, "executionEnabled": false})
}
func (h *Handler) Modify(w http.ResponseWriter, r *http.Request, id, action string) {
	u, ok := h.user(w, r)
	if !ok {
		return
	}
	if !idPattern.MatchString(id) {
		failure(w, ErrNotFound)
		return
	}
	keys := []string{"expectedUpdatedAt", "confirm"}
	if action == "edit" {
		keys = append(append([]string{}, inputKeys...), "expectedUpdatedAt")
	}
	m, ok := read(w, r, keys...)
	if !ok {
		return
	}
	var ch Change
	ch.Action = action
	if json.Unmarshal(m["expectedUpdatedAt"], &ch.ExpectedUpdatedAt) != nil || ch.ExpectedUpdatedAt.IsZero() {
		reject(w, 400, "A current expectedUpdatedAt timestamp is required")
		return
	}
	if action == "edit" {
		delete(m, "expectedUpdatedAt")
		ch.Input, ok = parseInput(m)
		if !ok {
			reject(w, 400, "Invalid rule configuration")
			return
		}
	} else {
		var confirm bool
		if json.Unmarshal(m["confirm"], &confirm) != nil || !confirm {
			reject(w, 400, "Explicit confirmation is required")
			return
		}
	}
	v, e := h.store.Change(r.Context(), u, id, ch)
	if e != nil {
		failure(w, e)
		return
	}
	reply(w, 200, v)
}

// Only configuration transitions; execution workers must independently enforce eligibility.
func nextStatus(old, action string) (string, error) {
	switch action {
	case "edit":
		if old == "draft" || old == "paused" {
			return "draft", nil
		}
	case "activate":
		if old == "draft" || old == "paused" {
			return "active", nil
		}
	case "pause":
		if old == "active" {
			return "paused", nil
		}
	case "delete":
		if old == "draft" || old == "paused" {
			return "deleted", nil
		}
	}
	return "", ErrConflict
}
