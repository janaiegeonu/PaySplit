package admin

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

type fakePayinStore struct {
	err    error
	calls  int
	replay bool
	input  PayinInput
}

func (f *fakePayinStore) PayinCapability(context.Context, string) (any, error) {
	return map[string]bool{"payinEnabled": true}, f.err
}
func (f *fakePayinStore) PreviewPayin(_ context.Context, _ string, in PayinInput) (any, error) {
	f.calls++
	f.input = in
	return map[string]bool{"estimateOnly": true}, f.err
}
func (f *fakePayinStore) ExecutePayin(_ context.Context, _ string, in PayinInput) (any, bool, error) {
	f.calls++
	f.input = in
	return map[string]bool{"simulated": true, "replayed": f.replay}, f.replay, f.err
}
func (f *fakePayinStore) ReadPayins(context.Context, string, Query) (any, error) {
	return map[string]any{"items": []any{}}, f.err
}
func TestAdminPayinHTTP(t *testing.T) {
	f := &fakePayinStore{}
	h := PayinHandler{f}
	token, e := newToken()
	if e != nil {
		t.Fatal(e)
	}
	auth := "Bearer " + token
	preview := func(w http.ResponseWriter, r *http.Request) { h.Submit(w, r, false) }
	execute := func(w http.ResponseWriter, r *http.Request) { h.Submit(w, r, true) }
	body := `{"userId":"11111111-1111-4111-8111-111111111111","requestId":"22222222-2222-4222-8222-222222222222","amountKobo":30000000}`
	confirmed := strings.TrimSuffix(body, "}") + `,"confirm":true,"reviewHash":"` + strings.Repeat("a", 64) + `"}`
	for _, bad := range []string{`{}`, strings.Replace(body, "30000000", "0", 1), strings.Replace(body, "30000000", "1000000001", 1), strings.Replace(body, "30000000", "1.5", 1), strings.TrimSuffix(body, "}") + `,"amountKobo":1}`, strings.TrimSuffix(body, "}") + `,"adminId":"forged"}`, body + ` {}`, confirmed} {
		if w := request(t, preview, "POST", "/api/admin/payins/preview", bad, auth); w.Code != 400 {
			t.Fatal("bad preview accepted", w.Code, bad)
		}
	}
	for _, bad := range []string{body, strings.Replace(confirmed, `"confirm":true`, `"confirm":false`, 1), strings.Replace(confirmed, strings.Repeat("a", 64), "bad", 1)} {
		if w := request(t, execute, "POST", "/api/admin/payins", bad, auth); w.Code != 400 {
			t.Fatal("bad confirmation accepted", w.Code)
		}
	}
	if w := request(t, execute, "POST", "/api/admin/payins", confirmed, "Bearer customer-token"); w.Code != 401 || f.calls != 0 {
		t.Fatal("customer token accepted")
	}
	for _, c := range []struct {
		err  error
		code int
	}{{ErrUnauthorized, 401}, {ErrPayinDisabled, 403}, {ErrPayinForbidden, 403}, {ErrPayinIneligible, 403}, {ErrPayinUnavailable, 409}, {ErrPayinConflict, 409}} {
		f.err = c.err
		if w := request(t, execute, "POST", "/api/admin/payins", confirmed, auth); w.Code != c.code {
			t.Fatal(c.err, w.Code)
		}
	}
	f.err = nil
	if w := request(t, preview, "POST", "/api/admin/payins/preview", body, auth); w.Code != 200 || f.input.AmountKobo != 30000000 || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("preview failed", w.Code)
	}
	if w := request(t, execute, "POST", "/api/admin/payins", confirmed, auth); w.Code != 201 {
		t.Fatal("execution failed", w.Code)
	}
	f.replay = true
	if w := request(t, execute, "POST", "/api/admin/payins", confirmed, auth); w.Code != 200 {
		t.Fatal("replay failed", w.Code)
	}
	if w := request(t, h.Capability, "GET", "/api/admin/payin-capability", "", auth); w.Code != 200 {
		t.Fatal("capability failed")
	}
}
