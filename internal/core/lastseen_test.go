// Layer L2: what a surface last saw is built from its survey by the walk a
// save uses, and the fake host reports what it walks over.
package core_test

import (
	"context"
	"testing"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/session"
	"github.com/hk9890/revier/internal/state"
	"github.com/hk9890/revier/pkg/revier"
)

// What a surface saw is what a save of the same moment records - the tab,
// the listed tab's agent, the named agent, no attachment, and each agent's
// directory - and the probe is asked nothing: the survey read it already.
func TestSeenRecordsWhatSessionRecordsWithoutAskingAProbe(t *testing.T) {
	marked := agent("3", "", "")
	marked.Vars[revier.PanelAgentVar] = "dtop"
	listed := agent("4", "def-456", "/p/wt")
	listed.Vars[core.PanelTargetVar] = "agent"
	tab := agent("5", "ghi-789", "/p")
	tab.Vars[core.PanelTargetVar] = "tickets"
	rt := hosttest.NewRuntime("rt")
	rt.Add("session:revier", "kitty", agent("1", "abc-123", "/p"),
		revier.Panel{ID: "2", Kind: revier.PanelShell, Title: "zsh"}, marked, listed, tab)
	stray := rt.Add("some tool nobody declared", "meld")
	probe := resumable()
	c := &core.Core{Runtime: rt, View: rt, Probes: []revier.AgentProbe{probe}, Ledger: &hosttest.FakeLedger{Stored: state.State{
		Current: "revier", Attached: map[revier.ProjectName][]revier.TargetRef{"revier": {stray}},
	}}}
	p := prepared(t, tabProject())
	p.Agents = []core.NamedAgent{{Name: "dtop", Command: []string{"dtop"}}}
	report := c.Survey(context.Background(), []core.Project{p})

	seen, ok := c.Seen(report)
	if !ok {
		t.Fatal("Seen took nothing, want what the survey saw")
	}
	if probe.Calls != 0 {
		t.Errorf("Sessions was called %d times, want none", probe.Calls)
	}
	saved, gaps := c.Session(context.Background(), report)
	if gaps.Attached != 1 || len(saved.Projects) != 1 || len(saved.Projects[0].Targets) != 2 || saved.Agents() != 4 {
		t.Fatalf("save = %+v, %+v, want home and the tab with four agents and one attachment left out", saved, gaps)
	}
	if !seen.SameAs(saved) || seen.Current != saved.Current {
		t.Errorf("seen = %+v, want what the save records: %+v", seen, saved)
	}
}

// A save and what a surface saw name no project they do not hold as the
// one they were left on: the focused project outlives a shutdown of that
// project alone, and a restore that ended on it would land on a closed one.
func TestASessionIsNotLeftOnAProjectItDoesNotHold(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	rt.Add("session:revier", "kitty")
	c := &core.Core{Runtime: rt, View: rt, Ledger: &hosttest.FakeLedger{Stored: state.State{Current: "teacher"}}}
	report := c.Survey(t.Context(), []core.Project{prepared(t, project())})

	saved, _ := c.Session(t.Context(), report)
	seen, ok := c.Seen(report)
	if !ok || len(saved.Projects) != 1 {
		t.Fatalf("save = %+v, seen ok = %v, want revier recorded", saved, ok)
	}
	if saved.Current != "" || seen.Current != "" {
		t.Errorf("left on %q and %q, want none: teacher is not open", saved.Current, seen.Current)
	}
}

// A host here that could not list hides what it holds, so nothing is taken
// from that survey.
func TestSeenTakesNothingWhileAHostHereCannotList(t *testing.T) {
	c, projects := degraded(t, "wm")
	report := c.Survey(context.Background(), projects)
	if s, ok := c.Seen(report); ok {
		t.Errorf("Seen = %+v, want nothing while wm cannot list", s)
	}
}

// A snapshot lost something when a target it holds is not open now, and
// says nothing while a host here cannot list. It holds no window, so a
// window that closes loses nothing (decisions/0214).
func TestLostIsATargetTheSnapshotHoldsThatIsNotOpen(t *testing.T) {
	c, _, wm, projects := openDesktop(t, revier.StatusIdle)
	report := survey(t, c, projects, nil)
	seen, ok := c.Seen(report)
	if !ok || seen.Targets() != 2 {
		t.Fatalf("Seen = %+v, %v, want home and notes, and not the editor window", seen, ok)
	}
	if c.Lost(seen, report) {
		t.Error("Lost with every target open, want false")
	}

	wm.Remove(revier.TargetRef{Host: "wm", ID: "1"})
	if c.Lost(seen, survey(t, c, projects, nil)) {
		t.Error("Lost with the editor window closed, want false: the snapshot holds no window")
	}

	closed := &core.Core{Runtime: hosttest.NewRuntime("rt"), Window: hosttest.New("wm")}
	if !closed.Lost(seen, survey(t, closed, projects, nil)) {
		t.Error("Lost with nothing open, want true")
	}

	failing, projects := degraded(t, "rt")
	if failing.Lost(seen, survey(t, failing, projects, nil)) {
		t.Error("Lost while rt cannot list, want false")
	}
}

// A survey that holds less than what was last kept is kept only when the
// next survey agrees, and a survey that holds the same as the last keeps
// nothing.
func TestKeepSeenKeepsAShrinkOnlyWhenTheNextSurveyAgrees(t *testing.T) {
	c, rt, _, projects := openDesktop(t, revier.StatusIdle)
	full, ok, _ := c.KeepSeen(survey(t, c, projects, nil), session.Session{}, session.Session{})
	if !ok || full.Targets() != 2 {
		t.Fatalf("KeepSeen = %+v, %v, want the two open runtime targets", full, ok)
	}
	if _, ok, _ := c.KeepSeen(survey(t, c, projects, nil), full, session.Session{}); ok {
		t.Error("KeepSeen kept a survey that holds the same, want nothing")
	}

	rt.Remove(revier.TargetRef{Host: "rt", ID: "2"})
	smaller := survey(t, c, projects, nil)
	_, ok, held := c.KeepSeen(smaller, full, session.Session{})
	if ok || held.Targets() != 1 {
		t.Fatalf("first smaller survey: kept %v, held %+v, want it held back", ok, held)
	}
	if kept, ok, _ := c.KeepSeen(smaller, full, held); !ok || kept.Targets() != 1 {
		t.Errorf("second smaller survey: %+v, %v, want the shrink kept", kept, ok)
	}
}
