package bytid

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
)

const officialBaseURL = "https://api.bytid.com/v1"

const maxResponseSize = 1024 * 1024

var (
	ErrInvalidConfiguration = errors.New(
		"invalid Bytid configuration",
	)

	ErrUnexpectedEnvironment = errors.New(
		"unexpected Bytid verification environment",
	)
)

// Config contains the Bytid integration settings.
type Config struct {
	Environment string
	BaseURL     string
	APIKey      string
}

// Client communicates with the Bytid API.
type Client struct {
	baseURL     string
	apiKey      string
	environment string
	httpClient  *http.Client
}

// NewClient creates a sandbox-only Bytid client.
func NewClient(config Config) (*Client, error) {

	config.Environment = strings.ToLower(
		strings.TrimSpace(config.Environment),
	)

	config.BaseURL = strings.TrimRight(
		strings.TrimSpace(config.BaseURL),
		"/",
	)

	config.APIKey = strings.TrimSpace(config.APIKey)

	// Only sandbox mode is supported during development.
	if config.Environment != "sandbox" {
		return nil, fmt.Errorf(
			"%w: only sandbox mode is currently supported",
			ErrInvalidConfiguration,
		)
	}

	// Prevent accidental transmission of credentials
	// to an untrusted server.
	if config.BaseURL != officialBaseURL {
		return nil, fmt.Errorf(
			"%w: invalid API base URL",
			ErrInvalidConfiguration,
		)
	}

	if !strings.HasPrefix(config.APIKey, "uvk_test_") ||
		len(config.APIKey) <= len("uvk_test_") ||
		strings.Contains(config.APIKey, "...") ||
		strings.Contains(config.APIKey, "…") ||
		strings.ContainsAny(config.APIKey, " \t\r\n") {

		return nil, fmt.Errorf(
			"%w: a complete sandbox API key is required",
			ErrInvalidConfiguration,
		)
	}

	return &Client{
		baseURL:     config.BaseURL,
		apiKey:      config.APIKey,
		environment: "test",

		httpClient: &http.Client{
			Timeout: 30 * time.Second,

			// Do not forward API credentials through redirects.
			CheckRedirect: func(
				req *http.Request,
				via []*http.Request,
			) error {
				return http.ErrUseLastResponse
			},
		},
	}, nil
}

// APIError represents a rejected Bytid API request.
// Raw provider responses are deliberately excluded.
type APIError struct {
	HTTPStatus int
	Code       string
	RequestID  string
}

func (e *APIError) Error() string {
	return fmt.Sprintf(
		"Bytid API error: HTTP %d, code=%s, request_id=%s",
		e.HTTPStatus,
		e.Code,
		e.RequestID,
	)
}

// apiResponse is the standard Bytid response envelope.
type apiResponse struct {
	Success bool            `json:"success"`
	Data    json.RawMessage `json:"data"`
	Error   *struct {
		Code string `json:"code"`
	} `json:"error"`
	RequestID string `json:"request_id"`
}

// do executes an authenticated JSON API request.
func (c *Client) do(
	ctx context.Context,
	method string,
	path string,
	input any,
	output any,
) error {

	if c == nil || c.httpClient == nil {
		return ErrInvalidConfiguration
	}

	var body io.Reader

	if input != nil {

		payload, err := json.Marshal(input)

		if err != nil {
			return fmt.Errorf(
				"failed to encode Bytid request: %w",
				err,
			)
		}

		body = bytes.NewReader(payload)
	}

	request, err := http.NewRequestWithContext(
		ctx,
		method,
		c.baseURL+path,
		body,
	)

	if err != nil {
		return fmt.Errorf(
			"failed to create Bytid request: %w",
			err,
		)
	}

	request.Header.Set(
		"Authorization",
		"Bearer "+c.apiKey,
	)

	request.Header.Set(
		"Accept",
		"application/json",
	)

	if input != nil {
		request.Header.Set(
			"Content-Type",
			"application/json",
		)
	}

	response, err := c.httpClient.Do(request)

	if err != nil {
		return fmt.Errorf(
			"Bytid request failed: %w",
			err,
		)
	}

	defer response.Body.Close()

	payload, err := io.ReadAll(
		io.LimitReader(
			response.Body,
			maxResponseSize+1,
		),
	)

	if err != nil {
		return fmt.Errorf(
			"failed to read Bytid response: %w",
			err,
		)
	}

	if len(payload) > maxResponseSize {
		return errors.New(
			"Bytid response exceeded the permitted size",
		)
	}

	var result apiResponse

	decodeErr := json.Unmarshal(payload, &result)

	if response.StatusCode < 200 ||
		response.StatusCode >= 300 ||
		(decodeErr == nil && !result.Success) {

		code := "unknown_error"

		if result.Error != nil &&
			result.Error.Code != "" {
			code = result.Error.Code
		}

		requestID := result.RequestID

		if requestID == "" {
			requestID = response.Header.Get("X-Request-Id")
		}

		return &APIError{
			HTTPStatus: response.StatusCode,
			Code:       code,
			RequestID:  requestID,
		}
	}

	if decodeErr != nil {
		return errors.New(
			"invalid JSON response from Bytid",
		)
	}

	if len(result.Data) == 0 ||
		string(result.Data) == "null" {

		return errors.New(
			"Bytid returned an empty response",
		)
	}

	if output != nil {
		if err := json.Unmarshal(
			result.Data,
			output,
		); err != nil {

			var typeErr *json.UnmarshalTypeError

			if errors.As(err, &typeErr) {
				return fmt.Errorf(
					"unexpected Bytid response structure: field=%q expected_type=%v received_type=%q",
					typeErr.Field,
					typeErr.Type,
					typeErr.Value,
				)
			}

			return errors.New(
				"Bytid response could not be decoded",
			)
		}
	}

	return nil
}
