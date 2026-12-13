package tui_test

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/hk9890/revier/internal/checkout"
	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/testenv"
	"github.com/hk9890/revier/internal/tui"
	"github.com/hk9890/revier/pkg/revier"
)

// runningAlpha is fileWorld of the project alpha, whose session runs.
func runningAlpha(t *testing.T) (*hosttest.FakeRuntime, tui.Model, string) {
	t.Helper()
	rt := hosttest.NewRuntime("rt")
	rt.Add("session:alpha", "sh")
	projects, dir := onDisk(t, []string{"alpha"}, nil, nil)
	return rt, resize(refreshed(t, &core.Core{Runtime: rt, View: rt}, projects, stateWith(t, nil), nil), 120, 20), dir
}

// Delete asks first and names the file it will remove; "y" removes the file
// and the row, and the footer names the file deleted.
func TestDeleteAsksAndThenRemovesTheFile(t *testing.T) {
	_, m, dir := fileWorld(t, "alpha", "beta")

	m, _ = press(m, "alt+d")
	if f := footer(m); !strings.Contains(f, "delete alpha?") || !strings.Contains(f, "alpha.toml") {
		t.Fatalf("footer = %q, want the question naming the file", f)
	}
	if _, err := os.Stat(filepath.Join(dir, "alpha.toml")); err != nil {
		t.Fatal("the file went before the answer")
	}

	// A survey already under way when the file goes answers afterwards, with
	// the project list it started from.
	inFlight := m.Survey()

	m, _ = press(m, "y")
	if _, err := os.Stat(filepath.Join(dir, "alpha.toml")); !os.IsNotExist(err) {
		t.Errorf("alpha.toml is still there: %v", err)
	}
	list := func(m tui.Model) string { r := rows(m); return strings.Join(r[:len(r)-1], "\n") }
	if got := list(m); strings.Contains(got, "alpha") || !strings.Contains(got, "beta") {
		t.Errorf("rows = %q, want alpha gone and beta kept", got)
	}
	if foot := footer(m); !strings.Contains(foot, "alpha: deleted ") || !strings.HasSuffix(foot, "alpha.toml") {
		t.Errorf("footer = %q, want the file deleted named", foot)
	}
	if got := list(run(m, inFlight)); strings.Contains(got, "alpha") {
		t.Errorf("rows after the late survey = %q, want alpha to stay gone", got)
	}
}

// On a narrow terminal the delete question keeps the key it asks for: the
// file's path gives way in the middle, and its name stays.
func TestANarrowDeleteQuestionKeepsItsKeys(t *testing.T) {
	_, m, _ := fileWorld(t, "alpha")
	m, _ = press(resize(m, 80, 20), "alt+d")
	f := footer(m)
	for _, want := range []string{"delete alpha?", "…", "alpha.toml", "y delete", "any other key keep"} {
		if !strings.Contains(f, want) {
			t.Errorf("footer = %q, want %q", f, want)
		}
	}
}

// On a narrow terminal the note that names the file deleted gives way in
// the file's directories, and the file's name stays.
func TestANarrowDeleteNoteKeepsTheFilesName(t *testing.T) {
	_, m, _ := fileWorld(t, "alpha")
	m, _ = press(resize(m, 60, 20), "alt+d")
	m, _ = press(m, "y")
	f := footer(m)
	if !strings.Contains(f, "alpha: deleted ") || !strings.Contains(f, "…") || !strings.HasSuffix(f, "/alpha.toml") {
		t.Errorf("footer = %q, want the path cut in its middle and the file's name whole", f)
	}
	fits(t, m, 60)
}

// The cursor stays where it was: on the row that moves up into the deleted
// one's place, not at the top of the list.
func TestDeleteLeavesTheCursorOnTheRowThatTookThePlace(t *testing.T) {
	_, m, _ := fileWorld(t, "alpha", "bravo", "charlie", "delta")

	m, _ = press(m, "down")
	m, _ = press(m, "down")
	if row := selectedRow(t, m); !strings.Contains(row, "charlie") {
		t.Fatalf("selected %q before the delete, want charlie", row)
	}
	m, _ = press(m, "alt+d")
	m, _ = press(m, "y")

	if row := selectedRow(t, m); !strings.Contains(row, "delta") {
		t.Errorf("selected %q, want delta, the row that took charlie's place", row)
	}
}

// Deleting the last row has no row under it to take its place, so the cursor
// takes the one above: the new last row.
func TestDeletingTheLastRowLeavesTheCursorOnTheNewLastRow(t *testing.T) {
	_, m, _ := fileWorld(t, "alpha", "bravo", "charlie")

	m, _ = press(m, "end")
	if row := selectedRow(t, m); !strings.Contains(row, "charlie") {
		t.Fatalf("selected %q before the delete, want charlie", row)
	}
	m, _ = press(m, "alt+d")
	m, _ = press(m, "y")

	if row := selectedRow(t, m); !strings.Contains(row, "bravo") {
		t.Errorf("selected %q, want bravo, the new last row", row)
	}
}

// Any answer but "y" keeps the project, and the key is not acted on: an
// Enter meant as "no" must not open the project.
func TestDeleteDeclinedKeepsTheFileAndDoesNothingElse(t *testing.T) {
	rt, m, dir := fileWorld(t, "alpha")

	m, _ = press(m, "alt+d")
	m, cmd := press(m, "enter")
	if cmd != nil {
		cmd()
	}
	if _, err := os.Stat(filepath.Join(dir, "alpha.toml")); err != nil {
		t.Errorf("alpha.toml went on a declined delete: %v", err)
	}
	if len(rt.Opened) != 0 {
		t.Errorf("the declining key opened %v", rt.Opened)
	}
	if strings.Contains(footer(m), "delete alpha?") {
		t.Errorf("footer = %q, want the question gone", footer(m))
	}
}

// A project with anything running is closed first, after a confirm that
// names the delete, and its file goes once everything closed: no window
// outlives the only entry that can reach it.
func TestDeleteClosesARunningProjectFirst(t *testing.T) {
	rt, m, dir := runningAlpha(t)

	m, cmd := press(m, "alt+d")
	m = run(m, cmd)
	if sub := lines(m)[2]; !strings.Contains(sub, "Close and delete alpha?") {
		t.Fatalf("subtitle = %q, want the confirm naming the delete", sub)
	}
	// y is no answer here: the confirm takes enter on its first row.
	m, _ = press(m, "y")
	if _, err := os.Stat(filepath.Join(dir, "alpha.toml")); err != nil {
		t.Fatalf("the file went before the confirm: %v", err)
	}

	m, cmd = press(m, "enter")
	m = run(m, cmd)
	if len(rt.Closed) != 1 {
		t.Errorf("runtime closed %v, want the workspace", rt.Closed)
	}
	if _, err := os.Stat(filepath.Join(dir, "alpha.toml")); !os.IsNotExist(err) {
		t.Errorf("alpha.toml is still there: %v", err)
	}
	if bar := barLine(m); !strings.Contains(bar, "sessions s") {
		t.Errorf("bar = %q, want the surface back", bar)
	}
}

// A delete closes what runs of the project in the terminal, as del does, and
// leaves its window open (decisions/0214); then the file goes.
func TestDeleteClosesTheWorkspaceAndLeavesTheWindow(t *testing.T) {
	wm := hosttest.New("wm")
	ref := wm.Add("Pull requests", "chromium")
	projects, dir := onDisk(t, []string{"alpha"}, nil, nil)
	rt := hosttest.NewRuntime("rt")
	home := rt.Add("session:alpha", "kitty")
	c := &core.Core{Runtime: rt, View: rt, Window: wm}
	root := stateWith(t, map[revier.ProjectName][]revier.TargetRef{"alpha": {ref}})
	m := resize(refreshed(t, c, projects, root, nil), 120, 20)

	m, cmd := press(m, "alt+delete")
	m = run(m, cmd)
	m, cmd = press(m, "enter")
	m = run(m, cmd)
	if !slices.Equal(rt.Closed, []revier.TargetRef{home}) || len(wm.Closed) != 0 {
		t.Errorf("closed instances %v and windows %v, want the workspace alone", rt.Closed, wm.Closed)
	}
	if _, err := os.Stat(filepath.Join(dir, "alpha.toml")); !os.IsNotExist(err) {
		t.Errorf("alpha.toml is still there: %v; footer %q", err, footer(m))
	}
}

// A delete of a project whose only open thing is a window asks, closes
// nothing, and removes the file: the window stays open (decisions/0214).
func TestDeleteLeavesAnAttachedWindowOpenAndRemovesTheFile(t *testing.T) {
	wm := hosttest.New("wm")
	ref := wm.Add("Pull requests", "chromium")
	projects, dir := onDisk(t, []string{"alpha"}, nil, nil)
	rt := hosttest.NewRuntime("rt")
	c := &core.Core{Runtime: rt, Window: wm}
	root := stateWith(t, map[revier.ProjectName][]revier.TargetRef{"alpha": {ref}})
	m := resize(refreshed(t, c, projects, root, nil), 120, 20)

	m, cmd := press(m, "alt+delete")
	m = run(m, cmd)
	if f := footer(m); !strings.Contains(f, "delete alpha?") {
		t.Fatalf("footer = %q, want the question", f)
	}
	m, _ = press(m, "y")
	if len(wm.Closed) != 0 || len(rt.Closed) != 0 {
		t.Errorf("closed windows %v and instances %v, want nothing", wm.Closed, rt.Closed)
	}
	if _, err := os.Stat(filepath.Join(dir, "alpha.toml")); !os.IsNotExist(err) {
		t.Errorf("alpha.toml is still there: %v; footer %q", err, footer(m))
	}
}

// Esc on the confirm keeps both the project's windows and its file.
func TestDeleteDeclinedOnTheConfirmClosesNothing(t *testing.T) {
	rt, m, dir := runningAlpha(t)

	m, cmd := press(m, "alt+d")
	m = run(m, cmd)
	m, _ = press(m, "esc")
	if len(rt.Closed) != 0 {
		t.Errorf("runtime closed %v, want nothing", rt.Closed)
	}
	if _, err := os.Stat(filepath.Join(dir, "alpha.toml")); err != nil {
		t.Errorf("alpha.toml went on a declined delete: %v", err)
	}
	if bar := barLine(m); !strings.Contains(bar, "sessions s") {
		t.Errorf("bar = %q, want the surface back", bar)
	}
}

// A raise drops the confirm of a close and delete still asked from before the
// hide, as it drops a delete question: the first key on the raised popup
// closes and deletes nothing.
func TestARaiseDropsACloseAndDeleteAskedBeforeTheHide(t *testing.T) {
	rt, m, dir := runningAlpha(t)
	m, cmd := press(m, "alt+d")
	m = run(m, cmd)
	if sub := lines(m)[2]; !strings.Contains(sub, "Close and delete alpha?") {
		t.Fatalf("subtitle = %q, want the confirm naming the delete", sub)
	}

	m = m.Raised()
	if sub := lines(m)[2]; strings.Contains(sub, "Close and delete alpha?") {
		t.Errorf("subtitle = %q after the raise, want the confirm gone", sub)
	}
	m, cmd = press(m, "enter")
	if cmd != nil {
		run(m, cmd)
	}
	if len(rt.Closed) != 0 {
		t.Errorf("runtime closed %v on the first key after the raise, want nothing", rt.Closed)
	}
	if _, err := os.Stat(filepath.Join(dir, "alpha.toml")); err != nil {
		t.Errorf("alpha.toml went on the first key after the raise: %v", err)
	}
}

// The plan of a close and delete asked before the hide asks nothing when it
// lands after the raise: its press is no longer the last.
func TestARaiseDropsACloseAndDeletePlannedBeforeTheHide(t *testing.T) {
	_, m, _ := runningAlpha(t)
	m, plan := press(m, "alt+d")

	m = run(m.Raised(), plan)
	if sub := lines(m)[2]; strings.Contains(sub, "Close and delete alpha?") {
		t.Errorf("subtitle = %q after the plan landed past the raise, want no confirm", sub)
	}
}

// The pane shows where a project was cloned from.
func TestDetailPaneShowsTheGitURL(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	projects, _ := onDisk(t, []string{"alpha"}, nil, map[string]string{"alpha": "git@github.com:hk9890/alpha.git"})
	m := resize(refreshed(t, &core.Core{Runtime: rt, View: rt}, projects, stateWith(t, nil), nil), 140, 30)
	if body := pane(m); !strings.Contains(body, "git@github.com:hk9890/alpha.git") {
		t.Errorf("pane = %q, want the git URL", body)
	}
}

// A missing directory says what Enter will do about it: clone, when the file
// says from where, and otherwise which field is missing.
func TestDetailPaneSaysWhatEnterDoesForAMissingDirectory(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	gone := map[string]string{"cloneable": "/nowhere/a", "stuck": "/nowhere/b"}
	projects, _ := onDisk(t, []string{"cloneable", "stuck"}, gone, map[string]string{"cloneable": "/srv/git/a.git"})
	m := resize(refreshed(t, &core.Core{Runtime: rt, View: rt}, projects, stateWith(t, nil), nil), 140, 30)

	if body := pane(m); !strings.Contains(body, "Enter: clone and open") {
		t.Errorf("pane = %q, want the clone offered", body)
	}
	m, _ = press(m, "down")
	if body := pane(m); !strings.Contains(body, "No git_url") {
		t.Errorf("pane = %q, want the missing field named", body)
	}
}

// After a clone that failed, the pane says why in git's words, in place of
// the same offer that failed, until a clone succeeds.
func TestDetailPaneSaysWhyTheLastCloneFailed(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	projects, _ := onDisk(t, []string{"cloneable"}, map[string]string{"cloneable": "/nowhere/a"},
		map[string]string{"cloneable": "/srv/git/a.git"})
	m := resize(refreshed(t, &core.Core{Runtime: rt, View: rt}, projects, stateWith(t, nil), nil), 140, 30)

	m, _ = m.Cloned(projects[0], &checkout.CloneError{Project: "cloneable", URL: "/srv/git/a.git", Reason: "fatal: repository '/srv/git/a.git' does not exist"})
	body := pane(m)
	if !strings.Contains(body, "Clone failed: fatal: repository") || !strings.Contains(body, "Enter: clone again") {
		t.Errorf("pane = %q, want git's reason and the retry", body)
	}
	if strings.Contains(body, "Enter: clone and open") || strings.Contains(body, "cannot clone") {
		t.Errorf("pane = %q, want the reason alone, not the offer that failed or the whole error", body)
	}

	m, _ = m.Cloned(projects[0], nil)
	if body := pane(m); strings.Contains(body, "Clone failed") {
		t.Errorf("pane = %q after a clone that succeeded, want the failure gone", body)
	}
}

// A clone refused before git ran is refused again until the file changes, so
// the pane says why and offers no retry.
func TestDetailPaneOffersNoRetryOfARefusedClone(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	projects, _ := onDisk(t, []string{"cloneable"}, map[string]string{"cloneable": "/nowhere/a"},
		map[string]string{"cloneable": "/srv/git/a.git"})
	m := resize(refreshed(t, &core.Core{Runtime: rt, View: rt}, projects, stateWith(t, nil), nil), 140, 30)

	m, _ = m.Cloned(projects[0], errors.New(`project "cloneable": /nowhere/a exists and is not a directory`))
	body := pane(m)
	if !strings.Contains(body, "Clone failed: project") {
		t.Errorf("pane = %q, want the refusal", body)
	}
	if strings.Contains(body, "Enter: clone") {
		t.Errorf("pane = %q, want no retry offered", body)
	}
}

// A git_url that is a page link is said in the pane before Enter is pressed,
// in place of an offer to clone it.
func TestDetailPaneSaysAPageLinkCannotBeCloned(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	projects, _ := onDisk(t, []string{"paged"}, map[string]string{"paged": "/nowhere/a"},
		map[string]string{"paged": "https://github.com/o/r/tree/main/paged"})
	m := resize(refreshed(t, &core.Core{Runtime: rt, View: rt}, projects, stateWith(t, nil), nil), 160, 30)

	body := pane(m)
	if !strings.Contains(body, "not a clone URL") || !strings.Contains(body, "https://github.com/o/r\n") {
		t.Errorf("pane = %q, want the page refused and the repository named", body)
	}
	if strings.Contains(body, "Enter: clone") {
		t.Errorf("pane = %q, want no clone offered", body)
	}
}

// Enter on a project whose directory is missing clones before anything
// launches: nothing may open into a directory that is not there yet. The
// surface stays on the screen while the clone runs, and its footer names it:
// handed the terminal, git wrote over the surface.
func TestEnterOnAMissingDirectoryClonesBeforeLaunching(t *testing.T) {
	testenv.NoTools(t)
	rt := hosttest.NewRuntime("rt")
	projects, _ := onDisk(t, []string{"cloneable"}, map[string]string{"cloneable": "/nowhere/a"},
		map[string]string{"cloneable": "/srv/git/a.git"})
	m := resize(refreshed(t, &core.Core{Runtime: rt, View: rt}, projects, stateWith(t, nil), nil), 160, 20)

	m, cmd := press(m, "enter")
	if cmd == nil {
		t.Fatal("want the clone command")
	}
	if foot := footer(m); !strings.Contains(foot, "cloning cloneable") || !strings.Contains(screen(m), "cloneable") {
		t.Errorf("footer = %q, want the surface up and the clone named", foot)
	}
	// Enter is refused while the clone runs, so the pane offers it no more.
	if body := pane(m); strings.Contains(body, "Enter: clone") || !strings.Contains(body, "Cloning; it opens once the clone is done") {
		t.Errorf("pane = %q, want the clone said running and no Enter offered", body)
	}
	cmd() // the clone, which fails: /nowhere cannot be made, and no git is on PATH
	if len(rt.Opened) != 0 {
		t.Errorf("runtime Opened = %v before the clone", rt.Opened)
	}
}

// del on the row of the project whose clone runs cancels the clone: the
// footer offers it while the clone runs and says it once git is done. A
// cancelled clone is no failure, and Enter clones again.
func TestDelOnTheCloningRowCancelsTheClone(t *testing.T) {
	testenv.NoTools(t)
	rt := hosttest.NewRuntime("rt")
	projects, _ := onDisk(t, []string{"cloneable"}, map[string]string{"cloneable": "/nowhere/a"},
		map[string]string{"cloneable": "/srv/git/a.git"})
	m := resize(refreshed(t, &core.Core{Runtime: rt, View: rt}, projects, stateWith(t, nil), nil), 160, 20)

	m, clone := press(m, "enter")
	if foot := footer(m); !strings.Contains(foot, "cloning cloneable… del cancel clone") {
		t.Errorf("footer = %q, want del offered to cancel the clone", foot)
	}
	m, _ = press(m, "delete")
	if foot := footer(m); !strings.Contains(foot, "cancelling the clone of cloneable…") {
		t.Errorf("footer = %q after del, want the clone said ending", foot)
	}
	m, _ = deliver(m, clone)
	if foot := footer(m); !strings.Contains(foot, "the clone of cloneable is cancelled; Enter clones it again") {
		t.Errorf("footer = %q once git is done, want the clone said cancelled", foot)
	}
	if body := pane(m); !strings.Contains(body, "Enter: clone") {
		t.Errorf("pane = %q, want the clone offered again and no failure", body)
	}
	if m, cmd := press(m, "enter"); cmd == nil || !strings.Contains(footer(m), "cloning cloneable") {
		t.Errorf("footer = %q, want Enter to clone again", footer(m))
	}
}

// With no git_url there is nothing to clone, and Enter refuses as `revier
// open` does, naming the field: opened anyway, the workspace and its agent
// would start in whatever directory the runtime falls back to.
func TestEnterOnAMissingDirectoryWithoutGitURLOpensNothing(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	projects, _ := onDisk(t, []string{"stuck"}, map[string]string{"stuck": "/nowhere/b"}, nil)
	m := resize(refreshed(t, &core.Core{Runtime: rt, View: rt}, projects, stateWith(t, nil), nil), 160, 20)

	m, cmd := press(m, "enter")
	if cmd != nil {
		cmd()
	}
	if len(rt.Opened) != 0 {
		t.Errorf("runtime Opened = %v for a directory that is not there", rt.Opened)
	}
	if f := footer(m); !strings.Contains(f, "git_url") {
		t.Errorf("footer = %q, want the missing field named", f)
	}
}

// While a delete waits for its answer, the wheel does not move the highlight:
// the question names one project, and the row under it has to stay that one.
func TestTheWheelHoldsStillWhileADeleteIsAsked(t *testing.T) {
	_, m, _ := fileWorld(t, "alpha", "beta")
	before := selectedRow(t, m)

	m, _ = press(m, "alt+d")
	m = wheel(m, 5, tea.MouseWheelDown)
	if row := selectedRow(t, m); row != before {
		t.Errorf("selected %q while the delete was asked, want %q", row, before)
	}
	if f := footer(m); !strings.Contains(f, "delete alpha?") {
		t.Errorf("footer = %q, want the question still open", f)
	}
}

// ctrl+c quits at a delete question, as it does on every screen: it does not
// only answer no.
func TestCtrlCQuitsAtADeleteQuestion(t *testing.T) {
	asked := map[string]func(t *testing.T) tui.Model{
		"a project": func(t *testing.T) tui.Model {
			_, m, _ := fileWorld(t, "alpha")
			m, _ = press(m, "alt+d")
			return m
		},
		"a shared target": func(t *testing.T) tui.Model {
			m, _ := targetsSurface(t)
			m, _ = press(onTargetRow(m, 1), "alt+d")
			return m
		},
		"an action": func(t *testing.T) tui.Model {
			configRoot(t, syncConfig)
			_, _, c, projects := world(t, 1)
			m := resize(refreshed(t, c, projects, stateWith(t, nil), []config.Action{syncAction}), 120, 30)
			m, _ = press(onActionRow(m, 0), "alt+d")
			return m
		},
		"a project's target": func(t *testing.T) tui.Model {
			m, _, _ := projectSurface(t, demoProject, hosttest.NewRuntime("rt"))
			m, _ = press(m, "alt+e")
			m = downs(m, 4) // editor, overridden
			m, _ = press(m, "alt+d")
			return m
		},
	}
	for what, ask := range asked {
		t.Run(what, func(t *testing.T) {
			m := ask(t)
			if f := footer(m); !strings.Contains(f, "y delete") && !strings.Contains(f, "y unlink") {
				t.Fatalf("footer = %q, want the question", f)
			}
			if _, cmd := send(m, tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}); cmd == nil || cmd() != (tea.QuitMsg{}) {
				t.Error("ctrl+c at the question did not quit")
			}
		})
	}
}

// git makes the directory as the clone starts, so a survey during the clone
// finds it there. A second Enter is still refused, and opens nothing in a
// checkout that is half there, and the pane still says the clone runs.
func TestASecondEnterDuringTheCloneOpensNothing(t *testing.T) {
	testenv.NoTools(t)
	rt := hosttest.NewRuntime("rt")
	path := filepath.Join(t.TempDir(), "a")
	projects, _ := onDisk(t, []string{"cloneable"}, map[string]string{"cloneable": path},
		map[string]string{"cloneable": "/srv/git/a.git"})
	m := resize(refreshed(t, &core.Core{Runtime: rt, View: rt}, projects, stateWith(t, nil), nil), 160, 20)

	m, cmd := press(m, "enter")
	if cmd == nil {
		t.Fatal("want the clone command")
	}
	if err := os.Mkdir(path, 0o755); err != nil {
		t.Fatal(err)
	}
	m = survey(m)
	if body := pane(m); !strings.Contains(body, "Cloning; it opens once the clone is done") {
		t.Errorf("pane = %q with the directory there, want the clone said running", body)
	}
	m, cmd = press(m, "enter")
	runAll(cmd)
	if len(rt.Opened) != 0 {
		t.Errorf("runtime Opened = %v during the clone, want nothing opened", rt.Opened)
	}
	if foot := footer(m); !strings.Contains(foot, "still cloning") {
		t.Errorf("footer = %q, want the second Enter refused", foot)
	}
}

// A clone that ends while a shutdown runs opens nothing: the walk would
// close it again, or count it wrong. Once the walk is done, the footer says
// the clone is.
func TestACloneThatEndsDuringAShutdownOpensNothing(t *testing.T) {
	rt, _, c, projects := world(t, 2)
	for i := range projects {
		projects[i].Path = t.TempDir()
	}
	m := fullShutdownPlanned(t, c, projects, stateWith(t, nil))
	m, walk := press(m, "enter")
	opened := len(rt.Opened)

	m, cmd := m.Cloned(projects[0], nil)
	runAll(cmd)
	if len(rt.Opened) != opened {
		t.Errorf("runtime Opened = %v, want nothing opened during the shutdown", rt.Opened[opened:])
	}
	m, _ = deliver(m, walk)
	if foot := footer(m); !strings.Contains(foot, "project-00 is cloned; Enter opens it") {
		t.Errorf("footer = %q after the walk, want the clone said done", foot)
	}
}

// A clone of a project whose file went while git ran opens nothing, and the
// footer says why.
func TestACloneOfAProjectThatWentOpensNothing(t *testing.T) {
	rt, _, c, projects := world(t, 1)
	m := resize(refreshed(t, c, projects, stateWith(t, nil), nil), 160, 20)
	gone := core.Project{Project: revier.Project{Name: "gone", Path: t.TempDir(), Targets: projects[0].Targets}}

	m, cmd := m.Cloned(gone, nil)
	runAll(cmd)
	if len(rt.Opened) != 0 {
		t.Errorf("runtime Opened = %v, want nothing opened for a project that went", rt.Opened)
	}
	if foot := footer(m); !strings.Contains(foot, "gone is cloned; its project file is gone") {
		t.Errorf("footer = %q, want the clone said done and why nothing opens", foot)
	}
}

// A screen opened while a clone runs keeps its key legend: the clone is said
// on the surface it started from.
func TestAScreenOverARunningCloneKeepsItsKeys(t *testing.T) {
	testenv.NoTools(t)
	rt := hosttest.NewRuntime("rt")
	projects, _ := onDisk(t, []string{"cloneable"}, map[string]string{"cloneable": "/nowhere/a"},
		map[string]string{"cloneable": "/srv/git/a.git"})
	m := resize(refreshed(t, &core.Core{Runtime: rt, View: rt}, projects, stateWith(t, nil), nil), 160, 20)

	m, _ = press(m, "enter")
	m, _ = press(m, "alt+c")
	if foot := footer(m); strings.Contains(foot, "cloning") || !strings.Contains(foot, "esc") {
		t.Errorf("footer = %q on the config screen, want its keys", foot)
	}
	m, _ = press(m, "esc")
	if foot := footer(m); !strings.Contains(foot, "cloning cloneable") {
		t.Errorf("footer = %q back on the surface, want the clone named", foot)
	}
}

// A clone that ends while a close runs opens nothing, and the footer says
// so after the close's own word, which does not take its place. Both wait
// for the survey after the close.
func TestACloneThatEndsDuringACloseIsSaidAfterIt(t *testing.T) {
	rt, _, c, projects := world(t, 2)
	for i := range projects {
		projects[i].Path = t.TempDir()
	}
	m := resize(refreshed(t, c, projects, stateWith(t, nil), nil), 150, 30)
	m, cmd := press(m, "delete")
	m = run(m, cmd)
	m, _ = press(m, "up")
	m, walk := press(m, "enter")
	opened := len(rt.Opened)

	m, cmd = m.Cloned(projects[0], nil)
	runAll(cmd)
	if len(rt.Opened) != opened {
		t.Errorf("runtime Opened = %v, want nothing opened during the close", rt.Opened[opened:])
	}
	m, cmd = deliver(m, walk)
	m = run(m, cmd)
	if foot := footer(m); !strings.Contains(foot, "the close is complete; project-00 is cloned; Enter opens it") {
		t.Errorf("footer = %q after the close, want its word and the clone said done", foot)
	}
}
