// Part of the commercial edition of Vowtro, not under the AGPL: see LICENSING.md.

//go:build ee

package core

import (
	"context"
	"time"
)

// PersonCard is what a customer's own platform shows next to one of its contacts (VTO-02.14).
type PersonCard struct {
	Person   string          `json:"person"`
	Uses     []PersonUse     `json:"uses"`
	Requests []PersonRequest `json:"requests"`
}

type PersonUse struct {
	Name string `json:"name" db:"name"`
	// State is agreed, withdrawn, stopped, never (nobody asked, or they did not answer), or other for a use that does not
	// rest on consent.
	State string     `json:"state" db:"state"`
	At    *time.Time `json:"at" db:"at"`
}

type PersonRequest struct {
	ID        string     `json:"id" db:"id"`
	Ref       string     `json:"ref" db:"ref"`
	Kind      string     `json:"kind" db:"kind"`
	Status    string     `json:"status" db:"status"`
	DueAt     time.Time  `json:"due_at" db:"due_at"`
	CreatedAt time.Time  `json:"created_at" db:"created_at"`
	ClosedAt  *time.Time `json:"closed_at" db:"closed_at"`
}

const panelPersonLabel = "panel-person"

// GetPersonCard answers for the person that the platform's server named when it opened the panel.
func (c *Core) GetPersonCard(ctx context.Context, s PanelSession) (PersonCard, error) {
	b, err := c.keys.Open(panelPersonLabel, s.PersonEnc)
	if err != nil {
		return PersonCard{}, err
	}
	who, err := readSubject(b)
	if err != nil {
		return PersonCard{}, err
	}
	out, hashes := PersonCard{Person: mask(who)}, c.subjectHashes(who)
	// A limit on use or an objection counts from the moment it was checked, and until they agree again. A request that was
	// closed without an answer stops nothing.
	if out.Uses, err = many[PersonUse](ctx, c.db, `select p.name,
			case when stopped.at is not null and stopped.at > coalesce(agreed.at, '-infinity') then 'stopped'
				when agreed.at is not null then 'agreed' when withdrawn.at is not null then 'withdrawn'
				when p.legal_basis in ('', 'consent') then 'never' else 'other' end as state,
			case when stopped.at > coalesce(agreed.at, '-infinity') then stopped.at else coalesce(agreed.at, withdrawn.at) end as at
		from purposes p
		cross join lateral (select max(granted_at) as at from consents c where c.subject_hashes && $1 and c.purpose_id = p.id and c.withdrawn_at is null) agreed
		cross join lateral (select max(withdrawn_at) as at from consents c where c.subject_hashes && $1 and c.purpose_id = p.id) withdrawn
		cross join lateral (select max(verified_at) as at from requests r where r.subject_hashes && $1 and p.id = any(r.purpose_ids)
			and r.kind in ('restriction', 'objection') and r.status <> 'closed') stopped
		order by p.name`, hashes); err != nil {
		return out, err
	}
	out.Requests, err = many[PersonRequest](ctx, c.db, `select id::text, ref, kind, status, due_at, created_at, closed_at from requests
		where subject_hashes && $1 order by closed_at is null desc, created_at desc limit 5`, hashes)
	return out, err
}
