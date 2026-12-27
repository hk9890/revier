package tui_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/session"
	"github.com/hk9890/revier/internal/testenv"
	"github.com/hk9890/revier/internal/theme"
	"github.com/hk9890/revier/internal/tui"
	"github.com/hk9890/revier/pkg/revier"
)

// del on a project asks first, naming the busy agent, and then closes it as
// a project shutdown does: the session is saved as a project close's, and
// the surface is back. It closes the one project open, and is no full
// shutdown all the same: nothing records one, and the surface stays.
func TestDelClosesAProjectAfterAConfirm(t *testing.T) {
	rt, _, c, projects := world(t, 2)
	root := emptyState(t)
	m := resize(refreshed(t, c, projects, root), 150, 30)

	m, cmd := press(m, "delete")
	m = run(m, cmd)
	if sub := lines(m)[2]; !strings.Contains(sub, "Close project-01?") {
		t.Fatalf("subtitle = %q, want the confirm", sub)
	}
	if body := strings.Join(rows(m), "\n"); !strings.Contains(body, "1 needs you") || !strings.Contains(body, "Close anyway") {
		t.Errorf("rows = %q, want the busy agent named", body)
	}
	if row := selectedRow(t, m); !strings.Contains(row, "Cancel") {
		t.Errorf("row under the cursor = %q, want Cancel while an agent is busy", row)
	}

	m, _ = press(m, "up")
	m, cmd = press(m, "enter")
	if sub := lines(m)[2]; !strings.Contains(sub, "Closing project-01: wait until it ends") {
		t.Errorf("subtitle = %q while the close runs, want it said to wait", sub)
	}
	m = run(m, cmd)
	if len(rt.Closed) != 1 {
		t.Errorf("runtime closed %v, want the workspace", rt.Closed)
	}
	if all, _ := session.List(root); len(all) != 1 || all[0].Reason != session.ReasonProjectClosed {
		t.Errorf("sessions = %+v, want the one saved before the close, saved by a project close", all)
	}
	if sd := shutDownOnRecord(t, root); sd != nil {
		t.Errorf("shutdown on record = %+v, want none for a del", sd)
	}
	if bar := barLine(m); !strings.Contains(bar, "sessions s") {
		t.Errorf("bar = %q, want the surface back", bar)
	}
}

// A close left at its confirm, by Esc or by a quit, closes nothing, and
// writes the line that ends what its survey began.
func TestDelDeclinedAtItsConfirmClosesNothingAndSaysSo(t *testing.T) {
	for leave, msg := range map[string]tea.KeyPressMsg{"esc": {Code: tea.KeyEscape}, "ctrl+c": {Code: 'c', Mod: tea.ModCtrl}} {
		rt, _, c, projects := world(t, 2)
		m := resize(refreshed(t, c, projects, emptyState(t)), 150, 30)
		logged := testenv.CaptureLog(t)

		m, cmd := press(m, "delete")
		m = run(m, cmd)
		if sub := lines(m)[2]; !strings.Contains(sub, "Close project-01?") {
			t.Fatalf("subtitle = %q, want the confirm", sub)
		}
		_, _ = send(m, msg)

		if len(rt.Closed) != 0 {
			t.Errorf("%s: runtime closed %v, want nothing", leave, rt.Closed)
		}
		if !strings.Contains(logged.String(), `"msg":"shutdown declined","project":"project-01","target":"","planned":true`) {
			t.Errorf("%s: log = %s, want the planned close of project-01 declined", leave, logged.String())
		}
	}
}

// The 2026-10-16 replay: a full shutdown of two projects, one opened again,
// and del on it. The del saves the one project as the newest session, and a
// plain restore still opens the full shutdown's.
func TestADelAfterAFullShutdownLeavesItTheRestore(t *testing.T) {
	rt, _, c, projects := world(t, 2)
	rt.Add("session:project-00", "kitty")
	root := emptyState(t)
	m := fullShutdownPlanned(t, c, projects, root)
	m, cmd := press(m, "enter")
	_, _ = deliver(m, cmd)
	shut, err := session.Load(root, "")
	if err != nil || shut.Reason != session.ReasonShutdown || len(shut.Projects) != 2 {
		t.Fatalf("after the full shutdown, Load(\"\") = %+v, %v; want its save of two projects", shut, err)
	}

	rt.Add("session:project-01", "kitty", revier.Panel{ID: "1", Kind: revier.PanelTool, Title: "claude"})
	m = resize(refreshed(t, c, projects, root), 150, 30)
	m, _ = press(m, "esc")
	m, cmd = press(m, "delete")
	m = run(m, cmd)
	if sub := lines(m)[2]; !strings.Contains(sub, "Close project-01?") {
		t.Fatalf("subtitle = %q, want the confirm", sub)
	}
	m, _ = press(m, "up")
	m, cmd = press(m, "enter")
	_ = run(m, cmd)

	all, _ := session.List(root)
	if len(all) != 2 || all[0].Reason != session.ReasonProjectClosed {
		t.Fatalf("sessions = %+v, want the del's save newest, saved by a project close", all)
	}
	if got, err := session.Load(root, ""); err != nil || got.ID != shut.ID {
		t.Errorf("Load(\"\") = %s, %v; want the full shutdown's %s", got.ID, err, shut.ID)
	}
}

// del on a target that holds no agent closes it at once, and nothing else.
// The footer says the close is complete once a survey that started after the
// close answers, and until the next press: said sooner, it stood under a row
// that still showed the target open.
func TestDelClosesATargetWithoutAnAgentAtOnce(t *testing.T) {
	rt, wm, c, projects := world(t, 2)
	home := rt.Add("session:project-00", "kitty")
	root := emptyState(t)
	m := resize(refreshed(t, c, projects, root), 150, 30)

	m, _ = press(m, "down")
	m, _ = press(m, "alt+t")
	m, cmd := press(m, "delete")
	m, cmd = deliver(m, cmd)
	if cmd == nil {
		t.Fatalf("screen = %q, want the close to run with no confirm", screen(m))
	}
	m, cmd = deliver(m, cmd)
	if !slices.Equal(rt.Closed, []revier.TargetRef{home}) || len(rt.ClosedPanels) != 0 || len(wm.Closed) != 0 {
		t.Errorf("closed %v, panels %v and windows %v, want the home of project-00 alone", rt.Closed, rt.ClosedPanels, wm.Closed)
	}
	if all, _ := session.List(root); len(all) != 0 {
		t.Errorf("sessions = %d, want none saved for one target", len(all))
	}
	if bar := barLine(m); !strings.Contains(bar, "sessions s") {
		t.Errorf("bar = %q, want the surface as it was", bar)
	}
	if foot := footer(m); strings.Contains(foot, "the close is complete") {
		t.Errorf("footer = %q before the survey after the close, want the note held", foot)
	}
	m, _ = deliver(m, cmd)
	if foot := footer(m); !strings.Contains(foot, "home of project-00: the close is complete") {
		t.Errorf("footer = %q, want the close said complete", foot)
	}
	if m, _ = press(m, "down"); strings.Contains(footer(m), "the close is complete") {
		t.Errorf("footer = %q after a press, want the keys back", footer(m))
	}
}

// del on a window target's own row closes its window: the row names it
// (decisions/0214).
func TestDelOnAWindowRowClosesTheWindow(t *testing.T) {
	rt, wm, c, projects := world(t, 2)
	editor := wm.Add("editor", "code-project-00")
	m := resize(refreshed(t, c, projects, emptyState(t)), 150, 30)

	m, _ = press(m, "down")
	m, _ = press(m, "alt+t")
	m, _ = press(m, "down")
	m, cmd := press(m, "delete")
	m, cmd = deliver(m, cmd)
	if cmd == nil {
		t.Fatalf("screen = %q, want the close to run with no confirm", screen(m))
	}
	_, _ = deliver(m, cmd)
	if !slices.Equal(wm.Closed, []revier.TargetRef{editor}) || len(rt.Closed) != 0 {
		t.Errorf("closed windows %v and instances %v, want the editor alone", wm.Closed, rt.Closed)
	}
}

// del on a project whose only open thing is a window closes nothing: a
// project's close leaves windows (decisions/0214). The footer says so and
// names the row close, and the log has the INFO line "close: windows left".
func TestDelOnAProjectWithOnlyAWindowOpenLeavesItAndSaysSo(t *testing.T) {
	rt, wm, c, projects := world(t, 2)
	wm.Add("editor", "code-project-00")
	m := resize(refreshed(t, c, projects, emptyState(t)), 150, 30)
	logged := testenv.CaptureLog(t)

	m, _ = press(m, "down")
	m, cmd := press(m, "delete")
	m = run(m, cmd)
	if len(wm.Closed) != 0 || len(rt.Closed) != 0 {
		t.Errorf("closed windows %v and instances %v, want nothing", wm.Closed, rt.Closed)
	}
	if foot := footer(m); !strings.Contains(foot, "project-00: only windows are open, and a project's close leaves them; del on a window's row closes it") {
		t.Errorf("footer = %q, want the window left and the row close named", foot)
	}
	if !strings.Contains(logged.String(), `"msg":"close: windows left","project":"project-00","windows":1`) {
		t.Errorf("log = %s, want the window left", logged.String())
	}
}

// The dialog del opens is titled for the close it asks about, not for a
// shutdown.
func TestTheCloseDialogIsTitledClose(t *testing.T) {
	_, _, c, projects := world(t, 2)
	m := resize(refreshed(t, c, projects, emptyState(t)), 80, 24)
	m, cmd := press(m, "delete")
	m = run(m, cmd)
	if bar := barLine(m); !strings.Contains(bar, "Close") || strings.Contains(bar, "Shutdown") {
		t.Errorf("top line = %q, want the dialog titled Close", bar)
	}
}

// del on a target that holds an agent asks first: the conversation ends with
// it.
func TestDelOnATargetWithAnAgentAsks(t *testing.T) {
	_, _, c, projects := world(t, 2)
	m := resize(refreshed(t, c, projects, emptyState(t)), 150, 30)

	m, _ = press(m, "alt+t")
	m, cmd := press(m, "delete")
	m = run(m, cmd)
	if sub := lines(m)[2]; !strings.Contains(sub, "Close home of project-01?") {
		t.Errorf("subtitle = %q, want the confirm for the target", sub)
	}
}

// del on an agent closes its tab and keeps the workspace. A busy agent is
// asked about first, an idle one closes at once.
func TestDelClosesAnAgentsTab(t *testing.T) {
	for _, status := range []revier.Status{revier.StatusBlocked, revier.StatusIdle} {
		rt, _, c, projects := world(t, 2)
		probeOf(c).State.Status = status
		m := resize(refreshed(t, c, projects, emptyState(t)), 150, 30)

		m, _ = press(m, "tab")
		m, cmd := press(m, "delete")
		m, cmd = deliver(m, cmd)
		if status == revier.StatusBlocked {
			if sub := lines(m)[2]; !strings.Contains(sub, `Close claude "needs a decision" of project-01?`) {
				t.Fatalf("subtitle = %q, want the confirm for the busy agent", sub)
			}
			m, _ = press(m, "up")
			m, cmd = press(m, "enter")
		}
		deliver(m, cmd)
		if !slices.Equal(rt.ClosedPanels, []revier.PanelID{"1"}) || len(rt.Closed) != 0 {
			t.Errorf("status %v: closed %v, panels %v; want the agent's panel alone", status, rt.Closed, rt.ClosedPanels)
		}
	}
}

// The question of a close and of a pause quotes all that the agent is on, and cuts
// it only where the line is full: down to 24 cells, and the project's name after
// it. The footer's lines, which have more to say, quote 24 cells of it.
func TestTheQuestionQuotesTheAgentsTitleAsFarAsItFits(t *testing.T) {
	const on = "Terraform: move DNS to the new zone"
	for name, wants := range map[string]map[int]string{
		"infra": {
			140: "\"" + on + "\" of infra?",
			58:  "\"Terraform: move DNS to the new…\" of infra?",
			50:  "\"Terraform: move DNS to …\" of infra?",
		},
		"infrastructure-of-the-team": {
			80: "\"Terraform: move DNS to the new …\" of infrastructure-of-the-team?",
			60: "\"Terraform: move DNS to …\" of infr…-the-team?",
		},
	} {
		m, _, _ := listedWorld(t, 140, 40, listed{project: name, status: revier.StatusWorking, on: on})
		for verb, key := range map[string]string{"Pause": "alt+p", "Close": "alt+q"} {
			asks, cmd := press(m, key)
			if cmd != nil {
				asks = run(asks, cmd)
			}
			for width, want := range wants {
				if got := strings.TrimSpace(strings.Split(lines(resize(asks, width, 24))[2], "│")[0]); got != verb+" claude "+want {
					t.Errorf("%s at %d columns: %q, want %q", key, width, got, verb+" claude "+want)
				}
			}
		}
	}
}

// An agent that starts a turn between the press and the close is not ended
// by a del that would have closed at once: the close is refused, the plan is
// shown with the agent busy, and the next press closes it.
func TestDelOnAnAgentThatTurnedBusyAsksFirst(t *testing.T) {
	rt, _, c, projects := world(t, 2)
	probeOf(c).State.Status = revier.StatusIdle
	m := resize(refreshed(t, c, projects, emptyState(t)), 150, 30)

	m, _ = press(m, "tab")
	m, cmd := press(m, "delete")
	m, cmd = deliver(m, cmd)
	if cmd == nil {
		t.Fatalf("screen = %q, want the close to run with no confirm", screen(m))
	}
	probeOf(c).State.Status = revier.StatusWorking
	m, _ = deliver(m, cmd)
	if len(rt.ClosedPanels) != 0 {
		t.Fatalf("panels closed = %v, want none: the agent turned busy", rt.ClosedPanels)
	}
	if sub := lines(m)[2]; !strings.Contains(sub, `Close claude "needs a decision" of project-01?`) {
		t.Errorf("subtitle = %q, want the confirm for the agent that turned busy", sub)
	}
	if body := strings.Join(rows(m), "\n"); !strings.Contains(body, "1 working") || !strings.Contains(body, "Close anyway") {
		t.Errorf("rows = %q, want the busy agent named", body)
	}

	m, _ = press(m, "up")
	m, cmd = press(m, "enter")
	deliver(m, cmd)
	if !slices.Equal(rt.ClosedPanels, []revier.PanelID{"1"}) {
		t.Errorf("panels closed = %v, want the agent's panel on the second press", rt.ClosedPanels)
	}
}

// del with text right of the query's cursor is the query's forward delete.
func TestDelInsideTheQueryDeletesACharacter(t *testing.T) {
	_, _, c, projects := world(t, 2)
	m := resize(refreshed(t, c, projects, emptyState(t)), 150, 30)

	m, _ = press(m, "p")
	m, _ = press(m, "r")
	m, _ = press(m, "left")
	m, cmd := press(m, "delete")
	if cmd != nil {
		t.Errorf("del inside the query started a close")
	}
	if q := query(m); !strings.Contains(q, "❯ p ") {
		t.Errorf("query = %q, want the r deleted", q)
	}
}

// del on what is not open says so, names the key that deletes the project
// file instead, and closes nothing.
func TestDelOnWhatIsNotOpenSaysSo(t *testing.T) {
	rt, _, c, projects := world(t, 2)
	inFiles(projects)
	m := resize(refreshed(t, c, projects, emptyState(t)), 150, 30)

	m, _ = press(m, "down")
	m, cmd := press(m, "delete")
	m = run(m, cmd)
	if f := footer(m); !strings.Contains(f, "project-00: nothing of it is open here; alt+del deletes its project file") {
		t.Errorf("footer = %q, want nothing to close and the way to delete", f)
	}
	if len(rt.Closed) != 0 {
		t.Errorf("runtime closed %v, want nothing", rt.Closed)
	}
}

// A project in no file has nothing for alt+del to delete, so del on it names
// no such key.
func TestDelOnWhatIsNotOpenAndInNoFileNamesNoDelete(t *testing.T) {
	_, _, c, projects := world(t, 2)
	m := resize(refreshed(t, c, projects, emptyState(t)), 150, 30)

	m, _ = press(m, "down")
	m, cmd := press(m, "delete")
	m = run(m, cmd)
	if f := footer(m); !strings.Contains(f, "project-00: nothing of it is open here") || strings.Contains(f, "alt+del") {
		t.Errorf("footer = %q, want nothing to close and no delete", f)
	}
}

// del on a project whose one open workspace another project holds too names
// that project, and closes nothing: the workspace stays open for it.
func TestDelOnWhatAnotherProjectHoldsNamesIt(t *testing.T) {
	rt, _, c, _ := world(t, 1)
	var raw []revier.Project
	for _, name := range []revier.ProjectName{"alpha", "beta"} {
		raw = append(raw, revier.Project{Name: name, Path: "/p/" + string(name), Targets: []revier.Target{
			{Name: "home", Home: true, Key: "ctrl-shift-u", Runtime: &revier.Realization{
				Name: "session:shared", Launch: []string{"x"}, Match: revier.Match{Title: "^session:shared$"}}},
		}})
	}
	rt.Add("session:shared", "kitty")
	m := resize(refreshed(t, c, hosttest.Prepare(raw), emptyState(t)), 150, 30)

	m, cmd := press(m, "delete")
	m = run(m, cmd)
	if f := footer(m); !strings.Contains(f, "alpha: what is open of it stays open for beta") {
		t.Errorf("footer = %q, want the project that holds the workspace named", f)
	}
	if len(rt.Closed) != 0 {
		t.Errorf("closed %v, want nothing", rt.Closed)
	}
}

// alt+del on an agent deletes nothing: an agent is in no file.
func TestAltDelOnAnAgentDeletesNothing(t *testing.T) {
	_, _, c, projects := world(t, 2)
	m := resize(refreshed(t, c, projects, emptyState(t)), 150, 30)

	m, _ = press(m, "tab")
	m, _ = press(m, "alt+delete")
	if f := footer(m); !strings.Contains(f, "an agent is in no file") {
		t.Errorf("footer = %q, want the refusal", f)
	}
}

// alt+del on a target of the project's own file asks, and y removes its
// entry from the file.
func TestAltDelRemovesAProjectsOwnTarget(t *testing.T) {
	m, file := notesProject(t, hosttest.NewRuntime("rt"))

	m, _ = press(m, "alt+t")
	m, _ = press(m, "down")
	m, _ = press(m, "alt+delete")
	if f := footer(m); !strings.Contains(f, `delete target "notes" of alpha?`) || !strings.Contains(f, "alpha.toml") {
		t.Fatalf("footer = %q, want the question naming the file", f)
	}
	m, _ = press(m, "y")
	if body := fileText(t, file); strings.Contains(body, "notes") || !strings.Contains(body, `name = "home"`) {
		t.Errorf("file = %q, want notes gone and home kept; footer %q", body, footer(m))
	}
}

// alt+del on a running target of the project's own file closes it first,
// after a confirm, and then removes its entry.
func TestAltDelClosesARunningTargetFirst(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	rt.Add("notes", "less")
	m, file := notesProject(t, rt)

	m, _ = press(m, "alt+t")
	m, _ = press(m, "down")
	m, cmd := press(m, "alt+delete")
	if cmd == nil {
		t.Fatalf("footer = %q, want the close planned", footer(m))
	}
	m = run(m, cmd)
	if sub := lines(m)[2]; !strings.Contains(sub, "Close and delete notes of alpha?") {
		t.Fatalf("subtitle = %q, want the confirm naming the delete", sub)
	}
	m, cmd = press(m, "enter")
	m = run(m, cmd)
	if len(rt.Closed) != 1 {
		t.Errorf("runtime closed %v, want notes", rt.Closed)
	}
	if body := fileText(t, file); strings.Contains(body, "notes") {
		t.Errorf("file = %q, want notes gone; footer %q", body, footer(m))
	}
}

// alt+del on an open window target closes its window first, after a
// confirm, and then removes its entry: its own row names the window
// (decisions/0214).
func TestAltDelClosesAnOpenWindowTargetFirst(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "alpha.toml")
	body := strings.ReplaceAll(fileProject, "%PATH%", t.TempDir()) + `
[[target]]
name = "viewer"
  [target.window]
  launch = ["meld"]
  match = { class = "^meld$" }
`
	if err := os.WriteFile(file, []byte(strings.ReplaceAll(body, "%GIT%", "")), 0o644); err != nil {
		t.Fatal(err)
	}
	projects, err := config.LoadProjects(dir, config.Inherited{})
	if err != nil {
		t.Fatal(err)
	}
	rt := hosttest.NewRuntime("rt")
	wm := hosttest.New("wm")
	viewer := wm.Add("diff", "meld")
	m := resize(refreshed(t, &core.Core{Runtime: rt, View: rt, Window: wm}, projects, emptyState(t)), 120, 20)

	m, _ = press(m, "alt+t")
	m, _ = press(m, "down")
	m, cmd := press(m, "alt+delete")
	m = run(m, cmd)
	if sub := lines(m)[2]; !strings.Contains(sub, "Close and delete viewer of alpha?") {
		t.Fatalf("subtitle = %q, want the confirm naming the delete", sub)
	}
	m, cmd = press(m, "enter")
	m = run(m, cmd)
	if !slices.Equal(wm.Closed, []revier.TargetRef{viewer}) {
		t.Errorf("window host closed %v, want the viewer", wm.Closed)
	}
	if body := fileText(t, file); strings.Contains(body, "viewer") {
		t.Errorf("file = %q, want viewer gone; footer %q", body, footer(m))
	}
}

// An editor with unsaved text asks about it and stays: the footer says so once,
// with the key that shows the editor, on whose row the cursor still is.
func TestAWindowThatStaysAfterDelSaysThatItMayAsk(t *testing.T) {
	_, wm, c, projects := world(t, 1)
	editor := wm.Add("editor", "code-project-00")
	wm.Refuses = map[string]bool{editor.ID: true}
	m := resize(refreshed(t, c, projects, emptyState(t)), 120, 30)

	m, _ = press(m, "alt+t")
	m, _ = press(m, "down")
	m, cmd := press(m, "delete")
	m, cmd = deliver(m, cmd)
	m = run(m, cmd)
	want := "editor of project-00 is still open: it may ask to save; enter shows it"
	if f := footer(m); !strings.Contains(f, want) || strings.Count(f, "still open") != 1 {
		t.Errorf("footer = %q, want %q", f, want)
	}
	m, cmd = press(m, "enter")
	run(m, cmd)
	if got, err := wm.Focused(t.Context()); err != nil || got != editor {
		t.Errorf("enter focused %v, %v; want the editor", got, err)
	}
}

// notesProject is the surface over one project file, alpha, with a home and
// a notes target of its own. It returns the file too.
func notesProject(t *testing.T, rt *hosttest.FakeRuntime) (tui.Model, string) {
	t.Helper()
	dir := t.TempDir()
	file := filepath.Join(dir, "alpha.toml")
	body := strings.ReplaceAll(fileProject, "%PATH%", t.TempDir()) + `
[[target]]
name = "notes"
  [target.runtime]
  name = "notes"
  launch = ["less"]
  match = { title = "^notes$" }
`
	if err := os.WriteFile(file, []byte(strings.ReplaceAll(body, "%GIT%", "")), 0o644); err != nil {
		t.Fatal(err)
	}
	projects, err := config.LoadProjects(dir, config.Inherited{})
	if err != nil {
		t.Fatal(err)
	}
	return resize(refreshed(t, &core.Core{Runtime: rt, View: rt}, projects, emptyState(t)), 120, 20), file
}

// alt+del on a target of config.toml is refused: it is every project's.
func TestAltDelRefusesASharedTarget(t *testing.T) {
	m, file, _ := projectSurface(t, demoProject, hosttest.NewRuntime("rt"))

	for _, moves := range []int{0, 1} {
		m, _ = press(m, "alt+t")
		for range moves {
			m, _ = press(m, "down")
		}
		m, _ = press(m, "alt+delete")
		if f := footer(m); !strings.Contains(f, "config.toml's") {
			t.Errorf("row %d: footer = %q, want the refusal", moves, f)
		}
		m, _ = press(m, "esc")
	}
	if body := fileText(t, file); body != demoProject {
		t.Errorf("file = %q, want it unchanged", body)
	}
}

// alt+del on the running home target is refused before anything closes: the
// file cannot lose its home, and the close would end the workspace for a
// delete that then does not happen.
func TestAltDelRefusesTheHomeTargetBeforeClosingIt(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	rt.Add("session:alpha", "sh")
	m, file := notesProject(t, rt)
	m = resize(m, 160, 20) // room for the whole refusal in the footer
	before := fileText(t, file)

	m, _ = press(m, "alt+t")
	m, cmd := press(m, "alt+delete")
	if cmd != nil {
		t.Fatalf("footer = %q, want the refusal and no close planned", footer(m))
	}
	if f := footer(m); !strings.Contains(f, "home") {
		t.Errorf("footer = %q, want the refusal naming the missing home", f)
	}
	if len(rt.Closed) != 0 || fileText(t, file) != before {
		t.Errorf("closed %v, file changed %v; want neither", rt.Closed, fileText(t, file) != before)
	}
}

// alt+del on a running project waits for a host that could not list: what
// that host holds may be open, and no close reaches it.
func TestAltDelWaitsForAHostThatCouldNotList(t *testing.T) {
	rt, wm, c, projects := world(t, 2)
	inFiles(projects)
	m := resize(refreshed(t, c, projects, emptyState(t)), 150, 30)
	wm.InstancesErr = errors.New("went away")
	m = survey(m)

	m, cmd := press(m, "alt+delete")
	if f := footer(m); cmd != nil || !strings.Contains(f, "project-01: wm does not answer; nothing was deleted") {
		t.Fatalf("footer = %q, want the refusal and no close planned", f)
	}
	if len(rt.Closed) != 0 {
		t.Errorf("runtime closed %v, want nothing", rt.Closed)
	}
}

// alt+del on a target that closed since the last survey has nothing to
// close: it asks as for a target that is not open, and y removes the entry.
func TestAltDelOnATargetClosedSinceAsks(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	notes := rt.Add("notes", "less")
	m, file := notesProject(t, rt)
	rt.Remove(notes)

	m, _ = press(m, "alt+t")
	m, _ = press(m, "down")
	m, cmd := press(m, "alt+delete")
	m = run(m, cmd)
	if f := footer(m); !strings.Contains(f, `delete target "notes" of alpha?`) {
		t.Fatalf("footer = %q, want the question", f)
	}
	m, _ = press(survey(m), "y")
	if body := fileText(t, file); strings.Contains(body, "notes") {
		t.Errorf("file = %q, want notes gone; footer %q", body, footer(m))
	}
}

// A shared target config.toml refuses reaches no project, so it is in no
// project's targets either: alt+del on a target of the project's own file
// asks its question, rather than reading the file against a shared list the
// loader already threw away.
func TestAltDelOnAnOwnTargetBesideARefusedSharedTarget(t *testing.T) {
	refused := sharedTargets + "\n[[target]]\nname = \"web\"\nhome = \"yes\"\n  [target.window]\n  launch = [\"firefox\"]\n  match = { class = \"^firefox$\" }\n"
	own := demoProject + "\n[[target]]\nname = \"notes\"\n  [target.runtime]\n  name = \"notes\"\n  launch = [\"less\"]\n  match = { title = \"^notes$\" }\n"
	start, file, _ := projectSurfaceOver(t, refused, own, hosttest.NewRuntime("rt"))

	// Which pane row notes is on depends on the shared targets beside it, so
	// each row is tried from the surface as it opens.
	var asked tui.Model
	found := false
	for row := range 6 {
		m, _ := press(start, "alt+t")
		for range row {
			m, _ = press(m, "down")
		}
		if m, _ = press(m, "alt+delete"); strings.Contains(footer(m), `delete target "notes"`) {
			asked, found = m, true
			break
		}
	}
	if !found {
		t.Fatal("no pane row offered to delete the project's own notes target")
	}
	m, _ := press(asked, "y")
	if body := fileText(t, file); strings.Contains(body, "notes") {
		t.Errorf("file = %q, want notes gone; footer %q", body, footer(m))
	}
}

// What del on what is not open came to is a note in the footer's dim, as
// what a close came to is, and not an error.
func TestDelOnWhatIsNotOpenSaysSoAsANote(t *testing.T) {
	inColour(t)
	_, _, c, projects := world(t, 2)
	inFiles(projects)
	m := resize(refreshed(t, c, projects, emptyState(t)), 150, 30)

	m, _ = press(m, "down")
	m, cmd := press(m, "delete")
	m = run(m, cmd)
	want := theme.Default().NameDim.Render(" project-00: nothing of it is open here; alt+del deletes its project file")
	if f := footer(m); !strings.Contains(f, want) {
		t.Errorf("footer = %q, want the note in the dim of a note, %q", f, want)
	}
}

// del and alt+del on a project whose runtime stopped answering after the last
// survey say so: nothing closes, nothing is deleted, and nothing is said to be
// closed. Only a window of it is open for sure, and the word is not that.
func TestDelWhileTheRuntimeIsSilentClaimsNothing(t *testing.T) {
	for key, kept := range map[string]string{"delete": "closed", "alt+delete": "deleted"} {
		rt, wm, c, projects := world(t, 1)
		wm.Add("Code", "code-project-00")
		inFiles(projects)
		m := resize(refreshed(t, c, projects, emptyState(t)), 150, 30)
		rt.SetInstancesErr(errors.New("socket timed out"))
		m = run(press(m, key))
		if f := footer(m); !strings.Contains(f, "project-00: rt does not answer; nothing was "+kept) {
			t.Errorf("%s: footer = %q, want that rt does not answer", key, f)
		}
		narrow := run(press(resize(m, 58, 20), key))
		if f := footer(narrow); !strings.Contains(f, "project-00: rt does not answer; nothing was "+kept) {
			t.Errorf("%s: footer = %q on a narrow terminal, want it whole", key, f)
		}
		if len(rt.Closed) != 0 || strings.Contains(screen(m), "Close and delete") {
			t.Errorf("%s: closed %v, want nothing closed and nothing asked:\n%s", key, rt.Closed, screen(m))
		}
	}
}

// The silence of the runtime hides nothing of a project that has windows alone:
// del, alt+del and alt+q on it say what they say while the runtime answers.
func TestASilentRuntimeSaysNothingOfAProjectOfWindows(t *testing.T) {
	rt, wm, c, _ := world(t, 1)
	wm.Add("Code", "code-notes")
	projects := hosttest.Prepare([]revier.Project{{Name: "notes", Path: "/p/notes", Targets: []revier.Target{
		{Name: "editor", Window: &revier.Realization{Launch: []string{"code"}, Match: revier.Match{Class: "^code-notes$"}}},
	}}})
	inFiles(projects)
	rt.SetInstancesErr(fmt.Errorf("rt is not installed: %w", revier.ErrNoRuntime))
	m := resize(refreshed(t, c, projects, emptyState(t)), 150, 30)
	if f := footer(run(press(m, "delete"))); strings.Contains(f, "nothing was closed") {
		t.Errorf("del: footer = %q, want no claim that what is open is unknown", f)
	}
	if f := footer(run(press(m, "alt+delete"))); !strings.Contains(f, "delete notes?") {
		t.Errorf("alt+del: footer = %q, want the delete asked", f)
	}
	if s := oneLine(run(press(m, "alt+q"))); !strings.Contains(s, "Nothing to close.") {
		t.Errorf("alt+q: %q, want nothing to close", s)
	}
}

// del and alt+del on a project and on a target, after a survey the host of it did
// not answer, say in words that it does not and that nothing was done, whole on a
// terminal of 80 columns. Once it answers again they act.
func TestDelAfterASilentSurveySaysWhoIsSilent(t *testing.T) {
	pressed := func(m tui.Model, key string) tui.Model {
		m, cmd := press(m, key)
		if cmd == nil {
			return m
		}
		return run(m, cmd)
	}
	for _, key := range []string{"delete", "alt+delete"} {
		done := map[string]string{"delete": "closed", "alt+delete": "deleted"}[key]
		for _, label := range []string{"alpha", "notes"} {
			rt := hosttest.NewRuntime("rt")
			rt.Add("notes", "less")
			on, _ := notesProject(t, rt)
			on = resize(on, 80, 24)
			if label == "notes" {
				on = onNotes(on)
			}
			rt.SetInstancesErr(errors.New("hello: context deadline exceeded"))
			logged := testenv.CaptureLog(t)
			silent := pressed(survey(on), key)
			if f, want := strings.TrimSpace(footer(silent)), label+": rt does not answer; nothing was "+done; f != want {
				t.Errorf("%s on %s: footer = %q, want %q", key, label, f, want)
			}
			// Silent only since the last survey.
			if f, want := strings.TrimSpace(footer(pressed(on, key))), label+": rt does not answer; nothing was "+done; f != want {
				t.Errorf("%s on %s, silent since the survey: footer = %q, want %q", key, label, f, want)
			}
			if !slices.ContainsFunc(strings.Split(logged.String(), "\n"), func(l string) bool {
				return strings.Contains(l, `"msg":"close: host did not answer"`) && strings.Contains(l, "deadline exceeded")
			}) {
				t.Errorf("%s on %s: no line of the close with the host's own error in\n%s", key, label, logged)
			}
			rt.SetInstancesErr(nil)
			if f := footer(pressed(survey(silent), key)); strings.Contains(f, "answer") {
				t.Errorf("%s on %s once the host answers: footer = %q", key, label, f)
			}
		}
	}
}

// A close whose step failed, and a delete that failed after the close, are on the
// logs screen with their reason: the footer names its key, also where it cuts
// what it says.
func TestAFailedCloseNamesTheLogsKey(t *testing.T) {
	for _, width := range []int{60, 80, 120} {
		rt := hosttest.NewRuntime("rt")
		rt.Add("notes", "less")
		m, file := notesProject(t, rt)
		m = onNotes(resize(m, width, 24))

		rt.CloseErr = errors.New("hc: timeout")
		m, cmd := press(m, "delete")
		m, cmd = deliver(m, cmd)
		m = run(m, cmd)
		if f := strings.TrimSpace(footer(m)); !strings.Contains(f, "did not close") || !strings.HasSuffix(f, "(alt+l for details)") || lipgloss.Width(f) > width {
			t.Errorf("at %d columns: footer = %q, want the failed close and the logs key", width, f)
		}

		rt.CloseErr = nil
		m, cmd = press(m, "alt+delete")
		m = run(m, cmd)
		if err := os.Remove(file); err != nil {
			t.Fatal(err)
		}
		m, cmd = press(m, "enter")
		m = run(m, cmd)
		if f := strings.TrimSpace(footer(m)); !strings.HasPrefix(f, "delete notes failed: alpha: no such") || !strings.HasSuffix(f, "(alt+l for details)") {
			t.Errorf("at %d columns: footer = %q, want the failed delete and the logs key", width, f)
		}
	}
}

// The footer of a close says what Enter does on each row.
func TestTheCloseFooterFollowsTheRow(t *testing.T) {
	_, _, c, projects := world(t, 2)
	m := resize(refreshed(t, c, projects, emptyState(t)), 150, 30)
	m = run(press(m, "delete"))
	if f := footer(m); !strings.Contains(f, "enter back") {
		t.Errorf("footer = %q on Cancel, want enter back", f)
	}
	m, _ = press(m, "up")
	if f := footer(m); !strings.Contains(f, "enter close") {
		t.Errorf("footer = %q on Close, want enter close", f)
	}
}

// On a terminal too narrow for the project's name, the plan under the choices
// still says what closes: the name is cut with a mark, and the steps go on the
// line under it.
func TestANarrowCloseSaysWhatClosesUnderALongName(t *testing.T) {
	const name = "observability-platform-metrics-and-tracing-collector"
	rt := hosttest.NewRuntime("rt")
	c := &core.Core{Runtime: rt, View: rt}
	projects := hosttest.Prepare([]revier.Project{{Name: name, Path: "/p/x", Targets: []revier.Target{
		{Name: "home", Home: true, Runtime: &revier.Realization{
			Name: "session:x", Launch: []string{"x"}, Match: revier.Match{Title: "^session:x$"}}},
	}}})
	rt.Add("session:x", "kitty")
	start := refreshed(t, c, projects, emptyState(t))
	for _, size := range [][2]int{{50, 16}, {40, 12}, {30, 10}} {
		m := run(press(resize(start, size[0], size[1]), "delete"))
		_, plan, _ := strings.Cut(strings.Join(rows(m), "\n"), "Cancel")
		if !strings.Contains(plan, "home") || !strings.Contains(plan, "…") || !strings.Contains(plan, "collector:") {
			t.Errorf("at %v the plan is %q, want the cut name and home", size, plan)
		}
		fits(t, m, size[0])
	}
	for _, w := range []int{60, 80} {
		if body := screen(run(press(resize(start, w, 24), "delete"))); !strings.Contains(body, name+": home") {
			t.Errorf("at %d columns:\n%s\nwant the plan on one line", w, body)
		}
	}
}

// del says at once that it waits for the runtime, also over the error of a
// survey it did not answer, and the answer takes the word away.
func TestDelSaysThatItWaitsForTheRuntime(t *testing.T) {
	rt, _, c, projects := world(t, 2)
	m := resize(refreshed(t, c, projects, emptyState(t)), 150, 30)
	for name, from := range map[string]tui.Model{"answering": m, "silent": silence(m, rt)} {
		asked, cmd := press(from, "delete")
		if f := footer(asked); !strings.Contains(f, "project-01: waiting for rt and wm") {
			t.Errorf("%s: footer = %q, want the wait said", name, f)
		}
		if f := footer(run(asked, cmd)); strings.Contains(f, "waiting for rt") {
			t.Errorf("%s: footer = %q after the answer, want the wait gone", name, f)
		}
		if f := footer(step(asked, "down")); strings.Contains(f, "waiting for rt") {
			t.Errorf("%s: footer = %q after a key, want no wait for a question that will not come", name, f)
		}
	}
}

// A late answer asks nothing of a person who went on in the meantime: an Enter
// meant for something else would close the project. It says that nothing closed.
func TestALateAnswerToDelAsksNothingOnceThePersonWentOn(t *testing.T) {
	for name, on := range map[string]func(tui.Model) tui.Model{
		"a key":     func(m tui.Model) tui.Model { return step(m, "down") },
		"the wheel": func(m tui.Model) tui.Model { return wheel(m, 2, tea.MouseWheelDown) },
	} {
		for key, kept := range map[string]string{"delete": "closed", "alt+delete": "deleted"} {
			rt, _, c, projects := world(t, 2)
			inFiles(projects)
			m, cmd := press(resize(refreshed(t, c, projects, emptyState(t)), 150, 30), key)
			m = run(on(m), cmd)
			if bar := barLine(m); !strings.Contains(bar, "sessions s") {
				t.Errorf("%s, %s: top line = %q, want no question", key, name, bar)
			}
			if f := footer(m); !strings.Contains(f, "project-01: not "+kept+", as you went on before rt and wm answered") {
				t.Errorf("%s, %s: footer = %q, want it said that nothing was %s", key, name, f, kept)
			}
			if len(rt.Closed) != 0 {
				t.Errorf("%s, %s: closed %v, want nothing", key, name, rt.Closed)
			}
		}
	}
}

// A second del while the first one waits is the one that is asked about, and the
// first one's answer takes neither its word nor its question.
func TestASecondDelWhileTheFirstWaitsIsTheOneAsked(t *testing.T) {
	rt, _, c, projects := world(t, 2)
	rt.Add("session:project-00", "kitty")
	m := resize(refreshed(t, c, projects, emptyState(t)), 150, 30)
	m, first := press(m, "delete")
	m, _ = press(m, "down")
	m, second := press(m, "delete")
	m = run(m, first)
	if f := footer(m); !strings.Contains(f, "project-00: waiting for rt") {
		t.Errorf("footer = %q after the first answer, want the second wait still said", f)
	}
	m = run(m, second)
	if sub := lines(m)[2]; !strings.Contains(sub, "Close project-00?") {
		t.Errorf("subtitle = %q, want the second del's question", sub)
	}
}

// The focus lost and regained while a del waits is no press: the question comes,
// and the wait stays said. A raise of the hidden popup ends both.
func TestALateAnswerToDelStillAsksAfterTheFocusCameBack(t *testing.T) {
	_, _, c, projects := world(t, 2)
	m := resize(refreshed(t, c, projects, emptyState(t)), 150, 30)
	m, cmd := press(m, "delete")
	raised := m.Raised()
	m, _ = update(m, tea.BlurMsg{})
	m, _ = update(m, tea.FocusMsg{})
	if f := footer(m); !strings.Contains(f, "project-01: waiting for rt") {
		t.Errorf("footer = %q once the focus is back, want the wait still said", f)
	}
	if sub := lines(run(m, cmd))[2]; !strings.Contains(sub, "Close project-01?") {
		t.Errorf("subtitle = %q, want the question", sub)
	}
	if f := footer(raised); strings.Contains(f, "waiting for rt") {
		t.Errorf("footer = %q after a raise, want no wait for a question that will not come", f)
	}
}

// A pick that comes to the popup while a del waits is what the person went on to.
func TestAPickDropsTheQuestionOfADelThatWaits(t *testing.T) {
	_, _, c, projects := world(t, 2)
	m := resize(survey(popupOf(c, projects, emptyState(t))), 150, 30)
	m, cmd := press(m, "delete")
	m, _ = update(m, tui.Picked(core.PopupPick{Project: "project-00"}))
	if bar := barLine(run(m, cmd)); strings.Contains(bar, "Close") {
		t.Errorf("top line = %q, want no question over the pick", bar)
	}
}

// The close of a target that holds no agent asks nothing, so it still runs once
// the person went on. The footer says so in place of the keys, under what they did
// since, and still says that a project before it was not closed.
func TestTheWaitOfACloseThatStillRunsStaysUnderWhatCameSince(t *testing.T) {
	rt, _, c, projects := world(t, 2)
	projects[1] = withNotes(projects[1])
	rt.Add("notes:project-01", "kitty")
	m := resize(refreshed(t, c, projects, emptyState(t)), 150, 30)
	m, project := press(m, "delete")
	m, _ = press(m, "alt+t")
	for range 5 {
		if strings.Contains(paneCursor(m), "notes") {
			break
		}
		m, _ = press(m, "down")
	}
	m, notes := press(m, "delete")
	m, _ = press(m, "up")
	if f := footer(m); !strings.Contains(f, "notes: waiting for rt and wm") {
		t.Errorf("footer = %q after a key, want the close that still runs said", f)
	}
	if f := footer(m.WithErr(errors.New("boom"))); !strings.Contains(f, "boom") {
		t.Errorf("footer = %q, want the error of the key", f)
	}
	if f := footer(silence(m, rt)); strings.Contains(f, "waiting for") {
		t.Errorf("footer = %q, want the failed survey", f)
	}
	said := run(m, project)
	if f := footer(said); !strings.Contains(f, "project-01: not closed, as you went on") {
		t.Errorf("footer = %q, want the project that was not closed said", f)
	}
	said, runs := deliver(said, notes)
	if run(said, runs); len(rt.Closed) != 1 {
		t.Errorf("closed %v, want the notes alone", rt.Closed)
	}
}

// A failed survey that came under the wait of a close was never on the screen, so
// the next key does not hide it.
func TestTheWaitOfACloseLeavesAFailedSurveyToBeRead(t *testing.T) {
	rt, _, c, projects := world(t, 2)
	m := resize(refreshed(t, c, projects, emptyState(t)), 150, 30)
	m, _ = press(m, "delete")
	m, _ = press(silence(m, rt), "down")
	if f := footer(m); !strings.Contains(f, "rt does not answer") {
		t.Errorf("footer = %q after the first key, want the failed survey", f)
	}
	if f := footer(step(m, "down")); strings.Contains(f, "rt does not answer") {
		t.Errorf("footer = %q after the second key, want it read and gone", f)
	}
}

// A second close leaves the wait of the first said, while that one can still run.
func TestTwoClosesThatWaitAreBothSaid(t *testing.T) {
	rt, _, c, projects := world(t, 2)
	projects[1] = withNotes(projects[1])
	rt.Add("notes:project-01", "kitty")
	m := resize(refreshed(t, c, projects, emptyState(t)), 150, 30)
	m, _ = press(m, "alt+t")
	for range 5 {
		if strings.Contains(paneCursor(m), "notes") {
			break
		}
		m, _ = press(m, "down")
	}
	m, _ = press(m, "delete")
	m, _ = press(m, "esc")
	m, project := press(m, "delete")
	if f := footer(m); !strings.Contains(f, "project-01: waiting for") {
		t.Errorf("footer = %q, want the last close", f)
	}
	m, _ = press(m, "down")
	if f := footer(m); !strings.Contains(f, "notes: waiting for") {
		t.Errorf("footer = %q after a key, want the close that still runs", f)
	}
	m, _ = press(run(m, project), "up")
	if f := footer(m); !strings.Contains(f, "notes: waiting for") {
		t.Errorf("footer = %q once the other was dropped, want the close that still runs", f)
	}
}

// A close that waits and cannot run, as a screen opened or another close runs, says
// that nothing closed.
func TestACloseThatCouldNotRunSaysSo(t *testing.T) {
	rt, _, c, projects := world(t, 2)
	projects[1] = withNotes(projects[1])
	rt.Add("notes:project-01", "kitty")
	m := resize(refreshed(t, c, projects, emptyState(t)), 150, 30)
	m, _ = press(m, "alt+t")
	for range 5 {
		if strings.Contains(paneCursor(m), "notes") {
			break
		}
		m, _ = press(m, "down")
	}
	asked := m
	m, notes := press(m, "delete")
	m, _ = press(m, "alt+h")
	m = run(m, notes)
	if f := footer(m); !strings.Contains(f, "notes: not closed, as you went on") || len(rt.Closed) != 0 {
		t.Errorf("footer = %q, closed %v, want it said that nothing closed", f, rt.Closed)
	}

	// A host that did not answer is why, and not what the person did.
	m, silent := press(asked, "delete")
	m, _ = press(m, "alt+h")
	rt.SetInstancesErr(errors.New("socket timed out"))
	if f := footer(run(m, silent)); !strings.Contains(f, "notes: rt does not answer; nothing was closed") {
		t.Errorf("footer = %q, want why the host said nothing", f)
	}
	rt.SetInstancesErr(nil)

	// A second press on the same row is the first one's close.
	m, first := press(asked, "delete")
	m, second := press(m, "delete")
	m, runs := deliver(m, first)
	m = run(run(m, second), runs)
	if f := footer(survey(m)); strings.Contains(f, "not closed") || len(rt.Closed) != 1 {
		t.Errorf("footer = %q, closed %v, want the one close said", f, rt.Closed)
	}
}

// A failed survey that a note uncovered was read, so the key after it hides it.
func TestAKeyHidesAFailedSurveyThatANoteUncovered(t *testing.T) {
	rt, _, c, projects := world(t, 2)
	m := resize(refreshed(t, c, projects, emptyState(t)), 150, 30)
	m, _ = press(m, "delete")
	m, _ = update(silence(m, rt), tui.Saved())
	if f := footer(m); !strings.Contains(f, "rt does not answer") {
		t.Fatalf("footer = %q, want the failed survey", f)
	}
	if f := footer(step(m, "down")); strings.Contains(f, "rt does not answer") {
		t.Errorf("footer = %q after a key, want it gone", f)
	}
}

// What came while a close waits is read over its wait.
func TestAnErrorThatComesWhileACloseWaitsIsShown(t *testing.T) {
	_, _, c, projects := world(t, 2)
	m := resize(refreshed(t, c, projects, emptyState(t)), 150, 30)
	m, _ = press(m, "delete")
	if f := footer(m.WithErr(errors.New("boom"))); !strings.Contains(f, "boom") {
		t.Errorf("footer = %q, want the error", f)
	}
}

// onNotes moves the cursor to the notes target in the pane.
func onNotes(m tui.Model) tui.Model {
	m, _ = press(m, "alt+t")
	for range 5 {
		if strings.Contains(paneCursor(m), "notes") {
			break
		}
		m, _ = press(m, "down")
	}
	return m
}

// An alt+del dropped while a del of its row runs says that nothing was deleted: the
// close that runs keeps the entry in the file.
func TestAnAltDelDroppedForADelSaysNothingWasDeleted(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	rt.Add("notes", "less")
	m, file := notesProject(t, rt)
	m = onNotes(resize(m, 150, 30))
	m, del := press(m, "delete")
	m, drop := press(m, "alt+delete")
	m, runs := deliver(m, del)
	m = survey(run(run(m, drop), runs))
	if f := footer(m); !strings.Contains(f, "notes: not deleted") || !strings.Contains(fileText(t, file), "notes") {
		t.Errorf("footer = %q, want it said that notes stays in the file", f)
	}
}

// A del dropped for a confirm of its project says that nothing closed: a confirm
// that asks has closed nothing, and can be cancelled.
func TestADelDroppedForAConfirmSaysNothingClosed(t *testing.T) {
	rt, _, c, projects := world(t, 2)
	projects[1] = withNotes(projects[1])
	rt.Add("notes:project-01", "kitty")
	m := onNotes(resize(refreshed(t, c, projects, emptyState(t)), 150, 30))
	m, notes := press(m, "delete")
	m, _ = press(m, "esc")
	m, _ = press(m, "alt+q")
	if f := footer(run(m, notes)); !strings.Contains(f, "notes: not closed") {
		t.Errorf("footer = %q, want it said that notes stays open", f)
	}
}

// The logs key hides a failed survey that a note uncovered, as any key does.
func TestTheLogsKeyHidesAFailedSurveyThatANoteUncovered(t *testing.T) {
	rt, _, c, projects := world(t, 2)
	m := resize(refreshed(t, c, projects, emptyState(t)), 150, 30)
	m, _ = press(m, "delete")
	m, _ = update(silence(m, rt), tui.Saved())
	x, y := cellOf(t, m, "rt does not answer")
	for name, open := range map[string]func() tui.Model{
		"key":   func() tui.Model { m, _ := press(m, "alt+l"); return m },
		"click": func() tui.Model { return clickAt(m, x, y) },
	} {
		logs := open()
		if bar := barLine(logs); !strings.Contains(bar, "Logs") {
			t.Fatalf("%s: top line = %q, want the logs", name, bar)
		}
		if back, _ := press(logs, "esc"); strings.Contains(footer(back), "rt does not answer") {
			t.Errorf("%s: footer = %q back from the logs, want the failure read and gone", name, footer(back))
		}
	}
}

// A second answer for the row that a confirm asks about, and one for a row that the
// close on the screen has closed, leave the footer to the screen.
func TestADroppedDelLeavesTheScreenOfItsOwnRowAlone(t *testing.T) {
	rt, _, c, projects := world(t, 2)
	projects[1] = withNotes(projects[1])
	rt.Add("notes:project-01", "kitty")
	start := resize(refreshed(t, c, projects, emptyState(t)), 150, 30)
	m, first := press(start, "delete")
	m, second := press(m, "delete")
	m = run(run(m, second), first)
	if bar, f := barLine(m), footer(m); !strings.Contains(bar, "Close") || !strings.Contains(f, "esc back") {
		t.Errorf("top line = %q, footer = %q, want the confirm and its keys", bar, f)
	}
	m, _ = press(m, "esc")

	m = onNotes(m)
	m, notes := press(m, "delete")
	var listed []tea.Msg
	each(notes, func(msg tea.Msg) { listed = append(listed, msg) })
	m, _ = press(m, "esc")
	m = toFirstChoice(run(press(m, "alt+q")))
	m = run(press(m, "enter"))
	for _, msg := range listed {
		m, _ = update(m, msg)
	}
	if s, f := screen(m), footer(m); !strings.Contains(s, "Closed 2 targets.") || !strings.Contains(f, "esc back") {
		t.Errorf("screen:\n%s\nwant the result with its keys", s)
	}
}

// diffProjects is the surface over one project file for each of keys, by name,
// with a home and a diff target of its own on that key, or on none. A key with a
// "!" after it is of a target that the configuration refuses.
func diffProjects(t *testing.T, rt *hosttest.FakeRuntime, keys map[string]string) (tui.Model, []core.Project) {
	t.Helper()
	dir := t.TempDir()
	for name, key := range keys {
		key, refused := strings.CutSuffix(key, "!")
		prefer := "runtime"
		if refused {
			prefer = "nothing"
		}
		body := strings.NewReplacer("%PATH%", t.TempDir(), "%GIT%", "").Replace(fileProject) + `
[[target]]
name = "diff"
key = "` + key + `"
prefer = "` + prefer + `"
  [target.runtime]
  name = "diff {{.Name}}"
  launch = ["less"]
  match = { title = "^diff {{.Name}}$" }
`
		if err := os.WriteFile(filepath.Join(dir, name+".toml"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	projects, err := config.LoadProjects(dir, config.Inherited{})
	if err != nil {
		t.Fatal(err)
	}
	return resize(refreshed(t, &core.Core{Runtime: rt, View: rt}, projects, emptyState(t)), 140, 20), projects
}

// A delete that takes a key off every project names the install, which takes it
// off the desktop: of a target or a whole project, stopped or closed first, after
// what else the delete says. A key that another project has too stays there.
func TestADeleteThatTakesADesktopKeyNamesTheInstall(t *testing.T) {
	for _, keys := range []struct {
		alpha, beta string
		says        bool
	}{{"f9", "", true}, {"f9", "f8", true}, {"f9", "F9", false}, {"", "f9", false}, {"f9!", "", true}, {"f9", "f9!", false}} {
		for _, whole := range []bool{false, true} {
			for _, open := range []bool{false, true} {
				rt := hosttest.NewRuntime("rt")
				if open {
					rt.Add("diff alpha", "less")
				}
				m, _ := diffProjects(t, rt, map[string]string{"alpha": keys.alpha, "beta": keys.beta})
				if !whole {
					m, _ = press(m, "alt+t")
					m, _ = press(m, "down")
				}
				m, cmd := press(m, "alt+delete")
				if cmd == nil {
					m, _ = press(m, "y")
				} else {
					m, cmd = press(run(m, cmd), "enter")
					m = run(m, cmd)
				}
				f := strings.TrimSpace(footer(m))
				if strings.Contains(f, setupNote) != keys.says {
					t.Errorf("%+v, whole project %v, open %v: footer = %q", keys, whole, open, f)
				}
				if whole && !strings.HasPrefix(f, "alpha: deleted") {
					t.Errorf("%+v, open %v: footer = %q, want the file deleted first", keys, open, f)
				}
			}
		}
	}
}

// The file deleted and a long name give way to the install, so that a narrow
// terminal has it.
func TestANarrowDeleteNoteKeepsTheInstall(t *testing.T) {
	for _, tc := range []struct {
		width      int
		name, want string
	}{
		{80, "alpha", "alpha: deleted; " + setupNote},
		{60, "alpha", "alpha: deleted; run revier setup install to update the de…"},
		{60, "customer-portal-frontend-v2", ": deleted; run revier setup install to"},
	} {
		m, _ := diffProjects(t, hosttest.NewRuntime("rt"), map[string]string{tc.name: "f9"})
		m, _ = press(resize(m, tc.width, 20), "alt+delete")
		if m, _ = press(m, "y"); !strings.Contains(footer(m), tc.want) {
			t.Errorf("%s at %d: footer = %q, want %q", tc.name, tc.width, footer(m), tc.want)
		}
	}
}

// A clone that ended during the close of a delete is said after the delete's own
// words.
func TestACloneThatEndsDuringADeleteIsSaidAfterIt(t *testing.T) {
	for _, whole := range []bool{false, true} {
		rt := hosttest.NewRuntime("rt")
		rt.Add("diff alpha", "less")
		m, projects := diffProjects(t, rt, map[string]string{"alpha": "f9", "beta": ""})
		if !whole {
			m, _ = press(m, "alt+t")
			m, _ = press(m, "down")
		}
		m, cmd := press(m, "alt+delete")
		m, walk := press(run(m, cmd), "enter")
		m, _ = m.Cloned(projects[1], nil)
		if f := footer(run(m, walk)); !strings.Contains(f, setupNote+"; beta is cloned; Enter opens it") {
			t.Errorf("whole project %v: footer = %q, want the install and then the clone", whole, f)
		}
	}
}
