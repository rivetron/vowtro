package main

import (
	"cmp"
	"context"
	"encoding/json"
	"net/url"
	"os"
	"slices"
	"time"

	"github.com/rivetron/vowtro/internal/core"
	"github.com/rivetron/vowtro/internal/store"
)

type past struct {
	kind, email, message, outcome string
	// Days ago. An ended of -1 means it is still open.
	opened, ended int
}

var pasts = []past{
	{"correction", "leela@example.com", "My surname is spelt with one t.", "Name corrected in the shop and the email tool", 29, 28},
	{"access", "imran@example.com", "What do you know about me?", "Sent a copy by email", 27, 24},
	{"grievance", "tara@example.com", "I still get offers.", "Apologised and explained what was fixed", 26, 24},
	{"access", "dev@example.com", "", "Sent a copy by email", 24, 21},
	{"correction", "mina@example.com", "I moved to Jaipur.", "", 23, -1},
	{"access", "omar@example.com", "", "Sent a copy by email", 21, 17},
	{"access", "rhea@example.com", "", "Sent a copy by email", 21, 19},
	{"correction", "sana@example.com", "Wrong phone number.", "Phone number corrected", 18, 17},
	{"grievance", "gita@example.com", "Nobody answered my email.", "Called back the same day", 16, 16},
	{"access", "yash@example.com", "", "Sent a copy by email", 14, 10},
	{"grievance", "uma@example.com", "Why do you keep my address?", "", 13, -1},
	{"correction", "bala@example.com", "", "Address corrected", 11, 10},
	{"access", "hari@example.com", "", "Sent a copy by email", 9, 6},
	{"access", "jaya@example.com", "", "Sent a copy by email", 9, 5},
	{"correction", "priya@example.com", "", "Name corrected", 6, 5},
	{"access", "vikram@example.com", "", "Sent a copy by email", 4, 2},
	{"erasure", "lata@example.com", "Please delete my account.", "", 3, -1},
}

var kindName = map[string]string{"access": "Access", "correction": "Correction", "grievance": "Grievance", "erasure": "Deletion"}

// history gives the demo a month behind it, so its charts and deadlines have something to show. It has
// to run first: evidence is a chain, and these entries are older than all the others.
func history(ctx context.Context) error {
	u, err := url.Parse(os.Getenv("DEMO_DATABASE_URL"))
	if err != nil {
		return err
	}
	u.Path = "/vowtro"
	db, err := store.Open(ctx, u.String())
	if err != nil {
		return err
	}
	defer db.Close()
	keys, err := demoKeys()
	if err != nil {
		return err
	}
	const staff = "Mira Admin"
	noon := time.Now().UTC().Truncate(24 * time.Hour).Add(6 * time.Hour)
	entries := []core.Evidence{}
	note := func(id, actor, kind, summary string, at time.Time, data map[string]any) {
		b, _ := json.Marshal(data)
		entries = append(entries, core.Evidence{At: at, RequestID: &id, Actor: actor, Type: kind, Summary: summary, Data: b})
	}
	for i, p := range pasts {
		start := noon.AddDate(0, 0, -p.opened).Add(time.Duration(i*17) * time.Minute)
		status, how, checked, ended := "in_review", "Signed in to the shop", new(start.Add(2*time.Hour)), (*time.Time)(nil)
		subject, message := keys.Seal("subject", []byte(`{"email":"`+p.email+`"}`)), keys.Seal("message", []byte(p.message))
		switch {
		case p.ended >= 0:
			// The person's details are wiped when a request ends.
			status, subject, message = "completed", nil, nil
			ended = new(noon.AddDate(0, 0, -p.ended).Add(time.Duration(4*60+i*11) * time.Minute))
		case p.kind == "erasure":
			status, how, checked = "received", "", nil
		}
		label := p.email[:1] + "***@example.com"
		var id string
		if err := db.QueryRow(ctx, `insert into requests (kind, status, source, subject_enc, message_enc, subject_hashes, subject_label,
			verified_note, verified_at, due_at, due_alerted, outcome, closed_at, created_at)
			values ($1, $2, 'public', $3, $4, '{}', $5, $6, $7, $8, true, $9, $10, $11) returning id::text`,
			p.kind, status, subject, message, label, how, checked, start.AddDate(0, 0, 30), p.outcome, ended, start).Scan(&id); err != nil {
			return err
		}
		note(id, "Request form", "request.received", kindName[p.kind]+" request received for "+label, start, map[string]any{"source": "public"})
		if checked != nil {
			note(id, staff, "request.verified", "Identity check recorded", *checked, map[string]any{"how": how})
		}
		if ended != nil {
			note(id, staff, "request.completed", p.outcome, *ended, map[string]any{})
		}
	}
	slices.SortStableFunc(entries, func(a, b core.Evidence) int { return cmp.Compare(a.At.UnixNano(), b.At.UnixNano()) })
	previous := ""
	for i, e := range entries {
		e.Seq, e.PrevHash = int64(i+1), previous
		e.Hash = keys.EvidenceHash(e.Seq, e.Content())
		previous = e.Hash
		if _, err := db.Exec(ctx, `insert into evidence (seq, at, request_id, actor, type, summary, data, prev_hash, hash)
			values ($1, $2, $3, $4, $5, $6, $7, $8, $9)`, e.Seq, e.At, e.RequestID, e.Actor, e.Type, e.Summary, string(e.Data), e.PrevHash, e.Hash); err != nil {
			return err
		}
	}
	return nil
}
