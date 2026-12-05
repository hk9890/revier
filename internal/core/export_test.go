package core

import "github.com/hk9890/revier/pkg/revier"

// SurveyLine is what a survey's log line says, for a test that cannot wait
// for the line itself: one slow line a minute per process.
var SurveyLine = surveyLine

// SlowSurvey is the time at which a survey's line says it was slow.
var SlowSurvey = slowSurvey

// Resumes is the outcomes of wouldResume alone.
func (c *Core) Resumes(p Project, name revier.TargetName, resumes []Resume) []AgentOutcome {
	outcomes, _ := c.wouldResume(p, name, resumes)
	return outcomes
}
