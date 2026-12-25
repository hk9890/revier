package core_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/state"
	"github.com/hk9890/revier/pkg/revier"
)

// refusing is the project with one target whose launch argv cannot be
// rendered: {{.Vars.absent}} is a key the project does not declare.
func refusing() revier.Project {
	p := project()
	p.Targets = append(p.Targets, revier.Target{
		Name: "web",
		Window: &revier.Realization{
			Launch: []string{"browser", "{{.Vars.absent}}"},
			Match:  revier.Match{Class: "^browser$"},
		},
	})
	return p
}

func viewByName(v revier.ProjectView) map[revier.TargetName]revier.TargetView {
	out := map[revier.TargetName]revier.TargetView{}
	for _, tv := range v.Targets {
		out[tv.Name] = tv
	}
	return out
}

// A refused target reports itself unavailable with the reason, and the rest of
// the project surveys exactly as it did before. The survey is where a user
// reads why a target is not there, so the reason travels with it
// (decisions/0085).
func TestSurveyReportsARefusedTargetWithItsReason(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	rt.Add("session:revier", "kitty")
	win := hosttest.New("win")
	c := &core.Core{Runtime: rt, View: rt, Window: win}

	report := c.Survey(context.Background(), []core.Project{prepared(t, refusing())})
	v := report.Views[0]
	by := viewByName(v)

	web := by["web"]
	if web.Available {
		t.Error("a target whose launch does not render must not report available")
	}
	if !strings.Contains(web.Reason, "absent") {
		t.Errorf("Reason = %q, want the template key that is missing", web.Reason)
	}
	if !by["editor"].Available || !by["diff"].Available {
		t.Errorf("the sound targets should still resolve: %+v", v.Targets)
	}
	if !v.Running {
		t.Error("home is up, so the project is running")
	}
}

// A target no host here can realize is the expected result on a machine
// without that host, and says nothing further. Only a target its own config
// refused carries a Reason, so the two never read alike.
func TestAMissingHostIsNotAReason(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	c := &core.Core{Runtime: rt, View: rt} // no window host

	report := c.Survey(context.Background(), []core.Project{prepared(t, project())})
	editor := viewByName(report.Views[0])["editor"]
	if editor.Available {
		t.Fatal("editor is window-only and no window host is configured")
	}
	if editor.Reason != "" {
		t.Errorf("Reason = %q, want none: nothing in the file is wrong", editor.Reason)
	}
}

// Pressing a refused target's key fails loudly, with the reason. Nothing is
// launched from a launch argv that did not render: this is the cost of
// keeping the project loaded, and it is paid at the one key it belongs to.
func TestGoOnARefusedTargetFailsWithTheReason(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	win := hosttest.New("win")
	c := &core.Core{Runtime: rt, View: rt, Window: win}

	_, err := press(context.Background(), c, prepared(t, refusing()), "web")
	if err == nil {
		t.Fatal("want the keypress refused")
	}
	if !strings.Contains(err.Error(), "absent") {
		t.Errorf("err = %v, want the reason the target was refused", err)
	}
	if len(win.Opened) != 0 {
		t.Errorf("opened %v, want nothing launched", win.Opened)
	}
}

// An invalid project keeps its place in the view, carrying why. It is listed
// precisely so the reason has somewhere to be read.
func TestSurveyListsAnInvalidProject(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	c := &core.Core{Runtime: rt, View: rt}

	p := core.PrepareProject(revier.Project{Name: "broken"})
	p.Invalid = errors.New("demo.toml: expected a key at line 2")

	report := c.Survey(context.Background(), []core.Project{p})
	if len(report.Views) != 1 {
		t.Fatalf("%d views, want the invalid project listed", len(report.Views))
	}
	if got := report.Views[0].Invalid; !strings.Contains(got, "line 2") {
		t.Errorf("Invalid = %q, want the reason carried into the view", got)
	}
}

// A project whose file does not load holds no target, so every operation on it
// answers with the file's reason and not with a target that is missing.
func TestAnInvalidProjectRefusesWithItsReason(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	c := &core.Core{Runtime: rt, View: rt}
	p := core.PrepareProject(revier.Project{Name: "broken"})
	p.Invalid = errors.New("broken.toml: expected a key at line 2")

	for name, op := range map[string]func() error{
		"press":          func() error { _, err := press(t.Context(), c, p, "home"); return err },
		"Running":        func() error { _, err := c.Running(t.Context(), p, "home"); return err },
		"AgentWorkspace": func() error { _, err := c.AgentWorkspace(t.Context(), p, "home"); return err },
		"AgentTarget":    func() error { _, err := c.AgentTarget(p); return err },
		"Agent":          func() error { _, err := c.Agent(t.Context(), p, ""); return err },
		"Agent home":     func() error { _, err := c.Agent(t.Context(), p, "home"); return err },
		"PauseScopeIn":   func() error { _, err := core.PauseScopeIn(p, "home"); return err },
	} {
		if err := op(); !errors.Is(err, p.Invalid) {
			t.Errorf("%s: err = %v, want the reason the file does not load", name, err)
		}
	}
	if len(rt.Opened) != 0 {
		t.Errorf("opened %v, want nothing", rt.Opened)
	}
}

// A refused target matches nothing, in every lookup and not only in the ones
// that resolve. The bind of a late launch reads every compiled window rule
// directly, so a refused target whose match was left at the zero CompiledMatch -
// which constrains nothing and takes every instance - would match every window
// on the machine, and no late launch would be bound again.
func TestARefusedTargetMatchesNothing(t *testing.T) {
	p := project()
	// The window match does not compile; the runtime match beside it is
	// sound, and is the one a refusal that blanks only the failed match
	// would leave taking everything.
	p.Targets = append(p.Targets, revier.Target{
		Name:    "both",
		Window:  &revier.Realization{Launch: []string{"code"}, Match: revier.Match{Class: "("}},
		Runtime: &revier.Realization{Name: "both", Launch: []string{"sh"}, Match: revier.Match{Title: "^both$"}},
	})
	prep := prepared(t, p)
	if prep.TargetErr(len(prep.Targets)-1) == nil {
		t.Fatal("the target should be refused for its pattern")
	}

	now := time.Now()
	wm, l := hosttest.New("wm"), &hosttest.FakeLedger{}
	l.Stored.SetAside(state.Launch{Project: "revier", Target: "editor", At: now})
	c := &core.Core{Runtime: hosttest.NewRuntime("rt"), Window: wm, Ledger: l}
	editor := wm.Add("revier - code", "code")

	if st := settleAt(t, c, []core.Project{prep}, now); st.Bound["revier"]["editor"] != editor {
		t.Errorf("bound %v, want the editor's window %v: no other target of this project matches it", st.Bound, editor)
	}
}
