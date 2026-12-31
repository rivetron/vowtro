// Package demo is a pretend company for trying and testing Vowtro: a shop database, an email tool
// reached by webhook, and a support desk with a web API. All its people are invented.
package demo

import (
	"bytes"
	"cmp"
	"context"
	_ "embed" // for page.html
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rivetron/vowtro/internal/connector"
)

type Person struct {
	Name, Email, Phone, City string
}

var People = []Person{
	{"Asha Rao", "asha@example.com", "+919800000001", "Pune"},
	{"Kabir Mehta", "kabir@example.com", "+919800000002", "Mumbai"},
	{"Neha Iyer", "neha@example.com", "+919800000003", "Chennai"},
	{"Rohan Das", "rohan@example.com", "+919800000004", "Kolkata"},
	{"Zoya Khan", "zoya@example.com", "+919800000005", "Delhi"},
}

const shopSchema = `
drop table if exists orders, customers;
create table customers (id int primary key, full_name text, email text, phone text, city text, marketing_ok boolean not null default true);
create table orders (id int primary key, customer_id int references customers, delivery_address text, total_rupees int not null);`

// AddShopColumn is a developer shipping a feature without telling anyone about the personal data in it.
func AddShopColumn(ctx context.Context, db *pgxpool.Pool) error {
	_, err := db.Exec(ctx, `alter table orders add column if not exists gift_phone text;
		update orders set gift_phone = '+9198111' || lpad(id::text, 5, '0') where gift_phone is null and customer_id is not null`)
	return err
}

// ResetShop creates the shop's tables with everyone in them. It doubles as "restore the old backup".
// A column added since stays, or the rules made for it would point at nothing.
func ResetShop(ctx context.Context, db *pgxpool.Pool) error {
	var added bool
	if err := db.QueryRow(ctx, `select exists (select from information_schema.columns where table_name = 'orders' and column_name = 'gift_phone')`).Scan(&added); err != nil {
		return err
	}
	if _, err := db.Exec(ctx, shopSchema); err != nil {
		return err
	}
	for i, p := range People {
		id := i + 1
		if _, err := db.Exec(ctx, `insert into customers (id, full_name, email, phone, city) values ($1, $2, $3, $4, $5)`, id, p.Name, p.Email, p.Phone, p.City); err != nil {
			return err
		}
		for n := range 2 {
			if _, err := db.Exec(ctx, `insert into orders values ($1, $2, $3, $4)`, id*10+n, id, fmt.Sprintf("%d Example Road, %s", id, p.City), 499+n*500); err != nil {
				return err
			}
		}
	}
	if added {
		return AddShopColumn(ctx, db)
	}
	return nil
}

// Service is a small service with its own database, which knows people only by the shop's customer ID.
type Service struct {
	Name, Schema string
	// Insert adds one row for a person: $1 is the customer ID.
	Insert string
	// Table is where the page counts a person's rows.
	Table string
}

var Services = []Service{
	{"payments", `create table payments (id int generated always as identity primary key, customer_id int, card_holder text, upi_id text, amount_rupees int not null);
		create table refunds (id int generated always as identity primary key, customer_id int, bank_account_no text, amount_rupees int not null)`,
		`with p as (insert into payments (customer_id, card_holder, upi_id, amount_rupees) select $1::int, 'Card of customer ' || $1, 'customer' || $1 || '@upi', 499 * n from generate_series(1, 12) n)
		insert into refunds (customer_id, bank_account_no, amount_rupees) values ($1, '00' || $1, 100)`, "payments"},
	{"delivery", `create table shipments (id int generated always as identity primary key, customer_id int not null, recipient_name text not null, address text not null, phone text)`,
		`insert into shipments (customer_id, recipient_name, address, phone) values ($1, 'Customer ' || $1, $1 || ' Example Road', '+9198222' || lpad($1::text, 5, '0'))`, "shipments"},
	{"reviews", `create table reviews (id int generated always as identity primary key, reviewer_email text, stars int not null, comment text)`,
		`insert into reviews (reviewer_email, stars, comment) values ('buyer' || $1 || '@example.com', 4, 'Arrived on time')`, "reviews"},
}

// Fill creates the service's tables with a row for everyone.
func (s Service) Fill(ctx context.Context, db *pgxpool.Pool) error {
	if _, err := db.Exec(ctx, s.Schema); err != nil {
		return err
	}
	for i := range People {
		if _, err := db.Exec(ctx, strings.ReplaceAll(s.Insert, "$1", strconv.Itoa(i+1))); err != nil {
			return err
		}
	}
	return nil
}

type Contact struct {
	ID         int    `json:"id"`
	Email      string `json:"email"`
	Subscribed bool   `json:"subscribed"`
}

type Tools struct {
	Shop          *pgxpool.Pool
	WebhookSecret string
	SupportToken  string
	// Payments and Delivery are only shown on the page. They can be nil.
	Payments, Delivery *pgxpool.Pool
	// Stores says that the other kinds of store in deploy/demo.yaml are there too.
	Stores bool
	// VowtroURL is where a browser finds Vowtro. The page only has a cookie banner and a sign-up form when it is set.
	VowtroURL string
	// VowtroAPI is where the company's server finds it, and VowtroKey is its API key.
	VowtroAPI, VowtroKey string
	// StaffPassword lets the page open Vowtro signed in. Everyone who has the demo has it.
	StaffPassword string
	// PanelKey lets the pretend CRM open the panel. PhoneSecret is in Meera's authenticator app.
	PanelKey    string
	PhoneSecret []byte
	// AssistantKey lets the page with the pretend assistant read what an assistant may.
	AssistantKey string
	IDP          idp
	// Time signs the evidence from outside. It is only there when it is set.
	Time *TimeService

	mu       sync.Mutex
	matchKey string
	mail     []Contact
	support  []Contact
	broken   bool
	slow     map[string]bool
	events   []string
	chats    map[string][]Line
	posts    []Post
	// recommended is what the service that reads the events knows: whether it may still use someone's orders.
	recommended map[string]bool
	// had remembers per event whether that service knew the person, for when an event arrives twice.
	had map[string]bool
}

func NewTools(shop *pgxpool.Pool, webhookSecret, supportToken string) *Tools {
	t := &Tools{Shop: shop, WebhookSecret: webhookSecret, SupportToken: supportToken, slow: map[string]bool{}, chats: map[string][]Line{}, IDP: newIDP()}
	t.Reset()
	return t
}

func everyone() []Contact {
	var out []Contact
	for i, p := range People {
		out = append(out, Contact{i + 1, p.Email, true})
	}
	return out
}

func (t *Tools) Reset() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.mail, t.support, t.broken, t.events = everyone(), everyone(), false, nil
}

// SyncMail imports the old contact list again, the usual way deleted people come back.
// Emails narrow it to those people, so tests that run side by side stay out of each other's way.
func (t *Tools) SyncMail(emails ...string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(emails) == 0 {
		t.mail = everyone()
		return
	}
	for _, c := range everyone() {
		if slices.Contains(emails, c.Email) {
			t.mail = append(slices.DeleteFunc(t.mail, func(m Contact) bool { return m.Email == c.Email }), c)
		}
	}
}

func (t *Tools) BreakSupport(broken bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.broken = broken
}

func (t *Tools) SetMatchKey(key string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.matchKey = key
}

func (t *Tools) Mail() []Contact {
	t.mu.Lock()
	defer t.mu.Unlock()
	return slices.Clone(t.mail)
}

func (t *Tools) Support() []Contact {
	t.mu.Lock()
	defer t.mu.Unlock()
	return slices.Clone(t.support)
}

func (t *Tools) Events() []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return slices.Clone(t.events)
}

func (t *Tools) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /mailer", t.mailer)
	mux.HandleFunc("POST /events", t.receive)
	mux.HandleFunc("GET /support/contacts", t.supportOnly(func(w http.ResponseWriter, r *http.Request) {
		found := []Contact{}
		for _, c := range t.support {
			if c.Email == r.FormValue("email") {
				found = append(found, c)
			}
		}
		answer(w, map[string]any{"results": found})
	}))
	mux.HandleFunc("PATCH /support/contacts/{id}", t.supportOnly(func(w http.ResponseWriter, r *http.Request) {
		id, _ := strconv.Atoi(r.PathValue("id"))
		var in Contact
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			http.Error(w, "bad JSON", http.StatusBadRequest)
			return
		}
		for i := range t.support {
			if t.support[i].ID == id {
				t.support[i].Subscribed = in.Subscribed
			}
		}
		answer(w, map[string]any{"id": id})
	}))
	mux.HandleFunc("DELETE /support/contacts/{id}", t.supportOnly(func(w http.ResponseWriter, r *http.Request) {
		id, _ := strconv.Atoi(r.PathValue("id"))
		t.support = slices.DeleteFunc(t.support, func(c Contact) bool { return c.ID == id })
		w.WriteHeader(http.StatusNoContent)
	}))
	mux.HandleFunc("GET /{$}", t.page)
	mux.HandleFunc("POST /signup", t.signUp)
	mux.HandleFunc("GET /open", t.open)
	t.phoneRoutes(mux)
	t.teamRoutes(mux)
	t.crmRoutes(mux)
	t.assistantRoutes(mux)
	t.idpRoutes(mux)
	if t.Time != nil {
		mux.Handle("POST /time", t.Time)
	}
	mux.HandleFunc("GET /state", func(w http.ResponseWriter, _ *http.Request) {
		answer(w, map[string]any{"mail": t.Mail(), "support": t.Support(), "events": t.Events()})
	})
	mux.HandleFunc("POST /do/{action}", func(w http.ResponseWriter, r *http.Request) {
		switch r.PathValue("action") {
		case "sync-mail":
			t.SyncMail(r.URL.Query()["email"]...)
		case "restore-shop":
			if err := ResetShop(r.Context(), t.Shop); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
		case "add-column":
			if err := AddShopColumn(r.Context(), t.Shop); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
		case "break-support":
			t.BreakSupport(true)
		case "fix-support":
			t.BreakSupport(false)
		default:
			http.NotFound(w, r)
			return
		}
		http.Redirect(w, r, "/", http.StatusSeeOther)
	})
	return mux
}

func answer(w http.ResponseWriter, body any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(body)
}

func (t *Tools) supportOnly(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		t.mu.Lock()
		defer t.mu.Unlock()
		if r.Header.Get("Authorization") != "Bearer "+t.SupportToken {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if t.broken {
			http.Error(w, "down for maintenance", http.StatusServiceUnavailable)
			return
		}
		next(w, r)
	}
}

func (t *Tools) signedBody(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil || !connector.Verify(t.WebhookSecret, r.Header.Get(connector.SignatureHeader), body, time.Now()) {
		http.Error(w, "bad signature", http.StatusUnauthorized)
		return nil, false
	}
	return body, true
}

// mailer shows what a customer writes to connect a system of their own.
func (t *Tools) mailer(w http.ResponseWriter, r *http.Request) {
	body, ok := t.signedBody(w, r)
	if !ok {
		return
	}
	var in struct {
		ID      string            `json:"id"`
		Action  string            `json:"action"`
		Subject connector.Subject `json:"subject"`
		Hashes  []string          `json:"hashes"`
	}
	if err := json.Unmarshal(body, &in); err != nil {
		http.Error(w, "bad JSON", http.StatusBadRequest)
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	// The shop knows whose phone number it is.
	for _, p := range People {
		if in.Subject.Email == "" && p.Phone == in.Subject.Phone {
			in.Subject.Email = p.Email
		}
	}
	mine := func(c Contact) bool { return in.Subject.Email != "" && c.Email == in.Subject.Email }
	count, used := 0, 0
	for _, c := range t.mail {
		if mine(c) {
			count++
			if c.Subscribed {
				used++
			}
		}
	}
	switch in.Action {
	case "test":
		answer(w, map[string]any{"status": "done"})
	case "find":
		answer(w, map[string]any{"status": "done", "count": count})
	case "stop":
		for i := range t.mail {
			if mine(t.mail[i]) {
				t.mail[i].Subscribed = false
			}
		}
		answer(w, map[string]any{"status": "done"})
	case "start":
		if in.Subject.Email == "" {
			answer(w, map[string]any{"status": "unsupported"})
			return
		}
		t.mail = append(slices.DeleteFunc(t.mail, mine), Contact{len(t.mail) + 1, in.Subject.Email, true})
		answer(w, map[string]any{"status": "done"})
	case "in_use":
		answer(w, map[string]any{"status": "done", "count": used})
	case "read":
		rows := []any{}
		for _, c := range t.mail {
			if mine(c) {
				rows = append(rows, map[string]any{"email": c.Email, "subscribed": c.Subscribed, "unsubscribe_token": "u-" + strconv.Itoa(c.ID)})
			}
		}
		answer(w, map[string]any{"status": "done", "records": []any{map[string]any{"table": "subscribers", "rows": rows}}})
	case "delete":
		// Slow systems answer "pending" and are asked again with the same id.
		if !t.slow[in.ID] {
			t.slow[in.ID] = true
			answer(w, map[string]any{"status": "pending"})
			return
		}
		t.mail = slices.DeleteFunc(t.mail, mine)
		answer(w, map[string]any{"status": "done", "count": count})
	case "match":
		matches := []connector.Subject{}
		for _, c := range t.mail {
			if slices.Contains(in.Hashes, hex.EncodeToString(connector.MatchHash([]byte(t.matchKey), "email", c.Email))) {
				matches = append(matches, connector.Subject{Email: c.Email})
			}
		}
		answer(w, map[string]any{"status": "done", "matches": matches})
	default:
		answer(w, map[string]any{"status": "unsupported"})
	}
}

// open signs the visitor in to Vowtro. Browsers share a cookie between the ports of one host, so the page can pass on
// the one that Vowtro gave it. This works on localhost only, as the whole demo does.
func (t *Tools) open(w http.ResponseWriter, r *http.Request) {
	role := cmp.Or(r.FormValue("as"), "admin")
	body, err := json.Marshal(map[string]string{"email": role + "@demo.example", "password": t.StaffPassword})
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	res, err := http.Post(t.VowtroAPI+"/api/v1/login", "application/json", bytes.NewReader(body))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		http.Error(w, "Vowtro did not let "+role+" in. Has the demo password been changed?", http.StatusBadGateway)
		return
	}
	for _, c := range res.Cookies() {
		http.SetCookie(w, c)
	}
	http.Redirect(w, r, t.VowtroURL, http.StatusSeeOther)
}

// signUp is the company's own server. It sends the answers from the form to Vowtro with its API key.
func (t *Tools) signUp(w http.ResponseWriter, r *http.Request) {
	in := map[string]any{}
	if err := json.Unmarshal([]byte(r.FormValue("vowtro_consent")), &in); err != nil {
		http.Error(w, "no answers in the form", http.StatusBadRequest)
		return
	}
	in["subject"] = connector.Subject{Email: r.FormValue("email")}
	body, err := json.Marshal(in)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodPost, t.VowtroAPI+"/api/v1/consents", strings.NewReader(string(body)))
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	req.Header.Set("Authorization", "Bearer "+t.VowtroKey)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		http.Error(w, "Vowtro did not take the answers", http.StatusBadGateway)
		return
	}
	http.Redirect(w, r, "/?signed-up#sign-up", http.StatusSeeOther)
}

// receive accepts any signature, because each event endpoint gets its own secret from Vowtro.
func (t *Tools) receive(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		http.Error(w, "too large", http.StatusBadRequest)
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.events = append(t.events, string(body))
	if len(t.events) > 50 {
		t.events = t.events[len(t.events)-50:]
	}
}

//go:embed page.html
var pageHTML string

var page = template.Must(template.New("").Parse(pageHTML))

// storiesShown is how many cards the page shows before the older ones are folded away.
const storiesShown = 4

func (t *Tools) page(w http.ResponseWriter, r *http.Request) {
	type row struct {
		Email, Shop, Mail, Support string
		Payments, Delivery         int
	}
	type kept struct {
		Name, Product string
		Counts        []int
	}
	where := func(list []Contact, email string) string {
		for _, c := range list {
			if c.Email == email {
				if c.Subscribed {
					return "In use"
				}
				return "Stored, not used"
			}
		}
		return "Gone"
	}
	rows, err := t.Shop.Query(r.Context(), `select email, marketing_ok from customers where email is not null`)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer rows.Close()
	var shop []Contact
	for rows.Next() {
		var c Contact
		if err := rows.Scan(&c.Email, &c.Subscribed); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		shop = append(shop, c)
	}
	var out []row
	services := t.Payments != nil && t.Delivery != nil
	for i, p := range People {
		next := row{Email: p.Email, Shop: where(shop, p.Email), Mail: where(t.Mail(), p.Email), Support: where(t.Support(), p.Email)}
		if services {
			err := errors.Join(t.Payments.QueryRow(r.Context(), `select count(*) from payments where customer_id = $1`, i+1).Scan(&next.Payments),
				t.Delivery.QueryRow(r.Context(), `select count(*) from shipments where customer_id = $1`, i+1).Scan(&next.Delivery))
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
		}
		out = append(out, next)
	}
	var stores []kept
	var recommended []string
	if t.Stores {
		holding, err := t.holding(r.Context())
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		for i, s := range Stores {
			kind, _ := connector.FindKind(s.System["kind"].(string))
			stores = append(stores, kept{s.Name(), kind.Name, holding[i]})
		}
		for _, p := range People {
			recommended = append(recommended, t.recommendation(p.Email))
		}
	}
	// People who signed up are only in the email tool.
	for _, c := range t.Mail() {
		if !slices.ContainsFunc(People, func(p Person) bool { return p.Email == c.Email }) {
			out = append(out, row{Email: c.Email, Shop: "-", Mail: where([]Contact{c}, c.Email), Support: "-"})
		}
	}
	t.mu.Lock()
	broken := t.broken
	t.mu.Unlock()
	told := stories(t.Events(), t.VowtroURL)
	newest := min(storiesShown, len(told))
	page.Execute(w, map[string]any{"Rows": out, "Stories": told[:newest], "Older": told[newest:], "Broken": broken, "Services": services, "Stores": stores, "Recommended": recommended, "People": People, "Vowtro": t.VowtroURL, "SignedUp": r.URL.Query().Has("signed-up")})
}

// Settings for connecting Vowtro to the pretend company. base is where Tools is reachable.
func (t *Tools) Systems(base, shopURL string) []map[string]any {
	base = strings.TrimRight(base, "/")
	return []map[string]any{
		{
			"name": "Shop database", "area": "Shop", "kind": "postgres", "identity": "email", "description": "Customers and orders",
			"data_fields": []string{"customers.full_name", "customers.email", "orders.delivery_address"}, "retention": "While the account is open",
			"allow_delete": true, "purposes": []string{"orders", "marketing"},
			"config": map[string]any{
				"dsn": shopURL, "table": "customers", "match_column": "email", "key_column": "id", "action": "delete",
				"id_column": "id", "stop_column": "marketing_ok", "stop_value": "false", "start_value": "true",
				"related": []map[string]any{{"table": "orders", "column": "customer_id", "action": "clear", "clear_columns": []string{"customer_id", "delivery_address"}}},
			},
		},
		{
			"name": "Email tool", "area": "Marketing", "kind": "webhook", "identity": "email", "description": "Newsletters and offers",
			"data_fields": []string{"email"}, "retention": "Until consent is withdrawn", "allow_delete": true, "purposes": []string{"marketing"},
			"config": map[string]any{"url": base + "/mailer", "secret": t.WebhookSecret},
		},
		{
			"name": "Support desk", "area": "Support", "kind": "http", "identity": "email", "description": "Customer conversations",
			"data_fields": []string{"email", "messages"}, "retention": "2 years", "allow_delete": true, "purposes": []string{"support", "marketing"},
			"config": map[string]any{
				"base_url": base, "headers": map[string]string{"Authorization": "Bearer " + t.SupportToken},
				"find": map[string]string{"method": "GET", "path": "/support/contacts?email={{email}}"}, "items_path": "results", "id_field": "id",
				"stop":       map[string]string{"method": "PATCH", "path": "/support/contacts/{{id}}", "body": `{"subscribed":false}`},
				"start":      map[string]string{"method": "PATCH", "path": "/support/contacts/{{id}}", "body": `{"subscribed":true}`},
				"stop_field": "subscribed", "stop_value": "false",
				"delete": map[string]string{"method": "DELETE", "path": "/support/contacts/{{id}}"},
			},
		},
		{
			"name": "Accounts", "area": "Finance", "kind": "manual", "identity": "email", "description": "Invoices kept by the accountant",
			"data_fields": []string{"name", "billing address"}, "retention": "As tax law requires", "hold_reason": "Invoices are kept for tax records",
			"purposes": []string{"orders"},
		},
	}
}
