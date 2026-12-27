package tui_test

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/tui"
	"github.com/hk9890/revier/pkg/revier"
)

// A program that is no agent shows on its row in the pane: its name, its
// record's own word and its message. It is no agent, so the agent list does
// not hold it.
func TestAProgramThatIsNoAgentShowsItsStateInThePaneAndNotInTheAgentList(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	rt.Add("session:demo", "kitty",
		revier.Panel{ID: "1", Kind: revier.PanelTool, Title: "claude"},
		revier.Panel{ID: "2", Kind: revier.PanelTool, Title: "terraform", Command: []string{"terraform", "apply"},
			ProgramStatus: []revier.ProgramStatus{{State: "blocked", App: "terraform", Msg: "apply?"}}})
	c := &core.Core{Runtime: rt, View: rt, Probes: []revier.AgentProbe{&hosttest.FakeProbe{
		Harness: "claude", Marker: "claude", State: revier.AgentState{Harness: "claude", Status: revier.StatusIdle, Activity: "at rest"},
	}}}
	projects := hosttest.Prepare([]revier.Project{{Name: "demo", Path: "/p/demo", Targets: []revier.Target{{
		Name: "home", Home: true, Runtime: &revier.Realization{
			Name: "session:demo", Launch: []string{"x"}, Match: revier.Match{Title: "^session:demo$"}}}}}})
	m := resize(refreshed(t, c, projects, emptyState(t)), 140, 40)

	var row string
	for _, line := range strings.Split(pane(m), "\n") {
		if strings.Contains(line, "terraform") {
			row = line
		}
	}
	if !strings.Contains(row, "blocked") || !strings.Contains(row, "apply?") {
		t.Errorf("terraform's row = %q, want blocked and apply? on it; pane:\n%s", row, pane(m))
	}

	rows := listedRows(switched(m))
	if len(rows) != 1 || !strings.Contains(rows[0], "at rest") {
		t.Errorf("agent list = %q, want the claude agent alone", rows)
	}
	for _, r := range rows {
		if strings.Contains(r, "terraform") || strings.Contains(r, "apply?") {
			t.Errorf("agent list row %q holds terraform, which is no agent", r)
		}
	}
}

// question is a program's message longer than its column in any pane.
const question = "Apply 38 changes to production DNS zone example.com and wait for propagation?"

// terraformWorld is a running project with an agent whose screen is 80
// numbered rows, and terraform, which reports said.
func terraformWorld(t *testing.T, said []revier.ProgramStatus) tui.Model {
	t.Helper()
	rt := hosttest.NewRuntime("rt")
	rt.Screens = map[revier.PanelID]string{"1": strings.Join(numbered("row", 80), "\n")}
	rt.Add("session:demo", "kitty",
		revier.Panel{ID: "1", Kind: revier.PanelTool, Title: "claude"},
		revier.Panel{ID: "2", Kind: revier.PanelTool, Title: "terraform", ProgramStatus: said})
	c := &core.Core{Runtime: rt, View: rt, Probes: []revier.AgentProbe{&hosttest.FakeProbe{
		Harness: "claude", Marker: "claude", State: revier.AgentState{Harness: "claude", Status: revier.StatusIdle, Activity: "at rest"},
	}}}
	projects := hosttest.Prepare([]revier.Project{{Name: "demo", Path: "/p/demo", Targets: []revier.Target{{
		Name: "home", Home: true, Runtime: &revier.Realization{
			Name: "session:demo", Launch: []string{"x"}, Match: revier.Match{Title: "^session:demo$"}}}}}})
	return refreshed(t, c, projects, emptyState(t))
}

// The message of a blocked program is the question the user must answer: a
// long one continues under its own column, in every pane the terminal can give.
func TestALongProgramMessageIsShownWhole(t *testing.T) {
	m := terraformWorld(t, []revier.ProgramStatus{{State: "blocked", App: "terraform", Msg: question}})
	for _, size := range [][2]int{{120, 30}, {140, 40}, {104, 40}, {60, 40}} {
		m = resize(m, size[0], size[1])
		if size[0] == 60 {
			m, _ = press(m, "alt+t")
		}
		all := lines(m)
		first := slices.IndexFunc(all, func(l string) bool { return strings.Contains(l, "terraform") })
		if first < 0 {
			t.Fatalf("no row for terraform at %v:\n%s", size, drawn(m))
		}
		before, _, _ := strings.Cut(all[first], "Apply")
		column := lipgloss.Width(before)
		var said []string
		for i, line := range all[first:] {
			text := ansi.Cut(line, column, lipgloss.Width(line))
			if strings.TrimSpace(text) == "" || i > 0 && strings.Trim(ansi.Cut(line, column-20, column), " ") != "" {
				break
			}
			said = append(said, strings.Fields(text)...)
		}
		if got := strings.Join(said, " "); got != question {
			t.Errorf("the message under its column at %v = %q, want it whole:\n%s", size, got, drawn(m))
		}
	}
}

// A message that grows takes the mirror's rows: with fewer than 8 left the
// mirror gives way to it, and comes back once the program says less.
func TestALongProgramMessageTakesTheMirrorsRows(t *testing.T) {
	said := []revier.ProgramStatus{{State: "blocked", App: "terraform", Msg: "apply?"}}
	height := 40
	m := resize(terraformWorld(t, said), 140, height).Mirrored()
	for rows, _ := mirrorRows(m); rows > 8; rows, _ = mirrorRows(m) {
		height--
		m = resize(m, 140, height)
	}
	if rows, _ := mirrorRows(m); rows != 8 {
		t.Fatalf("the mirror has %d rows, want 8:\n%s", rows, pane(m))
	}
	said[0].Msg = question
	m = survey(m)
	if _, heading := mirrorRows(m); heading || !strings.Contains(pane(m), "propagation?") {
		t.Errorf("want the whole message and no mirror:\n%s", pane(m))
	}
	said[0].Msg = "apply?"
	m = survey(m).Mirrored()
	if rows, _ := mirrorRows(m); rows != 8 {
		t.Errorf("the mirror has %d rows once the message is short again, want 8:\n%s", rows, pane(m))
	}
}

// On a terminal too narrow to split, the pane shows only while its cursor is on
// a row. The wheel scrolls it past that row to its last line, a survey leaves it
// there, and the next key brings the row back.
func TestTheWheelScrollsThePanePastItsCursor(t *testing.T) {
	long := strings.Repeat(question+" ", 4) + "the last word"
	m := resize(terraformWorld(t, []revier.ProgramStatus{{State: "blocked", App: "terraform", Msg: long}}), 60, 24)
	m, _ = press(m, "alt+t")
	home := func(m tui.Model) bool { return strings.Contains(screen(m), "home  ") }
	if !home(m) {
		t.Fatalf("the pane does not show its cursor's row:\n%s", drawn(m))
	}
	for range 20 {
		m = wheel(m, 10, tea.MouseWheelDown)
	}
	for _, when := range []string{"after the wheel", "after a survey"} {
		if !strings.Contains(screen(m), "last word") || home(m) {
			t.Errorf("the pane does not stand at its last line %s:\n%s", when, drawn(m))
		}
		m = survey(m)
	}
	if m, _ = press(m, "down"); !home(m) {
		t.Errorf("a key does not bring the cursor's row back:\n%s", drawn(m))
	}
}

// Enter and del act on the row of the pane's cursor, which the wheel can take off
// the screen: the first press only shows the row again, the second acts.
func TestAKeyRunsNoPaneRowThatIsOutOfView(t *testing.T) {
	for _, pressed := range []string{"enter", "del"} {
		m := resize(terraformWorld(t, []revier.ProgramStatus{{State: "blocked", App: "terraform", Msg: strings.Repeat(question+" ", 4)}}), 60, 24)
		m, _ = press(m, "alt+t")
		for range 20 {
			m = wheel(m, 10, tea.MouseWheelDown)
		}
		before := m
		m, cmd := press(m, pressed)
		if cmd != nil || !strings.Contains(screen(m), "home  ") || !strings.Contains(screen(m), "enter go") {
			t.Errorf("%s on a row out of view did more than show it:\n%s", pressed, drawn(m))
		}
		m, cmd = press(m, pressed)
		if cmd == nil && screen(m) == screen(before) {
			t.Errorf("a second %s did nothing:\n%s", pressed, drawn(m))
		}
	}
}

// A turn of the wheel that has nothing to scroll leaves the pane with its cursor:
// a terminal that gets shorter then still shows the row.
func TestAWheelThatScrollsNothingLeavesThePaneWithItsCursor(t *testing.T) {
	m := resize(terraformWorld(t, []revier.ProgramStatus{{State: "blocked", App: "terraform", Msg: question}}), 60, 40)
	m, _ = press(m, "alt+t")
	m = resize(wheel(m, 10, tea.MouseWheelUp), 60, 9)
	if !strings.Contains(screen(m), "home  ") {
		t.Errorf("the pane does not show its cursor's row:\n%s", drawn(m))
	}
}

// A click on a row of a pane the wheel scrolled puts the cursor there, and the
// row stays under the second click.
func TestAClickInAScrolledPaneLeavesItWhereItIs(t *testing.T) {
	m := resize(terraformWorld(t, []revier.ProgramStatus{{State: "blocked", App: "terraform", Msg: strings.Repeat(question+" ", 4)}}), 60, 24)
	m, _ = press(m, "alt+t")
	m = wheel(m, 10, tea.MouseWheelDown)
	m = wheel(m, 10, tea.MouseWheelDown)
	x, y := cellOf(t, m, "at rest")
	m = clickAt(m, x, y)
	if _, after := cellOf(t, m, "at rest"); after != y {
		t.Errorf("the row clicked moved from line %d to %d:\n%s", y, after, drawn(m))
	}
}

// A program's app is its own text, as its message is: a control character or
// an escape sequence in it is taken off, so the row stays one line.
func TestAProgramsAppIsDrawnAsText(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	rt.Add("session:demo", "kitty",
		revier.Panel{ID: "2", Kind: revier.PanelTool, Title: "tf", Command: []string{"tf"},
			ProgramStatus: []revier.ProgramStatus{{State: "blocked", App: "terra\nform\x1b[2J", Msg: "apply?"}}})
	c := &core.Core{Runtime: rt, View: rt}
	projects := hosttest.Prepare([]revier.Project{{Name: "demo", Path: "/p/demo", Targets: []revier.Target{{
		Name: "home", Home: true, Runtime: &revier.Realization{
			Name: "session:demo", Launch: []string{"x"}, Match: revier.Match{Title: "^session:demo$"}}}}}})
	m := resize(refreshed(t, c, projects, emptyState(t)), 140, 40)

	for _, line := range strings.Split(pane(m), "\n") {
		if strings.Contains(line, "terraform") && strings.Contains(line, "apply?") {
			return
		}
	}
	t.Errorf("want terraform and apply? on one row; pane:\n%s", pane(m))
}

// A program at work turns the spinner, as an agent in a turn does: its
// glyph on its row moves with each frame.
func TestAWorkingProgramsGlyphTurns(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	rt.Add("session:demo", "kitty",
		revier.Panel{ID: "2", Kind: revier.PanelTool, Title: "dtop", Command: []string{"dtop"},
			ProgramStatus: []revier.ProgramStatus{{State: "working", App: "dtop", Msg: "deploying"}}})
	c := &core.Core{Runtime: rt, View: rt}
	projects := hosttest.Prepare([]revier.Project{{Name: "demo", Path: "/p/demo", Targets: []revier.Target{{
		Name: "home", Home: true, Runtime: &revier.Realization{
			Name: "session:demo", Launch: []string{"x"}, Match: revier.Match{Title: "^session:demo$"}}}}}})
	m := resize(refreshed(t, c, projects, emptyState(t)), 140, 40)
	row := func(m tui.Model) string {
		for _, line := range strings.Split(pane(m), "\n") {
			if strings.Contains(line, "deploying") {
				return line
			}
		}
		t.Fatalf("no row for dtop; pane:\n%s", pane(m))
		return ""
	}

	before := row(m)
	m, cmd := update(m, tui.Spin())
	if cmd == nil {
		t.Fatal("a working program scheduled no spin")
	}
	if after := row(m); after == before {
		t.Errorf("dtop's row = %q after a frame, the same as before", after)
	}
}

// A record that names no app shows under what its panel runs: the command's
// program, else the panel's title.
func TestAProgramWhoseRecordNamesNoAppShowsWhatItsPanelRuns(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	rt.Add("session:demo", "kitty",
		revier.Panel{ID: "2", Kind: revier.PanelTool, Title: "tf", Command: []string{"/usr/bin/terraform", "apply"},
			ProgramStatus: []revier.ProgramStatus{{State: "blocked", Msg: "apply?"}}},
		revier.Panel{ID: "3", Kind: revier.PanelTool, Title: "nightly",
			ProgramStatus: []revier.ProgramStatus{{State: "error", Msg: "build failed"}}})
	c := &core.Core{Runtime: rt, View: rt}
	projects := hosttest.Prepare([]revier.Project{{Name: "demo", Path: "/p/demo", Targets: []revier.Target{{
		Name: "home", Home: true, Runtime: &revier.Realization{
			Name: "session:demo", Launch: []string{"x"}, Match: revier.Match{Title: "^session:demo$"}}}}}})
	m := resize(refreshed(t, c, projects, emptyState(t)), 140, 40)

	for name, msg := range map[string]string{"terraform": "apply?", "nightly": "build failed"} {
		found := false
		for _, line := range strings.Split(pane(m), "\n") {
			found = found || strings.Contains(line, name) && strings.Contains(line, msg)
		}
		if !found {
			t.Errorf("want %s and %s on one row; pane:\n%s", name, msg, pane(m))
		}
	}
}
