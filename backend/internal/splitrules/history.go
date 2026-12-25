package splitrules

import (
	"net/http"
	"strconv"
	"time"
)

// Historical snapshots are retained even after a configuration is edited/deleted.
type Allocation struct {
	ID                    string    `json:"id"`
	ExecutionID           string    `json:"executionId"`
	TransactionID         *string   `json:"transactionId"`
	RuleName              string    `json:"ruleName"`
	DestinationType       string    `json:"destinationType"`
	DestinationID         string    `json:"destinationId"`
	DestinationName       string    `json:"destinationName"`
	AllocationType        string    `json:"allocationType"`
	FixedAmountKobo       *int64    `json:"fixedAmountKobo"`
	PercentageBasisPoints *int32    `json:"percentageBasisPoints"`
	Priority              int16     `json:"priority"`
	RequestedAmountKobo   int64     `json:"requestedAmountKobo"`
	AllocatedAmountKobo   int64     `json:"allocatedAmountKobo"`
	Status                string    `json:"status"`
	TransactionStatus     *string   `json:"transactionStatus"`
	CreatedAt             time.Time `json:"createdAt"`
}

func (h *Handler) History(w http.ResponseWriter, r *http.Request, id string) {
	u, ok := h.user(w, r)
	if !ok {
		return
	}
	if !idPattern.MatchString(id) {
		failure(w, ErrNotFound)
		return
	}
	limit, offset := 20, 0
	for k, v := range r.URL.Query() {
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
	rows, e := h.store.History(r.Context(), u, id, limit+1, offset)
	if e != nil {
		failure(w, e)
		return
	}
	more := len(rows) > limit
	if more {
		rows = rows[:limit]
	}
	if rows == nil {
		rows = []Allocation{}
	}
	reply(w, 200, map[string]any{"ruleId": id, "entries": rows, "limit": limit, "offset": offset, "hasMore": more, "scope": "split_allocations_only"})
}
