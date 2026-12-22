package app_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hk9890/revier/internal/app"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/session"
	"github.com/hk9890/revier/pkg/revier"
)

// demoRestore is a restore of demo's home and notes, on the core of desktop
// with a full shutdown on record.
func demoRestore(c *core.Core, projects []core.Project) app.RestoreRequest {
	earlierShutdown(c)
	return app.RestoreRequest{
		Core: c, Projects: projects, SurveyWait: time.Minute,
		Session: session.Session{ID: "s1", At: time.Now(), Current: "demo", Projects: []session.Project{
			{Name: "demo", Targets: []session.Target{{Name: "home"}, {Name: "notes"}}},
		}},
	}
}

// A restore ends the shutdown on record as it starts, before the walk its
// caller runs later has begun.
func TestAStartedRestoreHasEndedTheShutdownBeforeItsWalk(t *testing.T) {
	c, rt, _, projects := desktop(t)
	listed := rt.InstancesCalls
	app.StartRestore(demoRestore(c, projects))
	if shutDownOnRecord(c) {
		t.Error("the shutdown is still on record once the restore started")
	}
	if rt.InstancesCalls != listed {
		t.Error("the restore surveyed before its walk ran")
	}
}

// The order of a restore: the shutdown on record ends, then the survey, the
// plan, and the first launch.
func TestARestoreEndsTheShutdownThenSurveysPlansAndOpens(t *testing.T) {
	c, rt, report, projects := desktop(t)
	for _, inst := range report.Instances {
		if inst.Title == "notes:demo" {
			rt.Remove(inst.Ref)
		}
	}
	req := demoRestore(c, projects)
	var did []string
	step := func(what string) {
		if len(did) == 0 || did[len(did)-1] != what {
			did = append(did, what)
		}
		if shutDownOnRecord(c) {
			t.Errorf("the shutdown is still on record at the %s", what)
		}
	}
	planned := false
	rt.OnInstances = func() {
		if !planned {
			step("survey")
		}
	}
	req.Planned = func(plan []core.RestoreStep) {
		planned = true
		step("plan")
		if len(plan) != 2 || plan[0].Action != core.RestoreRunning || plan[1].Action != core.RestoreLaunch {
			t.Errorf("plan = %+v, want home running and notes to launch", plan)
		}
	}
	rt.OnOpen = func(revier.Realization) { step("launch") }

	res := app.StartRestore(req)(t.Context())
	if len(did) != 3 || did[0] != "survey" || did[1] != "plan" || did[2] != "launch" {
		t.Errorf("did %v, want the survey, the plan and the launch", did)
	}
	if opened, _, failed := res.Restored.Counts(); opened != 1 || failed != 0 || res.NotReached != 0 || res.Back != nil {
		t.Errorf("result = %+v, want notes opened and every step reached", res)
	}
}

// A restore of what is open already opens nothing, and ends the shutdown on
// record all the same.
func TestARestoreThatOpensNothingEndsTheShutdown(t *testing.T) {
	c, rt, _, projects := desktop(t)
	app.StartRestore(demoRestore(c, projects))(t.Context())
	if len(rt.Opened) != 0 {
		t.Errorf("opened %v, want nothing", rt.Opened)
	}
	if shutDownOnRecord(c) {
		t.Error("the shutdown is still on record after the restore")
	}
}

// A caller that surveyed to find the session hands that survey over, and the
// restore plans from it: a second survey waits on the linked hosts again.
func TestARestorePlansFromTheSurveyItIsGiven(t *testing.T) {
	c, rt, report, projects := desktop(t)
	req := demoRestore(c, projects)
	req.Report = &report
	listed, planned := rt.InstancesCalls, false
	req.Planned = func([]core.RestoreStep) {
		planned = true
		if rt.InstancesCalls != listed {
			t.Errorf("the runtime was listed %d times before the plan, want none", rt.InstancesCalls-listed)
		}
	}
	app.StartRestore(req)(t.Context())
	if !planned {
		t.Error("the restore made no plan")
	}
	if shutDownOnRecord(c) {
		t.Error("the shutdown is still on record after the restore")
	}
}

// A restore cancelled during its survey reaches no step, says how many it
// left, and has ended the shutdown on record.
func TestARestoreCancelledDuringItsSurveyHasEndedTheShutdown(t *testing.T) {
	c, rt, _, projects := desktop(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	rt.OnInstances = cancel

	res := app.StartRestore(demoRestore(c, projects))(ctx)
	if len(res.Restored) != 0 || res.NotReached != 2 || !errors.Is(res.Back, core.ErrHomeCancelled) {
		t.Errorf("result = %+v, want two steps not reached and no return home", res)
	}
	if shutDownOnRecord(c) {
		t.Error("the shutdown is still on record after the cancelled restore")
	}
}
