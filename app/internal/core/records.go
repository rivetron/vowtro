package core

import (
	"context"
	"encoding/csv"
	"io"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"golang.org/x/text/language"
	"golang.org/x/text/language/display"
)

// Controller is who answers for the data, as GDPR's records and notices have to say.
type Controller struct {
	Name    string `json:"name"`
	Address string `json:"address"`
	Contact string `json:"contact"`
	// Officer is the data protection officer, and Representative the one in the EU or UK for a company
	// outside it. Not every company needs them.
	Officer        string `json:"officer"`
	Representative string `json:"representative"`
	// Security describes in general how the data is protected.
	Security string `json:"security"`
}

type Recipient struct {
	Name    string `json:"name"`
	Country string `json:"country"`
	// Outside means outside the European Economic Area, where the data needs a safeguard.
	Outside   bool   `json:"outside"`
	Safeguard string `json:"safeguard"`
}

// Activity is one use of personal data. Together they are the record of processing (GDPR, Article 30).
type Activity struct {
	Purpose
	Data       []string    `json:"data"`
	Systems    []string    `json:"systems"`
	Recipients []Recipient `json:"recipients"`
	Retention  []string    `json:"retention"`
}

// Gap is something the records still miss, and the page where it is filled in.
type Gap struct {
	Text string `json:"text"`
	Page string `json:"page"`
}

type Records struct {
	Controller Controller `json:"controller"`
	Activities []Activity `json:"activities"`
	Gaps       []Gap      `json:"gaps"`
}

// eea is the 27 countries of the EU with Iceland, Liechtenstein and Norway.
var eea = strings.Fields("AT BE BG HR CY CZ DK EE FI FR DE GR HU IE IT LV LT LU MT NL PL PT RO SK SI ES SE IS LI NO")

// countryName is empty for anything that is not a country's two-letter code.
func countryName(code string) string {
	r, err := language.ParseRegion(code)
	if err != nil || len(code) != 2 || !r.IsCountry() || r.String() != code {
		return ""
	}
	if name, ok := renamed[code]; ok {
		return name
	}
	return display.English.Regions().Name(r)
}

// renamed holds countries that changed their name after the list in x/text was made.
var renamed = map[string]string{"MK": "North Macedonia", "SZ": "Eswatini", "TR": "Türkiye"}

// withArticle makes a country fit into a sentence: "in the United States", but "in Germany".
func withArticle(country string) string {
	if strings.HasPrefix(country, "United ") || strings.HasSuffix(country, " Islands") || slices.Contains([]string{"Netherlands", "Philippines", "Bahamas", "Gambia", "Maldives"}, country) {
		return "the " + country
	}
	return country
}

var basisNames = map[string]string{
	"consent": "Consent", "contract": "A contract with the person", "legal_obligation": "A legal obligation", "vital_interests": "Protecting someone's life",
	"public_task": "A task in the public interest", "legitimate_interests": "Legitimate interests",
}

var safeguardNames = map[string]string{
	"adequacy": "an adequacy decision", "contract_clauses": "standard contractual clauses", "binding_rules": "binding corporate rules", "other": "another safeguard, described in the contract",
}

func (v Vendor) recipient() Recipient {
	return Recipient{Name: v.Name, Country: countryName(v.Country), Outside: v.Country != "" && !slices.Contains(eea, v.Country), Safeguard: safeguardNames[v.Safeguard]}
}

func (c *Core) GetController(ctx context.Context) (Controller, error) {
	return getSetting(ctx, c, "controller", Controller{})
}

func (c *Core) SetController(ctx context.Context, actor Actor, in Controller) (Controller, error) {
	for _, text := range []string{in.Name, in.Address, in.Contact, in.Officer, in.Representative} {
		if len(text) > 500 {
			return in, invalid("one of the answers is too long")
		}
	}
	if len(in.Security) > 5000 {
		return in, invalid("the description of your security is too long")
	}
	return in, c.tx(ctx, func(c *Core, tx pgx.Tx) error {
		if err := putSetting(ctx, tx, "controller", in); err != nil {
			return err
		}
		return c.record(ctx, tx, actor, "", "records.changed", "Company details in the records changed", nil)
	})
}

// GetRecords builds the record of processing from the data map and the vendors, so nobody keeps it by hand.
func (c *Core) GetRecords(ctx context.Context) (Records, error) {
	out := Records{Activities: []Activity{}, Gaps: []Gap{}}
	var err error
	if out.Controller, err = c.GetController(ctx); err != nil {
		return out, err
	}
	purposes, err := c.ListPurposes(ctx)
	if err != nil {
		return out, err
	}
	systems, err := c.ListSystems(ctx)
	if err != nil {
		return out, err
	}
	var vendors []Vendor
	if on, err := c.ModuleOn(ctx, "vendors"); err != nil {
		return out, err
	} else if on {
		if vendors, err = c.ListVendors(ctx); err != nil {
			return out, err
		}
	}

	gap := func(missing bool, page, text string) {
		if missing {
			out.Gaps = append(out.Gaps, Gap{text, page})
		}
	}
	gap(out.Controller.Name == "" || out.Controller.Address == "" || out.Controller.Contact == "", "/records", "Say who your company is and how to reach it")
	gap(out.Controller.Security == "", "/records", "Describe in general how you protect the data")
	for _, p := range purposes {
		a := Activity{Purpose: p, Data: []string{}, Systems: []string{}, Recipients: []Recipient{}, Retention: []string{}}
		var fields []string
		for _, s := range systems {
			if !slices.Contains(s.Purposes, p.Key) {
				continue
			}
			fields = append(fields, s.DataFields...)
			a.Systems = append(a.Systems, s.Name)
			if s.Retention != "" {
				a.Retention = append(a.Retention, s.Name+": "+s.Retention)
			}
		}
		a.Data = append(a.Data, kindsIn(fields, builtInWords["en"])...)
		for _, v := range vendors {
			if slices.Contains(v.Purposes, p.Key) {
				a.Recipients = append(a.Recipients, v.recipient())
			}
		}
		out.Activities = append(out.Activities, a)
		gap(p.LegalBasis == "", "/records", p.Name+" has no legal basis")
		gap(p.LegalBasis == "legitimate_interests" && p.BasisNote == "", "/records", p.Name+" rests on legitimate interests, but does not say which")
		gap(p.People == "", "/records", p.Name+" does not say whose data it is")
		gap(p.Assessment == "", "/records", p.Name+" does not say whether its risks need an assessment")
		gap(len(a.Systems) == 0, "/map", p.Name+" is not linked to any system")
	}
	for _, s := range systems {
		gap(s.Retention == "", "/map", s.Name+" does not say how long it keeps data")
	}
	for _, v := range vendors {
		r := v.recipient()
		gap(r.Country == "", "/vendors", v.Name+" has no country")
		gap(r.Outside && r.Safeguard == "", "/vendors", v.Name+" is outside the EEA without a safeguard")
		gap(len(v.Purposes) == 0, "/vendors", v.Name+" is not linked to a purpose")
		gap(v.Contract != "signed", "/vendors", v.Name+" has no signed contract")
	}
	return out, nil
}

// writeCSV keeps spreadsheets from running a cell as a formula.
func writeCSV(w io.Writer, rows [][]string) error {
	out := csv.NewWriter(w)
	for _, row := range rows {
		for i, cell := range row {
			if cell != "" && strings.ContainsRune("=+-@\t\r", rune(cell[0])) {
				row[i] = "'" + cell
			}
		}
	}
	return out.WriteAll(rows)
}

// ExportRecords writes the record of processing with the columns Article 30 asks for.
func (c *Core) ExportRecords(ctx context.Context, w io.Writer) error {
	r, err := c.GetRecords(ctx)
	if err != nil {
		return err
	}
	rows := [][]string{{"Controller", "Address and contact", "Data protection officer", "Representative", "Purpose", "What it is for", "Legal basis", "About the legal basis",
		"Whose data", "Personal data", "Systems", "Recipients", "Transfers outside the EEA and their safeguards", "Kept for", "Risk assessment (DPIA)", "Security measures"}}
	for _, a := range r.Activities {
		var to, away []string
		for _, v := range a.Recipients {
			name := v.Name
			if v.Country != "" {
				name += " (" + v.Country + ")"
			}
			to = append(to, name)
			if v.Outside {
				away = append(away, name+": "+orNotSaid(v.Safeguard))
			}
		}
		assessment := map[string]string{"": "Not decided", "not_needed": "Not needed", "done": "Done"}[a.Assessment]
		if a.AssessmentNote != "" {
			assessment += ": " + a.AssessmentNote
		}
		rows = append(rows, []string{r.Controller.Name, strings.Join(notEmpty(r.Controller.Address, r.Controller.Contact), "; "), r.Controller.Officer, r.Controller.Representative,
			a.Name, a.Description, orNotSaid(basisNames[a.LegalBasis]), a.BasisNote, orNotSaid(a.People), strings.Join(a.Data, ", "), strings.Join(a.Systems, ", "),
			strings.Join(to, ", "), strings.Join(away, "; "), strings.Join(a.Retention, "; "), assessment, r.Controller.Security})
	}
	return writeCSV(w, rows)
}

func orNotSaid(s string) string {
	if s == "" {
		return "Not said"
	}
	return s
}

func notEmpty(items ...string) []string {
	return slices.DeleteFunc(items, func(s string) bool { return s == "" })
}
