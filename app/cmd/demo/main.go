// Command demo runs the pretend company and connects a fresh Vowtro to it. Never use it in production:
// its passwords are public.
package main

import (
	"bytes"
	"context"
	"encoding/base32"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rivetron/vowtro/internal/core"
	"github.com/rivetron/vowtro/internal/crypt"
	"github.com/rivetron/vowtro/internal/demo"
	"github.com/rivetron/vowtro/internal/store"
)

const (
	password      = "vowtro-demo-password"
	webhookSecret = "demo-webhook-secret"
	supportToken  = "demo-support-token"
)

// companySite is where a browser finds the pretend company.
var companySite = os.Getenv("DEMO_PUBLIC_URL")

func main() {
	log.Fatal(run(context.Background()))
}

func run(ctx context.Context) error {
	shop, shopURL, err := openDatabase(ctx, os.Getenv("DEMO_DATABASE_URL"), "shop", demo.ResetShop)
	if err != nil {
		return err
	}
	tools := demo.NewTools(shop, webhookSecret, supportToken)
	services := map[string]*pgxpool.Pool{}
	for _, s := range demo.Services {
		db, _, err := openDatabase(ctx, os.Getenv("DEMO_DATABASE_URL"), s.Name, s.Fill)
		if err != nil {
			return err
		}
		services[s.Name] = db
	}
	tools.VowtroURL, tools.VowtroAPI = os.Getenv("DEMO_PUBLIC_VOWTRO_URL"), os.Getenv("DEMO_VOWTRO_URL")
	tools.StaffPassword = password
	tools.IDP.Issuer, tools.IDP.Public = os.Getenv("DEMO_SELF_URL")+"/idp", companySite+"/idp"
	tools.Payments, tools.Delivery = services["payments"], services["delivery"]
	if err := tools.FillStores(ctx); err != nil {
		return err
	}
	tools.Stores = true
	if tools.Time, err = demo.NewTimeService(); err != nil {
		return err
	}
	server := &http.Server{Addr: ":9000", Handler: tools.Handler(), ReadHeaderTimeout: 10 * time.Second}
	go func() { log.Fatal(server.ListenAndServe()) }()

	jar, err := cookiejar.New(nil)
	if err != nil {
		return err
	}
	v := &vowtro{base: os.Getenv("DEMO_VOWTRO_URL") + "/api/v1", http: &http.Client{Jar: jar, Timeout: 30 * time.Second}}
	if err := v.connect(tools, os.Getenv("DEMO_SELF_URL"), shopURL); err != nil {
		return err
	}
	log.Printf("ready: sign in as admin@demo.example with %s", password)
	select {}
}

// openDatabase creates and fills a database the first time.
func openDatabase(ctx context.Context, admin, name string, fill func(context.Context, *pgxpool.Pool) error) (*pgxpool.Pool, string, error) {
	root, err := store.Open(ctx, admin)
	if err != nil {
		return nil, "", err
	}
	defer root.Close()
	var exists bool
	if err := root.QueryRow(ctx, `select exists (select from pg_database where datname = $1)`, name).Scan(&exists); err != nil {
		return nil, "", err
	}
	if !exists {
		if _, err := root.Exec(ctx, "create database "+name); err != nil {
			return nil, "", err
		}
	}
	u, err := url.Parse(admin)
	if err != nil {
		return nil, "", err
	}
	u.Path = "/" + name
	db, err := pgxpool.New(ctx, u.String())
	if err == nil && !exists {
		err = fill(ctx, db)
	}
	return db, u.String(), err
}

type vowtro struct {
	base string
	http *http.Client
}

func (v *vowtro) call(method, path string, body, into any) error {
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequest(method, v.base+path, bytes.NewReader(b))
	if err != nil {
		return err
	}
	// Only banner choices look at this. They come from the company's own page.
	if strings.HasPrefix(path, "/public/banner") {
		req.Header.Set("Origin", companySite)
	}
	res, err := v.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	answer, err := io.ReadAll(res.Body)
	if err != nil {
		return err
	}
	if res.StatusCode/100 != 2 {
		return fmt.Errorf("%s %s: %d %s", method, path, res.StatusCode, answer)
	}
	if into == nil {
		return nil
	}
	return json.Unmarshal(answer, into)
}

type object = map[string]any

func (v *vowtro) connect(tools *demo.Tools, self, shopURL string) error {
	var session struct {
		NeedsSetup bool `json:"needs_setup"`
	}
	if err := v.call("GET", "/session", nil, &session); err != nil {
		return err
	}
	if session.NeedsSetup {
		if err := history(context.Background()); err != nil {
			return err
		}
		if err := v.seed(tools, self, shopURL); err != nil {
			return err
		}
	} else if err := v.call("POST", "/login", object{"email": "admin@demo.example", "password": password}, nil); err != nil {
		return errors.New("this Vowtro was not set up by the demo, so the demo leaves it alone")
	}
	var systems []struct{ ID, Name string }
	if err := v.call("GET", "/systems", nil, &systems); err != nil {
		return err
	}
	// An older demo gets the stores that were added since.
	for _, s := range demo.Stores {
		if slices.ContainsFunc(systems, func(x struct{ ID, Name string }) bool { return x.Name == s.Name() }) {
			continue
		}
		if err := v.add(s.System); err != nil {
			return err
		}
	}
	if session.NeedsSetup {
		if err := v.call("POST", "/requests", object{"kind": "withdrawal", "subject": object{"email": demo.People[0].Email},
			"purposes": []string{"marketing"}, "message": "Please stop sending me offers.", "verified_note": "Signed in to the shop"}, nil); err != nil {
			return err
		}
	}
	for _, s := range systems {
		if s.Name != "Email tool" {
			continue
		}
		var key struct {
			MatchKey string `json:"match_key"`
		}
		if err := v.call("GET", "/systems/"+s.ID+"/match-key", nil, &key); err != nil {
			return err
		}
		tools.SetMatchKey(key.MatchKey)
	}
	// Keys are only shown once, so each use gets a new one when the demo starts.
	var key struct{ Secret string }
	if err := v.call("POST", "/keys", object{"name": "Sign-up form", "scopes": []string{"consent:write"}}, &key); err != nil {
		return err
	}
	tools.VowtroKey = key.Secret
	if err := v.call("POST", "/keys", object{"name": "Recommendations service", "scopes": []string{"steps:confirm"}}, &key); err != nil {
		return err
	}
	go func(key string) { log.Fatal(tools.ReadEvents(context.Background(), key)) }(key.Secret)
	if err := v.call("PUT", "/modules/ai", object{"enabled": true}, nil); err != nil {
		return err
	}
	if err := v.call("POST", "/keys", object{"name": "Pretend assistant", "scopes": []string{"ai:read"}}, &key); err != nil {
		return err
	}
	tools.AssistantKey = key.Secret
	if err := v.sso(tools); err != nil {
		return err
	}
	if err := v.stamps(self); err != nil {
		return err
	}
	return v.panel(tools)
}

// add puts a system on the map and tries it.
func (v *vowtro) add(system object) error {
	var saved struct{ ID string }
	if err := v.call("POST", "/systems", system, &saved); err != nil {
		return err
	}
	return v.call("POST", "/systems/"+saved.ID+"/test", nil, nil)
}

// sso adds the pretend company's own sign-in, unless someone has set up another one.
func (v *vowtro) sso(tools *demo.Tools) error {
	var now struct{ On bool }
	if err := v.call("GET", "/sso", nil, &now); err != nil || now.On {
		return err
	}
	return v.call("PUT", "/sso", object{"name": demo.IDPName, "issuer": tools.IDP.Issuer, "client_id": demo.IDPClient, "secret": demo.IDPSecret}, nil)
}

// stamps lets the pretend time service sign the evidence, unless someone has chosen another one.
func (v *vowtro) stamps(self string) error {
	var now struct {
		Service struct{ URL string }
		Stamps  []object
	}
	if err := v.call("GET", "/evidence/stamps", nil, &now); err != nil || now.Service.URL != "" || len(now.Stamps) > 0 {
		return err
	}
	return v.call("PUT", "/evidence/stamps/service", object{"url": self + "/time"}, nil)
}

// panel shows Vowtro inside the pretend CRM, for Meera, who has two-step sign-in. It runs at each start, because the
// key and the secret in their app are only shown once.
func (v *vowtro) panel(tools *demo.Tools) error {
	meera := demo.Staff[0]
	var users []struct {
		ID, Email string
		TwoStep   bool `json:"two_step"`
	}
	if err := v.call("GET", "/users", nil, &users); err != nil {
		return err
	}
	known := false
	for _, u := range users {
		if u.Email != meera.Email {
			continue
		}
		known = true
		if u.TwoStep {
			if err := v.call("DELETE", "/users/"+u.ID+"/two-step", nil, nil); err != nil {
				return err
			}
		}
	}
	if !known {
		if err := v.call("POST", "/users", object{"name": meera.Name, "email": meera.Email, "role": "approver", "password": password}, nil); err != nil {
			return err
		}
	}
	jar, err := cookiejar.New(nil)
	if err != nil {
		return err
	}
	theirs := &vowtro{base: v.base, http: &http.Client{Jar: jar, Timeout: v.http.Timeout}}
	if err := theirs.call("POST", "/login", object{"email": meera.Email, "password": password}, nil); err != nil {
		return err
	}
	var app struct{ Secret string }
	if err := theirs.call("POST", "/two-step/start", object{"password": password}, &app); err != nil {
		return err
	}
	if tools.PhoneSecret, err = base32.StdEncoding.DecodeString(app.Secret); err != nil {
		return err
	}
	// The code before the current one, so that the one on the screen still works.
	if err := theirs.call("POST", "/two-step/confirm", object{"code": core.TOTP(tools.PhoneSecret, time.Now().Unix()/30-1)}, nil); err != nil {
		return err
	}
	var now struct {
		Plan struct{ Panel bool }
	}
	if err := v.call("GET", "/plan", nil, &now); err != nil {
		return err
	}
	if !now.Plan.Panel {
		log.Print("the CRM shows no panel, because this Vowtro is on a plan without it")
		return nil
	}
	if err := v.call("PUT", "/modules/panel", object{"enabled": true}, nil); err != nil {
		return err
	}
	if err := v.call("PUT", "/panel", object{"sites": []string{companySite}}, nil); err != nil {
		return err
	}
	var key struct{ Secret string }
	if err := v.call("POST", "/keys", object{"name": demo.CRMName, "scopes": []string{"panel:open"}}, &key); err != nil {
		return err
	}
	tools.PanelKey = key.Secret
	return nil
}

func demoKeys() (*crypt.Keys, error) {
	secret, err := base64.StdEncoding.DecodeString(os.Getenv("VOWTRO_SECRET_KEY"))
	if err != nil {
		return nil, err
	}
	return crypt.New(secret)
}

func (v *vowtro) seed(tools *demo.Tools, self, shopURL string) error {
	keys, err := demoKeys()
	if err != nil {
		return err
	}
	type step struct {
		method, path string
		body         any
	}
	steps := []step{{"POST", "/setup", object{"code": keys.SetupToken(), "company": "Pretend company", "name": "Mira Admin", "email": "admin@demo.example", "password": password}}}
	for _, u := range [][2]string{{"Arjun Approver", "approver"}, {"Vani Viewer", "viewer"}} {
		steps = append(steps, step{"POST", "/users", object{"name": u[0], "email": u[1] + "@demo.example", "role": u[1], "password": password}})
	}
	for _, module := range []string{"gdpr", "flags", "usage"} {
		steps = append(steps, step{"PUT", "/modules/" + module, object{"enabled": true}})
	}
	for _, p := range [][5]string{
		{"orders", "Orders", "Taking, delivering and billing orders", "contract", ""},
		{"marketing", "Marketing", "Newsletters and offers", "consent", ""},
		{"support", "Support", "Answering questions", "legitimate_interests", "Helping people who write to us"},
		{"reminders", "Reminders", "Telling you when something you liked is back in stock", "consent", ""},
	} {
		steps = append(steps, step{"PUT", "/purposes", object{"key": p[0], "name": p[1], "description": p[2], "legal_basis": p[3], "basis_note": p[4],
			"people": "Customers", "assessment": "not_needed", "assessment_note": "No profiling and no sensitive data"}})
	}
	for _, p := range demo.People {
		steps = append(steps, step{"POST", "/consents", object{"subject": object{"email": p.Email}, "purposes": []string{"marketing"}, "notice_version": "2026-12"}})
	}
	steps = append(steps,
		step{"PUT", "/vendors", object{"name": "Postbox Mail", "data_shared": "email addresses", "purpose": "sending newsletters", "contract": "signed", "renews_on": "2027-06-30",
			"country": "US", "safeguard": "contract_clauses", "purposes": []string{"marketing"}}},
		step{"PUT", "/vendors", object{"name": "Helpful Desk", "data_shared": "conversations", "purpose": "customer support", "contract": "requested",
			"country": "US", "purposes": []string{"support"}}},
		step{"PUT", "/records/controller", object{"name": "Pretend Company Pvt Ltd", "address": "12 Example Road, Pune, India", "contact": "privacy@demo.example",
			"representative": "Example Rep GmbH, Berlin", "security": "Encryption, two-step sign-in and daily backups"}},
		step{"PUT", "/flags", object{"key": "new-checkout", "description": "Shorter checkout", "enabled": true, "rollout": 25, "rules": []object{{"attribute": "country", "op": "is", "values": []string{"IN"}}}}},
		step{"POST", "/endpoints", object{"url": self + "/events", "events": []string{"request.completed", "consent.granted", "consent.withdrawn", "data.returned", "use.resumed"}}},
	)
	for _, s := range steps {
		if err := v.call(s.method, s.path, s.body, nil); err != nil {
			return err
		}
	}

	ids := map[string]string{}
	systems := tools.Systems(self, shopURL)
	for _, s := range systems {
		var saved struct{ ID string }
		if err := v.call("POST", "/systems", s, &saved); err != nil {
			return err
		}
		ids[s["name"].(string)] = saved.ID
		if s["kind"] != "manual" {
			if err := v.call("POST", "/systems/"+saved.ID+"/test", nil, nil); err != nil {
				return err
			}
		}
	}
	// Two of the three services are on the map. Vowtro finds the third by itself.
	for _, d := range [][2]string{{"payments", "Payments"}, {"delivery", "Delivery"}} {
		if err := v.addService(ids, d[0], d[1]); err != nil {
			return err
		}
	}
	for _, s := range []object{
		{"name": "Google Analytics", "area": "Marketing", "data_fields": []string{"device identifiers", "pages visited"}, "purposes": []string{"marketing"}},
		{"name": "AI support bot", "area": "Support", "data_fields": []string{"conversations"}, "purposes": []string{"support"}},
	} {
		s["kind"], s["identity"] = "manual", "email"
		var saved struct{ ID string }
		if err := v.call("POST", "/systems", s, &saved); err != nil {
			return err
		}
		ids[s["name"].(string)] = saved.ID
	}
	shop := systems[0]
	delete(shop, "config")
	shop["links_to"] = []string{ids["Email tool"], ids["Support desk"], ids["Accounts"], ids["Google Analytics"]}
	if err := v.call("PUT", "/systems/"+ids["Support desk"], supportWithBot(systems[2], ids["AI support bot"]), nil); err != nil {
		return err
	}
	if err := v.call("POST", "/systems/"+ids["Support desk"]+"/test", nil, nil); err != nil {
		return err
	}
	if err := v.call("PUT", "/systems/"+ids["Shop database"], shop, nil); err != nil {
		return err
	}
	if err := v.call("POST", "/systems/"+ids["Shop database"]+"/test", nil, nil); err != nil {
		return err
	}
	if err := v.languages(); err != nil {
		return err
	}
	if err := v.website(); err != nil {
		return err
	}
	if err := v.asking(); err != nil {
		return err
	}
	if err := v.call("POST", "/suggestions/scan", nil, nil); err != nil {
		return err
	}
	return v.controls()
}

// controls fills in part of the SOC 2 list, the way a company that has just begun would have it.
func (v *vowtro) controls() error {
	if err := v.call("PUT", "/modules/soc2", object{"enabled": true}, nil); err != nil {
		return err
	}
	for key, note := range map[string]string{
		"VC-01": "Everyone signed the code in the staff handbook",
		"VC-02": "Security was on the agenda of the yearly meeting",
		"VC-03": "The chart and the duties are in the handbook",
		"VC-06": "All six policies were read again and shared",
		"VC-08": "The risk list has 14 items, each with an owner",
		"VC-11": "Checked the last three joiners and one leaver",
		"VC-13": "Two-step sign-in is required for the cloud, code and email",
		"VC-16": "Only the web server is open to the internet",
		"VC-17": "Disk encryption is on and the site only answers on HTTPS",
		"VC-20": "Looked at the alert rules and one alert from last week",
		"VC-22": "The main branch needs a review and passing tests",
	} {
		if err := v.call("POST", "/controls/"+key+"/review", object{"state": "working", "owner": "Mira Admin", "note": note}, nil); err != nil {
			return err
		}
	}
	if err := v.call("POST", "/controls/VC-05/review", object{"state": "gap", "owner": "Arjun Approver", "note": "Two people have not finished the training. They will by the end of the month."}, nil); err != nil {
		return err
	}
	return v.call("POST", "/controls/check", nil, nil)
}

func supportWithBot(support object, bot string) object {
	delete(support, "config")
	support["links_to"] = []string{bot}
	return support
}

// addService adds a database the way the "Add databases" screen does, then allows deletion.
func (v *vowtro) addService(ids map[string]string, database, name string) error {
	var s object
	if err := v.call("POST", "/databases", object{"system_id": ids["Shop database"], "database": database, "name": name,
		"area": "Shop", "purposes": []string{"orders"}}, &s); err != nil {
		return err
	}
	ids[name] = s["id"].(string)
	if err := v.call("PUT", "/systems/"+ids[name], object{"name": name, "area": "Shop", "kind": "postgres", "identity": s["identity"],
		"data_fields": s["data_fields"], "purposes": []string{"orders"}, "retention": "8 years, for tax", "allow_delete": true}, nil); err != nil {
		return err
	}
	return v.call("POST", "/systems/"+ids[name]+"/test", nil, nil)
}

// languages turns on some that differ a lot: other scripts, long words, and one that runs from right to left.
func (v *vowtro) languages() error {
	on := []object{{"code": "en"}}
	for _, l := range [][5]string{
		{"hi", "ऑफ़र और समाचार", "हमारे न्यूज़लेटर और ऑफ़र", "याद दिलाना", "जब आपकी पसंद की चीज़ फिर से मिलने लगे"},
		{"ta", "சலுகைகளும் செய்திகளும்", "எங்கள் செய்திமடலும் சலுகைகளும்", "நினைவூட்டல்கள்", "நீங்கள் விரும்பிய பொருள் மீண்டும் கிடைக்கும்போது சொல்ல"},
		{"de", "Angebote und Neuigkeiten", "Unser Newsletter und unsere Angebote", "Erinnerungen", "Wenn etwas, das Ihnen gefiel, wieder da ist"},
		{"ar", "العروض والأخبار", "نشرتنا البريدية وعروضنا", "التذكيرات", "عندما يتوفر مجددًا شيء أعجبك"},
	} {
		on = append(on, object{"code": l[0], "uses": object{
			"marketing": object{"name": l[1], "description": l[2]}, "reminders": object{"name": l[3], "description": l[4]},
		}})
	}
	return v.call("PUT", "/languages", object{"own": "en", "on": on}, nil)
}

// asking opens the consent page and connects the pretend WhatsApp account.
func (v *vowtro) asking() error {
	if err := v.call("PUT", "/consent-page", object{"open": true, "purposes": []string{"marketing", "reminders"}}, nil); err != nil {
		return err
	}
	if err := v.call("PUT", "/whatsapp", object{"phone_id": demo.WhatsAppPhoneID, "token": demo.WhatsAppToken, "app_secret": demo.WhatsAppAppSecret}, nil); err != nil {
		return err
	}
	// Two people from an older list. Only the first can be proven.
	return v.call("POST", "/consents/import", object{"save": true, "csv": "email,purpose,agreed_at,notice,how\n" +
		"leela@example.com,marketing,2025-11-02,2025-10,Ticked the box at checkout\nomar@example.com,marketing,,,\n"}, nil)
}

// teamTools connects two of the pretend company's own tools. They need the plan that website sets.
func (v *vowtro) teamTools() error {
	if err := v.call("POST", "/endpoints", object{"kind": "slack", "name": "#privacy", "fields": object{"url": demo.SlackAddress},
		"events": []string{"request.needs_review", "request.needs_approval", "request.completed", "task.needs_person", "data.returned", "incident.opened", "system.failing", "system.working"}}, nil); err != nil {
		return err
	}
	return v.call("POST", "/endpoints", object{"kind": "jira", "name": "Privacy board", "events": []string{"task.needs_person", "task.failed", "data.returned"},
		"fields": object{"site": demo.JiraSite, "email": demo.JiraEmail, "token": demo.JiraToken, "project": "PRIV", "type": "Task"}}, nil)
}

// website puts the cookie banner on the pretend company's page and publishes a first notice.
func (v *vowtro) website() error {
	if err := v.growth(); err != nil {
		return err
	}
	if err := v.teamTools(); err != nil {
		return err
	}
	var saved struct{ Banner object }
	if err := v.call("GET", "/banner", nil, &saved); err != nil {
		return err
	}
	delete(saved.Banner, "version")
	saved.Banner["sites"] = []string{companySite}
	if err := v.call("PUT", "/banner", saved.Banner, nil); err != nil {
		return err
	}
	// A few answers, so the numbers have something to show.
	for i := range 24 {
		action, allowed := "accept", []string{"necessary", "analytics", "marketing"}
		switch {
		case i%3 == 1:
			action, allowed = "reject", allowed[:1]
		case i%8 == 0:
			action, allowed = "choose", allowed[:2]
		}
		if err := v.call("POST", "/public/banner/choices", object{"visitor": fmt.Sprintf("00000000-0000-4000-8000-%012d", i), "action": action, "allowed": allowed, "version": 1}, nil); err != nil {
			return err
		}
	}
	var notice struct{ Drafts map[string][]object }
	if err := v.call("GET", "/notice", nil, &notice); err != nil {
		return err
	}
	return v.call("POST", "/notice", object{"sections": notice.Drafts["en"], "translations": object{"hi": notice.Drafts["hi"], "ar": notice.Drafts["ar"]}}, nil)
}
