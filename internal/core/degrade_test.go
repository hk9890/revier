// Layer L2: a host that cannot list costs its own targets and no other's, which
// is a decision the core makes from what each host reports, so the fake host
// reports the failure.
package core_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/pkg/revier"
)

// A survey over a host that cannot list still stands: the other host's
// targets are as they are, the failed host's are unknown with the reason,
// and the failed host is not among the hosts that answered, so nothing bound
// to it is taken as gone.
func TestASurveyDegradesToTheHostsThatAnswered(t *testing.T) {
	for _, tc := range []struct {
		failing          string
		unknown, running string
		hosts            []string
	}{
		{"rt", "home", "editor", []string{"wm"}},
		{"wm", "editor", "home", []string{"rt"}},
		{"served", "", "home", []string{"wm", "rt"}},
	} {
		t.Run(tc.failing, func(t *testing.T) {
			c, projects := degraded(t, tc.failing)
			report := c.Survey(context.Background(), projects)
			if !slices.Equal(report.Hosts, tc.hosts) {
				t.Errorf("hosts = %v, want %v: the failed host did not answer", report.Hosts, tc.hosts)
			}
			if err := report.HostErr(); err == nil || !strings.Contains(err.Error(), tc.failing+": instances: went away") {
				t.Errorf("HostErr = %v, want the failed host named", err)
			}
			for _, tv := range report.Views[0].Targets {
				switch tv.Name {
				case revier.TargetName(tc.unknown):
					if tv.Unknown == "" || !tv.Available || !tv.Ref.IsZero() {
						t.Errorf("%s = %+v, want unknown with the reason", tv.Name, tv)
					}
				case revier.TargetName(tc.running):
					if tv.Unknown != "" || tv.Ref.IsZero() {
						t.Errorf("%s = %+v, want running as before", tv.Name, tv)
					}
				}
			}
		})
	}
}

// A press on a target of the host that cannot list is refused with the
// reason: a launch over a listing it is missing from would open a second
// copy. A target of the other host still goes.
func TestGoRefusesATargetOfAHostThatCannotList(t *testing.T) {
	c, projects := degraded(t, "rt")
	if _, err := press(context.Background(), c, projects[0], "home"); err == nil || !strings.Contains(err.Error(), "rt: instances: went away") {
		t.Errorf("Go(home) = %v, want the runtime's failure", err)
	}
	if _, err := press(context.Background(), c, projects[0], "editor"); err != nil {
		t.Errorf("Go(editor) = %v, want the window host's target raised", err)
	}
	if _, err := c.Running(context.Background(), projects[0], "home"); err == nil {
		t.Error("Running(home) = nil, want the runtime's failure")
	}
}

// A tab lives in the runtime alone. A window host that cannot list costs it
// nothing on a runtime whose instances need no window to be raised.
func TestATabGoesWhileTheWindowHostCannotList(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	rt.Add("session:revier", "kitty", revier.Panel{ID: "1", Kind: revier.PanelTool})
	wm := hosttest.New("wm")
	wm.InstancesErr = errors.New("went away")
	c := &core.Core{Runtime: rt, View: rt, Window: wm}
	p := prepared(t, tabProject())

	if _, err := press(context.Background(), c, p, "tickets"); err != nil {
		t.Fatalf("Go(tickets) = %v, want the tab opened", err)
	}
	if open, err := c.Running(context.Background(), p, "tickets"); err != nil || !open {
		t.Errorf("Running(tickets) = %v, %v; want the tab open", open, err)
	}
	if _, err := c.AgentWorkspace(context.Background(), p, "home"); err != nil {
		t.Errorf("AgentWorkspace(home) = %v, want the workspace", err)
	}
}

// A tab whose runtime cannot list is unknown, not closed, as every other
// target of a host that did not answer is.
func TestATabOfARuntimeThatCannotListIsUnknown(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	rt.InstancesErr = errors.New("went away")
	c := &core.Core{Runtime: rt, View: rt}

	report := c.Survey(context.Background(), []core.Project{prepared(t, tabProject())})
	tv := report.Views[0].Targets[1]
	if tv.Name != "tickets" || tv.Unknown == "" || !tv.Available {
		t.Errorf("tickets = %+v, want unknown with the reason", tv)
	}
}

// A window host that cannot list after a shutdown does not make a runtime
// step that stayed read as closed: the runtime judges its own steps. The
// editor's window is no step, so the window host closes nothing.
func TestShutdownJudgesRuntimeStepsByTheRuntimeWhenTheWindowHostCannotList(t *testing.T) {
	c, rt, wm, projects := openDesktop(t, revier.StatusIdle)
	report := survey(t, c, projects, nil)
	plan := c.ShutdownPlan(report, "", core.ShutdownAll)
	rt.Refuses = map[string]bool{plan[0].Ref.ID: true}
	// The window host answers the recheck and goes away as the first runtime
	// step closes, which leaves the shutdown to judge each step on what it
	// can still list.
	rt.OnClose = func(revier.TargetRef) { wm.SetInstancesErr(errors.New("went away")) }

	out, _ := c.Shutdown(t.Context(), plan, 2*core.ClosePoll, reading(projects))
	if !out[0].Open {
		t.Errorf("%s = %+v, want still open: its own host lists it", out[0].Name(), out[0])
	}
	if closed, open, _ := out.Counts(); len(out) != 2 || closed != 1 || open != 1 {
		t.Errorf("counts = %d closed, %d open over %d steps; want home closed and the notes open", closed, open, len(out))
	}
	if len(wm.Closed) != 0 {
		t.Errorf("window host closed %v, want the editor left to its application", wm.Closed)
	}
}
