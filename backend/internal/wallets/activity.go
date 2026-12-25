package wallets

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"
	"time"
)

var ErrArchiveBlocked = errors.New("wallet cannot be archived while it has financial history, a linked rule, unresolved activity or an unavailable ledger account")

type LinkedRule struct {
	ID                    string `json:"id"`
	Name                  string `json:"name"`
	Status                string `json:"status"`
	AllocationType        string `json:"allocationType"`
	FixedAmountKobo       *int64 `json:"fixedAmountKobo"`
	PercentageBasisPoints *int   `json:"percentageBasisPoints"`
	Priority              int    `json:"priority"`
}

type ActivityEntry struct {
	JournalID         string     `json:"journalId"`
	TransactionID     string     `json:"transactionId"`
	Reference         string     `json:"reference"`
	JournalType       string     `json:"journalType"`
	TransactionType   string     `json:"transactionType"`
	TransactionStatus string     `json:"transactionStatus"`
	JournalStatus     string     `json:"journalStatus"`
	Currency          string     `json:"currency"`
	DebitKobo         int64      `json:"debitKobo"`
	CreditKobo        int64      `json:"creditKobo"`
	CreatedAt         time.Time  `json:"createdAt"`
	PostedAt          *time.Time `json:"postedAt"`
}

type ActivityPage struct {
	WalletID        string          `json:"walletId"`
	LinkedSplitRule *LinkedRule     `json:"linkedSplitRule"`
	Entries         []ActivityEntry `json:"entries"`
	Limit           int             `json:"limit"`
	Offset          int             `json:"offset"`
	HasMore         bool            `json:"hasMore"`
	Scope           string          `json:"scope"`
}

type activityStore interface {
	WalletActivity(context.Context, string, string, int, int) (ActivityPage, error)
	ArchiveWallet(context.Context, string, string) (Wallet, error)
}

func activityPagination(r *http.Request) (int, int, error) {
	q := r.URL.Query()
	limit, offset := 20, 0
	for k, v := range q {
		if len(v) != 1 || (k != "limit" && k != "offset") {
			return 0, 0, errors.New("invalid pagination")
		}
		n, err := strconv.Atoi(v[0])
		if err != nil || n < 0 || (k == "limit" && (n < 1 || n > 100)) || (k == "offset" && n > 1000000) {
			return 0, 0, errors.New("invalid pagination")
		}
		if k == "limit" {
			limit = n
		} else {
			offset = n
		}
	}
	return limit, offset, nil
}
func (h *Handler) Activity(w http.ResponseWriter, r *http.Request, id string) {
	owner, ok := h.owner(w, r)
	if !ok {
		return
	}
	if !validID.MatchString(id) {
		reject(w, 404, "Wallet not found")
		return
	}
	limit, offset, err := activityPagination(r)
	if err != nil {
		reject(w, 400, "Invalid pagination")
		return
	}
	store, ok := h.store.(activityStore)
	if !ok {
		reject(w, 503, "Wallet activity unavailable")
		return
	}
	page, err := store.WalletActivity(r.Context(), owner, id, limit, offset)
	if err != nil {
		fail(w, err)
		return
	}
	if !sameID(page.WalletID, id) {
		fail(w, ErrInvalidFinancialRecord)
		return
	}
	respond(w, 200, page)
}

// Accept exactly {"confirm":true}; no user IDs, unknown or duplicate keys.
func archiveConsent(r io.Reader) bool {
	d := json.NewDecoder(r)
	t, e := d.Token()
	if e != nil || t != json.Delim('{') {
		return false
	}
	t, e = d.Token()
	if e != nil || t != "confirm" {
		return false
	}
	t, e = d.Token()
	if e != nil || t != true {
		return false
	}
	t, e = d.Token()
	if e != nil || t != json.Delim('}') {
		return false
	}
	_, e = d.Token()
	return e == io.EOF
}
func (h *Handler) Archive(w http.ResponseWriter, r *http.Request, id string) {
	owner, ok := h.owner(w, r)
	if !ok {
		return
	}
	if !validID.MatchString(id) {
		reject(w, 404, "Wallet not found")
		return
	}
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" {
		reject(w, 415, "Content-Type must be application/json")
		return
	}
	if !archiveConsent(http.MaxBytesReader(w, r.Body, 1024)) {
		reject(w, 400, "Explicit archive confirmation is required")
		return
	}
	store, ok := h.store.(activityStore)
	if !ok {
		reject(w, 503, "Wallet archiving unavailable")
		return
	}
	wallet, err := store.ArchiveWallet(r.Context(), owner, id)
	if errors.Is(err, ErrArchiveBlocked) {
		reject(w, 409, ErrArchiveBlocked.Error())
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	respond(w, 200, wallet.response())
}
