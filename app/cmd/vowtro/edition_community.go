//go:build !ee

package main

import "github.com/rivetron/vowtro/internal/config"

// useLicences changes nothing, because this edition has no licence keys and no demo build.
func useLicences(*config.Config) (demo bool) { return false }
