package core

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/rivetron/vowtro/internal/connector"
	"github.com/rivetron/vowtro/internal/crypt"
)

// Events other systems can subscribe to. None of them carries personal data.
var Events = []string{
	"request.received", "request.needs_review", "request.needs_approval", "request.due_soon", "request.completed", "request.closed",
	"task.failed", "task.needs_person", "data.returned", "use.resumed", "consent.granted", "consent.withdrawn",
	"incident.opened", "incident.due_soon", "control.failed", "system.failing", "system.working", "backup.failed",
	"evidence.stamped", evidenceEvent,
}

// evidenceEvent carries each entry of the evidence as it is made. It is for systems that keep logs, not for a chat.
const evidenceEvent = "evidence.added"

// EventNames says each event the way a person would, in a list to choose from.
var EventNames = map[string]string{
	"request.received":       "A request comes in",
	"request.needs_review":   "A request needs an answer",
	"request.needs_approval": "A request is ready for approval",
	"request.due_soon":       "A request is due within a week",
	"request.completed":      "A request is completed",
	"request.closed":         "A request is closed",
	"task.failed":            "A step fails",
	"task.needs_person":      "A step has to be done by hand",
	"data.returned":          "Deleted data comes back",
	"use.resumed":            "Stopped use starts again",
	"consent.granted":        "Someone gives consent (can be many)",
	"consent.withdrawn":      "Someone withdraws consent (can be many)",
	"incident.opened":        "A data incident is reported",
	"incident.due_soon":      "An incident report is due within a day",
	"control.failed":         "A control stops working",
	"system.failing":         "A system cannot be reached",
	"system.working":         "A system works again",
	"backup.failed":          "A backup of Vowtro fails",
	"evidence.stamped":       "An outside service stamps the evidence",
	evidenceEvent:            "An entry is added to the evidence (many)",
}

// emailed maps the events worth an email to its subject line.
var emailed = map[string]string{
	"request.received":       "New request %s needs an identity check",
	"request.needs_review":   "Request %s needs an answer",
	"request.needs_approval": "Request %s is ready for your approval",
	"request.due_soon":       "Request %s is due soon",
	"task.failed":            "A step failed in request %s",
	"task.needs_person":      "Request %s has a step to do by hand",
	"data.returned":          "Deleted data came back in request %s",
	"use.resumed":            "Stopped use started again in request %s",
}

// Endpoint is a place Vowtro tells about events: a webhook, or one of TeamTools. For a tool, URL is only the host.
type Endpoint struct {
	ID         string   `json:"id" db:"id"`
	Kind       string   `json:"kind" db:"kind"`
	Name       string   `json:"name" db:"name"`
	URL        string   `json:"url" db:"url"`
	Events     []string `json:"events" db:"events"`
	Enabled    bool     `json:"enabled" db:"enabled"`
	LastStatus string   `json:"last_status" db:"last_status"`
}

const endpointColumns = `id::text, kind, name, url, events, enabled, last_status`

func (c *Core) ListEndpoints(ctx context.Context) ([]Endpoint, error) {
	return many[Endpoint](ctx, c.db, `select `+endpointColumns+` from event_endpoints order by created_at`)
}

// AddEndpoint returns the signing secret once.
func (c *Core) AddEndpoint(ctx context.Context, actor Actor, url string, events []string) (string, Endpoint, error) {
	if err := connector.CheckTarget(url, c.cfg.AllowPrivateNetworks); err != nil {
		return "", Endpoint{}, invalid("the address %s", err)
	}
	secret := crypt.Token("whsec_")
	out, err := c.addEndpoint(ctx, actor, Endpoint{Kind: webhookKind, URL: url, Events: events}, []byte(secret), "Event webhook added")
	return secret, out, err
}

const webhookKind = "webhook"

func (c *Core) addEndpoint(ctx context.Context, actor Actor, e Endpoint, secret []byte, summary string) (Endpoint, error) {
	var out Endpoint
	if len(e.Events) == 0 {
		return out, invalid("choose at least one event")
	}
	for _, name := range e.Events {
		if !slices.Contains(Events, name) {
			return out, invalid("unknown event %q", name)
		}
	}
	err := c.tx(ctx, func(c *Core, tx pgx.Tx) (err error) {
		out, err = one[Endpoint](ctx, tx, `insert into event_endpoints (kind, name, url, events, secret_enc) values ($1, $2, $3, $4, $5) returning `+endpointColumns,
			e.Kind, e.Name, e.URL, e.Events, c.keys.Seal("endpoint", secret))
		if err != nil {
			return err
		}
		return c.record(ctx, tx, actor, "", "endpoint.added", summary, nil)
	})
	return out, err
}

func (c *Core) RemoveEndpoint(ctx context.Context, actor Actor, id string) error {
	return c.tx(ctx, func(c *Core, tx pgx.Tx) error {
		var kind string
		if err := tx.QueryRow(ctx, `delete from event_endpoints where id = $1 returning kind`, id).Scan(&kind); err != nil {
			return known(err, "")
		}
		what := "Event webhook removed"
		if kind != webhookKind {
			what = cmp.Or(toolName(kind), "A team tool") + " disconnected"
		}
		return c.record(ctx, tx, actor, "", "endpoint.removed", what, nil)
	})
}

type eventPayload struct {
	EndpointID string         `json:"endpoint_id"`
	Body       map[string]any `json:"body"`
}

// emit queues an event for every endpoint that wants it, in the caller's transaction.
func (c *Core) emit(ctx context.Context, tx pgx.Tx, event string, data map[string]any) error {
	rows, err := tx.Query(ctx, `select id::text from event_endpoints where enabled and $1 = any(events)`, event)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := enqueue(ctx, tx, jobEvent, eventPayload{id, eventBody(event, data)}, time.Now()); err != nil {
			return err
		}
	}
	return nil
}

// notify tells subscribed systems and, for things a person must act on, the approvers.
func (c *Core) notify(ctx context.Context, tx pgx.Tx, event, requestID string) error {
	return c.notifyAs(ctx, tx, event, requestID, emailed[event], "")
}

// notifyStep also says which system it is about, because a request can have the same step in several.
func (c *Core) notifyStep(ctx context.Context, tx pgx.Tx, event, requestID, system string) error {
	return c.notifyAs(ctx, tx, event, requestID, emailed[event], system)
}

// notifyAs uses another subject line. Without one, only systems hear about it.
func (c *Core) notifyAs(ctx context.Context, tx pgx.Tx, event, requestID, subject, system string) error {
	r, err := getRequest(ctx, tx, requestID)
	if err != nil {
		return err
	}
	data := map[string]any{"request_id": r.ID, "ref": r.Ref, "kind": r.Kind, "status": r.Status}
	if system != "" {
		data["system"] = system
	}
	if err := c.emit(ctx, tx, event, data); err != nil {
		return err
	}
	if subject == "" {
		return nil
	}
	return c.email(ctx, tx, fmt.Sprintf(subject, r.Ref), "/requests/"+r.ID)
}

// announce tells subscribed systems and the approvers about something that is not a request.
func (c *Core) announce(ctx context.Context, tx pgx.Tx, event, subject, page string, data map[string]any) error {
	if err := c.emit(ctx, tx, event, data); err != nil {
		return err
	}
	return c.email(ctx, tx, subject, page)
}

// email queues one message for everyone who can approve. The subject says it all, next to a link.
func (c *Core) email(ctx context.Context, tx pgx.Tx, subject, page string) error {
	if c.cfg.SMTPAddr == "" {
		return nil
	}
	rows, err := tx.Query(ctx, `select email from users where role in ('admin', 'approver') and not disabled`)
	if err != nil {
		return err
	}
	people, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	for _, to := range people {
		if err := enqueue(ctx, tx, jobEmail, emailPayload{To: to, Subject: subject, Link: c.cfg.BaseURL + page}, time.Now()); err != nil {
			return err
		}
	}
	return nil
}

func (c *Core) sendEvent(ctx context.Context, payload json.RawMessage) error {
	var p eventPayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return err
	}
	switch err := c.callEndpoint(ctx, p.EndpointID, p.Body); err {
	case ErrNotFound:
		return nil
	case errToolsNotInPlan:
		// Trying again would not help. Email still goes out.
		_, err := c.db.Exec(ctx, `update event_endpoints set last_status = 'Paused: not in your plan' where id = $1`, p.EndpointID)
		return err
	default:
		return err
	}
}

func (c *Core) callEndpoint(ctx context.Context, id string, data map[string]any) error {
	var kind, url string
	var sealed []byte
	if err := c.db.QueryRow(ctx, `select kind, url, secret_enc from event_endpoints where id = $1 and enabled`, id).Scan(&kind, &url, &sealed); err != nil {
		return known(err, "")
	}
	secret, err := c.keys.Open("endpoint", sealed)
	if err != nil {
		return err
	}
	if kind != webhookKind {
		if err := c.callTeamTool(ctx, kind, secret, data); err != nil {
			return err
		}
	} else {
		body, err := json.Marshal(data)
		if err != nil {
			return err
		}
		if _, err := connector.Post(ctx, c.http, url, string(secret), body); err != nil {
			return err
		}
	}
	_, err = c.db.Exec(ctx, `update event_endpoints set last_status = 'Delivered' where id = $1`, id)
	return err
}

// TestEndpoint sends an event called "test" at once, so whoever is building the other side sees what happens.
func (c *Core) TestEndpoint(ctx context.Context, id string) error {
	err := c.callEndpoint(ctx, id, eventBody("test", map[string]any{}))
	if _, ours := errors.AsType[*Error](err); err == nil || ours {
		return err
	}
	return &Error{Status: 502, Message: "it did not arrive: " + err.Error()}
}

func eventBody(event string, data map[string]any) map[string]any {
	return map[string]any{"id": crypt.Token("evt_"), "event": event, "at": time.Now().UTC().Format(time.RFC3339), "data": data}
}

func (c *Core) failEvent(ctx context.Context, payload json.RawMessage, cause error) error {
	var p eventPayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return err
	}
	_, err := c.db.Exec(ctx, `update event_endpoints set last_status = $2 where id = $1`, p.EndpointID, "Failed: "+cause.Error())
	return err
}

type emailPayload struct {
	To      string `json:"to"`
	Subject string `json:"subject"`
	Link    string `json:"link"`
}

func (c *Core) sendEmail(_ context.Context, payload json.RawMessage) error {
	var p emailPayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return err
	}
	return c.deliver("", personMail{To: p.To, Subject: p.Subject, Body: []string{p.Subject + ".", "Open it here: " + p.Link}})
}

// alertDue warns once, seven days before a request is due and a day before a breach report is.
func (c *Core) alertDue(ctx context.Context, _ json.RawMessage) error {
	if err := c.alertIncidents(ctx); err != nil {
		return err
	}
	return c.tx(ctx, func(c *Core, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `update requests set due_alerted = true
			where status not in ('completed', 'closed', 'monitoring') and not due_alerted and due_at < now() + interval '7 days' returning id::text`)
		if err != nil {
			return err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		for _, id := range ids {
			if err := c.notify(ctx, tx, "request.due_soon", id); err != nil {
				return err
			}
		}
		return nil
	})
}
