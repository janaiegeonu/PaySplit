package brevo

import (
	"context"
	"encoding/base64"
	"errors"
	"net/mail"
	"net/url"
	"strings"
)

func (s *HTTPSender) SendRecovery(ctx context.Context, recipient, token string, changed bool) error {
	a, e := mail.ParseAddress(recipient)
	if e != nil || a.Address != recipient || len(recipient) > 254 {
		return errors.New("invalid recovery recipient")
	}
	if changed {
		if token != "" {
			return errors.New("unexpected recovery token")
		}
		return s.sendBody(ctx, a.Address, "Your PaySplit password was changed", "htmlContent", recoveryHTML("", s.base, true))
	}
	b, e := base64.RawURLEncoding.Strict().DecodeString(token)
	if e != nil || len(b) != 32 || base64.RawURLEncoding.EncodeToString(b) != token || strings.ContainsAny(token, "\r\n") {
		return errors.New("invalid recovery token")
	}
	link := s.base + "/recover.html#token=" + url.QueryEscape(token)
	return s.sendBody(ctx, a.Address, "Reset your PaySplit password", "htmlContent", recoveryHTML(link, s.base, false))
}
