package core

import (
	"context"

	"github.com/hk9890/revier/pkg/revier"
)

// Resolve is which host and realization serve a target.
func (c *Core) Resolve(t revier.Target) (revier.Host, revier.Realization, error) {
	host, real, _, err := c.resolve(t)
	return host, real, err
}

// NewShell is newShell for a tab.
func (c *Core) NewShell(ctx context.Context, w Workspace, dir string) error {
	_, err := c.newShell(ctx, w, dir, false)
	return err
}

// Resumes is the outcomes of wouldResume alone.
func (c *Core) Resumes(p Project, name revier.TargetName, resumes []Resume) []AgentOutcome {
	outcomes, _ := c.wouldResume(p, name, resumes)
	return outcomes
}
