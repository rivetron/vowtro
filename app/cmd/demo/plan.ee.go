// Part of the commercial edition of Vowtro, not under the AGPL: see LICENSING.md.

//go:build ee

package main

import (
	"time"

	"github.com/rivetron/vowtro/internal/demo"
	"github.com/rivetron/vowtro/internal/licence"
)

// growth puts the pretend company on the Growth plan.
func (v *vowtro) growth() error {
	var plan struct{ Install string }
	if err := v.call("GET", "/plan", nil, &plan); err != nil {
		return err
	}
	key, err := licence.Sign(demo.LicenceKey(), licence.Licence{Company: "Pretend company", Install: plan.Install, Plan: "growth", Expires: time.Now().AddDate(1, 0, 0)})
	if err != nil {
		return err
	}
	return v.call("PUT", "/plan", object{"licence": key}, nil)
}
