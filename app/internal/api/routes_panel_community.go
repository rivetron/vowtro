//go:build !ee

package api

import "net/http"

// panelRoutes adds none: the server side of the panel is part of the commercial edition.
func (a *api) panelRoutes(*http.ServeMux) {}
