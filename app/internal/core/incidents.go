package core

import (
	"context"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

type Incident struct {
	ID                  string     `json:"id" db:"id"`
	Title               string     `json:"title" db:"title"`
	Description         string     `json:"description" db:"description"`
	PeopleAffected      string     `json:"people_affected" db:"people_affected"`
	Consequences        string     `json:"consequences" db:"consequences"`
	Measures            string     `json:"measures" db:"measures"`
	DiscoveredAt        time.Time  `json:"discovered_at" db:"discovered_at"`
	CertInInformedAt    *time.Time `json:"cert_in_informed_at" db:"cert_in_informed_at"`
	BoardInformedAt     *time.Time `json:"board_informed_at" db:"board_informed_at"`
	BoardDetailedAt     *time.Time `json:"board_detailed_at" db:"board_detailed_at"`
	AuthorityInformedAt *time.Time `json:"authority_informed_at" db:"authority_informed_at"`
	PeopleInformedAt    *time.Time `json:"people_informed_at" db:"people_informed_at"`
	ResolvedAt          *time.Time `json:"resolved_at" db:"resolved_at"`
	// Risk is how likely the breach is to harm people, which decides who has to be told under GDPR.
	Risk          string     `json:"risk" db:"risk"`
	RiskReason    string     `json:"risk_reason" db:"risk_reason"`
	RiskDecidedAt *time.Time `json:"risk_decided_at" db:"risk_decided_at"`
	LateReason    string     `json:"late_reason" db:"late_reason"`
	// Steps is what the laws that are switched on ask for, in order.
	Steps []IncidentStep `json:"steps" db:"-"`
}

type IncidentStep struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	// When says how soon in words, and Due is the moment if the law names one.
	When string     `json:"when"`
	Due  *time.Time `json:"due"`
	Done *time.Time `json:"done"`
	// Needed is false when the law asks for nothing here. When then says why.
	Needed bool `json:"needed"`
}

const incidentColumns = `id::text, title, description, people_affected, consequences, measures, discovered_at, cert_in_informed_at, board_informed_at,
	board_detailed_at, authority_informed_at, people_informed_at, resolved_at, risk, risk_reason, risk_decided_at, late_reason`

// breachReport is how long both laws give for the full report.
const breachReport = 72 * time.Hour

// laws says which laws this company switched on.
type laws struct{ dpdp, gdpr bool }

func (c *Core) laws(ctx context.Context) (l laws, err error) {
	if l.dpdp, err = c.ModuleOn(ctx, "dpdp"); err != nil {
		return l, err
	}
	l.gdpr, err = c.ModuleOn(ctx, "gdpr")
	return l, err
}

func (i *Incident) plan(l laws) {
	due := i.DiscoveredAt.Add(breachReport)
	i.Steps = []IncidentStep{}
	add := func(on bool, s IncidentStep) {
		// What was done stays visible after a law is switched off.
		if on || s.Done != nil {
			i.Steps = append(i.Steps, s)
		}
	}
	add(l.gdpr, IncidentStep{Key: "risk", Label: "Decide how risky it is for the people affected", When: "first, because it decides who must be told",
		Done: i.RiskDecidedAt, Needed: l.gdpr})
	// Its duty covers attacks and break-ins, and not a letter sent to the wrong person, so it cannot be required here.
	add(l.dpdp, IncidentStep{Key: "cert_in_informed", Label: "Tell CERT-In, if this was a cyber attack or a break-in", When: "within 6 hours", Done: i.CertInInformedAt})
	add(l.dpdp, IncidentStep{Key: "board_informed", Label: "Tell the Data Protection Board of India", When: "without delay", Done: i.BoardInformedAt, Needed: l.dpdp})

	authority := IncidentStep{Key: "authority_informed", Label: "Tell your data protection authority (GDPR)", When: "within 72 hours", Due: &due,
		Done: i.AuthorityInformedAt, Needed: l.gdpr && i.Risk != "unlikely"}
	if !authority.Needed {
		authority.When, authority.Due = "Not needed, because a risk to people is unlikely", nil
	}
	add(l.gdpr, authority)

	people := IncidentStep{Key: "people_informed", Label: "Tell the people affected", When: "without delay", Done: i.PeopleInformedAt,
		Needed: l.dpdp || !l.gdpr || i.Risk == "high"}
	if !people.Needed {
		people.When = "Needed only if the risk is high"
	}
	add(true, people)
	add(l.dpdp, IncidentStep{Key: "board_detailed", Label: "Send the Board a detailed report", When: "within 72 hours", Due: &due, Done: i.BoardDetailedAt, Needed: l.dpdp})
	add(true, IncidentStep{Key: "resolved", Label: "Resolve it", Done: i.ResolvedAt, Needed: true})
}

// waiting lists the steps still to do before the incident can be resolved.
func (i Incident) waiting() []IncidentStep {
	var out []IncidentStep
	for _, s := range i.Steps {
		if s.Needed && s.Done == nil && s.Key != "resolved" {
			out = append(out, s)
		}
	}
	return out
}

func (c *Core) ListIncidents(ctx context.Context) ([]Incident, error) {
	l, err := c.laws(ctx)
	if err != nil {
		return nil, err
	}
	list, err := many[Incident](ctx, c.db, `select `+incidentColumns+` from incidents order by discovered_at desc`)
	for i := range list {
		list[i].plan(l)
	}
	return list, err
}

// changeIncident locks an incident, changes it, and records why.
func (c *Core) changeIncident(ctx context.Context, id string, change func(pgx.Tx, Incident) (Incident, error)) (Incident, error) {
	var out Incident
	l, err := c.laws(ctx)
	if err != nil {
		return out, err
	}
	err = c.tx(ctx, func(c *Core, tx pgx.Tx) error {
		now, err := one[Incident](ctx, tx, `select `+incidentColumns+` from incidents where id = $1 for update`, id)
		if err != nil {
			return known(err, "")
		}
		now.plan(l)
		out, err = change(tx, now)
		return known(err, "")
	})
	out.plan(l)
	return out, err
}

func (c *Core) SaveIncident(ctx context.Context, actor Actor, in Incident) (Incident, error) {
	if err := required("title", in.Title, 200); err != nil {
		return in, err
	}
	for _, text := range []string{in.Description, in.PeopleAffected, in.Consequences, in.Measures} {
		if len(text) > 10_000 {
			return in, invalid("one of the answers is too long")
		}
	}
	if in.ID != "" {
		return c.changeIncident(ctx, in.ID, func(tx pgx.Tx, _ Incident) (Incident, error) {
			out, err := one[Incident](ctx, tx, `update incidents set title = $2, description = $3, people_affected = $4, consequences = $5, measures = $6
				where id = $1 returning `+incidentColumns, in.ID, in.Title, in.Description, in.PeopleAffected, in.Consequences, in.Measures)
			if err != nil {
				return out, err
			}
			return out, c.record(ctx, tx, actor, "", "incident.saved", "Incident saved: "+out.Title, nil)
		})
	}
	if in.DiscoveredAt.IsZero() || in.DiscoveredAt.After(time.Now().Add(time.Minute)) {
		return in, invalid("say when it was discovered")
	}
	l, err := c.laws(ctx)
	if err != nil {
		return in, err
	}
	var out Incident
	err = c.tx(ctx, func(c *Core, tx pgx.Tx) (err error) {
		out, err = one[Incident](ctx, tx, `insert into incidents (title, description, people_affected, consequences, measures, discovered_at)
			values ($1, $2, $3, $4, $5, $6) returning `+incidentColumns, in.Title, in.Description, in.PeopleAffected, in.Consequences, in.Measures, in.DiscoveredAt)
		if err != nil {
			return known(err, "")
		}
		if err := c.record(ctx, tx, actor, "", "incident.saved", "Incident saved: "+out.Title, nil); err != nil {
			return err
		}
		return c.announce(ctx, tx, "incident.opened", "A data incident was reported", "/incidents", map[string]any{"incident_id": out.ID})
	})
	out.plan(l)
	return out, err
}

// DecideRisk records how likely a breach is to harm people, and why. It can change while the incident is open.
func (c *Core) DecideRisk(ctx context.Context, actor Actor, id, risk, reason string) (Incident, error) {
	names := map[string]string{"unlikely": "a risk to people is unlikely", "risk": "there is a risk to people", "high": "there is a high risk to people"}
	if names[risk] == "" {
		return Incident{}, invalid("risk must be unlikely, risk or high")
	}
	if err := required("the reason", reason, 2000); err != nil {
		return Incident{}, err
	}
	return c.changeIncident(ctx, id, func(tx pgx.Tx, now Incident) (Incident, error) {
		if now.ResolvedAt != nil {
			return now, conflict("this incident is already resolved")
		}
		out, err := one[Incident](ctx, tx, `update incidents set risk = $2, risk_reason = $3, risk_decided_at = now() where id = $1 returning `+incidentColumns, id, risk, reason)
		if err != nil {
			return out, err
		}
		return out, c.record(ctx, tx, actor, "", "incident.risk", "Decided that "+names[risk]+": "+out.Title, map[string]any{"risk": risk, "reason": reason})
	})
}

// incidentSteps are the steps a person marks as done, and how the evidence words them.
var incidentSteps = map[string]string{
	"cert_in_informed": "CERT-In informed",
	"board_informed":   "Data Protection Board informed", "board_detailed": "Detailed report sent to the Board",
	"authority_informed": "Data protection authority informed", "people_informed": "Affected people informed", "resolved": "Incident resolved",
}

// MarkIncident records that a person completed a step. Vowtro never sends a breach report itself.
func (c *Core) MarkIncident(ctx context.Context, actor Actor, id, step, note string) (Incident, error) {
	label, ok := incidentSteps[step]
	if !ok {
		return Incident{}, invalid("unknown step")
	}
	note = strings.TrimSpace(note)
	if len(note) > 2000 {
		return Incident{}, invalid("the note is too long")
	}
	return c.changeIncident(ctx, id, func(tx pgx.Tx, now Incident) (Incident, error) {
		late := step == "authority_informed" && time.Since(now.DiscoveredAt) > breachReport
		if late && note == "" {
			return now, invalid("more than 72 hours have passed, so say why it is late; the authority has to be told that too")
		}
		if left := now.waiting(); step == "resolved" && len(left) > 0 {
			return now, conflict("finish the other steps first, starting with: %s", left[0].Label)
		}
		out, err := one[Incident](ctx, tx, `update incidents set `+step+`_at = now(), late_reason = case when $2 then $3 else late_reason end
			where id = $1 and `+step+`_at is null returning `+incidentColumns, id, late, note)
		if err != nil {
			return out, err
		}
		data := map[string]any{}
		if note != "" {
			data["note"] = note
		}
		return out, c.record(ctx, tx, actor, "", "incident.step", label+": "+out.Title, data)
	})
}

// alertIncidents warns once, a day before a step with a fixed deadline is due.
func (c *Core) alertIncidents(ctx context.Context) error {
	l, err := c.laws(ctx)
	if err != nil {
		return err
	}
	return c.tx(ctx, func(c *Core, tx pgx.Tx) error {
		list, err := many[Incident](ctx, tx, `select `+incidentColumns+` from incidents where resolved_at is null and not due_alerted for update`)
		if err != nil {
			return err
		}
		for _, i := range list {
			i.plan(l)
			for _, s := range i.waiting() {
				if s.Due == nil || time.Until(*s.Due) > 24*time.Hour {
					continue
				}
				if _, err := tx.Exec(ctx, `update incidents set due_alerted = true where id = $1`, i.ID); err != nil {
					return err
				}
				if err := c.announce(ctx, tx, "incident.due_soon", "A data incident has a report due within a day", "/incidents", map[string]any{"incident_id": i.ID, "step": s.Key}); err != nil {
					return err
				}
				break
			}
		}
		return nil
	})
}
