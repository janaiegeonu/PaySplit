package beneficiaries

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"mime"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/janaiegeonu/PaySplit/backend/integrations/paystack"
	"github.com/janaiegeonu/PaySplit/backend/internal/flutterwavesandbox"
)

var ErrNotFound = errors.New("beneficiary not found")
var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

type Beneficiary struct {
	ID                      string     `json:"id"`
	Name                    string     `json:"name"`
	Category                string     `json:"category"`
	AccountName             string     `json:"accountName"`
	BankName                string     `json:"bankName"`
	BankCode                string     `json:"bankCode"`
	Last4                   string     `json:"accountNumberLast4"`
	Masked                  string     `json:"maskedAccountNumber"`
	Narration               string     `json:"paymentNarration"`
	Status                  string     `json:"status"`
	LookupProvider          string     `json:"lookupProvider"`
	LookupEnvironment       string     `json:"lookupEnvironment"`
	ResolvedAt              *time.Time `json:"accountResolvedAt"`
	CreatedAt               time.Time  `json:"createdAt"`
	UpdatedAt               time.Time  `json:"updatedAt"`
	CanReceiveRealTransfers bool       `json:"canReceiveRealTransfers"`
}
type Input struct{ Name, Category, BankCode, AccountNumber, ConfirmedName, Narration string }
type Store interface {
	Create(context.Context, string, Input, paystack.BankResolution) (Beneficiary, error)
	List(context.Context, string, int, int) ([]Beneficiary, error)
	Get(context.Context, string, string) (Beneficiary, error)
}
type Provider interface {
	ListBanks(context.Context) ([]paystack.Bank, error)
	ResolveBankAccount(context.Context, string, string) (paystack.BankResolution, error)
}
type Handler struct {
	store    Store
	provider Provider
	owner    func(*http.Request) (string, bool)
	mu       sync.Mutex
	window   time.Time
	counts   map[string]int
	total    int
}

func NewHandler(s Store, p Provider, owner func(*http.Request) (string, bool)) (*Handler, error) {
	if s == nil || p == nil || owner == nil {
		return nil, errors.New("beneficiary dependencies required")
	}
	return &Handler{store: s, provider: p, owner: owner, counts: map[string]int{}}, nil
}
func reply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func reject(w http.ResponseWriter, status int, m string) {
	reply(w, status, map[string]string{"error": m})
}
func (h *Handler) user(w http.ResponseWriter, r *http.Request) (string, bool) {
	id, ok := h.owner(r)
	if !ok || !uuidPattern.MatchString(id) {
		reject(w, 401, "Authentication is required")
		return "", false
	}
	return id, true
}

// Fixed-window, process-local protection, bounded by the global budget.
func (h *Handler) allow(id string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	now := time.Now()
	if h.window.IsZero() || now.Sub(h.window) >= time.Minute {
		h.window = now
		h.counts = map[string]int{}
		h.total = 0
	}
	if h.total >= 60 || h.counts[id] >= 10 {
		return false
	}
	h.total++
	h.counts[id]++
	return true
}
func (h *Handler) budget(w http.ResponseWriter, id string) bool {
	if !h.allow(id) {
		w.Header().Set("Retry-After", "60")
		reject(w, 429, "Lookup limit reached; try again later")
		return false
	}
	return true
}
func textOK(s string, n int) bool {
	return utf8.ValidString(s) && utf8.RuneCountInString(s) <= n && strings.IndexFunc(s, unicode.IsControl) < 0
}
func categoryOK(c string) bool {
	switch c {
	case "family", "personal", "rent", "utilities", "education", "bills", "other":
		return true
	}
	return false
}

// Exact keys, no duplicates, no trailing documents. Never accept user IDs,
// provider evidence, status, or ciphertext from the client.
func read(w http.ResponseWriter, r *http.Request, keys ...string) (map[string]string, bool) {
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" {
		reject(w, 415, "Content-Type must be application/json")
		return nil, false
	}
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	bad := func() (map[string]string, bool) { reject(w, 400, "Invalid beneficiary request"); return nil, false }
	tok, e := d.Token()
	if e != nil || tok != json.Delim('{') {
		return bad()
	}
	allowed := map[string]bool{}
	for _, k := range keys {
		allowed[k] = true
	}
	m := map[string]string{}
	for d.More() {
		tok, e = d.Token()
		k, ok := tok.(string)
		_, duplicate := m[k]
		if e != nil || !ok || !allowed[k] || duplicate {
			return bad()
		}
		var v *string
		if d.Decode(&v) != nil || v == nil {
			return bad()
		}
		m[k] = strings.TrimSpace(*v)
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

// Deliberately limited to the documented, tested synthetic fixture. Never
// send an arbitrary real recipient's details to a sandbox lookup service.
func fixture(code, number string) bool {
	return (code == "057" && number == "1000000001") || flutterwavesandbox.PayoutFixture(code, number)
}
func (h *Handler) fixture(code, number string) bool {
	if flutterwavesandbox.PayoutFixture(code, number) {
		_, ok := h.provider.(flutterwaveLookup)
		return ok
	}
	return fixture(code, number)
}
func validResolution(v paystack.BankResolution, code, number string) bool {
	return v.Bank.ID > 0 && v.Bank.Code == code && v.AccountNumber == number && v.AccountName != "" && textOK(v.AccountName, 160) && v.Bank.Name != "" && textOK(v.Bank.Name, 120)
}
func (h *Handler) Banks(w http.ResponseWriter, r *http.Request) {
	id, ok := h.user(w, r)
	if !ok || !h.budget(w, id) {
		return
	}
	banks, e := h.provider.ListBanks(r.Context())
	if e != nil {
		log.Printf("beneficiary bank directory failed: %v", e)
		reject(w, 502, "Bank directory unavailable")
		return
	}
	source := "paystack_api"
	if p, ok := h.provider.(interface{ BankDirectorySource() string }); ok {
		source = p.BankDirectorySource()
	}
	reply(w, 200, map[string]any{"banks": banks, "environment": "test", "provider": "paystack", "sandboxFixtureOnly": true, "directorySource": source})
}
func (h *Handler) Resolve(w http.ResponseWriter, r *http.Request) {
	id, ok := h.user(w, r)
	if !ok {
		return
	}
	m, ok := read(w, r, "bankCode", "accountNumber")
	if !ok {
		return
	}
	if !h.fixture(m["bankCode"], m["accountNumber"]) {
		reject(w, 400, "Use a supported test-only beneficiary fixture")
		return
	}
	if !h.budget(w, id) {
		return
	}
	v, e := h.provider.ResolveBankAccount(r.Context(), m["bankCode"], m["accountNumber"])
	if e != nil || !validResolution(v, m["bankCode"], m["accountNumber"]) {
		if e != nil {
			log.Printf("beneficiary account lookup failed: %v", e)
		} else {
			log.Print("beneficiary account lookup returned invalid evidence")
		}
		reject(w, 502, "Unable to verify sandbox bank account")
		return
	}
	reply(w, 200, map[string]any{"accountName": v.AccountName, "bankName": v.Bank.Name, "bankCode": v.Bank.Code, "maskedAccountNumber": "******" + v.AccountNumber[6:], "lookupProvider": lookupProvider(m["bankCode"], m["accountNumber"]), "lookupEnvironment": "test", "canReceiveRealTransfers": false})
}
func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	id, ok := h.user(w, r)
	if !ok {
		return
	}
	m, ok := read(w, r, "name", "category", "bankCode", "accountNumber", "confirmedAccountName", "paymentNarration")
	if !ok {
		return
	}
	in := Input{m["name"], strings.ToLower(m["category"]), m["bankCode"], m["accountNumber"], m["confirmedAccountName"], m["paymentNarration"]}
	if in.Name == "" || !textOK(in.Name, 100) || !categoryOK(in.Category) || !textOK(in.Narration, 140) || in.ConfirmedName == "" || !textOK(in.ConfirmedName, 160) || !h.fixture(in.BankCode, in.AccountNumber) {
		reject(w, 400, "Invalid beneficiary details or missing sandbox account confirmation")
		return
	}
	if !h.budget(w, id) {
		return
	}
	v, e := h.provider.ResolveBankAccount(r.Context(), in.BankCode, in.AccountNumber)
	if e != nil || !validResolution(v, in.BankCode, in.AccountNumber) {
		if e != nil {
			log.Printf("beneficiary account lookup failed: %v", e)
		} else {
			log.Print("beneficiary account lookup returned invalid evidence")
		}
		reject(w, 502, "Unable to verify sandbox bank account")
		return
	}
	if v.AccountName != in.ConfirmedName {
		reject(w, 409, "Resolved account name changed; resolve and confirm again")
		return
	}
	b, e := h.store.Create(r.Context(), id, in, v)
	if e != nil {
		reject(w, 500, "Unable to save beneficiary")
		return
	}
	reply(w, 201, b)
}
func (h *Handler) Get(w http.ResponseWriter, r *http.Request, bid string) {
	id, ok := h.user(w, r)
	if !ok {
		return
	}
	if !uuidPattern.MatchString(bid) {
		reject(w, 404, "Beneficiary not found")
		return
	}
	b, e := h.store.Get(r.Context(), id, bid)
	if errors.Is(e, ErrNotFound) {
		reject(w, 404, "Beneficiary not found")
		return
	}
	if e != nil {
		reject(w, 500, "Unable to retrieve beneficiary")
		return
	}
	reply(w, 200, b)
}
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	id, ok := h.user(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	limit, offset := 50, 0
	for k, v := range q {
		if len(v) != 1 {
			reject(w, 400, "Invalid pagination")
			return
		}
		n, e := strconv.Atoi(v[0])
		if e != nil {
			reject(w, 400, "Invalid pagination")
			return
		}
		switch k {
		case "limit":
			limit = n
		case "offset":
			offset = n
		default:
			reject(w, 400, "Invalid pagination")
			return
		}
	}
	if limit < 1 || limit > 100 || offset < 0 || offset > 10000 {
		reject(w, 400, "Invalid pagination")
		return
	}
	b, e := h.store.List(r.Context(), id, limit+1, offset)
	if e != nil {
		reject(w, 500, "Unable to list beneficiaries")
		return
	}
	more := len(b) > limit
	if more {
		b = b[:limit]
	}
	if b == nil {
		b = []Beneficiary{}
	}
	reply(w, 200, map[string]any{"beneficiaries": b, "limit": limit, "offset": offset, "hasMore": more})
}
