package core

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/rivetron/vowtro/internal/connector"
)

func TestSecretsStayOutOfACopy(t *testing.T) {
	var dropped []string
	got := withoutSecrets(json.RawMessage(`{"id":1234567890123456789,"passwordHash":"x","pin_code":"560001","tokens_earned":4,
		"profile":{"api_key":"k","city":"Pune"},"visits":[{"session id":"s","page":"/"}],"cart":"{\"items\":2,\"otp\":\"1\"}","note":"{not json","empty":null}`),
		func(name string) { dropped = append(dropped, name) })
	want := `{"id":1234567890123456789,"pin_code":"560001","tokens_earned":4,"profile":{"city":"Pune"},"visits":[{"page":"/"}],"cart":{"items":2},"note":"{not json","empty":null}`
	if string(got) != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	if !slices.Equal(dropped, []string{"passwordHash", "api_key", "session id", "otp"}) {
		t.Errorf("dropped %v", dropped)
	}
}

func TestSecretsBehindAKey(t *testing.T) {
	for in, want := range map[string]string{
		`{"key":"reset_token:5","value":"abc"}`:                    `{"key":"reset_token:5"}`,
		`{"key":"session:5:phone","value":{"city":"Pune"}}`:        `{"key":"session:5:phone","value":{"city":"Pune"}}`,
		`{"id":1,"meta_key":"session_tokens","meta_value":"a:1"}`:  `{"id":1,"meta_key":"session_tokens"}`,
		`{"id":1,"meta_key":"nickname","meta_value":"Asha"}`:       `{"id":1,"meta_key":"nickname","meta_value":"Asha"}`,
		`{"value":4,"at":"2026-12-28T00:00:00Z","device":"phone"}`: `{"value":4,"at":"2026-12-28T00:00:00Z","device":"phone"}`,
	} {
		if got := withoutSecrets(json.RawMessage(in), func(string) {}); string(got) != want {
			t.Errorf("got %s, want %s", got, want)
		}
	}
}

func TestLeavingThingsOut(t *testing.T) {
	file := func() PersonFile {
		rows := func(s string) []json.RawMessage { return []json.RawMessage{json.RawMessage(s)} }
		return PersonFile{Systems: []FileSystem{
			{"1", "Shop", []connector.Records{{Table: "customers", Rows: rows(`{"name":"Asha","agent":"Ravi"}`)}, {Table: "orders", Rows: rows(`{"id":1}`)}}},
			{"2", "Desk", []connector.Records{{Table: "notes", Rows: rows(`{"id":1}`)}}},
		}}
	}
	f := file()
	if err := f.without([]LeaveOut{{"1", "customers", "agent"}, {"1", "orders", ""}, {"2", "", ""}}); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(f.Systems)
	if string(b) != `[{"system":"Shop","tables":[{"table":"customers","rows":[{"name":"Asha"}]}]}]` {
		t.Errorf("left %s", b)
	}
	if !slices.Equal(f.LeftOut, []string{"Shop: customers.agent", "Shop: orders", "Desk"}) {
		t.Errorf("named %v", f.LeftOut)
	}
	// Something that is not there must not look as if it was taken out.
	f = file()
	if err := f.without([]LeaveOut{{"1", "gone", ""}}); err == nil {
		t.Error("left out a table that does not exist")
	}
}
