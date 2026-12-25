// Package paystack provides a sandbox-only payment-provider client.
package paystack

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode"
)

const baseURL = "https://api.paystack.co"
const maxResponseBytes = 1 << 20

var (
	ErrInvalidConfiguration = errors.New("invalid Paystack sandbox configuration")
	ErrTransport            = errors.New("Paystack request transport failed")
	ErrInvalidResponse      = errors.New("invalid Paystack response")
)

// Config deliberately accepts only a test key. The API host is fixed.
type Config struct{ SecretKey string }

type Client struct {
	secretKey  string
	httpClient *http.Client
}

// APIError deliberately omits raw provider messages and payloads.
type APIError struct{ HTTPStatus int }

func (e *APIError) Error() string {
	return fmt.Sprintf("Paystack rejected request (HTTP %d)", e.HTTPStatus)
}

func NewClient(config Config) (*Client, error) {
	key := config.SecretKey
	if !strings.HasPrefix(key, "sk_test_") || len(key) <= len("sk_test_") ||
		strings.ContainsAny(key, "*…") || strings.Contains(key, "...") || strings.IndexFunc(key, unicode.IsSpace) >= 0 {
		return nil, ErrInvalidConfiguration
	}
	return &Client{secretKey: key, httpClient: &http.Client{
		Timeout:       30 * time.Second,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse },
	}}, nil
}

// get is used only by internal methods with fixed provider paths.
// No automatic application-level retries are performed.
func (c *Client) get(ctx context.Context, path string, dest any) error {
	return c.getWithMeta(ctx, path, dest, nil)
}

// getWithMeta preserves pagination metadata without exposing provider payloads.
func (c *Client) getWithMeta(ctx context.Context, path string, dest any, meta *json.RawMessage) error {
	if c == nil || c.httpClient == nil || c.secretKey == "" {
		return ErrInvalidConfiguration
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+path, nil)
	if err != nil {
		return ErrInvalidConfiguration
	}
	req.Header.Set("Authorization", "Bearer "+c.secretKey)
	req.Header.Set("Accept", "application/json")
	res, err := c.httpClient.Do(req)
	if err != nil {
		// Avoid including URLs, credentials or arbitrary upstream error text.
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return ErrTransport
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return &APIError{HTTPStatus: res.StatusCode}
	}
	payload, err := io.ReadAll(io.LimitReader(res.Body, maxResponseBytes+1))
	if err != nil || len(payload) > maxResponseBytes {
		return ErrInvalidResponse
	}
	var envelope struct {
		Status *bool           `json:"status"`
		Data   json.RawMessage `json:"data"`
		Meta   json.RawMessage `json:"meta"`
	}
	if err := json.Unmarshal(payload, &envelope); err != nil || envelope.Status == nil {
		return ErrInvalidResponse
	}
	if !*envelope.Status {
		return &APIError{HTTPStatus: res.StatusCode}
	}
	if len(envelope.Data) == 0 || bytes.Equal(bytes.TrimSpace(envelope.Data), []byte("null")) {
		return ErrInvalidResponse
	}
	if err := json.Unmarshal(envelope.Data, dest); err != nil {
		return ErrInvalidResponse
	}
	if meta != nil {
		*meta = envelope.Meta
	}
	return nil
}
