package brevo

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/mail"
	"strings"
)

// SendTransactionalHTML is used only by the authenticated assessment worker.
// A 201 acknowledges provider acceptance, not inbox delivery. No automatic retry.
func (s *HTTPSender) SendTransactionalHTML(ctx context.Context, recipient, subject, html string) error {
	a, err := mail.ParseAddress(recipient)
	if err != nil || a.Address != recipient || len(recipient) > 254 || strings.ContainsAny(recipient, "\r\n\t ") || len(subject) == 0 || len(subject) > 150 || strings.ContainsAny(subject, "\r\n") || len(html) == 0 || len(html) > 131072 {
		return errors.New("invalid transactional message")
	}
	body, err := json.Marshal(map[string]any{"sender": map[string]string{"email": s.from, "name": s.name}, "to": []map[string]string{{"email": recipient}}, "subject": subject, "htmlContent": html, "tags": []string{"paysplit-assessment"}})
	if err != nil {
		return errors.New("transactional encoding failed")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.brevo.com/v3/smtp/email", bytes.NewReader(body))
	if err != nil {
		return errors.New("transactional request failed")
	}
	req.Header.Set("api-key", s.key)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, err := s.client.Do(req)
	if err != nil {
		return errors.New("transactional request uncertain")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		return fmt.Errorf("Brevo transactional status %d", resp.StatusCode)
	}
	// Require a bounded acceptance receipt. An ambiguous response is never retried.
	var receipt struct {
		MessageID string `json:"messageId"`
	}
	if err = json.NewDecoder(io.LimitReader(resp.Body, 65536)).Decode(&receipt); err != nil || strings.TrimSpace(receipt.MessageID) == "" {
		return errors.New("Brevo acceptance receipt unavailable")
	}
	return nil
}
