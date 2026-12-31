// Part of the commercial edition of Vowtro, not under the AGPL: see LICENSING.md.

//go:build ee

package demo

import (
	"crypto/ed25519"
	"encoding/base64"
	"os"
	"strings"
	"testing"

	"github.com/rivetron/vowtro/internal/licence"
)

// The demo image has to be built with the key that signs the demo's licence.
func TestDemoStackUsesTheDemoKey(t *testing.T) {
	b, err := os.ReadFile("../../../deploy/demo.yaml")
	if err != nil {
		t.Skip("the deploy folder is not here")
	}
	public := base64.StdEncoding.EncodeToString(LicenceKey().Public().(ed25519.PublicKey))
	if public != licence.DemoKey {
		t.Fatalf("set licence.DemoKey to %s", public)
	}
	if !strings.Contains(string(b), public) {
		t.Fatalf("set LICENCE_KEY in deploy/demo.yaml to %s", public)
	}
}
