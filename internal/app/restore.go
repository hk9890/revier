package app

import (
	"context"
	"time"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/session"
)

// RestoreRequest is a restore of one saved session, as either surface asks
// for it.
type RestoreRequest struct {
	Core     *core.Core
	Session  session.Session
	Projects []core.Project
	// Report is the survey the caller found the session with, which the plan
	// is then made from. Nil when it made none: the restore surveys.
	Report *core.Report
	// SurveyWait bounds the probe of the runtime, and then the survey the
	// restore makes. The walk has no deadline: each of its steps bounds its own.
	SurveyWait time.Duration
	// Planned, when set, is told the plan before its first step.
	Planned func([]core.RestoreStep)
	// Progress, when set, is told of each step, as core.RestoreOpts says.
	Progress func(core.Progress)
}

// RestoreResult is what a restore came to. Err is why it started nothing:
// the runtime cannot be used. Back is why it could not return to the project
// the session was left on, and NotReached how many steps of the plan a cancel
// left.
type RestoreResult struct {
	Err        error
	Restored   core.Restored
	Back       error
	NotReached int
}

// Restore surveys, plans, and opens what the session recorded, as core.Restore
// does, for both surfaces. A cancel of ctx ends the survey, and then the walk
// between two steps.
//
// A restore is an open, so the shutdown on record ends before the survey: one
// that opens nothing, or is cancelled before its first launch, does not leave
// the next start to offer it again. Where the runtime cannot be used nothing can
// open, so the restore stops there, once and not for each target, and the
// shutdown stays on record.
func Restore(ctx context.Context, req RestoreRequest) RestoreResult {
	c := req.Core
	asking, cancel := context.WithTimeout(ctx, req.SurveyWait)
	err := c.Runtime.Probe(asking)
	cancel()
	// A probe the user cancelled says nothing of the runtime.
	if err != nil && ctx.Err() == nil {
		return RestoreResult{Err: err}
	}
	ClearShutDown(c)
	report := req.Report
	if report == nil {
		surveying, cancel := context.WithTimeout(ctx, req.SurveyWait)
		r := c.Survey(surveying, req.Projects)
		cancel()
		report = &r
	}
	plan := c.RestorePlan(req.Session, *report)
	if req.Planned != nil {
		req.Planned(plan)
	}
	restored, back := c.Restore(ctx, req.Session, *report, req.Projects, core.RestoreOpts{Progress: req.Progress})
	return RestoreResult{Restored: restored, Back: back, NotReached: len(plan) - len(restored)}
}
