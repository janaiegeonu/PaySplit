package monnify

import (
	"context"
	"net/http"
	"strings"
	"time"
)

// accessToken caches the token and renews it ahead of its reported expiry.
// The mutex prevents simultaneous requests from generating redundant tokens.
func (c *Client) accessToken(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if c.token != "" && c.now().Before(c.expiresAt) {
		return c.token, nil
	}
	var result struct {
		Token     string `json:"accessToken"`
		ExpiresIn int64  `json:"expiresIn"`
	}
	started := c.now()
	if err := c.do(ctx, http.MethodPost, "/api/v1/auth/login", "", nil, &result); err != nil {
		return "", err
	}
	if result.Token == "" || strings.ContainsAny(result.Token, " \t\r\n") || result.ExpiresIn <= 0 || result.ExpiresIn > 86400 {
		return "", ErrInvalidResponse
	}
	ttl := time.Duration(result.ExpiresIn) * time.Second
	margin := time.Minute
	if ttl < 2*margin {
		margin = ttl / 2
	}
	c.token = result.Token
	c.expiresAt = started.Add(ttl - margin)
	if !c.now().Before(c.expiresAt) {
		c.token = ""
		return "", ErrInvalidResponse
	}
	return c.token, nil
}
func (c *Client) invalidateToken(token string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.token == token {
		c.token = ""
		c.expiresAt = time.Time{}
	}
}
