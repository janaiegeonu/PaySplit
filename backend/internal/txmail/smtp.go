package txmail

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/smtp"
	"time"
)

type SMTP struct{ Host, Port, Login, Password, From string }

func (s SMTP) Valid() bool {
	_, e := Mailbox(s.From)
	return e == nil && s.Host == "smtp-relay.brevo.com" && (s.Port == "465" || s.Port == "587") && s.Login != "" && s.Password != ""
}

// Every error is treated conservatively as uncertain after a durable claim.
// Never log raw SMTP errors: remote messages can contain addresses or credentials.
func (s SMTP) Send(ctx context.Context, to string, msg []byte) error {
	if !s.Valid() {
		return errors.New("SMTP configuration invalid")
	}
	if _, e := Mailbox(to); e != nil {
		return e
	}
	d := net.Dialer{Timeout: 10 * time.Second}
	cfg := &tls.Config{ServerName: s.Host, MinVersion: tls.VersionTLS12}
	addr := net.JoinHostPort(s.Host, s.Port)
	var conn net.Conn
	var e error
	if s.Port == "465" {
		conn, e = (&tls.Dialer{NetDialer: &d, Config: cfg}).DialContext(ctx, "tcp", addr)
	} else {
		conn, e = d.DialContext(ctx, "tcp", addr)
	}
	if e != nil {
		return e
	}
	defer conn.Close()
	deadline := time.Now().Add(25 * time.Second)
	if v, ok := ctx.Deadline(); ok && v.Before(deadline) {
		deadline = v
	}
	if e = conn.SetDeadline(deadline); e != nil {
		return e
	}
	c, e := smtp.NewClient(conn, s.Host)
	if e != nil {
		return e
	}
	defer c.Close()
	if s.Port == "587" {
		if ok, _ := c.Extension("STARTTLS"); !ok {
			return errors.New("TLS required")
		}
		if e = c.StartTLS(cfg); e != nil {
			return e
		}
	}
	if _, ok := c.TLSConnectionState(); !ok {
		return errors.New("TLS required")
	}
	if e = c.Auth(smtp.PlainAuth("", s.Login, s.Password, s.Host)); e != nil {
		return e
	}
	if e = c.Mail(s.From); e != nil {
		return e
	}
	if e = c.Rcpt(to); e != nil {
		return e
	}
	w, e := c.Data()
	if e != nil {
		return e
	}
	if _, e = w.Write(msg); e != nil {
		return e
	}
	if e = w.Close(); e != nil {
		return e
	}
	_ = c.Quit()
	return nil
}
