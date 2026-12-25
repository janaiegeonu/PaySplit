package brevo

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
	Host        string
	Port        int
	Login       string
	Key         string
	SenderEmail string
	SenderName  string
	AppBaseURL  string
}

type Sender struct {
	host    string
	port    int
	login   string
	key     string
	from    *mail.Address
	baseURL string
}

func NewSender(config Config) (*Sender, error) {
	config.Host = strings.TrimSpace(config.Host)
	config.Login = strings.TrimSpace(config.Login)
	config.Key = strings.TrimSpace(config.Key)
	config.SenderEmail = strings.TrimSpace(config.SenderEmail)
	config.SenderName = strings.TrimSpace(config.SenderName)

	config.AppBaseURL = strings.TrimRight(
		strings.TrimSpace(config.AppBaseURL),
		"/",
	)

	// Check required SMTP settings.
	if config.Host == "" ||
		config.Login == "" ||
		config.Key == "" ||
		config.SenderEmail == "" {
		return nil, fmt.Errorf(
			"Brevo SMTP configuration is incomplete",
		)
	}

	// This implementation uses STARTTLS on port 587.
	if config.Port != 587 {
		return nil, fmt.Errorf(
			"Brevo SMTP port 587 is required",
		)
	}

	// Validate the sender email.
	parsedSender, err := mail.ParseAddress(config.SenderEmail)
	if err != nil || parsedSender.Address == "" {
		return nil, fmt.Errorf(
			"invalid Brevo sender email address",
		)
	}

	// Use PaySplit as the default sender name.
	if config.SenderName == "" {
		config.SenderName = "PaySplit"
	}

	from := &mail.Address{
		Name:    config.SenderName,
		Address: parsedSender.Address,
	}

	// Validate the application URL.
	baseURL, err := url.Parse(config.AppBaseURL)

	if err != nil ||
		baseURL.Host == "" ||
		baseURL.User != nil ||
		baseURL.RawQuery != "" ||
		baseURL.Fragment != "" {
		return nil, fmt.Errorf(
			"invalid application base URL",
		)
	}

	// HTTPS is mandatory outside local development.
	if baseURL.Scheme != "https" &&
		!(baseURL.Scheme == "http" &&
			baseURL.Hostname() == "localhost") &&
		!(baseURL.Scheme == "http" &&
			baseURL.Hostname() == "127.0.0.1") {
		return nil, fmt.Errorf(
			"application URL must use HTTPS outside local development",
		)
	}

	return &Sender{
		host:    config.Host,
		port:    config.Port,
		login:   config.Login,
		key:     config.Key,
		from:    from,
		baseURL: config.AppBaseURL,
	}, nil
}

// SendVerification sends the user's email verification link.
func (s *Sender) SendVerification(
	ctx context.Context,
	recipient string,
	token string,
) error {

	if s == nil {
		return fmt.Errorf(
			"Brevo email sender is unavailable",
		)
	}

	to, err := mail.ParseAddress(
		strings.TrimSpace(recipient),
	)

	if err != nil {
		return fmt.Errorf(
			"invalid recipient email address",
		)
	}

	if token == "" {
		return fmt.Errorf(
			"verification token is required",
		)
	}

	// Construct the email verification URL.
	verifyURL := s.baseURL +
		"/api/auth/verify-email?token=" +
		url.QueryEscape(token)

	subject := mime.QEncoding.Encode(
		"UTF-8",
		"Verify your PaySplit email address",
	)

	body := fmt.Sprintf(
		"Hello,\r\n\r\n"+
			"Welcome to PaySplit!\r\n\r\n"+
			"Thank you for creating an account with us.\r\n\r\n"+
			"Please verify your email address by opening the link below:\r\n\r\n"+
			"%s\r\n\r\n"+
			"This verification link expires after 24 hours "+
			"and can only be used once.\r\n\r\n"+
			"If you did not create a PaySplit account, "+
			"you can safely ignore this email.\r\n\r\n"+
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

	return s.send(
		ctx,
		to.Address,
		[]byte(message),
	)
}

// send handles the actual SMTP connection and delivery.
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

	conn, err := dialer.DialContext(
		ctx,
		"tcp",
		address,
	)

	if err != nil {
		return fmt.Errorf(
			"Brevo SMTP connection failed: %w",
			err,
		)
	}

	defer conn.Close()

	// Apply a connection deadline.
	deadline := time.Now().Add(20 * time.Second)

	if ctxDeadline, ok := ctx.Deadline(); ok &&
		ctxDeadline.Before(deadline) {
		deadline = ctxDeadline
	}

	if err := conn.SetDeadline(deadline); err != nil {
		return fmt.Errorf(
			"failed to set SMTP deadline: %w",
			err,
		)
	}

	// Close the connection if the request context is cancelled.
	stop := context.AfterFunc(ctx, func() {
		_ = conn.Close()
	})

	defer stop()

	// Establish SMTP client.
	client, err := smtp.NewClient(
		conn,
		s.host,
	)

	if err != nil {
		return fmt.Errorf(
			"failed to create Brevo SMTP client: %w",
			err,
		)
	}

	defer client.Close()

	// Verify STARTTLS support.
	supportsSTARTTLS, _ := client.Extension(
		"STARTTLS",
	)

	if !supportsSTARTTLS {
		return fmt.Errorf(
			"Brevo SMTP server does not support STARTTLS",
		)
	}

	// Upgrade the connection to encrypted TLS.
	err = client.StartTLS(&tls.Config{
		ServerName: s.host,
		MinVersion: tls.VersionTLS12,
	})

	if err != nil {
		return fmt.Errorf(
			"Brevo SMTP TLS negotiation failed: %w",
			err,
		)
	}

	// Authenticate using the Brevo SMTP login and key.
	auth := smtp.PlainAuth(
		"",
		s.login,
		s.key,
		s.host,
	)

	if err := client.Auth(auth); err != nil {
		return fmt.Errorf(
			"Brevo SMTP authentication failed: %w",
			err,
		)
	}

	// Identify the sender.
	if err := client.Mail(s.from.Address); err != nil {
		return fmt.Errorf(
			"Brevo rejected the sender address: %w",
			err,
		)
	}

	// Identify the recipient.
	if err := client.Rcpt(recipient); err != nil {
		return fmt.Errorf(
			"Brevo rejected the recipient address: %w",
			err,
		)
	}

	// Begin transferring the email content.
	writer, err := client.Data()

	if err != nil {
		return fmt.Errorf(
			"failed to start Brevo email transfer: %w",
			err,
		)
	}

	// Write the message.
	if _, err := writer.Write(message); err != nil {
		_ = writer.Close()

		return fmt.Errorf(
			"failed to write Brevo email content: %w",
			err,
		)
	}

	// Closing the writer completes the SMTP DATA operation.
	// A successful response means the server accepted the message.
	if err := writer.Close(); err != nil {
		return fmt.Errorf(
			"Brevo rejected the email content: %w",
			err,
		)
	}

	// QUIT is best-effort after successful message acceptance.
	// A failed QUIT must not turn an accepted email into a failed send.
	_ = client.Quit()

	return nil
}
