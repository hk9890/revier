package tui_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unsafe"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/ledger"
	"github.com/hk9890/revier/internal/state"
	"github.com/hk9890/revier/internal/theme"
	"github.com/hk9890/revier/internal/tui"
	"github.com/hk9890/revier/pkg/revier"
)

// The project the human is waiting on sorts above every other, whatever its
// config order.
func TestProjectsNeedingAttentionSortFirst(t *testing.T) {
	_, _, c, projects := world(t, 4)
	m := refreshed(t, c, projects, stateWith(t, nil), nil)

	first := rows(m)[0]
	if !strings.Contains(first, "project-03") || !strings.Contains(first, theme.Default().Glyphs.NeedsYou+" 1") {
		t.Fatalf("first row = %q, want project-03 needing you", first)
	}
	// Rows are two lines: the name, then the path under it.
	if path := rows(m)[1]; !strings.Contains(path, "/p/project-03") {
		t.Errorf("second line = %q, want the path of the first row", path)
	}
	if second := rows(m)[2]; !strings.Contains(second, "project-00") {
		t.Errorf("third line = %q, want config order to resume", second)
	}
}

// bubbletea paints before the first survey answers, and the survey lists
// every host here. Those frames list every project from its
// file, with no mark and no count, because the names are what the surface
// is opened for; the rule says the survey is pending rather than counting
// what is not known yet, and nothing says there are no projects when there
// are ninety. The survey lays the marks over the same rows.
func TestTheFrameBeforeTheFirstSurveyListsTheProjects(t *testing.T) {
	_, _, c, projects := world(t, 90)
	m := resize(tui.NewWithoutWaits(c, projects, stateWith(t, nil), configHome(), &config.Config{}, time.Second, theme.Default(), ""), 150, 20)

	view := drawn(m)
	for _, wrong := range []string{"0 projects", "0/0", "No items", "No project"} {
		if strings.Contains(view, wrong) {
			t.Errorf("the first frame says %q:\n%s", wrong, view)
		}
	}
	if head := ruleLine(m); !strings.Contains(head, "surveying") {
		t.Errorf("rule = %q, want it to say the survey is pending", head)
	}
	first := rows(m)
	if len(first) == 0 || !strings.Contains(first[0], "project-00") {
		t.Errorf("first frame rows = %q, want the projects listed from their files", first)
	}
	glyphs := theme.Default().Glyphs
	if body := listColumn(m); strings.Contains(body, glyphs.Stopped) || strings.Contains(body, glyphs.Running) {
		t.Errorf("first frame marks projects open or stopped before any host answered:\n%s", body)
	}
	// The pane beside the rows makes no such claim either.
	if p := pane(m); strings.Contains(p, "stopped") || strings.Contains(p, "running") {
		t.Errorf("first frame's pane says what runs before any host answered:\n%s", p)
	}
	m = survey(m)
	if strings.Contains(ruleLine(m), "surveying") || !strings.Contains(ruleLine(m), " 90 ") {
		t.Errorf("after the survey the counts should be real:\n%s", drawn(m))
	}
	if body := listColumn(m); !strings.Contains(body, glyphs.Running) {
		t.Errorf("after the survey the open project should carry its mark:\n%s", body)
	}
	if p := pane(m); !strings.Contains(p, "running") {
		t.Errorf("after the survey the pane should say the open project runs:\n%s", p)
	}
}

// The rule counts the rows, and beside that count it says how many agents
// there are in each state over all of them: the dashboard's headline, which a
// list too long to read in one screen otherwise never gives.
func TestTheRuleCountsEveryAgentByState(t *testing.T) {
	rt, wm, c, projects := world(t, 4)
	m := refreshed(t, c, projects, stateWith(t, nil), nil)

	glyphs := theme.Default().Glyphs
	head := ruleLine(m)
	if !strings.Contains(head, " 4 ") || !strings.Contains(head, glyphs.NeedsYou+" 1") {
		t.Fatalf("rule = %q, want the row count and one agent needing you", head)
	}
	// The total stands over the column the rows count that state in, so the
	// two read as a sum and its parts.
	row := rows(m)[0]
	if at, over := column(row, glyphs.NeedsYou), column(head, glyphs.NeedsYou); at != over {
		t.Errorf("the total is at column %d and the row's count at %d:\n%s\n%s", over, at, head, row)
	}
	// The slot of a state with no agent is not a hole in the rule: the line
	// runs through it, so nothing reads as missing. The states before idle
	// are empty here, and the line covers them.
	idle := &hosttest.FakeProbe{Harness: "claude", Marker: "claude",
		State: revier.AgentState{Harness: "claude", Status: revier.StatusIdle, Activity: "waiting for a prompt"}}
	rest := refreshed(t, &core.Core{Runtime: rt, View: rt, Window: wm, Probes: []revier.AgentProbe{idle}}, projects, stateWith(t, nil), nil)
	quiet := ruleLine(rest)
	if !strings.Contains(quiet, glyphs.Idle+" 1") {
		t.Fatalf("rule = %q, want one idle agent counted", quiet)
	}
	if strings.Contains(strings.TrimSpace(quiet), "  ") {
		t.Errorf("the rule has a gap where a state has no agent:\n%s", quiet)
	}
	if at, over := column(rows(rest)[0], glyphs.Idle), column(quiet, glyphs.Idle); at != over {
		t.Errorf("the idle total is at column %d and the row's count at %d:\n%s\n%s", over, at, quiet, rows(rest)[0])
	}
	// It counts the rows under it: a query that hides the project with the
	// agent takes its agent out of the totals too.
	filtered, _ := press(m, "0")
	filtered, _ = press(filtered, "0")
	if head := ruleLine(filtered); strings.Contains(head, glyphs.NeedsYou) {
		t.Errorf("rule = %q, want no agent counted once the query hid the only one", head)
	}
}

// The rule stops a column short of the pane's border and a row's counts run
// to the border itself, so a row whose counts fill that column leaves the
// rule no room for the last of them. The rule leaves that one off and keeps
// the ones it has room for, in their own columns: a total is dropped, never
// moved, and never takes the rest with it.
func TestTheRuleKeepsTheTotalsItHasRoomFor(t *testing.T) {
	g := theme.Default().Glyphs
	m := countedWorld(t, "/p/"+strings.Repeat("deeply-nested/", 4)+"checkout",
		[]revier.Status{revier.StatusBlocked, revier.StatusWorking, revier.StatusIdle, revier.StatusUnknown})
	// A list column 77 wide: the project column stands at its cap and the
	// four counts beside it end in the list's last column.
	narrow := resize(m, 158, 30)
	head, row := ruleLine(narrow), rows(narrow)[0]
	for _, glyph := range []string{g.NeedsYou, g.Working, g.Idle} {
		if at, over := column(row, glyph), column(head, glyph); over != at {
			t.Errorf("%q: the row counts at column %d and the rule totals at %d:\n%s\n%s", glyph, at, over, head, row)
		}
	}
	// Every total the rule does carry stands over its own state's counts,
	// whatever the terminal's width.
	for w := 100; w <= 200; w++ {
		shown := lines(resize(m, w, 30))
		head, row := shown[chromeLines-1], shown[chromeLines]
		for _, glyph := range []string{g.NeedsYou, g.Working, g.Idle, g.Unknown} {
			if over := column(head, glyph); over >= 0 && over != column(row, glyph) {
				t.Fatalf("%d columns: %q totalled at column %d, counted at %d:\n%s\n%s",
					w, glyph, over, column(row, glyph), head, row)
			}
		}
	}
}

// A surface waits the core's close wait for what a shutdown closed, and
// reads the mirror once a mirror interval. Every other test builds with
// NewWithoutWaits, which waits for neither, so no other test would see a New
// that sets neither.
func TestASurfaceWaitsTheCloseWaitAndTheMirrorInterval(t *testing.T) {
	_, _, c, projects := world(t, 1)
	root := t.TempDir()
	c.Ledger = ledger.File{Root: root}
	m := tui.New(c, projects, root, t.TempDir(), &config.Config{}, time.Second, theme.Default(), "")
	if got := m.CloseWait(); got != core.CloseWait {
		t.Errorf("close wait = %v, want core.CloseWait (%v)", got, core.CloseWait)
	}
	if got := m.MirrorGap(); got != tui.MirrorInterval {
		t.Errorf("mirror gap = %v, want the mirror interval (%v)", got, tui.MirrorInterval)
	}
}

// The rows before the first survey are in file order, and the survey re-sorts
// them. The list component keeps the cursor's index across that, not its
// project, so a cursor left where it was would land on whatever sorted into
// its index: the first survey places it on the top row instead. A cursor
// the user moved on those rows stays on the project they moved it to.
func TestTheFirstSurveyPlacesTheCursor(t *testing.T) {
	_, _, c, projects := world(t, 4)
	m := resize(tui.NewWithoutWaits(c, projects, stateWith(t, nil), configHome(), &config.Config{}, time.Second, theme.Default(), ""), 150, 20)
	m = survey(m)
	if row := selectedRow(t, m); !strings.Contains(row, "project-03") {
		t.Errorf("after the first survey the cursor should be on the top row, project-03: %q", row)
	}

	m = resize(tui.NewWithoutWaits(c, projects, stateWith(t, nil), configHome(), &config.Config{}, time.Second, theme.Default(), ""), 150, 20)
	m, _ = press(m, "down")
	m, _ = press(m, "down")
	if row := selectedRow(t, m); !strings.Contains(row, "project-02") {
		t.Fatalf("before the survey the cursor moves on the rows: %q", row)
	}
	m = survey(m)
	if row := selectedRow(t, m); !strings.Contains(row, "project-02") {
		t.Errorf("after the first survey the cursor should stay on the project the user moved to, project-02: %q", row)
	}
}

// Before the first survey nothing is known about what runs, so a delete is
// refused rather than allowed on a project that is open: its rows carry no
// ref yet, and a session started by hand has no binding in state to refuse it
// by.
func TestADeleteBeforeTheFirstSurveyIsRefused(t *testing.T) {
	_, _, c, projects := world(t, 4)
	inFiles(projects)
	m := resize(tui.NewWithoutWaits(c, projects, stateWith(t, nil), configHome(), &config.Config{}, time.Second, theme.Default(), ""), 150, 20)
	for range 3 {
		m, _ = press(m, "down")
	}
	if row := selectedRow(t, m); !strings.Contains(row, "project-03") {
		t.Fatalf("cursor on %q, want project-03, the open one", row)
	}
	m, _ = press(m, "alt+d")
	if f := footer(m); strings.Contains(f, "delete project-03?") || !strings.Contains(f, "no survey has answered") {
		t.Errorf("footer = %q, want the delete refused until a survey has answered", f)
	}
}

// With no project files the surface says so, and says where they go, rather
// than showing an empty list.
func TestNoProjectsNamesTheConfigurationDirectory(t *testing.T) {
	root := t.TempDir()
	t.Setenv("REVIER_CONFIG_HOME", root)
	c := &core.Core{Runtime: hosttest.NewRuntime("rt")}
	// Wide enough that the temporary directory's long name is not cut.
	m := resize(tui.NewWithoutWaits(c, nil, stateWith(t, nil), configHome(), &config.Config{}, time.Second, theme.Default(), ""), 200, 20)

	// Nothing to survey, so the first frame is already the answer.
	view := drawn(m)
	if !strings.Contains(view, "No projects configured") || !strings.Contains(view, filepath.Join(root, "projects")) {
		t.Errorf("want the empty state to name %s/projects:\n%s", root, view)
	}
	if strings.Contains(view, "No items") || strings.Contains(view, "surveying") {
		t.Errorf("an empty configuration has nothing to wait for:\n%s", view)
	}
}

// A filter that leaves nothing says the filter is why, and the count agrees.
func TestAFilterMatchingNothingSaysSo(t *testing.T) {
	_, _, c, projects := world(t, 12)
	m := refreshed(t, c, projects, stateWith(t, nil), nil)
	for _, r := range "zzz" {
		m, _ = press(m, string(r))
	}
	view := drawn(m)
	if !strings.Contains(view, `No project matches "zzz"`) {
		t.Errorf("want the filter named as the reason:\n%s", view)
	}
	if rule := ruleLine(m); !strings.Contains(rule, " 0/12 ") {
		t.Errorf("rule = %q, want the count to read 0/12", rule)
	}
	if strings.Contains(view, "No items") {
		t.Errorf("the list component's own text leaked:\n%s", view)
	}
}

// A refresh costs one Instances call per host however many projects exist.
func TestRefreshIssuesOneInstancesCallPerHost(t *testing.T) {
	rt, wm, c, projects := world(t, 60)
	refreshed(t, c, projects, stateWith(t, nil), nil)
	if rt.InstancesCalls != 1 || wm.InstancesCalls != 1 {
		t.Fatalf("Instances calls: runtime %d, window %d; want 1 each for 60 projects", rt.InstancesCalls, wm.InstancesCalls)
	}
}

// Enter on a project is what a search is for: it opens the project's home,
// the same run-or-raise `revier go home` does, and does not stop at the list.
func TestEnterOnAProjectOpensItsHome(t *testing.T) {
	rt, wm, c, projects := world(t, 2)
	checkedOut(t, projects)
	m := refreshed(t, c, projects, stateWith(t, nil), nil)
	m, _ = press(m, "0")
	m, _ = press(m, "0") // project-00, whose home is not running
	m, cmd := press(m, "enter")
	if cmd == nil {
		t.Fatal("enter on a project returned no command")
	}
	cmd()
	if len(rt.Opened) != 1 || rt.Opened[0].Name != "session:project-00" {
		t.Fatalf("runtime Opened = %v, want project-00's home", rt.Opened)
	}
	if len(wm.Opened) != 0 {
		t.Errorf("window Opened = %v, want nothing but home", wm.Opened)
	}
	if !strings.Contains(ruleLine(m), " 2 ") {
		t.Errorf("enter must not leave the list:\n%s", drawn(m))
	}
}

// A project with no home target has nothing to open, so Enter shows what it
// does have rather than doing nothing.
func TestEnterOnAProjectWithoutHomeShowsItsTargets(t *testing.T) {
	c := &core.Core{Runtime: hosttest.NewRuntime("rt"), Window: hosttest.New("wm")}
	projects := core.Prepare([]revier.Project{{Name: "homeless", Path: "/p/homeless", Targets: []revier.Target{
		{Name: "editor", Window: &revier.Realization{Launch: []string{"code"}, Match: revier.Match{Class: "^code$"}}},
	}}})
	m := resize(refreshed(t, c, projects, stateWith(t, nil), nil), 120, 20)
	m, cmd := press(m, "enter")
	if cmd != nil {
		t.Error("enter on a project without home should run nothing")
	}
	if row := paneCursor(m); !strings.Contains(row, "editor") {
		t.Errorf("pane cursor = %q, want it on the editor, the only target:\n%s", row, drawn(m))
	}
}

// Alt+t moves the cursor into the pane, onto the project's targets, and the
// list stays on screen beside it; Esc brings the cursor back.
func TestAltTMovesTheCursorOntoTheTargetsAndEscReturns(t *testing.T) {
	_, _, c, projects := world(t, 3)
	m := resize(refreshed(t, c, projects, stateWith(t, nil), nil), 120, 20)

	m, _ = press(m, "alt+t")
	view := drawn(m)
	// The key in the spelling the footer uses, not the configuration's.
	for _, want := range []string{" 3 ", "project-00", "ctrl+shift+o"} {
		if !strings.Contains(view, want) {
			t.Errorf("after alt+t the surface lacks %q:\n%s", want, view)
		}
	}
	if row := paneCursor(m); !strings.Contains(row, "home") {
		t.Errorf("pane cursor = %q, want it on the first target", row)
	}
	if f := footer(m); !strings.Contains(f, "enter go") {
		t.Errorf("footer = %q, want enter to say go", f)
	}
	m, _ = press(m, "down")
	if row := paneCursor(m); !strings.Contains(row, "editor") {
		t.Errorf("pane cursor = %q after down, want the editor", row)
	}
	m, _ = press(m, "down")
	if row := paneCursor(m); !strings.Contains(row, "editor") {
		t.Errorf("pane cursor = %q after down at the last row, want it to stay", row)
	}
	m, _ = press(m, "esc")
	if row := paneCursor(m); row != "" {
		t.Errorf("pane cursor = %q after esc, want none", row)
	}
	if f := footer(m); !strings.Contains(f, "enter open") {
		t.Errorf("footer = %q, want enter to say open again", f)
	}
}

// Home and End move the list's cursor to the first and the last row, and
// the page keys move it by the rows on the screen, stopping at either end.
func TestHomeEndAndThePageKeysMoveTheListCursor(t *testing.T) {
	_, _, c, projects := world(t, 30)
	m := resize(refreshed(t, c, projects, stateWith(t, nil), nil), 120, 20)

	// project-29 needs the human, so it sorts first.
	m, _ = press(m, "end")
	if row := selectedRow(t, m); !strings.Contains(row, "project-28") {
		t.Errorf("selected %q after end, want the last row", row)
	}
	m, _ = press(m, "pgdown")
	if row := selectedRow(t, m); !strings.Contains(row, "project-28") {
		t.Errorf("selected %q after pgdown at the last row, want it to stay", row)
	}
	m, _ = press(m, "home")
	if row := selectedRow(t, m); !strings.Contains(row, "project-29") {
		t.Errorf("selected %q after home, want the first row", row)
	}
	m, _ = press(m, "pgdown")
	row := selectedRow(t, m)
	if strings.Contains(row, "project-29") || strings.Contains(row, "project-00") {
		t.Errorf("selected %q after pgdown, want the cursor a page down", row)
	}
	m, _ = press(m, "pgup")
	if row := selectedRow(t, m); !strings.Contains(row, "project-29") {
		t.Errorf("selected %q after pgup, want the first row again", row)
	}
	if q := query(m); !strings.Contains(q, "filter projects") {
		t.Errorf("query = %q, want it empty", q)
	}
}

// The same keys move the cursor over the pane's rows.
func TestHomeEndAndThePageKeysMoveThePaneCursor(t *testing.T) {
	_, _, c, projects := world(t, 3)
	m := resize(refreshed(t, c, projects, stateWith(t, nil), nil), 120, 20)
	m, _ = press(m, "alt+t")

	m, _ = press(m, "end")
	if row := paneCursor(m); !strings.Contains(row, "editor") {
		t.Errorf("pane cursor = %q after end, want the last target", row)
	}
	m, _ = press(m, "home")
	if row := paneCursor(m); !strings.Contains(row, "home") {
		t.Errorf("pane cursor = %q after home, want the first target", row)
	}
	m, _ = press(m, "pgdown")
	if row := paneCursor(m); !strings.Contains(row, "editor") {
		t.Errorf("pane cursor = %q after pgdown, want the last target", row)
	}
	m, _ = press(m, "pgup")
	if row := paneCursor(m); !strings.Contains(row, "home") {
		t.Errorf("pane cursor = %q after pgup, want the first target", row)
	}
}

// On a terminal too narrow for both, the pane takes the list's place while
// the cursor is on it, and gives it back on Esc.
func TestOnANarrowTerminalThePaneStandsInForTheList(t *testing.T) {
	_, _, c, projects := world(t, 3)
	m := refreshed(t, c, projects, stateWith(t, nil), nil) // 80 columns: no pane beside the list

	m, _ = press(m, "tab")
	body := strings.Join(rows(m), "\n")
	if strings.Contains(body, "project-00") {
		t.Errorf("the list is still on screen:\n%s", drawn(m))
	}
	if !strings.Contains(body, "Targets") || !strings.Contains(body, "ctrl+shift+o") {
		t.Errorf("the pane is not on screen:\n%s", drawn(m))
	}
	if !strings.Contains(ruleLine(m), " 3 ") {
		t.Errorf("rule = %q, want the list still under it", ruleLine(m))
	}
	m, _ = press(m, "esc")
	if body := strings.Join(rows(m), "\n"); !strings.Contains(body, "project-00") {
		t.Errorf("esc did not bring the list back:\n%s", drawn(m))
	}
}

// A target key acts on the highlighted project wherever the cursor is: it
// does not read the pane's cursor.
func TestATargetKeyIgnoresThePaneCursor(t *testing.T) {
	_, wm, c, projects := world(t, 1)
	m := resize(refreshed(t, c, projects, stateWith(t, nil), nil), 120, 20)
	m, _ = press(m, "alt+t") // the cursor is on home
	_, cmd := send(m, tea.KeyPressMsg{Code: 'o', Mod: tea.ModCtrl})
	if cmd == nil {
		t.Fatal("ctrl+o ran nothing")
	}
	cmd()
	if len(wm.Opened) != 1 || wm.Opened[0].Launch[0] != "code" {
		t.Errorf("Opened = %v, want the editor, the target the key names", wm.Opened)
	}
}

// One click on a target row in the pane puts the cursor on it, and a second
// runs it as Enter does, as on a project row: del and alt+del then act on the
// row chosen.
func TestOneClickOnATargetSelectsItAndASecondRunsIt(t *testing.T) {
	_, wm, c, projects := world(t, 1)
	m, now := clocked(resize(refreshed(t, c, projects, stateWith(t, nil), nil), 120, 20))
	x, y := paneCell(t, m, "editor")
	m, cmd := clickCell(m, x, y)
	runAll(cmd)
	if len(wm.Opened) != 0 {
		t.Fatalf("Opened = %v after one click, want nothing", wm.Opened)
	}
	if row := paneCursor(m); !strings.Contains(row, "editor") {
		t.Errorf("pane cursor = %q after one click, want it on the row clicked", row)
	}
	if f := footer(m); !strings.Contains(f, "enter go") {
		t.Errorf("footer = %q, want enter to say go", f)
	}
	*now = now.Add(399 * time.Millisecond)
	m, cmd = clickCell(m, x, y)
	runAll(cmd)
	if len(wm.Opened) != 1 || wm.Opened[0].Launch[0] != "code" {
		t.Errorf("Opened = %v after a second click, want the editor launched", wm.Opened)
	}
	if row := paneCursor(m); !strings.Contains(row, "editor") {
		t.Errorf("pane cursor = %q, want it still on the row clicked", row)
	}
}

// Two clicks on one target row 400 ms apart are two choices of the row, not a
// run: the pane's window closes where the list's does (mouse.go).
func TestASecondClickOnATargetAfterTheWindowRunsNothing(t *testing.T) {
	_, wm, c, projects := world(t, 1)
	m, now := clocked(resize(refreshed(t, c, projects, stateWith(t, nil), nil), 120, 20))
	x, y := paneCell(t, m, "editor")
	m, cmd := clickCell(m, x, y)
	runAll(cmd)
	*now = now.Add(400 * time.Millisecond)
	m, cmd = clickCell(m, x, y)
	runAll(cmd)
	if len(wm.Opened) != 0 {
		t.Errorf("Opened = %v after two clicks 400 ms apart, want nothing", wm.Opened)
	}
	if row := paneCursor(m); !strings.Contains(row, "editor") {
		t.Errorf("pane cursor = %q, want it kept on the row clicked", row)
	}
}

// Enter on a target is core.ActivateWaiting: the same run-or-raise the CLI does, and the
// next refresh shows the result.
func TestEnterOnATargetRunsGo(t *testing.T) {
	_, wm, c, projects := world(t, 2)
	m := refreshed(t, c, projects, stateWith(t, nil), nil)
	m, _ = press(m, "alt+t") // project-01, the running one, is first
	m, _ = press(m, "down")  // editor
	_, cmd := press(m, "enter")
	if cmd == nil {
		t.Fatal("enter on a target returned no command")
	}
	msg := cmd()
	if len(wm.Opened) != 1 || wm.Opened[0].Launch[0] != "code" {
		t.Fatalf("Opened = %v, want the editor launched through the core", wm.Opened)
	}
	next, _ := m.Update(msg)
	m = next.(tui.Model)
	next, _ = m.Update(m.Survey()())
	m = next.(tui.Model)
	if view := drawn(m); !strings.Contains(view, "editor") || !strings.Contains(view, "running") {
		t.Errorf("after Go the editor should show running:\n%s", view)
	}
}

// Typing narrows the list by name; backspace widens it; esc clears it.
func TestTypingFiltersProjects(t *testing.T) {
	_, _, c, projects := world(t, 12)
	m := refreshed(t, c, projects, stateWith(t, nil), nil)
	m, _ = press(m, "1")
	m, _ = press(m, "1")
	body := strings.Join(rows(m), "\n")
	if !strings.Contains(body, "project-11") || strings.Contains(body, "project-10") {
		t.Errorf("filter '11' should leave only project-11:\n%s", drawn(m))
	}
	m, _ = press(m, "backspace")
	if body := drawn(m); !strings.Contains(body, "project-10") {
		t.Errorf("filter '1' should include project-10:\n%s", body)
	}
	m, _ = press(m, "esc")
	if body := drawn(m); !strings.Contains(body, "project-00") {
		t.Errorf("esc should clear the filter:\n%s", body)
	}
}

// An attached instance is listed under its project without a key and is
// focused through the host that produced it.
func TestAttachedInstancesAreListedAndFocused(t *testing.T) {
	_, wm, c, projects := world(t, 1)
	ref := wm.Add("Pull requests", "chrome")
	m := refreshed(t, c, projects, stateWith(t, map[revier.ProjectName][]revier.TargetRef{"project-00": {ref}}), nil)
	m, _ = press(m, "alt+t")
	if view := drawn(m); !strings.Contains(view, "Pull requests") || !strings.Contains(view, "attached") {
		t.Fatalf("attached instance not listed:\n%s", view)
	}
	m, _ = press(m, "down")
	m, _ = press(m, "down")
	_, cmd := press(m, "enter")
	if cmd == nil {
		t.Fatal("no command")
	}
	cmd()
	if len(wm.Focuses) != 1 || wm.Focuses[0] != ref {
		t.Errorf("Focuses = %v, want the attached ref", wm.Focuses)
	}
}

// A survey that fails leaves the last good view and reports in the footer.
func TestSurveyErrorIsShownNotFatal(t *testing.T) {
	rt, _, c, projects := world(t, 2)
	m := refreshed(t, c, projects, stateWith(t, nil), nil)
	rt.InstancesErr = fmt.Errorf("kitty went away")
	m, _ = update(m, m.Survey()())
	if view := drawn(m); !strings.Contains(view, "kitty went away") || !strings.Contains(view, "project-00") {
		t.Errorf("want the error in the footer and the rows kept:\n%s", view)
	}
}

// Claim-on-appear on the polling path: a window that appears within the claim
// window after a launch, matching no declared target, is attached to the
// launching project by the next refresh; the launch is consumed.
func TestPollingClaimsTheWindowThatAppearsAfterALaunch(t *testing.T) {
	_, wm, c, projects := world(t, 2)
	root := stateWith(t, nil)
	m, now := clocked(refreshed(t, c, projects, root, nil)) // the "before" listing

	// The launch is stamped on the surface's clock: the survey claims on it.
	st, _ := state.Load(root)
	st.Launch = &state.Launch{Project: "project-00", At: *now}
	if err := st.Save(root); err != nil {
		t.Fatal(err)
	}
	stray := wm.Add("Pull requests - Chromium", "chromium")
	m = survey(m)

	got, _ := state.Load(root)
	if refs := got.Attached["project-00"]; len(refs) != 1 || refs[0] != stray {
		t.Fatalf("attached = %+v, want the stray window on project-00", got.Attached)
	}
	if got.Launch != nil {
		t.Error("a claim must consume the launch")
	}
	m, _ = press(m, "0")
	m, _ = press(m, "0") // project-00; project-01 sorts first, its agent wants the human
	m, _ = press(m, "alt+t")
	if view := drawn(m); !strings.Contains(view, "Pull requests") {
		t.Errorf("the claimed window should be listed under the project:\n%s", view)
	}
}

// The bounds: no launch, a stale launch, a declared target, or two windows at
// once claim nothing.
func TestPollingClaimsNothingOutsideTheBounds(t *testing.T) {
	cases := map[string]func(root string, wm *hosttest.Fake){
		"no launch": func(root string, wm *hosttest.Fake) {
			wm.Add("stray", "chromium")
		},
		"stale launch": func(root string, wm *hosttest.Fake) {
			st, _ := state.Load(root)
			st.Launch = &state.Launch{Project: "project-00", At: time.Now().Add(-time.Minute)}
			_ = st.Save(root)
			wm.Add("stray", "chromium")
		},
		"a declared target": func(root string, wm *hosttest.Fake) {
			st, _ := state.Load(root)
			st.Launch = &state.Launch{Project: "project-00", At: time.Now()}
			_ = st.Save(root)
			wm.Add("editor", "code-project-01") // project-01's editor, by class
		},
		"two windows at once": func(root string, wm *hosttest.Fake) {
			st, _ := state.Load(root)
			st.Launch = &state.Launch{Project: "project-00", At: time.Now()}
			_ = st.Save(root)
			wm.Add("stray one", "chromium")
			wm.Add("stray two", "chromium")
		},
	}
	for name, arrange := range cases {
		t.Run(name, func(t *testing.T) {
			_, wm, c, projects := world(t, 2)
			root := stateWith(t, nil)
			m := refreshed(t, c, projects, root, nil)
			arrange(root, wm)
			survey(m)
			got, _ := state.Load(root)
			if len(got.Attached) != 0 {
				t.Errorf("attached = %+v, want nothing claimed", got.Attached)
			}
		})
	}
}

// A refresh the window host could not answer is not an empty listing: the
// windows it lists again once it answers were there before, so none is new
// and none is claimed.
func TestAWindowHostThatFailedOnceClaimsNothingWhenItAnswersAgain(t *testing.T) {
	_, wm, c, projects := world(t, 1)
	wm.Add("Pull requests - Chromium", "chromium")
	root := stateWith(t, nil)
	m := refreshed(t, c, projects, root, nil)
	st, _ := state.Load(root)
	st.Launch = &state.Launch{Project: "project-00", At: time.Now()}
	_ = st.Save(root)

	wm.InstancesErr = errors.New("went away")
	m = survey(m)
	wm.InstancesErr = nil
	survey(m)
	if got, _ := state.Load(root); len(got.Attached["project-00"]) != 0 {
		t.Fatalf("attached = %+v, want nothing: the window was listed before the host went away", got.Attached)
	}
	if got, _ := state.Load(root); got.Launch == nil {
		t.Fatal("the launch was consumed by a claim of nothing new")
	}
}

// A target's launch that outlived the activation's wait is bound by a later
// refresh, by class, and the target then shows as running.
func TestPollingBindsALaunchedTargetByClass(t *testing.T) {
	_, wm, c, projects := world(t, 1)
	root := stateWith(t, nil)
	m := refreshed(t, c, projects, root, nil)

	st, _ := state.Load(root)
	st.Launch = &state.Launch{Project: "project-00", Target: "editor", At: time.Now().Add(-20 * time.Second)}
	_ = st.Save(root)
	// The editor's class, a title the rule does not match yet.
	unsettled := wm.AddInstance(revier.Instance{Class: "code-project-00"})
	m = survey(m)

	got, _ := state.Load(root)
	if ref := got.Bound["project-00"]["editor"]; ref.ID != unsettled.ID {
		t.Fatalf("bound = %+v, want the editor window bound by class", got.Bound)
	}
	if got.Launch != nil {
		t.Error("a binding must consume the launch")
	}
	m = survey(m)
	m, _ = press(m, "tab")
	if view := drawn(m); !strings.Contains(view, "editor") || !strings.Contains(view, "running") {
		t.Errorf("the bound editor should show running:\n%s", view)
	}
}

// Enter on a target pins where it landed, so the next survey and press use
// the binding.
func TestEnterPinsTheTarget(t *testing.T) {
	_, wm, c, projects := world(t, 1)
	wm.Add("Visual Studio Code", "code-project-00")
	root := stateWith(t, nil)
	m := refreshed(t, c, projects, root, nil)
	m, _ = press(m, "alt+t")
	m, _ = press(m, "down")
	_, cmd := press(m, "enter")
	run(m, cmd) // applies the binding on the update loop
	got, _ := state.Load(root)
	if ref := got.Bound["project-00"]["editor"]; ref.IsZero() {
		t.Fatalf("bound = %+v, want the editor pinned after Enter", got.Bound)
	}
	if got.Current != "project-00" {
		t.Errorf("current = %q, want project-00: a desktop key pressed next falls back to it", got.Current)
	}
}

// Enter on the editor while the editor has focus goes home, and pins home.
// Pinned to the editor, the home window would be where the editor's key
// lands from then on.
func TestAToggleBackPinsHomeNotThePressedTarget(t *testing.T) {
	rt, wm, c, projects := world(t, 1)
	wm.SetFocus(wm.Add("Visual Studio Code", "code-project-00"))
	listed, _ := rt.Instances(context.Background())
	home := listed[0].Ref
	root := stateWith(t, nil)
	m := refreshed(t, c, projects, root, nil)
	m, _ = press(m, "alt+t")
	m, _ = press(m, "down") // editor
	_, cmd := press(m, "enter")
	run(m, cmd)

	got, _ := state.Load(root)
	if ref := got.Bound["project-00"]["editor"]; !ref.IsZero() {
		t.Errorf("editor bound to %v, want no binding: the press landed on home", ref)
	}
	if ref := got.Bound["project-00"]["home"]; ref != home {
		t.Errorf("home bound to %v, want %v", ref, home)
	}
}

// A second press while a launch is coming up does not launch again, and the
// launch is in state before the wait for its window begins, so a desktop key
// pressed meanwhile sees it too.
func TestASecondPressDuringALaunchDoesNotLaunchAgain(t *testing.T) {
	defer func(w time.Duration) { core.BindWait = w }(core.BindWait)
	core.BindWait = 20 * time.Millisecond
	_, _, c, projects := world(t, 1)
	wm := hosttest.NewLateWindows("wm")
	c.Window = wm
	root := stateWith(t, nil)
	m := refreshed(t, c, projects, root, nil)
	m, _ = press(m, "alt+t")
	m, _ = press(m, "down") // editor
	m, cmd := press(m, "enter")
	// The activation runs whole in its command, the wait for the window
	// included; the launch is on disk from before that wait.
	m = run(m, cmd)
	if got, _ := state.Load(root); got.Launch == nil || got.Launch.Target != "editor" {
		t.Fatalf("launch = %+v, want the editor recorded", got.Launch)
	}

	if _, again := press(m, "enter"); again != nil {
		again()
	}
	if len(wm.Opened) != 1 {
		t.Errorf("the editor was launched %d times, want once", len(wm.Opened))
	}
}

// A refresh prunes only what it could see. A surface started where the window
// host does not probe lists no window at all, and must not take that as every
// attached window having closed.
func TestARefreshWithoutAWindowHostKeepsWindowRefs(t *testing.T) {
	rt, _, _, projects := world(t, 1)
	c := &core.Core{Runtime: rt, View: rt}
	window := revier.TargetRef{Host: "gnome", ID: "42"}
	root := stateWith(t, map[revier.ProjectName][]revier.TargetRef{"project-00": {window}})
	st, _ := state.Load(root)
	st.Bind("project-00", "editor", window)
	if err := st.Save(root); err != nil {
		t.Fatal(err)
	}

	refreshed(t, c, projects, root, nil)

	got, _ := state.Load(root)
	if len(got.Attached["project-00"]) != 1 || got.Bound["project-00"]["editor"] != window {
		t.Errorf("state = attached %v, bound %v; want the window refs kept", got.Attached, got.Bound)
	}
}

// A survey lists the windows that were there when it started. A binding a
// desktop key writes while it lists is to a window the listing may not hold,
// and the survey answering afterwards must not take that as the window having
// closed.
func TestASurveyKeepsABindingWrittenWhileItListed(t *testing.T) {
	_, wm, c, projects := world(t, 1)
	root := stateWith(t, nil)
	m := refreshed(t, c, projects, root, nil)

	inFlight := m.Survey()() // listed before the editor opened
	editor := wm.Add("Visual Studio Code", "code-project-00")
	st, _ := state.Load(root)
	st.Bind("project-00", "editor", editor)
	if err := st.Save(root); err != nil {
		t.Fatal(err)
	}

	m.Update(inFlight)
	if got, _ := state.Load(root); got.Bound["project-00"]["editor"] != editor {
		t.Fatalf("bound = %+v, want the editor binding kept for the next survey", got.Bound)
	}

	// The next survey saw the window, and one after it closed drops it.
	m = survey(m)
	wm.Remove(editor)
	survey(m)
	if got, _ := state.Load(root); !got.Bound["project-00"]["editor"].IsZero() {
		t.Errorf("bound = %+v, want the closed editor's binding dropped", got.Bound)
	}
}

// The first survey already knows where targets last landed. Without the
// bindings in state it misses a workspace whose title moved, shows it stopped
// with no agent, and the right answer waits a whole refresh.
func TestTheFirstSurveyUsesTheBindingsInState(t *testing.T) {
	rt, _, c, projects := world(t, 2)
	renamed := rt.Add("renamed", "kitty", revier.Panel{ID: "1", Kind: revier.PanelTool, Title: "claude"})
	root := stateWith(t, nil)
	st, _ := state.Load(root)
	st.Bind("project-00", "home", renamed)
	if err := st.Save(root); err != nil {
		t.Fatal(err)
	}

	m := resize(refreshed(t, c, projects, root, nil), 120, 20)

	for _, row := range rows(m) {
		if strings.Contains(row, "project-00") {
			if !strings.Contains(row, theme.Default().Glyphs.NeedsYou+" 1") {
				t.Errorf("row = %q, want the bound workspace's agent on the first survey", row)
			}
			return
		}
	}
	t.Fatalf("no row for project-00:\n%s", drawn(m))
}

// A background refresh replaces every row. The cursor must stay on the
// project the user was looking at, not on the row index it happened to sit
// at: attention sorting moves rows, so an index points at a different project
// after a survey.
func TestRefreshKeepsTheFilterAndTheSelectedProject(t *testing.T) {
	rt, _, c, projects := world(t, 12)
	m := refreshed(t, c, projects, stateWith(t, nil), nil)

	for _, r := range "project-0" { // project-00 .. project-09
		m, _ = press(m, string(r))
	}
	m, _ = press(m, "down")
	m, _ = press(m, "down")
	before := selectedRow(t, m)
	if !strings.Contains(before, "project-02") {
		t.Fatalf("selected %q, want project-02 two rows down", before)
	}

	// project-09's agent starts wanting the human, so it sorts to the top and
	// every row below it moves down one. An index-based cursor would now be
	// pointing at project-01.
	rt.Add("session:project-09", "kitty", revier.Panel{ID: "9", Kind: revier.PanelTool, Title: "claude"})
	m = survey(m)

	if first := rows(m)[0]; !strings.Contains(first, "project-09") {
		t.Fatalf("first row = %q, want project-09 to have sorted first", first)
	}
	if after := selectedRow(t, m); after != before {
		t.Errorf("selection moved across a refresh: %q -> %q", before, after)
	}
	if body := drawn(m); strings.Contains(body, "project-11") {
		t.Errorf("filter did not survive the refresh:\n%s", body)
	}
}

// The filter is fuzzy, not a substring test: the characters have to appear in
// order, and nothing more.
func TestFilterMatchesNonAdjacentCharacters(t *testing.T) {
	_, _, c, projects := world(t, 12)
	m := refreshed(t, c, projects, stateWith(t, nil), nil)

	for _, r := range "pj11" {
		m, _ = press(m, string(r))
	}
	body := drawn(m)
	if !strings.Contains(body, "project-11") {
		t.Errorf("fuzzy filter 'pj11' should match project-11:\n%s", body)
	}
	if strings.Contains(body, "project-10") {
		t.Errorf("fuzzy filter 'pj11' should not match project-10:\n%s", body)
	}
}

// The pane answers "what is this project" for the row under the cursor, and
// follows the cursor.
func TestDetailPaneFollowsTheCursor(t *testing.T) {
	_, _, c, projects := world(t, 3)
	m := resize(refreshed(t, c, projects, stateWith(t, nil), nil), 120, 20)

	first := pane(m)
	if !strings.Contains(first, "project-02") || !strings.Contains(first, "/p/project-02") {
		t.Fatalf("pane = %q, want the name and path of the first row", first)
	}
	if !strings.Contains(first, "home") || !strings.Contains(first, "editor") {
		t.Errorf("pane = %q, want every target listed", first)
	}

	m, _ = press(m, "down")
	if second := pane(m); second == first || !strings.Contains(second, "project-00") {
		t.Errorf("pane after down = %q, want the next project", second)
	}
}

// A project with two agents is the case the row cannot show: it collapses to
// the worst state. The pane lists them both.
func TestDetailPaneListsEveryAgent(t *testing.T) {
	rt, _, c, projects := world(t, 2)
	rt.Add("session:project-00", "kitty",
		revier.Panel{ID: "1", Kind: revier.PanelTool, Title: "claude"},
		revier.Panel{ID: "2", Kind: revier.PanelTool, Title: "claude"})
	m := resize(refreshed(t, c, projects, stateWith(t, nil), nil), 120, 20)

	// Both projects want the human now, so the sort keeps config order and
	// project-00 is the first row.
	body := pane(m)
	if !strings.Contains(body, "project-00") {
		t.Fatalf("pane = %q, want project-00", body)
	}
	if n := strings.Count(body, "needs a decision"); n != 2 {
		t.Errorf("pane lists %d agents, want 2:\n%s", n, body)
	}
}

// The pane is a luxury. At eighty columns the list keeps the whole width, and
// no row is wider than the terminal.
func TestNoDetailPaneAtEightyColumns(t *testing.T) {
	_, _, c, projects := world(t, 3)
	m := resize(refreshed(t, c, projects, stateWith(t, nil), nil), 80, 20)

	for i, line := range lines(m) {
		if strings.Contains(line, "│") {
			t.Errorf("80 columns should not split, line %d = %q", i, line)
		}
	}
	for i, line := range strings.Split(drawn(m), "\n") {
		if w := lipgloss.Width(line); w > 80 {
			t.Errorf("line %d is %d columns wide: %q", i, w, line)
		}
	}
}

// A target key acts on the row under the cursor, without the target level.
// The keys are the ones the desktop bindings use, so the surface and the
// keyboard agree about what ctrl+shift+o means. A legacy terminal sends
// ctrl+shift+o as the byte of ctrl+o, and the surface folds the press to it
// in any terminal that does not report key disambiguation.
func TestTargetKeyRunsAgainstTheHighlightedProject(t *testing.T) {
	rt, wm, c, projects := world(t, 2)
	m := refreshed(t, c, projects, stateWith(t, nil), nil)

	_, cmd := send(m, tea.KeyPressMsg{Code: 'o', Mod: tea.ModCtrl | tea.ModShift}) // editor, a window target
	if cmd == nil {
		t.Fatal("ctrl+shift+o produced no command")
	}
	cmd()
	if len(wm.Opened) != 1 {
		t.Fatalf("window host opened %d times, want 1", len(wm.Opened))
	}
	if len(rt.Opened) != 0 {
		t.Errorf("runtime host opened %d times, want none: the editor is a window", len(rt.Opened))
	}
}

// On a terminal too narrow for the pane, the footer names the keys that will
// do something on this row, because which targets exist depends on the
// project. A key that does nothing here is not named: ctrl+shift+u reaches
// the surface as ctrl+u, which clears the query, so home's key is the
// desktop's only.
func TestFooterNamesTheHighlightedProjectsTargetKeys(t *testing.T) {
	_, _, c, projects := world(t, 2)
	m := resize(refreshed(t, c, projects, stateWith(t, nil), nil), 90, 20)

	f := footer(m)
	if !strings.Contains(f, "ctrl+shift+o editor") {
		t.Errorf("footer = %q, want the editor's key of the selected project", f)
	}
	if strings.Contains(f, "ctrl+shift+u") {
		t.Errorf("footer = %q, names home's key, which the query takes here", f)
	}
}

// Beside the pane, which names each target's key on its row, the footer
// leaves the target keys out, so the keys after them fit: on an open project,
// at a width a popup has, no key is cut.
func TestBesideThePaneTheFooterLeavesTheTargetKeysOut(t *testing.T) {
	_, _, c, projects := world(t, 2)
	m := resize(refreshed(t, c, projects, stateWith(t, nil), nil), 180, 20)

	f := footer(m)
	if strings.Contains(f, "ctrl+shift+o") || !strings.Contains(pane(m), "ctrl+shift+o") {
		t.Errorf("footer = %q; want the editor's key in the pane and not in the footer", f)
	}
	for _, want := range []string{"del close", "alt+q shut down project", "alt+e edit", "alt+del delete", "alt+f filter", "ctrl+c quit"} {
		if !strings.Contains(f, want) {
			t.Errorf("footer = %q, want %q", f, want)
		}
	}
	if strings.Contains(f, "…") {
		t.Errorf("footer = %q, cut", f)
	}
}

// Every key hint is drawn in the help colour: a target's key on its pane row,
// the footer's keys and the help screen's key column. A key that changes
// colour by where it stands reads as two kinds of thing.
func TestEveryKeyHintIsTheHelpColour(t *testing.T) {
	inColour(t)

	_, _, c, projects := world(t, 1)
	m := resize(refreshed(t, c, projects, stateWith(t, nil), nil), 120, 40)
	want, _, _ := strings.Cut(theme.Default().Help.Render("x"), "x")
	colour := func(where, s, key string) {
		t.Helper()
		before, _, ok := strings.Cut(s, key)
		if !ok {
			t.Fatalf("%s %q has no %q", where, s, key)
		}
		if got := before[strings.LastIndex(before, "\x1b["):]; got != want {
			t.Errorf("%s draws %q with %q, want the help colour %q", where, key, got, want)
		}
	}
	colour("the pane", pane(m), "ctrl+shift+o")
	colour("the footer", footer(resize(m, 90, 40)), "ctrl+shift+o")
	filed, _ := onDisk(t, []string{"alpha"}, nil, nil)
	asked, _ := press(resize(refreshed(t, &core.Core{Runtime: hosttest.NewRuntime("rt")}, filed, stateWith(t, nil), nil), 150, 30), "alt+d")
	colour("the delete question", footer(asked), "any other key")
	m, _ = press(m, "alt+h")
	colour("the help screen", screen(m), "alt+e")
}

// The digits of a count are grey and the glyph carries its state's colour,
// but for agents that wait for you, whose count is as loud as its glyph:
// with many agents at rest the digits in sky were half the colour on the
// screen. Two totals in slots side by side have no line between them, which
// read as a range.
func TestACountsDigitsAreGreyButANeedsYouCount(t *testing.T) {
	inColour(t)
	th := theme.Default()
	m := resize(countedWorld(t, "/p/duo", []revier.Status{revier.StatusBlocked, revier.StatusError, revier.StatusDone, revier.StatusWorking}), 130, 38)
	head := ruleLine(m)
	for _, want := range []string{
		th.Attention.Render(th.Glyphs.NeedsYou) + th.Attention.Render(" 1"),
		th.Attention.Render(th.Glyphs.Error) + th.Attention.Render(" 1"),
		th.Done.Render(th.Glyphs.Done) + th.Done.Render(" 1"),
		th.Working.Render(th.Glyphs.Working) + th.Count.Render(" 1"),
	} {
		if !strings.Contains(head, want) {
			t.Errorf("rule = %q, want %q in it", head, want)
		}
	}
	plain := ansi.Strip(head)
	for _, glyph := range []string{th.Glyphs.Working, th.Glyphs.Done, th.Glyphs.Error} {
		if strings.Contains(plain, glyph+" 1 ─") {
			t.Errorf("rule = %q, want no line between two totals side by side", plain)
		}
	}
}

// Each state's count stands in its own column on every row and under its
// total on the rule, whatever the width: a one-line row short of a state's
// slot drew its worst state in the first slot, under the needs-you total.
func TestEveryRowsCountStandsUnderItsTotal(t *testing.T) {
	g := theme.Default().Glyphs
	m, _, _ := listedSurface(t, 120, 30,
		listed{project: "alpha", status: revier.StatusBlocked, on: "a"},
		listed{project: "bravo", status: revier.StatusWorking, on: "b"},
		listed{project: "charlie-with-a-long-name", status: revier.StatusIdle, on: "c"},
		listed{project: "delta", status: revier.StatusUnknown, on: "d"})
	for w := 80; w <= 200; w++ {
		shown := resize(m, w, 30)
		head := ruleLine(shown)
		for _, glyph := range []string{g.NeedsYou, g.Working, g.Idle, g.Unknown} {
			over := strings.Index(head, glyph)
			for _, row := range rows(shown) {
				list, _, _ := strings.Cut(row, "│")
				if at := strings.Index(list, glyph); at >= 0 && (over < 0 || lipgloss.Width(list[:at]) != lipgloss.Width(head[:over])) {
					t.Fatalf("%d columns: %q counted in a column with no total over it:\n%s\n%s", w, glyph, head, list)
				}
			}
		}
	}
}

// A name cut to its column ends in a mark: a cut with none reads as the whole
// name, and a wrong name is how the wrong editor opens.
func TestACutNameEndsInAMark(t *testing.T) {
	c, projects := longNamedWorld(t)
	m := refreshed(t, c, projects, stateWith(t, nil), nil)
	if whole := rows(resize(m, 80, 20))[0]; !strings.Contains(whole, longName) {
		t.Errorf("80 columns: row = %q, want the whole name", whole)
	}
	if cut := rows(resize(m, 35, 20))[0]; strings.Contains(cut, longName) || !strings.Contains(cut, "…") {
		t.Errorf("35 columns: row = %q, want the name cut with a mark", cut)
	}
}

// ctrl+shift+u is folded to ctrl+u, as a legacy terminal sends it, where the
// terminal does not report key disambiguation, and ctrl+u is the query's. The query keeps it: nothing opens.
func TestADesktopKeyTheQueryOwnsEditsTheQuery(t *testing.T) {
	rt, wm, c, projects := world(t, 2)
	m := refreshed(t, c, projects, stateWith(t, nil), nil)
	m, _ = press(m, "p")

	m, cmd := send(m, tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl | tea.ModShift})
	if cmd != nil {
		cmd()
	}
	if len(rt.Opened) != 0 || len(wm.Opened) != 0 {
		t.Errorf("ctrl+u opened something: runtime %v, window %v", rt.Opened, wm.Opened)
	}
	if q := query(m); !strings.Contains(q, "filter") {
		t.Errorf("query line = %q, want ctrl+u to have cleared it", q)
	}
}

// A target key and an action on a ctrl+alt chord fire on the message the
// terminal produces.
func TestCtrlAltKeysFire(t *testing.T) {
	raw := []revier.Project{{Name: "solo", Path: "/p/solo", Targets: []revier.Target{
		{Name: "home", Home: true, Runtime: &revier.Realization{
			Launch: []string{"x"}, Match: revier.Match{Title: "^session:solo$"}}},
		{Name: "editor", Key: "ctrl-alt-o", Window: &revier.Realization{
			Launch: []string{"code"}, Match: revier.Match{Class: "^code$"}}},
	}}}
	projects := core.Prepare(raw)
	wm := hosttest.New("wm")
	c := &core.Core{Runtime: hosttest.NewRuntime("rt"), Window: wm}
	actions := []config.Action{{Key: "ctrl-alt-y", Name: "sync", Run: []string{"true"}}}
	m := refreshed(t, c, projects, stateWith(t, nil), actions)

	if _, cmd := send(m, tea.KeyPressMsg{Code: 'o', Mod: tea.ModCtrl | tea.ModAlt}); cmd == nil {
		t.Error("ctrl+alt+o ran no target")
	} else if cmd(); len(wm.Opened) != 1 {
		t.Errorf("window host opened %d times, want the editor once", len(wm.Opened))
	}
	if _, cmd := send(m, tea.KeyPressMsg{Code: 'y', Mod: tea.ModCtrl | tea.ModAlt}); cmd == nil {
		t.Error("ctrl+alt+y ran no action")
	}
}

// An action that renders to nothing is refused, and the footer says so in
// words, not in a formatting verb that was handed no error.
func TestAnActionThatRunsNothingSaysSo(t *testing.T) {
	_, _, c, projects := world(t, 1)
	m := refreshed(t, c, projects, stateWith(t, nil), []config.Action{{Key: "ctrl-y", Name: "sync"}})
	m, cmd := send(m, tea.KeyPressMsg{Code: 'y', Mod: tea.ModCtrl})
	if cmd == nil {
		t.Fatal("ctrl+y ran no action")
	}
	f := footer(run(m, cmd))
	if !strings.Contains(f, `action "sync" runs nothing`) || strings.Contains(f, "%!") {
		t.Errorf("footer = %q, want the refusal in words and no formatting verb", f)
	}
}

// A letter is a filter character, never a shortcut. A project bound to a bare
// key would otherwise swallow it.
func TestABareLetterFiltersRatherThanRunningATarget(t *testing.T) {
	raw := []revier.Project{{
		Name: "solo", Path: "/p/solo",
		Targets: []revier.Target{
			{Name: "home", Home: true, Runtime: &revier.Realization{
				Launch: []string{"x"}, Match: revier.Match{Title: "^session:solo$"}}},
			{Name: "editor", Key: "o", Window: &revier.Realization{
				Launch: []string{"code"}, Match: revier.Match{Class: "^code$"}}},
		},
	}}
	projects := core.Prepare(raw)
	rt, wm := hosttest.NewRuntime("rt"), hosttest.New("wm")
	c := &core.Core{Runtime: rt, View: rt, Window: wm}
	m := refreshed(t, c, projects, stateWith(t, nil), nil)

	// The command a keystroke returns is the input's own cursor blink, so the
	// evidence is that no host was asked to open anything.
	m, cmd := press(m, "o")
	if cmd != nil {
		cmd()
	}
	if len(wm.Opened) != 0 || len(rt.Opened) != 0 {
		t.Fatalf("a bare letter opened something: window %d, runtime %d", len(wm.Opened), len(rt.Opened))
	}
	if body := drawn(m); !strings.Contains(body, "❯ o") {
		t.Errorf("'o' should have gone to the query line:\n%s", body)
	}
}

// A target key means the same target in every project, so a press on a
// project that does not declare it is a mistake worth naming. Doing nothing
// would look like the key was not bound at all.
func TestTargetKeyOnAProjectWithoutThatTargetSaysSo(t *testing.T) {
	raw := []revier.Project{
		{Name: "plain", Path: "/p/plain", Targets: []revier.Target{
			{Name: "home", Home: true, Runtime: &revier.Realization{
				Launch: []string{"x"}, Match: revier.Match{Title: "^session:plain$"}}},
		}},
		{Name: "webby", Path: "/p/webby", Targets: []revier.Target{
			{Name: "home", Home: true, Runtime: &revier.Realization{
				Launch: []string{"x"}, Match: revier.Match{Title: "^session:webby$"}}},
			{Name: "web", Key: "ctrl-shift-y", Window: &revier.Realization{
				Launch: []string{"chrome"}, Match: revier.Match{Class: "^chrome$"}}},
		}},
	}
	projects := core.Prepare(raw)
	c := &core.Core{Runtime: hosttest.NewRuntime("rt"), Window: hosttest.New("wm")}
	m := resize(refreshed(t, c, projects, stateWith(t, nil), nil), 120, 20)

	m, cmd := send(m, tea.KeyPressMsg{Code: 'y', Mod: tea.ModCtrl | tea.ModShift}) // "plain" is the first row
	if cmd != nil {
		t.Fatal("a target the project does not declare should run nothing")
	}
	if f := footer(m); !strings.Contains(f, "no web target") {
		t.Errorf("footer = %q, want it to name the missing target", f)
	}
}

// The surface opens on the project the working directory resolves to. Opening
// on an unrelated project makes the most likely target the one that needs
// scrolling to.
func TestTheSurfaceOpensOnTheStartingProject(t *testing.T) {
	_, _, c, projects := world(t, 6)
	m := tui.NewWithoutWaits(c, projects, stateWith(t, nil), configHome(), &config.Config{}, time.Second, theme.Default(), "project-04")
	m = survey(m)

	if row := selectedRow(t, m); !strings.Contains(row, "project-04") {
		t.Errorf("selected %q, want project-04", row)
	}
}

// After the first survey the user's selection wins: a refresh must not pull
// the cursor back to where the process started.
func TestTheStartingProjectDoesNotRecaptureTheCursor(t *testing.T) {
	_, _, c, projects := world(t, 6)
	m := tui.NewWithoutWaits(c, projects, stateWith(t, nil), configHome(), &config.Config{}, time.Second, theme.Default(), "project-04")
	m = survey(m)
	m, _ = press(m, "down")
	moved := selectedRow(t, m)

	m = survey(m)
	if row := selectedRow(t, m); row != moved {
		t.Errorf("selection = %q after a refresh, want %q", row, moved)
	}
}

// With no starting project from the working directory, the lookup - the
// focused window's project, which lists every host - answers after the first
// frame, and its answer places the cursor.
func TestTheLookedUpStartPlacesTheCursor(t *testing.T) {
	_, wm, c, projects := world(t, 6)
	wm.SetFocus(wm.Add("README.md", "code-project-04"))
	m := tui.NewWithoutWaits(c, projects, stateWith(t, nil), configHome(), &config.Config{}, time.Second, theme.Default(), "")

	m = run(m, m.LookupStart())
	if row := selectedRow(t, m); !strings.Contains(row, "project-04") {
		t.Errorf("selected %q before the survey, want project-04", row)
	}
	m = survey(m)
	if row := selectedRow(t, m); !strings.Contains(row, "project-04") {
		t.Errorf("selected %q after the survey, want project-04 still", row)
	}
}

// A user who moved before the lookup answered is somewhere already, and the
// answer leaves them there.
func TestTheLookedUpStartDoesNotMoveACursorTheUserMoved(t *testing.T) {
	_, wm, c, projects := world(t, 6)
	wm.SetFocus(wm.Add("README.md", "code-project-04"))
	m := tui.NewWithoutWaits(c, projects, stateWith(t, nil), configHome(), &config.Config{}, time.Second, theme.Default(), "")
	m, _ = press(m, "down")
	moved := selectedRow(t, m)

	m = run(m, m.LookupStart())
	if row := selectedRow(t, m); row != moved {
		t.Errorf("selected %q after the lookup, want %q where the user went", row, moved)
	}
}

// A starting project from the working directory needs no lookup.
func TestAStartFromTheDirectoryRunsNoLookup(t *testing.T) {
	_, _, c, projects := world(t, 6)
	m := tui.NewWithoutWaits(c, projects, stateWith(t, nil), configHome(), &config.Config{}, time.Second, theme.Default(), "project-02")
	if m.LookupStart() != nil {
		t.Error("a start from the directory still runs the lookup")
	}
}

// In the popup the focused window is the popup itself, so the project the
// popup was raised for stands and nothing is looked up.
func TestThePopupRunsNoLookup(t *testing.T) {
	_, _, c, projects := world(t, 6)
	m := tui.NewWithoutWaits(c, projects, stateWith(t, nil), configHome(), &config.Config{}, time.Second, theme.Default(), "").WithPopup()
	if m.LookupStart() != nil {
		t.Error("the popup runs the lookup")
	}
}

// In the popup, Esc on the list hides the window instead of exiting, nothing
// surveys while it is hidden, and the raise - the terminal's focus report -
// reads the project files again, surveys once, and the refresh goes on from
// there. A project written while the popup was hidden is on the raised one:
// every press used to load the files, and a popup that hides owes the same.
func TestEscHidesThePopupAndTheRaiseSurveysAgain(t *testing.T) {
	root := t.TempDir()
	t.Setenv("REVIER_CONFIG_HOME", root)
	_, wm, c, projects := world(t, 3)
	popup := wm.Add("revier", core.PopupClass)
	m := tui.NewWithoutWaits(c, projects, stateWith(t, nil), configHome(), &config.Config{}, time.Second, theme.Default(), "").WithPopup()
	m = survey(m)

	m, hide := press(m, "esc")
	if hide == nil {
		t.Fatal("esc returned no command")
	}
	m, cmd := deliver(m, hide)
	if cmd != nil || len(wm.Hidden) != 1 || wm.Hidden[0] != popup {
		t.Fatalf("after esc: cmd %v, hidden %v; want the popup hidden and no quit", cmd, wm.Hidden)
	}
	// The survey that was running answers: the chain ends there.
	m, cmd = update(m, m.Survey()())
	if schedules(m, cmd) {
		t.Error("a survey answered while hidden scheduled the next one")
	}
	if err := os.MkdirAll(config.ProjectsDir(root), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(config.ProjectsDir(root), "written-while-hidden.toml"), []byte("path = \"/p/written\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if m, cmd = update(m, tea.FocusMsg{}); cmd == nil {
		t.Fatal("the raise read nothing")
	}
	// The raise also asks what the agents said: the reload answers beside it.
	if m, cmd = deliver(m, cmd); cmd == nil {
		t.Fatal("the raise started no survey")
	}
	// The row is on the raised popup before the survey answers, as a row is
	// on the first frame: the survey is the slow part.
	if body := strings.Join(rows(m), "\n"); !strings.Contains(body, "written-while-hidden") {
		t.Errorf("the raised popup lists no project written while hidden before the survey:\n%s", body)
	}
	if m, cmd = deliver(m, cmd); cmd == nil {
		t.Error("the survey after the raise scheduled no refresh")
	}
	if body := strings.Join(rows(m), "\n"); !strings.Contains(body, "written-while-hidden") {
		t.Errorf("the raised popup lists no project written while hidden after the survey:\n%s", body)
	}
	if _, cmd = m.Update(tea.FocusMsg{}); cmd != nil {
		t.Error("a focus report while shown started a second chain")
	}
}

// A raise under the pointer puts a mouse report behind the terminal's focus
// report in the same read. It is the raise all the same: the files are read
// and the surveys resume. The messages are the ones bubbletea itself makes of
// those bytes, so its next version cannot change them unseen.
func TestAFocusReportWithAMouseReportBehindItIsTheRaise(t *testing.T) {
	read := readInput(t, strings.NewReader("\x1b[I\x1b[<35;10;10M"), "mouse report behind the focus report")

	t.Setenv("REVIER_CONFIG_HOME", t.TempDir())
	_, wm, c, projects := world(t, 3)
	wm.Add("revier", core.PopupClass)
	m := survey(tui.NewWithoutWaits(c, projects, stateWith(t, nil), configHome(), &config.Config{}, time.Second, theme.Default(), "").WithPopup())
	m, hide := press(m, "esc")
	m = run(m, hide)
	// The survey that was running answers: the chain ends there.
	m, cmd := update(m, m.Survey()())
	if schedules(m, cmd) {
		t.Fatal("a survey answered while hidden scheduled the next one")
	}

	var reload tea.Cmd
	for _, msg := range read {
		if m, cmd = update(m, msg); cmd != nil && reload == nil {
			reload = cmd
		}
	}
	if reload == nil {
		t.Fatalf("the raise read nothing; bubbletea handed over %#v", read)
	}
	if m, cmd = deliver(m, reload); cmd == nil {
		t.Fatal("the raise started no survey")
	}
	if _, cmd = deliver(m, cmd); cmd == nil {
		t.Error("the survey after the raise scheduled no refresh")
	}
}

// The working spinner redraws the surface every tick; hidden, nobody sees
// it, so it stops with the surveys, and the survey after the raise starts it
// again.
func TestTheSpinnerStopsWhileThePopupIsHidden(t *testing.T) {
	_, wm, c, projects := world(t, 3)
	wm.Add("revier", core.PopupClass)
	c.Probes[0].(*hosttest.FakeProbe).State.Status = revier.StatusWorking
	m := survey(tui.NewWithoutWaits(c, projects, stateWith(t, nil), configHome(), &config.Config{}, time.Second, theme.Default(), "").WithPopup())
	m, cmd := update(m, tui.Spin())
	if cmd == nil {
		t.Fatal("a working agent on a shown surface scheduled no spin")
	}

	m, hide := press(m, "esc")
	m = run(m, hide)
	if _, cmd := m.Update(tui.Spin()); cmd != nil {
		t.Error("the spinner went on while hidden")
	}
}

// Outside the popup Esc quits as it did, and a popup whose window cannot be
// hidden quits too, rather than staying on screen with a key that does
// nothing.
func TestEscQuitsWhereThePopupCannotHide(t *testing.T) {
	_, wm, c, projects := world(t, 3)
	m := tui.NewWithoutWaits(c, projects, stateWith(t, nil), configHome(), &config.Config{}, time.Second, theme.Default(), "")
	m = survey(m)
	if _, cmd := press(m, "esc"); cmd == nil || cmd() != (tea.QuitMsg{}) {
		t.Error("esc in a terminal of the user's own did not quit")
	}

	wm.Add("revier", core.PopupClass)
	wm.HideErr = fmt.Errorf("wctl: no such window")
	m = survey(tui.NewWithoutWaits(c, projects, stateWith(t, nil), configHome(), &config.Config{}, time.Second, theme.Default(), "").WithPopup())
	m, hide := press(m, "esc")
	if _, cmd := deliver(m, hide); cmd == nil || cmd() != (tea.QuitMsg{}) {
		t.Error("a hide that failed did not quit")
	}
}

// paneColumns is the detail pane's rendered width, its border included: from
// the border between list and pane to the end of the line.
func paneColumns(t *testing.T, m tui.Model) int {
	t.Helper()
	border := paneBorder(t, m)
	widest := 0
	for _, raw := range strings.Split(drawn(m), "\n") {
		if n := lipgloss.Width(strings.TrimRight(raw, " ")); n > widest {
			widest = n
		}
	}
	return widest - border
}

// Where the picker's preview wraps, the pane wraps: a path and an activity
// line are the fields worth reading whole, and an ellipsis cut exactly them.
func TestDetailPaneWrapsALongPathAndActivity(t *testing.T) {
	path := "/p/a-rather-long-directory-name-for-wrapping/and-another-deeply-nested-segment/checkout-with-a-long-name"
	c, projects := longWorld(t, path)
	m := resize(refreshed(t, c, projects, stateWith(t, nil), nil), 150, 40)

	if w := paneColumns(t, m); w*100 < 45*150 {
		t.Errorf("pane is %d of 150 columns, want at least 45%%", w)
	}
	body := pane(m)
	if strings.Contains(body, "…") {
		t.Errorf("pane cut a field with an ellipsis:\n%s", body)
	}
	// The agent's row is the one the pane keeps, so its lines carry the
	// kept mark.
	joined := strings.Join(strings.Fields(strings.ReplaceAll(body, theme.Default().Glyphs.Kept, "")), "")
	if !strings.Contains(joined, path) {
		t.Errorf("pane lost part of the path %s:\n%s", path, body)
	}
	if !strings.Contains(joined, strings.Join(strings.Fields(longActivity), "")) {
		t.Errorf("pane lost part of the activity line:\n%s", body)
	}
	// Continuation lines sit under the value, not under the label. pane trims
	// each line, so the indentation is read off the untrimmed one.
	for _, line := range lines(m) {
		_, right, ok := strings.Cut(line, "│")
		if !ok {
			continue
		}
		text := strings.TrimLeft(strings.ReplaceAll(right, theme.Default().Glyphs.Kept, " "), " ")
		if !strings.HasPrefix(text, "and-another") && !strings.HasPrefix(text, "wraps it") {
			continue
		}
		// One column is the pane's padding; the label column is wider.
		if indent := lipgloss.Width(right) - lipgloss.Width(text); indent <= 1 {
			t.Errorf("continuation %q starts at the label column", text)
		}
	}
	for i, line := range strings.Split(drawn(m), "\n") {
		if w := lipgloss.Width(line); w > 150 {
			t.Errorf("line %d is %d columns wide: %q", i, w, line)
		}
	}
}

// On a terminal too narrow for a pane the list does not wrap either: a long
// path leaves every row two lines high.
func TestANarrowListCutsRatherThanWrapping(t *testing.T) {
	c, projects := longWorld(t, "/p/"+strings.Repeat("deeply-nested/", 10)+"checkout")
	m := resize(refreshed(t, c, projects, stateWith(t, nil), nil), 76, 20)

	r := rows(m)
	if !strings.Contains(r[0], "long") || !strings.Contains(r[1], "/p/…/deeply") || !strings.Contains(r[2], "short") {
		t.Errorf("want the long row on two lines and the next project on the third:\n%s", drawn(m))
	}
	for i, line := range strings.Split(drawn(m), "\n") {
		if w := lipgloss.Width(line); w > 76 {
			t.Errorf("line %d is %d columns wide: %q", i, w, line)
		}
	}
	// The count stays: the state is what the row is for, and the path keeps
	// its column.
	if !strings.Contains(r[0], theme.Default().Glyphs.Working+" 1") {
		t.Errorf("first row = %q, want the count kept", r[0])
	}
}

// A project's agents are counted by state, the state closest to needing you
// nearest the edge, and a state with no agent is not shown.
func TestTheRowCountsItsAgentsByState(t *testing.T) {
	g := theme.Default().Glyphs
	for _, tc := range []struct {
		statuses []revier.Status
		want     []string // in order
		absent   []string
	}{
		{
			statuses: []revier.Status{revier.StatusUnknown, revier.StatusIdle, revier.StatusWorking, revier.StatusBlocked, revier.StatusIdle},
			want:     []string{g.Unknown + " 1", g.Idle + " 2", g.Working + " 1", g.NeedsYou + " 1"},
		},
		{
			statuses: []revier.Status{revier.StatusIdle, revier.StatusBlocked, revier.StatusIdle},
			want:     []string{g.Idle + " 2", g.NeedsYou + " 1"},
			absent:   []string{g.Working, g.Unknown},
		},
	} {
		row, _, _ := strings.Cut(rows(countedWorld(t, "/p/duo", tc.statuses))[0], "│")
		at := -1
		for _, w := range tc.want {
			i := strings.Index(row, w)
			if i <= at {
				t.Errorf("%v: row = %q, want %q after the counts before it", tc.statuses, row, w)
			}
			at = i
		}
		for _, a := range append(tc.absent, "task") {
			if strings.Contains(row, a) {
				t.Errorf("%v: row = %q, want no %q", tc.statuses, row, a)
			}
		}
	}
}

// Each state keeps its own slot, so a state's count sits in one column on
// every row, whether or not the states before it have agents.
func TestAStateCountKeepsItsColumn(t *testing.T) {
	g := theme.Default().Glyphs
	col := func(statuses []revier.Status) int {
		row := rows(countedWorld(t, "/p/duo", statuses))[0]
		i := strings.Index(row, g.Working+" 1")
		if i < 0 {
			t.Fatalf("row = %q, want the working count", row)
		}
		return lipgloss.Width(row[:i])
	}
	alone := col([]revier.Status{revier.StatusWorking})
	behind := col([]revier.Status{revier.StatusBlocked, revier.StatusWorking})
	if alone != behind {
		t.Errorf("working count at column %d alone and %d behind a needs-you count, want one column", alone, behind)
	}
}

// A row too narrow for every count keeps the worst state's count before it
// falls back to the glyph alone.
func TestANarrowRowKeepsTheWorstCount(t *testing.T) {
	g := theme.Default().Glyphs
	m := countedWorld(t, "/p/duo", []revier.Status{revier.StatusIdle, revier.StatusBlocked, revier.StatusWorking})
	for _, tc := range []struct {
		width int
		all   bool
	}{{44, true}, {43, false}} {
		row := rows(resize(m, tc.width, 20))[0]
		if !strings.Contains(row, g.NeedsYou+" 1") {
			t.Errorf("%d columns: row = %q, want the needs-you count", tc.width, row)
		}
		if got := strings.Contains(row, g.Working+" 1") && strings.Contains(row, g.Idle+" 1"); got != tc.all {
			t.Errorf("%d columns: row = %q, other counts shown = %v, want %v", tc.width, row, got, tc.all)
		}
	}
}

// A long path gives way to the counts: every state's count keeps its slot
// beside it, where the column shrank to the worst state alone and hid the
// other agents.
func TestEveryStatesCountFitsBesideALongPath(t *testing.T) {
	g := theme.Default().Glyphs
	m := countedWorld(t, "/p/"+strings.Repeat("deeply-nested/", 4)+"checkout",
		[]revier.Status{revier.StatusBlocked, revier.StatusWorking, revier.StatusIdle, revier.StatusUnknown})
	shown := resize(m, 130, 38)
	row := rows(shown)[0]
	head := ruleLine(shown)
	for _, count := range []string{g.NeedsYou + " 1", g.Working + " 1", g.Idle + " 1", g.Unknown + " 1"} {
		if !strings.Contains(row, count) {
			t.Errorf("row = %q, want %q in it", row, count)
		}
		if !strings.Contains(head, count) {
			t.Errorf("rule = %q, want the total %q on it", head, count)
		}
	}
	if path := rows(shown)[1]; !strings.Contains(path, "/p/…") || !strings.Contains(path, "/checkout") {
		t.Errorf("path line = %q, want the path cut between directories", path)
	}
}

// Colour on a row is for agent state: an open project's mark is plain, not
// the colour of an agent in a turn.
func TestAnOpenProjectsMarkIsNotAnAgentsColour(t *testing.T) {
	inColour(t)
	th := theme.Default()
	m := resize(countedWorld(t, "/p/duo", []revier.Status{revier.StatusIdle}), 130, 38)
	before, _, ok := strings.Cut(rows(m)[0], th.Glyphs.Running)
	if !ok {
		t.Fatalf("row = %q, want the open mark", rows(m)[0])
	}
	want, _, _ := strings.Cut(th.OnSelection(th.Open).Render("x"), "x")
	if got := before[strings.LastIndex(before, "\x1b["):]; got != want {
		t.Errorf("the open mark is drawn with %q, want the open colour %q", got, want)
	}
}

// An error of several lines - a project file with two mistakes - keeps the
// footer one line, so the frame stays the height of the terminal.
func TestAMultiLineErrorKeepsTheFooterOneLine(t *testing.T) {
	rt, _, c, projects := world(t, 2)
	m := resize(refreshed(t, c, projects, stateWith(t, nil), nil), 100, 20)
	height := len(strings.Split(drawn(m), "\n"))

	rt.InstancesErr = fmt.Errorf("kitty went away\nand took its socket with it")
	m = survey(m)
	if got := len(strings.Split(drawn(m), "\n")); got != height {
		t.Errorf("the surface is %d lines with the error, %d without:\n%s", got, height, drawn(m))
	}
	if f := footer(m); !strings.Contains(f, "kitty went away") {
		t.Errorf("footer = %q, want the error's first line", f)
	}
}

// The wheel over the list moves the selection, a row a notch, whether or not
// the terminal is wide enough for a pane.
func TestTheWheelMovesTheSelection(t *testing.T) {
	for _, width := range []int{80, 120} {
		_, _, c, projects := world(t, 12)
		m := resize(refreshed(t, c, projects, stateWith(t, nil), nil), width, 20)
		first := selectedRow(t, m)

		m = wheel(m, 5, tea.MouseWheelDown)
		if row := selectedRow(t, m); !strings.Contains(row, "project-00") {
			t.Errorf("%d columns: selected %q after a notch down, want project-00", width, row)
		}
		m = wheel(m, 5, tea.MouseWheelUp)
		if row := selectedRow(t, m); row != first {
			t.Errorf("%d columns: selected %q after a notch back up, want %q", width, row, first)
		}
	}
}

// The wheel over the pane scrolls the pane and leaves the selection alone; the
// next project starts at its own top.
func TestTheWheelOverThePaneScrollsThePane(t *testing.T) {
	// What overflows a fourteen-row terminal is a project with more targets
	// than the pane has rows.
	dir := t.TempDir()
	targets := func(name string) []revier.Target {
		out := []revier.Target{{Name: "home", Home: true, Runtime: &revier.Realization{
			Launch: []string{"x"}, Match: revier.Match{Title: "^session:" + name + "$"}}}}
		for i := range 12 {
			out = append(out, revier.Target{Name: revier.TargetName(fmt.Sprintf("t%02d", i)), Window: &revier.Realization{
				Launch: []string{"x"}, Match: revier.Match{Class: fmt.Sprintf("^t%02d-%s$", i, name)}}})
		}
		return out
	}
	projects := core.Prepare([]revier.Project{
		{Name: "first", Path: dir, Targets: targets("first")},
		{Name: "second", Path: dir, Targets: targets("second")},
	})
	c := &core.Core{Runtime: hosttest.NewRuntime("rt")}
	m := resize(refreshed(t, c, projects, stateWith(t, nil), nil), 120, 14)
	border := paneBorder(t, m)

	// One column left of the border is still the list.
	m = wheel(m, border-1, tea.MouseWheelDown)
	m = wheel(m, border-1, tea.MouseWheelUp)
	if top := strings.Split(pane(m), "\n")[0]; top != "Project  first edit alt+e" {
		t.Fatalf("pane top = %q, want the list to have taken the wheel", top)
	}

	m = wheel(m, border, tea.MouseWheelDown)
	if top := strings.Split(pane(m), "\n")[0]; top == "Project  first edit alt+e" {
		t.Errorf("the wheel over the pane did not scroll it:\n%s", pane(m))
	}
	if row := selectedRow(t, m); !strings.Contains(row, "first") {
		t.Errorf("selected %q, want the wheel over the pane to leave the selection on first", row)
	}
	m = survey(m)
	if top := strings.Split(pane(m), "\n")[0]; top == "Project  first edit alt+e" {
		t.Errorf("a refresh put the pane back at its top")
	}

	m, _ = press(m, "down")
	if top := strings.Split(pane(m), "\n")[0]; top != "Project  second edit alt+e" {
		t.Errorf("pane top = %q after moving to the next project, want its name", top)
	}
}

// topRow is the name of the first project row on screen, read off the
// rendered surface.
func topRow(t *testing.T, m tui.Model) string {
	t.Helper()
	for _, line := range rows(m) {
		if n := projectIn(line); n != "" {
			return n
		}
	}
	t.Fatalf("no project row on screen:\n%s", drawn(m))
	return ""
}

func projectIn(line string) string {
	for _, f := range strings.Fields(line) {
		if strings.HasPrefix(f, "project-") {
			return f
		}
	}
	return ""
}

// The list scrolls one row at a time. The component underneath pages, which
// replaced every row on screen at the page boundary and put the cursor back at
// the top; with ninety projects that is the normal way through the list.
func TestTheListScrollsByOneRowNotByAPage(t *testing.T) {
	_, _, c, projects := world(t, 12)
	m := resize(refreshed(t, c, projects, stateWith(t, nil), nil), 100, 14)

	order := map[string]int{}
	for i, line := range rows(m) {
		if n := projectIn(line); n != "" {
			order[n] = i
		}
	}
	if len(order) < 3 {
		t.Fatalf("only %d rows fit; the test needs a list taller than the screen", len(order))
	}

	seen := []string{topRow(t, m)}
	for i := range 10 {
		m, _ = press(m, "down")
		top := topRow(t, m)
		seen = append(seen, top)

		// The cursor must stay on screen, and the row it is on must be the
		// one the surface says is selected.
		if selectedRow(t, m) == "" {
			t.Fatalf("press %d: the cursor left the screen", i+1)
		}
	}

	// Consecutive presses may move the top row by one project or by none.
	// A page flip moves it by a screenful.
	full := projectOrder()
	for i := 1; i < len(seen); i++ {
		step := full[seen[i]] - full[seen[i-1]]
		if step < 0 || step > 1 {
			t.Errorf("press %d moved the top row from %s to %s, %d places: the list paged",
				i, seen[i-1], seen[i], step)
		}
	}
	if full[seen[len(seen)-1]] == 0 {
		t.Error("after ten presses the top row never moved; the test proved nothing")
	}
}

// projectOrder is the place of every project in world's list: project-11 has
// the agent that is blocked and leads, the rest follow in config order.
func projectOrder() map[string]int {
	out := map[string]int{"project-11": 0}
	for i := range 11 {
		out[fmt.Sprintf("project-%02d", i)] = i + 1
	}
	return out
}

// visibleProjects is every project row wholly on the screen, in the order
// the list shows them: the names alone, without the mark, the path line or
// the counts. A name whose path line is cut off at the bottom is not counted.
func visibleProjects(m tui.Model) []string {
	var list []string
	body := rows(m)
	if len(body) > 0 {
		// The footer is the last line rows keeps, and it names a project
		// while it carries a question or a failure.
		body = body[:len(body)-1]
	}
	for _, line := range body {
		// The detail pane names the project it holds, so only what is left
		// of the border is the list.
		left, _, _ := strings.Cut(line, "│")
		list = append(list, left)
	}
	var out []string
	for i, line := range list {
		for _, f := range strings.Fields(line) {
			if strings.HasPrefix(f, "project-") && i+1 < len(list) && strings.Contains(list[i+1], "/p/"+f) {
				out = append(out, f)
			}
		}
	}
	return out
}

// The surface opens on the starting project with the rows that sort above it
// in view: the list puts the projects that need the user first, so a start
// near the bottom drawn on the last line alone says nothing about what else
// is waiting.
func TestTheStartingProjectOpensWithTheRowsAboveItInView(t *testing.T) {
	_, _, c, projects := world(t, 60)
	m := resize(tui.NewWithoutWaits(c, projects, stateWith(t, nil), configHome(), &config.Config{}, time.Second, theme.Default(), "project-40"), 120, 60)
	m = survey(m)

	rows := visibleProjects(m)
	if len(rows) == 0 {
		t.Fatalf("no project rows on the screen:\n%s", drawn(m))
	}
	// project-59 holds the agent that needs the user, so it sorts first and
	// every other project keeps its file order under it: ten rows above
	// project-40 is project-30.
	if rows[0] != "project-30" {
		t.Errorf("first row = %q, want project-30, ten rows above the start:\n%s", rows[0], drawn(m))
	}
	if row := selectedRow(t, m); !strings.Contains(row, "project-40") {
		t.Errorf("selected %q, want project-40", row)
	}
}

// The lookup's answer, which arrives after the first frame, is placed the
// same way: it is the same start, found later. Here it is the last project,
// as no window is focused.
func TestTheLookedUpStartOpensWithTheRowsAboveItInView(t *testing.T) {
	_, _, c, projects := world(t, 60)
	root := t.TempDir()
	if err := (&state.State{Current: "project-40"}).Save(root); err != nil {
		t.Fatal(err)
	}
	c.Ledger = ledger.File{Root: root}
	m := resize(tui.NewWithoutWaits(c, projects, root, configHome(), &config.Config{}, time.Second, theme.Default(), ""), 120, 60)
	m = survey(m)

	m = run(m, m.LookupStart())
	if rows := visibleProjects(m); len(rows) == 0 || rows[0] != "project-30" {
		t.Errorf("first row = %v, want project-30, ten rows above the start:\n%s", rows, drawn(m))
	}
}

// A screen with no room for the rows above the start keeps the start itself:
// it is the last row in view, with as many of the others as fit.
func TestASmallScreenPutsTheStartingProjectOnTheLastRow(t *testing.T) {
	_, _, c, projects := world(t, 120)
	m := resize(tui.NewWithoutWaits(c, projects, stateWith(t, nil), configHome(), &config.Config{}, time.Second, theme.Default(), "project-40"), 120, 16)
	m = survey(m)

	rows := visibleProjects(m)
	if len(rows) < 2 {
		t.Fatalf("want more than the starting project on the screen, got %v:\n%s", rows, drawn(m))
	}
	if last := rows[len(rows)-1]; last != "project-40" {
		t.Errorf("last row = %q, want the start project-40 on it:\n%s", last, drawn(m))
	}
}

// The list scrolls by whole rows: on a body of either height, after End and
// after a start far down the list, the first line of the list is a project's
// name, never a path line whose name is scrolled out of view.
func TestTheListScrollsByWholeRows(t *testing.T) {
	_, _, c, projects := world(t, 40)
	for _, height := range []int{15, 16} {
		m := resize(tui.NewWithoutWaits(c, projects, stateWith(t, nil), configHome(), &config.Config{}, time.Second, theme.Default(), "project-38"), 120, height)
		m = survey(m)
		started := rows(m)[0]
		m, _ = press(m, "end")
		ended := rows(m)[0]
		for when, first := range map[string]string{"at the start": started, "after End": ended} {
			if left, _, _ := strings.Cut(first, "│"); strings.Contains(left, "/p/") || !strings.Contains(left, "project-") {
				t.Errorf("height %d, %s: first list line = %q, want a project's name:\n%s", height, when, left, drawn(m))
			}
		}
	}
}

// A project file that did not parse has no path: its pane leaves the Path row
// out rather than show the label over the reason, which would read as the
// path.
func TestAnUnparsedProjectsPaneHasNoPathRow(t *testing.T) {
	_, _, c, projects := world(t, 1)
	projects = append(projects, core.Project{Project: revier.Project{Name: "broken"},
		Invalid: errors.New("/cfg/projects/broken.toml: toml: line 3: expected '.' or ']'")})
	m := resize(refreshed(t, c, projects, stateWith(t, nil), nil), 150, 30)
	m = typeInto(m, "broken")

	body := pane(m)
	if !strings.Contains(body, "invalid") || !strings.Contains(body, "toml: line 3") {
		t.Fatalf("pane = %q, want the project's status and reason", body)
	}
	for _, line := range strings.Split(body, "\n") {
		if strings.HasPrefix(line, "Path") {
			t.Errorf("pane line %q, want no Path row:\n%s", line, body)
		}
	}
}

// The reason a file did not load writes its path from ~, as every other path
// of the pane is written.
func TestAnUnparsedProjectsReasonWritesItsPathFromTheHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	_, _, c, projects := world(t, 1)
	projects = append(projects, core.Project{Project: revier.Project{Name: "broken"},
		Invalid: errors.New(home + "/cfg/broken.toml: toml: line 3")})
	m := resize(refreshed(t, c, projects, stateWith(t, nil), nil), 150, 30)
	m = typeInto(m, "broken")

	if body := pane(m); !strings.Contains(body, "~/cfg/broken.toml") || strings.Contains(body, home) {
		t.Errorf("pane = %q, want the file's path from ~", body)
	}
}

// The placement is spent on the frame that made it and never held over: a
// refresh that finds no row for the query cannot put the cursor on the
// starting project, so the frame that has rows again scrolls by the least
// that keeps the cursor in view, as every other scroll does.
func TestARefreshUnderAQueryThatMatchesNothingDoesNotPlaceTheListLater(t *testing.T) {
	_, _, c, projects := world(t, 60)
	m := resize(tui.NewWithoutWaits(c, projects, stateWith(t, nil), configHome(), &config.Config{}, time.Second, theme.Default(), "project-40"), 120, 60)
	m = survey(m)

	for range 3 {
		m, _ = press(m, "down")
	}
	before := visibleProjects(m)
	if len(before) == 0 || before[0] != "project-30" {
		t.Fatalf("first row = %v, want project-30 before the query:\n%s", before, drawn(m))
	}

	for _, r := range "zzzz" {
		m, _ = press(m, string(r))
	}
	if got := visibleProjects(m); len(got) != 0 {
		t.Fatalf("rows = %v, want the query to match nothing", got)
	}
	m = survey(m)
	m, _ = press(m, "esc")

	// The least scroll that reaches the cursor again, so its row is the last
	// one in view. A placement held over from the refresh would have put ten
	// rows above it instead, with project-33 on the first.
	got := visibleProjects(m)
	if len(got) == 0 || got[len(got)-1] != "project-43" {
		t.Errorf("rows = %v, want project-43 on the last of them:\n%s", got, drawn(m))
	}
	if len(got) > 0 && got[0] == "project-33" {
		t.Errorf("the list was placed around the cursor, not followed to it:\n%s", drawn(m))
	}
	if row := selectedRow(t, m); !strings.Contains(row, "project-43") {
		t.Errorf("selected %q, want project-43, the row the cursor was on", row)
	}
}

// reads is an input that hands over one chunk a read, as a terminal's input
// arrives in reads of its own.
type reads []string

func (r *reads) Read(p []byte) (int, error) {
	if len(*r) == 0 {
		return 0, io.EOF
	}
	n := copy(p, (*r)[0])
	if (*r)[0] = (*r)[0][n:]; (*r)[0] == "" {
		*r = (*r)[1:]
	}
	return n, nil
}

// A burst of pointer motion fills a read of the input, and a report the read
// cuts ends one read and starts the next. It is a report all the same, and no
// key: the filter stays empty. The messages are the ones bubbletea itself
// makes of those reads, so its next version cannot change them unseen. The
// same text pasted is the user's.
func TestAMouseReportCutByAReadTypesNothing(t *testing.T) {
	_, _, c, projects := world(t, 3)
	m := resize(refreshed(t, c, projects, stateWith(t, nil), nil), 150, 30)
	empty := query(m)

	for _, tail := range []string{"<35;31;40M", "<35;107;28M", "<0;12;7m"} {
		read := readInput(t, &reads{"\x1b[", tail}, fmt.Sprintf("mouse report out of %q cut after its first two bytes", tail))
		for _, msg := range read {
			m, _ = update(m, msg)
		}
	}
	if got := query(m); got != empty {
		t.Errorf("query = %q, want it empty as before (%q):\n%s", got, empty, drawn(m))
	}

	m, _ = update(m, tea.PasteMsg{Content: "<35;31;40M"})
	if got := query(m); !strings.Contains(got, "<35;31;40M") {
		t.Errorf("query = %q, want the pasted text in it", got)
	}
}

// The Linux console sends F1 to F5 as ESC [ [ and a letter from A to E. They
// are no key of the surface, so they type nothing, and a letter typed after
// them is typed. The messages are the ones bubbletea itself makes of the input.
func TestAConsoleFunctionKeyTypesNothing(t *testing.T) {
	_, _, c, projects := world(t, 3)
	m := resize(refreshed(t, c, projects, stateWith(t, nil), nil), 150, 30)

	read := readInput(t, &reads{"\x1b[[A", "\x1b[[E", "B", "\x1b[<35;1;1M"}, "console function keys")
	for _, msg := range read {
		m, _ = update(m, msg)
	}
	if got := query(m); !strings.Contains(got, "❯ B ") {
		t.Errorf("query = %q, want only the B typed after the function keys", got)
	}
}

// Model is copied on every message, and past 64 KB each copy is a heap
// allocation rather than a copy on the stack: one message allocated 28 MB
// before the large screens were held by pointer. A field that grows it past
// the limit is held by pointer too.
func TestModelIsSmallEnoughToCopyOnTheStack(t *testing.T) {
	if size := unsafe.Sizeof(tui.Model{}); size >= 64<<10 {
		t.Errorf("Model is %d bytes, want under 64 KB: hold the large field by pointer", size)
	}
}

// schedules reports whether a command the model returned, run, has the model
// ask for more, such as the next survey. The state record a survey writes
// asks for nothing.
func schedules(m tui.Model, cmd tea.Cmd) bool {
	if cmd == nil {
		return false
	}
	_, next := deliver(m, cmd)
	return next != nil
}
