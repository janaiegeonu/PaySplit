package transactions

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
)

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
	if !ok || !idPattern.MatchString(u) {
		reject(w, 401, "Authentication is required")
		return "", false
	}
	return u, true
}
func query(r *http.Request, statement bool) (Filter, error) {
	q, e := url.ParseQuery(r.URL.RawQuery)
	if e != nil {
		return Filter{}, ErrInvalid
	}
	return parseFilter(q, statement)
}
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	u, ok := h.user(w, r)
	if !ok {
		return
	}
	f, e := query(r, false)
	if e != nil {
		reject(w, 400, "Invalid transaction filters")
		return
	}
	rows, e := h.store.List(r.Context(), u, f)
	if e != nil {
		reject(w, 500, "Unable to retrieve transactions")
		return
	}
	if rows == nil {
		rows = []Record{}
	}
	for i := range rows {
		if rows[i].prepare() != nil {
			reject(w, 500, "Invalid financial record")
			return
		}
	}
	more := len(rows) > f.Limit
	if more {
		rows = rows[:f.Limit]
	}
	reply(w, 200, map[string]any{"transactions": rows, "limit": f.Limit, "offset": f.Offset, "hasMore": more, "scope": "recorded_transactions_only"})
}
func (h *Handler) record(w http.ResponseWriter, r *http.Request, id string) (Record, bool) {
	u, ok := h.user(w, r)
	if !ok {
		return Record{}, false
	}
	if !idPattern.MatchString(id) {
		reject(w, 404, "Transaction not found")
		return Record{}, false
	}
	if r.URL.RawQuery != "" {
		reject(w, 400, "Unexpected query parameters")
		return Record{}, false
	}
	v, e := h.store.Get(r.Context(), u, id)
	if errors.Is(e, ErrNotFound) {
		reject(w, 404, "Transaction not found")
		return v, false
	}
	if e != nil || v.prepare() != nil {
		reject(w, 500, "Unable to retrieve transaction")
		return v, false
	}
	return v, true
}
func (h *Handler) Get(w http.ResponseWriter, r *http.Request, id string) {
	v, ok := h.record(w, r, id)
	if ok {
		reply(w, 200, v)
	}
}
func download(w http.ResponseWriter, b *bytes.Buffer, name string) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(200)
	_, _ = w.Write(b.Bytes())
}
func (h *Handler) Receipt(w http.ResponseWriter, r *http.Request, id string) {
	v, ok := h.record(w, r, id)
	if !ok {
		return
	}
	if !v.ReceiptAvailable {
		reject(w, 409, "Receipt unavailable for this transaction")
		return
	}
	var b bytes.Buffer
	if e := writeReceipt(&b, v); e != nil {
		reject(w, 500, "Unable to generate receipt")
		return
	}
	download(w, &b, "paysplit-receipt-"+id+".csv")
}
func (h *Handler) Statement(w http.ResponseWriter, r *http.Request) {
	u, ok := h.user(w, r)
	if !ok {
		return
	}
	f, e := query(r, true)
	if e != nil {
		reject(w, 400, "Provide from and to dates (YYYY-MM-DD), maximum 366 days")
		return
	}
	s, e := h.store.Statement(r.Context(), u, f)
	if errors.Is(e, ErrTooLarge) {
		reject(w, 422, "Statement too large; select a shorter period")
		return
	}
	if e != nil {
		reject(w, 500, "Unable to retrieve statement")
		return
	}
	var b bytes.Buffer
	if e = writeStatement(&b, s, f); e != nil {
		reject(w, 500, "Unable to generate statement")
		return
	}
	download(w, &b, "paysplit-statement-"+f.From.Format("2006-01-02")+".csv")
}
