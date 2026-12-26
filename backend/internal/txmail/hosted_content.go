package txmail

import (
	"bytes"
	"strings"
)

// Keep the original designed email, but remove the SMTP-only inline image.
// Brevo's direct HTML API does not carry our MIME content ID attachment.
func HostedContent(e Event) (subject, html string, err error) {
	c, err := ContentFor(e)
	if err != nil {
		return "", "", err
	}
	d, err := layout(e)
	if err != nil {
		return "", "", err
	}
	if e.Kind == "salary_received" {
		d.AmountLabel = "Gross salary received"
		d.Intro = "A confirmed sandbox salary receipt was recorded. The gross receipt is shown below; the available balance reflects provider fees and any allocations."
	}
	var b bytes.Buffer
	err = design.Execute(&b, d)
	if err != nil {
		return "", "", err
	}
	html = strings.ReplaceAll(b.String(), `<td width="42" valign="middle"><img src="cid:paysplit-brand-mark" width="36" height="36" alt="" style="display:block;border:0;"></td>`, "")
	return "[Sandbox] PaySplit - " + c.Title, html, nil
}
