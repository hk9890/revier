package core_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/session"
	"github.com/hk9890/revier/pkg/revier"
)

func TestAPressThatLaunchesIsAGoEventThatSaysSo(t *testing.T) {
	l := &hosttest.FakeLedger{}
	c := &core.Core{Runtime: hosttest.NewRuntime("rt"), Window: hosttest.New("wm"), Ledger: l}

	if _, _, err := c.ActivateWaiting(context.Background(), prepared(t, project()), "home", nil); err != nil {
		t.Fatalf("ActivateWaiting: %v", err)
	}

	want := []revier.Event{{Kind: revier.EventGo, Project: "revier", Target: "home", Launched: true}}
	if got := l.Recorded(); !slices.Equal(got, want) {
		t.Errorf("events = %+v, want %+v", got, want)
	}
}

// A go is stamped when it was pressed, not when the wait for its window ended:
// an editor that takes its time must not stand behind a press made while it
// came up.
func TestAGoEventCarriesTheTimeOfThePress(t *testing.T) {
	shortBindWait(t)
	l := &hosttest.FakeLedger{}
	c := &core.Core{Runtime: hosttest.NewRuntime("rt"), Window: hosttest.NewLateWindows("wm"), Ledger: l}

	if _, _, err := c.ActivateWaiting(context.Background(), prepared(t, project()), "editor", nil); err != nil {
		t.Fatalf("ActivateWaiting: %v", err)
	}
	waited := time.Now()

	got := l.Events
	if len(got) != 1 || got[0].Time.IsZero() || waited.Sub(got[0].Time) < core.BindWait {
		t.Errorf("events = %+v, want one go stamped before the wait of %s that ended at %s", got, core.BindWait, waited)
	}
}

// A toggle back is one press that runs Go twice, and writes two lines to the
// log. It is one event, of the target the press landed on.
func TestAToggleBackIsOneEventOfWhereItLanded(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	rt.Add("session:revier", "kitty")
	diff := rt.Add("diff:revier", "kitty")
	l := &hosttest.FakeLedger{}
	c := &core.Core{Runtime: rt, View: rt, Ledger: l}
	p := prepared(t, revier.Project{Name: "revier", Targets: []revier.Target{
		{Name: "home", Home: true, Runtime: &revier.Realization{
			Name: "home", Launch: []string{"x"}, Match: revier.Match{Title: "^session:revier$"}}},
		{Name: "diff", Runtime: &revier.Realization{
			Name: "diff", Launch: []string{"x"}, Match: revier.Match{Title: "^diff:revier$"}}},
	}})
	rt.SetFocus(diff)

	if _, _, err := c.ActivateWaiting(context.Background(), p, "diff", nil); err != nil {
		t.Fatalf("ActivateWaiting: %v", err)
	}

	want := []revier.Event{{Kind: revier.EventGo, Project: "revier", Target: "home"}}
	if got := l.Recorded(); !slices.Equal(got, want) {
		t.Errorf("events = %+v, want %+v", got, want)
	}
}

func TestAPressThatFailsOrOnlyWaitsIsNoEvent(t *testing.T) {
	c := &core.Core{Runtime: hosttest.NewRuntime("rt"), Window: hosttest.New("wm")}
	p := prepared(t, project())

	failed := &hosttest.FakeLedger{}
	c.Ledger = failed
	if _, _, err := c.ActivateWaiting(context.Background(), p, "nope", nil); err == nil {
		t.Fatal("a press of an unknown target succeeded")
	}
	waited := pendingLaunch("revier", "editor")
	c.Ledger = waited
	if _, res, err := c.ActivateWaiting(context.Background(), p, "editor", nil); err != nil || !res.ComingUp {
		t.Fatalf("press = %+v, %v; want the launch still coming up", res, err)
	}

	if got := append(failed.Recorded(), waited.Recorded()...); len(got) != 0 {
		t.Errorf("events = %+v, want none", got)
	}
}

// A tab is reached through the workspace that holds it, and the result names
// the workspace for the binding. The event names the tab, and says launched
// for the tab alone: the workspace was up. The press after it, on the tab now
// current, is the toggle back, and reads as the workspace.
func TestAPressOfATabIsAnEventOfTheTab(t *testing.T) {
	rt, wm, _ := tabHosts(t)
	l := &hosttest.FakeLedger{}
	c := &core.Core{Runtime: rt, View: rt, Window: wm, Ledger: l}
	p := prepared(t, tabProject())

	for range 2 {
		if _, _, err := c.ActivateWaiting(context.Background(), p, "tickets", nil); err != nil {
			t.Fatalf("ActivateWaiting: %v", err)
		}
	}

	want := []revier.Event{
		{Kind: revier.EventGo, Project: "revier", Target: "tickets", Launched: true},
		{Kind: revier.EventGo, Project: "revier", Target: "home"},
	}
	if got := l.Recorded(); !slices.Equal(got, want) {
		t.Errorf("events = %+v, want %+v", got, want)
	}
}

// A restore opens what was open before a reboot. It is nobody's use of the
// project, so a count of presses must not see it.
func TestARestoreIsNoGoEvent(t *testing.T) {
	c := &core.Core{Runtime: hosttest.NewRuntime("rt")}
	s := session.Session{Current: "revier", Projects: []session.Project{{Name: "revier", Targets: []session.Target{
		{Name: "home"}, {Name: "notes"},
	}}}}

	out, l, _ := restoreOf(t, c, s)

	if opened, _, _ := out.Counts(); opened != 2 {
		t.Fatalf("restore opened %d, want home and notes", opened)
	}
	if got := l.Recorded(); len(got) != 0 {
		t.Errorf("events = %+v, want none", got)
	}
}

func TestAPressOfAnAgentIsAGoAgentEventWithItsConversation(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	ref := rt.Add("session:revier", "kitty", revier.Panel{ID: "1", Kind: revier.PanelTool})
	l := &hosttest.FakeLedger{}
	c := &core.Core{Runtime: rt, View: rt, Ledger: l}
	a := revier.AgentView{Panel: "1", Ref: ref, State: revier.AgentState{Harness: "claude", Session: "abc"}}

	if _, err := c.ActivateAgentWaiting(context.Background(), prepared(t, project()), a); err != nil {
		t.Fatalf("ActivateAgentWaiting: %v", err)
	}

	want := []revier.Event{{Kind: revier.EventGoAgent, Project: "revier", Agent: "claude", Session: "abc"}}
	if got := l.Recorded(); !slices.Equal(got, want) {
		t.Errorf("events = %+v, want %+v", got, want)
	}
}

// A tab opened in a workspace is one event, whoever asked for it: the core
// records it, so a new entry point cannot leave it out.
func TestATabOpenedInAWorkspaceIsOneEvent(t *testing.T) {
	c, _, p, _ := openWorkspace(t)
	l := &hosttest.FakeLedger{}
	c.Ledger = l
	w, err := c.AgentWorkspace(context.Background(), p, "home")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()

	// The event names the conversation the tab holds: one that was resumed,
	// and none for an agent that started empty.
	if _, err := c.NewAgent(context.Background(), w, core.Resume{Session: "abc-123", Dir: dir}); err != nil {
		t.Fatalf("NewAgent: %v", err)
	}
	if _, _, err := c.AddAgent(context.Background(), w, core.Resume{}); err != nil {
		t.Fatalf("AddAgent: %v", err)
	}
	if err := c.NewShell(context.Background(), w, dir); err != nil {
		t.Fatalf("NewShell: %v", err)
	}

	want := []revier.Event{
		{Kind: revier.EventAgentNew, Project: "revier", Target: "home", Session: "abc-123", Dir: dir},
		{Kind: revier.EventAgentNew, Project: "revier", Target: "home"},
		{Kind: revier.EventShellNew, Project: "revier", Target: "home", Dir: dir},
	}
	if got := l.Recorded(); !slices.Equal(got, want) {
		t.Errorf("events = %+v, want %+v", got, want)
	}
}

func TestATabThatDidNotOpenIsNoEvent(t *testing.T) {
	c, rt, p, _ := openWorkspace(t)
	l := &hosttest.FakeLedger{}
	c.Ledger = l
	rt.OpenTabErr = errors.New("no room")
	w, err := c.AgentWorkspace(context.Background(), p, "home")
	if err != nil {
		t.Fatal(err)
	}

	if _, err := c.NewAgent(context.Background(), w, core.Resume{}); err == nil {
		t.Fatal("NewAgent: no error for a tab that did not open")
	}
	if err := c.NewShell(context.Background(), w, ""); err == nil {
		t.Fatal("NewShell: no error for a tab that did not open")
	}
	if got := l.Recorded(); len(got) != 0 {
		t.Errorf("events = %+v, want none", got)
	}
}

// An agent focused by its instance and its panel, as the survey reports it
// and `revier agent focus <project>:<target>:<panel>` resolves it, is the
// same event a press of it is.
func TestAnAgentFocusedByItsPanelIsAGoAgentEvent(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	ref := rt.Add("session:revier", "kitty", revier.Panel{ID: "1", Kind: revier.PanelTool})
	l := &hosttest.FakeLedger{}
	c := &core.Core{Runtime: rt, View: rt, Ledger: l}

	if err := c.FocusAgent(context.Background(), "revier", revier.AgentView{Ref: ref, Panel: "1"}); err != nil {
		t.Fatalf("FocusAgent: %v", err)
	}
	if err := c.FocusAgent(context.Background(), "revier", revier.AgentView{Ref: ref, Panel: "9"}); !errors.Is(err, core.ErrAgentGone) {
		t.Fatalf("err = %v, want ErrAgentGone for a panel that is not there", err)
	}

	want := []revier.Event{{Kind: revier.EventGoAgent, Project: "revier"}}
	if got := l.Recorded(); !slices.Equal(got, want) {
		t.Errorf("events = %+v, want %+v", got, want)
	}
}
