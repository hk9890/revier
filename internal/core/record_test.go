// Layer L2: what the core writes to the state record, and what a survey
// gives it to write, on fake hosts.
package core_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/record"
	"github.com/hk9890/revier/pkg/revier"
)

// A replay of what the surveys and the operations wrote is, at each step,
// what that step's survey found: two targets pressed open, one closed, the
// window host failing its listing - its window kept as last seen and the host
// unknown - and the host back. Each survey carries the project that was
// current when it started, so a replay that starts at a snapshot knows it.
func TestReplayOfSurveysIsWhatEachSurveyFound(t *testing.T) {
	ctx := context.Background()
	rt, wm := hosttest.NewRuntime("rt"), hosttest.New("wm")
	probe := &hosttest.FakeProbe{Harness: "claude", Marker: "claude", State: revier.AgentState{Harness: "claude", Status: revier.StatusIdle}}
	l := &hosttest.FakeLedger{}
	c := &core.Core{Runtime: rt, View: rt, Window: wm, Probes: []revier.AgentProbe{probe}, Ledger: l}
	p := prepared(t, project())
	projects := []core.Project{p}
	observer := &record.Observer{}
	var saw []record.Line
	step := func(what string) {
		t.Helper()
		r := c.Survey(ctx, projects)
		c.Settle(r, projects, time.Now())
		seen := c.SeenHere(r)
		if seen.Current != "revier" {
			t.Errorf("%s: the survey saw the current project %q, want revier, the project the presses selected", what, seen.Current)
		}
		at := time.Now()
		saw = append(saw, observer.Saw(seen, at)...)
		got := machineHere(t, record.Replay(append(slices.Clone(saw), l.Noted()...), at))
		if !sameEntries(got.Instances, seen.Instances) || !sameEntries(got.Targets, seen.Targets) || !sameEntries(got.Agents, seen.Agents) {
			t.Errorf("%s: replay = %+v, want what the survey found: %+v", what, got, seen)
		}
	}

	for _, target := range []revier.TargetName{"home", "editor"} {
		if _, err := press(ctx, c, p, target); err != nil {
			t.Fatalf("go %s: %v", target, err)
		}
	}
	home := landed(t, c, "home")
	rt.AddPanel(home, agent("2", "abc-123", "/home/user/dev/github/revier/wt"))
	step("both open")
	if got := l.Noted(record.KindGo); len(got) != 2 || got[0].Target != "home" || got[1].Target != "editor" || got[0].Err != "" {
		t.Errorf("go lines = %+v, want one for home and one for editor", got)
	}

	rt.Remove(home)
	step("home closed")

	editor := landed(t, c, "editor")
	wm.SetInstancesErr(errors.New("wctl list: timeout"))
	r := c.Survey(ctx, projects)
	at := time.Now()
	saw = append(saw, observer.Saw(c.SeenHere(r), at)...)
	got := machineHere(t, record.Replay(append(slices.Clone(saw), l.Noted()...), at))
	if !slices.ContainsFunc(got.Hosts, func(h record.HostState) bool {
		return h.Host == "wm" && strings.Contains(h.Unknown, "wctl list: timeout")
	}) {
		t.Errorf("hosts = %+v, want wm unknown with its error", got.Hosts)
	}
	kept := record.Target{Project: "revier", Target: "editor", Host: "wm", Ref: editor.ID, Window: true}
	if !slices.Contains(got.Targets, kept) {
		t.Errorf("targets = %+v, want the editor kept as last seen while wm cannot list", got.Targets)
	}

	wm.SetInstancesErr(nil)
	step("wm back")
}

// What an agent said is not in the event file (decisions/0112), nor in the
// state record.
func TestAnAgentsMessageIsInNoRecord(t *testing.T) {
	const said = "merge it?"
	rt := hosttest.NewRuntime("rt")
	probe := &hosttest.FakeProbe{Harness: "claude", Marker: "claude", State: revier.AgentState{Harness: "claude", Status: revier.StatusDone, Message: said}}
	l := &hosttest.FakeLedger{}
	c := &core.Core{Runtime: rt, View: rt, Probes: []revier.AgentProbe{probe}, Ledger: l}
	p := prepared(t, project())
	if _, err := press(t.Context(), c, p, "home"); err != nil {
		t.Fatal(err)
	}
	rt.AddPanel(landed(t, c, "home"), agent("2", "abc-123", ""))
	r := c.Survey(t.Context(), []core.Project{p})
	if agents := r.Views[0].Agents; len(agents) != 1 || agents[0].State.Message != said {
		t.Fatalf("agents = %+v, want one with the message", agents)
	}
	if err := c.GoAgent(t.Context(), p.Name, r.Views[0].Agents[0]); err != nil {
		t.Fatal(err)
	}
	kept, err := json.Marshal([]any{c.SeenHere(r), l.Noted(), l.Recorded()})
	if err != nil || !strings.Contains(string(kept), `"claude"`) || strings.Contains(string(kept), said) {
		t.Errorf("record and events = %s, %v; want the agent without what it said", kept, err)
	}
}

// A press that fails is in the record with its error, and is no use of the
// project in the event file.
func TestAFailedGoIsRecordedWithItsError(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	rt.OpenErr = errors.New("hc: no socket")
	l := &hosttest.FakeLedger{}
	c := &core.Core{Runtime: rt, View: rt, Ledger: l}
	if _, err := press(context.Background(), c, prepared(t, project()), "home"); err == nil {
		t.Fatal("press succeeded, want the open's error")
	}
	got := l.Noted(record.KindGo)
	if len(got) != 1 || got[0].Project != "revier" || got[0].Target != "home" || !strings.Contains(got[0].Err, "no socket") {
		t.Errorf("go lines = %+v, want one for revier:home with the error", got)
	}
	if e := l.Recorded(); len(e) != 0 {
		t.Errorf("events = %+v, want none", e)
	}
}

// The line of a press carries the time of the press, as its event does: the
// wait for a window comes after it, and a replay must not put the press
// behind one made while the editor came up.
func TestAGoLineCarriesTheTimeOfThePress(t *testing.T) {
	shortBindWait(t)
	l := &hosttest.FakeLedger{}
	c := &core.Core{Runtime: hosttest.NewRuntime("rt"), Window: hosttest.NewLateWindows("wm"), Ledger: l}

	if _, _, err := c.ActivateWaiting(t.Context(), prepared(t, project()), "editor", nil); err != nil {
		t.Fatalf("ActivateWaiting: %v", err)
	}
	waited := time.Now()

	got := l.Noted(record.KindGo)
	if len(got) != 1 || got[0].Time.IsZero() || waited.Sub(got[0].Time) < core.BindWait {
		t.Errorf("go lines = %+v, want one stamped before the wait of %s that ended at %s", got, core.BindWait, waited)
	}
}

// machineHere is what a replay says of this machine.
func machineHere(t *testing.T, st record.State) record.Machine {
	t.Helper()
	for _, m := range st.Machines {
		if m.Machine == "" {
			return m
		}
	}
	t.Fatalf("replay = %+v, want this machine", st)
	return record.Machine{}
}

// sameEntries reports whether a and b hold the same entries, in any order.
func sameEntries[T comparable](a, b []T) bool {
	if len(a) != len(b) {
		return false
	}
	for _, e := range a {
		if !slices.Contains(b, e) {
			return false
		}
	}
	return true
}
