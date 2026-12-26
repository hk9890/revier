package tui_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/popupswitch"
	"github.com/hk9890/revier/internal/theme"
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
		m := pickWorld(t).WithSwitchSocket(popupSocket(t))
		if err := (popupswitch.Surface{}).Tell(t.Context(), core.PopupPick{Agent: agent}); err != nil {
			t.Fatalf("%s: Tell: %v", name, err)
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
	fresh := popupOf(c, projects, emptyState(t)).WithPick(core.PopupPick{Agent: "beta:home:2"})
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
	if f := footer(m); !strings.Contains(f, "no open agent has the session or the address s-gone") {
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
	if f := footer(m); strings.Contains(f, "s-later") {
		t.Errorf("footer = %q, want the dropped pick said nowhere", f)
	}
}

// A pick that comes while the popup has no focus waits for the focus the
// press gives it: the desktop may have hidden the popup without a word, and
// the raise from that hide clears what the pick would have shown.
func TestAPickWithoutTheFocusWaitsForTheRaise(t *testing.T) {
	m := pickWorld(t)
	m, _ = update(m, tea.BlurMsg{})
	m, _ = update(m, tui.Picked(core.PopupPick{Agent: "s-beta"}))
	if q := query(m); strings.Contains(q, "filter agents") {
		t.Fatalf("query line = %q without the focus, want the pick held", q)
	}
	if err := m.Core().Ledger.MarkPopupHidden(); err != nil {
		t.Fatal(err)
	}
	m, _ = update(m, tea.FocusMsg{})
	onAgentList(t, m, "beta at rest", "the raise from the desktop's hide shows the pick")
}

// A project pick that reaches a popup before its first survey stands: the
// survey does not put the cursor back on the project the launch started on.
func TestAProjectPickBeforeTheFirstSurveyStands(t *testing.T) {
	m := pickWorld(t)
	c, projects := m.Core(), m.Projects()
	fresh := tui.NewWithoutWaits(c, projects, emptyState(t), configHome(), &config.Config{}, time.Second, theme.Default(), "gamma").WithPopup().StaticCursors()
	fresh, _ = update(fresh, tui.Picked(core.PopupPick{Project: "alpha"}))
	fresh = resize(survey(fresh), 160, 30)
	wantSelected(t, fresh, "alpha", "the pick came after the launch")
}

// A second press of the key can come over the socket before the terminal
// reports the focus the first gave. The popup shows the agents all the same,
// after a hide by Esc and after one by the desktop, and the report that comes
// late does not put the projects back.
func TestASwitchBeforeTheFocusReportOfItsRaiseStands(t *testing.T) {
	for name, hidden := range map[string]func(tui.Model) tui.Model{
		"Esc": func(m tui.Model) tui.Model { return m.HiddenByEsc() },
		"the desktop": func(m tui.Model) tui.Model {
			m, _ = update(m, tea.BlurMsg{})
			return m
		},
	} {
		m := hidden(pickWorld(t))
		if err := m.Core().Ledger.MarkPopupHidden(); err != nil {
			t.Fatal(err)
		}
		m, _ = update(m, tui.SwitchPressed())
		m, _ = update(m, tea.FocusMsg{})
		if q := query(m); !strings.Contains(q, "filter agents") {
			t.Errorf("hidden by %s: query line = %q, want the agent list", name, q)
		}
	}
}

// A switch that comes as the popup leaves the screen is no raise: with no press
// that raised it, the popup stays hidden and surveys nothing.
func TestASwitchWithNoRaiseLeavesThePopupHidden(t *testing.T) {
	m, _ := update(pickWorld(t).HiddenByEsc(), tui.SwitchPressed())
	if !m.Hidden() {
		t.Error("the switch took the hidden popup as raised")
	}
}

// A raise of the hidden popup opens on the project of the window the key was
// pressed over, which the press told it before the raise. With no word, the
// raise shows the row the hide left; a word that comes once the popup is up
// again is late, and the cursor stays the user's.
func TestARaiseOpensOnTheProjectOfTheWindowItWasPressedOver(t *testing.T) {
	m := pickWorld(t)
	m, _ = press(m, "home")
	wantSelected(t, m, "gamma", "the top row")

	m = m.HiddenByEsc()
	m, _ = update(m, tui.FocusedOn("beta"))
	m, _ = update(m, tea.FocusMsg{})
	wantSelected(t, m, "beta", "the raise was pressed over beta's window")

	m = m.HiddenByEsc()
	m, _ = update(m, tea.FocusMsg{})
	wantSelected(t, m, "beta", "a raise with no word shows the row the hide left")

	m, _ = update(m, tui.FocusedOn("alpha"))
	m = m.HiddenByEsc()
	m, _ = update(m, tea.FocusMsg{})
	wantSelected(t, m, "beta", "a word that came while the popup was up is dropped")
}

// A raise pressed over a window of a project whose file is newer than the
// popup's last read opens on that project once the files are read again: the
// row the hide left took the first Enter or del. A press of the user's before
// that keeps the cursor theirs, and so does a name that no file has.
func TestARaiseOverAProjectWhoseFileIsNewOpensOnIt(t *testing.T) {
	for _, tc := range []struct {
		name, over, press, want string
	}{
		{"new file", "new", "", "new"},
		{"a press before the files", "new", "down", "beta"},
		{"a wheel turn before the files", "new", "wheel", "beta"},
		{"no such file", "nosuch", "", "alpha"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := configRoot(t, sharedTargets)
			dir := config.ProjectsDir(root)
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			add := func(name string) {
				if err := os.WriteFile(filepath.Join(dir, name+".toml"), []byte("path = \"/tmp/"+name+"\"\n"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			add("alpha")
			add("beta")
			_, projects, err := config.Load(root)
			if err != nil {
				t.Fatal(err)
			}
			rt := hosttest.NewRuntime("rt")
			m := resize(refreshed(t, &core.Core{Runtime: rt, View: rt}, projects, emptyState(t)), 120, 30).HiddenByEsc()
			wantSelected(t, m, "alpha", "the top row")

			add("new")
			m, _ = update(m, tui.FocusedOn(revier.ProjectName(tc.over)))
			m, files := update(m, tea.FocusMsg{})
			switch tc.press {
			case "":
			case "wheel":
				m = wheel(m, 5, tea.MouseWheelDown)
			default:
				m, _ = press(m, tc.press)
			}
			m, _ = deliver(m, files)
			wantSelected(t, m, tc.want, "the raise was pressed over a window of "+tc.over)
		})
	}
}

// A target key the desktop took over the popup runs for the popup's selected
// row, on the project list and on the agent list. A screen over the list
// takes none.
func TestATargetKeyOverThePopupRunsForTheSelectedRow(t *testing.T) {
	_, wm, c, projects := world(t, 2)
	wm.Add("revier", core.PopupClass)
	m := resize(survey(popupOf(c, projects, emptyState(t))), 160, 30)
	m, _ = press(m, "end")
	wantSelected(t, m, "project-00", "the last row, below the open project")

	m, cmd := update(m, tui.GoPressed("editor"))
	runAll(cmd)
	if len(wm.Opened) != 1 || wm.Opened[0].Match.Class != "^code-project-00$" {
		t.Fatalf("opened %+v, want the editor of the selected row", wm.Opened)
	}

	m = switched(m)
	_, cmd = update(m, tui.GoPressed("editor"))
	runAll(cmd)
	if len(wm.Opened) != 2 || !strings.Contains(wm.Opened[1].Match.Class, "project-01") {
		t.Errorf("opened %+v from the agent list, want the editor of the agent's project", wm.Opened)
	}

	m, _ = press(m, "alt+h")
	if _, cmd = update(m, tui.GoPressed("editor")); cmd != nil {
		runAll(cmd)
	}
	if len(wm.Opened) != 2 {
		t.Errorf("opened %+v under the help screen, want nothing more", wm.Opened)
	}
}

// The agent list's footer says what Esc does now: clear the query, else hide
// the popup, or quit any other surface.
func TestTheAgentListFooterSaysWhatEscDoes(t *testing.T) {
	popup := switched(pickWorld(t))
	if f := footer(popup); !strings.Contains(f, "esc hide") {
		t.Errorf("popup footer = %q, want esc hide", f)
	}
	if f := footer(typeInto(popup, "gamma")); !strings.Contains(f, "esc clear") {
		t.Errorf("popup footer with a query = %q, want esc clear", f)
	}
	plain, _, _ := listedSurface(t, 160, 30, listed{project: "alpha", status: revier.StatusIdle, on: "alpha at rest", session: "s-alpha"})
	if f := footer(switched(plain)); !strings.Contains(f, "esc quit") {
		t.Errorf("footer = %q, want esc quit", f)
	}
}
