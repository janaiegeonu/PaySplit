package txmail

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"html/template"
	"mime/multipart"
	"net/textproto"
	"time"
)

const recoveryPage = "http://localhost:5173/recover.html"

var recoveryTemplate = template.Must(template.New("recovery").Parse(`<!doctype html><html lang="en"><body style="margin:0;background:#edf3ef;font-family:Arial,sans-serif;color:#183b35"><table role="presentation" width="100%" cellspacing="0" cellpadding="0" style="background:#edf3ef"><tr><td align="center"><table role="presentation" width="600" cellspacing="0" cellpadding="0" style="width:100%;max-width:600px;background:#fff"><tr><td style="background:#073e36;padding:28px 30px;color:#fff"><table role="presentation"><tr><td><img src="cid:paysplit-brand-mark" width="36" height="36" alt="" style="display:block;background:#fff;border-radius:8px"></td><td style="padding-left:10px;font-size:24px;font-weight:bold">Pay<span style="color:#8be5ca">Split</span></td></tr></table><p style="font-size:12px;letter-spacing:2px;color:#a3ddcf;margin:28px 0 8px">ACCOUNT SECURITY</p><h1 style="font-size:30px;line-height:1.2;margin:0">{{.Title}}</h1></td></tr><tr><td style="padding:32px 30px;font-size:16px;line-height:1.7"><p style="margin-top:0">{{.Body}}</p>{{if .Link}}<p style="margin:28px 0"><a href="{{.Link}}" style="display:inline-block;background:#087c68;color:white;padding:15px 24px;text-decoration:none;font-weight:bold;border-radius:6px">Reset your password &rarr;</a></p><p style="font-size:13px">This single-use link expires in 15 minutes. Open it on the computer running your local PaySplit app. If the button does not work, copy the link below:</p><p style="font-size:12px;word-break:break-all;overflow-wrap:anywhere">{{.Link}}</p>{{end}}<div style="padding:20px;background:#f4eddf;border-top:2px solid #d5bd91"><strong>Keep your account secure</strong><p style="margin:8px 0 0">{{.Note}}</p></div><p style="font-size:13px;color:#536760;margin-bottom:0">PaySplit never asks you to share your password or recovery link.</p></td></tr><tr><td style="padding:20px 30px;background:#e5f0eb;font-size:12px;color:#34534b">PaySplit &middot; Essential security notice<br>Local assessment sandbox &middot; No real funds moved.</td></tr></table></td></tr></table></body></html>`))

func RecoveryMessage(from, to, token string, changed bool) ([]byte, error) {
	if _, e := Mailbox(from); e != nil {
		return nil, e
	}
	if _, e := Mailbox(to); e != nil {
		return nil, e
	}
	d := struct{ Title, Body, Link, Note string }{Title: "Reset your password", Body: "A password reset was requested for your PaySplit account. Use the secure link below to choose a new password. Your existing sessions will be signed out after the reset.", Note: "If you did not request this reset, ignore this email. Do not forward the link."}
	if changed {
		if token != "" {
			return nil, errors.New("unexpected token")
		}
		d.Title = "Your password was reset"
		d.Body = "Your PaySplit password was successfully reset. Existing sessions have been revoked. Sign in again with your new password."
		d.Note = "If you did not make this change, use the trusted PaySplit sign-in page to recover access and contact your assessment administrator."
	} else {
		b, e := base64.RawURLEncoding.Strict().DecodeString(token)
		if e != nil || len(b) != 32 || base64.RawURLEncoding.EncodeToString(b) != token {
			return nil, errors.New("invalid token")
		}
		d.Link = recoveryPage + "#token=" + token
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
