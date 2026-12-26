package tui

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/curtain"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/theme"
	"github.com/hk9890/revier/pkg/revier"
)

// A hide that comes once the walk ended leaves the summary up: the show of
// the end brings the curtains back, and a hide after it would put them away
// again. A hide while the walk runs still hides them.
func TestAHideAfterTheEndLeavesTheSummaryUp(t *testing.T) {
	for _, tc := range []struct {
		name  string
		end   *curtain.End
		hides bool
	}{
		{"running", nil, true},
		{"ended", &curtain.End{Title: "Restore cancelled"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			wm := hosttest.New("wm")
			ref := wm.Add(core.CurtainTitle(revier.Monitor{Primary: true}), core.CurtainClass)
			r := &curtainRun{state: curtain.State{End: tc.end}}
			r.hide(&core.Core{Window: wm})()
			if hid := slices.Contains(wm.Ops(), "above "+ref.ID+" off"); hid != tc.hides {
				t.Errorf("window calls = %q, want a hide %v", wm.Ops(), tc.hides)
			}
		})
	}
}

// A restore step is done once its target is up, also one that was up before;
// a window that did not come up is no done step.
func TestARestoreStepIsDoneOnceItsTargetIsUp(t *testing.T) {
	up := revier.TargetRef{Host: "wm", ID: "1"}
	for _, tc := range []struct {
		name string
		res  core.RestoreResult
		want curtain.Row
	}{
		{"opened", core.RestoreResult{Ref: up}, curtain.Row{State: curtain.RowDone}},
		{"up before", core.RestoreResult{RestoreStep: core.RestoreStep{Action: core.RestoreRunning}}, curtain.Row{State: curtain.RowDone}},
		{"not up", core.RestoreResult{}, curtain.Row{State: curtain.RowSkipped, Note: "launched, not up yet"}},
		{"no host", core.RestoreResult{RestoreStep: core.RestoreStep{Action: core.RestoreNoHost}}, curtain.Row{State: curtain.RowSkipped, Note: core.RestoreNoHost.String()}},
		{"failed", core.RestoreResult{Err: errors.New("broke")}, curtain.Row{State: curtain.RowFailed, Note: "broke"}},
	} {
		if got := restoreRow(tc.res); got != tc.want {
			t.Errorf("%s: row = %+v, want %+v", tc.name, got, tc.want)
		}
	}
}

// A failed step's row names its target already, so its reason is the host's
// alone, on the curtain and on the sessions screen. An error that names another
// target, as the workspace a tab opens in, stays whole, and so does any other.
func TestAFailedRestoreStepNamesItsTargetOnce(t *testing.T) {
	noDir := errors.New(`hc: directory "/x" does not exist`)
	for _, tc := range []struct {
		name string
		err  error
		want string
	}{
		{"its own open", &core.OpenError{Host: "hc", Target: "home", Err: noDir}, `hc: directory "/x" does not exist`},
		{"another target's", &core.OpenError{Host: "hc", Target: "work", Err: noDir}, `hc: open work: hc: directory "/x" does not exist`},
		{"another error", errors.New("hc: open home: refused"), "hc: open home: refused"},
	} {
		r := core.RestoreResult{RestoreStep: core.RestoreStep{Project: "demo", Target: "home"}, Err: tc.err}
		if got := restoreRow(r); got.State != curtain.RowFailed || got.Note != tc.want {
			t.Errorf("%s: row = %+v, want the note %q", tc.name, got, tc.want)
		}
		if _, reason := targetOp(theme.Default(), r); reason != tc.want {
			t.Errorf("%s: reason on the sessions screen = %q, want %q", tc.name, reason, tc.want)
		}
	}
}

// A restore with a window that did not come up is no success: its summary
// stays, as that of a shutdown with a step still open does. One that started
// nothing says why.
func TestARestoresEndSaysWhatItCameTo(t *testing.T) {
	up := core.RestoreResult{Ref: revier.TargetRef{Host: "wm", ID: "1"}}
	for _, tc := range []struct {
		name     string
		restored core.Restored
		err      error
		want     curtain.End
	}{
		{"all up", core.Restored{up}, nil, curtain.End{OK: true, Title: "Restore done", Summary: "1 opened"}},
		{"one not up", core.Restored{up, {}}, nil, curtain.End{Title: "Restore finished with problems", Summary: "1 opened · 1 not up yet"}},
		{"skips", core.Restored{
			{RestoreStep: core.RestoreStep{Action: core.RestoreNoProject}},
			{Ref: up.Ref, Agents: []core.AgentOutcome{core.AgentResumed, core.AgentUnknown}},
		}, nil, curtain.End{Title: "Restore finished with problems", Summary: "1 opened · 1 skipped · 1 agent skipped"}},
		{"no usable runtime", nil, errors.New("hc is not installed"), curtain.End{Title: "Restore failed", Summary: "hc is not installed"}},
	} {
		if got := restoreEnd(restoredMsg{restored: tc.restored, err: tc.err}, false); got != tc.want {
			t.Errorf("%s: end = %+v, want %+v", tc.name, got, tc.want)
		}
	}
}

// A restore that only left an agent out of a workspace that ran already did
// what it does on purpose, so its title says done; its note stays up to be
// read. One that could not start an agent, or whose step failed, had problems.
// The curtain and the footer name the project of each agent left out, and the
// curtain its conversation.
func TestARestoreNamesTheAgentsItSkipped(t *testing.T) {
	up := revier.TargetRef{Host: "hc", ID: "1"}
	step := func(action core.RestoreAction, o core.AgentOutcome) core.RestoreResult {
		return core.RestoreResult{
			RestoreStep: core.RestoreStep{Project: "demo", Target: "home", Action: action, Resumes: []core.Resume{{Harness: "claude", Session: "5f3a"}}},
			Ref:         up, Agents: []core.AgentOutcome{o},
		}
	}
	left := step(core.RestoreRunning, core.AgentNotResumed)
	failed := core.RestoreResult{RestoreStep: core.RestoreStep{Project: "api", Target: "home"}, Err: errors.New("broke")}
	for _, tc := range []struct {
		name     string
		restored core.Restored
		title    string
		note     string
		footer   string
	}{
		{"an agent-started project", core.Restored{left}, "Restore done",
			"claude 5f3a skipped (not resumed: its workspace ran already)", "1 agent of demo skipped (not resumed: its workspace ran already)"},
		{"an agent that cannot start", core.Restored{step(core.RestoreLaunch, core.AgentDropped)}, "Restore finished with problems",
			"claude 5f3a skipped (no agent panel to start in)", "1 agent of demo skipped (no agent panel to start in)"},
		{"a failed step", core.Restored{left, failed}, "Restore finished with problems",
			"claude 5f3a skipped (not resumed: its workspace ran already)", "api:home did not open; 1 agent of demo skipped (not resumed: its workspace ran already)"},
	} {
		end := restoreEnd(restoredMsg{restored: tc.restored}, false)
		if end.Title != tc.title || end.OK || !strings.Contains(end.Summary, "1 agent skipped") {
			t.Errorf("%s: end = %+v, want %q kept up, with the agent counted", tc.name, end, tc.title)
		}
		row := restoreRow(tc.restored[0])
		if row.State != curtain.RowDone || row.Note != tc.note {
			t.Errorf("%s: row = %+v, want done with the note %q", tc.name, row, tc.note)
		}
		row.Project, row.Label = "demo", "home"
		m := curtainModel{main: true, th: theme.Default(), width: 160, height: 40, state: curtain.State{Mode: "restore", Rows: []curtain.Row{row}, End: &end}}
		if text := ansi.Strip(m.layout().text); !strings.Contains(text, "- demo home: "+tc.note) {
			t.Errorf("%s: curtain =\n%s\nwant the project and the conversation named", tc.name, text)
		}
		sc := &sessionsScreen{}
		if err := sc.restored(restoredMsg{id: "s1", restored: tc.restored}); err == nil || !strings.Contains(err.Error(), "the restore of s1: "+tc.footer) {
			t.Errorf("%s: footer = %v, want %q", tc.name, err, tc.footer)
		}
	}
}

// An instance that the check after the closes finds, and that no step closes,
// is a row with why, so the summary names it.
func TestAnInstanceNoStepClosesGetsARow(t *testing.T) {
	step := core.CloseStep{Project: "alpha", Target: "home", Ref: revier.TargetRef{Host: "rt", ID: "1"}}
	other := step
	other.Ref.ID, other.Action, other.Unread = "2", core.CloseUnplanned, "still open: another instance, 2"
	rows, steps := closeRows([]core.CloseStep{step})
	r := &curtainRun{state: curtain.State{Rows: rows}, steps: steps}
	r.settle(core.Closed{{CloseStep: step}, {CloseStep: other}})
	want := []curtain.Row{
		{Project: "alpha", Label: "home", State: curtain.RowDone},
		{Project: "alpha", Label: "home", State: curtain.RowSkipped, Note: "still open: another instance, 2"},
	}
	if !slices.Equal(r.state.Rows, want) {
		t.Errorf("rows = %+v, want %+v", r.state.Rows, want)
	}
}

// A walk cancelled before its last steps ends with the bar at the steps it
// walked: the steps it did not reach are in the rows, not in the count.
func TestACancelledWalkCountsOnlyTheStepsItWalked(t *testing.T) {
	r := &curtainRun{srv: curtainServer(t), state: curtain.State{Mode: "restore", Rows: []curtain.Row{
		{Project: "alpha", Label: "home", State: curtain.RowDone},
		{Project: "bravo", Label: "home", State: curtain.RowRunning},
		{Project: "charlie", Label: "home", State: curtain.RowWaiting},
	}}}
	r.finish(&core.Core{}, curtain.End{Title: "Restore cancelled"}, 0, nil)
	if r.state.N != 1 || r.state.Of != 3 {
		t.Errorf("bar = %d of %d, want 1 of 3", r.state.N, r.state.Of)
	}
	if got := r.state.Rows[2]; got.State != curtain.RowSkipped || got.Note != "not reached" {
		t.Errorf("row not reached = %+v, want skipped, not reached", got)
	}
}

// A step the recheck renamed is still the step the plan has: an agent panel
// whose agent exited is named by its panel then. Its row is marked, keeps the
// plan's label, and no second row is added.
func TestARenamedStepMarksItsPlannedRow(t *testing.T) {
	planned := core.CloseStep{
		Project: "alpha", Ref: revier.TargetRef{Host: "kitty", ID: "1"}, Panel: "2",
		Agents: []revier.AgentView{{State: revier.AgentState{Harness: "claude"}}},
	}
	rows, steps := closeRows([]core.CloseStep{planned})
	r := &curtainRun{state: curtain.State{Rows: rows}, steps: steps}
	walked := planned
	walked.Agents = nil
	r.take(core.Progress{Phase: core.PhaseClose, Done: true, Closed: core.CloseResult{CloseStep: walked}})
	want := []curtain.Row{{Project: "alpha", Label: "claude", State: curtain.RowDone}}
	if !slices.Equal(r.state.Rows, want) {
		t.Errorf("rows = %+v, want %+v", r.state.Rows, want)
	}
}

// The survey at the end of a restore lists the popup minimized, as the curtain
// hid it: that is no hide by the desktop. One with no curtain waiting is.
func TestTheSurveyUnderACurtainTellsOfNoHide(t *testing.T) {
	for _, waits := range []bool{true, false} {
		m := onTerminal(t, nil, t.TempDir(), 120, 30)
		m.popup, m.sched.blurred = true, true
		r := &curtainRun{opened: make(chan struct{})}
		m.sessions.walk.curtain = r
		if waits {
			r.awaitSurvey()
		}
		report := core.Report{Windows: []revier.Instance{{Class: core.PopupClass, Minimized: true}}}
		next, _ := m.update(surveyMsg{report: report, look: m.sched.look, asked: time.Now()})
		if hidden := next.(Model).sched.hidden; hidden == waits {
			t.Errorf("curtain waits %v: hidden %v", waits, hidden)
		}
	}
}

// The desktop gives the main curtain the focus as another monitor's goes: that
// report during a hide says nothing of curtains brought back.
func TestAFocusDuringAHideDoesNotBringTheCurtainBack(t *testing.T) {
	r := &curtainRun{}
	r.away()
	r.backUp()
	if !r.hidden {
		t.Error("a focus during the hide brought the curtain back")
	}
	r.hide(&core.Core{Window: hosttest.New("wm")})()
	r.backUp()
	if r.hidden {
		t.Error("a focus after the hide did not bring the curtain back")
	}
}
