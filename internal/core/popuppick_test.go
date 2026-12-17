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

// A pick is refused before any window opens when it can name nothing: an
// unknown project, an address the files do not declare or that names no
// panel, a session id with a character no id has, or both an agent and a
// project. Whether an agent holds what it names is the surface's to find.
func TestCheckPickRefusesWhatCanNameNothing(t *testing.T) {
	projects := []core.Project{prepared(t, project())}
	for _, pick := range []core.PopupPick{
		{},
		{Project: "revier"},
		{Agent: "57a21de0-b9d4-4f12-934a-46836f82cd45"},
		{Agent: "ses_01K3bV8EMqUFfZyRvKath2Ud"},
		{Agent: "revier:home:245"},
	} {
		if err := core.CheckPick(projects, pick); err != nil {
			t.Errorf("CheckPick(%+v) = %v, want nil", pick, err)
		}
	}
	for _, pick := range []core.PopupPick{
		{Project: "nope"},
		{Agent: "nope:home:245"},
		{Agent: "revier:nowhere:245"},
		{Agent: "revier:home"},
		{Agent: "revier:home:"},
		{Agent: "a session; rm -rf ~"},
		{Agent: "revier://agent/57a21de0"},
		{Agent: strings.Repeat("a", 257)},
		{Agent: "revier:home:245", Project: "revier"},
		{Agent: "revier:home:9\x1b]52;c;aGk=\a"},
	} {
		if err := core.CheckPick(projects, pick); err == nil {
			t.Errorf("CheckPick(%+v) = nil, want a refusal", pick)
		}
	}
}

// A pick names an agent by the session it holds or by its address; an agent
// no target holds has no address, so only its session names it.
func TestAPickNamesAnAgentBySessionOrAddress(t *testing.T) {
	held := revier.AgentView{Panel: "245", Target: "home", State: revier.AgentState{Session: "57a21de0"}}
	loose := revier.AgentView{Panel: "9", State: revier.AgentState{Session: "ses_9"}}
	for _, c := range []struct {
		pick  core.PopupPick
		agent revier.AgentView
		want  bool
	}{
		{core.PopupPick{Agent: "57a21de0"}, held, true},
		{core.PopupPick{Agent: "revier:home:245"}, held, true},
		{core.PopupPick{Agent: "revier:home:246"}, held, false},
		{core.PopupPick{Agent: "other:home:245"}, held, false},
		{core.PopupPick{Agent: "ses_9"}, loose, true},
		{core.PopupPick{Agent: "revier::9"}, loose, false},
		{core.PopupPick{Project: "revier"}, held, false},
		{core.PopupPick{Agent: ""}, revier.AgentView{}, false},
	} {
		if got := c.pick.Picks("revier", c.agent); got != c.want {
			t.Errorf("%+v picks %+v = %v, want %v", c.pick, c.agent, got, c.want)
		}
	}
}

// The project a pick opens on is the one it names, or its address's; a
// session names none.
func TestAPickOpensOnTheProjectItNames(t *testing.T) {
	for pick, want := range map[core.PopupPick]revier.ProjectName{
		{Project: "notes"}:         "notes",
		{Agent: "revier:home:245"}: "revier",
		{Agent: "57a21de0-b9d4"}:   "",
		{}:                         "",
	} {
		if got := pick.PickProject(); got != want {
			t.Errorf("%+v: PickProject = %q, want %q", pick, got, want)
		}
	}
}

// picks stands for the popup's socket: it records each pick it was told,
// with the focuses the window host had made by then, and fails each with
// err.
type picks struct {
	told    []core.PopupPick
	focused []int
	wm      *hosttest.Fake
	err     error
}

func (p *picks) pickPopup(_ context.Context, pick core.PopupPick) error {
	p.told = append(p.told, pick)
	p.focused = append(p.focused, len(p.wm.Focuses))
	return p.err
}

// A press that picks tells the open popup the pick before it raises it, so
// the surface has it at the focus: hidden, behind another window, or
// focused already, where it is no switch.
func TestAPickReachesTheOpenPopupBeforeItsRaise(t *testing.T) {
	pick := core.PopupPick{Agent: "revier:home:245"}
	for name, focusPopup := range map[string]bool{"behind another window": false, "focused already": true} {
		wm := hosttest.New("wm")
		open := wm.Add("revier", core.PopupClass)
		other := wm.Add("session:demo", "kitty")
		wm.SetFocus(other)
		if focusPopup {
			wm.SetFocus(open)
		}
		sw := &switches{}
		told := &picks{wm: wm}
		c := &core.Core{Window: wm, SwitchPopup: sw.switchPopup, PickPopup: told.pickPopup}

		ref, err := c.PopupOn(t.Context(), pick, popupArgv)
		if err != nil || ref != open {
			t.Fatalf("%s: PopupOn = %v, %v; want the open popup", name, ref, err)
		}
		if !slices.Equal(told.told, []core.PopupPick{pick}) || told.focused[0] != 0 {
			t.Errorf("%s: told %v after %v focuses; want the pick once, before the raise", name, told.told, told.focused)
		}
		if sw.calls != 0 || !slices.Equal(wm.Focuses, []revier.TargetRef{open}) || len(wm.Opened) != 0 {
			t.Errorf("%s: switches = %d, focuses = %v, opened = %v; want the popup raised, no switch, none opened", name, sw.calls, wm.Focuses, wm.Opened)
		}
	}
}

// A pick the open popup could not be told still raises it, and the press
// fails, so the caller learns the popup shows what it showed.
func TestAPickNoSurfaceTookStillRaisesAndFails(t *testing.T) {
	wm := hosttest.New("wm")
	open := wm.Add("revier", core.PopupClass)
	refused := &picks{wm: wm, err: errors.New("popup switch: connection refused")}
	for name, c := range map[string]*core.Core{
		"no pick wired":         {Window: wm},
		"no surface listens on": {Window: wm, PickPopup: refused.pickPopup},
	} {
		wm.Focuses = nil
		ref, err := c.PopupOn(t.Context(), core.PopupPick{Project: "revier"}, popupArgv)
		if err == nil || ref != open || !slices.Equal(wm.Focuses, []revier.TargetRef{open}) {
			t.Errorf("%s: PopupOn = %v, %v, focuses %v; want the popup raised and an error", name, ref, err, wm.Focuses)
		}
	}
}

// A press that picks with no popup open launches it and tells no socket: the
// launch carries the pick in what argv returns.
func TestAPickWithNoPopupOpenLaunchesIt(t *testing.T) {
	wm := hosttest.New("wm")
	wm.Workarea = 5120
	told := &picks{wm: wm}
	c := &core.Core{Window: wm, PickPopup: told.pickPopup}
	if _, err := c.PopupOn(t.Context(), core.PopupPick{Agent: "57a21de0"}, popupArgv); err != nil {
		t.Fatalf("PopupOn: %v", err)
	}
	if len(wm.Opened) != 1 || len(told.told) != 0 {
		t.Errorf("opened = %v, told = %v; want one launch and no socket told", wm.Opened, told.told)
	}
}
