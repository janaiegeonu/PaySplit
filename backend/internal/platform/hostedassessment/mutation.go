package hostedassessment

import (
	"mime"
	"net/http"
	"net/url"
	"strings"
)

// ValidOrigin accepts an exact HTTPS origin, not a wildcard or an URL path.
func ValidOrigin(origin string) bool {
	u, err := url.Parse(origin)
	return err == nil && u.Scheme == "https" && u.Hostname() != "" && strings.Contains(u.Hostname(), ".") && u.User == nil && u.Port() == "" && u.Path == "" && u.RawQuery == "" && !u.ForceQuery && u.Fragment == "" && u.Opaque == "" && u.String() == origin && strings.ToLower(u.Host) == u.Host
}

// SameOriginJSON is called only for customer mutations, in addition to the
// gateway and authenticated session checks. Origin is configured server-side.
func SameOriginJSON(r *http.Request, origin string) bool {
	if !ValidOrigin(origin) || r.Header.Get("Sec-Fetch-Site") == "cross-site" {
		return false
	}
	values := r.Header.Values("Origin")
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	return len(values) == 1 && values[0] == origin && err == nil && media == "application/json"
}
