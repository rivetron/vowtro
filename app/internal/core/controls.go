package core

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/rivetron/vowtro/internal/connector"
	"github.com/rivetron/vowtro/internal/store"
)

// Control is something a company has in place before a SOC 2 audit. The wording is ours. Criteria are the
// numbers of the AICPA's Trust Services Criteria (2017) that it supports.
// CriteriaSet names the edition that the controls point to. The AICPA has proposed a new one that gives some of the
// same numbers another meaning, so a number alone is not enough in a file that someone keeps.
const CriteriaSet = "2017 Trust Services Criteria, points of focus 2022"

type Control struct {
	// Key never changes and is never reused, because old evidence names it.
	Key   string `json:"key"`
	Group string `json:"group"`
	Name  string `json:"name"`
	// Proof is what an auditor is likely to ask for.
	Proof    string   `json:"proof"`
	Criteria []string `json:"criteria"`
	// Every is how many months a review lasts. Zero means Vowtro checks it by itself.
	Every int `json:"every"`
	check func(context.Context, *Core) (state, detail string, err error)
}

// Categories of the criteria. Security is part of every SOC 2 report, and a company adds the others it needs.
var Categories = []string{"security", "availability", "confidentiality", "privacy"}

func categoryOf(criterion string) string {
	switch {
	case strings.HasPrefix(criterion, "CC"):
		return "security"
	case strings.HasPrefix(criterion, "A"):
		return "availability"
	case strings.HasPrefix(criterion, "C"):
		return "confidentiality"
	}
	return "privacy"
}

var Controls = []Control{
	{Key: "VC-01", Group: "People", Name: "Everyone has agreed to a code of conduct", Proof: "The code, and who accepted it when", Criteria: []string{"CC1.1"}, Every: 12},
	{Key: "VC-02", Group: "People", Name: "The owners or the board look at security at least once a year", Proof: "Minutes or notes of the meeting", Criteria: []string{"CC1.2"}, Every: 12},
	{Key: "VC-03", Group: "People", Name: "It is written down who is responsible for what", Proof: "An organisation chart and the security duties of each role", Criteria: []string{"CC1.3", "CC1.5"}, Every: 12},
	{Key: "VC-04", Group: "People", Name: "New people are checked before they start", Proof: "Interview notes, references or background checks for recent hires", Criteria: []string{"CC1.4"}, Every: 6},
	{Key: "VC-05", Group: "People", Name: "Everyone does security training each year", Proof: "The material, and who finished it when", Criteria: []string{"CC1.4", "CC2.2"}, Every: 12},

	{Key: "VC-06", Group: "Rules and risks", Name: "Security policies are written, shared and read again each year", Proof: "The policies, with their last review", Criteria: []string{"CC2.2", "CC5.2", "CC5.3"}, Every: 12},
	{Key: "VC-07", Group: "Rules and risks", Name: "Customers know what you promise and how to report a problem", Proof: "Your terms, a security page and a contact address", Criteria: []string{"CC2.3"}, Every: 12},
	{Key: "VC-08", Group: "Rules and risks", Name: "Risks are assessed each year, fraud and planned changes included", Proof: "A risk list with owners and what you decided", Criteria: []string{"CC3.1", "CC3.2", "CC3.3", "CC3.4", "CC5.1"}, Every: 12},
	{Key: "VC-09", Group: "Rules and risks", Name: "Problems found in your controls are tracked until they are fixed", Proof: "Tickets with an owner and a date", Criteria: []string{"CC4.1", "CC4.2"}, Every: 3},
	{Key: "VC-10", Group: "Rules and risks", Name: "You are prepared for something that stops the business", Proof: "A continuity plan, and any insurance", Criteria: []string{"CC9.1"}, Every: 12},

	{Key: "VC-11", Group: "Access", Name: "Access is approved before it is given, and ends when someone leaves", Proof: "Tickets for recent joiners and leavers", Criteria: []string{"CC6.1", "CC6.2", "CC6.3"}, Every: 3},
	{Key: "VC-12", Group: "Access", Name: "Someone reviews who has access every three months", Proof: "The list that was reviewed, and what was removed", Criteria: []string{"CC6.2", "CC6.3"}, Every: 3},
	{Key: "VC-13", Group: "Access", Name: "Cloud, code and email accounts need two-step sign-in", Proof: "The setting in each service", Criteria: []string{"CC6.1"}, Every: 6},
	{Key: "VC-14", Group: "Access", Name: "Offices and servers are physically protected", Proof: "Door access, or your hosting company's own SOC 2 report", Criteria: []string{"CC6.4"}, Every: 12},
	{Key: "VC-15", Group: "Access", Name: "Old devices and disks are wiped before they leave", Proof: "A list of retired devices and how each was wiped", Criteria: []string{"CC6.5", "C1.2"}, Every: 12},

	{Key: "VC-16", Group: "Systems", Name: "Databases and admin pages cannot be reached from the open internet", Proof: "Firewall or security group rules", Criteria: []string{"CC6.6"}, Every: 6},
	{Key: "VC-17", Group: "Systems", Name: "Data is encrypted when stored and when sent", Proof: "Database, backup and web server settings", Criteria: []string{"CC6.1", "CC6.7", "C1.1"}, Every: 12},
	{Key: "VC-18", Group: "Systems", Name: "Work devices are managed and protected from harmful software", Proof: "A device list with disk encryption, updates and protection", Criteria: []string{"CC6.8"}, Every: 6},
	{Key: "VC-19", Group: "Systems", Name: "Known weaknesses are looked for and fixed in time", Proof: "Scan results, and how fast serious ones were fixed", Criteria: []string{"CC7.1"}, Every: 3},
	{Key: "VC-20", Group: "Systems", Name: "Someone is alerted when systems behave strangely", Proof: "Alert rules, and a recent alert someone handled", Criteria: []string{"CC7.2"}, Every: 3},
	{Key: "VC-21", Group: "Systems", Name: "The incident plan is written and practised each year", Proof: "The plan, and notes of the last practice", Criteria: []string{"CC7.3", "CC7.4", "CC7.5"}, Every: 12},
	{Key: "VC-22", Group: "Systems", Name: "Changes are reviewed and tested before release", Proof: "Branch protection, and a few recent changes with their review", Criteria: []string{"CC8.1"}, Every: 3},
	{Key: "VC-23", Group: "Systems", Name: "An outside tester attacks your product each year", Proof: "The report, and what was fixed", Criteria: []string{"CC4.1", "CC7.1"}, Every: 12},
	{Key: "VC-24", Group: "Systems", Name: "Important vendors are checked for security each year", Proof: "Their SOC 2 or ISO 27001 report, and your notes on it", Criteria: []string{"CC9.2"}, Every: 12},

	{Key: "VC-25", Group: "Staying available", Name: "Capacity is watched and planned", Proof: "Usage charts, and what happens near the limit", Criteria: []string{"A1.1"}, Every: 3},
	{Key: "VC-26", Group: "Staying available", Name: "Backups run by themselves and are kept somewhere else", Proof: "The backup schedule, and the last successful one", Criteria: []string{"A1.2"}, Every: 3},
	{Key: "VC-27", Group: "Staying available", Name: "Restoring a backup was tried and worked", Proof: "The date, how long it took and what was checked", Criteria: []string{"A1.3", "CC7.5"}, Every: 6},

	{Key: "VC-28", Group: "Confidential and personal data", Name: "You know which information is confidential, and who may see it", Proof: "Your classification rules", Criteria: []string{"C1.1"}, Every: 12},
	{Key: "VC-29", Group: "Confidential and personal data", Name: "Sensitive personal data is only collected after a clear yes", Proof: "The form that asks, or a note that you collect none", Criteria: []string{"P3.2"}, Every: 12},
	{Key: "VC-30", Group: "Confidential and personal data", Name: "You can say who personal data was given to, and why", Proof: "A list of disclosures, such as requests from authorities", Criteria: []string{"P6.1", "P6.2", "P6.7"}, Every: 6},
	{Key: "VC-31", Group: "Confidential and personal data", Name: "Personal data is kept correct", Proof: "How people update their details", Criteria: []string{"P7.1"}, Every: 12},

	{Key: "VC-32", Group: "Checked by Vowtro", Name: "Everyone who can approve in Vowtro uses two-step sign-in", Proof: "The team list, and this daily check", Criteria: []string{"CC6.1"}, check: checkTwoStep},
	{Key: "VC-33", Group: "Checked by Vowtro", Name: "Vowtro's API keys are all in use", Proof: "The key list, and this daily check", Criteria: []string{"CC6.3"}, check: checkKeys},
	{Key: "VC-34", Group: "Checked by Vowtro", Name: "Vowtro is only reached over an encrypted connection", Proof: "The address of this installation", Criteria: []string{"CC6.7"}, check: checkHTTPS},
	{Key: "VC-35", Group: "Checked by Vowtro", Name: "Nobody changed the evidence", Proof: "The evidence export, and this daily check of its chain", Criteria: []string{"CC4.1", "CC7.2"}, check: checkEvidence},
	{Key: "VC-36", Group: "Checked by Vowtro", Name: "The data map is complete", Proof: "The data map, and this daily check", Criteria: []string{"CC2.1", "P3.1", "P4.1"}, check: checkMap},
	{Key: "VC-37", Group: "Checked by Vowtro", Name: "Connected systems can be reached", Proof: "This daily check", Criteria: []string{"CC7.2"}, check: checkReachable},
	{Key: "VC-38", Group: "Checked by Vowtro", Name: "Every vendor has a signed contract that has not run out", Proof: "The vendor list and the contracts", Criteria: []string{"CC9.2", "P6.4", "P6.5"}, check: checkVendors},
	{Key: "VC-39", Group: "Checked by Vowtro", Name: "Data incidents are reported on time", Proof: "The incident list, with the time of each step", Criteria: []string{"CC7.3", "CC7.4", "P6.3", "P6.6"}, check: checkIncidents},
	{Key: "VC-40", Group: "Checked by Vowtro", Name: "The published privacy notice matches the data map", Proof: "Each published version", Criteria: []string{"CC2.3", "P1.1"}, check: checkNotice},
	{Key: "VC-41", Group: "Checked by Vowtro", Name: "Every system says how long it keeps data", Proof: "The data map", Criteria: []string{"P4.2", "C1.1"}, check: checkRetention},
	{Key: "VC-42", Group: "Checked by Vowtro", Name: "A deletion reaches every field, and none is stuck", Proof: "Request reports with their rechecks", Criteria: []string{"P4.3", "C1.2"}, check: checkDeletion},
	{Key: "VC-43", Group: "Checked by Vowtro", Name: "Withdrawn consent takes effect in every system", Proof: "Request reports with their rechecks", Criteria: []string{"P2.1"}, check: checkConsent},
	{Key: "VC-44", Group: "Checked by Vowtro", Name: "Requests and complaints are answered in time", Proof: "The request list, with due and closing dates", Criteria: []string{"P5.1", "P5.2", "P8.1"}, check: checkRequests},
}

// stuckAfter leaves a team a few days to deal with a failed step before a control counts as not working.
const stuckAfter = "3 days"

const (
	checkPass = "pass"
	checkFail = "fail"
	checkOff  = "off"
)

// verdict passes when nothing is wrong. The detail is stored for good, so it never names a person.
func verdict(good string, wrong []string) (string, string, error) {
	if len(wrong) == 0 {
		return checkPass, good, nil
	}
	detail := strings.Join(wrong[:min(len(wrong), 5)], "; ")
	if more := len(wrong) - 5; more > 0 {
		detail += fmt.Sprintf("; and %d more", more)
	}
	return checkFail, detail, nil
}

// names runs a query that returns one text column.
func names(ctx context.Context, db store.DB, sql string, args ...any) ([]string, error) {
	rows, err := db.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

func checkTwoStep(ctx context.Context, c *Core) (string, string, error) {
	sso, err := c.ssoSettings(ctx)
	if err != nil {
		return "", "", err
	}
	// People whose provider asks for the second step have it there.
	var missing int
	if err := c.db.QueryRow(ctx, `select count(*) from users where role in ('admin', 'approver') and not disabled and not two_step
		and not (sso_subject is not null and $1)`, sso.SecondStep).Scan(&missing); err != nil {
		return "", "", err
	}
	if missing > 0 {
		return checkFail, plural(missing, "account") + " without it", nil
	}
	return checkPass, "All of them do", nil
}

func checkKeys(ctx context.Context, c *Core) (string, string, error) {
	old, err := names(ctx, c.db, `select name || ' was not used for 90 days' from api_keys
		where revoked_at is null and coalesce(last_used_at, created_at) < now() - interval '90 days' order by name`)
	if err != nil {
		return "", "", err
	}
	return verdict("No key was unused for 90 days", old)
}

func checkHTTPS(_ context.Context, c *Core) (string, string, error) {
	if !c.cfg.SecureCookies {
		return checkFail, "VOWTRO_BASE_URL does not start with https", nil
	}
	return checkPass, "The address starts with https", nil
}

func checkEvidence(ctx context.Context, c *Core) (string, string, error) {
	v, err := c.VerifyEvidence(ctx)
	if err != nil {
		return "", "", err
	}
	if !v.OK {
		return checkFail, fmt.Sprintf("The chain breaks at entry %d", v.BrokenAt), nil
	}
	return checkPass, plural(int(v.Entries), "entry") + " checked", nil
}

func checkMap(ctx context.Context, c *Core) (string, string, error) {
	wrong, err := names(ctx, c.db, `select name || ' has no reason for holding data' from systems s
			where archived_at is null and not exists (select from system_purposes where system_id = s.id)
		union all select 'The database ' || field || ' was found and is not on the map' from map_suggestions
			where status = 'open' and kind = 'database' and created_at < now() - $1::interval
		order by 1`, stuckAfter)
	if err != nil {
		return "", "", err
	}
	return verdict("Every system has a reason, and no found database is waiting", wrong)
}

func checkReachable(ctx context.Context, c *Core) (string, string, error) {
	failing, err := names(ctx, c.db, `select name || ' cannot be reached' from systems where archived_at is null and health = 'failing' order by name`)
	if err != nil {
		return "", "", err
	}
	return verdict("None is unreachable", failing)
}

// needs answers for a check whose module is switched off.
func (c *Core) needs(ctx context.Context, module string) (string, error) {
	on, err := c.ModuleOn(ctx, module)
	if err != nil || on {
		return "", err
	}
	i := slices.IndexFunc(Modules, func(m Module) bool { return m.Key == module })
	return "Not checked, because the module " + Modules[i].Name + " is off", nil
}

func checkVendors(ctx context.Context, c *Core) (string, string, error) {
	if off, err := c.needs(ctx, "vendors"); err != nil || off != "" {
		return checkOff, off, err
	}
	wrong, err := names(ctx, c.db, `select name || case when contract <> 'signed' then ' has no signed contract' else ' has a contract that ran out' end
		from vendors where contract <> 'signed' or renews_on < current_date order by name`)
	if err != nil {
		return "", "", err
	}
	return verdict("All contracts are signed and current", wrong)
}

func checkIncidents(ctx context.Context, c *Core) (string, string, error) {
	if off, err := c.needs(ctx, "incidents"); err != nil || off != "" {
		return checkOff, off, err
	}
	list, err := c.ListIncidents(ctx)
	if err != nil {
		return "", "", err
	}
	var late []string
	for _, i := range list {
		if i.ResolvedAt != nil {
			continue
		}
		for _, s := range i.waiting() {
			if s.Due != nil && time.Now().After(*s.Due) {
				late = append(late, i.Title+" has a report that is late")
				break
			}
		}
	}
	return verdict("No report is late", late)
}

func checkNotice(ctx context.Context, c *Core) (string, string, error) {
	if off, err := c.needs(ctx, "notice"); err != nil || off != "" {
		return checkOff, off, err
	}
	n, err := c.GetNotice(ctx)
	switch {
	case err != nil:
		return "", "", err
	case n.Published == nil:
		return checkFail, "No notice is published", nil
	case n.Outdated:
		return checkFail, "The map changed after the notice was published", nil
	}
	return checkPass, fmt.Sprintf("Version %d matches", n.Published.Version), nil
}

func checkRetention(ctx context.Context, c *Core) (string, string, error) {
	wrong, err := names(ctx, c.db, `select name || ' does not' from systems where archived_at is null and retention = '' order by name`)
	if err != nil {
		return "", "", err
	}
	return verdict("All of them do", wrong)
}

func (c *Core) stuck(ctx context.Context, actions ...string) ([]string, error) {
	return names(ctx, c.db, `select r.ref || ' has a step stuck in ' || s.name from tasks t join requests r on r.id = t.request_id join systems s on s.id = t.system_id
		where t.action = any($1) and t.status in ('failed', 'needs_person') and coalesce(t.finished_at, t.run_at) < now() - $2::interval order by 1`, actions, stuckAfter)
}

func checkDeletion(ctx context.Context, c *Core) (string, string, error) {
	wrong, err := c.stuck(ctx, "delete", "recheck")
	if err != nil {
		return "", "", err
	}
	systems, err := c.ListSystems(ctx)
	if err != nil {
		return "", "", err
	}
	for _, s := range systems {
		if n := len(systemRules{Fields: s.Fields}.uncovered()); n > 0 {
			wrong = append(wrong, s.Name+" has "+plural(n, "field")+" a deletion would miss")
		}
	}
	return verdict("No field is missed, and no step is stuck", wrong)
}

func checkConsent(ctx context.Context, c *Core) (string, string, error) {
	if off, err := c.needs(ctx, "consent"); err != nil || off != "" {
		return checkOff, off, err
	}
	wrong, err := c.stuck(ctx, "stop", "recheck_use")
	if err != nil {
		return "", "", err
	}
	return verdict("No system is still waiting to stop", wrong)
}

func checkRequests(ctx context.Context, c *Core) (string, string, error) {
	late, err := names(ctx, c.db, `select ref || ' is late' from requests where status not in ('completed', 'closed', 'monitoring') and due_at < now() order by ref`)
	if err != nil {
		return "", "", err
	}
	return verdict("None is late", late)
}

type checkRow struct {
	Control   string    `json:"-" db:"control"`
	State     string    `json:"state" db:"state"`
	Detail    string    `json:"detail" db:"detail"`
	CheckedAt time.Time `json:"checked_at" db:"checked_at"`
}

func latestChecks(ctx context.Context, db store.DB) (map[string]checkRow, error) {
	rows, err := many[checkRow](ctx, db, `select distinct on (control) control, state, detail, checked_at from control_checks order by control, checked_at desc, id desc`)
	out := map[string]checkRow{}
	for _, r := range rows {
		out[r.Control] = r
	}
	return out, err
}

func (c *Core) checkControls(ctx context.Context, _ json.RawMessage) error {
	on, err := c.ModuleOn(ctx, "soc2")
	if err != nil || !on {
		return err
	}
	return c.CheckControls(ctx, System)
}

// CheckControls looks at every control Vowtro can judge by itself. Each run is kept, because an audit
// covers months, and one evidence entry seals the results of that run.
func (c *Core) CheckControls(ctx context.Context, actor Actor) error {
	scope, err := c.controlScope(ctx)
	if err != nil {
		return err
	}
	var found []checkRow
	for _, control := range Controls {
		if control.check == nil || !control.in(scope) {
			continue
		}
		state, detail, err := control.check(ctx, c)
		if err != nil {
			return fmt.Errorf("%s: %w", control.Key, err)
		}
		found = append(found, checkRow{Control: control.Key, State: state, Detail: detail})
	}
	return c.tx(ctx, func(c *Core, tx pgx.Tx) error {
		// Two runs at once would both see a control as newly failing.
		if _, err := tx.Exec(ctx, `select pg_advisory_xact_lock(7361004)`); err != nil {
			return err
		}
		before, err := latestChecks(ctx, tx)
		if err != nil {
			return err
		}
		results, passed, judged := map[string]any{}, 0, 0
		for _, f := range found {
			if _, err := tx.Exec(ctx, `insert into control_checks (control, state, detail) values ($1, $2, $3)`, f.Control, f.State, f.Detail); err != nil {
				return err
			}
			results[f.Control] = f.State + ": " + f.Detail
			if f.State != checkOff {
				judged++
			}
			if f.State == checkPass {
				passed++
			}
			if f.State == checkFail && before[f.Control].State == checkPass {
				if err := c.announce(ctx, tx, "control.failed", "Control "+f.Control+" stopped working", "/controls", map[string]any{"control": f.Control}); err != nil {
					return err
				}
			}
		}
		return c.record(ctx, tx, actor, "", "controls.checked", fmt.Sprintf("Controls checked: %d of %d work", passed, judged), results)
	})
}

type Review struct {
	Control    string    `json:"-" db:"control"`
	State      string    `json:"state" db:"state"`
	Owner      string    `json:"owner" db:"owner"`
	Note       string    `json:"note" db:"note"`
	Link       string    `json:"link" db:"link"`
	ReviewedBy string    `json:"reviewed_by" db:"reviewed_by"`
	ReviewedAt time.Time `json:"reviewed_at" db:"reviewed_at"`
}

const reviewColumns = `control, state, owner, note, link, reviewed_by, reviewed_at`

type ControlStatus struct {
	Control
	// State is in_place, gap, due (a review ran out), todo (nobody looked yet), not_used or off.
	State  string     `json:"state"`
	Detail string     `json:"detail"`
	At     *time.Time `json:"at"`
	Next   *time.Time `json:"next"`
	Review *Review    `json:"review"`
}

type ControlList struct {
	Scope    []string        `json:"scope"`
	Controls []ControlStatus `json:"controls"`
	// InPlace counts what works, out of the Counted ones that this company uses. Open is what needs a person.
	InPlace int `json:"in_place"`
	Counted int `json:"counted"`
	Open    int `json:"open"`
}

func (c Control) in(scope []string) bool {
	return slices.ContainsFunc(c.Criteria, func(criterion string) bool { return slices.Contains(scope, categoryOf(criterion)) })
}

func (c *Core) controlScope(ctx context.Context) ([]string, error) {
	return getSetting(ctx, c, "control_scope", []string{"security"})
}

func (c *Core) SetControlScope(ctx context.Context, actor Actor, scope []string) error {
	var out []string
	for _, category := range Categories {
		if category == "security" || slices.Contains(scope, category) {
			out = append(out, category)
		}
	}
	for _, category := range scope {
		if !slices.Contains(Categories, category) {
			return invalid("unknown category %q", category)
		}
	}
	return c.tx(ctx, func(c *Core, tx pgx.Tx) error {
		if err := putSetting(ctx, tx, "control_scope", out); err != nil {
			return err
		}
		// Controls that just came into scope should not wait a day for their first check.
		if err := enqueue(ctx, tx, jobControls, struct{}{}, time.Now()); err != nil {
			return err
		}
		return c.record(ctx, tx, actor, "", "controls.scope", "SOC 2 scope set to "+strings.Join(out, ", "), nil)
	})
}

func (c *Core) ListControls(ctx context.Context) (ControlList, error) {
	out := ControlList{Controls: []ControlStatus{}}
	var err error
	if out.Scope, err = c.controlScope(ctx); err != nil {
		return out, err
	}
	checks, err := latestChecks(ctx, c.db)
	if err != nil {
		return out, err
	}
	reviews, err := many[Review](ctx, c.db, `select distinct on (control) `+reviewColumns+` from control_reviews order by control, reviewed_at desc`)
	if err != nil {
		return out, err
	}
	for _, control := range Controls {
		if !control.in(out.Scope) {
			continue
		}
		s := ControlStatus{Control: control, State: "todo"}
		if i := slices.IndexFunc(reviews, func(r Review) bool { return r.Control == control.Key }); i >= 0 {
			s.Review = &reviews[i]
		}
		if control.check != nil {
			if seen, ok := checks[control.Key]; ok {
				s.State = map[string]string{checkPass: "in_place", checkFail: "gap", checkOff: "off"}[seen.State]
				s.Detail, s.At = seen.Detail, &seen.CheckedAt
			}
		} else if r := s.Review; r != nil {
			s.Detail, s.At = r.Note, &r.ReviewedAt
			s.State = map[string]string{"working": "in_place", "gap": "gap", "not_used": "not_used"}[r.State]
			next := r.ReviewedAt.AddDate(0, control.Every, 0)
			s.Next = &next
			if r.State != "gap" && time.Now().After(next) {
				s.State = "due"
			}
		}
		switch s.State {
		case "in_place":
			out.InPlace++
			out.Counted++
		case "gap", "due", "todo":
			out.Open++
			out.Counted++
		}
		out.Controls = append(out.Controls, s)
	}
	return out, nil
}

// ReviewControl records that a person looked at a control, and what they saw.
func (c *Core) ReviewControl(ctx context.Context, actor Actor, key string, r Review) error {
	i := slices.IndexFunc(Controls, func(control Control) bool { return control.Key == key })
	if i < 0 {
		return ErrNotFound
	}
	control := Controls[i]
	if control.check != nil {
		return invalid("Vowtro checks this one by itself")
	}
	if !slices.Contains([]string{"working", "gap", "not_used"}, r.State) {
		return invalid("say whether it works, has a gap or does not apply")
	}
	if err := required("what you saw", r.Note, 2000); err != nil {
		return err
	}
	if len(r.Owner) > 200 || len(r.Link) > 2000 {
		return invalid("the owner or the link is too long")
	}
	if r.Link != "" && connector.CheckURL(r.Link) != nil {
		return invalid("the link must be a full web address")
	}
	return c.tx(ctx, func(c *Core, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `insert into control_reviews (control, state, owner, note, link, reviewed_by) values ($1, $2, $3, $4, $5, $6)`,
			key, r.State, r.Owner, r.Note, r.Link, actor.Name); err != nil {
			return err
		}
		words := map[string]string{"working": "works", "gap": "has a gap", "not_used": "does not apply"}[r.State]
		return c.record(ctx, tx, actor, "", "control.reviewed", "Control "+key+" reviewed: "+words,
			map[string]any{"control": control.Name, "note": r.Note, "link": r.Link, "owner": r.Owner})
	})
}

type ControlHistory struct {
	Reviews []Review   `json:"reviews"`
	Checks  []checkRow `json:"checks"`
}

func (c *Core) ControlHistory(ctx context.Context, key string) (ControlHistory, error) {
	var out ControlHistory
	if !slices.ContainsFunc(Controls, func(control Control) bool { return control.Key == key }) {
		return out, ErrNotFound
	}
	var err error
	if out.Reviews, err = many[Review](ctx, c.db, `select `+reviewColumns+` from control_reviews where control = $1 order by reviewed_at desc limit 50`, key); err != nil {
		return out, err
	}
	out.Checks, err = many[checkRow](ctx, c.db, `select control, state, detail, checked_at from control_checks where control = $1 order by checked_at desc, id desc limit 90`, key)
	return out, err
}

// ExportControls writes one row for each review and check in a period, for an auditor to sample. A control
// with nothing in the period gets a row that says so.
func (c *Core) ExportControls(ctx context.Context, w io.Writer, from, to time.Time) error {
	if !to.After(from) {
		return invalid("the end of the period must be after its start")
	}
	scope, err := c.controlScope(ctx)
	if err != nil {
		return err
	}
	reviews, err := many[Review](ctx, c.db, `select `+reviewColumns+` from control_reviews where reviewed_at >= $1 and reviewed_at < $2 order by reviewed_at`, from, to)
	if err != nil {
		return err
	}
	checks, err := many[checkRow](ctx, c.db, `select control, state, detail, checked_at from control_checks where checked_at >= $1 and checked_at < $2 order by checked_at, id`, from, to)
	if err != nil {
		return err
	}
	rows := [][]string{{"Control", "Name", "Criteria (" + CriteriaSet + ")", "How", "Result", "When (UTC)", "Who", "Owner", "What was seen", "Link"}}
	for _, control := range Controls {
		if !control.in(scope) {
			continue
		}
		start, seen := []string{control.Key, control.Name, strings.Join(control.Criteria, ", ")}, false
		add := func(cells ...string) {
			rows, seen = append(rows, append(slices.Clone(start), cells...)), true
		}
		for _, r := range reviews {
			if r.Control == control.Key {
				add("Reviewed by a person", map[string]string{"working": "Works", "gap": "Gap", "not_used": "Does not apply"}[r.State],
					r.ReviewedAt.UTC().Format(time.DateTime), r.ReviewedBy, r.Owner, r.Note, r.Link)
			}
		}
		for _, r := range checks {
			if r.Control == control.Key {
				add("Checked by Vowtro", map[string]string{checkPass: "Works", checkFail: "Gap", checkOff: "Not checked"}[r.State],
					r.CheckedAt.UTC().Format(time.DateTime), System.Name, "", r.Detail, "")
			}
		}
		if !seen {
			how := "Reviewed by a person"
			if control.check != nil {
				how = "Checked by Vowtro"
			}
			add(how, "Nothing recorded in this period", "", "", "", "", "")
		}
	}
	return writeCSV(w, rows)
}
