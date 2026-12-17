package tui_test

import (
	"errors"
	"fmt"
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
	return rt, resize(refreshed(t, c, projects, stateWith(t, nil), nil), 150, 30), refs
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

// A row no survey has answered for drew nothing as open: an attachment in
// state whose window is gone makes the first survey no close, and the cursor
// stays on the project the user moved it to.
func TestTheFirstSurveyDroppingAStaleAttachmentIsNoClose(t *testing.T) {
	_, wm, c, projects := world(t, 4)
	ref := wm.Add("Pull requests", "chrome")
	wm.Remove(ref)
	root := stateWith(t, map[revier.ProjectName][]revier.TargetRef{"project-01": {ref}})
	m := resize(tui.NewWithoutWaits(c, projects, root, configHome(), &config.Config{}, time.Second, theme.Default(), ""), 150, 30)

	m, _ = press(m, "down")
	wantSelected(t, m, "project-01", "the second row in file order")

	m = survey(m)
	wantSelected(t, m, "project-01", "the user moved the cursor to it before the survey")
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
	m := resize(refreshed(t, c, core.Prepare(raw), stateWith(t, nil), nil), 160, 30)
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
