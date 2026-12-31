package connector

import (
	"cmp"
	"context"
	"fmt"
	"math/big"
	"net/netip"
	"regexp"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// Inspector looks at a few rows of each table for personal data that a column's name does not give away. The values
// never leave this package: only which column, what kind and how often.
type Inspector interface {
	Inspect(ctx context.Context) ([]Content, error)
}

// Content is what the values of one column turned out to be.
type Content struct {
	Field string
	// Kind is a key of Contents. Inside means that it stands somewhere in longer text.
	Kind   string
	Inside bool
	// Rows held it, of Looked rows with a value.
	Rows, Looked int
}

const (
	sampleRows   = 200
	sampleChars  = 1000
	sampleTables = 500
	// fewest rows with the same kind of value that say something about a column.
	fewest = 3
)

var (
	emailWhole = regexp.MustCompile(`(?i)^[a-z0-9._%+'-]+@[a-z0-9-]+(\.[a-z0-9-]+)*\.[a-z]{2,}$`)
	upiWhole   = regexp.MustCompile(`(?i)^[a-z0-9._-]{2,}@[a-z]{2,}$`)
	panWhole   = regexp.MustCompile(`^[A-Z]{3}[PCHFATBLJG][A-Z][0-9]{4}[A-Z]$`)
	gstinWhole = regexp.MustCompile(`^[0-3][0-9][A-Z]{5}[0-9]{4}[A-Z][1-9A-Z]Z[0-9A-Z]$`)
	ibanWhole  = regexp.MustCompile(`^[A-Z]{2}[0-9]{2}[A-Z0-9]{11,30}$`)
	phoneWhole = regexp.MustCompile(`^\+?[0-9][0-9 ().-]{7,18}$`)
	digitsOnly = regexp.MustCompile(`^[0-9][0-9 -]{10,22}$`)
	// indianPhone is ten digits, with or without the code of the country in front.
	indianPhone = regexp.MustCompile(`^(91|0)?[6-9][0-9]{9}$`)
	// pieces are the parts of a longer text that could be something.
	pieces = regexp.MustCompile(`(?i)[a-z0-9._%+'-]+@[a-z0-9.-]+|\+?[0-9][0-9 -]{8,20}[0-9]|\b[A-Z]{5}[0-9]{4}[A-Z]\b`)
)

// contentKind says what a whole value is. The order matters: a phone number with 91 in front has as many digits as an
// Aadhaar number.
func contentKind(v string) string {
	switch {
	case emailWhole.MatchString(v):
		return "email"
	case upiWhole.MatchString(v):
		return "upi"
	case panWhole.MatchString(v):
		return "pan"
	case gstinWhole.MatchString(v):
		return "gstin"
	case ibanWhole.MatchString(strings.ReplaceAll(v, " ", "")) && ibanRight(strings.ReplaceAll(v, " ", "")):
		return "iban"
	}
	if a, err := netip.ParseAddr(v); err == nil {
		if a.IsLoopback() || a.IsUnspecified() {
			return ""
		}
		return "ip"
	}
	digits := onlyDigits(v)
	switch {
	case phoneWhole.MatchString(v) && (strings.HasPrefix(v, "+") && len(digits) >= 8 && len(digits) <= 15 || indianPhone.MatchString(digits)):
		return "phone"
	case digitsOnly.MatchString(v) && len(digits) == 12 && digits[0] > '1' && verhoeff(digits):
		return "aadhaar"
	case digitsOnly.MatchString(v) && len(digits) >= 13 && len(digits) <= 19 && digits[0] >= '2' && digits[0] <= '6' && luhn(digits):
		return "card"
	}
	return ""
}

func onlyDigits(v string) string {
	return strings.Map(func(r rune) rune {
		if r < '0' || r > '9' {
			return -1
		}
		return r
	}, v)
}

func luhn(digits string) bool {
	sum := 0
	for i := range len(digits) {
		d := int(digits[len(digits)-1-i] - '0')
		if i%2 == 1 {
			if d *= 2; d > 9 {
				d -= 9
			}
		}
		sum += d
	}
	return sum%10 == 0
}

// Verhoeff's check digit ends every Aadhaar number. The tables are the multiplication and the permutation it uses.
var (
	verhoeffTimes = [10]string{"0123456789", "1234067895", "2340178956", "3401289567", "4012395678", "5987604321", "6598710432", "7659821043", "8765932104", "9876543210"}
	verhoeffOrder = [8]string{"0123456789", "1576283094", "5803796142", "8916043527", "9453126870", "4286573901", "2793806415", "7046913258"}
)

func verhoeff(digits string) bool {
	c := byte('0')
	for i := range len(digits) {
		d := digits[len(digits)-1-i]
		c = verhoeffTimes[c-'0'][verhoeffOrder[i%8][d-'0']-'0']
	}
	return c == '0'
}

func ibanRight(v string) bool {
	var number strings.Builder
	for _, r := range v[4:] + v[:4] {
		if r >= 'A' {
			number.WriteString(big.NewInt(int64(r - 'A' + 10)).String())
			continue
		}
		number.WriteRune(r)
	}
	n, ok := new(big.Int).SetString(number.String(), 10)
	return ok && new(big.Int).Mod(n, big.NewInt(97)).Int64() == 1
}

// tally counts what the values of one column are.
type tally struct {
	looked        int
	whole, inside map[string]int
}

func (t *tally) add(value string) {
	value = strings.TrimSpace(value)
	if value == "" {
		return
	}
	if t.whole == nil {
		t.whole, t.inside = map[string]int{}, map[string]int{}
	}
	t.looked++
	if kind := contentKind(value); kind != "" {
		t.whole[kind]++
		return
	}
	seen := map[string]bool{}
	for _, piece := range pieces.FindAllString(value, 20) {
		// "7 days" at a number's end is a sentence, and "UPI" without a bank is only a name with an @ in it.
		if kind := contentKind(strings.Trim(piece, " .-'")); kind != "" && kind != "upi" && kind != "ip" && !seen[kind] {
			seen[kind] = true
			t.inside[kind]++
		}
	}
}

// result needs most values to be the same kind of thing. In longer text, one in ten is a lot.
func (t *tally) result(field string) (Content, bool) {
	most := func(counts map[string]int) (kind string, n int) {
		for k, c := range counts {
			if c > n || c == n && k < kind {
				kind, n = k, c
			}
		}
		return kind, n
	}
	if kind, n := most(t.whole); n >= fewest && n*10 >= t.looked*6 {
		return Content{field, kind, false, n, t.looked}, true
	}
	if kind, n := most(t.inside); n >= fewest && n*10 >= t.looked {
		return Content{field, kind, true, n, t.looked}, true
	}
	return Content{}, false
}

// inspect takes tables one at a time until the time is over. A table that this login may not read is left out.
func inspect(ctx context.Context, columns []Column, read func(table string, columns []Column, visit func(column, value string)) error) []Content {
	var tables []string
	by := map[string][]Column{}
	for _, c := range columns {
		if !c.Text && !numberType(c.Type) || c.Bool {
			continue
		}
		if by[c.Table] == nil {
			tables = append(tables, c.Table)
		}
		by[c.Table] = append(by[c.Table], c)
	}
	var out []Content
	for _, table := range tables[:min(len(tables), sampleTables)] {
		if ctx.Err() != nil {
			break
		}
		counts := map[string]*tally{}
		if read(table, by[table], func(column, value string) {
			if counts[column] == nil {
				counts[column] = &tally{}
			}
			counts[column].add(value)
		}) != nil {
			continue
		}
		for name, t := range counts {
			if c, ok := t.result(table + "." + name); ok {
				out = append(out, c)
			}
		}
	}
	slices.SortFunc(out, func(a, b Content) int { return cmp.Compare(a.Field, b.Field) })
	return out
}

func (p *postgres) Inspect(ctx context.Context) ([]Content, error) {
	conn, err := p.connect(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Close(ctx)
	columns, err := columnsOf(ctx, conn, "'r', 'p'")
	if err != nil {
		return nil, err
	}
	for i := range columns {
		// Postgres turns everything into text by itself, so a number can be looked at as well.
		columns[i].Text = true
	}
	return inspect(ctx, columns, func(name string, columns []Column, visit func(string, string)) error {
		return pgx.BeginTxFunc(ctx, conn, pgx.TxOptions{AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
			var parts []string
			for _, c := range columns {
				parts = append(parts, "coalesce(left("+column(c.Name)+"::text, "+textLimit+"), '')")
			}
			rows, err := tx.Query(ctx, "select array["+strings.Join(parts, ", ")+"] from "+table(name)+" limit "+rowLimit)
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				var values []string
				if err := rows.Scan(&values); err != nil {
					return err
				}
				for i, v := range values {
					visit(columns[i].Name, v)
				}
			}
			return rows.Err()
		})
	}), ctx.Err()
}

const (
	textLimit = "1000"
	rowLimit  = "200"
)

func (t *tables) Inspect(ctx context.Context) (out []Content, err error) {
	err = t.with(ctx, func(s store) error {
		db, ok := s.(*sqlStore)
		if !ok {
			return ErrUnsupported
		}
		columns, err := s.describe(ctx, "")
		if err != nil {
			return err
		}
		cut := cmp.Or(db.d.cut, "substr")
		out = inspect(ctx, columns, func(name string, columns []Column, visit func(string, string)) error {
			var parts []string
			for i, c := range columns {
				parts = append(parts, fmt.Sprintf("%s(%s, 1, %s) as v%d", cut, db.d.text(db.d.quote(c.Name)), textLimit, i))
			}
			return db.db.each(ctx, db.d.limit("select "+strings.Join(parts, ", ")+" from "+db.table(name), sampleRows), nil, func(_ []heading, row []any) error {
				for i, v := range row {
					visit(columns[i].Name, textOfValue(v))
				}
				return nil
			})
		})
		return ctx.Err()
	})
	return out, err
}

func (m *mongodb) Inspect(ctx context.Context) ([]Content, error) {
	columns, err := m.net.mongoColumns(ctx, m.cfg.DSN)
	if err != nil {
		return nil, err
	}
	db, done, err := m.open(ctx)
	if err != nil {
		return nil, err
	}
	defer done()
	for i := range columns {
		columns[i].Text = true
	}
	return inspect(ctx, columns, func(name string, columns []Column, visit func(string, string)) error {
		fields := bson.D{{Key: "_id", Value: 0}}
		for _, c := range columns {
			if c.Name != "_id" {
				fields = append(fields, bson.E{Key: c.Name, Value: call("$substrCP", bson.A{textOf("$" + c.Name), 0, sampleChars})})
			}
		}
		if len(fields) == 1 {
			return nil
		}
		cursor, err := db.Collection(name).Find(ctx, bson.D{}, options.Find().SetLimit(sampleRows).SetProjection(fields))
		if err != nil {
			return err
		}
		defer cursor.Close(context.WithoutCancel(ctx))
		for cursor.Next(ctx) {
			for _, c := range columns {
				if v, err := cursor.Current.LookupErr(strings.Split(c.Name, ".")...); err == nil {
					if s, ok := v.StringValueOK(); ok {
						visit(c.Name, s)
					}
				}
			}
		}
		return cursor.Err()
	}), ctx.Err()
}
