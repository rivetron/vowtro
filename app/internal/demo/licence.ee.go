// Part of the commercial edition of Vowtro, not under the AGPL: see LICENSING.md.

//go:build ee

package demo

import (
	"crypto/ed25519"
	"crypto/sha256"
)

// LicenceKey signs licences for the demo only. Anyone can work it out, so the image customers get must be
// built with a different public key.
func LicenceKey() ed25519.PrivateKey {
	seed := sha256.Sum256([]byte("vowtro demo licences, worth nothing elsewhere"))
	return ed25519.NewKeyFromSeed(seed[:])
}
