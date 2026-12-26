package tui_test

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/theme"
	"github.com/hk9890/revier/internal/tui"
	"github.com/hk9890/revier/pkg/revier"
)

// Running projects sort above stopped ones, under the ones that need the
// human, and each group keeps config order.
func TestRunningProjectsSortAboveStoppedOnes(t *testing.T) {
	rt, _, c, projects := world(t, 4) // project-03 needs the human
	rt.Add("session:project-01", "kitty")
	m := refreshed(t, c, projects, emptyState(t))

	r := rows(m)
	for i, want := range []string{"project-03", "project-01", "project-00", "project-02"} {
		if line := r[2*i]; !strings.Contains(line, want) {
			t.Errorf("row %d = %q, want %s", i, line, want)
		}
	}
}

// The projects whose agents wait for the human sort by their most urgent
// agent: blocked, then failed, then done, and the open project whose agent
// works after them, whatever the order of the configuration.
func TestProjectsSortByTheirMostUrgentAgent(t *testing.T) {
	m, _, _ := listedSurface(t, 120, 30,
		listed{project: "working", status: revier.StatusWorking},
		listed{project: "done", status: revier.StatusDone},
		listed{project: "failed", status: revier.StatusError},
		listed{project: "failed", status: revier.StatusIdle},
		listed{project: "blocked", status: revier.StatusIdle},
		listed{project: "blocked", status: revier.StatusBlocked})
	r := rows(m)
	for i, want := range []string{"blocked", "failed", "done", "working"} {
		if line := r[2*i]; !strings.Contains(line, want) {
			t.Errorf("row %d = %q, want %s", i, line, want)
		}
	}
}

// Clearing the query, by Esc or by deleting its last letter, puts the cursor
// back on the project it was on when the query began.
func TestClearingTheFilterRestoresTheCursor(t *testing.T) {
	_, _, c, projects := world(t, 12)
	m := refreshed(t, c, projects, emptyState(t))
	m, _ = press(m, "down")
	m, _ = press(m, "down")
	before := selectedRow(t, m) // project-01: project-11 leads, then config order

	for _, r := range "project-07" {
		m, _ = press(m, string(r))
	}
	if row := selectedRow(t, m); !strings.Contains(row, "project-07") {
		t.Fatalf("selected %q while typing, want the best match", row)
	}
	m, _ = press(m, "esc")
	if rule := ruleLine(m); !strings.Contains(rule, " 12 ") {
		t.Fatalf("rule = %q, want the filter cleared", rule)
	}
	if after := selectedRow(t, m); after != before {
		t.Errorf("selected %q after esc, want %q, where the cursor was before the query", after, before)
	}

	m, _ = press(m, "0")
	m, _ = press(m, "backspace")
	if after := selectedRow(t, m); after != before {
		t.Errorf("selected %q after deleting the query, want %q", after, before)
	}
}

// Enter ends the search it acted on: the surface opens again with an empty
// query, and the cursor stays on the project the search found rather than
// going back as Esc puts it.
func TestEnterClearsTheQueryAndKeepsTheSelection(t *testing.T) {
	_, _, c, projects := world(t, 12)
	checkedOut(t, projects)
	m := refreshed(t, c, projects, emptyState(t))
	for _, r := range "project-07" {
		m, _ = press(m, string(r))
	}
	m, cmd := press(m, "enter")
	if cmd == nil {
		t.Fatal("enter on a project returned no command")
	}
	assertSearchEnded(t, m, "project-07", " 12 ", "project-07")
}

// Enter in the pane leaves the cursor on the target it ran.
func TestEnterInThePaneKeepsTheCursorOnTheTargetItRan(t *testing.T) {
	_, _, c, projects := world(t, 3)
	m := resize(refreshed(t, c, projects, emptyState(t)), 120, 20)
	m, _ = press(m, "alt+t")
	m, _ = press(m, "down") // editor, the second target
	m, cmd := press(m, "enter")
	if cmd == nil {
		t.Fatal("enter on a target returned no command")
	}
	if row := paneCursor(m); !strings.Contains(row, "editor") {
		t.Errorf("pane cursor = %q after enter, want the editor it ran", row)
	}
}

// Typing with the cursor on the targets filters nothing: they have no query,
// and a letter is not taken by the project filter behind them either.
func TestTypingOnTheTargetsFiltersNothing(t *testing.T) {
	_, _, c, projects := world(t, 3)
	m := resize(refreshed(t, c, projects, emptyState(t)), 120, 20)
	m, _ = press(m, "alt+t")
	m, _ = press(m, "e")
	m, _ = press(m, "d")
	if body := pane(m); !strings.Contains(body, "home") || !strings.Contains(body, "editor") || strings.Contains(body, "filter targets") {
		t.Errorf("typing on the targets changed the pane:\n%s", body)
	}
	if q, _, _ := strings.Cut(query(m), "│"); !strings.Contains(q, "filter projects") {
		t.Errorf("query = %q, want the project filter untouched", q)
	}
	if row := paneCursor(m); !strings.Contains(row, "home") {
		t.Errorf("pane cursor = %q, want it still on the first target", row)
	}
}

// A double click opens a row as Enter does, so it ends the search as Enter
// does.
func TestADoubleClickClearsTheQuery(t *testing.T) {
	_, _, c, projects := world(t, 3)
	checkedOut(t, projects)
	m, now := clocked(resize(refreshed(t, c, projects, emptyState(t)), 120, 20))
	m, _ = press(m, "0")
	m, _ = press(m, "0")
	m = clickAt(m, 5, rowTop(m)) // project-00, the only match
	*now = now.Add(399 * time.Millisecond)
	next, cmd := m.Update(tea.MouseClickMsg{X: 5, Y: rowTop(m), Button: tea.MouseLeft})
	m = next.(tui.Model)
	if cmd == nil {
		t.Fatal("a double click on a row returned no command")
	}
	assertSearchEnded(t, m, "00", " 3 ", "project-00")
}

// A target key opens what it names, so it ends the search as Enter does.
func TestATargetKeyClearsTheQuery(t *testing.T) {
	_, _, c, projects := world(t, 3)
	m := typeInto(refreshed(t, c, projects, emptyState(t)), "00")
	m, cmd := send(m, tea.KeyPressMsg{Code: 'o', Mod: tea.ModCtrl | tea.ModShift}) // editor
	if cmd == nil {
		t.Fatal("ctrl+shift+o ran nothing")
	}
	assertSearchEnded(t, m, "00", " 3 ", "project-00")
}

// A double click on a pane target runs it, so it ends the search, and the
// pane cursor stays on the row clicked.
func TestADoubleClickOnAPaneTargetClearsTheQuery(t *testing.T) {
	_, _, c, projects := world(t, 3)
	m := typeInto(resize(refreshed(t, c, projects, emptyState(t)), 120, 20), "00")
	x, y := paneCell(t, m, "editor")
	m, _ = clickCell(m, x, y)
	m, cmd := clickCell(m, x, y)
	if cmd == nil {
		t.Fatalf("the double click ran nothing:\n%s", drawn(m))
	}
	assertSearchEnded(t, m, "00", " 3 ", "project-00")
	if row := paneCursor(m); !strings.Contains(row, "editor") {
		t.Errorf("pane cursor = %q, want it on the row clicked", row)
	}
}

// rowOf is the index of the row naming the project.
func rowOf(t *testing.T, m tui.Model, name string) int {
	t.Helper()
	for i, r := range rows(m) {
		if strings.Contains(r, name+" ") {
			return i
		}
	}
	t.Fatalf("no row names %s:\n%s", name, strings.Join(rows(m), "\n"))
	return -1
}

// A project whose only live instance is a window of a target that is not its
// home is open: its row carries the running mark, its pane says running, and it
// sorts with the projects that are up.
func TestAProjectHeldOnlyByItsEditorReadsAsOpen(t *testing.T) {
	_, wm, c, projects := world(t, 3)
	wm.Add("Visual Studio Code", "code-project-01")
	m := resize(refreshed(t, c, projects, emptyState(t)), 120, 24)

	held, closed := rowOf(t, m, "project-01"), rowOf(t, m, "project-00")
	if held > closed {
		t.Errorf("the project with an open editor is row %d and the closed one row %d, want it above", held, closed)
	}
	th := theme.Default()
	if mark := rows(m)[held]; !strings.Contains(mark, th.Glyphs.Running) {
		t.Errorf("the row is %q, want the running mark", mark)
	}

	// The pane follows the cursor, so the facts are read on the row itself.
	m, _ = press(m, "down")
	if got := pane(m); !strings.Contains(got, "Status") || !strings.Contains(got, "running") {
		t.Errorf("the pane says:\n%s\nwant a running status", got)
	}
}

// Enter that has nothing to run leaves the search as it is: a project with
// no home target moves the cursor to its targets, and a project whose
// directory is missing with nothing to clone from is refused.
func TestEnterThatRunsNothingKeepsTheQuery(t *testing.T) {
	c := &core.Core{Runtime: hosttest.NewRuntime("rt"), Window: hosttest.New("wm")}
	homeless := hosttest.Prepare([]revier.Project{{Name: "homeless", Path: "/p/homeless", Targets: []revier.Target{
		{Name: "editor", Window: &revier.Realization{Launch: []string{"code"}, Match: revier.Match{Class: "^code$"}}},
	}}})
	m := typeInto(resize(refreshed(t, c, homeless, emptyState(t)), 120, 20), "home")
	m, cmd := press(m, "enter")
	if cmd != nil {
		t.Fatal("enter on a project without home ran something")
	}
	if q := query(m); !strings.Contains(q, "home") {
		t.Errorf("query = %q after enter on a project without home, want it kept", q)
	}

	_, _, c, projects := world(t, 3) // /p/project-NN is not on this machine
	m = typeInto(refreshed(t, c, projects, emptyState(t)), "00")
	m, cmd = press(m, "enter")
	if cmd != nil {
		t.Fatal("enter on a missing checkout with nothing to clone from ran something")
	}
	if f := footer(m); !strings.Contains(f, "does not exist") {
		t.Errorf("footer = %q, want the refusal said", f)
	}
	if q := query(m); !strings.Contains(q, "00") {
		t.Errorf("query = %q after a refused enter, want it kept", q)
	}
}

// A launch that fails after the search ended names the go and its project in
// the footer, where the user is left looking: no window came up to take the
// focus away. The log keeps why.
func TestAFailedLaunchSaysSoInTheFooter(t *testing.T) {
	rt, _, c, projects := world(t, 3)
	checkedOut(t, projects)
	rt.OpenErr = errors.New("kitty is not running")
	m := typeInto(refreshed(t, c, projects, emptyState(t)), "00")
	m, cmd := press(m, "enter")
	if cmd == nil {
		t.Fatal("enter on a project returned no command")
	}
	m = run(m, cmd)
	if f := footer(m); !strings.Contains(f, "open failed: project-00") {
		t.Errorf("footer = %q, want the launch failure said", f)
	}
	assertSearchEnded(t, m, "00", " 3 ", "project-00")
}

// A target that is not the home is named in the footer when its launch fails,
// by its key and by Enter on its row: the project alone reads as if its
// workspace had failed.
func TestAFailedTargetIsNamedInTheFooter(t *testing.T) {
	_, wm, c, projects := world(t, 1)
	checkedOut(t, projects)
	wm.OpenErr = errors.New("code is not installed")
	m := resize(refreshed(t, c, projects, emptyState(t)), 120, 30)
	byKey, byKeyCmd := send(m, tea.KeyPressMsg{Code: 'o', Mod: tea.ModCtrl | tea.ModShift})
	onRow, _ := press(m, "alt+t")
	byRow, byRowCmd := press(downs(onRow, 1), "enter")
	for how, m := range map[string]tui.Model{"its key": run(byKey, byKeyCmd), "Enter on its row": run(byRow, byRowCmd)} {
		if f := footer(m); !strings.Contains(f, "go to editor failed: project-00 (alt+l for details)") {
			t.Errorf("footer after %s = %q, want the target and the project named", how, f)
		}
	}
}

// assertSearchEnded checks that the typed query is gone, every project is listed
// again, and the cursor stayed on the project the search found.
func assertSearchEnded(t *testing.T, m tui.Model, typed, count, selected string) {
	t.Helper()
	if rule := ruleLine(m); !strings.Contains(rule, count) {
		t.Errorf("rule = %q, want the query cleared", rule)
	}
	// The pane may sit on the same line, right of its border.
	if q, _, _ := strings.Cut(query(m), "│"); strings.Contains(q, typed) {
		t.Errorf("query = %q, want the field empty", q)
	}
	if row := selectedRow(t, m); !strings.Contains(row, selected) {
		t.Errorf("selected %q, want %s, the project the search found", row, selected)
	}
}

// A project whose directory is not here shows the missing-folder glyph, and
// its row says nothing else about it: the table's right column is agent state
// only, and whether it can be cloned is the pane's.
func TestAMissingCheckoutShowsTheMissingFolder(t *testing.T) {
	gone := map[string]string{"cloneable": "/nowhere/a", "stuck": "/nowhere/b"}
	projects, _ := onDisk(t, []string{"cloneable", "present", "stuck"}, gone,
		map[string]string{"cloneable": "/srv/git/a.git"})
	m := resize(refreshed(t, &core.Core{Runtime: hosttest.NewRuntime("rt")}, projects, emptyState(t)), 80, 20)
	g := theme.Default().Glyphs

	r := rows(m)
	for i, missing := range []bool{true, false, true} {
		if got := strings.Contains(r[2*i], g.NoFolder); got != missing {
			t.Errorf("row %d = %q: missing-folder glyph = %v, want %v", i, r[2*i], got, missing)
		}
		if path := r[2*i+1]; strings.Contains(path, "not cloned") || strings.Contains(path, "not on this machine") {
			t.Errorf("row %d = %q, want no note", i, path)
		}
	}
}

// On a narrow row the path of a missing checkout is whole: the project column
// gives way last.
func TestAMissingCheckoutKeepsItsPathOnANarrowRow(t *testing.T) {
	long := "/nowhere/" + strings.Repeat("deeply-nested/", 2) + "cloneable"
	projects, _ := onDisk(t, []string{"cloneable"}, map[string]string{"cloneable": long},
		map[string]string{"cloneable": "/srv/git/a.git"})
	// Room for the path, its indent and a gap.
	m := resize(refreshed(t, &core.Core{Runtime: hosttest.NewRuntime("rt")}, projects, emptyState(t)), 58, 20)

	path := rows(m)[1]
	if !strings.Contains(path, long) || strings.Contains(path, "not") {
		t.Errorf("path line = %q, want the path whole and no note", path)
	}
}

// A narrow row keeps the count of its agents, and never the activity: the
// state is what the row is there to show, and the activity is the pane's.
func TestANarrowRowKeepsTheCountAndNoActivity(t *testing.T) {
	c, projects := longWorld(t, "/p/long")
	m := resize(refreshed(t, c, projects, emptyState(t)), 60, 20)

	first := rows(m)[0]
	if !strings.Contains(first, theme.Default().Glyphs.Working+" 1") || strings.Contains(first, "Reading") {
		t.Errorf("row = %q, want the count kept and no activity", first)
	}
	for i, line := range strings.Split(drawn(m), "\n") {
		if w := lipgloss.Width(line); w > 60 {
			t.Errorf("line %d is %d columns wide: %q", i, w, line)
		}
	}
}

// A long path is cut in the middle, between two directories, so both the root
// it lives under and the checkout it is stay on the row, and no directory's
// name is cut.
func TestALongPathKeepsItsStartAndItsEnd(t *testing.T) {
	path := "/p/" + strings.Repeat("deeply-nested/", 10) + "checkout"
	c, projects := longWorld(t, path)
	m := resize(refreshed(t, c, projects, emptyState(t)), 80, 20)

	second := strings.TrimSpace(strings.TrimLeft(rows(m)[1], theme.Default().Glyphs.Cursor))
	if !strings.HasPrefix(second, "/p/…/deeply-nested/") || !strings.HasSuffix(second, "/deeply-nested/checkout") {
		t.Errorf("path line = %q, want its first directory, an ellipsis, and its last directories whole", second)
	}
}

// The path line holds the path alone, so it is cut to the row's edge and not
// to the name column: cut to that, it lost directories as the first agent's
// count came and got them back as the last went.
func TestThePathLineKeepsItsCutAsAgentsComeAndGo(t *testing.T) {
	path := "/p/" + strings.Repeat("deeply-nested/", 6) + "checkout"
	without := rows(countedWorld(t, path, nil))[1]
	with := rows(countedWorld(t, path, []revier.Status{revier.StatusIdle}))[1]
	if strings.TrimSpace(with) != strings.TrimSpace(without) || !strings.Contains(with, "…") {
		t.Errorf("path line = %q with an agent, %q without, want them alike and cut", with, without)
	}
}

// Each column means one thing: the mark says the project is open, and the
// agents are counted by state on the right. The pane's agent row says the
// state by its glyph too.
func TestTheMarkSaysOpenAndTheAgentSaysItNeedsYou(t *testing.T) {
	_, _, c, projects := world(t, 2) // project-01 is open and its agent needs you
	m := resize(refreshed(t, c, projects, emptyState(t)), 140, 20)
	g := theme.Default().Glyphs

	first, _, _ := strings.Cut(rows(m)[0], "│")
	// The folder column, when the set has one, sits between the mark and the
	// name.
	left, _, found := strings.Cut(strings.TrimLeft(first, " "+g.Cursor), "project-01")
	if !found || !strings.HasPrefix(left, g.Running+" ") {
		t.Errorf("row = %q, want the open mark in front of the name", first)
	}
	if !strings.Contains(first, g.NeedsYou+" 1") || strings.Contains(first, "needs you") {
		t.Errorf("row = %q, want the agent counted by its glyph, without words", first)
	}
	if body := pane(m); !strings.Contains(body, g.NeedsYou+" needs a decision") || strings.Contains(body, "needs you") {
		t.Errorf("pane = %q, want the agent's glyph before what it is on, without words", body)
	}
}

// The pane appears only once the list keeps room for its rows beside it: at
// ninety-six columns the list takes the whole width.
func TestThePaneWaitsUntilTheListHasItsRoom(t *testing.T) {
	_, _, c, projects := world(t, 3)
	for _, tc := range []struct {
		width int
		pane  bool
	}{{96, false}, {120, true}} {
		m := resize(refreshed(t, c, projects, emptyState(t)), tc.width, 20)
		split := false
		for _, line := range lines(m) {
			if strings.Contains(line, "│") {
				split = true
			}
		}
		if split != tc.pane {
			t.Errorf("at %d columns pane = %v, want %v:\n%s", tc.width, split, tc.pane, drawn(m))
		}
	}
}

// On a wide terminal the frame takes the width, and the rows are a grid: the
// counts line up in one column.
func TestAWideTerminalFillsTheWidthWithAGrid(t *testing.T) {
	rt, _, c, projects := world(t, 3) // project-02 needs you
	rt.Add("session:project-00", "kitty", revier.Panel{ID: "2", Kind: revier.PanelTool, Title: "claude"})
	m := resize(refreshed(t, c, projects, emptyState(t)), 380, 20)
	g := theme.Default().Glyphs

	widest := 0
	for _, line := range strings.Split(drawn(m), "\n") {
		w := lipgloss.Width(strings.TrimRight(line, " "))
		if w > 380 {
			t.Errorf("line is %d columns wide: %q", w, line)
		}
		if w > widest {
			widest = w
		}
	}
	if widest < 370 {
		t.Errorf("the surface is %d wide, want the whole terminal but the margin:\n%s", widest, drawn(m))
	}
	r := rows(m)
	first, second := r[0], r[2]
	// Cells, not bytes: the bar and the glyphs are several bytes each.
	col := func(row, s string) int {
		i := strings.Index(row, s)
		if i < 0 {
			return -1
		}
		return lipgloss.Width(row[:i])
	}
	at := func(row string) int { return col(row, g.NeedsYou+" 1") }
	if at(first) < 0 || at(first) != at(second) {
		t.Errorf("counts at %d and %d, want them in one column:\n%s\n%s", at(first), at(second), first, second)
	}
}

// The list stops at its table's width, and the pane takes the rest: at
// three hundred and eighty columns the list is eighty.
func TestTheListStopsAtItsTableWidth(t *testing.T) {
	_, _, c, projects := world(t, 3)
	m := resize(refreshed(t, c, projects, emptyState(t)), 380, 40)
	_, mc := margins(m)
	// The border sits after the margin and the list.
	if border := paneBorder(t, m); border != mc+80 {
		t.Errorf("pane border at column %d, want the list capped at 80 columns", border)
	}
}

// A row keeps its needs-you count at every width, and the name is cut for
// it: the count is what says the project needs you, and a row that dropped
// it said nothing of that.
func TestANarrowRowKeepsItsNeedsYouCountAndCutsTheName(t *testing.T) {
	g := theme.Default().Glyphs
	for _, tc := range []struct {
		width int
		whole bool
	}{
		{45, true},  // room for the name and the count
		{40, false}, // the name is cut, the count stays
		{30, false},
	} {
		c, projects := longNamedWorld(t)
		m := resize(refreshed(t, c, projects, emptyState(t)), tc.width, 20)
		first := rows(m)[0]
		if !strings.Contains(first, g.NeedsYou+" 1") {
			t.Errorf("%d columns: row = %q, want the needs-you count", tc.width, first)
		}
		if got := strings.Contains(first, longName); got != tc.whole {
			t.Errorf("%d columns: whole name shown = %v, want %v: %q", tc.width, got, tc.whole, first)
		}
		if !tc.whole && !strings.Contains(first, "…") {
			t.Errorf("%d columns: row = %q, want the cut name marked", tc.width, first)
		}
	}
}

// A click on a row selects it, with or without the margin around the frame.
// A click on the pane, or above the rows, moves nothing.
func TestAClickSelectsTheRowUnderIt(t *testing.T) {
	for _, tc := range []struct {
		w, h, top int // top is the terminal row the first project row is on
	}{{120, 20, 5}, {140, 30, 6}} {
		_, _, c, projects := world(t, 4) // project-03, then 00, 01, 02
		m := resize(refreshed(t, c, projects, emptyState(t)), tc.w, tc.h)
		_, mc := margins(m)
		x := mc + 5

		m = clickAt(m, x, tc.top+2*2)
		if row := selectedRow(t, m); !strings.Contains(row, "project-01") {
			t.Errorf("%dx%d: selected %q after a click on the third row, want project-01", tc.w, tc.h, row)
		}
		m = clickAt(m, paneBorder(t, m)+3, tc.top)
		m = clickAt(m, x, tc.top-3)
		if row := selectedRow(t, m); !strings.Contains(row, "project-01") {
			t.Errorf("%dx%d: selected %q after clicks on the pane and the header, want project-01 still", tc.w, tc.h, row)
		}
	}
}

// Two clicks on one row open it, as Enter does; two clicks on different rows
// are two choices.
func TestADoubleClickOpensTheRow(t *testing.T) {
	rt, _, c, projects := world(t, 3) // project-02, then 00, 01
	checkedOut(t, projects)
	m, now := clocked(resize(refreshed(t, c, projects, emptyState(t)), 120, 20))

	m = clickAt(m, 5, 5) // project-02
	*now = now.Add(100 * time.Millisecond)
	m = clickAt(m, 5, 7) // project-00: a second choice, not a double click
	*now = now.Add(399 * time.Millisecond)
	next, cmd := m.Update(tea.MouseClickMsg{X: 5, Y: 7, Button: tea.MouseLeft})
	m = next.(tui.Model)
	if cmd == nil {
		t.Fatal("a double click on a row returned no command")
	}
	cmd()
	if len(rt.Opened) != 1 || rt.Opened[0].Name != "session:project-00" {
		t.Fatalf("runtime Opened = %v, want project-00's home", rt.Opened)
	}
	if !strings.Contains(ruleLine(m), " 3 ") {
		t.Errorf("a double click must not leave the list:\n%s", drawn(m))
	}
}

// Two clicks on one row 400 ms apart are two choices of the same row, not an
// opening: the window closes at the desktop's own bound (mouse.go).
func TestASecondClickAfterTheWindowOpensNothing(t *testing.T) {
	rt, _, c, projects := world(t, 3)
	checkedOut(t, projects)
	m, now := clocked(resize(refreshed(t, c, projects, emptyState(t)), 120, 20))

	m = clickAt(m, 5, 7) // project-00, which is stopped: opening it would show
	*now = now.Add(400 * time.Millisecond)
	next, cmd := m.Update(tea.MouseClickMsg{X: 5, Y: 7, Button: tea.MouseLeft})
	m = next.(tui.Model)
	if cmd != nil {
		cmd()
		t.Errorf("two clicks 400 ms apart returned a command, and opened %v", rt.Opened)
	}
	if row := selectedRow(t, m); !strings.Contains(row, "project-00") {
		t.Errorf("selected %q, want the clicked row kept", row)
	}
}

// Two clicks on one cell are two choices when a refresh between them moved
// another project into that row: the second row was clicked once.
func TestASecondClickOnARowARefreshMovedOpensNothing(t *testing.T) {
	rt, _, c, projects := world(t, 3) // project-02, which needs you, then 00, 01
	checkedOut(t, projects)
	m, now := clocked(resize(refreshed(t, c, projects, emptyState(t)), 120, 20))

	m = clickAt(m, 5, 7) // project-00
	rt.Add("session:project-01", "kitty", revier.Panel{ID: "1", Kind: revier.PanelTool, Title: "claude"})
	m = survey(m) // project-01 needs you too: 01, 02, 00
	if row := selectedRow(t, m); !strings.Contains(row, "project-00") {
		t.Fatalf("selected %q after the refresh, want project-00 kept", row)
	}
	*now = now.Add(100 * time.Millisecond)
	m, cmd := clickCell(m, 5, 7)
	runAll(cmd)
	if len(rt.Opened) != 0 || len(rt.Focuses) != 0 {
		t.Errorf("opened %v, focused %v: one click on project-02 went to it", rt.Opened, rt.Focuses)
	}
	if row := selectedRow(t, m); !strings.Contains(row, "project-02") {
		t.Errorf("selected %q, want the row clicked", row)
	}
}

// Clicks on two rows are two choices when a refresh between them moved the
// project clicked first into the row clicked second: a double click is two
// clicks on one place too.
func TestAClickOnTheRowARefreshMovedTheLastProjectToOpensNothing(t *testing.T) {
	rt, _, c, projects := world(t, 3) // project-02, which needs you, then 00, 01
	checkedOut(t, projects)
	m, now := clocked(resize(refreshed(t, c, projects, emptyState(t)), 120, 20))

	m = clickAt(m, 5, 7) // project-00
	rt.Add("session:project-00", "kitty", revier.Panel{ID: "1", Kind: revier.PanelTool, Title: "claude"})
	m = survey(m) // project-00 needs you too: 00, 02, 01
	if at := rowOf(t, m, "project-00"); at != 0 {
		t.Fatalf("project-00 is row %d after the refresh, want the first: the test needs it moved", at)
	}
	*now = now.Add(100 * time.Millisecond)
	m, cmd := clickCell(m, 5, 5)
	runAll(cmd)
	if len(rt.Opened) != 0 || len(rt.Focuses) != 0 {
		t.Errorf("opened %v, focused %v: one click on the first row went to project-00", rt.Opened, rt.Focuses)
	}
	if row := selectedRow(t, m); !strings.Contains(row, "project-00") {
		t.Errorf("selected %q, want the row clicked", row)
	}
}

// A runtime that stops answering has not said that anything closed: the open
// project's row carries no stopped mark, its Status is unknown, and the agent
// list says who does not answer rather than that no agent runs. The next
// answer brings the project and its agent back.
func TestASilentRuntimeLeavesItsProjectsUnknown(t *testing.T) {
	rt, _, c, projects := world(t, 1)
	m := resize(refreshed(t, c, projects, emptyState(t)), 150, 30)
	g := theme.Default().Glyphs
	if row := selectedRow(t, m); !strings.Contains(row, g.Running) {
		t.Fatalf("row = %q, want the project open", row)
	}

	rt.SetInstancesErr(errors.New("socket timed out"))
	m = survey(m)
	list, _, _ := strings.Cut(selectedRow(t, m), "│")
	if strings.Contains(list, g.Stopped) || strings.Contains(list, g.Running) {
		t.Errorf("row = %q, want no mark", list)
	}
	status := ""
	for _, line := range strings.Split(pane(m), "\n") {
		if strings.HasPrefix(line, "Status") {
			status = line
		}
	}
	if !strings.Contains(status, "unknown") {
		t.Errorf("Status line = %q, want unknown", status)
	}
	agents := switched(m)
	if body := listColumn(agents); strings.Contains(body, "No agent runs") || !strings.Contains(body, "rt does not answer") {
		t.Errorf("agent list = %q, want that rt does not answer", body)
	}
	if p := pane(agents); strings.Contains(p, "Enter on a project") || !strings.Contains(p, "rt") {
		t.Errorf("agent pane = %q, want that the agents show once rt answers", p)
	}
	if r := ruleLine(agents); !strings.Contains(r, "unknown") {
		t.Errorf("rule = %q, want no count of the agents", r)
	}

	rt.SetInstancesErr(nil)
	m = survey(switched(agents))
	if row := selectedRow(t, m); !strings.Contains(row, g.Running) || !strings.Contains(row, g.NeedsYou+" 1") {
		t.Errorf("row = %q once rt answers, want the project open with its agent", row)
	}
}

// A runtime that cannot be used, as where it is not installed, is not one that
// is slow to answer: the agent list says so, and promises no answer.
func TestAnUnusableRuntimeIsNotSaidToBeSilent(t *testing.T) {
	rt, _, c, projects := world(t, 1)
	rt.SetInstancesErr(fmt.Errorf("rt is not installed: %w", revier.ErrNoRuntime))
	m := switched(resize(refreshed(t, c, projects, emptyState(t)), 150, 30))
	if s := oneLine(m); !strings.Contains(s, "rt cannot be used here") || strings.Contains(s, "answer") {
		t.Errorf("agent list = %q, want that rt cannot be used here", s)
	}
}

// A target with nothing up says "stopped".
func TestAStoppedTargetSaysStopped(t *testing.T) {
	_, _, c, projects := world(t, 1)
	m := resize(refreshed(t, c, projects, emptyState(t)), 140, 20)

	if body := pane(m); !strings.Contains(body, "stopped") {
		t.Errorf("pane = %q, want the editor target stopped", body)
	}
}

// A running row does not name its open targets, whatever is open: the
// table's right column is agent state only, and the targets are the pane's.
func TestARunningRowDoesNotNameItsOpenTargets(t *testing.T) {
	rt, wm := hosttest.NewRuntime("rt"), hosttest.New("wm")
	projects := hosttest.Prepare([]revier.Project{{Name: "alpha", Path: t.TempDir(), Targets: []revier.Target{
		{Name: "home", Home: true, Runtime: &revier.Realization{
			Name: "session:alpha", Launch: []string{"x"}, Match: revier.Match{Title: "^session:alpha$"}}},
		{Name: "editor", Window: &revier.Realization{
			Launch: []string{"code"}, Match: revier.Match{Class: "^code-alpha$"}}},
	}}})
	rt.Add("session:alpha", "kitty")
	wm.Add("editor", "code-alpha")
	m := resize(refreshed(t, &core.Core{Runtime: rt, View: rt, Window: wm}, projects, emptyState(t)), 96, 20)
	if path := rows(m)[1]; strings.Contains(path, "home") || strings.Contains(path, "editor") {
		t.Errorf("path line = %q, want no targets named", path)
	}
	body := pane(resize(m, 140, 30))
	for _, line := range strings.Split(body, "\n") {
		if strings.Contains(line, "editor") && strings.Contains(line, "running") {
			return
		}
	}
	t.Errorf("pane = %q, want the editor running, so the row had a target to leave out", body)
}

// A list that scrolls ends on a whole row at every terminal height: a row cut
// at the bottom is a name with no path under it, which reads as a project
// with no checkout. The lines left over stand blank above the footer.
func TestAListThatScrollsEndsOnAWholeRow(t *testing.T) {
	_, _, c, projects := world(t, 30)
	for _, h := range []int{19, 20} {
		m := resize(refreshed(t, c, projects, emptyState(t)), 60, h)
		body := rows(m)
		body = body[:len(body)-1] // the footer
		for len(body) > 0 && body[len(body)-1] == "" {
			body = body[:len(body)-1]
		}
		if last := body[len(body)-1]; !strings.Contains(last, "/p/project-") {
			t.Errorf("height %d: the list ends on %q, want a path line:\n%s", h, last, screen(m))
		}
	}
}

// listedOrderOf is the names of the project list, from the top.
func listedOrderOf(m tui.Model) []string {
	var out []string
	for _, row := range listedRows(m) {
		out = append(out, regexp.MustCompile(`project-\d+`).FindString(row))
	}
	return out
}

// A host that misses a survey has closed nothing: no row changes its place, and
// the cursor stays on its project, whichever host it is and however the project
// is open. A project that closed meanwhile goes down at the next answer, and the
// cursor keeps its place.
func TestAMissedAnswerMovesNoProject(t *testing.T) {
	rt, wm, c, projects := world(t, 12)
	var homes []revier.TargetRef
	for i := 4; i < 10; i++ {
		homes = append(homes, rt.Add(fmt.Sprintf("session:project-%02d", i), "kitty"))
	}
	wm.Add("Code", "code-project-10")
	wm.Add("Code", "code-project-11") // beside the agent that waits
	m := resize(refreshed(t, c, projects, emptyState(t)), 140, 40)
	m = downs(m, 7)
	before := listedOrderOf(m)
	if before[0] != "project-11" || before[7] != "project-10" || len(before) != 12 {
		t.Fatalf("order = %q, want the agent that waits first and the editor's project last of the open ones", before)
	}
	for _, tc := range []struct {
		name   string
		silent []*hosttest.Fake
	}{
		{"the runtime", []*hosttest.Fake{rt.Fake}},
		{"the window host", []*hosttest.Fake{wm}},
		{"both", []*hosttest.Fake{rt.Fake, wm}},
	} {
		for _, h := range tc.silent {
			h.SetInstancesErr(errors.New("timed out"))
		}
		for range 2 {
			m = survey(m)
			if got := listedOrderOf(m); !slices.Equal(got, before) {
				t.Errorf("%s silent: order = %q, want %q", tc.name, got, before)
			}
			wantSelected(t, m, "project-10", tc.name+" did not answer")
		}
		for _, h := range tc.silent {
			h.SetInstancesErr(nil)
		}
		m = survey(m)
		if got := listedOrderOf(m); !slices.Equal(got, before) {
			t.Errorf("%s answers again: order = %q, want %q", tc.name, got, before)
		}
	}

	m, _ = press(m, "up") // project-09
	rt.SetInstancesErr(errors.New("timed out"))
	m = survey(m)
	rt.Remove(homes[5])
	rt.SetInstancesErr(nil)
	m = survey(m)
	if got := listedOrderOf(m); got[6] != "project-10" || got[11] != "project-09" {
		t.Errorf("order = %q once project-09 closed, want it among the stopped ones", got)
	}
	wantSelected(t, m, "project-10", "the project that closed left its place to it")
}

// With the runtime answering, a window host that does not leaves a closed project
// stopped, and its editor alone unknown. A project last seen open by its editor
// is not known to be stopped.
func TestASilentWindowHostLeavesAClosedProjectStopped(t *testing.T) {
	_, wm, c, projects := world(t, 3)
	checkedOut(t, projects)
	wm.Add("Code", "code-project-01")
	m := resize(refreshed(t, c, projects, emptyState(t)), 150, 30)
	wm.SetInstancesErr(errors.New("wctl: timed out"))
	m = survey(m)
	g := theme.Default().Glyphs
	row := func(name string) string {
		m, _ = press(m, "home")
		for range projects {
			if strings.Contains(selectedRow(t, m), name) {
				break
			}
			m, _ = press(m, "down")
		}
		list, _, _ := strings.Cut(selectedRow(t, m), "│")
		return list
	}
	if r := row("project-00"); !strings.Contains(r, g.Stopped) {
		t.Errorf("row = %q, want the stopped mark", r)
	}
	if p := pane(m); !regexp.MustCompile(`Status +\S* ?stopped`).MatchString(p) || strings.Count(p, "unknown") != 1 {
		t.Errorf("pane = %q, want the project stopped and its editor alone unknown", p)
	}
	if r := row("project-01"); strings.Contains(r, g.Stopped) || strings.Contains(r, g.Running) {
		t.Errorf("row = %q, want no mark on the project its editor held open", r)
	}
	if p := pane(m); !regexp.MustCompile(`Status +unknown`).MatchString(p) {
		t.Errorf("pane = %q, want the project unknown", p)
	}
}

// A row the tag filter hides but for the agent that waits there stays while the
// runtime does not answer, and the cursor on it.
func TestAWaitingProjectOutsideTheFilterStaysInASilence(t *testing.T) {
	rt, _, c, projects := world(t, 3)
	for i := range projects[:2] {
		projects[i].Tags = map[string]string{"type": "work"}
	}
	cfg, _, err := config.Load(configRoot(t, "[filter]\ndefault = \"type=work\"\n"))
	if err != nil {
		t.Fatal(err)
	}
	m, _ := clocked(tui.NewWithoutWaits(c, projects, emptyState(t), configHome(), cfg, time.Second, theme.Default(), "").StaticCursors())
	m = resize(survey(m), 140, 30)
	before := listedOrderOf(m)
	if len(before) != 3 {
		t.Fatalf("order = %q, want the project outside the filter listed", before)
	}
	m = silence(m, rt)
	if got := listedOrderOf(m); !slices.Equal(got, before) {
		t.Errorf("order = %q, want %q", got, before)
	}
}
