package tui_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/tui"
	"github.com/hk9890/revier/pkg/revier"
)

// shownAgent is one agent of shownWorld: its state, when it spoke last, when
// its prompt cache goes cold, and what its panel shows.
type shownAgent struct {
	status revier.Status
	at     time.Time
	cache  time.Time
	screen string
}

// shownWorld is one running project whose agents are in the given states,
// one probe to each, surveyed, with the pane's ask for when each spoke and
// the mirror's read of the agent the pane chose answered. Agent i's row reads
// "agent-i task", and its panel is i+1.
func shownWorld(t *testing.T, width, height int, agents ...shownAgent) (tui.Model, *hosttest.FakeRuntime, []*hosttest.FakeDetailedProbe) {
	t.Helper()
	m, rt, fakes := unsaidWorld(t, width, height, agents...)
	return m.Said().Mirrored(), rt, fakes
}

// unsaidWorld is shownWorld with neither ask answered: the pane as it stands
// when the project has just come under the cursor.
func unsaidWorld(t *testing.T, width, height int, agents ...shownAgent) (tui.Model, *hosttest.FakeRuntime, []*hosttest.FakeDetailedProbe) {
	t.Helper()
	rt := hosttest.NewRuntime("rt")
	rt.Screens = map[revier.PanelID]string{}
	var probes []revier.AgentProbe
	var fakes []*hosttest.FakeDetailedProbe
	var panels []revier.Panel
	for i, a := range agents {
		marker := fmt.Sprintf("agent-%d", i)
		id := revier.PanelID(fmt.Sprint(i + 1))
		p := hosttest.NewDetailedProbe("claude", marker)
		p.State = revier.AgentState{Harness: "claude", Status: a.status, Activity: marker + " task"}
		p.Said[id] = revier.AgentDetail{At: a.at, CacheUntil: a.cache}
		probes, fakes = append(probes, p), append(fakes, p)
		panels = append(panels, revier.Panel{ID: id, Kind: revier.PanelTool, Title: "claude " + marker})
		rt.Screens[id] = a.screen
	}
	projects := hosttest.Prepare([]revier.Project{{Name: "duo", Path: t.TempDir(), Targets: []revier.Target{
		{Name: "home", Home: true, Runtime: &revier.Realization{
			Name: "session:duo", Launch: []string{"x"}, Match: revier.Match{Title: "^session:duo$"}}},
	}}})
	rt.Add("session:duo", "kitty", panels...)
	c := &core.Core{Runtime: rt, View: rt, Probes: probes}
	return resize(refreshed(t, c, projects, emptyState(t)), width, height), rt, fakes
}

// The pane mirrors an agent's panel without the cursor going there: of the
// agents at rest, blocked or idle alike, the one whose cache goes cold
// soonest, and a working one only when none is at rest.
func TestTheAgentWhoseCacheGoesColdFirstIsMirrored(t *testing.T) {
	now := time.Now()
	m, _, _ := shownWorld(t, 140, 40,
		shownAgent{status: revier.StatusBlocked, cache: now.Add(50 * time.Minute), screen: "merge now or wait?"},
		shownAgent{status: revier.StatusWorking, screen: "still at it"},
		shownAgent{status: revier.StatusIdle, cache: now.Add(10 * time.Minute), screen: "resting now"})
	body := pane(m)
	if !strings.Contains(body, "Screen") || !strings.Contains(body, "resting now") {
		t.Errorf("pane does not mirror the agent whose cache goes cold first:\n%s", body)
	}
	if strings.Contains(body, "merge now or wait?") || strings.Contains(body, "still at it") {
		t.Errorf("pane mirrors another agent's panel:\n%s", body)
	}

	m, _, _ = shownWorld(t, 140, 30,
		shownAgent{status: revier.StatusWorking, screen: "still at it"},
		shownAgent{status: revier.StatusIdle, screen: "resting now"})
	if body := pane(m); !strings.Contains(body, "resting now") {
		t.Errorf("pane = %q, want the agent at rest before the working one", body)
	}
}

// A press acts on the agent row it is drawn on: a cache that goes cold after
// the pane was drawn does not reorder the rows under the cursor.
func TestEnterGoesToTheAgentDrawnUnderThePaneCursor(t *testing.T) {
	now := time.Now()
	m, rt, _ := shownWorld(t, 140, 30,
		shownAgent{status: revier.StatusIdle, at: now.Add(-59 * time.Minute), cache: now.Add(30 * time.Second), screen: "soon cold"},
		shownAgent{status: revier.StatusIdle, at: now.Add(-20 * time.Minute), cache: now.Add(40 * time.Minute), screen: "warm"},
		shownAgent{status: revier.StatusIdle, at: now.Add(-3 * time.Hour), cache: now.Add(-2 * time.Hour), screen: "cold"})
	m, hand := clocked(m)
	m, _ = press(m, "tab")
	m, _ = press(m, "down")
	if row := paneCursor(m); !strings.Contains(row, "agent-1") {
		t.Fatalf("pane cursor = %q, want the second row", row)
	}
	*hand = hand.Add(time.Minute)
	m, cmd := press(m, "enter")
	if cmd == nil {
		t.Fatalf("enter on an agent ran nothing:\n%s", drawn(m))
	}
	cmd()
	if len(rt.PanelFocuses) != 1 || rt.PanelFocuses[0] != "2" {
		t.Errorf("panel focuses = %v, want panel 2, the agent the cursor was drawn on", rt.PanelFocuses)
	}
}

// An agents query that matches nothing says so, as the other lists do, and
// the footer offers no key that acts on an agent row: there is none.
func TestAnAgentsQueryThatMatchesNothingSaysSo(t *testing.T) {
	m, _, _ := shownWorld(t, 400, 30,
		shownAgent{status: revier.StatusIdle, screen: "resting"})
	m, _ = press(m, "tab")
	if got := footer(m); !strings.Contains(got, "enter go") || !strings.Contains(got, "del close") {
		t.Fatalf("footer = %q on an agent row, want enter and del", got)
	}
	m = typeInto(m, "qqq")
	if body := pane(m); !strings.Contains(body, `No agent matches "qqq".`) {
		t.Errorf("pane = %q, want the query said to match no agent", body)
	}
	got := footer(m)
	for _, k := range []string{"enter", "del close"} {
		if strings.Contains(got, k) {
			t.Errorf("footer = %q with no agent row, want no %q", got, k)
		}
	}
	if !strings.Contains(got, "tab") {
		t.Errorf("footer = %q in the agents, want tab back to the list", got)
	}
}

// Among agents in one state, the one that spoke last is mirrored.
func TestAmongEqualsTheAgentThatSpokeLastIsMirrored(t *testing.T) {
	now := time.Now()
	m, _, _ := shownWorld(t, 140, 30,
		shownAgent{status: revier.StatusIdle, screen: "the older screen", at: now.Add(-2 * time.Hour)},
		shownAgent{status: revier.StatusIdle, screen: "the newer screen", at: now.Add(-5 * time.Minute)})
	if body := pane(m); !strings.Contains(body, "the newer screen") || strings.Contains(body, "the older screen") {
		t.Errorf("pane = %q, want the agent that spoke last", body)
	}
}

// Among working agents, which the order keeps by panel, the one that spoke
// last is mirrored.
func TestAmongWorkingAgentsTheOneThatSpokeLastIsMirrored(t *testing.T) {
	now := time.Now()
	m, _, _ := shownWorld(t, 140, 30,
		shownAgent{status: revier.StatusWorking, screen: "older worker", at: now.Add(-time.Hour)},
		shownAgent{status: revier.StatusWorking, screen: "newer worker", at: now.Add(-time.Minute)})
	if body := pane(m); !strings.Contains(body, "newer worker") || strings.Contains(body, "older worker") {
		t.Errorf("pane = %q, want the working agent that spoke last", body)
	}
}

// The pane keeps the agent it chose while no other is more worth a look: an
// equal that speaks does not take the mirror.
func TestAnAgentThatSpeaksDoesNotTakeTheMirrorFromItsEqual(t *testing.T) {
	now := time.Now()
	m, _, fakes := shownWorld(t, 140, 30,
		shownAgent{status: revier.StatusIdle, screen: "the older screen", at: now.Add(-2 * time.Hour)},
		shownAgent{status: revier.StatusIdle, screen: "the newer screen", at: now.Add(-5 * time.Minute)})
	fakes[0].Said["1"] = revier.AgentDetail{At: now}
	m = survey(m).Said().Mirrored()
	if body := pane(m); !strings.Contains(body, "the newer screen") || strings.Contains(body, "the older screen") {
		t.Errorf("pane = %q, want the agent the pane chose kept", body)
	}
}

// An agent that comes to be more worth a look than the one the pane chose
// takes the mirror: one that comes to wait for the user, from one at work.
func TestAnAgentThatComesToNeedYouTakesTheMirror(t *testing.T) {
	m, _, fakes := shownWorld(t, 140, 30,
		shownAgent{status: revier.StatusWorking, screen: "first agent's screen"},
		shownAgent{status: revier.StatusUnknown, screen: "second agent's screen"})
	fakes[1].State.Status = revier.StatusBlocked
	m = survey(m).Said().Mirrored()
	if body := pane(m); !strings.Contains(body, "second agent's screen") || strings.Contains(body, "first agent's screen") {
		t.Errorf("pane = %q, want the agent that needs the user", body)
	}
}

// Among equals the pane does not choose before it knows when each spoke, so
// no panel is read for an agent the pane then leaves.
func TestNoPanelIsReadBeforeThePaneChoosesAmongEquals(t *testing.T) {
	now := time.Now()
	m, rt, _ := unsaidWorld(t, 140, 30,
		shownAgent{status: revier.StatusIdle, screen: "the older screen", at: now.Add(-2 * time.Hour)},
		shownAgent{status: revier.StatusIdle, screen: "the newer screen", at: now.Add(-5 * time.Minute)})
	m = m.Mirrored()
	if len(rt.ScreenReads) != 0 || m.MirrorAsked() != 0 {
		t.Fatalf("reads = %v, asked = %d before the pane chose, want none", rt.ScreenReads, m.MirrorAsked())
	}
	if body := pane(m); !strings.Contains(body, "reading…") {
		t.Errorf("pane = %q, want the mirror pending", body)
	}
	m = m.Said().Mirrored()
	for _, read := range rt.ScreenReads {
		if read != "2" {
			t.Errorf("reads = %v, want the panel of the agent that spoke last alone", rt.ScreenReads)
		}
	}
	if body := pane(m); !strings.Contains(body, "the newer screen") {
		t.Errorf("pane = %q, want the agent that spoke last", body)
	}
}

// Among equals, an answer that left the agents unread does not settle the
// pane: the answer that knows when each spoke then picks the one that spoke
// last, not the first row.
func TestAnUnreadAnswerDoesNotLockThePaneOnAnEqual(t *testing.T) {
	now := time.Now()
	m, rt, fakes := unsaidWorld(t, 140, 30,
		shownAgent{status: revier.StatusIdle, screen: "the older screen", at: now.Add(-2 * time.Hour)},
		shownAgent{status: revier.StatusIdle, screen: "the newer screen", at: now.Add(-5 * time.Minute)})
	for _, f := range fakes {
		f.DetailErr = revier.ErrDetailPending
	}
	m = m.Said().Mirrored()
	if len(rt.ScreenReads) != 0 {
		t.Fatalf("reads = %v after an unread answer, want none", rt.ScreenReads)
	}
	for _, f := range fakes {
		f.DetailErr = nil
	}
	m = m.Said().Mirrored()
	if body := pane(m); !strings.Contains(body, "the newer screen") || strings.Contains(body, "the older screen") {
		t.Errorf("pane = %q, want the agent that spoke last", body)
	}
}

// On a machine where no answer is ever complete the pane still chooses, after
// a bounded number of answers: the mirror does not stay hidden.
func TestThePaneChoosesAfterABoundedNumberOfUnreadAnswers(t *testing.T) {
	m, _, fakes := unsaidWorld(t, 140, 30,
		shownAgent{status: revier.StatusIdle, screen: "first screen"},
		shownAgent{status: revier.StatusIdle, screen: "second screen"})
	for _, f := range fakes {
		f.DetailErr = revier.ErrDetailPending
	}
	m = m.Said().Said().Mirrored()
	if body := pane(m); strings.Contains(body, "first screen") || strings.Contains(body, "second screen") {
		t.Fatalf("pane = %q after two unread answers, want it still waiting", body)
	}
	m = m.Said().Mirrored()
	if body := pane(m); !strings.Contains(body, "first screen") {
		t.Errorf("pane = %q after the third unread answer, want a mirror", body)
	}
}

// An agent in state unknown says where the reason is, and names the key that
// opens the logs; a known state does not.
func TestAnUnknownAgentsPaneNamesTheLogsKey(t *testing.T) {
	const hint = "if a probe failed, alt+l shows why in the log"
	m, _, _ := listedWorld(t, 160, 30, listed{project: "alpha", status: revier.StatusUnknown, on: "lost"})
	if body := pane(m); !strings.Contains(body, hint) {
		t.Errorf("pane = %q, want the line that names the logs key", body)
	}
	m, _, _ = listedWorld(t, 160, 30, listed{project: "alpha", status: revier.StatusIdle, on: "fine"})
	if body := pane(m); strings.Contains(body, "alt+l shows why") {
		t.Errorf("pane = %q for a known state, want no such line", body)
	}
}

// One agent more worth a look than the rest is mirrored at once: when each
// spoke decides nothing.
func TestTheOneAgentMostWorthALookIsMirroredAtOnce(t *testing.T) {
	m, _, _ := unsaidWorld(t, 140, 30,
		shownAgent{status: revier.StatusWorking, screen: "still at it"},
		shownAgent{status: revier.StatusBlocked, screen: "merge now or wait?"})
	if body := pane(m.Mirrored()); !strings.Contains(body, "merge now or wait?") {
		t.Errorf("pane = %q, want the agent that needs the user before any answer", body)
	}
}

// Tab into the agents is not a choice: the cursor lands on the agent the
// pane already mirrors. Moving it is, and a survey that brings another agent
// forward leaves the chosen one mirrored.
func TestMovingTheAgentCursorChoosesThatAgent(t *testing.T) {
	m, _, fakes := shownWorld(t, 140, 30,
		shownAgent{status: revier.StatusWorking, screen: "first agent's screen"},
		shownAgent{status: revier.StatusIdle, screen: "second agent's screen"})
	m, _ = press(m, "tab")
	if row := paneCursor(m); !strings.Contains(row, "agent-1") {
		t.Fatalf("pane cursor = %q after tab, want the agent the pane mirrored", row)
	}
	m, _ = press(m, "up")
	m = m.Mirrored()
	if body := pane(m); !strings.Contains(body, "first agent's screen") || strings.Contains(body, "second agent's screen") {
		t.Fatalf("pane = %q after up, want the agent moved to", body)
	}
	fakes[1].State.Status = revier.StatusBlocked
	m = survey(m).Said().Mirrored()
	if body := pane(m); !strings.Contains(body, "first agent's screen") {
		t.Errorf("pane = %q after a survey, want the chosen agent still mirrored", body)
	}
}

// An agent that comes under the pane's cursor is drawn with its own screen
// pending, and not over the screen of the agent the cursor left.
func TestTheScreenOfTheAgentThePaneCursorLeftIsNotShownUnderTheNext(t *testing.T) {
	m, _, _ := shownWorld(t, 140, 30,
		shownAgent{status: revier.StatusWorking, screen: "first agent's screen"},
		shownAgent{status: revier.StatusIdle, screen: "second agent's screen"})
	m, _ = press(m, "tab")
	m, _ = press(m, "up")
	if body := pane(m); strings.Contains(body, "second agent's screen") || !strings.Contains(body, "reading…") {
		t.Errorf("pane shows the screen of the agent the cursor left:\n%s", body)
	}
}

// The mirror is of the project under the list's cursor: another project
// under it is read anew, and its screen replaces the first one's.
func TestAnotherProjectUnderTheCursorIsMirroredAnew(t *testing.T) {
	m, _, _ := listedSurface(t, 160, 30,
		listed{project: "alpha", status: revier.StatusIdle, on: "one", screen: "alpha's screen"},
		listed{project: "beta", status: revier.StatusIdle, on: "two", screen: "beta's screen"})
	m = m.Mirrored()
	if body := pane(m); !strings.Contains(body, "alpha's screen") || strings.Contains(body, "beta's screen") {
		t.Fatalf("pane does not mirror the agent of the project under the cursor:\n%s", body)
	}
	m, _ = press(m, "down")
	if body := pane(m); strings.Contains(body, "alpha's screen") {
		t.Errorf("pane shows another project's screen:\n%s", body)
	}
	m = m.Mirrored()
	if body := pane(m); !strings.Contains(body, "beta's screen") {
		t.Errorf("pane does not mirror the project the cursor moved to:\n%s", body)
	}
}

// A screen longer than the rows the pane leaves under the facts shows its
// end, and the pane follows the panel as it writes on.
func TestTheProjectPaneShowsTheEndOfTheScreenAndFollowsIt(t *testing.T) {
	m, rt, _ := shownWorld(t, 140, 30, shownAgent{status: revier.StatusIdle, screen: strings.Join(numbered("line", 40), "\n")})
	if body := pane(m); !strings.Contains(body, "line 39") || strings.Contains(body, "line 00") {
		t.Fatalf("pane does not show the end of the screen:\n%s", body)
	}
	if body := pane(m); !strings.Contains(body, "agent-0 task") || !strings.Contains(body, "Targets") {
		t.Errorf("the mirror took the rows of the facts above it:\n%s", body)
	}
	rt.Screens["1"] = "the screen moved on"
	m = m.Mirrored()
	if body := pane(m); !strings.Contains(body, "the screen moved on") || strings.Contains(body, "line 39") {
		t.Errorf("pane does not follow the panel:\n%s", body)
	}
}

// The wheel over the project pane scrolls the mirror over the agent's screen, as
// it does beside the agent list, and the facts above it stay.
func TestTheWheelOverTheProjectPaneScrollsTheMirror(t *testing.T) {
	m, _, _ := shownWorld(t, 140, 30, shownAgent{status: revier.StatusIdle, screen: strings.Join(numbered("row", 80), "\n")})
	m = wheel(m, paneBorder(t, m)+4, tea.MouseWheelUp)
	body := pane(m)
	if strings.Contains(body, "row 76") || !strings.HasSuffix(body, "row 75\n↓ more") {
		t.Errorf("pane is not scrolled up by a notch, with more marked in its last line:\n%s", body)
	}
	if !strings.HasPrefix(body, "Project  duo") {
		t.Errorf("the wheel moved the facts above the mirror:\n%s", body)
	}
}

// A wide pane puts the mirror beside the facts, level with the name, where
// it has the pane's whole height; a narrower one puts it under them.
func TestAWidePaneLaysTheMirrorBesideTheFacts(t *testing.T) {
	agent := shownAgent{status: revier.StatusIdle, screen: strings.Join(numbered("line", 60), "\n")}

	wide, _, _ := shownWorld(t, 300, 40, agent)
	top := strings.Split(pane(wide), "\n")[0]
	if !strings.HasPrefix(top, "Project  duo") || !strings.Contains(top, "Screen") {
		t.Errorf("pane top = %q, want the name and the mirror's heading on one line", top)
	}
	stacked, _, _ := shownWorld(t, 250, 40, agent)
	if top := strings.Split(pane(stacked), "\n")[0]; strings.Contains(top, "Screen") {
		t.Fatalf("pane top = %q at 250 columns, want the mirror under the facts", top)
	}
	if w, s := strings.Count(pane(wide), "line "), strings.Count(pane(stacked), "line "); w <= s {
		t.Errorf("the mirror beside the facts shows %d lines and the one under them %d, want more beside", w, s)
	}
}

// Beside the facts the mirror has its own columns: the wheel over it scrolls
// it, and the wheel over the facts scrolls the pane, which is the one way to
// facts taller than the pane.
func TestTheWheelOverTheFactsBesideTheMirrorScrollsThePane(t *testing.T) {
	agents := make([]shownAgent, 8)
	for i := range agents {
		agents[i] = shownAgent{status: revier.StatusWorking, screen: "at work"}
	}
	agents[0] = shownAgent{status: revier.StatusIdle, screen: strings.Join(numbered("row", 60), "\n")}
	m, _, _ := shownWorld(t, 300, 14, agents...)
	border := paneBorder(t, m)

	// The pane's last line says more is below the facts: the mirror ends over
	// it, and hides nothing under it.
	if body := pane(m); !strings.HasSuffix(body, "row 59\n↓ more") {
		t.Errorf("the pane's mark hides the end of the mirror:\n%s", body)
	}
	up := wheel(m, border+120, tea.MouseWheelUp)
	if body := pane(up); !strings.HasSuffix(body, "↓ more\n↓ more") || !strings.Contains(body, "row 55") || strings.Contains(body, "row 56") {
		t.Errorf("the mirror scrolled up beside facts with more below has no mark of its own:\n%s", body)
	}

	next, _ := m.Update(tea.MouseWheelMsg{X: border + 4, Y: 8, Button: tea.MouseWheelDown})
	m = next.(tui.Model)
	if body := pane(m); strings.HasPrefix(body, "Project  duo") {
		t.Errorf("the wheel over the facts did not scroll the pane:\n%s", body)
	}

	m = wheel(m, border+120, tea.MouseWheelUp)
	if body := pane(m); strings.Contains(body, "row 56") || !strings.Contains(body, "row 55") {
		t.Errorf("the wheel over the mirror did not scroll it by a notch:\n%s", body)
	}
}

// mirrorRows is the rows of a numbered screen the pane shows, and whether it
// has the mirror's heading.
func mirrorRows(m tui.Model) (rows int, heading bool) {
	body := pane(m)
	return strings.Count(body, "row "), strings.Contains(body, "Screen ─")
}

// The last rows of an agent's terminal are its input box: a pane with fewer
// than 8 rows left under the facts leaves the mirror out, heading and reads
// too, and the wheel over it moves no mirror. One row more brings it back.
func TestAPaneWithFewerThanEightRowsLeftLeavesTheMirrorOut(t *testing.T) {
	agent := shownAgent{status: revier.StatusIdle, screen: strings.Join(numbered("row", 80), "\n")}
	m, _, _ := shownWorld(t, 140, 8, agent)
	least := 0
	for height := 8; height <= 40 && least == 0; height++ {
		m = resize(m, 140, height).Mirrored()
		rows, heading := mirrorRows(m)
		if heading {
			least = height
		}
		if heading && rows != 8 || !heading && rows != 0 {
			t.Fatalf("pane at %d rows shows %d rows of the agent's screen, heading %v; want none, or 8 under a heading:\n%s", height, rows, heading, pane(m))
		}
	}
	if least == 0 {
		t.Fatal("no height showed the mirror")
	}

	m = resize(m, 140, least-1)
	if rows, heading := mirrorRows(m); rows != 0 || heading {
		t.Fatalf("a pane that lost its eighth row keeps the mirror:\n%s", pane(m))
	}
	asked := m.MirrorAsked()
	m = wheel(m, paneBorder(t, m)+4, tea.MouseWheelUp).MirrorTicked()
	if got := m.MirrorAsked(); got != asked {
		t.Errorf("reads asked for = %d with the mirror left out, want %d", got, asked)
	}
	m = resize(m, 140, least)
	if rows, _ := mirrorRows(m); rows != 8 || !strings.Contains(pane(m), "row 79") {
		t.Errorf("the pane with its eighth row back shows %d rows, want the last 8, none scrolled:\n%s", rows, pane(m))
	}
}

// The wheel scrolls a pane that has the mirror left out for facts it does not
// hold whole.
func TestTheWheelScrollsAPaneWithTheMirrorLeftOut(t *testing.T) {
	m, _, _ := shownWorld(t, 140, 14, shownAgent{status: revier.StatusIdle, screen: strings.Join(numbered("row", 80), "\n")})
	if _, heading := mirrorRows(m); heading || !strings.HasPrefix(pane(m), "Project  duo") {
		t.Fatalf("pane = %q, want its top and no mirror", pane(m))
	}
	m = wheel(m, paneBorder(t, m)+4, tea.MouseWheelDown)
	if body := pane(m); strings.HasPrefix(body, "Project  duo") {
		t.Errorf("the wheel did not scroll the pane:\n%s", body)
	}
}

// A read that fails once does not blank the screen the pane was showing.
func TestAReadThatFailsKeepsTheScreenShown(t *testing.T) {
	m, rt, _ := shownWorld(t, 140, 30, shownAgent{status: revier.StatusIdle, screen: "all tests pass"})
	rt.ScreenErr = errors.New("kitty timed out")
	m = m.Mirrored()
	if body := pane(m); !strings.Contains(body, "all tests pass") {
		t.Errorf("pane = %q after a read that failed, want the screen it showed", body)
	}
}

// Nothing is read for a pane that is not on screen: on a terminal too narrow
// for it beside the list, with the cursor on the list.
func TestNothingIsReadWithoutAPaneToShowIt(t *testing.T) {
	m, rt, fakes := shownWorld(t, 80, 30, shownAgent{status: revier.StatusIdle, screen: "unseen"})
	if n := fakes[0].DetailCalls(); n != 0 {
		t.Errorf("the probe was asked %d times with no pane on screen, want none", n)
	}
	if n := len(rt.ScreenReads); n != 0 || m.MirrorAsked() != 0 {
		t.Errorf("the panel was read %d times and asked for %d times with no pane on screen, want neither", n, m.MirrorAsked())
	}
}

// crowd is n agents at rest: more rows than a short pane holds, so it has
// none left for the mirror.
func crowd(n int) []shownAgent {
	agents := make([]shownAgent, n)
	for i := range agents {
		agents[i] = shownAgent{status: revier.StatusIdle, screen: "the only line"}
	}
	return agents
}

// Nothing is read for a pane with no row left for the mirror either, however
// often the timer fires. The read is sent once the pane has a row for it.
func TestNothingIsReadForAPaneWithNoRowForTheMirror(t *testing.T) {
	m, rt, _ := shownWorld(t, 140, 22, crowd(16)...)
	if body := pane(m); strings.Contains(body, "Screen") {
		t.Fatalf("the pane has a row for the mirror:\n%s", body)
	}
	m = m.MirrorTicked().MirrorTicked()
	if n := len(rt.ScreenReads); n != 0 || m.MirrorAsked() != 0 {
		t.Errorf("the panel was read %d times and asked for %d times with no row for the mirror, want neither", n, m.MirrorAsked())
	}
	m = resize(m, 140, 60)
	if got := m.MirrorAsked(); got != 1 {
		t.Errorf("reads asked for = %d once the pane has a row for the mirror, want 1", got)
	}
}

// A pane scrolled while it had no row for the mirror stands at its top once
// it fits: the wheel over a mirror scrolls the mirror, so nothing else would
// bring the facts back.
func TestAPaneThatFitsAgainStandsAtItsTop(t *testing.T) {
	m, _, _ := shownWorld(t, 140, 22, crowd(16)...)
	m = wheel(m, paneBorder(t, m)+4, tea.MouseWheelDown)
	if body := pane(m); strings.HasPrefix(body, "Project  duo") {
		t.Fatalf("the wheel did not scroll a pane with no row for the mirror:\n%s", body)
	}
	m = resize(m, 140, 60)
	if body := pane(m); !strings.HasPrefix(body, "Project  duo") || !strings.Contains(body, "Screen") {
		t.Errorf("the pane that fits again stands scrolled:\n%s", body)
	}
}

// In a wide pane the mirror stands beside the rows on the same lines; a
// click on its text is a click on the mirror, not on the row it is level
// with.
func TestAClickOnTheMirrorBesideARowRunsNothing(t *testing.T) {
	m, rt, _ := shownWorld(t, 300, 40, shownAgent{status: revier.StatusIdle, screen: strings.Join(numbered("line", 30), "\n")})
	_, y := paneCell(t, m, "agent-0 task")
	raw := strings.Split(drawn(m), "\n")[y]
	parts := strings.Split(raw, "│")
	at := strings.Index(parts[1], "line ")
	if at < 0 {
		t.Fatalf("no mirror text on the agent row's line %q", raw)
	}
	x := paneBorder(t, m) + 1 + lipgloss.Width(parts[1][:at])
	m, cmd := clickCell(m, x, y)
	runAll(cmd)
	m, cmd = clickCell(m, x, y)
	runAll(cmd)
	if row := paneCursor(m); row != "" {
		t.Errorf("pane cursor = %q after a double click on the mirror, want it still on the list", row)
	}
	if len(rt.PanelFocuses) != 0 || len(rt.Focuses) != 0 {
		t.Errorf("panel focuses = %v, focuses = %v after a double click on the mirror, want none", rt.PanelFocuses, rt.Focuses)
	}
}

// A click on one project's pane row and a click on the same cell of another
// project's are two single clicks, not a double click on the second.
func TestClicksOnTwoProjectsRowsAreNotADoubleClick(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	var raw []revier.Project
	for _, name := range []string{"alpha", "beta"} {
		rt.Add("session:"+name, "kitty", revier.Panel{ID: "1", Kind: revier.PanelTool, Title: "claude idle " + name + " work"})
		raw = append(raw, revier.Project{Name: revier.ProjectName(name), Path: "/p/" + name, Targets: []revier.Target{
			{Name: "home", Home: true, Runtime: &revier.Realization{
				Name: "session:" + name, Launch: []string{"x"}, Match: revier.Match{Title: "^session:" + name + "$"}}},
		}})
	}
	c := &core.Core{Runtime: rt, View: rt, Probes: []revier.AgentProbe{hosttest.TitleProbe{Harness: "claude"}}}
	m := resize(refreshed(t, c, hosttest.Prepare(raw), emptyState(t)), 140, 30)

	x, y := paneCell(t, m, "alpha work")
	m, _ = clickCell(m, x, y)
	m, _ = press(m, "esc")
	m, _ = press(m, "down")
	if bx, by := paneCell(t, m, "beta work"); bx != x || by != y {
		t.Fatalf("beta's agent is at %d,%d, alpha's was at %d,%d: the test needs one cell", bx, by, x, y)
	}
	_, cmd := clickCell(m, x, y)
	runAll(cmd)
	if len(rt.PanelFocuses) != 0 {
		t.Errorf("panel focuses = %v, want none: one click on beta's agent", rt.PanelFocuses)
	}
}

// The facts, the rows and the rules of a stacked pane run to its edge,
// however wide it is.
func TestTheFactsRunToThePanesEdge(t *testing.T) {
	m, _, _ := shownWorld(t, 250, 40, shownAgent{status: revier.StatusIdle, screen: "short"})
	rule := strings.Split(pane(m), "\n")[1]
	if n := utf8.RuneCountInString(rule); n <= 100 {
		t.Errorf("the rule under the name is %d columns, want it at the pane's edge", n)
	}
}

// The choice forced by partial answers is not kept: the first complete answer
// chooses again, by when each agent spoke.
func TestTheFirstCompleteAnswerReplacesAForcedChoice(t *testing.T) {
	now := time.Now()
	m, _, fakes := unsaidWorld(t, 140, 30,
		shownAgent{status: revier.StatusIdle, screen: "the older screen", at: now.Add(-2 * time.Hour)},
		shownAgent{status: revier.StatusIdle, screen: "the newer screen", at: now.Add(-5 * time.Minute)})
	for _, f := range fakes {
		f.DetailErr = revier.ErrDetailPending
	}
	m = m.Said().Said().Said().Mirrored()
	if body := pane(m); !strings.Contains(body, "the older screen") {
		t.Fatalf("pane = %q after the bound, want the first row", body)
	}
	for _, f := range fakes {
		f.DetailErr = nil
	}
	m = m.Said().Mirrored()
	if body := pane(m); !strings.Contains(body, "the newer screen") || strings.Contains(body, "the older screen") {
		t.Errorf("pane = %q, want the agent that spoke last", body)
	}
}
