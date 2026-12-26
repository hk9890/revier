package tui_test

import (
	"errors"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"

	"github.com/hk9890/revier/internal/checkout"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/theme"
	"github.com/hk9890/revier/internal/tui"
	"github.com/hk9890/revier/pkg/revier"
)

// A path line under a project stops a column short of the pane's border, as
// the counts over it do: a path to the border ran into it.
func TestAPathLineStopsShortOfThePane(t *testing.T) {
	c, projects := longWorld(t, "/home/u/dev/github/revier/.claude/worktrees/tui-fixes-lookmax/hako-private/r4a/a-very-long-checkout-directory-name-for-the-path-line")
	m := resize(refreshed(t, c, projects, emptyState(t)), 120, 40)
	path := strings.Split(listColumn(m), "\n")[1]
	if !strings.Contains(path, "…") || !strings.HasSuffix(path, " ") {
		t.Errorf("path line = %q, want it cut and a blank before the border", path)
	}
}

// A row whose agent waits for you shows its whole name, with the count by
// the pane's border: the slots of the states it has no agent in are the
// name's, and a name cut beside empty slots read as room wasted.
func TestANameTakesTheSlotsItsRowLeavesEmpty(t *testing.T) {
	name := "a-project-name-of-forty-characters-long"
	c, projects := longNamedWorld(t)
	projects[0].Name = revier.ProjectName(name)
	m := resize(refreshed(t, c, projects, emptyState(t)), 120, 40)
	row := rows(m)[0]
	if !strings.Contains(row, name) {
		t.Errorf("row = %q, want the whole name", row)
	}
	count := column(row, theme.Default().Glyphs.NeedsYou+" 1")
	if gap := column(row, "│") - count - lipgloss.Width(theme.Default().Glyphs.NeedsYou+" 1"); count < 0 || gap > 2 {
		t.Errorf("row = %q, want the count by the border, not %d columns short of it", row, gap)
	}
}

// On a narrow terminal the burger stands at the right edge with blanks
// before it: a separator padded out to reach it read as a cut.
func TestTheBurgerStandsAtTheRightEdge(t *testing.T) {
	_, _, c, projects := world(t, 2)
	for _, width := range []int{40, 60, 80} {
		m := resize(refreshed(t, c, projects, emptyState(t)), width, 20)
		bar := strings.TrimRight(barLine(m), " ")
		if !strings.HasSuffix(bar, "≡") || strings.Contains(bar, "  ·") || strings.Contains(bar, "· ≡") {
			t.Errorf("at %d columns bar = %q, want the burger alone at its end", width, bar)
		}
		if end := lipgloss.Width(bar); end < width-2 {
			t.Errorf("at %d columns bar = %q ends at %d, want the burger at the right edge", width, bar, end)
		}
	}
}

// A project with nothing open offers no del, which would only say so, and
// offers alt+del, which deletes its file.
func TestAProjectWithNothingOpenOffersNoClose(t *testing.T) {
	_, _, c, projects := world(t, 2)
	inFiles(projects)
	m := resize(refreshed(t, c, projects, emptyState(t)), 150, 30)
	m = typeInto(m, "project-00")
	if f := footer(m); strings.Contains(f, "del close") || !strings.Contains(f, "alt+del delete") {
		t.Errorf("footer = %q, want alt+del and no del", f)
	}
	m = typeInto(clearField(m), "project-01")
	if f := footer(m); !strings.Contains(f, "del close") {
		t.Errorf("footer = %q on an open project, want del", f)
	}
}

// The reason a project file did not load stands in the pane's value column,
// under the values of the rows over it.
func TestTheLoadErrorStandsInTheValueColumn(t *testing.T) {
	_, _, c, projects := world(t, 1)
	projects = append(projects, core.Project{Project: revier.Project{Name: "broken"},
		Invalid: errors.New("/cfg/projects/broken.toml: toml: line 3: expected '.' or ']' and a long reason after it")})
	m := resize(refreshed(t, c, projects, emptyState(t)), 120, 40)
	m = typeInto(m, "broken")
	value, reasons := -1, 0
	for _, line := range lines(m) {
		_, right, ok := strings.Cut(line, "│")
		switch {
		case !ok:
		case strings.Contains(right, "invalid"):
			value = column(right, "invalid")
		case strings.Contains(right, "toml") || strings.Contains(right, "reason"):
			reasons++
			if got := len(right) - len(strings.TrimLeft(right, " ")); got != value {
				t.Errorf("reason line %q starts at %d, want the value column %d", right, got, value)
			}
		}
	}
	if value < 0 || reasons == 0 {
		t.Fatalf("no Status row or reason in the pane:\n%s", screen(m))
	}
}

// The filter screen's values stand right under the expression, so a short
// terminal shows a row of them, and an expression typed that does not
// parse is said over them.
func TestTheFilterScreensValuesShowOnAShortTerminal(t *testing.T) {
	m, _ := taggedWorld(t, "")
	m = resize(filterScreen(m), 40, 10)
	if !strings.Contains(screen(m), "[ ] private") {
		t.Errorf("no value row on a short terminal:\n%s", screen(m))
	}
	m, _ = press(m, "alt+e")
	m = resize(typeInto(m, "type="), 40, 30)
	s := screen(m)
	if heading, problem := strings.Index(s, "type is"), strings.Index(s, "^"); problem < 0 || heading < problem {
		t.Errorf("the problem is not said over the values:\n%s", s)
	}
}

// What the pane says of a missing directory and of its clone explains the
// path, so it stands in the path's column and not among the labels, on each line
// it takes.
func TestTheNotesOnAMissingDirectoryStandInTheValueColumn(t *testing.T) {
	projects, _ := onDisk(t, []string{"cloneable", "paged", "stuck"},
		map[string]string{"cloneable": "/nowhere/a", "paged": "/nowhere/p", "stuck": "/nowhere/s"},
		map[string]string{"cloneable": "/srv/git/a.git", "paged": "https://github.com/o/r/tree/main/paged"})
	rt := hosttest.NewRuntime("rt")
	m := resize(refreshed(t, &core.Core{Runtime: rt, View: rt}, projects, emptyState(t)), 120, 40)
	failed, _ := m.Cloned(projects[0], &checkout.CloneError{Project: "cloneable", Reason: "fatal: repository '/srv/git/a.git' does not exist, and a reason too long for one line"})
	for name, tc := range map[string]struct {
		on    tui.Model
		notes []string
	}{
		"to clone":     {m, []string{"Directory is not", "Enter: clone and open"}},
		"clone failed": {failed, []string{"Directory is not", "Clone failed:", "a.git' does not exist", "Enter: clone again"}},
		"no clone URL": {downs(m, 1), []string{"Directory is not", "git_url:"}},
		"no git_url":   {downs(m, 2), []string{"Directory is not", "No git_url"}},
	} {
		value, _ := paneCell(t, tc.on, "/nowhere")
		for _, note := range tc.notes {
			if x, _ := paneCell(t, tc.on, note); x != value {
				t.Errorf("%s: %q starts at %d, want the column of the path %d", name, note, x, value)
			}
		}
	}
}

// The sentence for an agents query that matches nothing starts under the query's
// mark, where every line of the pane starts.
func TestNoAgentMatchesStandsUnderTheQuery(t *testing.T) {
	m, _, _ := listedSurface(t, 120, 40, listed{project: "alpha", status: revier.StatusIdle, on: "one"})
	m, _ = press(m, "tab")
	m = typeInto(m, "zzz")
	mark, _ := paneCell(t, m, "❯ zzz")
	if said, _ := paneCell(t, m, "No agent matches"); said != mark {
		t.Errorf("the sentence starts at %d, want the column of the query's mark %d", said, mark)
	}
}
