package wallets

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"mime"
	"net/http"
	"strconv"
)

type Store interface {
	Create(context.Context, string, Input) (Wallet, error)
	List(context.Context, string, int, int) ([]Wallet, error)
	Get(context.Context, string, string) (Wallet, error)
	Update(context.Context, string, string, Input) (Wallet, error)
}

type Handler struct {
	store  Store
	userID func(*http.Request) (string, bool)
}

func NewHandler(store Store, userID func(*http.Request) (string, bool)) (*Handler, error) {
	if store == nil || userID == nil {
		return nil, errors.New("wallet dependencies required")
	}
	return &Handler{store: store, userID: userID}, nil
}
func respond(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(data); err != nil {
		log.Print("wallet response encoding failed")
	}
}
func reject(w http.ResponseWriter, status int, message string) {
	respond(w, status, map[string]string{"error": message})
}
func fail(w http.ResponseWriter, err error) {
	if errors.Is(err, ErrNotFound) {
		reject(w, 404, "Wallet not found or unavailable for editing")
		return
	}
	log.Printf("wallet operation failed: error_type=%T", err)
	reject(w, 500, "Unable to process wallet")
}
func (h *Handler) owner(w http.ResponseWriter, r *http.Request) (string, bool) {
	id, ok := h.userID(r)
	if !ok || !validID.MatchString(id) {
		reject(w, 401, "Authentication is required")
		return "", false
	}
	return id, true
}

// Accept only the documented fields, with exact key names and no duplicates.
// PUT replaces the editable configuration: omit target/description to clear.
func decodeInput(r io.Reader) (Input, error) {
	d := json.NewDecoder(r)
	t, err := d.Token()
	if err != nil || t != json.Delim('{') {
		return Input{}, errors.New("Expected one wallet JSON object")
	}
	var in Input
	seen := map[string]bool{}
	for d.More() {
		t, err = d.Token()
		key, ok := t.(string)
		if err != nil || !ok || seen[key] {
			return Input{}, errors.New("Invalid or duplicate wallet field")
		}
		seen[key] = true
		switch key {
		case "name", "category", "description":
			var v *string
			if err = d.Decode(&v); err != nil || v == nil {
				return Input{}, errors.New(key + " must be a string")
			}
			switch key {
			case "name":
				in.Name = *v
			case "category":
				in.Category = *v
			case "description":
				in.Description = *v
			}
		case "targetAmountKobo":
			if err = d.Decode(&in.TargetAmountKobo); err != nil {
				return Input{}, errors.New("targetAmountKobo must be an integer or null")
			}
		default:
			return Input{}, errors.New("Unknown wallet field")
		}
	}
	t, err = d.Token()
	if err != nil || t != json.Delim('}') {
		return Input{}, errors.New("Invalid wallet object")
	}
	var extra any
	if err = d.Decode(&extra); err != io.EOF {
		return Input{}, errors.New("Expected exactly one JSON object")
	}
	return normalize(in)
}
func readInput(w http.ResponseWriter, r *http.Request) (Input, bool) {
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" {
		reject(w, 415, "Content-Type must be application/json")
		return Input{}, false
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8192)
	in, err := decodeInput(r.Body)
	if err != nil {
		reject(w, 400, err.Error())
		return Input{}, false
	}
	return in, true
}
func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	owner, ok := h.owner(w, r)
	if !ok {
		return
	}
	in, ok := readInput(w, r)
	if !ok {
		return
	}
	result, err := h.store.Create(r.Context(), owner, in)
	if err != nil {
		fail(w, err)
		return
	}
	respond(w, 201, result.response())
}
func (h *Handler) Get(w http.ResponseWriter, r *http.Request, id string) {
	owner, ok := h.owner(w, r)
	if !ok {
		return
	}
	if !validID.MatchString(id) {
		reject(w, 404, "Wallet not found")
		return
	}
	if reader, ok := h.store.(FinancialReader); ok {
		view, err := ReadFinancialView(r.Context(), reader, owner, id)
		if err != nil {
			fail(w, err)
			return
		}
		respond(w, 200, view)
		return
	}
	result, err := h.store.Get(r.Context(), owner, id)
	if err != nil {
		fail(w, err)
		return
	}
	respond(w, 200, result.response())
}
func (h *Handler) Update(w http.ResponseWriter, r *http.Request, id string) {
	owner, ok := h.owner(w, r)
	if !ok {
		return
	}
	if !validID.MatchString(id) {
		reject(w, 404, "Wallet not found")
		return
	}
	in, ok := readInput(w, r)
	if !ok {
		return
	}
	result, err := h.store.Update(r.Context(), owner, id, in)
	if err != nil {
		fail(w, err)
		return
	}
	respond(w, 200, result.response())
}
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	owner, ok := h.owner(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	limit, offset := 50, 0
	for key, values := range q {
		if len(values) != 1 || (key != "limit" && key != "offset") {
			reject(w, 400, "Invalid pagination")
			return
		}
		v, err := strconv.Atoi(values[0])
		if err != nil || v < 0 || (key == "limit" && (v < 1 || v > 100)) || (key == "offset" && v > 1000000) {
			reject(w, 400, "Invalid pagination")
			return
		}
		if key == "limit" {
			limit = v
		} else {
			offset = v
		}
	}
	if reader, ok := h.store.(interface {
		ListWalletFinancials(context.Context, string, int, int) ([]FinancialRecord, error)
	}); ok {
		rows, err := reader.ListWalletFinancials(r.Context(), owner, limit+1, offset)
		if err != nil {
			fail(w, err)
			return
		}
		more := len(rows) > limit
		if more {
			rows = rows[:limit]
		}
		result := make([]FinancialView, 0, len(rows))
		for _, row := range rows {
			view, err := BuildFinancialView(owner, row.Wallet.ID, row)
			if err != nil {
				fail(w, err)
				return
			}
			result = append(result, view)
		}
		respond(w, 200, map[string]any{"wallets": result, "limit": limit, "offset": offset, "hasMore": more})
		return
	}
	rows, err := h.store.List(r.Context(), owner, limit+1, offset)
	if err != nil {
		fail(w, err)
		return
	}
	more := len(rows) > limit
	if more {
		rows = rows[:limit]
	}
	result := make([]Wallet, 0, len(rows))
	for _, row := range rows {
		result = append(result, row.response())
	}
	respond(w, 200, map[string]any{"wallets": result, "limit": limit, "offset": offset, "hasMore": more})
}
