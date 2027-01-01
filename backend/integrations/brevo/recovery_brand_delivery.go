package brevo

import (
	"context"
	"errors"
	"log"
	"strings"
)

// Keep recovery mail on the HTML-only transport. Never log the link or recipient.
func (s *HTTPSender) sendBrandedRecovery(ctx context.Context, recipient, subject, link string, changed bool) error {
	body := recoveryHTML(link, s.base, changed)
	if !strings.Contains(body, "ACCOUNT SECURITY") || !strings.Contains(body, "<table") || !strings.Contains(body, "style=") || !strings.Contains(body, "href=") {
		return errors.New("branded recovery email unavailable")
	}
	if err := s.sendBody(ctx, recipient, subject, "htmlContent", body); err != nil {
		return err
	}
	log.Print("[brevo recovery] branded HTML accepted by provider")
	return nil
}
