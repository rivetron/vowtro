package core

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// Plan is what a company has paid for. No plan limits the data map, requests or evidence: a deletion that
// misses a system because of a price would break the promise Vowtro makes.
type Plan struct {
	Key  string `json:"key"`
	Name string `json:"name"`
	// ConsentMark puts "Protected by Vowtro" where people are asked: on the cookie banner and the consent pages.
	// Only the largest plan is without it.
	ConsentMark bool `json:"consent_mark"`
	// Mark puts it on the request form and the privacy notice.
	Mark bool `json:"mark"`
	// Sites is how many websites may show the cookie banner. Zero means no limit.
	Sites int `json:"sites"`
	// Panel says whether Vowtro may be shown inside the company's own platform.
	Panel bool `json:"panel"`
	// Tools says whether Vowtro may post to Slack, Teams and the others in TeamTools.
	Tools bool `json:"tools"`
}

var Plans = []Plan{
	{Key: "free", Name: "Free", ConsentMark: true, Mark: true, Sites: 1},
	{Key: "starter", Name: "Starter", ConsentMark: true, Sites: 3},
	{Key: "growth", Name: "Growth", ConsentMark: true, Panel: true, Tools: true},
	{Key: "enterprise", Name: "Enterprise", Panel: true, Tools: true},
}

type PlanStatus struct {
	Plan Plan `json:"plan"`
	// Company and Expires come from the licence key, if there is one.
	Company string     `json:"company"`
	Expires *time.Time `json:"expires"`
	Expired bool       `json:"expired"`
	Plans   []Plan     `json:"plans"`
	AddOns  AddOns     `json:"add_ons"`
	// Install is the code that a licence key for this installation has to carry.
	Install string `json:"install"`
	// Edition says which of the two builds this is: community or commercial.
	Edition string `json:"edition"`
}

// AddOns are what a company bought on top of its plan. They are already counted in Plan.
type AddOns struct {
	Tools bool `json:"tools"`
	Sites int  `json:"sites"`
}

// freePlan is what applies without a licence key.
func (c *Core) freePlan() PlanStatus {
	return PlanStatus{Plan: Plans[0], Plans: Plans, Install: c.keys.Install(), Edition: Edition}
}

// GetPlan checks the stored key every time, so one that was put into the database by hand gives nothing.
func (c *Core) GetPlan(ctx context.Context) (PlanStatus, error) {
	key, err := getSetting(ctx, c, "licence", "")
	if err != nil {
		return PlanStatus{}, err
	}
	s, _ := c.planOf(key)
	return s, nil
}

// SetLicence stores a licence key. An empty one goes back to the free plan.
func (c *Core) SetLicence(ctx context.Context, actor Actor, key string) (PlanStatus, error) {
	s, err := c.planOf(key)
	if err != nil {
		return s, err
	}
	if s.Expired {
		return s, invalid("this licence key ended on %s", s.Expires.Format("2 January 2006"))
	}
	return s, c.tx(ctx, func(c *Core, tx pgx.Tx) error {
		if err := putSetting(ctx, tx, "licence", key); err != nil {
			return err
		}
		return c.record(ctx, tx, actor, "", "plan.changed", "Plan changed to "+s.Plan.Name, nil)
	})
}
