package zeptomail

import (
	"context"
	"crypto/tls"
	"fmt"
	"mime"
	"net"
	"net/mail"
	"net/smtp"
	"net/url"
	"strings"
	"time"
)

type Config struct {
	Host       string
	Port       int
	Username   string
	Password   string
	From       string
	AppBaseURL string
}

type Sender struct {
	host     string
	port     int
	username string
	password string
	from     *mail.Address
	baseURL  string
}

func NewSender(config Config) (*Sender, error) {
	config.Host = strings.TrimSpace(config.Host)
	config.Username = strings.TrimSpace(config.Username)
	config.Password = strings.TrimSpace(config.Password)
	config.AppBaseURL = strings.TrimRight(
		strings.TrimSpace(config.AppBaseURL),
		"/",
	)

	if config.Host == "" ||
		config.Username == "" ||
		config.Password == "" {
		return nil, fmt.Errorf("SMTP configuration is incomplete")
	}

	// This implementation deliberately uses STARTTLS on port 587.
	if config.Port != 587 {
		return nil, fmt.Errorf("SMTP port 587 is required")
	}

	from, err := mail.ParseAddress(config.From)
	if err != nil || from.Address == "" {
		return nil, fmt.Errorf("invalid SMTP sender address")
	}

	baseURL, err := url.Parse(config.AppBaseURL)
	if err != nil ||
		baseURL.Host == "" ||
		baseURL.User != nil ||
		baseURL.RawQuery != "" ||
		baseURL.Fragment != "" {
		return nil, fmt.Errorf("invalid application base URL")
	}

	if baseURL.Scheme != "https" &&
		!(baseURL.Scheme == "http" && baseURL.Hostname() == "localhost") &&
		!(baseURL.Scheme == "http" && baseURL.Hostname() == "127.0.0.1") {
		return nil, fmt.Errorf("application URL must use HTTPS outside local development")
	}

	return &Sender{
		host:     config.Host,
		port:     config.Port,
		username: config.Username,
		password: config.Password,
		from:     from,
		baseURL:  config.AppBaseURL,
	}, nil
}

func (s *Sender) SendVerification(
	ctx context.Context,
	recipient string,
	token string,
) error {
	if s == nil {
		return fmt.Errorf("email sender is unavailable")
	}

	to, err := mail.ParseAddress(strings.TrimSpace(recipient))
	if err != nil {
		return fmt.Errorf("invalid recipient email address")
	}

	if token == "" {
		return fmt.Errorf("verification token is required")
	}

	// The verification link points to our backend endpoint.
	verifyURL := s.baseURL + "/api/auth/verify-email?token=" +
		url.QueryEscape(token)

	subject := mime.QEncoding.Encode(
		"UTF-8",
		"Verify your PaySplit email address",
	)

	body := fmt.Sprintf(
		"Hello,\r\n\r\n"+
			"Welcome to PaySplit!\r\n\r\n"+
			"Please verify your email address by opening this link:\r\n\r\n"+
			"%s\r\n\r\n"+
			"This link expires after 24 hours and can only be used once.\r\n\r\n"+
			"If you did not create a PaySplit account, you can ignore this email.\r\n\r\n"+
			"PaySplit Team\r\n",
		verifyURL,
	)

	message := strings.Join([]string{
		"From: " + s.from.String(),
		"To: " + to.String(),
		"Subject: " + subject,
		"MIME-Version: 1.0",
		"Content-Type: text/plain; charset=UTF-8",
		"Content-Transfer-Encoding: 8bit",
		"",
		body,
	}, "\r\n")

	return s.send(ctx, to.Address, []byte(message))
}

func (s *Sender) send(
	ctx context.Context,
	recipient string,
	message []byte,
) error {
	address := net.JoinHostPort(
		s.host,
		fmt.Sprintf("%d", s.port),
	)

	dialer := net.Dialer{
		Timeout: 10 * time.Second,
	}

	conn, err := dialer.DialContext(ctx, "tcp", address)
	if err != nil {
		return fmt.Errorf("failed to connect to SMTP server: %w", err)
	}

	defer conn.Close()

	deadline := time.Now().Add(20 * time.Second)

	if ctxDeadline, ok := ctx.Deadline(); ok &&
		ctxDeadline.Before(deadline) {
		deadline = ctxDeadline
	}

	if err := conn.SetDeadline(deadline); err != nil {
		return fmt.Errorf("failed to set SMTP deadline: %w", err)
	}

	stop := context.AfterFunc(ctx, func() {
		_ = conn.Close()
	})
	defer stop()

	client, err := smtp.NewClient(conn, s.host)
	if err != nil {
		return fmt.Errorf("failed to create SMTP client: %w", err)
	}

	defer client.Close()

	// Never send SMTP credentials over an unencrypted connection.
	supportsSTARTTLS, _ := client.Extension("STARTTLS")

	if !supportsSTARTTLS {
		return fmt.Errorf("SMTP server does not support STARTTLS")
	}

	err = client.StartTLS(&tls.Config{
		ServerName: s.host,
		MinVersion: tls.VersionTLS12,
	})
	if err != nil {
		return fmt.Errorf("SMTP TLS negotiation failed: %w", err)
	}

	auth := smtp.PlainAuth(
		"",
		s.username,
		s.password,
		s.host,
	)

	if err := client.Auth(auth); err != nil {
		return fmt.Errorf("SMTP authentication failed: %w", err)
	}

	if err := client.Mail(s.from.Address); err != nil {
		return fmt.Errorf("SMTP sender rejected: %w", err)
	}

	if err := client.Rcpt(recipient); err != nil {
		return fmt.Errorf("SMTP recipient rejected: %w", err)
	}

	writer, err := client.Data()
	if err != nil {
		return fmt.Errorf("failed to start SMTP message: %w", err)
	}

	if _, err := writer.Write(message); err != nil {
		_ = writer.Close()
		return fmt.Errorf("failed to send email content: %w", err)
	}

	if err := writer.Close(); err != nil {
		return fmt.Errorf("SMTP message delivery failed: %w", err)
	}

	if err := client.Quit(); err != nil {
		return fmt.Errorf("SMTP session did not close cleanly: %w", err)
	}

	return nil
}
