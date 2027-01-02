// Part of the commercial edition of Vowtro, not under the AGPL: see LICENSING.md.

//go:build ee

package licence

import (
	"crypto/ed25519"
	"encoding/base64"
	"strings"
	"testing"
	"time"
)

func TestOnlyTheRightKeySigns(t *testing.T) {
	pub, private, _ := ed25519.GenerateKey(nil)
	_, other, _ := ed25519.GenerateKey(nil)
	public := base64.StdEncoding.EncodeToString(pub)
	want := Licence{Company: "Shopwell", Install: "0123456789ABCDEF", Plan: "starter", Expires: time.Date(2027, 1, 2, 0, 0, 0, 0, time.UTC)}
	key, err := Sign(private, want)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := Read(public, " "+key+"\n"); err != nil || got != want {
		t.Fatal(got, err)
	}
	forged, _ := Sign(other, want)
	body, signature, _ := strings.Cut(key, ".")
	better, _ := Sign(private, Licence{Company: "Shopwell", Plan: "growth", Expires: want.Expires})
	swapped, _, _ := strings.Cut(better, ".")
	for _, bad := range []string{"", "vtl_", "vtl_.", body, forged, swapped + "." + signature, key + "x"} {
		if _, err := Read(public, bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	if _, err := Read("", key); err == nil {
		t.Error("a build without a public key accepted a licence")
	}
}
