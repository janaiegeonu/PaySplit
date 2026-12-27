package salarypayments

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHostedWebhookRejectsBeforeStorage(t *testing.T) {
	f := &FlutterwaveFlow{Secret: strings.Repeat("a", 32)}
	for _, v := range []struct {
		method, body, secret string
		want                 int
	}{
		{"GET", "", "", 405}, {"POST", `{"event":"charge.completed","data":{"id":1}}`, "", 401}, {"POST", `{"event":"charge.completed","data":{"id":1}}`, strings.Repeat("b", 32), 401}, {"POST", "not json", strings.Repeat("a", 32), 400}, {"POST", `{"event":"charge.completed","data":{"id":0}}`, strings.Repeat("a", 32), 400}, {"POST", `{"event":"unrelated","data":{"id":1}}`, strings.Repeat("a", 32), 200}, {"POST", `{"event":"unrelated","data":{"id":"123"}}`, strings.Repeat("a", 32), 200}, {"POST", `{"event":"charge.completed","data":{"id":"bad"}}`, strings.Repeat("a", 32), 400},
	} {
		r := httptest.NewRequest(v.method, "/webhooks/flutterwave", strings.NewReader(v.body))
		if v.secret != "" {
			r.Header.Set("verif-hash", v.secret)
		}
		w := httptest.NewRecorder()
		f.Webhook(w, r)
		if w.Code != v.want {
			t.Fatalf("got %d want %d", w.Code, v.want)
		}
	}
}
func TestHostedFlowRejectsUnconfiguredDatabase(t *testing.T) {
	if f, e := NewHostedFlutterwaveFlow(nil, nil, nil, strings.Repeat("a", 32), "hosted_customer", nil, 0); e == nil || f != nil {
		t.Fatal("unconfigured hosted flow accepted")
	}
}
