package kyc

import (
	"net/url"
	"strings"
)

// The hosted customer origin is an operator setting, never a request parameter.
func hostedReturnURL(origin string) (string, error) {
	u, err := url.Parse(origin)
	if err != nil || u == nil || u.Scheme != "https" || u.Hostname() == "" || !strings.Contains(u.Hostname(), ".") || u.User != nil || u.Port() != "" || u.Path != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Opaque != "" || u.Host != strings.ToLower(u.Host) {
		return "", ErrVerificationUnavailable
	}
	return origin + "/onboarding.html?kyc_return=1", nil
}
