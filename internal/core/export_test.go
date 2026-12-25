package core

import "github.com/hk9890/revier/pkg/revier"

// Resumes is the outcomes of wouldResume alone.
func (c *Core) Resumes(p Project, name revier.TargetName, resumes []Resume) []AgentOutcome {
	outcomes, _ := c.wouldResume(p, name, resumes)
	return outcomes
}
