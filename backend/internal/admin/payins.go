package admin

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"regexp"
	"strings"
)

const maxAdminPayinKobo int64 = 1000000000

var ErrPayinDisabled = errors.New("local admin pay-ins disabled")
var ErrPayinForbidden = errors.New("admin pay-in permission required")
var ErrPayinIneligible = errors.New("sandbox financial eligibility required")
var ErrPayinConflict = errors.New("pay-in review stale or request conflicts")
var ErrPayinUnavailable = errors.New("sandbox salary account or funding unavailable")
var reviewHashPattern = regexp.MustCompile(`^[a-f0-9]{64}$`)

type PayinInput struct {
	UserID     string `json:"userId"`
	RequestID  string `json:"requestId"`
	AmountKobo int64  `json:"amountKobo"`
	ReviewHash string `json:"reviewHash,omitempty"`
	Confirm    bool   `json:"confirm,omitempty"`
}

type payinStore interface {
	PayinCapability(context.Context, string) (any, error)
	PreviewPayin(context.Context, string, PayinInput) (any, error)
	ExecutePayin(context.Context, string, PayinInput) (any, bool, error)
	ReadPayins(context.Context, string, Query) (any, error)
}
type PayinHandler struct{ store payinStore }

func validPayinID(v string) bool {
	return idPattern.MatchString(v) && v != "00000000-0000-0000-0000-000000000000"
}
func parsePayin(w http.ResponseWriter, r *http.Request, execute bool) (PayinInput, error) {
	var in PayinInput
	mt, _, e := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if e != nil || mt != "application/json" || r.URL.RawQuery != "" {
		return in, ErrInvalid
	}
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	t, e := d.Token()
	if e != nil || t != json.Delim('{') {
		return in, ErrInvalid
	}
	seen := map[string]bool{}
	for d.More() {
		t, e = d.Token()
		k, ok := t.(string)
		if e != nil || !ok || seen[k] {
			return in, ErrInvalid
		}
		seen[k] = true
		switch k {
		case "userId":
			e = d.Decode(&in.UserID)
		case "requestId":
			e = d.Decode(&in.RequestID)
		case "amountKobo":
			e = d.Decode(&in.AmountKobo)
		case "reviewHash":
			if !execute {
				return in, ErrInvalid
			}
			e = d.Decode(&in.ReviewHash)
		case "confirm":
			if !execute {
				return in, ErrInvalid
			}
			e = d.Decode(&in.Confirm)
		default:
			return in, ErrInvalid
		}
		if e != nil {
			return in, ErrInvalid
		}
	}
	t, e = d.Token()
	if e != nil || t != json.Delim('}') {
		return in, ErrInvalid
	}
	var extra any
	if d.Decode(&extra) != io.EOF {
		return in, ErrInvalid
	}
	in.UserID = strings.ToLower(in.UserID)
	in.RequestID = strings.ToLower(in.RequestID)
	if !validPayinID(in.UserID) || !validPayinID(in.RequestID) || in.AmountKobo < 1 || in.AmountKobo > maxAdminPayinKobo {
		return in, ErrInvalid
	}
	if execute && (!in.Confirm || !reviewHashPattern.MatchString(in.ReviewHash)) {
		return in, ErrInvalid
	}
	return in, nil
}
func payinError(w http.ResponseWriter, e error) {
	switch {
	case errors.Is(e, ErrPayinDisabled):
		fail(w, 403, "Sandbox administrative pay-ins are disabled")
	case errors.Is(e, ErrPayinForbidden):
		fail(w, 403, "Admin pay-in permission required")
	case errors.Is(e, ErrPayinIneligible):
		fail(w, 403, "Sandbox financial eligibility is required")
	case errors.Is(e, ErrPayinConflict):
		fail(w, 409, "Review changed or request ID conflicts; retry the original request or review a new request")
	case errors.Is(e, ErrPayinUnavailable):
		fail(w, 409, "Sandbox salary account or funding unavailable")
	default:
		handleError(w, e)
	}
}
func (h PayinHandler) Capability(w http.ResponseWriter, r *http.Request) {
	token, ok := tokenFrom(r)
	if !ok {
		handleError(w, ErrUnauthorized)
		return
	}
	if r.URL.RawQuery != "" {
		handleError(w, ErrInvalid)
		return
	}
	v, e := h.store.PayinCapability(r.Context(), token)
	if e != nil {
		payinError(w, e)
		return
	}
	reply(w, 200, v)
}
func (h PayinHandler) Submit(w http.ResponseWriter, r *http.Request, execute bool) {
	token, ok := tokenFrom(r)
	if !ok {
		handleError(w, ErrUnauthorized)
		return
	}
	in, e := parsePayin(w, r, execute)
	if e != nil {
		handleError(w, e)
		return
	}
	if !execute {
		v, e := h.store.PreviewPayin(r.Context(), token, in)
		if e != nil {
			payinError(w, e)
			return
		}
		reply(w, 200, v)
		return
	}
	v, replay, e := h.store.ExecutePayin(r.Context(), token, in)
	if e != nil {
		payinError(w, e)
		return
	}
	status := 201
	if replay {
		status = 200
	}
	reply(w, status, v)
}
func (h PayinHandler) Read(w http.ResponseWriter, r *http.Request, id string) {
	token, ok := tokenFrom(r)
	if !ok {
		handleError(w, ErrUnauthorized)
		return
	}
	if id != "" && r.URL.RawQuery != "" {
		handleError(w, ErrInvalid)
		return
	}
	q, e := parseQuery(r, "payin-runs", id)
	if e != nil {
		handleError(w, e)
		return
	}
	if id != "" && !validPayinID(strings.ToLower(id)) {
		handleError(w, ErrNotFound)
		return
	}
	v, e := h.store.ReadPayins(r.Context(), token, q)
	if e != nil {
		payinError(w, e)
		return
	}
	reply(w, 200, v)
}
