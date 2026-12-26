package tui_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/theme"
	"github.com/hk9890/revier/internal/tui"
	"github.com/hk9890/revier/pkg/revier"
)

// openWorld is world with the named projects' workspaces running too, and the
// surface over it. The rows are the last project, which needs the user, then
// the open ones, then the stopped ones, each group in file order.
func openWorld(t *testing.T, n int, open ...string) (*hosttest.FakeRuntime, tui.Model, map[string]revier.TargetRef) {
	t.Helper()
	rt, _, c, projects := world(t, n)
	refs := map[string]revier.TargetRef{}
	for _, name := range open {
		refs[name] = rt.Add("session:"+name, "kitty")
	}
	return rt, resize(refreshed(t, c, projects, emptyState(t)), 150, 30), refs
}

// A project that closes goes down among the stopped rows, and the cursor
// stays where it was: on the row that moved up into its place.
func TestAClosedProjectLeavesTheCursorOnTheRowThatTookItsPlace(t *testing.T) {
	rt, m, refs := openWorld(t, 4, "project-00", "project-01")

	m, _ = press(m, "down")
	wantSelected(t, m, "project-00", "the first open row under the one that needs the user")

	rt.Remove(refs["project-00"])
	m = survey(m)
	wantSelected(t, m, "project-01", "the row that took project-00's place")
}

// The last open project has no open row under it, so the row that takes its
// place is a stopped one.
func TestTheLastOpenProjectClosedLeavesTheCursorInItsPlace(t *testing.T) {
	rt, m, refs := openWorld(t, 4, "project-01")

	m, _ = press(m, "down")
	wantSelected(t, m, "project-01", "the open row under the one that needs the user")

	rt.Remove(refs["project-01"])
	m = survey(m)
	wantSelected(t, m, "project-00", "the first stopped row, now in project-01's place")
}

// A project that stays open keeps the cursor when its row moves: one that no
// longer needs the user goes down among the open ones, and the cursor with it.
func TestTheCursorFollowsAnOpenProjectThatNoLongerNeedsTheUser(t *testing.T) {
	rt, m, _ := openWorld(t, 4, "project-00")
	wantSelected(t, m, "project-03", "the row that needs the user")

	rt.Retitle("1", "zsh")
	m = survey(m)
	// A row is two lines, and the pane beside the rows names project-03 too:
	// the second row's name is the third line, left of the pane.
	second := ""
	if got := rows(m); len(got) > 2 {
		second, _, _ = strings.Cut(got[2], "│")
	}
	if !strings.Contains(second, "project-03") {
		t.Fatalf("second row = %q, want project-03 under project-00 once its agent is gone", second)
	}
	wantSelected(t, m, "project-03", "it is still open")
}

// A host that could not list has not said its projects closed: the cursor stays
// on its project, in the pane too, and is still on it when the host answers
// again.
func TestAHostThatCannotListDoesNotTakeTheCursorOffItsProject(t *testing.T) {
	rt, m, _ := openWorld(t, 4, "project-00", "project-01")

	m, _ = press(m, "down")
	m, _ = press(m, "down")
	wantSelected(t, m, "project-01", "the second open row")
	inPane, _ := press(m, "alt+t")

	rt.SetInstancesErr(errors.New("socket timed out"))
	m = survey(m)
	wantSelected(t, m, "project-01", "its host has not said it closed")
	if paneCursor(survey(inPane)) == "" {
		t.Errorf("the pane cursor went back to the list, want it kept on a target of project-01")
	}

	rt.SetInstancesErr(nil)
	m = survey(m)
	wantSelected(t, m, "project-01", "it is open, as it was")
}

// A stopped project was never closed under the cursor, so the cursor follows
// it when a project opening above moves its row.
func TestTheCursorFollowsAStoppedProjectWhenRowsMove(t *testing.T) {
	rt, m, _ := openWorld(t, 5, "project-00")

	for range 3 {
		m, _ = press(m, "down")
	}
	wantSelected(t, m, "project-02", "the second stopped row")

	rt.Add("session:project-03", "kitty")
	m = survey(m)
	wantSelected(t, m, "project-02", "it did not close, its row moved down")
}

// The pane's cursor was on a row of the project that closed, and the pane now
// shows another project: the cursor is back in the list, on no pane row.
func TestAClosedProjectTakesThePaneCursorBackToTheList(t *testing.T) {
	rt, m, refs := openWorld(t, 4, "project-00", "project-01")

	m, _ = press(m, "down")
	m, _ = press(m, "alt+t")
	if paneCursor(m) == "" {
		t.Fatalf("alt+t put the cursor on no target:\n%s", drawn(m))
	}

	rt.Remove(refs["project-00"])
	m = survey(m)
	wantSelected(t, m, "project-01", "the row that took project-00's place")
	if row := paneCursor(m); row != "" {
		t.Errorf("pane cursor = %q, want none: the project it was in closed", row)
	}
}

// A survey that moves the cursor's row up out of view, as an agent that
// starts to wait for the user sorts its project up, places the list around
// the row as the start does: the rows above it stay in view, and the row is
// not pushed to the top line.
func TestARowASurveyMovedOutOfViewKeepsTheRowsAboveIt(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	c := &core.Core{Runtime: rt, View: rt, Probes: []revier.AgentProbe{&hosttest.FakeProbe{
		Harness: "claude", Marker: "claude",
		State: revier.AgentState{Harness: "claude", Status: revier.StatusBlocked, Activity: "needs a decision"},
	}}}
	var raw []revier.Project
	for i := range 40 {
		name := revier.ProjectName(fmt.Sprintf("project-%02d", i))
		raw = append(raw, revier.Project{Name: name, Path: "/p/" + string(name), Targets: []revier.Target{
			{Name: "home", Home: true, Runtime: &revier.Realization{
				Name: "session:" + string(name), Launch: []string{"x"}, Match: revier.Match{Title: "^session:" + string(name) + "$"}}},
		}})
	}
	open := func(name string) {
		rt.Add("session:"+name, "kitty", revier.Panel{ID: "1", Kind: revier.PanelTool, Title: "claude"})
	}
	for i := range 10 {
		open(fmt.Sprintf("project-%02d", i))
	}
	m := resize(refreshed(t, c, hosttest.Prepare(raw), emptyState(t)), 160, 30)
	m, _ = press(m, "end")
	wantSelected(t, m, "project-39", "the last row")

	open("project-39")
	m = survey(m)
	wantSelected(t, m, "project-39", "the cursor keeps its project")
	var listed []string
	for _, row := range rows(m) {
		list, _, _ := strings.Cut(row, "│")
		if strings.Contains(list, "project-") {
			listed = append(listed, list)
		}
	}
	if len(listed) == 0 || strings.Contains(listed[0], "project-39") {
		t.Errorf("rows in view %q, want rows above the selected one", listed)
	}
}

// A terminal that shrinks scrolls the list to keep the cursor in view. Once it
// grows again, the projects above come back: nobody scrolled them away.
func TestTheRowsAboveComeBackWhenTheTerminalGrows(t *testing.T) {
	_, m, _ := openWorld(t, 30, "project-01", "project-02", "project-03", "project-04", "project-05")
	m = downs(resize(m, 140, 40), 5)
	first, on := rows(m)[0], selectedRow(t, m)
	small := resize(m, 40, 12)
	if got := selectedRow(t, small); !strings.Contains(got, "project-05") {
		t.Fatalf("cursor on %q in the small terminal, want project-05 in view", got)
	}
	m = resize(small, 140, 40)
	if got := rows(m)[0]; got != first {
		t.Errorf("first row = %q after the terminal grew, want %q", got, first)
	}
	if got := selectedRow(t, m); got != on {
		t.Errorf("cursor on %q after the terminal grew, want %q", got, on)
	}
}

// The agent list comes back the same way, also when the terminal grows while a
// screen stands over it.
func TestTheAgentsAboveComeBackWhenTheTerminalGrows(t *testing.T) {
	var agents []listed
	for i := range 30 {
		agents = append(agents, listed{project: "beta", status: revier.StatusIdle, on: fmt.Sprintf("job %02d", i)})
	}
	m, _, _ := listedWorld(t, 140, 40, agents...)
	m, _ = press(m, "home")
	m = downs(m, 7)
	first := listedRows(m)[0]
	small := resize(m, 40, 12)
	if got := listedRows(resize(small, 140, 40)); len(got) == 0 || got[0] != first {
		t.Errorf("rows = %q after the terminal grew, want %q first", got, first)
	}
	over, _ := press(small, "alt+h")
	back, _ := press(resize(over, 140, 40), "esc")
	if got := listedRows(back); len(got) == 0 || got[0] != first {
		t.Errorf("rows = %q after the terminal grew under the help, want %q first", got, first)
	}
}

// A project typed by its name is the one Enter opens, though an open project
// that holds the letters apart stands above it: also when the name was typed
// before the first survey said which are open.
func TestATypedNameSelectsItsProject(t *testing.T) {
	const apart = "observability-platform-metrics-and-tracing-collector"
	rt, c, projects := named(t, "ledger", apart)
	checkedOut(t, projects)
	rt.Add("session:"+apart, "kitty")
	m := resize(refreshed(t, c, projects, emptyState(t)), 150, 30)
	early := tui.NewWithoutWaits(c, projects, emptyState(t), configHome(), &config.Config{}, time.Second, theme.Default(), apart).StaticCursors()
	early = survey(typeInto(resize(early, 150, 30), "ledger"))
	for when, m := range map[string]tui.Model{"after": typeInto(m, "ledger"), "before": early} {
		if got := namedOrder(m, apart, "ledger")[0]; got != apart {
			t.Fatalf("typed %s the first survey: first row = %q, want the open project first", when, got)
		}
		wantSelected(t, m, "ledger", "typed "+when+" the first survey")
		_, cmd := press(m, "enter")
		runAll(cmd)
		if n := len(rt.Opened); n == 0 || rt.Opened[n-1].Name != "session:ledger" {
			t.Errorf("typed %s the first survey: Enter opened %v, want ledger", when, rt.Opened)
		}
	}
}

// The whole name wins over a longer one that holds it, though that project is
// open and stands above. A part of both names goes to the first of them.
func TestAnExactNameWinsOverALongerOne(t *testing.T) {
	rt, c, projects := named(t, "shop", "shop-api")
	rt.Add("session:shop-api", "kitty")
	m := typeInto(resize(refreshed(t, c, projects, emptyState(t)), 150, 30), "sho")
	wantSelected(t, m, "shop-api", "typed a part of both names")
	m = typeInto(m, "p")
	if got := selectedRow(t, m); strings.Contains(got, "shop-api") {
		t.Errorf("selected %q for shop, want the project of that name", got)
	}
}

// A terminal that grows shows the rows it gained above the ones it had, and
// hides none: in one step or line by line, as under a mouse drag, and at the end
// of the list. Back at a size it had, it shows the rows it showed there, however
// often it changes.
func TestAGrowingTerminalKeepsTheRowsItHad(t *testing.T) {
	_, m, _ := openWorld(t, 90)
	m = downs(resize(m, 140, 40), 60)
	for range 14 {
		m, _ = press(m, "up")
	}
	was := listedOrderOf(m)
	ended := func(got []string) bool { return len(got) >= len(was) && slices.Equal(got[len(got)-len(was):], was) }

	if got := listedOrderOf(resize(m, 140, 42)); len(got) != len(was)+1 || !ended(got) {
		t.Errorf("rows = %q after two lines more, want one row more over %q", got, was)
	}
	dragged := m
	for h := 41; h <= 60; h++ {
		dragged = resize(dragged, 140, h)
	}
	if got := listedOrderOf(dragged); len(got) != len(was)+10 || !ended(got) {
		t.Errorf("rows = %q after a drag of 20 lines, want ten rows more over %q", got, was)
	}
	cycled := m
	for range 5 {
		cycled = resize(resize(resize(cycled, 140, 30), 140, 12), 140, 40)
	}
	if got := listedOrderOf(cycled); !slices.Equal(got, was) {
		t.Errorf("rows = %q back at the first size, want %q", got, was)
	}
	logs, _ := press(m, "alt+l")
	logs, _ = press(resize(logs, 140, 60), "esc")
	if got := listedOrderOf(logs); !ended(got) || len(got) != len(was)+10 {
		t.Errorf("rows = %q after a growth under the logs, want ten rows more over %q", got, was)
	}
	wider, _ := press(m, "alt+l")
	wider, _ = press(resize(resize(wider, 141, 20), 141, 40), "esc")
	if got := listedOrderOf(wider); !slices.Equal(got, was) {
		t.Errorf("rows = %q after the logs were narrower for a time, want %q", got, was)
	}

	m, _ = press(m, "end")
	for range 14 {
		m, _ = press(m, "up")
	}
	last := listedOrderOf(m)
	if got := listedOrderOf(resize(m, 140, 50)); len(got) != len(last)+5 || got[len(got)-1] != last[len(last)-1] {
		t.Errorf("rows = %q at the end of the list with ten lines more, want five rows more over %q", got, last)
	}
}

// The list opened on a project far down stands still as the terminal is resized
// for the first time.
func TestTheFirstResizeKeepsTheRowsOfTheStart(t *testing.T) {
	_, _, c, projects := world(t, 90)
	m := resize(tui.NewWithoutWaits(c, projects, emptyState(t), configHome(), &config.Config{}, time.Second, theme.Default(), "project-60"), 140, 40)
	for when, m := range map[string]tui.Model{"before the survey": m, "after it": survey(m)} {
		was := listedOrderOf(m)
		if got := listedOrderOf(resize(m, 141, 40)); !slices.Equal(got, was) {
			t.Errorf("%s: rows = %q one column wider, want %q", when, got, was)
		}
		if got := listedOrderOf(resize(resize(m, 140, 20), 140, 40)); !slices.Equal(got, was) {
			t.Errorf("%s: rows = %q back at the first size, want %q", when, got, was)
		}
	}
}

// The logs over a list change nothing of what a resize makes of it, whether the
// list's height is odd or even, and in the middle of a run of resizes too.
func TestAResizeUnderTheLogsIsTheResizeOfTheList(t *testing.T) {
	_, m, _ := openWorld(t, 40)
	m = downs(resize(m, 140, 24), 25)
	for range 6 {
		m, _ = press(m, "up")
	}
	for _, height := range []int{24, 25} {
		at := resize(m, 140, height)
		at, _ = press(at, "up")
		for when, on := range map[string]tui.Model{"at rest": at, "after a shrink": resize(at, 140, 14)} {
			for _, then := range []int{height, height + 1, height + 2, height + 3, height - 1, height - 7, 12} {
				want := listedOrderOf(resize(on, 140, then))
				logs, _ := press(on, "alt+l")
				logs, _ = press(resize(logs, 140, then), "esc")
				if got := listedOrderOf(logs); !slices.Equal(got, want) {
					t.Errorf("%d to %d lines, %s: rows = %q after the logs, want %q", height, then, when, got, want)
				}
			}
		}
	}
}

// A cursor moved between two resizes starts from the view it is in: the rows
// above it stay where they fit, though an earlier size had them scrolled away.
func TestAShrinkAfterAMoveKeepsTheRowsThatFit(t *testing.T) {
	_, m, _ := openWorld(t, 30)
	m = resize(downs(resize(m, 140, 14), 8), 140, 40)
	m, _ = press(m, "home")
	m = downs(m, 2)
	was := listedOrderOf(m)
	if got := listedOrderOf(resize(m, 140, 14)); !slices.Equal(got, was[:len(got)]) {
		t.Errorf("rows = %q after the shrink, want the first of %q", got, was)
	}
}

// Of two names that differ in case alone, the one typed is selected.
func TestAnExactNameIsTheOneOfItsCase(t *testing.T) {
	rt, c, projects := named(t, "shop", "Shop")
	rt.Add("session:Shop", "kitty")
	m := typeInto(resize(refreshed(t, c, projects, emptyState(t)), 150, 30), "shop")
	if got := selectedRow(t, m); !strings.Contains(got, "shop") {
		t.Errorf("selected %q for shop, want the project of that case", got)
	}
}

// A query shows its best matches, though the list was scrolled far down as it was
// typed and the cursor goes to a row below them.
func TestAQueryShowsTheTopOfItsMatches(t *testing.T) {
	names := []string{"s00-h-o-p", "s01-h-o-p"}
	for i := range 40 {
		names = append(names, fmt.Sprintf("shop-%02d", i))
	}
	rt, c, projects := named(t, names...)
	rt.Add("session:s00-h-o-p", "kitty")
	rt.Add("session:s01-h-o-p", "kitty")
	m := resize(refreshed(t, c, projects, emptyState(t)), 150, 30)
	m, _ = press(m, "end")
	m = typeInto(m, "shop")
	if got := rows(m)[0]; !strings.Contains(got, "s00-h-o-p") {
		t.Errorf("first row = %q, want the open match in view", got)
	}
	wantSelected(t, m, "shop-00", "it holds the query whole")
}
