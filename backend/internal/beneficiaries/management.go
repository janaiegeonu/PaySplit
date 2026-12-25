package beneficiaries

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

var ErrArchiveBlocked = errors.New("beneficiary archive blocked")

type MetadataInput struct{ Name, Category, Narration string }
type LinkedRule struct {
	ID                    string `json:"id"`
	Name                  string `json:"name"`
	Status                string `json:"status"`
	AllocationType        string `json:"allocationType"`
	FixedAmountKobo       *int64 `json:"fixedAmountKobo"`
	PercentageBasisPoints *int32 `json:"percentageBasisPoints"`
	Priority              int16  `json:"priority"`
}
type ActivityEntry struct {
	ID                   string    `json:"allocationId"`
	RuleName             string    `json:"ruleName"`
	Status               string    `json:"allocationStatus"`
	RequestedKobo        int64     `json:"requestedAmountKobo"`
	AllocatedKobo        int64     `json:"allocatedAmountKobo"`
	TransactionID        *string   `json:"transactionId"`
	TransactionReference *string   `json:"transactionReference"`
	TransactionStatus    *string   `json:"transactionStatus"`
	Currency             *string   `json:"currency"`
	CreatedAt            time.Time `json:"createdAt"`
}
type ActivityPage struct {
	BeneficiaryID   string          `json:"beneficiaryId"`
	LinkedSplitRule *LinkedRule     `json:"linkedSplitRule"`
	Entries         []ActivityEntry `json:"entries"`
	Limit           int             `json:"limit"`
	Offset          int             `json:"offset"`
	HasMore         bool            `json:"hasMore"`
	Scope           string          `json:"scope"`
}
type managementStore interface {
	UpdateMetadata(context.Context, string, string, MetadataInput) (Beneficiary, error)
	ArchiveBeneficiary(context.Context, string, string) (Beneficiary, error)
	BeneficiaryActivity(context.Context, string, string, int, int) (ActivityPage, error)
}

func (h *Handler) management(w http.ResponseWriter, r *http.Request, id string) (managementStore, string, bool) {
	owner, ok := h.user(w, r)
	if !ok {
		return nil, "", false
	}
	if !uuidPattern.MatchString(id) {
		reject(w, 404, "Beneficiary not found")
		return nil, "", false
	}
	s, ok := h.store.(managementStore)
	if !ok {
		reject(w, 503, "Beneficiary management unavailable")
		return nil, "", false
	}
	return s, owner, true
}
func (h *Handler) Update(w http.ResponseWriter, r *http.Request, id string) {
	s, owner, ok := h.management(w, r, id)
	if !ok {
		return
	}
	m, ok := read(w, r, "name", "category", "paymentNarration")
	if !ok {
		return
	}
	in := MetadataInput{m["name"], strings.ToLower(m["category"]), m["paymentNarration"]}
	if in.Name == "" || !textOK(in.Name, 100) || !categoryOK(in.Category) || !textOK(in.Narration, 140) {
		reject(w, 400, "Invalid beneficiary details")
		return
	}
	b, e := s.UpdateMetadata(r.Context(), owner, id, in)
	if errors.Is(e, ErrNotFound) {
		reject(w, 404, "Beneficiary not found or unavailable for editing")
		return
	}
	if e != nil {
		reject(w, 500, "Unable to update beneficiary")
		return
	}
	reply(w, 200, b)
}
func archiveConfirmed(w http.ResponseWriter, r *http.Request) bool {
	media, _, e := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if e != nil || media != "application/json" {
		reject(w, 415, "Content-Type must be application/json")
		return false
	}
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
	bad := func() bool { reject(w, 400, "Explicit archive confirmation is required"); return false }
	t, e := d.Token()
	if e != nil || t != json.Delim('{') || !d.More() {
		return bad()
	}
	t, e = d.Token()
	if e != nil || t != "confirm" {
		return bad()
	}
	var yes *bool
	if d.Decode(&yes) != nil || yes == nil || !*yes || d.More() {
		return bad()
	}
	t, e = d.Token()
	if e != nil || t != json.Delim('}') {
		return bad()
	}
	var extra any
	if d.Decode(&extra) != io.EOF {
		return bad()
	}
	return true
}
func (h *Handler) Archive(w http.ResponseWriter, r *http.Request, id string) {
	s, owner, ok := h.management(w, r, id)
	if !ok || !archiveConfirmed(w, r) {
		return
	}
	b, e := s.ArchiveBeneficiary(r.Context(), owner, id)
	switch {
	case errors.Is(e, ErrNotFound):
		reject(w, 404, "Beneficiary not found")
	case errors.Is(e, ErrArchiveBlocked):
		reject(w, 409, "Beneficiary has a linked rule or financial activity")
	case e != nil:
		reject(w, 500, "Unable to archive beneficiary")
	default:
		reply(w, 200, b)
	}
}
func (h *Handler) Activity(w http.ResponseWriter, r *http.Request, id string) {
	s, owner, ok := h.management(w, r, id)
	if !ok {
		return
	}
	limit, offset := 20, 0
	q, e := url.ParseQuery(r.URL.RawQuery)
	if e != nil {
		reject(w, 400, "Invalid pagination")
		return
	}
	for k, v := range q {
		if len(v) != 1 {
			reject(w, 400, "Invalid pagination")
			return
		}
		n, err := strconv.Atoi(v[0])
		if err != nil {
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
	page, err := s.BeneficiaryActivity(r.Context(), owner, id, limit, offset)
	if errors.Is(err, ErrNotFound) {
		reject(w, 404, "Beneficiary not found")
		return
	}
	if err != nil {
		reject(w, 500, "Unable to retrieve beneficiary activity")
		return
	}
	if page.Entries == nil {
		page.Entries = []ActivityEntry{}
	}
	reply(w, 200, page)
}
