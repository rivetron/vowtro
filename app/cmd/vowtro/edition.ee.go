// Part of the commercial edition of Vowtro, not under the AGPL: see LICENSING.md.

//go:build ee

package main

import (
	"github.com/rivetron/vowtro/internal/config"
	"github.com/rivetron/vowtro/internal/licence"
)

// licenceKey is the public key that licences are checked against. It is set at build time.
var licenceKey string

// useLicences says whether this is the demo build.
func useLicences(cfg *config.Config) (demo bool) {
	demo = licenceKey == licence.DemoKey
	cfg.LicenceKey, cfg.TwoStepOptional = licenceKey, demo
	return demo
}
