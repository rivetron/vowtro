//go:build !ee

package core

const Edition = "community"

// planOf always answers with the free plan: what the others add is not in this build.
func (c *Core) planOf(key string) (PlanStatus, error) {
	if key != "" {
		return c.freePlan(), invalid("this is the community edition, which takes no licence key; install the commercial one that your key came with")
	}
	return c.freePlan(), nil
}
