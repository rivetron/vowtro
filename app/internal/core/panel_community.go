//go:build !ee

package core

import "context"

// PanelSites is empty, so no other site can show the panel.
func (c *Core) PanelSites(context.Context) ([]string, error) { return nil, nil }

func (c *Core) PanelUser(context.Context, string) (User, PanelSession, error) {
	return User{}, PanelSession{}, ErrNotFound
}
