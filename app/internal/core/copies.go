package core

import (
	"bytes"
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5"

	"github.com/rivetron/vowtro/internal/connector"
	"github.com/rivetron/vowtro/internal/crypt"
)

// Someone who asks to see their data gets one file. Vowtro gathers it, a person checks it, and it is handed over only
// after a second look at who is asking: whoever reads their email must not get everything else with it.

const (
	copyLabel = "copy"
	fileLabel = "person-file"
	fileAge   = 14 * 24 * time.Hour
	codeTries = 10
	// maxCopy is what one system may add. More than that is not something a person can check.
	maxCopy = 16 << 20
)

// copyKinds are the requests that end with a file.
var copyKinds = []string{"access", "portability"}

// secretWords are column names that open an account instead of describing a person. Such a value is of no use to them,
// and dangerous in a file.
var secretWords = []string{"password", "passwd", "pwd", "passcode", "passphrase", "secret", "token", "jwt", "otp", "totp", "cvv", "cvc", "salt", "apikey", "credential", "credentials"}

var secretPairs = []string{"api key", "private key", "access key", "secret key", "session id", "session key", "session tokens", "auth tokens", "recovery code", "recovery codes",
	"backup code", "backup codes", "security answer"}

func looksSecret(column string) bool {
	// passwordHash, password_hash and "Password hash" are all the same.
	var b strings.Builder
	var last rune
	for _, r := range column {
		if unicode.IsUpper(r) && unicode.IsLower(last) {
			b.WriteByte(' ')
		}
		if last = r; !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			r = ' '
		}
		b.WriteRune(unicode.ToLower(r))
	}
	words := strings.Fields(b.String())
	if slices.ContainsFunc(words, func(w string) bool { return slices.Contains(secretWords, w) || strings.Contains(w, "password") }) {
		return true
	}
	all := " " + strings.Join(words, " ") + " "
	return slices.ContainsFunc(secretPairs, func(p string) bool { return strings.Contains(all, " "+p+" ") })
}

// secretPair finds the value that belongs to a secret key, as in a store of keys and values or in {"meta_key": "session_tokens",
// "meta_value": "..."}. There the column's own name says nothing.
func secretPair(all []member, m member) bool {
	at := strings.LastIndex(strings.ToLower(m.Name), "value")
	if at < 0 || at+len("value") != len(m.Name) {
		return false
	}
	for _, k := range all {
		var name string
		if strings.EqualFold(k.Name, m.Name[:at]+"key") && json.Unmarshal(k.Value, &name) == nil && looksSecret(name) {
			return true
		}
	}
	return false
}

type member struct {
	Name  string
	Value json.RawMessage
}

// members reads an object and keeps its order, which is the order of the columns.
func members(raw json.RawMessage) ([]member, bool) {
	d := json.NewDecoder(bytes.NewReader(raw))
	if t, err := d.Token(); err != nil || t != json.Delim('{') {
		return nil, false
	}
	out := []member{}
	for d.More() {
		t, err := d.Token()
		name, ok := t.(string)
		if err != nil || !ok {
			return nil, false
		}
		var v json.RawMessage
		if d.Decode(&v) != nil {
			return nil, false
		}
		out = append(out, member{name, v})
	}
	return out, true
}

func object(all []member) json.RawMessage {
	out := []byte{'{'}
	for i, m := range all {
		if i > 0 {
			out = append(out, ',')
		}
		name, _ := json.Marshal(m.Name)
		out = append(append(append(out, name...), ':'), m.Value...)
	}
	return append(out, '}')
}

// withoutSecrets drops values that look like secrets, however deep they are, and reports the names of their columns.
func withoutSecrets(raw json.RawMessage, drop func(name string)) json.RawMessage {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return json.RawMessage("null")
	}
	switch raw[0] {
	case '{':
		all, ok := members(raw)
		if !ok {
			return raw
		}
		kept := make([]member, 0, len(all))
		for _, m := range all {
			if looksSecret(m.Name) || secretPair(all, m) {
				drop(m.Name)
				continue
			}
			m.Value = withoutSecrets(m.Value, drop)
			kept = append(kept, m)
		}
		return object(kept)
	case '[':
		var all []json.RawMessage
		if json.Unmarshal(raw, &all) != nil {
			return raw
		}
		for i := range all {
			all[i] = withoutSecrets(all[i], drop)
		}
		out, _ := json.Marshal(all)
		return out
	case '"':
		// Many stores hold JSON as plain text.
		var text string
		if json.Unmarshal(raw, &text) != nil {
			return raw
		}
		if t := strings.TrimSpace(text); (strings.HasPrefix(t, "{") || strings.HasPrefix(t, "[")) && json.Valid([]byte(t)) {
			return withoutSecrets(json.RawMessage(t), drop)
		}
	}
	return raw
}

// systemCopy is what one system holds about the person.
type systemCopy struct {
	Tables []connector.Records `json:"tables"`
	// LeftOut names columns that look like secrets. Their values were never stored.
	LeftOut []string `json:"left_out"`
}

func (c *Core) copyFrom(ctx context.Context, conn connector.Connector, call connector.Call, name string) (result, error) {
	reader, ok := conn.(connector.Reader)
	if !ok {
		return result{}, connector.ErrUnsupported
	}
	read, err := reader.Read(ctx, call)
	if err != nil {
		return result{}, err
	}
	out := systemCopy{Tables: []connector.Records{}, LeftOut: []string{}}
	n := 0
	for _, t := range read {
		if len(t.Rows) == 0 {
			continue
		}
		for i := range t.Rows {
			t.Rows[i] = withoutSecrets(t.Rows[i], func(column string) {
				if full := t.Table + "." + column; !slices.Contains(out.LeftOut, full) {
					out.LeftOut = append(out.LeftOut, full)
				}
			})
		}
		n += len(t.Rows)
		out.Tables = append(out.Tables, t)
	}
	detail := ""
	if len(out.LeftOut) > 0 {
		detail = "Left out, because they look like secrets: " + strings.Join(out.LeftOut, ", ") + "."
	}
	sealed, err := c.sealCopy(out)
	if err != nil {
		return result{}, err
	}
	return result{status: "done", found: &n, copy: sealed, detail: detail, summary: name + ": " + plural(n, "record") + " copied"}, nil
}

// typedCopy takes what someone pasted from a system that Vowtro cannot read. It can be JSON or plain text.
func (c *Core) typedCopy(holds string) ([]byte, error) {
	rows := []json.RawMessage{}
	switch raw := json.RawMessage(holds); {
	case holds[0] == '[' && json.Unmarshal(raw, &rows) == nil:
	case holds[0] == '{' && json.Valid(raw):
		rows = append(rows, raw)
	default:
		text, err := json.Marshal(holds)
		if err != nil {
			return nil, err
		}
		rows = []json.RawMessage{text}
	}
	out := systemCopy{LeftOut: []string{}}
	for i := range rows {
		rows[i] = withoutSecrets(rows[i], func(column string) {
			if !slices.Contains(out.LeftOut, column) {
				out.LeftOut = append(out.LeftOut, column)
			}
		})
	}
	out.Tables = []connector.Records{{Table: "records", Rows: rows}}
	return c.sealCopy(out)
}

func (c *Core) sealCopy(s systemCopy) ([]byte, error) {
	b, err := json.Marshal(s)
	if err != nil {
		return nil, errors.New("the system answered with records that cannot be read")
	}
	if len(b) > maxCopy {
		return nil, fmt.Errorf("this person's records are larger than %d MB; copy them by hand", maxCopy>>20)
	}
	return c.keys.Seal(copyLabel, b), nil
}

// PersonFile is what the person gets. Its field names are part of the format, so that another service can read it.
type PersonFile struct {
	Company string       `json:"company"`
	Ref     string       `json:"reference"`
	MadeAt  time.Time    `json:"made_at"`
	Person  Subject      `json:"person"`
	Systems []FileSystem `json:"data"`
	// Uses, SharedWith and Agreed answer what the laws add to a copy: why, who else, and what they said yes to.
	Uses       []FileUse     `json:"used_for"`
	SharedWith []FileVendor  `json:"shared_with"`
	Agreed     []FileConsent `json:"agreed_to"`
	LeftOut    []string      `json:"left_out"`
}

type FileSystem struct {
	ID     string              `json:"-"`
	Name   string              `json:"system"`
	Tables []connector.Records `json:"tables"`
}

type FileUse struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

type FileVendor struct {
	Name string `json:"name" db:"name"`
	Data string `json:"data" db:"data_shared"`
	For  string `json:"for" db:"purpose"`
}

type FileConsent struct {
	Use   string     `json:"use" db:"use"`
	From  time.Time  `json:"from" db:"granted_at"`
	Until *time.Time `json:"until" db:"withdrawn_at"`
}

// LeaveOut names something that must not be in the file, such as another person's name or a trade secret. Without a
// column it is the whole table, and without a table the whole system.
type LeaveOut struct {
	SystemID string `json:"system_id"`
	Table    string `json:"table"`
	Column   string `json:"column"`
}

// gather puts the parts of one request together.
func (c *Core) gather(ctx context.Context, tx pgx.Tx, r Request) (PersonFile, error) {
	out := PersonFile{Ref: r.Ref, MadeAt: time.Now().UTC().Truncate(time.Second), Systems: []FileSystem{}, Uses: []FileUse{}, LeftOut: []string{}}
	theme, err := c.GetTheme(ctx)
	if err != nil {
		return out, err
	}
	out.Company = theme.Name
	if out.Person, err = c.subjectOf(ctx, tx, r.ID); err != nil {
		return out, err
	}
	type part struct {
		ID   string `db:"id"`
		Name string `db:"name"`
		Copy []byte `db:"copy_enc"`
	}
	parts, err := many[part](ctx, tx, `select s.id::text, s.name, t.copy_enc from tasks t join systems s on s.id = t.system_id
		where t.request_id = $1 and t.action = 'copy' and t.copy_enc is not null order by s.name`, r.ID)
	if err != nil {
		return out, err
	}
	holding := []string{}
	for _, p := range parts {
		b, err := c.keys.Open(copyLabel, p.Copy)
		if err != nil {
			return out, err
		}
		var s systemCopy
		if err := json.Unmarshal(b, &s); err != nil {
			return out, err
		}
		for _, name := range s.LeftOut {
			out.LeftOut = append(out.LeftOut, p.Name+": "+name)
		}
		if len(s.Tables) > 0 {
			out.Systems = append(out.Systems, FileSystem{p.ID, p.Name, s.Tables})
			holding = append(holding, p.ID)
		}
	}
	var language string
	var uses []string
	if err := tx.QueryRow(ctx, `select language, array(select distinct p.key from purposes p join system_purposes sp on sp.purpose_id = p.id
		where sp.system_id = any($2) order by p.key) from requests where id = $1`, r.ID, holding).Scan(&language, &uses); err != nil {
		return out, err
	}
	t, err := c.texts(ctx)
	if err != nil {
		return out, err
	}
	for _, u := range t.whole(mainCode(language), partFile, uses).Uses {
		out.Uses = append(out.Uses, FileUse{u.Name, u.Description})
	}
	// Vendors without a link to a use may get any of the data, so they are named too.
	if out.SharedWith, err = many[FileVendor](ctx, tx, `select name, data_shared, purpose from vendors
		where purposes = '{}' or purposes && $1 order by name`, uses); err != nil {
		return out, err
	}
	out.Agreed, err = many[FileConsent](ctx, tx, `select p.name as use, c.granted_at, c.withdrawn_at from consents c
		join purposes p on p.id = c.purpose_id join requests r on r.id = $1 where c.subject_hashes && r.subject_hashes order by c.granted_at`, r.ID)
	return out, err
}

// without takes out what a person decided to leave out.
func (f *PersonFile) without(leave []LeaveOut) error {
	for _, l := range leave {
		i := slices.IndexFunc(f.Systems, func(s FileSystem) bool { return s.ID == l.SystemID })
		if i < 0 {
			return conflict("the copy has changed; reload it and check it again")
		}
		s := &f.Systems[i]
		if l.Table == "" {
			f.LeftOut = append(f.LeftOut, s.Name)
			s.Tables = nil
			continue
		}
		n := slices.IndexFunc(s.Tables, func(t connector.Records) bool { return t.Table == l.Table })
		if n < 0 {
			return conflict("the copy has changed; reload it and check it again")
		}
		if l.Column == "" {
			f.LeftOut = append(f.LeftOut, s.Name+": "+l.Table)
			s.Tables[n].Rows = nil
			continue
		}
		f.LeftOut = append(f.LeftOut, s.Name+": "+l.Table+"."+l.Column)
		for r, row := range s.Tables[n].Rows {
			if all, ok := members(row); ok {
				s.Tables[n].Rows[r] = object(slices.DeleteFunc(all, func(m member) bool { return m.Name == l.Column }))
			}
		}
	}
	for i := range f.Systems {
		f.Systems[i].Tables = slices.DeleteFunc(f.Systems[i].Tables, func(t connector.Records) bool { return len(t.Rows) == 0 })
	}
	f.Systems = slices.DeleteFunc(f.Systems, func(s FileSystem) bool { return len(s.Tables) == 0 })
	return nil
}

// reviewed is a request whose file can be checked now.
func reviewed(ctx context.Context, tx pgx.Tx, id string) (Request, error) {
	r, err := lockRequest(ctx, tx, id)
	if err != nil {
		return r, err
	}
	if !slices.Contains(copyKinds, r.Kind) || r.Status != statusReview {
		return r, conflict("this request has no copy to look at")
	}
	return r, nil
}

// PersonCopy is what the team sees before they hand anything over.
type PersonCopy struct {
	Systems    []CopiedSystem `json:"systems"`
	Uses       []FileUse      `json:"uses"`
	SharedWith []FileVendor   `json:"shared_with"`
	Agreed     []FileConsent  `json:"agreed"`
	LeftOut    []string       `json:"left_out"`
}

type CopiedSystem struct {
	ID     string              `json:"id"`
	Name   string              `json:"name"`
	Tables []connector.Records `json:"tables"`
}

// LookAtCopy shows a person's data to someone on the team. That is noted, as it should be for any look at it.
func (c *Core) LookAtCopy(ctx context.Context, actor Actor, id string) (PersonCopy, error) {
	out := PersonCopy{Systems: []CopiedSystem{}}
	err := c.tx(ctx, func(c *Core, tx pgx.Tx) error {
		r, err := reviewed(ctx, tx, id)
		if err != nil {
			return err
		}
		f, err := c.gather(ctx, tx, r)
		if err != nil {
			return err
		}
		out.Uses, out.SharedWith, out.Agreed, out.LeftOut = f.Uses, f.SharedWith, f.Agreed, f.LeftOut
		for _, s := range f.Systems {
			out.Systems = append(out.Systems, CopiedSystem(s))
		}
		return c.record(ctx, tx, actor, id, "copy.viewed", actor.Name+" looked at the copy", nil)
	})
	return out, err
}

// GatherAgain makes a fresh copy, for a request that has waited or was opened before Vowtro made copies.
func (c *Core) GatherAgain(ctx context.Context, actor Actor, id string) error {
	return c.tx(ctx, func(c *Core, tx pgx.Tx) error {
		r, err := reviewed(ctx, tx, id)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `delete from tasks where request_id = $1 and action in ('copy', 'preview')`, id); err != nil {
			return err
		}
		if err := c.record(ctx, tx, actor, id, "copy.again", "A new copy is being gathered", nil); err != nil {
			return err
		}
		if err := c.addTasks(ctx, tx, r, "copy", "", time.Now(), `select id from systems where archived_at is null`); err != nil {
			return err
		}
		return c.advanceFrom(ctx, tx, id, statusWorking)
	})
}

// handOver checks that the file is whole and that someone looked twice at who is asking, and returns the file.
func (c *Core) handOver(ctx context.Context, tx pgx.Tx, id, check string, leave []LeaveOut) (Request, PersonFile, error) {
	var f PersonFile
	if err := required("how you checked a second time who they are", check, 500); err != nil {
		return Request{}, f, err
	}
	r, err := reviewed(ctx, tx, id)
	if err != nil {
		return r, f, err
	}
	var copies, open int
	if err := tx.QueryRow(ctx, `select count(*), count(*) filter (where status in `+openTask+`) from tasks where request_id = $1 and action = 'copy'`, id).
		Scan(&copies, &open); err != nil {
		return r, f, err
	}
	switch {
	case copies == 0:
		return r, f, conflict("gather the data first")
	case open > 0:
		return r, f, conflict("%s missing from the copy; finish the open steps first", plural(open, "system")+map[bool]string{true: " is", false: " are"}[open == 1])
	}
	if f, err = c.gather(ctx, tx, r); err != nil {
		return r, f, err
	}
	return r, f, f.without(leave)
}

func describeFile(f PersonFile) string {
	return "a copy of the data from " + plural(len(f.Systems), "system")
}

// TakeCopy gives the file to someone on the team, who hands it over in the company's own way.
func (c *Core) TakeCopy(ctx context.Context, actor Actor, id, check string, leave []LeaveOut, format string) (File, error) {
	var out File
	err := c.tx(ctx, func(c *Core, tx pgx.Tx) error {
		r, f, err := c.handOver(ctx, tx, id, check, leave)
		if err != nil {
			return err
		}
		var language string
		if err := tx.QueryRow(ctx, `select language from requests where id = $1`, r.ID).Scan(&language); err != nil {
			return err
		}
		if out, err = c.render(ctx, f, language, format); err != nil {
			return err
		}
		return c.record(ctx, tx, actor, id, "copy.taken", actor.Name+" downloaded "+describeFile(f),
			map[string]any{"second_check": check, "left_out": f.LeftOut})
	})
	return out, err
}

// Handed is what the team needs to give the person. The code is shown once.
type Handed struct {
	Code  string    `json:"code"`
	Link  string    `json:"link"`
	Until time.Time `json:"until"`
}

const codeLetters = "ABCDEFGHJKMNPQRSTUVWXYZ23456789"

func newCode() string {
	b := make([]byte, 0, 9)
	for len(b) < 9 {
		if len(b) == 4 {
			b = append(b, '-')
			continue
		}
		var r [1]byte
		rand.Read(r[:])
		// Bytes past the last whole round would favour the first letters.
		if n := int(r[0]); n < 256/len(codeLetters)*len(codeLetters) {
			b = append(b, codeLetters[n%len(codeLetters)])
		}
	}
	return string(b)
}

// codeHash forgives how someone types a code that was read to them.
func (c *Core) codeHash(id, code string) []byte {
	plain := strings.Map(func(r rune) rune {
		if r = unicode.ToUpper(r); strings.ContainsRune(codeLetters, r) {
			return r
		}
		return -1
	}, code)
	return c.keys.SubjectHash("file-code:" + id + ":" + plain)
}

func (c *Core) fileLink(id, language string) string {
	return c.linkFor(privateLink{Kind: "request", Request: id, Language: language})
}

// SendCopy puts the file where the person can get it, emails them the link and ends the request. The code goes to them
// through someone on the team, because the link alone only proves the inbox.
func (c *Core) SendCopy(ctx context.Context, actor Actor, id, check string, leave []LeaveOut, answer string) (Handed, error) {
	var out Handed
	answer, err := checkAnswer(answer)
	if err != nil {
		return out, err
	}
	err = c.tx(ctx, func(c *Core, tx pgx.Tx) error {
		r, f, err := c.handOver(ctx, tx, id, check, leave)
		if err != nil {
			return err
		}
		if !c.tells(r.Source, f.Person) {
			return errCannotTell
		}
		b, err := json.Marshal(f)
		if err != nil {
			return err
		}
		var language string
		if err := tx.QueryRow(ctx, `select language from requests where id = $1`, id).Scan(&language); err != nil {
			return err
		}
		say, err := c.fileWords(ctx, language)
		if err != nil {
			return err
		}
		out = Handed{Code: newCode(), Link: c.fileLink(id, language), Until: time.Now().Add(fileAge)}
		if _, err := tx.Exec(ctx, `insert into person_files (request_id, file_enc, code_hash, expires_at) values ($1, $2, $3, $4)`,
			id, c.keys.Seal(fileLabel, b), c.codeHash(id, out.Code), out.Until); err != nil {
			return err
		}
		body := []string{r.Ref + ": " + say.Words["form_"+r.Kind], say.Words["file_code_text"], out.Link,
			strings.ReplaceAll(say.Words["file_until"], "{date}", out.Until.UTC().Format(time.DateOnly))}
		if answer != "" {
			body = append(body, answer)
		}
		if err := c.queueMail(ctx, tx, personMail{To: f.Person.Email, Subject: r.Ref + ": " + say.Words["file_ready"], Body: body,
			Request: id, What: "that their data is ready"}); err != nil {
			return err
		}
		if err := c.record(ctx, tx, actor, id, "copy.sent", actor.Name+" checked and sent "+describeFile(f),
			map[string]any{"second_check": check, "left_out": f.LeftOut}); err != nil {
			return err
		}
		return c.finish(ctx, tx, actor, r, statusCompleted, "Sent "+describeFile(f))
	})
	return out, err
}

// NewFileCode replaces a code that was lost, or used up by wrong tries.
func (c *Core) NewFileCode(ctx context.Context, actor Actor, id string) (Handed, error) {
	out := Handed{Code: newCode()}
	err := c.tx(ctx, func(c *Core, tx pgx.Tx) error {
		if _, err := lockRequest(ctx, tx, id); err != nil {
			return err
		}
		var language string
		err := tx.QueryRow(ctx, `update person_files f set code_hash = $2, tries = 0 from requests r
			where f.request_id = $1 and r.id = f.request_id and f.expires_at > now() returning f.expires_at, r.language`, id, c.codeHash(id, out.Code)).
			Scan(&out.Until, &language)
		if errors.Is(err, pgx.ErrNoRows) {
			return conflict("there is no file waiting for this person any more")
		}
		if err != nil {
			return err
		}
		out.Link = c.fileLink(id, language)
		return c.record(ctx, tx, actor, id, "copy.new_code", actor.Name+" made a new code for the file", nil)
	})
	return out, err
}

// FileState says how a file that was sent is doing.
type FileState struct {
	ExpiresAt time.Time  `json:"expires_at" db:"expires_at"`
	OpenedAt  *time.Time `json:"opened_at" db:"opened_at"`
	// Locked means that the code was wrong too often, so they need a new one.
	Locked bool `json:"locked" db:"locked"`
}

func (c *Core) fileState(ctx context.Context, id string) (*FileState, error) {
	f, err := one[FileState](ctx, c.db, `select expires_at, opened_at, tries >= $2 as locked from person_files where request_id = $1 and expires_at > now()`, id, codeTries)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &f, err
}

var errCode = &Error{Status: 403, Code: "code_wrong", Message: "that code is not right"}

// CollectFile gives the person their file.
func (c *Core) CollectFile(ctx context.Context, token, code, language, format string) (File, error) {
	var out File
	l, err := c.openLink(token, "request")
	if err != nil {
		return out, err
	}
	if language == "" {
		language = l.Language
	}
	var sealed, hash []byte
	// Counting first means that tries at the same moment cannot share one count. This is not part of the transaction
	// below, or a wrong code would not count.
	err = c.db.QueryRow(ctx, `update person_files set tries = tries + 1 where request_id = $1 and expires_at > now() and tries < $2
		returning file_enc, code_hash`, l.Request, codeTries).Scan(&sealed, &hash)
	if errors.Is(err, pgx.ErrNoRows) {
		// Whether it ended or is locked shows on the page itself.
		return out, errCode
	}
	if err != nil {
		return out, err
	}
	if !crypt.Equal(string(hash), string(c.codeHash(l.Request, code))) {
		return out, errCode
	}
	b, err := c.keys.Open(fileLabel, sealed)
	if err != nil {
		return out, err
	}
	var f PersonFile
	if err := json.Unmarshal(b, &f); err != nil {
		return out, err
	}
	if out, err = c.render(ctx, f, language, format); err != nil {
		return out, err
	}
	err = c.tx(ctx, func(c *Core, tx pgx.Tx) error {
		if _, err := lockRequest(ctx, tx, l.Request); err != nil {
			return err
		}
		var first bool
		if err := tx.QueryRow(ctx, `with old as (select opened_at from person_files where request_id = $1 for update)
			update person_files f set tries = 0, opened_at = coalesce(f.opened_at, now()) from old where f.request_id = $1 returning old.opened_at is null`, l.Request).
			Scan(&first); err != nil || !first {
			return err
		}
		return c.record(ctx, tx, Actor{Name: "Request form"}, l.Request, "copy.opened", "They opened their file with the code", nil)
	})
	return out, err
}

// dropFiles deletes files whose time is over. Nobody hears about one that was never opened unless we say so.
func (c *Core) dropFiles(ctx context.Context) error {
	type gone struct {
		ID     string `db:"id"`
		Ref    string `db:"ref"`
		Opened bool   `db:"opened"`
	}
	files, err := many[gone](ctx, c.db, `select r.id::text, r.ref, f.opened_at is not null as opened from person_files f
		join requests r on r.id = f.request_id where f.expires_at < now()`)
	if err != nil {
		return err
	}
	for _, f := range files {
		if err := c.tx(ctx, func(c *Core, tx pgx.Tx) error {
			if _, err := lockRequest(ctx, tx, f.ID); err != nil {
				return err
			}
			tag, err := tx.Exec(ctx, `delete from person_files where request_id = $1`, f.ID)
			if err != nil || tag.RowsAffected() == 0 {
				return err
			}
			text := "The file was deleted, as planned"
			if !f.Opened {
				text = "The file was deleted. They never opened it"
				if err := c.email(ctx, tx, "The person in request "+f.Ref+" never opened their data", "/requests/"+f.ID); err != nil {
					return err
				}
			}
			return c.record(ctx, tx, System, f.ID, "copy.deleted", text, nil)
		}); err != nil {
			return err
		}
	}
	return nil
}

// File is something to download.
type File struct {
	Name, Type string
	Body       []byte
}

//go:embed person_file.html
var filePage string

var fileTemplate = template.Must(template.New("file").Funcs(template.FuncMap{
	"table": layOut,
	"day":   func(t time.Time) string { return t.UTC().Format(time.DateOnly) },
	"human": func(name string) string { return strings.ReplaceAll(name, "_", " ") },
}).Parse(filePage))

// fileWords are the words of the file and the page it is on. What a language lacks is in English, because a file that
// someone has a right to must not wait for a translation.
func (c *Core) fileWords(ctx context.Context, language string) (speech, error) {
	t, err := c.texts(ctx)
	if err != nil {
		return speech{}, err
	}
	return t.whole(mainCode(language), partFile, nil), nil
}

// render writes the file as a page to read, or as JSON for another service.
func (c *Core) render(ctx context.Context, f PersonFile, language, format string) (File, error) {
	name := strings.ToLower(f.Ref) + "-data"
	if format == "json" {
		b, err := json.MarshalIndent(f, "", "  ")
		return File{name + ".json", "application/json", b}, err
	}
	say, err := c.fileWords(ctx, language)
	if err != nil {
		return File{}, err
	}
	direction := "ltr"
	if slices.Contains([]string{"ar", "ur"}, say.Language) {
		direction = "rtl"
	}
	var b bytes.Buffer
	err = fileTemplate.Execute(&b, map[string]any{"F": f, "Say": say.Words, "Language": say.Language, "Direction": direction})
	return File{name + ".html", "text/html; charset=utf-8", b.Bytes()}, err
}

type sheet struct {
	Columns []string
	Rows    [][]string
	// Wide tables are easier to read as one list per row.
	Wide bool
	// Named is false for plain lines of text, which have no columns.
	Named bool
}

func layOut(t connector.Records) sheet {
	var s sheet
	rows := make([][]member, len(t.Rows))
	for i, raw := range t.Rows {
		all, ok := members(raw)
		if !ok {
			all = []member{{"", raw}}
		}
		rows[i] = all
		for _, m := range all {
			if !slices.Contains(s.Columns, m.Name) {
				s.Columns = append(s.Columns, m.Name)
			}
		}
	}
	for _, all := range rows {
		cells := make([]string, len(s.Columns))
		for _, m := range all {
			cells[slices.Index(s.Columns, m.Name)] = plainValue(m.Value)
		}
		s.Rows = append(s.Rows, cells)
	}
	s.Wide = len(s.Columns) > 6
	s.Named = !slices.Equal(s.Columns, []string{""})
	return s
}

// plainValue shows text without its quotes, and nothing for an empty value.
func plainValue(raw json.RawMessage) string {
	var text string
	switch {
	case string(raw) == "null":
		return ""
	case json.Unmarshal(raw, &text) == nil:
		return text
	}
	return string(raw)
}
