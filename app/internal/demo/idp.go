package demo

import (
	"cmp"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	_ "embed" // for idp.html
	"encoding/base64"
	"encoding/json"
	"html/template"
	"math/big"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/rivetron/vowtro/internal/crypt"
)

// The pretend company's sign-in provider: just enough OpenID Connect to try single sign-on. It never asks for a
// password, so use it for nothing else.

const (
	IDPName   = "Harbour ID"
	IDPClient = "vowtro"
	IDPSecret = "demo-sign-in-secret"
)

// Accounts are the people at the provider. Karan has one too, but is not on the Vowtro team.
var Accounts = append([]Employee{{"mira", "Mira Admin", "admin@demo.example", "an admin in Vowtro"}}, Staff...)

type idp struct {
	// Issuer is where Vowtro's server finds the provider, and Public where a browser does.
	Issuer, Public string
	// Change lets a test tamper with what the provider says, just before it says so.
	Change func(claims map[string]any)

	key   *rsa.PrivateKey
	codes map[string]idpCode
}

type idpCode struct {
	claims    map[string]any
	challenge string
}

//go:embed idp.html
var idpHTML string

var idpPage = template.Must(template.New("").Parse(idpHTML))

func (t *Tools) idpRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /idp/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		answer(w, map[string]any{"issuer": t.IDP.Issuer, "authorization_endpoint": t.IDP.Public + "/authorize", "token_endpoint": t.IDP.Issuer + "/token",
			"jwks_uri": t.IDP.Issuer + "/keys", "id_token_signing_alg_values_supported": []string{"RS256"}})
	})
	mux.HandleFunc("GET /idp/keys", func(w http.ResponseWriter, _ *http.Request) {
		public := t.IDP.key.PublicKey
		answer(w, map[string]any{"keys": []any{map[string]string{"kty": "RSA", "alg": "RS256", "use": "sig", "kid": "demo",
			"n": b64(public.N.Bytes()), "e": b64(big.NewInt(int64(public.E)).Bytes())}}})
	})
	mux.HandleFunc("GET /idp/authorize", func(w http.ResponseWriter, r *http.Request) {
		if !t.idpKnows(r) {
			http.Error(w, "this sign-in was not started by the demo's Vowtro", http.StatusBadRequest)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		idpPage.Execute(w, map[string]any{"Name": IDPName, "Accounts": Accounts})
	})
	mux.HandleFunc("POST /idp/authorize", t.idpChoose)
	mux.HandleFunc("POST /idp/token", t.idpToken)
}

func (t *Tools) idpKnows(r *http.Request) bool {
	q := r.URL.Query()
	return q.Get("client_id") == IDPClient && strings.HasPrefix(q.Get("redirect_uri"), t.VowtroURL+"/") && q.Get("code_challenge_method") == "S256"
}

// idpChoose goes back to Vowtro with a code for the account that was picked.
func (t *Tools) idpChoose(w http.ResponseWriter, r *http.Request) {
	i := slices.IndexFunc(Accounts, func(e Employee) bool { return e.Key == r.PostFormValue("as") })
	back, err := url.Parse(r.URL.Query().Get("redirect_uri"))
	if i < 0 || err != nil || !t.idpKnows(r) {
		http.Error(w, "pick one of the accounts", http.StatusBadRequest)
		return
	}
	me, now, code := Accounts[i], time.Now(), crypt.Token("")
	claims := map[string]any{"iss": t.IDP.Issuer, "aud": IDPClient, "sub": "harbour-" + me.Key, "email": me.Email, "email_verified": true, "name": me.Name,
		"nonce": r.URL.Query().Get("nonce"), "iat": now.Unix(), "exp": now.Add(5 * time.Minute).Unix()}
	t.mu.Lock()
	t.IDP.codes[code] = idpCode{claims, r.URL.Query().Get("code_challenge")}
	t.mu.Unlock()
	back.RawQuery = url.Values{"code": {code}, "state": {r.URL.Query().Get("state")}}.Encode()
	http.Redirect(w, r, back.String(), http.StatusSeeOther)
}

func (t *Tools) idpToken(w http.ResponseWriter, r *http.Request) {
	id, secret, _ := r.BasicAuth()
	t.mu.Lock()
	code, ok := t.IDP.codes[r.PostFormValue("code")]
	delete(t.IDP.codes, r.PostFormValue("code"))
	t.mu.Unlock()
	proof := sha256.Sum256([]byte(r.PostFormValue("code_verifier")))
	if !ok || cmp.Or(id, r.PostFormValue("client_id")) != IDPClient || cmp.Or(secret, r.PostFormValue("client_secret")) != IDPSecret || b64(proof[:]) != code.challenge {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte(`{"error":"invalid_grant"}`))
		return
	}
	if t.IDP.Change != nil {
		t.IDP.Change(code.claims)
	}
	body, err := json.Marshal(code.claims)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	signed := b64([]byte(`{"alg":"RS256","kid":"demo"}`)) + "." + b64(body)
	sum := sha256.Sum256([]byte(signed))
	signature, err := rsa.SignPKCS1v15(nil, t.IDP.key, crypto.SHA256, sum[:])
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	answer(w, map[string]any{"access_token": "none", "token_type": "Bearer", "expires_in": 300, "id_token": signed + "." + b64(signature)})
}

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

func newIDP() idp {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		panic(err)
	}
	return idp{key: key, codes: map[string]idpCode{}}
}
