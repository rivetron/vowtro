package demo

import (
	"bytes"
	"cmp"
	_ "embed" // for crm.html
	"encoding/json"
	"html/template"
	"io"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/rivetron/vowtro/internal/core"
)

// CRMName is how the evidence calls the pretend company's own platform.
const CRMName = "Harbour CRM"

type Employee struct{ Key, Name, Email, Job string }

// Staff work in the pretend CRM. Karan is not on the Vowtro team, so the panel turns them away.
var Staff = []Employee{
	{"meera", "Meera Iyer", "meera@demo.example", "an approver in Vowtro"},
	{"vani", "Vani Viewer", "viewer@demo.example", "a viewer in Vowtro"},
	{"karan", "Karan Shah", "karan@demo.example", "not on the Vowtro team"},
}

const crmCookie = "harbour_crm"

//go:embed crm.html
var crmHTML string

var crmPage = template.Must(template.New("").Parse(crmHTML))

func (t *Tools) crmRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /crm", func(w http.ResponseWriter, r *http.Request) {
		as := cmp.Or(r.FormValue("as"), Staff[0].Key)
		i := max(0, slices.IndexFunc(Staff, func(s Employee) bool { return s.Key == as }))
		http.SetCookie(w, &http.Cookie{Name: crmCookie, Value: Staff[i].Key, Path: "/crm", HttpOnly: true, SameSite: http.SameSiteStrictMode})
		w.Header().Set("Cache-Control", "no-store")
		crmPage.Execute(w, map[string]any{"Vowtro": t.VowtroURL, "Name": CRMName, "Staff": Staff, "Me": Staff[i], "People": People})
	})
	mux.HandleFunc("POST /crm/token", t.crmToken)
	// A phone with an authenticator app, for the one person here who has two-step sign-in.
	mux.HandleFunc("GET /crm/phone", func(w http.ResponseWriter, _ *http.Request) {
		now := time.Now().Unix()
		answer(w, map[string]any{"code": core.TOTP(t.PhoneSecret, now/30), "seconds": 30 - now%30})
	})
}

// crmToken is all a customer writes for the panel: their own sign-in says who it is, and their key asks for a token.
func (t *Tools) crmToken(w http.ResponseWriter, r *http.Request) {
	me, err := r.Cookie(crmCookie)
	if err != nil {
		http.Error(w, `{"error":"Sign in to the CRM first."}`, http.StatusUnauthorized)
		return
	}
	email := ""
	for _, s := range Staff {
		if s.Key == me.Value {
			email = s.Email
		}
	}
	ask := map[string]any{"email": email}
	// On a contact's page, the card is about that contact. A real CRM checks here that this employee may see them.
	if i, err := strconv.Atoi(r.FormValue("contact")); err == nil && i >= 0 && i < len(People) {
		ask["person"] = map[string]string{"email": People[i].Email}
	}
	body, err := json.Marshal(ask)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodPost, t.VowtroAPI+"/api/v1/panel/sessions", bytes.NewReader(body))
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	req.Header.Set("Authorization", "Bearer "+t.PanelKey)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		http.Error(w, `{"error":"Vowtro cannot be reached."}`, http.StatusBadGateway)
		return
	}
	defer res.Body.Close()
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(res.StatusCode)
	io.Copy(w, res.Body)
}
