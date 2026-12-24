package core_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/pkg/revier"
)

// raisingView is a view whose OS windows only it can raise, as one that draws
// on another machine's desktop.
type raisingView struct {
	*hosttest.FakeView
	raised []string
	err    error
}

func (v *raisingView) Raise(_ context.Context, ref revier.TargetRef) error {
	v.raised = append(v.raised, ref.Title)
	return v.err
}

// A press raises through the view, by the instance's title: a launch once it
// is shown, and an instance that is open.
func TestAPressRaisesThroughAViewThatRaisesItself(t *testing.T) {
	view := &raisingView{FakeView: hosttest.NewView("relay")}
	c := &core.Core{Runtime: hosttest.NewRuntime("rt"), View: view}
	p := prepared(t, diffProject())
	for _, state := range []string{"launch", "open", "open with its window closed"} {
		if state == "open with its window closed" {
			view.CloseWindow(view.Opened[0])
		}
		view.raised = nil
		res, _, err := c.ActivateWaiting(t.Context(), p, "diff", nil)
		if err != nil {
			t.Fatalf("%s: %v", state, err)
		}
		if !slices.Equal(view.raised, []string{"diff"}) {
			t.Errorf("%s: raised %q, want diff once (%v)", state, view.raised, res)
		}
		view.Blur()
	}
}

// A raise that fails is the press's failure where the window was open, as the
// window host's is, and leaves a launch as it ran.
func TestARaiseThatFailsInTheViewFailsThePressOfAnOpenWindow(t *testing.T) {
	view := &raisingView{FakeView: hosttest.NewView("relay"), err: errors.New("lost")}
	c := &core.Core{Runtime: hosttest.NewRuntime("rt"), View: view}
	p := prepared(t, diffProject())
	if _, _, err := c.ActivateWaiting(t.Context(), p, "diff", nil); err != nil {
		t.Errorf("a launch whose raise failed = %v, want it to stand", err)
	}
	view.Blur()
	if _, _, err := c.ActivateWaiting(t.Context(), p, "diff", nil); !errors.Is(err, view.err) {
		t.Errorf("a press whose raise failed = %v, want %v", err, view.err)
	}
}

// diffProject is a home and a diff on the runtime, each found by its name.
func diffProject() revier.Project {
	real := func(name string) *revier.Realization {
		return &revier.Realization{Name: name, Launch: []string{"x"}, Match: revier.Match{Title: "^" + name + "$"}}
	}
	return revier.Project{Name: "revier", Path: "/p", Targets: []revier.Target{
		{Name: "home", Home: true, Runtime: real("home")}, {Name: "diff", Runtime: real("diff")},
	}}
}
