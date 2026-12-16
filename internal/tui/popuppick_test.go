package tui_test

import (
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/popupswitch"
	"github.com/hk9890/revier/internal/tui"
	"github.com/hk9890/revier/pkg/revier"
)

// pickWorld is three agents in three projects, the popup over them, its
// project list in view. Agent i is panel i+1 of its project's home.
func pickWorld(t *testing.T) tui.Model {
	t.Helper()
	m, _, _ := listedSurface(t, 160, 30,
		listed{project: "alpha", status: revier.StatusIdle, on: "alpha at rest", session: "s-alpha"},
		listed{project: "beta", status: revier.StatusIdle, on: "beta at rest", session: "s-beta"},
		listed{project: "gamma", status: revier.StatusDone, on: "gamma is done", session: "s-gamma"},
	)
	return m.WithPopup()
}

// onAgentList reports the agent list in view, with its cursor on the row
// that says want.
func onAgentList(t *testing.T, m tui.Model, want, why string) {
	t.Helper()
	if q := query(m); !strings.Contains(q, "filter agents") {
		t.Fatalf("query line = %q, want the agent list: %s", q, why)
	}
	wantSelected(t, m, want, why)
}

// A pick over the popup's socket, a real one here, opens the agent list on
// the agent it names, by its address or by the session it holds: not on the
// done agent the list opens on by itself. The wait for the next press goes
// on.
func TestAPickOverTheSocketOpensTheAgentItNames(t *testing.T) {
	for name, agent := range map[string]string{"address": "beta:home:2", "session": "s-beta"} {
		path := filepath.Join(t.TempDir(), "popup.sock")
		ln, err := popupswitch.Listen(path)
		if err != nil {
			t.Fatalf("Listen: %v", err)
		}
		t.Cleanup(func() { _ = ln.Close() })
		m := pickWorld(t).WithSwitchSocket(ln)
		if err := popupswitch.Pick(t.Context(), path, popupswitch.Press{Agent: agent}); err != nil {
			t.Fatalf("%s: Pick: %v", name, err)
		}
		m, next := deliver(m, m.AwaitSwitch())
		onAgentList(t, m, "beta at rest", name+": the pick names it")
		if next == nil {
			t.Errorf("%s: the popup waits for no next press", name)
		}
	}
}

// A pick on the agent list already in view moves its cursor to the agent,
// with the query the user left there cleared.
func TestAPickMovesTheAgentListThatIsOpen(t *testing.T) {
	m := switched(pickWorld(t))
	m = typeInto(m, "gamma")
	m, _ = update(m, tui.Picked(core.PopupPick{Agent: "alpha:home:1"}))
	onAgentList(t, m, "alpha at rest", "the pick moves the cursor")
	if q := query(m); strings.Contains(q, "gamma") {
		t.Errorf("query line = %q, want the query cleared", q)
	}
}

// A hidden popup holds the pick until its raise, and shows it over what the
// raise clears: the raise alone opens on the projects.
func TestAHiddenPopupShowsThePickAtItsRaise(t *testing.T) {
	m := pickWorld(t).HiddenByEsc()
	m, _ = update(m, tui.Picked(core.PopupPick{Agent: "s-beta"}))
	m, _ = update(m, tea.FocusMsg{})
	onAgentList(t, m, "beta at rest", "the raise shows the pick")

	m = m.HiddenByEsc()
	m, _ = update(m, tea.FocusMsg{})
	if q := query(m); strings.Contains(q, "filter agents") {
		t.Errorf("query line = %q at a raise with no pick, want the projects", q)
	}
}

// A popup launched for an agent has no survey yet: it opens on the agent
// once the first survey holds it.
func TestALaunchedPopupOpensOnTheAgentOnceSurveyed(t *testing.T) {
	m := pickWorld(t)
	c, projects := m.Core(), m.Projects()
	fresh := popupOf(c, projects, stateWith(t, nil)).WithPick(core.PopupPick{Agent: "beta:home:2"})
	fresh = resize(survey(fresh), 160, 30)
	onAgentList(t, fresh, "beta at rest", "the first survey holds the agent")
}

// A pick of a project puts the project list's cursor on it, the agent list
// closed.
func TestAPickOfAProjectSelectsIt(t *testing.T) {
	m := switched(pickWorld(t))
	m, _ = update(m, tui.Picked(core.PopupPick{Project: "beta"}))
	if q := query(m); strings.Contains(q, "filter agents") {
		t.Fatalf("query line = %q, want the project list", q)
	}
	wantSelected(t, m, "beta", "the pick names it")
}

// A pick no survey after it holds ends with the footer saying so, once every
// host has answered; the list stays as it was.
func TestAPickOfNoAgentIsSaid(t *testing.T) {
	m := pickWorld(t)
	m, _ = update(m, tui.Picked(core.PopupPick{Agent: "s-gone"}))
	m = survey(m)
	if f := footer(m); !strings.Contains(f, "no agent holds s-gone") {
		t.Errorf("footer = %q, want the pick that found nothing said", f)
	}
	if q := query(m); strings.Contains(q, "filter agents") {
		t.Errorf("query line = %q, want the project list as it was", q)
	}
}

// A press of the user's while a pick waits drops the pick: the cursor is
// theirs, and a survey after does not move it.
func TestAPressDropsAPickStillWaiting(t *testing.T) {
	m := pickWorld(t)
	m, _ = update(m, tui.Picked(core.PopupPick{Agent: "s-later"}))
	m, _ = press(m, "down")
	m = survey(m)
	if f := footer(m); strings.Contains(f, "no agent holds") {
		t.Errorf("footer = %q, want the dropped pick said nowhere", f)
	}
}
