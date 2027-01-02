// Part of the commercial edition of Vowtro, not under the AGPL: see LICENSING.md.

//go:build ee

// Package licence signs and reads the keys that switch on a paid plan. A key is checked offline, so an
// instance never has to call home.
package licence

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

type Licence struct {
	Company string `json:"company"`
	// Install is the code of the one installation the key works on.
	Install string `json:"install"`
	Plan    string `json:"plan"`
	// TeamTools and ExtraSites are add-ons to a plan that does not have them.
	TeamTools  bool      `json:"team_tools,omitempty"`
	ExtraSites int       `json:"extra_sites,omitempty"`
	Expires    time.Time `json:"expires"`
}

const prefix = "vtl_"

// DemoKey is the public half of the demo's key pair. Anyone can work out the private half, so a build that
// trusts it must stay on its own machine.
const DemoKey = "XFPuLVOu1KBsSzkjZzWqpxShhECOOLUaSvYmc+Uz8n0="

var encoding = base64.RawURLEncoding

func Sign(key ed25519.PrivateKey, l Licence) (string, error) {
	body, err := json.Marshal(l)
	if err != nil {
		return "", err
	}
	return prefix + encoding.EncodeToString(body) + "." + encoding.EncodeToString(ed25519.Sign(key, body)), nil
}

// Read checks a key against the public half, given in base64. It does not check the expiry.
func Read(public, key string) (Licence, error) {
	var l Licence
	wrong := errors.New("this licence key is not valid")
	pub, err := base64.StdEncoding.DecodeString(public)
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return l, errors.New("this build cannot check licence keys")
	}
	body, signature, ok := strings.Cut(strings.TrimPrefix(strings.TrimSpace(key), prefix), ".")
	if !ok {
		return l, wrong
	}
	b, err := encoding.DecodeString(body)
	if err != nil {
		return l, wrong
	}
	s, err := encoding.DecodeString(signature)
	if err != nil || !ed25519.Verify(pub, b, s) {
		return l, wrong
	}
	return l, json.Unmarshal(b, &l)
}
