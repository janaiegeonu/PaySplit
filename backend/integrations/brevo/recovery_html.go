package brevo

import "html"

// Only server-generated HTTPS URLs enter this email. No external image, tracking
// pixel, user data, or token in the subject. The reset fragment is unchanged.
func recoveryHTML(link, base string, changed bool) string {
	title := "Reset your password"
	preheader := "Your secure, single-use PaySplit password reset link."
	introduction := "We received a request to reset your PaySplit password. Use the secure button below to choose a new password and regain access to your account."
	action := `<table role="presentation" cellspacing="0" cellpadding="0" width="100%"><tr><td align="center" bgcolor="#087c78" style="border-radius:12px;"><a href="` + html.EscapeString(link) + `" style="display:block;padding:17px 22px;color:#ffffff;font-size:16px;font-weight:bold;text-decoration:none;">Reset my password &rarr;</a></td></tr></table>
    <p style="font-size:13px;line-height:1.6;color:#4c6869;margin:18px 0 0;">Button not working? Copy and paste this address into your browser:</p><p style="font-size:12px;line-height:1.7;word-break:break-all;color:#087c78;margin:6px 0 24px;">` + html.EscapeString(link) + `</p>`
	boxTitle := "15-minute security window"
	boxText := "This link expires in 15 minutes and can only be used once. Never share the link or your password."
	warning := "Did not request a reset? You can ignore this email. Your password stays unchanged unless you complete the reset."
	if changed {
		title = "Your password has been reset"
		preheader = "Your PaySplit account password was changed."
		introduction = "Your PaySplit password has been successfully reset. Previous sessions have been signed out to protect your account."
		action = `<table role="presentation" cellspacing="0" cellpadding="0" width="100%"><tr><td align="center" bgcolor="#087c78" style="border-radius:12px;"><a href="` + html.EscapeString(base+"/auth.html?mode=login") + `" style="display:block;padding:17px 22px;color:#ffffff;font-size:16px;font-weight:bold;text-decoration:none;">Sign in to PaySplit &rarr;</a></td></tr></table>`
		boxTitle = "Account security update"
		boxText = "Your previous password is no longer valid. Sign in using your new password."
		warning = "If you did not make this change, contact the PaySplit assessment operator promptly and secure your email account."
	}
	return `<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>` + title + ` | PaySplit</title></head><body style="margin:0;padding:0;background:#f1f4ef;font-family:Arial,Helvetica,sans-serif;color:#173c40;"><div style="display:none;max-height:0;overflow:hidden;opacity:0;">` + preheader + `</div>
    <table role="presentation" width="100%" cellspacing="0" cellpadding="0" bgcolor="#f1f4ef"><tr><td align="center" style="padding:28px 12px;"><table role="presentation" width="100%" cellspacing="0" cellpadding="0" style="max-width:600px;background:#ffffff;border:1px solid #dce7e1;border-radius:18px;overflow:hidden;">
    <tr><td bgcolor="#103e42" style="padding:30px 32px;color:#ffffff;"><p style="font-size:25px;font-weight:bold;letter-spacing:-1px;margin:0 0 24px;">Pay<span style="color:#a8e4d5;">Split</span></p><p style="font-size:11px;letter-spacing:2px;font-weight:bold;color:#e9d3a6;margin:0 0 12px;">ACCOUNT SECURITY</p><h1 style="font-size:30px;line-height:1.2;margin:0 0 8px;font-weight:bold;">` + title + `</h1><p style="font-size:14px;line-height:1.5;color:#d4e8e4;margin:0;">A safer account. A confident payday.</p></td></tr>
    <tr><td style="padding:30px 32px;"><p style="font-size:16px;line-height:1.7;margin:0 0 24px;">` + introduction + `</p>` + action + `
    <table role="presentation" width="100%" cellspacing="0" cellpadding="0" style="margin:24px 0;background:#f6ecd8;border:1px solid #e8d6b1;border-radius:10px;"><tr><td style="padding:18px 20px;"><p style="font-size:14px;font-weight:bold;color:#624b26;margin:0 0 7px;">` + boxTitle + `</p><p style="font-size:13px;line-height:1.6;color:#624b26;margin:0;">` + boxText + `</p></td></tr></table><p style="font-size:14px;line-height:1.7;color:#4c6869;margin:0;">` + warning + `</p><p style="font-size:14px;line-height:1.6;margin:24px 0 0;">Stay secure,<br><strong>The PaySplit team</strong></p></td></tr>
    <tr><td bgcolor="#e6f0eb" style="padding:20px 32px;"><p style="font-size:12px;font-weight:bold;letter-spacing:.5px;color:#173c40;margin:0 0 6px;">PaySplit &middot; Your salary, your plan.</p><p style="font-size:12px;line-height:1.6;color:#4c6869;margin:0;">Assessment sandbox &middot; This is an automatic account security message. No real money moves.</p></td></tr></table></td></tr></table></body></html>`
}
