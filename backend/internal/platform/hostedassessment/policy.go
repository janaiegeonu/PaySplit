// Package hostedassessment restricts explicitly hosted read-only registrations.
package hostedassessment

import (
	"github.com/jackc/pgx/v5/pgxpool"
	"regexp"
	"strings"
)

var hostPattern = regexp.MustCompile(`^ep-[a-z0-9-]+(?:\.[a-z0-9-]+)+\.neon\.tech$`)

func Allowed(pool *pgxpool.Pool, env string) bool {
	if pool == nil || env != "hosted_customer" {
		return false
	}
	c := pool.Config().ConnConfig
	return c.Database == "paysplit_assessment" && hostPattern.MatchString(c.Host) && !strings.Contains(c.Host, "-pooler") && c.Port == 5432 && c.TLSConfig != nil && !c.TLSConfig.InsecureSkipVerify && c.TLSConfig.ServerName == c.Host && len(c.Fallbacks) == 0
}
