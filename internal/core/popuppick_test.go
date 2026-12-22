package core_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/state"
	"github.com/hk9890/revier/internal/testenv"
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

// tellsBeforeTheRaise is a popup's surface that fails the test when it is told
// a message after wm focused a window.
func tellsBeforeTheRaise(t *testing.T, wm *hosttest.Fake) *hosttest.FakePopupSurface {
	return &hosttest.FakePopupSurface{OnTell: func() {
		if len(wm.Focuses) != 0 {
			t.Errorf("the popup was told after the focuses %v, want before the raise", wm.Focuses)
		}
	}}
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
		surface := tellsBeforeTheRaise(t, wm)
		c := &core.Core{Window: wm, PopupSurface: surface}

		ref, err := c.PopupOn(t.Context(), pick, nil, popupArgv)
		if err != nil || ref != open {
			t.Fatalf("%s: PopupOn = %v, %v; want the open popup", name, ref, err)
		}
		if !slices.Equal(surface.Told, []core.PopupMessage{pick}) {
			t.Errorf("%s: told %v; want the pick once, and no switch", name, surface.Told)
		}
		if !slices.Equal(wm.Focuses, []revier.TargetRef{open}) || len(wm.Opened) != 0 {
			t.Errorf("%s: focuses = %v, opened = %v; want the popup raised, none opened", name, wm.Focuses, wm.Opened)
		}
	}
}

// A pick the open popup could not be told still raises it, and the press
// fails, so the caller learns the popup shows what it showed.
func TestAPickNoSurfaceTookStillRaisesAndFails(t *testing.T) {
	wm := hosttest.New("wm")
	open := wm.Add("revier", core.PopupClass)
	refused := &hosttest.FakePopupSurface{Err: errors.New("popup switch: connection refused")}
	for name, c := range map[string]*core.Core{
		"no surface wired":      {Window: wm},
		"no surface listens on": {Window: wm, PopupSurface: refused},
	} {
		wm.Focuses = nil
		ref, err := c.PopupOn(t.Context(), core.PopupPick{Project: "revier"}, nil, popupArgv)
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
	surface := &hosttest.FakePopupSurface{}
	c := &core.Core{Window: wm, PopupSurface: surface}
	if _, err := c.PopupOn(t.Context(), core.PopupPick{Agent: "57a21de0"}, nil, popupArgv); err != nil {
		t.Fatalf("PopupOn: %v", err)
	}
	if len(wm.Opened) != 1 || len(surface.Told) != 0 {
		t.Errorf("opened = %v, told = %v; want one launch and no socket told", wm.Opened, surface.Told)
	}
}

// A press that raises the hidden popup tells it, before the raise, the
// project of the window the key was pressed over, so the popup opens on it
// as a launch does: also over a window that no rule matches and a binding or
// an attachment holds. A popup on the screen keeps the user's cursor, a press
// that picks opens on its pick, and a window of no project tells nothing.
func TestARaiseOfTheHiddenPopupTellsItTheFocusedWindowsProject(t *testing.T) {
	projects := []core.Project{prepared(t, project())}
	none := func(revier.TargetRef) state.State { return state.State{} }
	bound := func(w revier.TargetRef) state.State {
		return state.State{Bound: map[revier.ProjectName]map[revier.TargetName]revier.TargetRef{"revier": {"editor": w}}}
	}
	attached := func(w revier.TargetRef) state.State {
		return state.State{Attached: map[revier.ProjectName][]revier.TargetRef{"revier": {w}}}
	}
	for _, c := range []struct {
		name      string
		minimized bool
		class     string
		holds     func(revier.TargetRef) state.State
		pick      core.PopupPick
		want      []core.PopupMessage
	}{
		{"hidden, over the editor", true, "code", none, core.PopupPick{}, []core.PopupMessage{core.PopupFocused{Project: "revier"}}},
		{"over a bound window no rule matches", true, "firefox", bound, core.PopupPick{}, []core.PopupMessage{core.PopupFocused{Project: "revier"}}},
		{"over an attached window no rule matches", true, "firefox", attached, core.PopupPick{}, []core.PopupMessage{core.PopupFocused{Project: "revier"}}},
		{"on the screen", false, "code", none, core.PopupPick{}, nil},
		{"over a window of no project", true, "firefox", none, core.PopupPick{}, nil},
		{"a pick", true, "code", none, core.PopupPick{Project: "revier"}, []core.PopupMessage{core.PopupPick{Project: "revier"}}},
	} {
		wm := hosttest.New("wm")
		open := wm.AddInstance(revier.Instance{Title: "revier", Class: core.PopupClass, Minimized: c.minimized})
		over := wm.Add("main.go", c.class)
		wm.SetFocus(over)
		surface := tellsBeforeTheRaise(t, wm)
		cc := &core.Core{Window: wm, Ledger: &hosttest.FakeLedger{Stored: c.holds(over)}, PopupSurface: surface}

		if ref, err := cc.PopupOn(t.Context(), c.pick, projects, popupArgv); err != nil || ref != open {
			t.Fatalf("%s: PopupOn = %v, %v; want the open popup", c.name, ref, err)
		}
		if !slices.Equal(surface.Told, c.want) {
			t.Errorf("%s: told %v, want %v", c.name, surface.Told, c.want)
		}
	}
}

// A target key pressed over the focused popup, asked by the desktop's key,
// is the popup's: no project owns the popup's window, and the project revier
// focused last is not the one the user looks at. A command that did not ask
// falls back to that one as before.
func TestATargetKeyOverThePopupIsThePopups(t *testing.T) {
	projects := []core.Project{prepared(t, project())}
	wm := hosttest.New("wm")
	wm.SetFocus(wm.Add("revier", core.PopupClass))
	l := &hosttest.FakeLedger{}
	l.Stored.Current = "revier"
	c := &core.Core{Window: wm, Ledger: l}

	if _, err := c.ProjectFor(t.Context(), projects, core.Ask{Away: true, Popup: true}); !errors.Is(err, core.ErrOverPopup) {
		t.Errorf("ProjectFor(Popup) over the popup: err = %v, want ErrOverPopup", err)
	}
	if p, err := c.ProjectFor(t.Context(), projects, core.Ask{Away: true}); err != nil || p.Name != "revier" {
		t.Errorf("ProjectFor over the popup = %q, %v; want the last project", p.Name, err)
	}
}

// GoInPopup tells the popup the target, and fails with no socket to tell.
func TestGoInPopupTellsThePopupTheTarget(t *testing.T) {
	surface := &hosttest.FakePopupSurface{}
	c := &core.Core{PopupSurface: surface}
	if err := c.GoInPopup(t.Context(), "editor"); err != nil || !slices.Equal(surface.Told, []core.PopupMessage{core.PopupGo{Target: "editor"}}) {
		t.Errorf("GoInPopup = %v, told %v; want editor told", err, surface.Told)
	}
	if err := (&core.Core{}).GoInPopup(t.Context(), "editor"); !errors.Is(err, core.ErrNoPopupSocket) {
		t.Errorf("GoInPopup with no socket = %v, want ErrNoPopupSocket", err)
	}
}

// A popup that cannot be told fails a press that has only the popup to carry
// it out, a pick or a go, and leaves any other press the raise it was. A
// surface that does not answer is on the log for every message; with none
// wired, a press that goes on writes nothing.
func TestAnUnreachablePopupFailsOnlyAPickAndAGo(t *testing.T) {
	projects := []core.Project{prepared(t, project())}
	press := func(minimized bool, pick core.PopupPick) func(*testing.T, *core.Core) error {
		return func(t *testing.T, c *core.Core) error {
			wm := hosttest.New("wm")
			open := wm.AddInstance(revier.Instance{Title: "revier", Class: core.PopupClass, Minimized: minimized})
			wm.SetFocus(open)
			if minimized {
				wm.SetFocus(wm.Add("main.go", "code"))
			}
			c.Window = wm
			ref, err := c.PopupOn(t.Context(), pick, projects, popupArgv)
			if ref != open || !slices.Equal(wm.Focuses, []revier.TargetRef{open}) {
				t.Errorf("PopupOn = %v, focuses %v; want the popup raised", ref, wm.Focuses)
			}
			return err
		}
	}
	for name, tc := range map[string]struct {
		press func(*testing.T, *core.Core) error
		msg   string
		fails bool
	}{
		"the switch":          {press(false, core.PopupPick{}), "popup: switch", false},
		"the focused project": {press(true, core.PopupPick{}), "popup: tell the focused project", false},
		"a pick":              {press(false, core.PopupPick{Project: "revier"}), "popup: pick", true},
		"a go":                {func(t *testing.T, c *core.Core) error { return c.GoInPopup(t.Context(), "editor") }, "popup: go", true},
	} {
		refused := errors.New("popup switch: connection refused")
		for wired, c := range map[string]*core.Core{"no surface wired": {}, "none listens": {PopupSurface: &hosttest.FakePopupSurface{Err: refused}}} {
			t.Run(name+", "+wired, func(t *testing.T) {
				logged := testenv.CaptureLog(t)
				want := core.ErrNoPopupSocket
				if wired == "none listens" {
					want = refused
				}
				if err := tc.press(t, c); errors.Is(err, want) != tc.fails || (err != nil) != tc.fails {
					t.Errorf("err = %v, want the press to fail with %q: %v", err, want, tc.fails)
				}
				level := "WARN"
				if tc.fails {
					level = "ERROR"
				}
				line := `"level":"` + level + `","msg":"` + tc.msg + `"`
				if says := strings.Contains(logged.String(), line); says != (tc.fails || want == refused) {
					t.Errorf("logged %s: %v, want %v:\n%s", line, says, !says, logged.String())
				}
			})
		}
	}
}
