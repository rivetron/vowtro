package demo

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/rivetron/vowtro/internal/crypt"
)

// The pretend company's WhatsApp account. Meta gives these out for a real one.
const (
	WhatsAppPhoneID   = "100000000000001"
	WhatsAppToken     = "demo-whatsapp-token"
	WhatsAppAppSecret = "demo-whatsapp-app-secret"
	whatsAppNumber    = "+91 98000 00000"
)

// Button is one choice in a WhatsApp message.
type Button struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

// Line is one message in a chat. Mine means the person wrote it.
type Line struct {
	Mine    bool     `json:"mine"`
	Text    string   `json:"text"`
	Buttons []Button `json:"buttons"`
}

// phoneRoutes play Meta's API and a phone, so WhatsApp can be tried without an account.
func (t *Tools) phoneRoutes(mux *http.ServeMux) {
	meta := func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer "+WhatsAppToken || r.PathValue("id") != WhatsAppPhoneID {
				refuse(w, http.StatusUnauthorized, "Invalid OAuth access token.")
				return
			}
			next(w, r)
		}
	}
	mux.HandleFunc("GET /graph/{id}", meta(func(w http.ResponseWriter, _ *http.Request) {
		answer(w, map[string]string{"id": WhatsAppPhoneID, "display_phone_number": whatsAppNumber, "verified_name": "Pretend company"})
	}))
	mux.HandleFunc("POST /graph/{id}/messages", meta(t.deliver))
	mux.HandleFunc("GET /phone/{number}", func(w http.ResponseWriter, r *http.Request) {
		phone.Execute(w, map[string]any{"People": People, "Text": r.FormValue("text"), "From": r.FormValue("from")})
	})
	mux.HandleFunc("GET /chat/{from}", func(w http.ResponseWriter, r *http.Request) { answer(w, t.Chat(r.PathValue("from"))) })
	mux.HandleFunc("POST /chat/{from}", func(w http.ResponseWriter, r *http.Request) {
		var in Button
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&in); err != nil {
			http.Error(w, "bad JSON", http.StatusBadRequest)
			return
		}
		if err := t.Say(r.PathValue("from"), in.ID, in.Title); err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		answer(w, map[string]bool{"ok": true})
	})
}

func refuse(w http.ResponseWriter, status int, message string) {
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"message": message, "code": status}})
}

// deliver takes a message for a person and refuses what Meta would refuse.
func (t *Tools) deliver(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Product string                `json:"messaging_product"`
		To      string                `json:"to"`
		Type    string                `json:"type"`
		Text    struct{ Body string } `json:"text"`
		Inter   struct {
			Type   string                `json:"type"`
			Body   struct{ Text string } `json:"body"`
			Action struct {
				Button  string `json:"button"`
				Buttons []struct {
					Type  string `json:"type"`
					Reply Button `json:"reply"`
				} `json:"buttons"`
				Sections []struct {
					Title string   `json:"title"`
					Rows  []Button `json:"rows"`
				} `json:"sections"`
			} `json:"action"`
		} `json:"interactive"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.Product != "whatsapp" || in.To == "" {
		refuse(w, http.StatusBadRequest, "(#100) Invalid parameter")
		return
	}
	line := Line{Text: in.Text.Body, Buttons: []Button{}}
	limit, title, id := 4096, 0, 0
	if in.Type == "interactive" {
		line.Text = in.Inter.Body.Text
		if in.Inter.Type == "button" {
			limit, title, id = 1024, 20, 256
			for _, b := range in.Inter.Action.Buttons {
				line.Buttons = append(line.Buttons, b.Reply)
			}
		} else {
			title, id = 24, 200
			for _, s := range in.Inter.Action.Sections {
				line.Buttons = append(line.Buttons, s.Rows...)
			}
		}
		most := map[string]int{"button": 3, "list": 10}[in.Inter.Type]
		if len(line.Buttons) == 0 || len(line.Buttons) > most || utf8.RuneCountInString(in.Inter.Action.Button) > 20 {
			refuse(w, http.StatusBadRequest, "(#131009) Parameter value is not valid")
			return
		}
	}
	for i, b := range line.Buttons {
		same := slices.ContainsFunc(line.Buttons[:i], func(o Button) bool { return o.Title == b.Title || o.ID == b.ID })
		if b.Title == "" || same || utf8.RuneCountInString(b.Title) > title || len(b.ID) > id {
			refuse(w, http.StatusBadRequest, "(#131009) Parameter value is not valid")
			return
		}
	}
	if line.Text == "" || utf8.RuneCountInString(line.Text) > limit {
		refuse(w, http.StatusBadRequest, "(#131009) Parameter value is not valid")
		return
	}
	t.mu.Lock()
	t.chats[in.To] = append(t.chats[in.To], line)
	t.mu.Unlock()
	answer(w, map[string]any{"messaging_product": "whatsapp", "messages": []map[string]string{{"id": crypt.Token("wamid.")}}})
}

func (t *Tools) Chat(from string) []Line {
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]Line{}, t.chats[from]...)
}

// Say sends what a person typed, or the button they pressed, the way Meta does: signed, and twice.
func (t *Tools) Say(from, button, text string) error {
	t.mu.Lock()
	t.chats[from] = append(t.chats[from], Line{Mine: true, Text: text, Buttons: []Button{}})
	t.mu.Unlock()
	message := map[string]any{"from": from, "id": crypt.Token("wamid."), "timestamp": fmt.Sprint(time.Now().Unix()), "type": "text", "text": map[string]string{"body": text}}
	if button != "" {
		delete(message, "text")
		message["type"] = "interactive"
		message["interactive"] = map[string]any{"type": "button_reply", "button_reply": Button{button, text}}
	}
	body, err := json.Marshal(map[string]any{"object": "whatsapp_business_account", "entry": []any{map[string]any{"changes": []any{map[string]any{
		"field": "messages", "value": map[string]any{"messaging_product": "whatsapp", "metadata": map[string]string{"phone_number_id": WhatsAppPhoneID},
			"messages": []any{message}}}}}}})
	if err != nil {
		return err
	}
	for range 2 {
		req, err := http.NewRequest(http.MethodPost, strings.TrimRight(t.VowtroAPI, "/")+"/api/v1/public/whatsapp", bytes.NewReader(body))
		if err != nil {
			return err
		}
		req.Header.Set("X-Hub-Signature-256", "sha256="+hex.EncodeToString(crypt.HMAC([]byte(WhatsAppAppSecret), string(body))))
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			return err
		}
		b, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != http.StatusOK {
			return fmt.Errorf("Vowtro answered %d: %s", res.StatusCode, b)
		}
	}
	return nil
}

var phone = template.Must(template.New("").Parse(`<!doctype html><html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width">
<title>Pretend phone</title><link rel="icon" href="data:,">
<style>body{font:16px/1.45 system-ui;margin:0;background:#d9d3c9;color:#1f1230}main{max-width:26rem;margin:0 auto;height:100dvh;display:flex;flex-direction:column;background:#efe7dc}
header{background:#1f1230;color:#fff;padding:.75rem 1rem}header select{font:inherit;margin-top:.25rem;width:100%;padding:.4rem;border-radius:.5rem}
#chat{flex:1;overflow:auto;padding:1rem;display:flex;flex-direction:column;gap:.5rem}
.m{max-width:85%;padding:.5rem .75rem;border-radius:.75rem;background:#fff;white-space:pre-wrap;overflow-wrap:anywhere;align-self:start}.mine{align-self:end;background:#d6f5c9}
.b{display:flex;flex-direction:column;gap:.25rem;margin-top:.5rem}button{font:inherit;padding:.6rem 1rem;border:0;border-radius:.6rem;background:#6f32d2;color:#fff;cursor:pointer}
.b button{background:#ece4f8;color:#4b1c99}form{display:flex;gap:.5rem;padding:.75rem}form input{flex:1;min-width:0;font:inherit;padding:.6rem;border:1px solid #b9aec8;border-radius:.6rem}</style>
<main><header>Pretend phone<label><select id="who" aria-label="Whose phone">{{with .From}}<option value="{{.}}">Someone new, {{.}}</option>{{end}}{{range .People}}<option value="{{.Phone}}">{{.Name}}, {{.Phone}}</option>{{end}}</select></label></header>
<div id="chat" aria-live="polite"></div>
<form><input name="text" aria-label="Message" autocomplete="off" value="{{.Text}}"><button>Send</button></form></main>
<script>
const who=document.getElementById("who"),chat=document.getElementById("chat"),form=document.querySelector("form");let shown="";
const from=()=>who.value.replace(/\D/g,"");
async function say(title,id=""){await fetch("/chat/"+from(),{method:"POST",body:JSON.stringify({id,title})});draw()}
async function draw(){const lines=await(await fetch("/chat/"+from())).json(),now=JSON.stringify(lines);if(now===shown)return;shown=now;chat.replaceChildren();
for(const[i,l]of lines.entries()){const m=document.createElement("div");m.className="m"+(l.mine?" mine":"");
for(const part of l.text.split(/(https?:\/\/\S+)/)){if(/^https?:/.test(part)){const a=document.createElement("a");a.href=part;a.textContent=part.length>60?part.slice(0,57)+"…":part;m.append(a)}else m.append(part)}
if(l.buttons.length&&i===lines.length-1){const b=document.createElement("div");b.className="b";for(const x of l.buttons){const k=document.createElement("button");k.textContent=x.title;k.onclick=()=>say(x.title,x.id);b.append(k)}m.append(b)}
chat.append(m)}chat.scrollTop=chat.scrollHeight}
form.onsubmit=e=>{e.preventDefault();const t=form.text.value.trim();form.text.value="";if(t)say(t)};who.onchange=()=>{shown="";draw()};setInterval(draw,700);draw()
</script></html>`))
