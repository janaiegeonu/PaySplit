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
	"net/url"
	"strings"
	"time"
)

type HTTPSender struct {
	key, from, name, base string
	client                *http.Client
}

func NewHTTPSender(key, from, name, base string) (*HTTPSender, error) {
	u, e := url.Parse(base)
	a, ae := mail.ParseAddress(from)
	if e != nil || u == nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || ae != nil || a.Address != from || strings.TrimSpace(key) == "" || strings.ContainsAny(key, "\r\n") {
		return nil, errors.New("invalid Brevo HTTPS configuration")
	}
	if name == "" {
		name = "PaySplit"
	}
	return &HTTPSender{key, from, name, base, &http.Client{Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}
func (s *HTTPSender) SendVerification(ctx context.Context, recipient, token string) error {
	a, e := mail.ParseAddress(strings.TrimSpace(recipient))
	if e != nil || a.Address != strings.TrimSpace(recipient) || token == "" {
		return errors.New("invalid verification recipient or token")
	}
	link := s.base + "/verify-email.html?token=" + url.QueryEscape(token)
	return s.sendText(ctx, a.Address, "Verify your PaySplit email address", "Welcome to the PaySplit assessment sandbox. Confirm your email using this single-use link:\n\n"+link+"\n\nIf you did not request this, ignore this email.")
}

func (s *HTTPSender) sendText(ctx context.Context, recipient, subject, content string) error {
	return s.sendBody(ctx, recipient, subject, "textContent", content)
}

func (s *HTTPSender) sendBody(ctx context.Context, recipient, subject, bodyField, content string) error {
	if bodyField != "textContent" && bodyField != "htmlContent" {
		return errors.New("invalid email body type")
	}
	body, e := json.Marshal(map[string]any{"sender": map[string]string{"email": s.from, "name": s.name}, "to": []map[string]string{{"email": recipient}}, "subject": subject, bodyField: content})
	if e != nil {
		return errors.New("email encoding failed")
	}
	req, e := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.brevo.com/v3/smtp/email", bytes.NewReader(body))
	if e != nil {
		return errors.New("email request failed")
	}
	req.Header.Set("api-key", s.key)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, e := s.client.Do(req)
	if e != nil {
		return errors.New("Brevo HTTPS request failed")
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 65536))
	if resp.StatusCode != 201 {
		return fmt.Errorf("Brevo HTTPS returned status %d", resp.StatusCode)
	}
	return nil
}
