package core

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/rivetron/vowtro/internal/connector"
	"github.com/rivetron/vowtro/internal/store"
)

type Request struct {
	ID           string     `json:"id" db:"id"`
	Ref          string     `json:"ref" db:"ref"`
	Kind         string     `json:"kind" db:"kind"`
	Status       string     `json:"status" db:"status"`
	Source       string     `json:"source" db:"source"`
	Person       string     `json:"person" db:"subject_label"`
	Purposes     []string   `json:"purposes" db:"purposes"`
	Round        int        `json:"round" db:"round"`
	VerifiedNote string     `json:"verified_note" db:"verified_note"`
	VerifiedAt   *time.Time `json:"verified_at" db:"verified_at"`
	DueAt        time.Time  `json:"due_at" db:"due_at"`
	Outcome      string     `json:"outcome" db:"outcome"`
	ClosedAt     *time.Time `json:"closed_at" db:"closed_at"`
	CreatedAt    time.Time  `json:"created_at" db:"created_at"`
	// Attention means a step failed or waits for someone to do it by hand.
	Attention bool `json:"attention" db:"attention"`
	// ExtendedAt is when the deadline was moved, which GDPR allows once.
	ExtendedAt      *time.Time `json:"extended_at" db:"extended_at"`
	ExtensionReason string     `json:"extension_reason" db:"extension_reason"`
	// ConfirmedAt is when the person said, from their own inbox, that this request is theirs.
	ConfirmedAt *time.Time `json:"confirmed_at" db:"confirmed_at"`
	// WaitsUntil is when an approved deletion starts. Until then it can be cancelled.
	WaitsUntil *time.Time `json:"waits_until" db:"waits_until"`
	// Mailed means that the person just got an email about it.
	Mailed bool `json:"-" db:"-"`
}

const requestColumns = `r.id::text, r.ref, r.kind, r.status, r.source, r.subject_label,
	array(select p.key from purposes p where p.id = any(r.purpose_ids) order by p.key) as purposes,
	r.round, r.verified_note, r.verified_at, r.due_at, r.outcome, r.closed_at, r.created_at,
	exists (select from tasks t where t.request_id = r.id and t.status in ('failed', 'needs_person')
		and t.action <> 'preview') as attention, r.extended_at, r.extension_reason, r.confirmed_at,
	(select min(t.run_at) from tasks t where r.status = 'deleting' and t.request_id = r.id and t.round = r.round and t.action = 'delete' and t.status <> 'kept'
		having bool_and(t.status = 'pending' and t.started_at is null) and min(t.run_at) > now()) as waits_until`

type Task struct {
	ID         string     `json:"id" db:"id"`
	SystemID   string     `json:"system_id" db:"system_id"`
	System     string     `json:"system" db:"system"`
	Kind       string     `json:"kind" db:"kind"`
	Round      int        `json:"round" db:"round"`
	Action     string     `json:"action" db:"action"`
	Label      string     `json:"label" db:"label"`
	Status     string     `json:"status" db:"status"`
	Found      *int       `json:"found" db:"found"`
	Detail     string     `json:"detail" db:"detail"`
	Error      string     `json:"error" db:"error"`
	RunAt      time.Time  `json:"run_at" db:"run_at"`
	FinishedAt *time.Time `json:"finished_at" db:"finished_at"`
	// Parts is what a deletion does, or would do, in each table.
	Parts []connector.Part `json:"parts" db:"parts"`
	// Looks means that Vowtro can look in this system for itself, so a deletion by hand is checked.
	Looks bool `json:"looks" db:"-"`
}

func looks(kind string) bool { return kind != "manual" && !connector.OnlyAsks(kind) }

const taskSQL = `select t.id::text, t.system_id::text, s.name as system, s.kind, t.round, t.action, t.label, t.status, t.found,
	t.detail, t.error, t.run_at, t.finished_at, t.parts
	from tasks t join systems s on s.id = t.system_id where t.request_id = $1 order by t.round, t.created_at, t.run_at, s.name`

const (
	statusReceived   = "received"
	statusWorking    = "working"
	statusApproval   = "awaiting_approval"
	statusDeleting   = "deleting"
	statusMonitoring = "monitoring"
	statusReview     = "in_review"
	statusCompleted  = "completed"
	statusClosed     = "closed"
)

// openTask lists the task statuses that still need something done.
const openTask = `('pending', 'failed', 'needs_person')`

var kindNames = map[string]string{
	"withdrawal": "Consent withdrawal", "erasure": "Deletion", "access": "Access", "correction": "Correction", "grievance": "Grievance",
	"nomination":  "Nomination",
	"restriction": "Restriction", "portability": "Portability", "objection": "Objection",
}

// gdprKinds are rights that only GDPR gives. They need its module.
var gdprKinds = []string{"restriction", "portability", "objection"}

// stoppingKinds lists the kinds that stop some uses of the person's data, all or the ones they name.
var stoppingKinds = []string{"withdrawal", "restriction", "objection"}

type RequestInput struct {
	Kind     string   `json:"kind"`
	Subject  Subject  `json:"subject"`
	Purposes []string `json:"purposes"`
	Message  string   `json:"message"`
	// VerifiedNote says how the person's identity was checked. Without it the request waits.
	VerifiedNote string `json:"verified_note"`
	// Language is what the person reads. Quiet keeps Vowtro from writing to them.
	Language string `json:"-"`
	Quiet    bool   `json:"-"`
}

// sameRequest finds an open request that already covers a new one. It leaves out:
//   - corrections, grievances, nominations, restrictions and objections, because each has its own reasons;
//   - requests past deletion, because a new request then means new data;
//   - unverified requests when the new one is verified, so a stranger's form entry cannot ride along;
//   - withdrawals the person has since agreed again to.
const sameRequest = `select ` + requestColumns + ` from requests r
	where r.kind = $1 and r.kind in ('withdrawal', 'erasure', 'access', 'portability')
		and r.subject_hashes @> $2 and r.purpose_ids @> $3
		and r.status not in ('monitoring', 'completed', 'closed')
		and (r.verified_at is not null or not $4)
		and not (r.kind = 'withdrawal' and r.verified_at is not null and exists (
			select from consents c where c.subject_hashes && $2 and c.purpose_id = any($3) and c.withdrawn_at is null))
	order by r.created_at limit 1`

// OpenRequest starts a request. An open request of the same kind for the same person is returned
// instead of a second one, so a caller can safely retry.
func (c *Core) OpenRequest(ctx context.Context, actor Actor, source string, in RequestInput) (Request, error) {
	var out Request
	if kindNames[in.Kind] == "" {
		return out, invalid("kind must be withdrawal, erasure, access, correction, grievance, nomination, restriction, portability or objection")
	}
	law, err := c.laws(ctx)
	if err != nil {
		return out, err
	}
	if slices.Contains(gdprKinds, in.Kind) && !law.gdpr {
		return out, invalid("switch on the GDPR module to take this kind of request")
	}
	if in.Kind == "nomination" && !law.dpdp {
		return out, invalid("switch on the DPDP module to take this kind of request")
	}
	s, err := checkSubject(in.Subject)
	if err != nil {
		return out, err
	}
	if len(in.Message) > 4000 || len(in.VerifiedNote) > 500 {
		return out, invalid("the message or note is too long")
	}
	if len(in.Purposes) > 0 && !slices.Contains(stoppingKinds, in.Kind) {
		return out, invalid("purposes only apply to a withdrawal, a restriction or an objection")
	}
	write := !in.Quiet && c.tells(source, s)
	err = c.tx(ctx, func(c *Core, tx pgx.Tx) error {
		hashes := c.subjectHashes(s)
		if _, err := tx.Exec(ctx, `select pg_advisory_xact_lock(7361003)`); err != nil {
			return err
		}
		purposes, err := c.stoppedPurposes(ctx, tx, in, hashes)
		if err != nil {
			return err
		}
		out, err = one[Request](ctx, tx, sameRequest, in.Kind, hashes, purposes, in.VerifiedNote != "")
		if err == nil && write {
			// They lost our email, or somebody else is asking. Either way it goes to their own inbox.
			err, out.Mailed = c.writeBack(ctx, tx, out, s.Email, in.Language), true
			return err
		}
		if err == nil || !errors.Is(err, pgx.ErrNoRows) {
			return err
		}

		var message []byte
		if in.Message != "" {
			message = c.keys.Seal("message", []byte(in.Message))
		}
		due, err := c.dueAt(ctx, tx)
		if err != nil {
			return err
		}
		var id string
		err = tx.QueryRow(ctx, `insert into requests (kind, status, source, subject_enc, message_enc, subject_hashes, subject_label, purpose_ids, due_at, language)
			values ($1, 'received', $2, $3, $4, $5, $6, $7, $8, $9) returning id::text`,
			in.Kind, source, c.sealSubject(s), message, hashes, mask(s), purposes, due, mainCode(in.Language)).Scan(&id)
		if err != nil {
			return err
		}
		if err := c.record(ctx, tx, actor, id, "request.received", kindNames[in.Kind]+" request received for "+mask(s),
			map[string]any{"source": source}); err != nil {
			return err
		}
		if err := c.track(ctx, tx, "request_opened", map[string]any{"kind": in.Kind, "source": source}); err != nil {
			return err
		}
		switch {
		case in.VerifiedNote != "":
			err = c.begin(ctx, tx, actor, id, in.VerifiedNote)
		case write && s == (Subject{Email: s.Email}):
			err = c.notifyAs(ctx, tx, "request.received", id, "New request %s was sent, and the person was asked to confirm it", "")
		default:
			err = c.notify(ctx, tx, "request.received", id)
		}
		if err != nil {
			return err
		}
		if out, err = getRequest(ctx, tx, id); err != nil || !write {
			return err
		}
		out.Mailed = true
		return c.writeBack(ctx, tx, out, s.Email, in.Language)
	})
	return out, err
}

// dueAt is when a request received now has to be answered. GDPR gives one calendar month at most, which
// is shorter than 30 days in February.
func (c *Core) dueAt(ctx context.Context, tx pgx.Tx) (time.Time, error) {
	var due time.Time
	gdpr, err := c.ModuleOn(ctx, "gdpr")
	if err != nil {
		return due, err
	}
	return due, tx.QueryRow(ctx, `select least(now() + make_interval(days => $1), case when $2 then now() + interval '1 month' end)`,
		c.cfg.DueDays, gdpr).Scan(&due)
}

// stoppedPurposes are the uses a request stops. Without a choice, a withdrawal covers everything the person
// agreed to, an objection covers what rests on the company's own interests, and a restriction covers all.
func (c *Core) stoppedPurposes(ctx context.Context, tx pgx.Tx, in RequestInput, hashes [][]byte) ([]string, error) {
	if !slices.Contains(stoppingKinds, in.Kind) {
		return []string{}, nil
	}
	if len(in.Purposes) > 0 {
		return purposeIDs(ctx, tx, in.Purposes)
	}
	var ids []string
	err := tx.QueryRow(ctx, `select coalesce(
		(select array_agg(distinct purpose_id::text) from consents where $2 = 'withdrawal' and subject_hashes && $1 and withdrawn_at is null),
		(select array_agg(id::text) from purposes where $2 = 'objection' and legal_basis in ('legitimate_interests', 'public_task')),
		(select array_agg(id::text) from purposes))`, hashes, in.Kind).Scan(&ids)
	if err == nil && len(ids) == 0 {
		return nil, invalid("add a purpose before recording this request")
	}
	return ids, err
}

func getRequest(ctx context.Context, db store.DB, id string) (Request, error) {
	r, err := one[Request](ctx, db, `select `+requestColumns+` from requests r where r.id = $1`, id)
	return r, known(err, "")
}

// lockRequest makes changes to one request happen one at a time.
func lockRequest(ctx context.Context, tx pgx.Tx, id string) (Request, error) {
	if _, err := tx.Exec(ctx, `select from requests where id = $1 for update`, id); err != nil {
		return Request{}, known(err, "")
	}
	return getRequest(ctx, tx, id)
}

func (c *Core) Verify(ctx context.Context, actor Actor, id, note string) error {
	if err := required("how identity was checked", note, 500); err != nil {
		return err
	}
	return c.tx(ctx, func(c *Core, tx pgx.Tx) error {
		r, err := lockRequest(ctx, tx, id)
		if err != nil {
			return err
		}
		if r.Status != statusReceived {
			return conflict("this request is already past the identity check")
		}
		return c.begin(ctx, tx, actor, id, note)
	})
}

// begin starts work once identity is confirmed.
func (c *Core) begin(ctx context.Context, tx pgx.Tx, actor Actor, id, note string) error {
	r, err := one[Request](ctx, tx, `update requests r set verified_note = $2, verified_at = now() where r.id = $1 returning `+requestColumns, id, note)
	if err != nil {
		return err
	}
	if err := c.record(ctx, tx, actor, id, "request.verified", "Identity check recorded", map[string]any{"how": note}); err != nil {
		return err
	}
	switch r.Kind {
	case "correction", "grievance", "nomination":
		return c.setStatus(ctx, tx, id, statusReview, "request.needs_review")
	case "withdrawal", "objection", "restriction":
		if err := c.stopUse(ctx, tx, actor, r); err != nil {
			return err
		}
		if r.Kind != "withdrawal" {
			break
		}
		if err := c.addTasks(ctx, tx, r, "preview", "", time.Now(), withdrawalSystems, id); err != nil {
			return err
		}
	default:
		action := "preview"
		if slices.Contains(copyKinds, r.Kind) {
			action = "copy"
		}
		if err := c.addTasks(ctx, tx, r, action, "", time.Now(), `select id from systems where archived_at is null`); err != nil {
			return err
		}
	}
	return c.advanceFrom(ctx, tx, id, statusWorking)
}

// stopUse stops the uses a request names. Stopping can be undone, so it does not wait for an answer.
func (c *Core) stopUse(ctx context.Context, tx pgx.Tx, actor Actor, r Request) error {
	var names []string
	if err := tx.QueryRow(ctx, `select array_agg(p.name order by p.name) from purposes p, requests r where r.id = $1 and p.id = any(r.purpose_ids)`, r.ID).Scan(&names); err != nil {
		return err
	}
	uses := strings.Join(names, ", ")
	switch r.Kind {
	case "restriction":
		if err := c.record(ctx, tx, actor, r.ID, "use.restricted", "Use restricted for "+uses, nil); err != nil {
			return err
		}
	case "objection":
		if err := c.record(ctx, tx, actor, r.ID, "use.objected", "Objection recorded for "+uses, nil); err != nil {
			return err
		}
	}
	// Someone who objects to a use no longer agrees to it either. A restriction leaves consent as it is.
	if r.Kind != "restriction" {
		tag, err := tx.Exec(ctx, `update consents c set withdrawn_at = now() from requests r
			where r.id = $1 and c.subject_hashes && r.subject_hashes and c.purpose_id = any(r.purpose_ids) and c.withdrawn_at is null`, r.ID)
		if err != nil {
			return err
		}
		if r.Kind == "withdrawal" || tag.RowsAffected() > 0 {
			if err := c.record(ctx, tx, actor, r.ID, "consent.withdrawn", "Consent withdrawn for "+uses, nil); err != nil {
				return err
			}
			if err := c.emit(ctx, tx, "consent.withdrawn", map[string]any{"request_id": r.ID, "ref": r.Ref, "purposes": r.Purposes}); err != nil {
				return err
			}
		}
	}
	return c.addTasks(ctx, tx, r, "stop", "", time.Now(), withdrawalSystems, r.ID)
}

const withdrawalSystems = `select distinct s.id from systems s join system_purposes sp on sp.system_id = s.id
	join requests r on r.id = $7 where s.archived_at is null and sp.purpose_id = any(r.purpose_ids)`

// addTasks creates one task per system selected by the query. Manual systems wait for a person,
// except for a preview, where there is nothing to do yet.
func (c *Core) addTasks(ctx context.Context, tx pgx.Tx, r Request, action, label string, at time.Time, systems string, args ...any) error {
	manual, detail := "needs_person", "Do this by hand, then confirm it here."
	switch action {
	case "preview":
		manual, detail = "done", "Check this one by hand."
	case "copy":
		detail = "Vowtro cannot read this one. Add what it holds, or say that it holds nothing."
	case "delete":
		// This waits like every other deletion, and then asks the team.
		manual, detail = "pending", ""
	}
	rows, err := tx.Query(ctx, `insert into tasks (request_id, system_id, round, action, label, run_at, status, detail)
		select $1, s.id, $2, $3, $4, $5, case when s.kind = 'manual' then $6 else 'pending' end,
			case when s.kind = 'manual' then '`+detail+`' else '' end
		from systems s where s.id in (`+systems+`) returning id::text, status`,
		append([]any{r.ID, r.Round, action, label, at, manual}, args...)...)
	if err != nil {
		return err
	}
	type created struct {
		ID     string `db:"id"`
		Status string `db:"status"`
	}
	tasks, err := pgx.CollectRows(rows, pgx.RowToStructByName[created])
	if err != nil {
		return err
	}
	for _, t := range tasks {
		if t.Status != "pending" {
			continue
		}
		if err := enqueue(ctx, tx, jobTask, taskPayload{t.ID}, at); err != nil {
			return err
		}
	}
	return nil
}

// addRechecks looks at the selected systems again after each configured delay.
func (c *Core) addRechecks(ctx context.Context, tx pgx.Tx, r Request, action, systems string, args ...any) error {
	for _, delay := range c.cfg.RecheckDelays {
		if err := c.addTasks(ctx, tx, r, action, spell(delay), time.Now().Add(delay), systems, args...); err != nil {
			return err
		}
	}
	return nil
}

func (c *Core) setStatus(ctx context.Context, tx pgx.Tx, id, status, event string) error {
	if _, err := tx.Exec(ctx, `update requests set status = $2 where id = $1`, id, status); err != nil {
		return err
	}
	if event == "" {
		return nil
	}
	return c.notify(ctx, tx, event, id)
}

func (c *Core) advanceFrom(ctx context.Context, tx pgx.Tx, id, status string) error {
	if err := c.setStatus(ctx, tx, id, status, ""); err != nil {
		return err
	}
	return c.advance(ctx, tx, id)
}

// advance moves a request to its next stage when every step of the current one is finished.
// The caller holds the request's lock.
func (c *Core) advance(ctx context.Context, tx pgx.Tx, id string) error {
	r, err := getRequest(ctx, tx, id)
	if err != nil {
		return err
	}
	tasks, err := many[Task](ctx, tx, taskSQL, id)
	if err != nil {
		return err
	}
	has := func(actions, statuses string) bool {
		return slices.ContainsFunc(tasks, func(t Task) bool {
			return strings.Contains(actions, t.Action) && strings.Contains(statuses, t.Status)
		})
	}
	switch r.Status {
	case statusWorking:
		if has("stop preview copy", "pending") {
			return nil
		}
		if r.Kind != "erasure" && r.Kind != "withdrawal" {
			return c.setStatus(ctx, tx, id, statusReview, "request.needs_review")
		}
		return c.setStatus(ctx, tx, id, statusApproval, "request.needs_approval")

	case statusDeleting:
		if has("stop delete", "pending failed needs_person") {
			return nil
		}
		deleted := deletedSystems(tasks)
		// Looking for deleted data covers its use too.
		if _, err := tx.Exec(ctx, `update tasks set status = 'cancelled', finished_at = now()
			where request_id = $1 and action = 'recheck_use' and system_id = any($2) and status in `+openTask, id, deleted); err != nil {
			return err
		}
		watchingUse := slices.ContainsFunc(tasks, func(t Task) bool {
			return t.Action == "recheck_use" && strings.Contains(openTask, t.Status) && !slices.Contains(deleted, t.SystemID)
		})
		watched, err := c.watchable(ctx, tx, id, deleted)
		if err != nil {
			return err
		}
		if len(watched) == 0 && !watchingUse {
			return c.complete(ctx, tx, r, tasks)
		}
		if err := c.addRechecks(ctx, tx, r, "recheck", `select unnest($7::uuid[])`, watched); err != nil {
			return err
		}
		if err := c.checkAfterBackups(ctx, tx, r, watched); err != nil {
			return err
		}
		if err := c.tellFinished(ctx, tx, r); err != nil {
			return err
		}
		return c.setStatus(ctx, tx, id, statusMonitoring, "")

	case statusMonitoring:
		if back := returned(tasks, r.Round); len(back) > 0 {
			return c.reopen(ctx, tx, r, back)
		}
		if has("recheck recheck_use", "pending failed needs_person") {
			return nil
		}
		return c.complete(ctx, tx, r, tasks)
	}
	return nil
}

// watchable leaves out systems that cannot find this person, such as one that needs an ID nobody has. Someone looked
// there by hand once. Asking them again after every delay would tell nobody anything new.
func (c *Core) watchable(ctx context.Context, tx pgx.Tx, id string, systems []string) ([]string, error) {
	if len(systems) == 0 {
		return nil, nil
	}
	s, err := c.subjectOf(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	type system struct {
		ID       string `db:"id"`
		Name     string `db:"name"`
		Kind     string `db:"kind"`
		Identity string `db:"identity"`
	}
	all, err := many[system](ctx, tx, `select id::text, name, kind, identity from systems where id = any($1) order by name`, systems)
	if err != nil {
		return nil, err
	}
	var watch, blind []string
	for _, sys := range all {
		if looks(sys.Kind) && !connector.GetsEverything(sys.Kind) && s.Get(sys.Identity) == "" {
			blind = append(blind, sys.Name)
		} else {
			watch = append(watch, sys.ID)
		}
	}
	if len(blind) == 0 {
		return watch, nil
	}
	return watch, c.record(ctx, tx, System, id, "recheck.skipped",
		"Not checked again, because nothing we know finds this person there: "+strings.Join(blind, ", "), nil)
}

// deletedSystems lists connected systems whose latest decision was a finished deletion.
func deletedSystems(tasks []Task) []string {
	latest := map[string]bool{}
	for _, t := range tasks {
		// A queue that was only sent a message has nothing to look at again, also when its reader says it had nothing.
		asked := connector.OnlyAsks(t.Kind) && (t.Found == nil || *t.Found == 0)
		if t.Action == "delete" && t.Kind != "manual" && !asked {
			latest[t.SystemID] = t.Status == "done"
		}
	}
	var ids []string
	for id, done := range latest {
		if done {
			ids = append(ids, id)
		}
	}
	return ids
}

// stoppedSystems counts systems where Vowtro itself saw that use was stopped at the last check.
func stoppedSystems(tasks []Task) int {
	latest := map[string]bool{}
	for _, t := range tasks {
		if t.Action == "recheck_use" {
			latest[t.SystemID] = t.Status == "done" && t.Found != nil && t.Detail == ""
		}
	}
	n := 0
	for _, stopped := range latest {
		if stopped {
			n++
		}
	}
	return n
}

func returned(tasks []Task, round int) []Task {
	var back []Task
	for _, t := range tasks {
		if t.Action == "recheck" && t.Round == round && t.Status == "done" && t.Found != nil && *t.Found > 0 {
			back = append(back, t)
		}
	}
	return back
}

// reopen starts another round after deleted data came back. A person decides again.
func (c *Core) reopen(ctx context.Context, tx pgx.Tx, r Request, back []Task) error {
	if _, err := tx.Exec(ctx, `update tasks set status = 'cancelled', finished_at = now() where request_id = $1 and action = 'recheck' and status = 'pending'`, r.ID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `update requests set round = round + 1 where id = $1`, r.ID); err != nil {
		return err
	}
	for _, t := range back {
		if _, err := tx.Exec(ctx, `insert into tasks (request_id, system_id, round, action, status, found, detail, finished_at)
			values ($1, $2, $3, 'preview', 'done', $4, 'Deleted before, and now back.', now()) on conflict do nothing`,
			r.ID, t.SystemID, r.Round+1, *t.Found); err != nil {
			return err
		}
	}
	// The returned data may be in use again, and that must not wait for the decision.
	if r.Kind == "withdrawal" {
		ids := make([]string, len(back))
		for i, t := range back {
			ids[i] = t.SystemID
		}
		next := r
		next.Round++
		if err := c.addTasks(ctx, tx, next, "stop", "", time.Now(), `select unnest($7::uuid[])`, ids); err != nil {
			return err
		}
	}
	if err := c.track(ctx, tx, "data_returned", map[string]any{"kind": r.Kind, "round": r.Round}); err != nil {
		return err
	}
	return c.setStatus(ctx, tx, r.ID, statusApproval, "data.returned")
}

func (c *Core) complete(ctx context.Context, tx pgx.Tx, r Request, tasks []Task) error {
	// The last deletion in each system that had something, and whether a later look found it still gone.
	deleted, gone := map[string]bool{}, map[string]bool{}
	for _, t := range tasks {
		switch {
		case t.Action == "delete" && t.Status == "done" && (t.Found == nil || *t.Found > 0):
			deleted[t.SystemID] = true
		case t.Action == "delete":
			delete(deleted, t.SystemID)
		case t.Action == "recheck" && t.Status == "done":
			gone[t.SystemID] = true
		}
	}
	n := len(deleted)
	maps.DeleteFunc(gone, func(id string, _ bool) bool { return !deleted[id] })
	nothing, err := foundNothing(ctx, tx, r.ID)
	if err != nil {
		return err
	}
	outcome := "Finished without deleting anything"
	switch {
	case r.Outcome != "":
		// Someone already closed it in their own words.
		outcome = strings.TrimRight(r.Outcome, ". ")
	case nothing:
		outcome = "Nothing was found about this person"
	case n > 0:
		outcome = "Deleted from " + plural(n, "system")
		if len(gone) == n {
			outcome += " and still gone at the last check"
		} else if len(gone) > 0 {
			outcome += fmt.Sprintf(". Still gone from %d of them at the last check", len(gone))
		}
	}
	if n := stoppedSystems(tasks); n > 0 {
		outcome += ". Use was stopped in " + plural(n, "system") + " at the last check"
	}
	return c.finish(ctx, tx, System, r, statusCompleted, outcome)
}

// foundNothing says whether every system on the data map was looked at for a deletion, and none held anything. A step
// that was only confirmed as done does not count, because something may have been deleted there.
func foundNothing(ctx context.Context, tx pgx.Tx, id string) (nothing bool, err error) {
	err = tx.QueryRow(ctx, `select r.kind = 'erasure' and exists (select from tasks t where t.request_id = r.id and t.action = 'delete')
			and not exists (select from tasks t where t.request_id = r.id and t.action = 'delete' and t.found is distinct from 0)
			and not exists (select from systems s where s.archived_at is null
				and not exists (select from tasks t where t.request_id = r.id and t.system_id = s.id and t.action = 'delete'))
		from requests r where r.id = $1`, id).Scan(&nothing)
	return nothing, err
}

// finish closes a request and wipes the person's details.
func (c *Core) finish(ctx context.Context, tx pgx.Tx, actor Actor, r Request, status, outcome string) error {
	if err := c.tellFinished(ctx, tx, r); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `update tasks set status = 'cancelled', finished_at = now()
		where request_id = $1 and status in `+openTask, r.ID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `update tasks set copy_enc = null where request_id = $1 and copy_enc is not null`, r.ID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `update requests set status = $2, outcome = $3, closed_at = now(), subject_enc = null, message_enc = null, answer_enc = null
		where id = $1`, r.ID, status, outcome); err != nil {
		return err
	}
	if err := c.record(ctx, tx, actor, r.ID, "request."+status, outcome, nil); err != nil {
		return err
	}
	if err := c.track(ctx, tx, "request_"+status, map[string]any{
		"kind": r.Kind, "rounds": r.Round, "hours_open": int(time.Since(r.CreatedAt).Hours())}); err != nil {
		return err
	}
	return c.notify(ctx, tx, "request."+status, r.ID)
}

type Choice struct {
	SystemID string `json:"system_id"`
	Delete   bool   `json:"delete"`
	// Reason is required to keep data that was found, or to delete data that is on hold.
	Reason string `json:"reason"`
}

// Approve records a person's decision for each system and starts the approved deletions. The answer goes to the person
// when the deletions are done. It has to be there when something is kept, because they may hear why.
func (c *Core) Approve(ctx context.Context, actor Actor, id string, round int, choices []Choice, answer string) error {
	answer, err := checkAnswer(answer)
	if err != nil {
		return err
	}
	return c.tx(ctx, func(c *Core, tx pgx.Tx) error {
		r, err := lockRequest(ctx, tx, id)
		if err != nil {
			return err
		}
		// The round stops an old browser tab from approving data that came back later.
		if r.Status != statusApproval || r.Round != round {
			return conflict("this request has moved on; reload it and decide again")
		}
		type found struct {
			SystemID   string `db:"system_id"`
			Name       string `db:"name"`
			HoldReason string `db:"hold_reason"`
			Found      *int   `db:"found"`
			Status     string `db:"status"`
		}
		rows, err := many[found](ctx, tx, `select s.id::text as system_id, s.name, s.hold_reason, t.found, t.status
			from tasks t join systems s on s.id = t.system_id
			where t.request_id = $1 and t.round = $2 and t.action = 'preview' order by s.name`, id, r.Round)
		if err != nil {
			return err
		}
		byID := map[string]Choice{}
		for _, ch := range choices {
			byID[ch.SystemID] = ch
		}
		var remove, kept, keptIDs []string
		for _, f := range rows {
			if f.Status == "done" && f.Found != nil && *f.Found == 0 {
				if err := addDecision(ctx, tx, r, f.SystemID, "Nothing was found.", f.Found); err != nil {
					return err
				}
				continue
			}
			ch, ok := byID[f.SystemID]
			ch.Reason = strings.TrimSpace(ch.Reason)
			switch {
			case !ok:
				return invalid("decide what to do with %s", f.Name)
			case len(ch.Reason) > 500:
				return invalid("the reason for %s is too long", f.Name)
			case !ch.Delete && ch.Reason == "":
				return invalid("say why %s keeps the data", f.Name)
			case !ch.Delete:
				if err := addDecision(ctx, tx, r, f.SystemID, ch.Reason, nil); err != nil {
					return err
				}
				kept, keptIDs = append(kept, f.Name), append(keptIDs, f.SystemID)
				if err := c.record(ctx, tx, actor, id, "data.kept", f.Name+": kept", map[string]any{"reason": ch.Reason}); err != nil {
					return err
				}
				continue
			case f.HoldReason != "" && ch.Reason == "":
				return invalid("%s is on hold (%s); say why it can be deleted now", f.Name, f.HoldReason)
			}
			if f.HoldReason != "" {
				if err := c.record(ctx, tx, actor, id, "hold.overridden", f.Name+": hold overridden",
					map[string]any{"hold": f.HoldReason, "reason": ch.Reason}); err != nil {
					return err
				}
			}
			remove = append(remove, f.SystemID)
		}
		s, err := c.subjectOf(ctx, tx, id)
		if err != nil {
			return err
		}
		switch tells := c.tells(r.Source, s); {
		case !tells && answer != "":
			return errCannotTell
		case tells && answer == "" && len(kept) > 0 && r.Round == 1:
			return invalid("tell the person what you keep, and why")
		// Data that came back is the company's problem. The person only hears about it if the team wants that.
		case tells && (answer != "" || r.Round == 1):
			if err := c.promise(ctx, tx, id, answer); err != nil {
				return err
			}
		}
		if len(remove) > 0 {
			rules, err := c.openRules(ctx, tx, remove)
			if err != nil {
				return err
			}
			for _, f := range rows {
				open := rules[f.SystemID].uncovered()
				if len(open) == 0 {
					continue
				}
				if err := c.record(ctx, tx, actor, id, "fields.uncovered",
					fmt.Sprintf("%s: approved with %s not covered by deletion", f.Name, plural(len(open), "field")),
					map[string]any{"fields": open}); err != nil {
					return err
				}
			}
		}
		if err := c.record(ctx, tx, actor, id, "deletion.approved",
			fmt.Sprintf("%s approved deletion from %s", actor.Name, plural(len(remove), "system")),
			map[string]any{"round": r.Round, "kept": kept}); err != nil {
			return err
		}
		if err := c.track(ctx, tx, "deletion_approved", map[string]any{"systems": len(remove), "round": r.Round}); err != nil {
			return err
		}
		if len(keptIDs) > 0 {
			if err := c.release(ctx, tx, id, keptIDs); err != nil {
				return err
			}
		}
		if len(remove) > 0 {
			if err := c.addTasks(ctx, tx, r, "delete", "", time.Now().Add(c.cfg.DeleteDelay), `select unnest($7::uuid[])`, remove); err != nil {
				return err
			}
			if err := approvedParts(ctx, tx, r); err != nil {
				return err
			}
		}
		return c.advanceFrom(ctx, tx, id, statusDeleting)
	})
}

// CancelDeletion takes an approval back while nothing has started. Someone then decides again.
func (c *Core) CancelDeletion(ctx context.Context, actor Actor, id string) error {
	return c.tx(ctx, func(c *Core, tx pgx.Tx) error {
		r, err := lockRequest(ctx, tx, id)
		if err != nil {
			return err
		}
		if r.Status != statusDeleting {
			return conflict("there is no deletion to cancel")
		}
		// The decisions go, so that new ones can take their place. The evidence keeps both.
		tag, err := tx.Exec(ctx, `delete from tasks where request_id = $1 and round = $2 and action = 'delete' and status = 'pending' and started_at is null`, id, r.Round)
		if err != nil {
			return err
		}
		var begun bool
		if err := tx.QueryRow(ctx, `select exists (select from tasks where request_id = $1 and round = $2 and action = 'delete' and status <> 'kept')`, id, r.Round).Scan(&begun); err != nil {
			return err
		}
		if begun || tag.RowsAffected() == 0 {
			return conflict("the deletion has already started, so it can no longer be cancelled")
		}
		if _, err := tx.Exec(ctx, `delete from tasks where request_id = $1 and round = $2 and action = 'delete'`, id, r.Round); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `update requests set tell = false, answer_enc = null where id = $1`, id); err != nil {
			return err
		}
		if err := c.record(ctx, tx, actor, id, "deletion.cancelled", actor.Name+" cancelled the deletion before it started", map[string]any{"round": r.Round}); err != nil {
			return err
		}
		return c.setStatus(ctx, tx, id, statusApproval, "")
	})
}

func addDecision(ctx context.Context, tx pgx.Tx, r Request, systemID, detail string, found *int) error {
	_, err := tx.Exec(ctx, `insert into tasks (request_id, system_id, round, action, status, detail, found, finished_at)
		values ($1, $2, $3, 'delete', 'kept', $4, $5, now())`, r.ID, systemID, r.Round, detail, found)
	return err
}

// Finish ends a request by hand: answered, turned down, or data kept. If the person signed up again,
// newSignup stops later restore checks from reporting them. The answer is emailed to the person. Without one, the team
// has told them in another way, so Vowtro stays silent.
func (c *Core) Finish(ctx context.Context, actor Actor, id, outcome, answer string, answered, newSignup bool) error {
	if err := required("outcome", outcome, 500); err != nil {
		return err
	}
	answer, err := checkAnswer(answer)
	if err != nil {
		return err
	}
	return c.tx(ctx, func(c *Core, tx pgx.Tx) error {
		r, err := lockRequest(ctx, tx, id)
		if err != nil {
			return err
		}
		status := statusClosed
		switch {
		case answered && r.Status == statusReview:
			status = statusCompleted
		case answered || !slices.Contains([]string{statusReceived, statusReview, statusApproval}, r.Status):
			return conflict("this request cannot be closed at this stage")
		}
		if answer != "" {
			s, err := c.subjectOf(ctx, tx, id)
			if err != nil {
				return err
			}
			if !c.tells(r.Source, s) {
				return errCannotTell
			}
			if err := c.promise(ctx, tx, id, answer); err != nil {
				return err
			}
		}
		if newSignup {
			if err := c.release(ctx, tx, id, nil); err != nil {
				return err
			}
		} else if r.Status == statusApproval || answered && slices.Contains(stoppingKinds, r.Kind) {
			var using bool
			if err := tx.QueryRow(ctx, `select exists (select from tasks where request_id = $1 and action = 'stop'
				and status in `+openTask+`)`, id).Scan(&using); err != nil {
				return err
			}
			if using {
				return conflict("a system may still be using this person's data; finish those steps first")
			}
			watching, err := c.keepWatchingUse(ctx, tx, actor, r, outcome)
			if err != nil || watching {
				return err
			}
		}
		return c.finish(ctx, tx, actor, r, status, outcome)
	})
}

// keepWatchingUse holds a request open while checks of stopped use remain. The outcome is used when they end.
func (c *Core) keepWatchingUse(ctx context.Context, tx pgx.Tx, actor Actor, r Request, outcome string) (bool, error) {
	tag, err := tx.Exec(ctx, `update requests set status = $2, outcome = $3 where id = $1 and exists (
		select from tasks where request_id = $1 and action = 'recheck_use' and status in `+openTask+`)`, r.ID, statusMonitoring, outcome)
	if err != nil || tag.RowsAffected() == 0 {
		return false, err
	}
	if err := c.tellFinished(ctx, tx, r); err != nil {
		return false, err
	}
	return true, c.record(ctx, tx, actor, r.ID, "request.decided", outcome+" (use is still being checked)", nil)
}

// release forgets that a person was deleted, from the given systems or from all of them.
func (c *Core) release(ctx context.Context, tx pgx.Tx, id string, systemIDs []string) error {
	var sealed []byte
	if err := tx.QueryRow(ctx, `select subject_enc from requests where id = $1`, id).Scan(&sealed); err != nil {
		return err
	}
	s, err := c.openSubject(sealed)
	if err != nil {
		return err
	}
	systems, err := many[openSystem](ctx, tx, openSystemSQL+` and ($1::uuid[] is null or id = any($1))`, systemIDs)
	if err != nil {
		return err
	}
	for _, sys := range systems {
		if s.Get(sys.Identity) == "" {
			continue
		}
		hash, err := c.matchHash(sys, s)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `delete from suppressions where system_id = $1 and match_hash = $2`, sys.ID, hash); err != nil {
			return err
		}
	}
	return nil
}

func (c *Core) matchHash(sys openSystem, s Subject) ([]byte, error) {
	key, err := c.keys.Open("match-key", sys.MatchKeyEnc)
	if err != nil {
		return nil, err
	}
	return connector.MatchHash(key, sys.Identity, s.Get(sys.Identity)), nil
}

// Extend moves a deadline by one or two months. GDPR allows it once, for complex or many requests, if the
// person is told why within the first month. Vowtro does not tell them, so whoever does this has to.
func (c *Core) Extend(ctx context.Context, actor Actor, id string, months int, reason string) error {
	if months != 1 && months != 2 {
		return invalid("a deadline can move by one or two months")
	}
	if err := required("the reason", reason, 500); err != nil {
		return err
	}
	return c.tx(ctx, func(c *Core, tx pgx.Tx) error {
		r, err := lockRequest(ctx, tx, id)
		if err != nil {
			return err
		}
		switch {
		case r.ClosedAt != nil || r.Status == statusMonitoring:
			return conflict("this request is already answered")
		case slices.Contains([]string{"withdrawal", "grievance", "nomination"}, r.Kind):
			return conflict("only requests about someone's rights under GDPR can be extended")
		case r.ExtendedAt != nil:
			return conflict("this deadline was already moved once")
		case time.Now().After(r.DueAt):
			return conflict("the deadline has passed, so it can no longer be moved")
		}
		var due time.Time
		if err := tx.QueryRow(ctx, `update requests set due_at = created_at + make_interval(months => 1 + $2), extended_at = now(), extension_reason = $3, due_alerted = false
			where id = $1 returning due_at`, id, months, reason).Scan(&due); err != nil {
			return err
		}
		return c.record(ctx, tx, actor, id, "request.extended", "Deadline moved to "+due.UTC().Format("2 January 2006")+". "+actor.Name+" confirmed that the person was told",
			map[string]any{"reason": reason, "months": months})
	})
}

type RequestDetail struct {
	Request
	Message  string     `json:"message"`
	Subject  *Subject   `json:"subject"`
	Tasks    []Task     `json:"tasks"`
	Evidence []Evidence `json:"evidence"`
	Proposal []Proposal `json:"proposal"`
	Missing  []string   `json:"not_included"`
	// Tells means that Vowtro can email the person when this is finished.
	Tells bool `json:"tells_person"`
	// AgreedAgain lists purposes the person has an active consent for, a hint that they signed up again.
	AgreedAgain []string `json:"agreed_again"`
	// CancelSeconds is how long an approved deletion waits before it starts.
	CancelSeconds int `json:"cancel_seconds"`
	// File is the copy that waits for the person.
	File *FileState `json:"file"`
}

// Proposal is what a person sees before approving a deletion.
type Proposal struct {
	SystemID    string   `json:"system_id" db:"system_id"`
	System      string   `json:"system" db:"system"`
	Kind        string   `json:"kind" db:"kind"`
	Found       *int     `json:"found" db:"found"`
	Status      string   `json:"status" db:"status"`
	Detail      string   `json:"detail" db:"detail"`
	Error       string   `json:"error" db:"error"`
	AllowDelete bool     `json:"allow_delete" db:"allow_delete"`
	Looks       bool     `json:"looks" db:"-"`
	HoldReason  string   `json:"hold_reason" db:"hold_reason"`
	OtherUses   []string `json:"other_uses" db:"other_uses"`
	// Uncovered lists personal data fields that a deletion here would miss.
	Uncovered []string         `json:"uncovered" db:"-"`
	Kept      []FieldRule      `json:"kept" db:"-"`
	Parts     []connector.Part `json:"parts" db:"parts"`
}

// GetRequest shows the person's identifiers only while the request is open and only to those who need them.
func (c *Core) GetRequest(ctx context.Context, id string, showPerson bool) (RequestDetail, error) {
	var d RequestDetail
	var err error
	if d.Request, err = getRequest(ctx, c.db, id); err != nil {
		return d, err
	}
	d.CancelSeconds = int(c.cfg.DeleteDelay.Seconds())
	if d.Tasks, err = many[Task](ctx, c.db, taskSQL, id); err != nil {
		return d, err
	}
	for i := range d.Tasks {
		d.Tasks[i].Looks = looks(d.Tasks[i].Kind)
	}
	if d.Evidence, err = many[Evidence](ctx, c.db, `select `+evidenceColumns+` from evidence where request_id = $1 order by seq`, id); err != nil {
		return d, err
	}
	if d.Status == statusApproval {
		d.Proposal, err = many[Proposal](ctx, c.db, `select s.id::text as system_id, s.name as system, s.kind, t.found, t.status, t.detail, t.error, t.parts,
				s.allow_delete, s.hold_reason,
				case when r.kind = 'withdrawal' then array(select p.name from system_purposes sp join purposes p on p.id = sp.purpose_id
					where sp.system_id = s.id and p.id <> all(r.purpose_ids) order by p.name) else '{}' end as other_uses
			from tasks t join systems s on s.id = t.system_id join requests r on r.id = t.request_id
			where t.request_id = $1 and t.round = r.round and t.action = 'preview' order by s.name`, id)
		if err != nil {
			return d, err
		}
		rules, err := c.openRules(ctx, c.db, nil)
		if err != nil {
			return d, err
		}
		for i, p := range d.Proposal {
			d.Proposal[i].Looks = looks(p.Kind)
			d.Proposal[i].Uncovered, d.Proposal[i].Kept = rules[p.SystemID].uncovered(), rules[p.SystemID].with(connector.HandleKeep)
		}
	}
	if d.File, err = c.fileState(ctx, id); err != nil {
		return d, err
	}
	rows, err := c.db.Query(ctx, `select name from systems s where archived_at is null
		and not exists (select from tasks t where t.request_id = $1 and t.system_id = s.id) order by name`, id)
	if err != nil {
		return d, err
	}
	if d.Missing, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
		return d, err
	}
	rows, err = c.db.Query(ctx, `select distinct p.name from consents c join purposes p on p.id = c.purpose_id join requests r on r.id = $1
		where c.subject_hashes && r.subject_hashes and c.withdrawn_at is null and c.granted_at > r.created_at order by p.name`, id)
	if err != nil {
		return d, err
	}
	if d.AgreedAgain, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
		return d, err
	}
	if !showPerson {
		return d, nil
	}
	var subject, message []byte
	if err := c.db.QueryRow(ctx, `select subject_enc, message_enc from requests where id = $1`, id).Scan(&subject, &message); err != nil {
		return d, err
	}
	if subject != nil {
		s, err := c.openSubject(subject)
		if err != nil {
			return d, err
		}
		d.Subject, d.Tells = &s, c.tells(d.Source, s)
	}
	if message != nil {
		b, err := c.keys.Open("message", message)
		if err != nil {
			return d, err
		}
		d.Message = string(b)
	}
	return d, nil
}

func (c *Core) ListRequests(ctx context.Context, open bool, limit int) ([]Request, error) {
	return many[Request](ctx, c.db, `select `+requestColumns+` from requests r
		where not $1 or r.status not in ('completed', 'closed') order by r.created_at desc limit $2`, open, limit)
}

func spell(d time.Duration) string {
	switch {
	case d%(24*time.Hour) == 0:
		return plural(int(d/(24*time.Hour)), "day")
	case d%time.Hour == 0:
		return plural(int(d/time.Hour), "hour")
	case d%time.Minute == 0:
		return plural(int(d/time.Minute), "minute")
	}
	return d.String()
}

func (c *Core) RequestID(ctx context.Context, ref string) (string, error) {
	var id string
	err := c.db.QueryRow(ctx, `select id::text from requests where ref = $1`, strings.ToUpper(strings.TrimSpace(ref))).Scan(&id)
	return id, known(err, "")
}
