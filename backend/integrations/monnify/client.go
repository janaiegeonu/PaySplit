// Package monnify implements sandbox-only reserved-account operations.
package monnify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
)

const sandboxBaseURL = "https://sandbox.monnify.com"
const maxResponseBytes = 1 << 20

var (
	ErrInvalidConfig   = errors.New("invalid Monnify sandbox configuration")
	ErrInvalidInput    = errors.New("invalid Monnify request input")
	ErrInvalidResponse = errors.New("invalid Monnify response")
	ErrTransport       = errors.New("Monnify transport failure")
)

// Config is server-side only. Never log or serialize it.
type Config struct {
	Environment  string
	BaseURL      string
	APIKey       string
	SecretKey    string
	ContractCode string
}

type Client struct {
	baseURL, apiKey, secretKey, contractCode string
	httpClient                               *http.Client
	mu                                       sync.Mutex
	token                                    string
	expiresAt                                time.Time
	now                                      func() time.Time
}

func NewClient(cfg Config) (*Client, error) {
	cfg.Environment = strings.TrimSpace(cfg.Environment)
	cfg.BaseURL = strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	cfg.APIKey = strings.TrimSpace(cfg.APIKey)
	cfg.SecretKey = strings.TrimSpace(cfg.SecretKey)
	cfg.ContractCode = strings.TrimSpace(cfg.ContractCode)
	// Sandbox isolation is enforced by the mode, official host and test API key.
	// The secret is opaque: Monnify does not consistently specify a prefix.
	switch {
	case cfg.Environment != "sandbox":
		return nil, fmt.Errorf("%w: environment must be sandbox", ErrInvalidConfig)
	case cfg.BaseURL != sandboxBaseURL:
		return nil, fmt.Errorf("%w: invalid sandbox base URL", ErrInvalidConfig)
	case !strings.HasPrefix(cfg.APIKey, "MK_TEST_") || len(cfg.APIKey) <= len("MK_TEST_") || !validCredential(cfg.APIKey):
		return nil, fmt.Errorf("%w: complete sandbox API key required", ErrInvalidConfig)
	case !validCredential(cfg.SecretKey) || cfg.SecretKey == "SK_TEST_":
		return nil, fmt.Errorf("%w: complete secret key required", ErrInvalidConfig)
	case strings.HasPrefix(cfg.SecretKey, "SK_PROD_") || strings.HasPrefix(cfg.SecretKey, "SK_LIVE_"):
		return nil, fmt.Errorf("%w: live secret key is not permitted", ErrInvalidConfig)
	case !validCredential(cfg.ContractCode):
		return nil, fmt.Errorf("%w: valid contract code required", ErrInvalidConfig)
	}
	return &Client{baseURL: sandboxBaseURL, apiKey: cfg.APIKey, secretKey: cfg.SecretKey, contractCode: cfg.ContractCode,
		httpClient: &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, now: time.Now}, nil
}
func validCredential(v string) bool {
	return v != "" && len(v) <= 512 && !strings.ContainsAny(v, " \t\r\n:*…") && !strings.Contains(v, "...")
}

// APIError intentionally excludes response messages, payloads and headers.
type APIError struct {
	HTTPStatus int
	Code       string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("Monnify rejected request (HTTP %d, code %s)", e.HTTPStatus, e.Code)
}

var safeCode = regexp.MustCompile(`^[0-9]{1,12}$`)

type envelope struct {
	Successful *bool           `json:"requestSuccessful"`
	Code       string          `json:"responseCode"`
	Body       json.RawMessage `json:"responseBody"`
}

// do makes exactly one HTTP request. Never retry an account creation POST.
func (c *Client) do(ctx context.Context, method, path, token string, input, output any) error {
	var body io.Reader
	if input != nil {
		b, err := json.Marshal(input)
		if err != nil {
			return ErrInvalidInput
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, body)
	if err != nil {
		return ErrInvalidInput
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	if token == "" {
		req.SetBasicAuth(c.apiKey, c.secretKey)
	} else {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return ErrTransport
	}
	defer resp.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return ErrTransport
	}
	if len(payload) > maxResponseBytes {
		return ErrInvalidResponse
	}
	var env envelope
	decodeErr := json.Unmarshal(payload, &env)
	code := "unknown"
	if safeCode.MatchString(env.Code) {
		code = env.Code
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return &APIError{resp.StatusCode, code}
	}
	if decodeErr != nil || env.Successful == nil {
		return ErrInvalidResponse
	}
	if !*env.Successful {
		return &APIError{resp.StatusCode, code}
	}
	if env.Code != "0" || len(env.Body) == 0 || bytes.Equal(bytes.TrimSpace(env.Body), []byte("null")) {
		return ErrInvalidResponse
	}
	if err := json.Unmarshal(env.Body, output); err != nil {
		return ErrInvalidResponse
	}
	return nil
}
