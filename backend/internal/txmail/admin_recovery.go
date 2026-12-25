package txmail

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"mime/multipart"
	"net/textproto"
	"strings"
	"time"
)

func AdminRecoveryMessage(from, to, token string, changed bool) ([]byte, error) {
	if _, e := Mailbox(from); e != nil {
		return nil, e
	}
	if _, e := Mailbox(to); e != nil {
		return nil, e
	}
	d := struct{ Title, Body, Link, Note string }{Title: "Reset your admin password", Body: "A password reset was requested for your PaySplit administrator account. Use the secure link below to choose a new password. Your existing sessions will be signed out after the reset.", Note: "If you did not request this reset, ignore this email. Do not forward the link."}
	if changed {
		if token != "" {
			return nil, errors.New("unexpected token")
		}
		d.Title = "Your admin password changed"
		d.Body = "Your PaySplit administrator password was successfully changed. Existing sessions have been revoked. Sign in again with your new password."
		d.Note = "If you did not make this change, use the trusted PaySplit sign-in page to recover access and contact your assessment administrator."
	} else {
		b, e := base64.RawURLEncoding.Strict().DecodeString(strings.TrimPrefix(token, "psadm_"))
		if e != nil || len(b) != 32 || "psadm_"+base64.RawURLEncoding.EncodeToString(b) != token {
			return nil, errors.New("invalid token")
		}
		d.Link = "http://localhost:8080/admin/#reset=" + token
	}
	var html, b, relatedBody bytes.Buffer
	if e := recoveryTemplate.Execute(&html, d); e != nil {
		return nil, e
	}
	alt := multipart.NewWriter(&b)
	fmt.Fprintf(&b, "From: PaySplit <%s>\r\nTo: %s\r\nSubject: [Sandbox] PaySplit - %s\r\nDate: %s\r\nMIME-Version: 1.0\r\nContent-Type: multipart/alternative; boundary=%q\r\n\r\n", from, to, d.Title, time.Now().Format(time.RFC1123Z), alt.Boundary())
	plain := d.Title + "\r\n\r\n" + d.Body + "\r\n" + d.Link + "\r\n" + d.Note + "\r\nLocal assessment sandbox.\r\n"
	if d.Link != "" {
		plain += "Link expires in 15 minutes; single use. Open on your development computer.\r\n"
	}
	if e := qpPart(alt, "text/plain; charset=UTF-8", []byte(plain)); e != nil {
		return nil, e
	}
	related := multipart.NewWriter(&relatedBody)
	if e := qpPart(related, "text/html; charset=UTF-8", html.Bytes()); e != nil {
		return nil, e
	}
	h := make(textproto.MIMEHeader)
	h.Set("Content-Type", "image/png")
	h.Set("Content-ID", "<paysplit-brand-mark>")
	h.Set("Content-Transfer-Encoding", "base64")
	h.Set("Content-Disposition", "inline; filename=paysplit-mark.png")
	p, e := related.CreatePart(h)
	if e != nil {
		return nil, e
	}
	encoded := base64.StdEncoding.EncodeToString(brandPNG)
	for len(encoded) > 76 {
		if _, e = fmt.Fprint(p, encoded[:76]+"\r\n"); e != nil {
			return nil, e
		}
		encoded = encoded[76:]
	}
	if _, e = fmt.Fprint(p, encoded+"\r\n"); e != nil {
		return nil, e
	}
	if e = related.Close(); e != nil {
		return nil, e
	}
	h = make(textproto.MIMEHeader)
	h.Set("Content-Type", fmt.Sprintf("multipart/related; type=%q; boundary=%q", "text/html", related.Boundary()))
	p, e = alt.CreatePart(h)
	if e != nil {
		return nil, e
	}
	if _, e = p.Write(relatedBody.Bytes()); e != nil {
		return nil, e
	}
	if e = alt.Close(); e != nil {
		return nil, e
	}
	return b.Bytes(), nil
}
