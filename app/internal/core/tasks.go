package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/rivetron/vowtro/internal/connector"
)

type taskPayload struct {
	TaskID string `json:"task_id"`
}

type taskRow struct {
	ID         string   `db:"id"`
	RequestID  string   `db:"request_id"`
	SystemID   string   `db:"system_id"`
	System     string   `db:"system"`
	Action     string   `db:"action"`
	Label      string   `db:"label"`
	Status     string   `db:"status"`
	SubjectEnc []byte   `db:"subject_enc"`
	Purposes   []string `db:"purposes"`
	// Approved is what someone saw before they approved this deletion, table by table.
	Approved []byte `db:"approved"`
	approved []connector.Part
}

func (c *Core) loadTask(ctx context.Context, id string) (taskRow, error) {
	// Stopping use leaves out purposes the person has agreed to again since.
	t, err := one[taskRow](ctx, c.db, `select t.id::text, t.request_id::text, t.system_id::text, s.name as system, t.action, t.label, t.status, r.subject_enc, t.approved,
			array(select p.key from purposes p where p.id = any(r.purpose_ids) and (t.action not in ('stop', 'recheck_use') or (
				exists (select from system_purposes sp where sp.system_id = t.system_id and sp.purpose_id = p.id)
				and not exists (select from consents c where c.subject_hashes && r.subject_hashes and c.purpose_id = p.id and c.withdrawn_at is null
					and (r.kind <> 'restriction' or c.granted_at > r.created_at))))) as purposes
		from tasks t join requests r on r.id = t.request_id join systems s on s.id = t.system_id where t.id = $1`, id)
	if err == nil {
		t.approved, err = openParts(t.Approved)
	}
	return t, err
}

type result struct {
	status, detail, summary string
	found                   *int
	// copy is what the system holds about the person, encrypted.
	copy []byte
	// parts is what a deletion would do, table by table.
	parts []connector.Part
}

// runTask performs one step on one system. It can run again after a crash or timeout: the task ID is
// the idempotency key, and a finished task is skipped.
func (c *Core) runTask(ctx context.Context, payload json.RawMessage) error {
	var p taskPayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return err
	}
	t, err := c.loadTask(ctx, p.TaskID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // The deletion was cancelled.
	}
	if err != nil {
		return err
	}
	if t.Status != "pending" || t.SubjectEnc == nil {
		return nil
	}
	s, err := c.openSubject(t.SubjectEnc)
	if err != nil {
		return err
	}
	sys, err := c.loadSystem(ctx, t.SystemID)
	if err != nil {
		return err
	}

	if t.Action == "delete" {
		if begun, err := c.startDeleting(ctx, t.ID); err != nil || !begun {
			return err
		}
	}
	var res result
	if s, err = c.withOwnID(ctx, t, sys, s); err == nil {
		res, err = c.act(ctx, t, sys, s)
	}
	if errors.Is(err, connector.ErrUnsupported) {
		err = nil
		res = result{status: "needs_person", detail: sys.Name + " cannot do this itself. Do it by hand, then confirm it here.",
			summary: sys.Name + ": needs a person to " + t.Action}
	}
	if errors.Is(err, connector.ErrAsked) {
		err = nil
		res = result{status: "needs_person", detail: "Vowtro sent a message that asks for this. The step is done once the service that reads it, or a person, confirms it.",
			summary: sys.Name + ": asked with a message to " + stepName(t.Action)}
	}
	if err != nil {
		if errors.Is(err, connector.ErrPending) {
			return err
		}
		if more := new(connector.MoreError); errors.As(err, &more) {
			return c.stopTask(ctx, t, more)
		}
		message := scrub(err.Error(), s)
		if _, dbErr := c.db.Exec(ctx, `update tasks set error = $2 where id = $1 and status = 'pending'`, t.ID, message); dbErr != nil {
			return dbErr
		}
		return errors.New(message)
	}
	return c.finishTask(ctx, System, t, res, func(tx pgx.Tx) error {
		if t.Action != "delete" || res.status != "done" {
			return nil
		}
		return c.remember(ctx, tx, t.RequestID, sys, s)
	})
}

// remember lets a restored backup be checked for this person, without keeping who they are.
func (c *Core) remember(ctx context.Context, tx pgx.Tx, requestID string, sys openSystem, s Subject) error {
	// A webhook or a queue receives every identifier, so its own one can be missing here.
	if s.Get(sys.Identity) == "" {
		return nil
	}
	hash, err := c.matchHash(sys, s)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `insert into suppressions (system_id, match_hash, request_id) values ($1, $2, $3)
		on conflict (system_id, match_hash) do update set request_id = excluded.request_id`, sys.ID, hash, requestID)
	return err
}

// byHand asks the team to delete. Where Vowtro may look, it says what to do and checks it afterwards.
func (c *Core) byHand(ctx context.Context, sys openSystem) (result, error) {
	res := result{status: "needs_person", detail: "Do this by hand, then confirm it here.", summary: sys.Name + ": waits for a person to delete"}
	if !looks(sys.Kind) {
		return res, nil
	}
	res.detail = "Your team deletes here, then confirms it. Vowtro looks again before it counts."
	rules, err := c.fieldRules(ctx, c.db, []string{sys.ID}, false)
	if r, ok := rules[sys.ID]; ok {
		res.detail = "Your team deletes here: " + r.Plan() + ". Then confirm it, and Vowtro looks again before it counts."
	}
	return res, err
}

func (c *Core) act(ctx context.Context, t taskRow, sys openSystem, s Subject) (result, error) {
	if (t.Action == "stop" || t.Action == "recheck_use") && len(t.Purposes) == 0 {
		return result{status: "kept", detail: "Nothing has to stop here any more, because the person agreed again.",
			summary: sys.Name + ": use left as it is, because the person agreed again"}, nil
	}
	if t.Action == "delete" && (sys.Kind == "manual" || !sys.AllowDelete) {
		return c.byHand(ctx, sys)
	}
	if !connector.GetsEverything(sys.Kind) && s.Get(sys.Identity) == "" {
		missing := map[string]string{"email": "an email address", "phone": "a phone number", "external_id": "an ID"}[sys.Identity]
		return result{status: "needs_person", detail: sys.Name + " finds people by " + missing + ", and neither this request nor another system gives one. Check it by hand.",
			summary: sys.Name + ": could not look the person up"}, nil
	}
	conn, err := c.connect(sys)
	if err != nil {
		return result{}, err
	}
	call := connector.Call{ID: t.ID, Subject: s, Purposes: t.Purposes, Approved: t.approved}
	switch t.Action {
	case "preview":
		return c.look(ctx, conn, call, sys.Name)

	case "copy":
		return c.copyFrom(ctx, conn, call, sys.Name)

	case "stop":
		if err := conn.Stop(ctx, call); err != nil {
			return result{}, err
		}
		return result{status: "done", summary: sys.Name + ": use stopped"}, nil

	case "recheck_use":
		return c.recheckUse(ctx, conn, t, sys, call)

	case "delete":
		if err := checkApproved(ctx, conn, call); err != nil {
			return result{}, err
		}
		n, err := conn.Delete(ctx, call)
		if err != nil {
			return result{}, err
		}
		total, err := c.saveCount(ctx, t.ID, n)
		if err != nil {
			return result{}, err
		}
		left, err := conn.Find(ctx, call)
		if err != nil {
			return result{}, fmt.Errorf("deleted, but the check afterwards failed: %w", err)
		}
		if left > 0 {
			return result{}, fmt.Errorf("%s still found after deleting", plural(left, "record"))
		}
		rules, err := c.openRules(ctx, c.db, []string{sys.ID})
		if err != nil {
			return result{}, err
		}
		detail := ""
		if r, ok := rules[sys.ID]; ok {
			detail = r.describe()
		}
		if t.approved == nil {
			detail = strings.TrimSpace(detail + " Nobody could see a count before approving this, so none was compared.")
		}
		return result{status: "done", found: &total, detail: detail, summary: fmt.Sprintf("%s: %s removed, then checked", sys.Name, plural(total, "record"))}, nil
	}

	n, err := conn.Find(ctx, call)
	if err != nil {
		return result{}, err
	}
	summary := fmt.Sprintf("%s: %s found", sys.Name, plural(n, "record"))
	if t.Action == "recheck" {
		summary = fmt.Sprintf("%s, checked after %s: still gone", sys.Name, t.Label)
		if n > 0 {
			summary = fmt.Sprintf("%s, checked after %s: data is back", sys.Name, t.Label)
		}
	}
	return result{status: "done", found: &n, summary: summary}, nil
}

// saveCount keeps the highest count seen. If a later part of the step fails, the retry would find
// nothing left to count.
func (c *Core) saveCount(ctx context.Context, taskID string, n int) (int, error) {
	var total int
	err := c.db.QueryRow(ctx, `update tasks set found = greatest(coalesce(found, 0), $2) where id = $1 returning found`, taskID, n).Scan(&total)
	return total, err
}

// recheckUse asks whether use has stayed stopped, and stops it again if not. Stopping can be undone,
// so it needs no approval.
func (c *Core) recheckUse(ctx context.Context, conn connector.Connector, t taskRow, sys openSystem, call connector.Call) (result, error) {
	check := fmt.Sprintf("%s, checked after %s: ", sys.Name, t.Label)
	n, err := conn.InUse(ctx, call)
	if errors.Is(err, connector.ErrUnsupported) {
		err := conn.Stop(ctx, call)
		if errors.Is(err, connector.ErrUnsupported) {
			return result{status: "needs_person", detail: sys.Name + " cannot say whether use started again. Look by hand, then confirm it here.",
				summary: check + "needs a person to look"}, nil
		}
		if err != nil {
			return result{}, err
		}
		return result{status: "done", detail: "Stopped again to be safe. This system cannot say whether use had started again.",
			summary: check + "use stopped again to be safe"}, nil
	}
	if err != nil {
		return result{}, err
	}
	total, err := c.saveCount(ctx, t.ID, n)
	if err != nil {
		return result{}, err
	}
	if total == 0 {
		return result{status: "done", found: &total, summary: check + "use still stopped"}, nil
	}
	if n > 0 {
		err := conn.Stop(ctx, call)
		if errors.Is(err, connector.ErrUnsupported) {
			return result{status: "needs_person", found: &total, detail: "Use started again. Stop it by hand, then confirm it here.",
				summary: check + "use started again, and needs a person to stop it"}, nil
		}
		if err != nil {
			return result{}, err
		}
		left, err := conn.InUse(ctx, call)
		if err != nil {
			return result{}, fmt.Errorf("stopped, but the check afterwards failed: %w", err)
		}
		if left > 0 {
			return result{}, fmt.Errorf("%s still in use after stopping", plural(left, "record"))
		}
	}
	return result{status: "done", found: &total, summary: check + "use had started again, and was stopped"}, nil
}

// finishTask saves the result, its evidence and the request's next stage together.
func (c *Core) finishTask(ctx context.Context, actor Actor, t taskRow, res result, also func(pgx.Tx) error) error {
	var parts []byte
	if res.parts != nil {
		var err error
		if parts, err = json.Marshal(res.parts); err != nil {
			return err
		}
	}
	return c.tx(ctx, func(c *Core, tx pgx.Tx) error {
		r, err := lockRequest(ctx, tx, t.RequestID)
		if err != nil {
			return err
		}
		gone := ""
		if t.Action == "delete" && res.status == "done" && (res.found == nil || *res.found > 0) {
			if gone, err = goneFromBackups(ctx, tx, t.SystemID); err != nil {
				return err
			}
			if gone != "" {
				res.detail = strings.TrimSpace(res.detail + " Its own backups no longer hold them from " + gone + ".")
			}
		}
		tag, err := tx.Exec(ctx, `update tasks set status = $2, found = coalesce($3, found), detail = $4, error = '', finished_at = now(), copy_enc = $5, parts = $6
			where id = $1 and status in ('pending', 'failed', 'needs_person')`, t.ID, res.status, res.found, res.detail, res.copy, parts)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		if also != nil {
			if err := also(tx); err != nil {
				return err
			}
		}
		data := map[string]any{"task": t.ID, "action": t.Action}
		if res.found != nil {
			data["records"] = *res.found
		}
		if res.detail != "" {
			data["detail"] = res.detail
		}
		if gone != "" {
			data["gone_from_backups"] = gone
		}
		if tables := tablesOf(res.parts); len(tables) > 0 {
			data["tables"] = tables
		}
		if err := c.record(ctx, tx, actor, t.RequestID, "task."+res.status, res.summary, data); err != nil {
			return err
		}
		// One email is enough when the team deletes in several systems.
		asked := false
		if res.status == "needs_person" && t.Action == "delete" {
			if err := tx.QueryRow(ctx, `select exists (select from tasks where request_id = $1 and id <> $2 and round = $3 and action = 'delete' and status = 'needs_person')`,
				t.RequestID, t.ID, r.Round).Scan(&asked); err != nil {
				return err
			}
		}
		if res.status == "needs_person" && !asked {
			// A deletion speaks for all of those systems, so it names none.
			system := t.System
			if t.Action == "delete" {
				system = ""
			}
			if err := c.notifyStep(ctx, tx, "task.needs_person", t.RequestID, system); err != nil {
				return err
			}
		}
		if t.Action == "recheck_use" && res.found != nil && *res.found > 0 {
			if err := c.track(ctx, tx, "use_resumed", nil); err != nil {
				return err
			}
			if err := c.notifyStep(ctx, tx, "use.resumed", t.RequestID, t.System); err != nil {
				return err
			}
		}
		// Watching starts when use stops, not when someone has decided about deletion.
		if t.Action == "stop" && res.status == "done" {
			watch, err := c.watchable(ctx, tx, r.ID, []string{t.SystemID})
			if err != nil {
				return err
			}
			if err := c.addRechecks(ctx, tx, r, "recheck_use", `select id from systems where id = any($7) and kind <> 'manual' and kind <> all($8)`,
				watch, connector.QueueKinds()); err != nil {
				return err
			}
		}
		return c.advance(ctx, tx, t.RequestID)
	})
}

func (c *Core) failTask(ctx context.Context, payload json.RawMessage, cause error) error {
	var p taskPayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return err
	}
	return c.tx(ctx, func(c *Core, tx pgx.Tx) error {
		var requestID, system, action string
		if err := tx.QueryRow(ctx, `select t.request_id::text, s.name, t.action from tasks t join systems s on s.id = t.system_id where t.id = $1`, p.TaskID).
			Scan(&requestID, &system, &action); err != nil {
			return err
		}
		if _, err := lockRequest(ctx, tx, requestID); err != nil {
			return err
		}
		message := scrub(cause.Error(), Subject{})
		if errors.Is(cause, connector.ErrPending) {
			message = "the system accepted the work but never finished it"
		}
		tag, err := tx.Exec(ctx, `update tasks set status = 'failed', error = $2, finished_at = now() where id = $1 and status = 'pending'`, p.TaskID, message)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		if err := c.record(ctx, tx, System, requestID, "task.failed", system+": "+stepName(action)+" failed after several tries",
			map[string]any{"task": p.TaskID, "error": message}); err != nil {
			return err
		}
		if err := c.track(ctx, tx, "task_failed", map[string]any{"action": action}); err != nil {
			return err
		}
		if err := c.notifyStep(ctx, tx, "task.failed", requestID, system); err != nil {
			return err
		}
		return c.advance(ctx, tx, requestID)
	})
}

func (c *Core) RetryTask(ctx context.Context, actor Actor, id string) error {
	t, err := c.loadTask(ctx, id)
	if err != nil {
		return known(err, "")
	}
	return c.tx(ctx, func(c *Core, tx pgx.Tx) error {
		r, err := lockRequest(ctx, tx, t.RequestID)
		if err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `update tasks set status = 'pending', error = '', parts = null, finished_at = null, run_at = now()
			where id = $1 and status = 'failed'`, id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return conflict("only a failed step can be tried again")
		}
		if err := c.record(ctx, tx, actor, r.ID, "task.retried", "Step tried again", map[string]any{"task": id}); err != nil {
			return err
		}
		// A preview decides what a person sees, so wait for it before they approve.
		if t.Action == "preview" && r.Status == statusApproval {
			if err := c.setStatus(ctx, tx, r.ID, statusWorking, ""); err != nil {
				return err
			}
		}
		return enqueue(ctx, tx, jobTask, taskPayload{id}, time.Now())
	})
}

// Confirmation is what someone says about a step that Vowtro did not do itself.
type Confirmation struct {
	Note string `json:"note"`
	// Holds is what the system holds about the person. It goes into their copy.
	Holds string `json:"holds"`
	// Nothing means that the system held nothing about them, so nothing was deleted there.
	Nothing bool `json:"nothing"`
}

// A note is all the proof there is of a step by hand, so "1" or "ok" will not do.
const shortestNote = 8

func checkNote(note string) error {
	if err := required("what was done", note, 500); err != nil {
		return err
	}
	if utf8.RuneCountInString(strings.TrimSpace(note)) < shortestNote || !strings.ContainsFunc(note, unicode.IsLetter) {
		return invalid("say a little more, such as where you looked or a ticket number; this note is the only proof of the step")
	}
	return nil
}

// ConfirmTask records that a person did a step by hand.
func (c *Core) ConfirmTask(ctx context.Context, actor Actor, id string, in Confirmation) error {
	if err := checkNote(in.Note); err != nil {
		return err
	}
	t, err := c.loadTask(ctx, id)
	if err != nil {
		return known(err, "")
	}
	if t.Status != "failed" && t.Status != "needs_person" || t.Action == "preview" {
		return conflict("this step does not need confirming")
	}
	var name string
	if err := c.db.QueryRow(ctx, `select name from systems where id = $1`, t.SystemID).Scan(&name); err != nil {
		return err
	}
	res := result{status: "done", detail: strings.TrimSpace(in.Note), summary: fmt.Sprintf("%s: %s confirmed the %s by hand", name, actor.Name, stepName(t.Action))}
	if in.Nothing {
		if err := c.heldNothing(ctx, actor, t, name, &res); err != nil {
			return err
		}
	}
	if holds := strings.TrimSpace(in.Holds); holds != "" {
		if t.Action != "copy" {
			return invalid("only a copy can hold data")
		}
		if res.copy, err = c.typedCopy(holds); err != nil {
			return err
		}
	}
	return c.confirm(ctx, actor, t, res, false)
}

// heldNothing turns a confirmed deletion into "there was nothing to delete", unless Vowtro saw something there.
func (c *Core) heldNothing(ctx context.Context, actor Actor, t taskRow, system string, res *result) error {
	if t.Action != "delete" {
		return invalid("only a deletion can say that there was nothing")
	}
	var seen int
	if err := c.db.QueryRow(ctx, `select coalesce(max(found), 0) from tasks where request_id = $1 and system_id = $2
		and action in ('preview', 'delete') and round = (select round from tasks where id = $3)`, t.RequestID, t.SystemID, t.ID).Scan(&seen); err != nil {
		return err
	}
	if seen > 0 {
		return conflict("Vowtro found %s in %s, so say what was deleted", plural(seen, "record"), system)
	}
	res.found = &seen
	res.summary = system + ": " + actor.Name + " looked and found nothing"
	return nil
}

// confirm finishes a step that someone else did. A deletion only counts once Vowtro finds nothing any more, where it can look.
// A person may confirm while the system is out of reach, and answers for it by name. A key cannot, so it has to try again.
func (c *Core) confirm(ctx context.Context, actor Actor, t taskRow, res result, byKey bool) error {
	if t.Action != "delete" || t.SubjectEnc == nil {
		return c.finishTask(ctx, actor, t, res, nil)
	}
	s, err := c.openSubject(t.SubjectEnc)
	if err != nil {
		return err
	}
	sys, err := c.loadSystem(ctx, t.SystemID)
	if err != nil {
		return err
	}
	conn, err := c.connect(sys)
	if errors.Is(err, connector.ErrUnsupported) || connector.OnlyAsks(sys.Kind) || s.Get(sys.Identity) == "" {
		return c.finishTask(ctx, actor, t, res, nil)
	}
	left := 0
	if err == nil {
		look, cancel := context.WithTimeout(ctx, checkTime)
		defer cancel()
		left, err = conn.Find(look, connector.Call{ID: t.ID, Subject: s})
	}
	switch {
	case errors.Is(err, connector.ErrUnsupported):
	case err != nil && byKey:
		return conflict("Vowtro cannot reach %s to check this. Try again later", sys.Name)
	case err != nil:
		// Someone may be confirming by hand exactly because the system is out of reach. The later checks still look.
		res.detail += " (Vowtro could not look for itself: " + scrub(err.Error(), s) + ")"
	case left > 0:
		return conflict("%s still has %s about this person. Delete them there, then confirm again", sys.Name, plural(left, "record"))
	default:
		res.summary += ", then checked: nothing left"
	}
	return c.finishTask(ctx, actor, t, res, func(tx pgx.Tx) error { return c.remember(ctx, tx, t.RequestID, sys, s) })
}

// ConfirmAsked records that a service did what a message asked for, or what the team does itself. An API key may do
// this, because a person approved the step first.
func (c *Core) ConfirmAsked(ctx context.Context, actor Actor, id string, in Confirmation) error {
	note := strings.TrimSpace(in.Note)
	if len(note) > 500 {
		return invalid("the note is too long")
	}
	t, err := c.loadTask(ctx, id)
	if err != nil {
		return known(err, "")
	}
	sys, err := c.loadSystem(ctx, t.SystemID)
	if err != nil {
		return err
	}
	asked := connector.OnlyAsks(sys.Kind) && (t.Action == "stop" || t.Action == "delete")
	ours := !connector.OnlyAsks(sys.Kind) && sys.Kind != "manual" && !sys.AllowDelete && t.Action == "delete"
	if !asked && !ours {
		return conflict("a key can only confirm a step that was asked for with a message, or a deletion that Vowtro can check")
	}
	if t.Status == "done" {
		return nil
	}
	// The service can be faster than Vowtro, which may still be noting that the message was sent.
	if !strings.Contains("pending failed needs_person", t.Status) || ours && t.Status == "pending" {
		return conflict("this step does not need confirming")
	}
	if note == "" {
		note = "Confirmed by the service that read the message."
		if ours {
			note = "Confirmed by the service that deletes there."
		}
	}
	res := result{status: "done", detail: note, summary: fmt.Sprintf("%s: %s confirmed the %s", sys.Name, actor.Name, stepName(t.Action))}
	if in.Nothing {
		if err := c.heldNothing(ctx, actor, t, sys.Name, &res); err != nil {
			return err
		}
	}
	return c.confirm(ctx, actor, t, res, true)
}

func stepName(action string) string {
	if action == "recheck_use" {
		return "check of use"
	}
	return action
}

type restorePayload struct {
	SystemID string `json:"system_id"`
	Actor    string `json:"actor"`
}

// ReportRestore checks a system for deleted people after a backup was restored.
func (c *Core) ReportRestore(ctx context.Context, actor Actor, systemID string) error {
	sys, err := c.loadSystem(ctx, systemID)
	if err != nil {
		return err
	}
	conn, err := c.connect(sys)
	if err != nil && !errors.Is(err, connector.ErrUnsupported) {
		return err
	}
	if _, ok := conn.(connector.Matcher); !ok {
		return invalid("%s cannot be checked automatically after a restore; use a database or webhook connection", sys.Name)
	}
	return c.tx(ctx, func(c *Core, tx pgx.Tx) error {
		if err := c.record(ctx, tx, actor, "", "restore.reported", sys.Name+": a backup was restored, checking for deleted people", nil); err != nil {
			return err
		}
		return enqueue(ctx, tx, jobRestore, restorePayload{systemID, actor.Name}, time.Now())
	})
}

func (c *Core) runRestoreCheck(ctx context.Context, payload json.RawMessage) error {
	var p restorePayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return err
	}
	sys, err := c.loadSystem(ctx, p.SystemID)
	if err != nil {
		return err
	}
	rows, err := c.db.Query(ctx, `select match_hash from suppressions where system_id = $1`, sys.ID)
	if err != nil {
		return err
	}
	hashes, err := pgx.CollectRows(rows, pgx.RowTo[[]byte])
	if err != nil {
		return err
	}
	var back []Subject
	if len(hashes) > 0 {
		conn, err := c.connect(sys)
		if err != nil {
			return err
		}
		key, err := c.keys.Open("match-key", sys.MatchKeyEnc)
		if err != nil {
			return err
		}
		if back, err = conn.(connector.Matcher).Match(ctx, key, hashes); err != nil {
			return err
		}
	}
	known := map[string]bool{}
	for _, h := range hashes {
		known[string(h)] = true
	}
	return c.tx(ctx, func(c *Core, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `select pg_advisory_xact_lock(7361003)`); err != nil {
			return err
		}
		opened := 0
		for _, s := range back {
			// Check again here, so a webhook cannot open a request for someone who was never deleted.
			hash, err := c.matchHash(sys, s)
			if err != nil {
				return err
			}
			if !known[string(hash)] {
				continue
			}
			isNew, err := c.openRestored(ctx, tx, sys, s)
			if err != nil {
				return err
			}
			if isNew {
				opened++
			}
		}
		return c.record(ctx, tx, System, "", "restore.checked",
			fmt.Sprintf("%s: checked for %s after the restore, %d back", sys.Name, plural(len(hashes), "deleted identifier"), opened), nil)
	})
}

func (c *Core) openRestored(ctx context.Context, tx pgx.Tx, sys openSystem, s Subject) (bool, error) {
	hashes := c.subjectHashes(s)
	due, err := c.dueAt(ctx, tx)
	if err != nil {
		return false, err
	}
	var id string
	err = tx.QueryRow(ctx, `insert into requests (kind, status, source, subject_enc, subject_hashes, subject_label, due_at, verified_note, verified_at)
		select 'erasure', 'working', 'restore', $1, $2, $3, $4, 'Deleted before; returned after a restore', now()
		where not exists (select from requests r join tasks t on t.request_id = r.id and t.system_id = $5
			where r.subject_hashes && $2 and r.status not in ('completed', 'closed'))
		returning id::text`, c.sealSubject(s), hashes, mask(s), due, sys.ID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if err := c.record(ctx, tx, System, id, "data.returned", sys.Name+": "+mask(s)+" is back after a restore", nil); err != nil {
		return false, err
	}
	r, err := getRequest(ctx, tx, id)
	if err != nil {
		return false, err
	}
	return true, c.addTasks(ctx, tx, r, "preview", "", time.Now(), `select $7::uuid`, sys.ID)
}

func (c *Core) failRestoreCheck(ctx context.Context, payload json.RawMessage, cause error) error {
	var p restorePayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return err
	}
	sys, err := c.loadSystem(ctx, p.SystemID)
	if err != nil {
		return err
	}
	what := "the check after the restore failed; report the restore again"
	if errors.Is(cause, connector.ErrUnsupported) {
		what = "it cannot be searched for deleted people after a restore, so look by hand"
	}
	return c.tx(ctx, func(c *Core, tx pgx.Tx) error {
		return c.record(ctx, tx, System, "", "restore.failed", sys.Name+": "+what, nil)
	})
}
