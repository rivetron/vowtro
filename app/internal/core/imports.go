package core

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

const importLimit = 5000

type ImportInput struct {
	// CSV is the file as text. Its first line names the columns.
	CSV string `json:"csv"`
	// Save is false for a first look at what would happen.
	Save bool `json:"save"`
	// SendNotice emails the privacy notice to people whose consent has no proof.
	SendNotice bool   `json:"send_notice"`
	Language   string `json:"language"`
}

type Imported struct {
	Rows    int `json:"rows"`
	Added   int `json:"added"`
	Already int `json:"already"`
	// Refused counts people who said no or took it back here. The list does not overrule them.
	Refused int `json:"refused"`
	NoProof int `json:"no_proof"`
	Notices int `json:"notices"`
	// Problems lists the first lines that cannot be used, and Bad counts them all.
	Bad      int      `json:"bad"`
	Problems []string `json:"problems"`
}

type importRow struct {
	subject               Subject
	purpose, notice, note string
	at                    *time.Time
}

// readImport reads the file. A line it cannot use becomes a problem, not an error.
func readImport(text string, purposes []Purpose, out *Imported) ([]importRow, error) {
	text = strings.TrimPrefix(text, "\ufeff")
	first, _, _ := strings.Cut(text, "\n")
	r := csv.NewReader(strings.NewReader(text))
	r.FieldsPerRecord, r.TrimLeadingSpace = -1, true
	// Spreadsheets in many countries separate with something else.
	for _, sep := range ";\t" {
		if !strings.Contains(first, ",") && strings.ContainsRune(first, sep) {
			r.Comma = sep
		}
	}
	header, err := r.Read()
	if err != nil {
		return nil, invalid("this is not a CSV file")
	}
	at := map[string]int{}
	for i, name := range header {
		name = strings.ReplaceAll(strings.ToLower(strings.TrimSpace(name)), " ", "_")
		if !slices.Contains([]string{"email", "phone", "external_id", "purpose", "agreed_at", "notice", "how"}, name) {
			return nil, invalid("the column %q is unknown; use email, phone, external_id, purpose, agreed_at, notice and how", name)
		}
		at[name] = i
	}
	if _, ok := at["purpose"]; !ok {
		return nil, invalid("the file needs a column called purpose")
	}
	var rows []importRow
	for {
		line, err := r.Read()
		if errors.Is(err, io.EOF) {
			return rows, nil
		}
		if err != nil {
			return nil, invalid("the file cannot be read: %s", err)
		}
		if out.Rows++; out.Rows > importLimit {
			return nil, invalid("import %d lines at a time", importLimit)
		}
		get := func(name string) string {
			if i, ok := at[name]; ok && i < len(line) {
				return strings.TrimSpace(line[i])
			}
			return ""
		}
		number, _ := r.FieldPos(0)
		row, err := importLine(get, purposes)
		if err != nil {
			if out.Bad++; len(out.Problems) < 20 {
				out.Problems = append(out.Problems, fmt.Sprintf("Line %d: %s", number, err))
			}
			continue
		}
		rows = append(rows, row)
	}
}

func importLine(get func(string) string, purposes []Purpose) (importRow, error) {
	row := importRow{notice: get("notice"), note: get("how")}
	s, err := checkSubject(Subject{Email: get("email"), Phone: get("phone"), ExternalID: get("external_id")})
	if err != nil {
		return row, err
	}
	row.subject = s
	name := get("purpose")
	i := slices.IndexFunc(purposes, func(p Purpose) bool { return p.Key == name || strings.EqualFold(p.Name, name) })
	if i < 0 {
		return row, invalid("there is no purpose called %q", string([]rune(name)[:min(60, len([]rune(name)))]))
	}
	row.purpose = purposes[i].Key
	if len(row.notice) > 100 || len(row.note) > 300 {
		return row, invalid("the text under notice or how is too long")
	}
	if day := get("agreed_at"); day != "" {
		t, err := time.Parse(time.DateOnly, day)
		if err != nil {
			t, err = time.Parse(time.RFC3339, day)
		}
		if err != nil || t.After(time.Now()) || t.Year() < 1990 {
			return row, invalid("write the day someone agreed as 2025-12-31")
		}
		row.at = &t
	}
	return row, nil
}

var errOnlyLooking = errors.New("only looking")

// ImportConsents takes over consents from before Vowtro. What has no proof stays marked that way.
func (c *Core) ImportConsents(ctx context.Context, actor Actor, in ImportInput) (Imported, error) {
	out := Imported{Problems: []string{}}
	purposes, err := c.ListPurposes(ctx)
	if err != nil {
		return out, err
	}
	rows, err := readImport(in.CSV, purposes, &out)
	if err != nil {
		return out, err
	}
	if len(rows) == 0 && len(out.Problems) == 0 {
		return out, invalid("the file has no lines under its first one")
	}
	if in.SendNotice {
		if c.cfg.SMTPAddr == "" {
			return out, errNoMail
		}
		if err := c.readyToWrite(ctx); err != nil {
			return out, err
		}
	}
	ids := map[string]string{}
	for _, p := range purposes {
		ids[p.Key] = p.ID
	}
	err = c.tx(ctx, func(c *Core, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `select pg_advisory_xact_lock(7361003)`); err != nil {
			return err
		}
		var toTell []Subject
		for _, row := range rows {
			proven, err := c.importOne(ctx, tx, actor, row, ids[row.purpose], &out)
			if err != nil {
				return err
			}
			if !proven && in.SendNotice && row.subject.Email != "" && !slices.Contains(toTell, row.subject) {
				toTell = append(toTell, row.subject)
			}
		}
		for _, s := range toTell {
			uses, err := c.unproven(ctx, tx, s)
			if err != nil {
				return err
			}
			if len(uses) == 0 {
				continue
			}
			if err := c.ask(ctx, tx, actor, "notice", s, uses, in.Language); err != nil {
				return err
			}
			out.Notices++
		}
		if !in.Save {
			return errOnlyLooking
		}
		return c.record(ctx, tx, actor, "", "consent.imported", plural(out.Added, "consent")+" imported from an older list",
			map[string]any{"counts": out})
	})
	if errors.Is(err, errOnlyLooking) {
		err = nil
	}
	return out, err
}

// importOne adds one consent unless the person already has an answer here. It says whether there is proof.
func (c *Core) importOne(ctx context.Context, tx pgx.Tx, actor Actor, row importRow, purposeID string, out *Imported) (bool, error) {
	hashes := c.subjectHashes(row.subject)
	var active, refused bool
	if err := tx.QueryRow(ctx, `select exists (select from consents where subject_hashes && $1 and purpose_id = $2 and withdrawn_at is null),
		`+saidNo("$2::uuid")+` or exists (select from requests where subject_hashes && $1 and kind = 'erasure' and verified_at is not null)`,
		hashes, purposeID).Scan(&active, &refused); err != nil {
		return false, err
	}
	switch {
	case active:
		out.Already++
		return true, nil
	case refused:
		out.Refused++
		return true, nil
	}
	// Proof takes all three: when, how, and which notice.
	proven := row.at != nil && row.note != "" && row.notice != ""
	source, confirmed := "Older list, from "+actor.Name, ""
	if row.at == nil {
		source = "Older list without a day, from " + actor.Name
	}
	if proven {
		confirmed = row.note
	} else {
		out.NoProof++
	}
	out.Added++
	_, err := tx.Exec(ctx, `insert into consents (subject_hashes, subject_label, purpose_id, notice_version, source, channel, confirmed, granted_at)
		values ($1, $2, $3, $4, $5, 'import', $6, coalesce($7, now()))`, hashes, mask(row.subject), purposeID, row.notice, source, confirmed, row.at)
	return proven, err
}
