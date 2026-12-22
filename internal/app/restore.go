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
	// SurveyWait bounds the survey the restore makes. The walk has no
	// deadline: each of its steps bounds its own.
	SurveyWait time.Duration
	// Planned, when set, is told the plan before its first step.
	Planned func([]core.RestoreStep)
	// Progress, when set, is told of each step, as core.RestoreOpts says.
	Progress func(core.Progress)
}

// RestoreResult is what a restore came to. Back is why it could not return
// to the project the session was left on, and NotReached how many steps of
// the plan a cancel left.
type RestoreResult struct {
	Restored   core.Restored
	Back       error
	NotReached int
}

// StartRestore starts a restore, for both surfaces, and returns the rest of
// it. A restore is an open, so the shutdown on record ends here, as the
// restore starts and before its survey: one that opens nothing, or is
// cancelled before its first launch, does not leave the next start to offer
// it again. The caller has its session by now, so one that finds none, or
// only previews one, ends nothing.
//
// The rest surveys, plans, and opens what the session recorded, as
// core.Restore does. It is apart so that a surface which runs it off its own
// loop has the record ended before that loop reads the state again. A cancel
// of its context ends the survey, and then the walk between two steps.
func StartRestore(req RestoreRequest) (walk func(context.Context) RestoreResult) {
	c := req.Core
	ClearShutDown(c)
	return func(ctx context.Context) RestoreResult {
		report := req.Report
		if report == nil {
			surveying, cancel := context.WithTimeout(ctx, req.SurveyWait)
			r := c.SurveyToRestore(surveying, req.Projects, req.Session)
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
}
