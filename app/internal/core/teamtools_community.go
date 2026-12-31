//go:build !ee

package core

import "context"

// TeamTools is empty, because posting to Slack and the others is part of the commercial edition. Webhooks are not.
var TeamTools = []struct{}{}

func toolName(string) string { return "" }

func (c *Core) AddTeamTool(context.Context, Actor, string, string, map[string]string, []string) (Endpoint, error) {
	return Endpoint{}, errToolsNotInPlan
}

// callTeamTool is for a tool that was connected before, under the commercial edition.
func (c *Core) callTeamTool(context.Context, string, []byte, map[string]any) error {
	return errToolsNotInPlan
}
