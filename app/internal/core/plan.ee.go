// Part of the commercial edition of Vowtro, not under the AGPL: see LICENSING.md.

//go:build ee

package core

import (
	"slices"
	"time"

	"github.com/rivetron/vowtro/internal/licence"
)

const Edition = "commercial"

// licenceGrace leaves time to renew before visitors notice anything.
const licenceGrace = 14 * 24 * time.Hour

// planOf reads a licence key. Without a good one, the free plan applies.
func (c *Core) planOf(key string) (PlanStatus, error) {
	s := c.freePlan()
	if key == "" {
		return s, nil
	}
	l, err := licence.Read(c.cfg.LicenceKey, key)
	if err != nil {
		return s, invalid("%s", err)
	}
	if l.Install != s.Install {
		return s, invalid("this licence key is for another installation; ask us for one with this installation's code")
	}
	i := slices.IndexFunc(Plans[1:], func(p Plan) bool { return p.Key == l.Plan })
	if i < 0 {
		return s, invalid("this version does not know the plan in this key; update Vowtro first")
	}
	s.Company, s.Expires, s.Expired = l.Company, &l.Expires, time.Now().After(l.Expires)
	if time.Now().Before(l.Expires.Add(licenceGrace)) {
		s.Plan = Plans[1+i]
		if l.TeamTools && !s.Plan.Tools {
			s.Plan.Tools, s.AddOns.Tools = true, true
		}
		if l.ExtraSites > 0 && s.Plan.Sites > 0 {
			s.Plan.Sites += l.ExtraSites
			s.AddOns.Sites = l.ExtraSites
		}
	}
	return s, nil
}
