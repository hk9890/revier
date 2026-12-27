package tui_test

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/session"
	"github.com/hk9890/revier/internal/state"
	"github.com/hk9890/revier/internal/tui"
	"github.com/hk9890/revier/pkg/revier"
)

// opened reports a realization of that name opened on the runtime.
func opened(rt *hosttest.FakeRuntime, name string) bool {
	return slices.ContainsFunc(rt.Opened, func(r revier.Realization) bool { return r.Name == name })
}

// After a full shutdown the first screen is the start dialog: when revier was
// shut down, what the session it saved holds, and the four ways on.
func TestTheStartDialogOffersTheRestoreAfterAFullShutdown(t *testing.T) {
	m, _, _, _ := shutDownWorld(t)

	if sub := lines(m)[2]; !strings.Contains(sub, "revier was shut down at 2026-09-15 18:30.") {
		t.Errorf("subtitle = %q, want when revier was shut down", sub)
	}
	if p := pane(m); !strings.Contains(p, "1 project · 1 target · 1 agent") {
		t.Errorf("pane = %q, want what was saved", p)
	}
	body := strings.Join(rows(m), "\n")
	for _, want := range []string{"Restore this session", "Pick another session", "Start fresh", "Not now"} {
		if !strings.Contains(body, want) {
			t.Errorf("rows lack %q:\n%s", want, body)
		}
	}
}

// startDialog is the start dialog on a terminal of that size, over a session of
// that name that holds that many projects, and the session's ID.
func startDialog(t *testing.T, name string, holds, w, h int) (tui.Model, string) {
	t.Helper()
	_, _, c, projects := world(t, 2)
	root := t.TempDir()
	var held []session.Project
	for i := range holds {
		held = append(held, homeOf(fmt.Sprintf("project-%02d", i)))
	}
	s := saved(t, root, name, 10, held...)
	shutDownAt(t, root, time.Date(2026, 9, 15, 18, 30, 0, 0, time.Local), s.ID)
	return resize(refreshed(t, c, projects, root), w, h), s.ID
}

// The pane of the start dialog ends with the projects of the session it
// offers, and has the session's ID once: as the title of a session with no
// name, and in a row of its own under a name.
func TestTheStartDialogsPaneNamesTheProjectsAndTheIDOnce(t *testing.T) {
	for _, tc := range []struct{ name, title, row string }{
		{"", "2026-09-15T18-10-00", ""},
		{"work", "work", "ID       2026-09-15T18-10-00"},
	} {
		m, id := startDialog(t, tc.name, 5, 120, 36)
		p := pane(m)
		if got, _, _ := strings.Cut(p, "\n"); got != tc.title {
			t.Errorf("session %q: pane title = %q, want %q", tc.name, got, tc.title)
		}
		if strings.Count(p, id) != 1 || !strings.Contains(p, tc.row) {
			t.Errorf("session %q: pane = %q, want the ID once and the row %q", tc.name, p, tc.row)
		}
		names := "project-00, project-01, project-02, project-03, project-04"
		if _, under, ok := strings.Cut(p, "Projects ─"); !ok || !strings.HasSuffix(strings.Join(strings.Fields(under), " "), names) {
			t.Errorf("session %q: pane = %q, want it to end with the projects %q", tc.name, p, names)
		}
	}
}

// namedOrCounted fails unless the text names every project of the session or
// counts it in its last line, and cuts at least one.
func namedOrCounted(t *testing.T, text string, holds int) {
	t.Helper()
	text = strings.TrimSpace(text)
	last := text[strings.LastIndex(text, "\n")+1:]
	at := strings.LastIndex(last, "… ")
	var left int
	if at < 0 {
		t.Fatalf("last line = %q, want it to end with the count of the rest", last)
	}
	if _, err := fmt.Sscanf(last[at:], "… %d more", &left); err != nil || !strings.HasSuffix(last, " more") {
		t.Fatalf("last line = %q, want it to end with the count of the rest", last)
	}
	if named := strings.Count(text, "project-"); left == 0 || named+left != holds {
		t.Errorf("%d projects named and %d counted of %d:\n%s", named, left, holds, text)
	}
}

// A session with more projects than the pane has room for ends the pane with
// the count of the rest, cut at a name.
func TestTheStartDialogsPaneCountsTheProjectsItHasNoRoomFor(t *testing.T) {
	m, _ := startDialog(t, "", 60, 120, 28)
	namedOrCounted(t, pane(m), 60)
}

// On a terminal too narrow for the pane, the session's title, what it holds and
// its projects stand under the choices. Beside a pane they do not stand twice.
func TestAStartDialogWithNoPaneSaysWhatTheRestoreOpens(t *testing.T) {
	for _, name := range []string{"", "work"} {
		m, id := startDialog(t, name, 3, 80, 24)
		var body []string
		for _, line := range rows(m) {
			body = append(body, strings.TrimSpace(line))
		}
		want := []string{"Not now", "", cmp.Or(name, id), "3 projects · 3 targets · 0 agents", "project-00, project-01, project-02", ""}
		if len(body) < 9 || !slices.Equal(body[3:9], want) {
			t.Errorf("session %q: rows = %q, want them to go on with %q", name, body, want)
		}

		for _, line := range lines(resize(m, 120, 36)) {
			if left, _, _ := strings.Cut(line, "│"); strings.Contains(left, "project-00") || strings.Contains(left, "3 projects") {
				t.Errorf("session %q: line %q left of the pane, want what the session holds in the pane alone", name, left)
			}
		}
	}
}

// A terminal too short for the projects of the session cuts them, and never a
// choice, and says of no line that it is below: nothing scrolls to it.
func TestAShortStartDialogCutsTheProjectsAndNoChoice(t *testing.T) {
	m, _ := startDialog(t, "", 60, 60, 20)
	namedOrCounted(t, strings.TrimSuffix(screen(m), footer(m)), 60)
	for h := 10; h <= 20; h++ {
		m = resize(m, 60, h)
		if body := strings.Join(rows(m), "\n"); !strings.Contains(body, "Restore this session") || !strings.Contains(body, "Not now") || saysMore(m) {
			t.Errorf("height %d: rows = %q, want every choice and no mark for text below", h, body)
		}
	}
}

// A pane too short for one line of the projects has no heading for them either.
func TestAShortPaneOfTheStartDialogHasNoHeadingOverNothing(t *testing.T) {
	m, _ := startDialog(t, "work", 12, 120, 40)
	counted := 0
	for h := 12; h <= 24; h++ {
		p := strings.TrimSpace(pane(resize(m, 120, h)))
		if _, under, ok := strings.Cut(p, "Projects ─"); ok && !strings.Contains(under, "\n") {
			t.Errorf("height %d: pane = %q, want no heading with nothing under it", h, p)
		}
		if strings.HasSuffix(p, " more") {
			counted++
		}
	}
	if counted == 0 {
		t.Error("no height counts the projects it cuts, want one between none and all")
	}
}

// A session file that holds no project, as an edit by hand can leave it, gives
// the pane no heading for them.
func TestAStartDialogOverNoProjectHasNoHeadingForThem(t *testing.T) {
	m, _ := startDialog(t, "", 0, 120, 36)
	if p := pane(m); !strings.Contains(p, "Holds    0 projects") || strings.Contains(p, "Projects ─") {
		t.Errorf("pane = %q, want the count and no heading for the projects", p)
	}
}

// A project name as wide as the line is cut, and the names after it start their
// line with a name.
func TestAProjectNameAsWideAsTheLineStrandsNoComma(t *testing.T) {
	_, _, c, projects := world(t, 2)
	root := t.TempDir()
	for w := 30; w <= 44; w++ {
		s := saved(t, root, "", 10, homeOf(strings.Repeat("x", w-6)), homeOf(strings.Repeat("y", w-4)), homeOf(strings.Repeat("z", w-2)), homeOf("beta"))
		shutDownAt(t, root, time.Date(2026, 9, 15, 18, 30, 0, 0, time.Local), s.ID)
		m := resize(refreshed(t, c, projects, root), w, 24)
		for _, line := range rows(m) {
			if text := strings.TrimPrefix(line, " "); strings.HasPrefix(strings.TrimSpace(text), ",") || strings.HasSuffix(text, "beta") && !strings.HasPrefix(strings.TrimSpace(text), "beta") {
				t.Errorf("width %d: line %q, want it to start with a name", w, line)
			}
		}
	}
}

// The start dialog's line over the rule fits the list's column at 120
// columns, whole, and keeps a column of air before the pane's border.
func TestTheStartDialogTitleKeepsClearOfThePane(t *testing.T) {
	m, _, _, _ := shutDownWorld(t)
	m = resize(m, 120, 30)
	border := paneBorder(t, m)
	sub := []rune(lines(m)[2])
	if len(sub) <= border {
		t.Fatalf("subtitle line = %q, want the pane beside it", string(sub))
	}
	left := string(sub[:border])
	if !strings.Contains(left, "revier was shut down at 2026-09-15 18:30.") {
		t.Errorf("subtitle = %q, want when revier was shut down, whole, left of the pane", left)
	}
	if !strings.HasSuffix(left, " ") {
		t.Errorf("subtitle = %q, want a column of air before the pane's border", left)
	}
}

// With no full shutdown on record the surface opens on the projects.
func TestNoStartDialogWithoutAShutdown(t *testing.T) {
	_, _, c, projects := world(t, 2)
	m := resize(refreshed(t, c, projects, emptyState(t)), 150, 30)
	if bar := barLine(m); !strings.Contains(bar, "sessions s") {
		t.Errorf("bar = %q, want the surface", bar)
	}
}

// Restore takes the shutdown off the record before it opens anything, so a
// restore that never ends does not bring the dialog back, and the sessions
// screen shows the walk. It opens what the session recorded and ends on the
// project list.
func TestRestoreOnTheStartDialogClearsTheShutdownAndRestores(t *testing.T) {
	m, rt, root, _ := shutDownWorld(t)
	rt.OnOpen = func(revier.Realization) {
		if sd := shutDownOnRecord(t, root); sd != nil {
			t.Errorf("shutdown on record = %+v at the first open, want none", sd)
		}
	}
	m, cmd := restoreConfirmed(t, m)
	if bar := barLine(m); !strings.Contains(bar, "Sessions") {
		t.Errorf("bar = %q, want the sessions screen", bar)
	}
	if p := pane(m); !strings.Contains(p, "Restoring") {
		t.Errorf("pane = %q, want the walk shown", p)
	}
	m = run(m, cmd)
	if bar := barLine(m); !strings.Contains(bar, "sessions s") {
		t.Errorf("bar = %q, want the project list once the restore ended", bar)
	}
	if !opened(rt, "session:project-00") {
		t.Error("the restore did not open project-00's home")
	}
}

// Restore on the start dialog asks first while a workspace is open: Esc goes
// back to the dialog with the shutdown still on record and nothing opened,
// and Restore on the confirm restores.
func TestRestoreOnTheStartDialogAsksWhileAProjectIsOpen(t *testing.T) {
	m, rt, root, _ := shutDownWorld(t)
	m, cmd := press(m, "enter")
	if cmd != nil || len(rt.Opened) != 0 {
		t.Fatalf("Opened = %+v, want nothing opened before the confirm is answered", rt.Opened)
	}
	if sub := lines(m)[2]; !strings.Contains(sub, "1 project is open now.") {
		t.Errorf("subtitle = %q, want the restore confirm", sub)
	}

	m, _ = press(m, "esc")
	if bar := barLine(m); !strings.Contains(bar, "Welcome back") {
		t.Errorf("top line = %q, want the start dialog back", bar)
	}
	if sd := shutDownOnRecord(t, root); sd == nil {
		t.Error("no shutdown on record after the cancel, want it kept")
	}
	if len(rt.Opened) != 0 {
		t.Errorf("Opened = %+v, want nothing opened", rt.Opened)
	}

	m, cmd = restoreConfirmed(t, m)
	run(m, cmd)
	if !opened(rt, "session:project-00") {
		t.Error("the restore did not open project-00's home")
	}
}

// Restore on the start dialog restores at once while nothing is open.
func TestRestoreOnTheStartDialogRestoresAtOnceWhileNothingIsOpen(t *testing.T) {
	rt, _, c, projects := world(t, 2)
	closeAll(t, rt)
	root := t.TempDir()
	s := saved(t, root, "", 10, homeOf("project-00"))
	shutDownAt(t, root, time.Date(2026, 9, 15, 18, 30, 0, 0, time.Local), s.ID)
	m := resize(refreshed(t, c, projects, root), 150, 30)

	m, cmd := press(m, "enter")
	if p := pane(m); !strings.Contains(p, "Restoring") {
		t.Errorf("pane = %q, want the walk shown with no confirm", p)
	}
	run(m, cmd)
	if !opened(rt, "session:project-00") {
		t.Error("the restore did not open project-00's home")
	}
}

// A restore from the start dialog ends on the project list, with the cursor
// on the project the session was left on, and then raises the surface's own
// terminal over the windows it opened.
func TestARestoreFromTheStartDialogEndsOnTheListAndRaisesTheSurface(t *testing.T) {
	rt, _, c, projects := world(t, 2)
	self := rt.Add("revier", "kitty", revier.Panel{ID: "9", Kind: revier.PanelShell})
	c.Self = func(p revier.Panel) bool { return p.ID == "9" }
	root := t.TempDir()
	s, _, err := session.Save(root, session.Session{
		Current: "project-01", At: time.Date(2026, 9, 15, 18, 10, 0, 0, time.Local),
		Projects: []session.Project{homeOf("project-00"), homeOf("project-01")},
	})
	if err != nil {
		t.Fatal(err)
	}
	shutDownAt(t, root, time.Date(2026, 9, 15, 18, 30, 0, 0, time.Local), s.ID)
	m := resize(refreshed(t, c, projects, root), 150, 30)

	m, cmd := restoreConfirmed(t, m)
	m, raise := deliver(m, cmd)
	runAll(raise)

	if bar := barLine(m); !strings.Contains(bar, "sessions s") {
		t.Errorf("bar = %q, want the project list once the restore ended", bar)
	}
	wantSelected(t, m, "project-01", "the project the session was left on")
	if len(rt.Focuses) == 0 || rt.Focuses[len(rt.Focuses)-1] != self {
		t.Errorf("Focuses = %v, want the surface's terminal %v raised last", rt.Focuses, self)
	}
}

// A restore of a session that names a project it does not hold as the one it
// was left on, as the current project before it, leaves the cursor on no
// project the session does not hold: it ends on the first one it holds.
func TestARestoreOfASessionLeftOnAProjectItDoesNotHoldEndsOnOneItHolds(t *testing.T) {
	_, _, c, projects := world(t, 3)
	root := t.TempDir()
	if err := (&state.State{Current: "project-02"}).Save(root); err != nil {
		t.Fatal(err)
	}
	s, _, err := session.Save(root, session.Session{
		Current: "project-02", At: time.Date(2026, 9, 15, 18, 10, 0, 0, time.Local),
		Projects: []session.Project{homeOf("project-01"), homeOf("project-00")},
	})
	if err != nil {
		t.Fatal(err)
	}
	shutDownAt(t, root, time.Date(2026, 9, 15, 18, 30, 0, 0, time.Local), s.ID)
	m := resize(refreshed(t, c, projects, root), 150, 30)

	m, cmd := restoreConfirmed(t, m)
	m, raise := deliver(m, cmd)
	runAll(raise)

	wantSelected(t, m, "project-01", "the first project the session holds")
}

// A restore whose targets do not open still ends on the project list, and
// the footer names what did not open.
func TestARestoreWithTargetsThatFailEndsOnTheListAndSaysSo(t *testing.T) {
	m, rt, _, s := shutDownWorld(t)
	rt.OpenErr = errors.New("kitty refused")

	m, cmd := restoreConfirmed(t, m)
	m = run(m, cmd)

	if bar := barLine(m); !strings.Contains(bar, "sessions s") {
		t.Errorf("bar = %q, want the project list once the restore ended", bar)
	}
	if foot := footer(m); !strings.Contains(foot, "the restore of "+s.ID+": project-00:home did not open (alt+l for details)") {
		t.Errorf("footer = %q, want the target that did not open said", foot)
	}
}

// The start dialog opens with its keys in the footer, and not with what an
// earlier restore came to, which reads as an error of the dialog: on the raise,
// also after an end with no shutdown, and on a refresh.
func TestTheStartDialogOpensWithNoMessageOfAnEarlierRestore(t *testing.T) {
	for _, tc := range []struct {
		name  string
		again func(root, session string)
		opens func(tui.Model) tui.Model
	}{
		{"raise", func(root, session string) { shutDownAt(t, root, time.Now(), session) }, tui.Model.Raised},
		{"refresh", func(root, session string) { shutDownAt(t, root, time.Now(), session) }, survey},
		{"raise after an unclean end", func(root, session string) { setAside(t, root, session) }, tui.Model.Raised},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, rt, root, s := shutDownWorld(t)
			rt.OpenErr = errors.New("kitty refused")
			m, cmd := restoreConfirmed(t, m)
			m = run(m, cmd)
			if foot := footer(m); !strings.Contains(foot, "did not open") {
				t.Fatalf("footer = %q, want the restore's failure", foot)
			}

			tc.again(root, s.ID)
			m = tc.opens(m)
			if foot := footer(m); strings.Contains(foot, "did not open") || !strings.Contains(foot, "enter restore") {
				t.Errorf("footer = %q, want the dialog's keys", foot)
			}
		})
	}
}

// A restore that started nothing keeps the dialog of an unclean end, which the
// next refresh puts up. Its reason stays under that dialog, else nobody could
// read it.
func TestADialogHeldBackKeepsWhyTheRestoreDidNotStart(t *testing.T) {
	root := t.TempDir()
	uncleanEnd(t, root)
	m, rt := seenWorld(t, root)
	saved(t, root, "", 10, homeOf("project-00"))
	m, _ = press(m, "alt+s")
	m = seenSurvey(seenSurvey(m))
	rt.ProbeErr = errors.New("hc is not installed")
	m, cmd := press(m, "enter")
	if strings.Contains(barLine(m), "Restore") {
		m, cmd = press(m, "enter")
	}
	m = seenSurvey(run(m, cmd))
	if sub, foot := lines(m)[2], footer(m); !strings.Contains(sub, "What was open last changed") || !strings.Contains(foot, "hc is not installed") {
		t.Fatalf("subtitle %q, footer %q; want the dialog and why the restore did not start", sub, foot)
	}
}

// So does the dialog of a shutdown that another process recorded while the
// sessions screen was up. A shutdown recorded after the restore opens its dialog
// without it, and so does a raise.
func TestADialogOfAShutdownKeepsWhyTheRestoreBeforeItDidNotStart(t *testing.T) {
	const why = "hc is not installed"
	_, _, c, projects := world(t, 2)
	rt := c.Runtime.(*hosttest.FakeRuntime)
	for _, tc := range []struct {
		name  string
		held  bool
		opens func(tui.Model) tui.Model
		keeps bool
	}{
		{"held back", true, survey, true},
		{"held back, at a raise", true, tui.Model.Raised, false},
		{"recorded after", false, survey, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := emptyState(t)
			rt.ProbeErr = nil
			c.Ledger = nil
			s := saved(t, root, "", 10, homeOf("project-00"))
			m := resize(refreshed(t, c, projects, root), 150, 30)
			m, _ = press(m, "alt+s")
			if tc.held {
				shutDownAt(t, root, time.Now().Add(-time.Minute), s.ID)
			}
			rt.ProbeErr = errors.New(why)
			m, cmd := restoreConfirmed(t, m)
			m = run(m, cmd)
			if !tc.held {
				shutDownAt(t, root, time.Now().Add(time.Minute), s.ID)
			}
			m = tc.opens(m)
			if sub := lines(m)[2]; !strings.Contains(sub, "revier was shut down") {
				t.Fatalf("subtitle = %q, want the dialog", sub)
			}
			if foot := footer(m); strings.Contains(foot, why) != tc.keeps {
				t.Errorf("footer = %q, want the reason kept: %v", foot, tc.keeps)
			}
		})
	}
}

// The start dialog keeps an error that is not an earlier restore's: a press can
// fail just before a refresh finds the shutdown, and nothing else says so.
func TestTheStartDialogKeepsTheErrorOfAPress(t *testing.T) {
	_, _, c, projects := world(t, 2)
	root := emptyState(t)
	m := resize(refreshed(t, c, projects, root), 150, 30).WithErr(errors.New("go failed: project-00"))
	shutDownAt(t, root, time.Now(), "")
	m = survey(m)
	if sub := lines(m)[2]; !strings.Contains(sub, "revier was shut down") {
		t.Fatalf("subtitle = %q, want the dialog", sub)
	}
	if foot := footer(m); !strings.Contains(foot, "go failed: project-00") {
		t.Errorf("footer = %q, want the failed press", foot)
	}
}

// Where the runtime cannot be used, a restore opens nothing and says why once,
// and the shutdown stays on record: the next start offers it again.
func TestARestoreWithNoUsableRuntimeSaysWhyAndKeepsTheOffer(t *testing.T) {
	m, rt, root, s := shutDownWorld(t)
	rt.ProbeErr = errors.New("hc is not installed")

	m, cmd := restoreConfirmed(t, m)
	m = run(m, cmd)

	if foot := footer(m); !strings.Contains(foot, "the restore of "+s.ID+": hc is not installed (alt+l for details)") {
		t.Errorf("footer = %q, want the runtime's error", foot)
	}
	if len(rt.Opened) != 0 {
		t.Errorf("opened %v, want nothing", rt.Opened)
	}
	if shutDownOnRecord(t, root) == nil {
		t.Error("the shutdown is no longer on record, want it kept for the next start")
	}
}

// Start fresh takes the shutdown off the record and opens nothing; the
// saved session stays.
func TestStartFreshClearsTheShutdownOnly(t *testing.T) {
	m, rt, root, s := shutDownWorld(t)
	m, _ = press(m, "down")
	m, _ = press(m, "down")
	m, _ = press(m, "enter")
	if bar := barLine(m); !strings.Contains(bar, "sessions s") {
		t.Errorf("bar = %q, want the surface", bar)
	}
	if sd := shutDownOnRecord(t, root); sd != nil {
		t.Errorf("shutdown on record = %+v, want none", sd)
	}
	if all, _ := session.List(root); len(all) != 1 || all[0].ID != s.ID {
		t.Errorf("sessions = %+v, want the saved one kept", all)
	}
	if opened(rt, "session:project-00") {
		t.Error("something was opened, want nothing")
	}
}

// Not now, and Esc as well, quit and change nothing: the shutdown stays on
// record, and the next start offers the same dialog again.
func TestNotNowQuitsAndTheNextStartOffersTheDialogAgain(t *testing.T) {
	for _, keys := range [][]string{{"esc"}, {"down", "down", "down", "enter"}} {
		m, rt, root, _ := shutDownWorld(t)
		var cmd tea.Cmd
		for _, k := range keys {
			m, cmd = press(m, k)
		}
		if !quits(cmd) {
			t.Errorf("%v: the surface did not quit", keys)
		}
		st, err := state.Load(root)
		if err != nil {
			t.Fatal(err)
		}
		if st.ShutDown == nil {
			t.Errorf("%v: shutdown on record = %+v, want it kept", keys, st.ShutDown)
		}
		if opened(rt, "session:project-00") {
			t.Errorf("%v: something was opened, want nothing", keys)
		}

		_, _, c, projects := world(t, 2)
		next := resize(refreshed(t, c, projects, root), 150, 30)
		if sub := lines(next)[2]; !strings.Contains(sub, "revier was shut down at 2026-09-15 18:30.") {
			t.Errorf("%v: subtitle = %q at the next start, want the start dialog again", keys, sub)
		}
	}
}

// In the popup, Esc hides it and keeps the shutdown: the next raise offers
// the dialog again.
func TestEscHidesThePopupAndTheRaiseOffersTheDialogAgain(t *testing.T) {
	m, _, root, _ := shutDownWorld(t)
	m, cmd := press(m.WithPopup(), "esc")
	if cmd == nil {
		t.Fatal("no hide, want the popup hidden")
	}
	if sub := lines(m)[2]; strings.Contains(sub, "revier was shut down") {
		t.Errorf("subtitle = %q, want the dialog closed", sub)
	}
	if shutDownOnRecord(t, root) == nil {
		t.Error("no shutdown on record, want it kept")
	}
	if sub := lines(m.Raised())[2]; !strings.Contains(sub, "revier was shut down at 2026-09-15 18:30.") {
		t.Errorf("subtitle = %q after the raise, want the start dialog again", sub)
	}
}

// Pick another session is the sessions screen; the shutdown stays on record
// until something opens.
func TestPickAnotherSessionOpensTheSessionsScreen(t *testing.T) {
	m, _, root, _ := shutDownWorld(t)
	m, _ = press(m, "down")
	m, _ = press(m, "enter")
	if bar := barLine(m); !strings.Contains(bar, "Sessions") || !strings.Contains(bar, "shut down alt+q") {
		t.Errorf("bar = %q, want the sessions screen", bar)
	}
	if shutDownOnRecord(t, root) == nil {
		t.Error("no shutdown on record, want it kept until something opens")
	}
}

// A shutdown that saved no session offers none, though an older one is saved:
// that one is not what the shutdown closed.
func TestAShutdownThatSavedNoSessionOffersNone(t *testing.T) {
	_, _, c, projects := world(t, 2)
	root := t.TempDir()
	saved(t, root, "", 10, session.Project{Name: "project-00", Targets: []session.Target{{Name: "home"}}})
	shutDownAt(t, root, time.Now(), "")
	m := resize(refreshed(t, c, projects, root), 150, 30)
	if p := pane(m); !strings.Contains(p, "No session was saved.") {
		t.Errorf("pane = %q, want no session named", p)
	}
	if body := strings.Join(rows(m), "\n"); strings.Contains(body, "Restore this session") {
		t.Errorf("rows = %q, want no restore offered", body)
	}
}

// An open elsewhere while the dialog is up ends the shutdown, and the next
// read of the state takes the dialog down: it never offers a restore over
// what was opened since.
func TestAnOpenElsewhereTakesTheStartDialogDown(t *testing.T) {
	m, _, root, _ := shutDownWorld(t)
	if _, err := state.Update(root, func(st *state.State) bool {
		st.Launched("project-00", "home", "", time.Now())
		return true
	}); err != nil {
		t.Fatal(err)
	}
	m = survey(m)
	if bar := barLine(m); !strings.Contains(bar, "sessions s") {
		t.Errorf("bar = %q, want the surface once something opened", bar)
	}
}

// A surface that stays on the screen through a `revier shutdown` run
// elsewhere offers the restore at the next state it reads, but only over the
// plain surface: the screen the user is on stays, and the dialog comes once
// they are back.
func TestAVisibleSurfaceOffersTheRestoreOfAShutdownRunElsewhere(t *testing.T) {
	_, _, c, projects := world(t, 2)
	root := emptyState(t)
	m := resize(refreshed(t, c, projects, root), 150, 30)
	m, _ = press(m, "alt+h")
	shutDownAt(t, root, time.Date(2026, 9, 15, 18, 30, 0, 0, time.Local), "")
	offered := func(m tui.Model) bool {
		return strings.Contains(lines(m)[2], "revier was shut down at 2026-09-15 18:30.")
	}

	if m = survey(m); offered(m) {
		t.Error("the start dialog took the help screen's place, want the screen the user is on kept")
	}
	m, _ = press(m, "esc")
	if m = survey(m); !offered(m) {
		t.Errorf("subtitle = %q on the surface after the shutdown, want the start dialog", lines(m)[2])
	}
}

// A query on the agent list is an errand the user is in, as one on the
// projects is: the start dialog waits for it, so the Enter that picks an
// agent does not restore a session.
func TestAnAgentQueryHoldsTheStartDialogBack(t *testing.T) {
	_, _, c, projects := world(t, 2)
	root := emptyState(t)
	m := switched(resize(refreshed(t, c, projects, root), 150, 30))
	m, _ = press(m, "n")
	shutDownAt(t, root, time.Date(2026, 9, 15, 18, 30, 0, 0, time.Local), "")

	if m = survey(m); strings.Contains(lines(m)[2], "revier was shut down") {
		t.Errorf("subtitle = %q over the agent query, want the query kept", lines(m)[2])
	}
}

// A start dialog up for one shutdown is put up again for a later one, so it
// offers the session the shutdown on record saved: its id, what it holds, and
// its projects.
func TestTheStartDialogFollowsALaterShutdown(t *testing.T) {
	m, _, root, _ := shutDownWorld(t)
	later := saved(t, root, "", 20, session.Project{Name: "project-01", Targets: []session.Target{{Name: "home"}}})
	shutDownAt(t, root, time.Date(2026, 9, 16, 9, 15, 0, 0, time.Local), later.ID)

	if m = survey(m); !strings.Contains(lines(m)[2], "revier was shut down at 2026-09-16 09:15.") {
		t.Errorf("subtitle = %q, want the later shutdown", lines(m)[2])
	}
	if p := pane(m); !strings.HasPrefix(p, later.ID+"\n") || !strings.Contains(p, "Holds    1 project · 1 target · 0 agents") || !strings.Contains(p, "project-01") {
		t.Errorf("pane = %q, want the session the later shutdown saved", p)
	}
}

// A shutdown offered once is not offered again by the next state read: the
// user whose restore of it could not start, which keeps it on record, is not
// asked twice.
func TestAShutdownOfferedOnceIsNotOfferedAgainOnARefresh(t *testing.T) {
	m, rt, root, _ := shutDownWorld(t)
	rt.ProbeErr = errors.New("hc is not installed")
	m, cmd := restoreConfirmed(t, m)
	m = survey(run(m, cmd))

	if bar := barLine(m); shutDownOnRecord(t, root) == nil || !strings.Contains(bar, "sessions s") {
		t.Errorf("top line = %q with the shutdown on record, want the project list kept on a refresh", bar)
	}
}

// A popup that a full shutdown left up, as `revier shutdown` leaves it while
// it is hidden, offers the restore on its next raise.
func TestARaisedPopupOffersTheRestoreOfAShutdownRecordedWhileHidden(t *testing.T) {
	_, _, c, projects := world(t, 2)
	root := emptyState(t)
	m := resize(refreshed(t, c, projects, root), 150, 30)
	shutDownAt(t, root, time.Date(2026, 9, 15, 18, 30, 0, 0, time.Local), "")

	m = m.Raised()
	if sub := lines(m)[2]; !strings.Contains(sub, "revier was shut down at 2026-09-15 18:30.") {
		t.Errorf("subtitle = %q after the raise, want the start dialog", sub)
	}
}

// A delete still asked when the popup hid is not asked on the raise that
// offers the restore: the first key goes to the start dialog.
func TestARaiseDropsADeleteAskedBeforeTheHide(t *testing.T) {
	c := &core.Core{Runtime: hosttest.NewRuntime("rt")}
	projects, _ := onDisk(t, []string{"alpha"}, nil, nil)
	root := emptyState(t)
	m := resize(refreshed(t, c, projects, root), 150, 30)
	m, _ = press(m, "alt+d")
	if f := footer(m); !strings.Contains(f, "y delete") {
		t.Fatalf("footer = %q, want the delete question", f)
	}
	shutDownAt(t, root, time.Date(2026, 9, 15, 18, 30, 0, 0, time.Local), "")

	m = m.Raised()
	if sub := lines(m)[2]; !strings.Contains(sub, "revier was shut down") {
		t.Fatalf("subtitle = %q after the raise, want the start dialog", sub)
	}
	if f := footer(m); strings.Contains(f, "y delete") {
		t.Errorf("footer = %q after the raise, want no delete question", f)
	}
	m, _ = press(m, "esc")
	if sub := lines(m)[2]; strings.Contains(sub, "revier was shut down") {
		t.Errorf("subtitle = %q, want the start dialog closed by the first key", sub)
	}
}

// uncleanEnd writes what a surface last saw before an end with no shutdown:
// project-00's home, which is not open now.
func uncleanEnd(t *testing.T, root string) {
	t.Helper()
	if err := session.SaveSeen(root, session.Session{At: time.Date(2026, 9, 15, 18, 20, 0, 0, time.Local), Projects: []session.Project{
		{Name: "project-00", Targets: []session.Target{{Name: "home"}}},
	}}); err != nil {
		t.Fatal(err)
	}
}

// After an end with no shutdown that lost something, the first survey opens
// the start dialog on what was last seen, saved as a session. No record keeps
// it up, so the next refresh leaves it, and Restore opens what it holds.
func TestTheStartDialogOffersWhatWasLastSeenAfterAnUncleanEnd(t *testing.T) {
	root := t.TempDir()
	uncleanEnd(t, root)
	m, rt := seenWorld(t, root)
	m = seenSurvey(seenSurvey(m))

	if sub := lines(m)[2]; !strings.Contains(sub, "What was open last changed at 2026-09-15 18:20.") {
		t.Fatalf("subtitle = %q, want the dialog after an end with no shutdown", sub)
	}
	all, err := session.List(root)
	if err != nil || len(all) != 1 || all[0].Reason != session.ReasonLastSeen {
		t.Fatalf("sessions = %+v, %v, want what was last seen saved", all, err)
	}
	if p := pane(m); !strings.Contains(p, all[0].ID) {
		t.Errorf("pane = %q, want the session %s offered", p, all[0].ID)
	}

	m, cmd := restoreConfirmed(t, m)
	run(m, cmd)
	if !opened(rt, "session:project-00") {
		t.Error("the restore did not open project-00's home")
	}
}

// Not now on the dialog after an end with no shutdown sets the end aside:
// the next start offers the same session again, and saves none of its own.
// A choice then ends it.
func TestNotNowSetsAnUncleanEndAsideForTheNextStart(t *testing.T) {
	root := t.TempDir()
	uncleanEnd(t, root)
	m, _ := seenWorld(t, root)
	m = seenSurvey(seenSurvey(m))
	offered, err := session.List(root)
	if err != nil || len(offered) != 1 {
		t.Fatalf("sessions = %+v, %v, want what was last seen saved", offered, err)
	}
	if _, cmd := press(m, "esc"); !quits(cmd) {
		t.Fatal("the surface did not quit")
	}

	next, _ := seenWorld(t, root)
	next = seenSurvey(seenSurvey(next))
	if sub := lines(next)[2]; !strings.Contains(sub, "What was open last changed at 2026-09-15 18:20.") {
		t.Fatalf("subtitle = %q at the next start, want the same dialog again", sub)
	}
	if p := pane(next); !strings.Contains(p, offered[0].ID) {
		t.Errorf("pane = %q, want the session %s offered again", p, offered[0].ID)
	}
	if all, _ := session.List(root); len(all) != 1 {
		t.Errorf("sessions = %+v, want no second save", all)
	}

	next, _ = press(next, "down")
	next, _ = press(next, "down")
	press(next, "enter")
	if st, err := state.Load(root); err != nil || st.Unclean != nil {
		t.Errorf("end set aside = %+v, %v after Start fresh, want none", st.Unclean, err)
	}
}

// In the popup, Not now on the dialog after an end with no shutdown hides
// it, and the next raise offers the same dialog again.
func TestTheRaiseOffersAnUncleanEndSetAside(t *testing.T) {
	root := t.TempDir()
	uncleanEnd(t, root)
	m, _ := seenWorld(t, root)
	m = seenSurvey(seenSurvey(m.WithPopup()))
	m, _ = press(m, "esc")
	if sub := lines(m)[2]; strings.Contains(sub, "What was open last changed") {
		t.Fatalf("subtitle = %q, want the dialog closed", sub)
	}
	if sub := lines(m.Raised())[2]; !strings.Contains(sub, "What was open last changed at 2026-09-15 18:20.") {
		t.Errorf("subtitle = %q after the raise, want the same dialog again", sub)
	}
}

// setAsideWorld is the popup over a state that holds an end with no shutdown
// set aside, offering a saved session of project-00's home, and that root.
func setAsideWorld(t *testing.T) (tui.Model, string) {
	t.Helper()
	_, _, c, projects := world(t, 2)
	root := t.TempDir()
	s := saved(t, root, "", 10, homeOf("project-00"))
	setAside(t, root, s.ID)
	return resize(refreshed(t, c, projects, root), 150, 30).WithPopup(), root
}

// setAside writes an end with no shutdown, set aside on the start dialog and
// offering the session id, to the state under root.
func setAside(t *testing.T, root, id string) {
	t.Helper()
	if _, err := state.Update(root, func(st *state.State) bool {
		st.Unclean = &state.Unclean{At: time.Date(2026, 9, 15, 18, 20, 0, 0, time.Local), Session: id}
		return true
	}); err != nil {
		t.Fatal(err)
	}
}

// endElsewhere ends what the state under root has on record, as an open or
// a choice in another surface does.
func endElsewhere(t *testing.T, root string) {
	t.Helper()
	if _, err := state.Update(root, func(st *state.State) bool { return st.ClearShutDown() }); err != nil {
		t.Fatal(err)
	}
}

// A dialog up for an end set aside goes at the next state read once its
// record ends elsewhere: it never offers a restore over what was opened since.
func TestAnOpenElsewhereTakesTheDialogOfAnEndSetAsideDown(t *testing.T) {
	m, root := setAsideWorld(t)
	if sub := lines(m)[2]; !strings.Contains(sub, "What was open last changed") {
		t.Fatalf("subtitle = %q, want the dialog of the end set aside", sub)
	}
	endElsewhere(t, root)
	if sub := lines(survey(m))[2]; strings.Contains(sub, "What was open last changed") {
		t.Errorf("subtitle = %q after the record ended, want the dialog gone", sub)
	}
}

// An end set aside that a surface held back while it was not plain is
// dropped once its record ends, and the raise that shows it takes the held
// one: Start fresh on it is the last of it.
func TestAHeldEndSetAsideGoesWithItsRecord(t *testing.T) {
	_, _, c, projects := world(t, 2)
	root := t.TempDir()
	s := saved(t, root, "", 10, homeOf("project-00"))
	m := resize(refreshed(t, c, projects, root), 150, 30).WithPopup()
	m, _ = press(m, "x")
	setAside(t, root, s.ID)
	m = survey(m)

	m = m.Raised()
	if sub := lines(m)[2]; !strings.Contains(sub, "What was open last changed") {
		t.Fatalf("subtitle = %q after the raise, want the dialog of the end set aside", sub)
	}
	for _, k := range []string{"down", "down", "enter"} {
		m, _ = press(m, k)
	}
	if sub := lines(survey(m))[2]; strings.Contains(sub, "What was open last changed") {
		t.Errorf("subtitle = %q after Start fresh, want the dialog not back", sub)
	}

	held := resize(refreshed(t, c, projects, root), 150, 30)
	held, _ = press(held, "x")
	setAside(t, root, s.ID)
	held = survey(held)
	endElsewhere(t, root)
	held, _ = press(survey(held), "backspace")
	if sub := lines(survey(held))[2]; strings.Contains(sub, "What was open last changed") {
		t.Errorf("subtitle = %q once the surface is plain, want the held dialog dropped with its record", sub)
	}
}

// While an end is set aside, what the surface sees is not written: it would
// leave a second end's loss in place of the first's, which the next start
// offers.
func TestNothingSeenIsWrittenWhileAnEndIsSetAside(t *testing.T) {
	root := t.TempDir()
	setAside(t, root, "")
	m, _ := seenWorld(t, root)
	seenSurvey(seenSurvey(m))
	if s, ok := seenOnDisk(t, root); ok {
		t.Errorf("seen = %+v while an end is set aside, want nothing written", s)
	}
}

// When the newest save holds what was last seen, the dialog offers that save
// and still gives the time what was last seen last changed, not the save's.
func TestTheDialogAfterAnUncleanEndGivesWhenTheSetLastChanged(t *testing.T) {
	root := t.TempDir()
	uncleanEnd(t, root)
	held := saved(t, root, "", 10, homeOf("project-00"))
	m, _ := seenWorld(t, root)
	m = seenSurvey(seenSurvey(m))

	if sub := lines(m)[2]; !strings.Contains(sub, "What was open last changed at 2026-09-15 18:20.") {
		t.Errorf("subtitle = %q, want the time what was last seen last changed", sub)
	}
	if p := pane(m); !strings.Contains(p, held.ID) {
		t.Errorf("pane = %q, want the save %s offered", p, held.ID)
	}
}

// After a full shutdown its own dialog comes up as before, and what was last
// seen is not saved as a session.
func TestAFullShutdownStillOpensItsOwnDialog(t *testing.T) {
	root := t.TempDir()
	uncleanEnd(t, root)
	shutDownAt(t, root, time.Date(2026, 9, 15, 18, 30, 0, 0, time.Local), "")
	m, _ := seenWorld(t, root)
	m = seenSurvey(m)

	if sub := lines(m)[2]; !strings.Contains(sub, "revier was shut down at 2026-09-15 18:30.") {
		t.Errorf("subtitle = %q, want the dialog of the full shutdown", sub)
	}
	if all, _ := session.List(root); len(all) != 0 {
		t.Errorf("sessions = %+v, want no last-seen save", all)
	}

	// While the shutdown is on record, what the surface sees is not written:
	// it would be left behind as what an end with no shutdown lost.
	forget(t, root)
	seenSurvey(seenSurvey(m))
	if s, ok := seenOnDisk(t, root); ok {
		t.Errorf("seen = %+v while a full shutdown is on record, want nothing written", s)
	}
}

// A query typed before the check answers holds the dialog after an end with
// no shutdown back, not away: it comes up at the first survey after the
// query is cleared.
func TestTheDialogAfterAnUncleanEndWaitsForThePlainSurface(t *testing.T) {
	root := t.TempDir()
	uncleanEnd(t, root)
	m, _ := seenWorld(t, root)
	m, _ = press(m, "x")
	m = seenSurvey(seenSurvey(m))
	if sub := lines(m)[2]; strings.Contains(sub, "What was open last changed") {
		t.Fatalf("subtitle = %q, want the dialog held back while a query is up", sub)
	}

	m, _ = press(m, "backspace")
	m = seenSurvey(m)
	if sub := lines(m)[2]; !strings.Contains(sub, "What was open last changed at 2026-09-15 18:20.") {
		t.Errorf("subtitle = %q, want the dialog once the surface is plain", sub)
	}
}

// A shutdown recorded while the dialog after an end with no shutdown is held
// back takes its place: once the shutdown's own dialog is answered, the older
// end is not offered after it.
func TestAShutdownRecordedWhileTheUncleanDialogWaitsTakesItsPlace(t *testing.T) {
	root := t.TempDir()
	uncleanEnd(t, root)
	m, _ := seenWorld(t, root)
	m, _ = press(m, "x")
	m = seenSurvey(seenSurvey(m))

	shutDownAt(t, root, time.Date(2026, 9, 15, 18, 30, 0, 0, time.Local), "")
	m, _ = press(m, "backspace")
	m = seenSurvey(m)
	if sub := lines(m)[2]; !strings.Contains(sub, "revier was shut down at 2026-09-15 18:30.") {
		t.Fatalf("subtitle = %q, want the dialog of the newer shutdown", sub)
	}

	m, cmd := press(m, "esc")
	if cmd != nil {
		m = run(m, cmd)
	}
	m = seenSurvey(seenSurvey(m))
	if sub := lines(m)[2]; strings.Contains(sub, "What was open last changed") {
		t.Errorf("subtitle = %q, want no offer of the end before the recorded shutdown", sub)
	}
}

// A restore made by hand while the dialog after an end with no shutdown is
// held back takes its place: the user has handled the sessions, so the end
// is not offered once the restore ends on the plain surface.
func TestARestoreMadeWhileTheUncleanDialogWaitsTakesItsPlace(t *testing.T) {
	root := t.TempDir()
	uncleanEnd(t, root)
	saved(t, root, "work", 10, homeOf("project-01"))
	m, _ := seenWorld(t, root)
	m, _ = press(m, "alt+s")
	m = seenSurvey(seenSurvey(m))
	if sub := lines(m)[2]; strings.Contains(sub, "What was open last changed") {
		t.Fatalf("subtitle = %q, want the dialog held back while the sessions screen is up", sub)
	}

	m, cmd := restoreConfirmed(t, m)
	m = run(m, cmd)
	if bar := barLine(m); !strings.Contains(bar, "sessions s") {
		t.Fatalf("bar = %q, want the project list once the restore ended", bar)
	}
	m = seenSurvey(seenSurvey(m))
	if sub := lines(m)[2]; strings.Contains(sub, "What was open last changed") {
		t.Errorf("subtitle = %q, want no offer of the end after a restore by hand", sub)
	}
}

// A save made by hand while the dialog after an end with no shutdown is held
// back takes its place: the end would offer an older session than the one just
// saved, which a start does not.
func TestASaveMadeWhileTheUncleanDialogWaitsTakesItsPlace(t *testing.T) {
	root := t.TempDir()
	uncleanEnd(t, root)
	m, _ := seenWorld(t, root)
	m, _ = press(m, "alt+s")
	m = seenSurvey(seenSurvey(m))
	if sub := lines(m)[2]; strings.Contains(sub, "What was open last changed") {
		t.Fatalf("subtitle = %q, want the dialog held back while the sessions screen is up", sub)
	}

	m, _ = press(m, "alt+s")
	m = typeInto(m, "work")
	m, cmd := press(m, "enter")
	m = run(m, cmd)
	if row := rows(m)[0]; !strings.Contains(row, "work") {
		t.Fatalf("row = %q, want the new session", row)
	}
	m, _ = press(m, "esc")
	m = seenSurvey(seenSurvey(m))
	if sub := lines(m)[2]; strings.Contains(sub, "What was open last changed") {
		t.Errorf("subtitle = %q, want no offer of the end after a save by hand", sub)
	}
}

// The pane of the start dialog is titled with the session it offers, by its
// name, as the sessions screen titles it; the title line says how revier
// ended.
func TestTheStartDialogsPaneIsTitledWithTheSession(t *testing.T) {
	_, _, c, projects := world(t, 2)
	root := t.TempDir()
	s := saved(t, root, "friday-review", 10, homeOf("project-00"))
	shutDownAt(t, root, time.Date(2026, 9, 15, 18, 30, 0, 0, time.Local), s.ID)
	m := resize(refreshed(t, c, projects, root), 150, 30)
	if bar := barLine(m); !strings.Contains(bar, "Welcome back") {
		t.Errorf("top line = %q, want Welcome back after a shutdown", bar)
	}
	if title, _, _ := strings.Cut(pane(m), "\n"); title != "friday-review" {
		t.Errorf("pane title = %q, want the session's name", title)
	}
}

// After an end with no shutdown the title line says revier ended
// unexpectedly, and the pane is titled with the session offered, by its ID
// when it has no name.
func TestTheDialogAfterAnUncleanEndSaysSoInItsTitle(t *testing.T) {
	root := t.TempDir()
	uncleanEnd(t, root)
	m, _ := seenWorld(t, root)
	m = seenSurvey(seenSurvey(m))
	all, err := session.List(root)
	if err != nil || len(all) != 1 {
		t.Fatalf("sessions = %+v, %v, want what was last seen saved", all, err)
	}
	if bar := barLine(m); !strings.Contains(bar, "revier ended unexpectedly") {
		t.Errorf("top line = %q, want the unclean end said", bar)
	}
	if title, _, _ := strings.Cut(pane(m), "\n"); title != all[0].ID {
		t.Errorf("pane title = %q, want the session's ID %s", title, all[0].ID)
	}
}

// Esc on the sessions screen that Pick another session opened goes back to the
// start dialog, also after a confirm opened from that screen was left.
func TestEscAfterPickAnotherSessionShowsTheStartDialogAgain(t *testing.T) {
	for name, keys := range map[string][]string{
		"at once":               nil,
		"after a restore left":  {"enter", "esc"},
		"after a shutdown left": {"alt+q", "esc"},
		"after a name left":     {"alt+s", "esc"},
	} {
		m, _, _, _ := shutDownWorld(t)
		for _, k := range append([]string{"down", "enter"}, keys...) {
			m = step(m, k)
		}
		if bar := barLine(m); !strings.Contains(bar, "Sessions") {
			t.Fatalf("%s: top line = %q, want the sessions screen", name, bar)
		}
		m, _ = press(m, "esc")
		if bar, at := barLine(m), cursorOn(m); !strings.Contains(bar, "Welcome back") || !strings.Contains(at, "Pick another session") {
			t.Errorf("%s: top line = %q, cursor on %q after Esc, want the start dialog where it was left", name, bar, at)
		}
	}
}

// The way back to the start dialog ends with its offer: once a save was made or
// something opened elsewhere, Esc goes to the project list, as it does on a
// sessions screen opened from there.
func TestEscOnTheSessionsScreenGoesToTheListOnceTheOfferEnded(t *testing.T) {
	m, _, root, _ := shutDownWorld(t)
	m = step(step(m, "down"), "enter")
	if err := (&state.State{}).Save(root); err != nil {
		t.Fatal(err)
	}
	m, _ = press(survey(m), "esc")
	if bar := barLine(m); !strings.Contains(bar, "sessions s") {
		t.Errorf("top line = %q after an open elsewhere, want the project list", bar)
	}

	m, _, _, _ = shutDownWorld(t)
	for _, k := range []string{"down", "enter", "alt+s", "enter", "esc"} {
		m = step(m, k)
	}
	if bar := barLine(m); !strings.Contains(bar, "sessions s") {
		t.Errorf("top line = %q after a save, want the project list", bar)
	}
	m = step(step(m, "alt+s"), "esc")
	if bar := barLine(m); !strings.Contains(bar, "sessions s") {
		t.Errorf("top line = %q after alt+s and Esc, want the project list", bar)
	}
}

// The dialog after an end with no shutdown comes back in the same way, and Not
// now on it still offers its session at the next start.
func TestEscAfterPickAnotherSessionKeepsTheOfferOfAnUncleanEnd(t *testing.T) {
	root := t.TempDir()
	uncleanEnd(t, root)
	m, _ := seenWorld(t, root)
	m = seenSurvey(seenSurvey(m))
	for _, k := range []string{"down", "enter", "esc"} {
		m, _ = press(m, k)
	}
	if bar := barLine(m); !strings.Contains(bar, "revier ended unexpectedly") {
		t.Fatalf("top line = %q, want the dialog again", bar)
	}
	if _, cmd := press(m, "esc"); !quits(cmd) {
		t.Fatal("Not now did not quit")
	}
	next, _ := seenWorld(t, root)
	next = seenSurvey(seenSurvey(next))
	if bar := barLine(next); !strings.Contains(bar, "revier ended unexpectedly") {
		t.Errorf("top line = %q at the next start, want the session offered again", bar)
	}
}

// A save that ends after Esc went back to the start dialog ends its offer too:
// the dialog would restore an older session than the one just saved, and Not now
// would set the old end aside again. The restore confirm over the dialog goes
// too: the cursor under it moves to the session just saved.
func TestASaveThatEndsUnderTheStartDialogTakesItDown(t *testing.T) {
	root := t.TempDir()
	uncleanEnd(t, root)
	unclean, _ := seenWorld(t, root)
	shut, _, _, _ := shutDownWorld(t)
	for name, m := range map[string]tui.Model{"unclean": seenSurvey(seenSurvey(unclean)), "shutdown": shut} {
		for _, k := range []string{"down", "enter", "alt+s"} {
			m, _ = press(m, k)
		}
		m, saves := press(m, "enter")
		m, _ = press(m, "esc")
		if bar := barLine(m); strings.Contains(bar, "Sessions") {
			t.Fatalf("%s: top line = %q, want the dialog while the save runs", name, bar)
		}
		under, _ := press(m, "up")
		under, _ = press(under, "enter")
		if bar := barLine(under); !strings.Contains(bar, "Restore") {
			t.Fatalf("%s: top line = %q, want the restore confirm over the dialog", name, bar)
		}
		// Each surface holds the screens by pointer, so one of them goes on.
		if name == "unclean" {
			m = run(under, saves)
		} else {
			m, _ = press(under, "esc")
			m = run(m, saves)
			if f := footer(m); !strings.Contains(f, "saved as session") {
				t.Errorf("%s: footer = %q, want the session", name, f)
			}
		}
		// An Enter on its way for the dialog must open no project.
		if bar := barLine(m); !strings.Contains(bar, "Sessions") {
			t.Errorf("%s: top line = %q after the save, want the sessions screen", name, bar)
		}
		if m, _ = press(m, "esc"); !strings.Contains(barLine(m), "sessions s") {
			t.Errorf("%s: top line = %q after Esc, want the project list", name, barLine(m))
		}
	}
}

// Esc on the sessions screen does not go back to the dialog of an older shutdown
// than the one on record: the project list comes, and then the newer offer.
func TestEscDoesNotGoBackToTheDialogOfAnOlderShutdown(t *testing.T) {
	m, _, root, _ := shutDownWorld(t)
	m = step(step(m, "down"), "enter")
	later := saved(t, root, "", 20, homeOf("project-01"))
	shutDownAt(t, root, time.Date(2026, 9, 16, 9, 15, 0, 0, time.Local), later.ID)
	m, _ = press(survey(m), "esc")
	if bar := barLine(m); !strings.Contains(bar, "sessions s") {
		t.Errorf("top line = %q, sub %q, want no dialog of the older shutdown", bar, lines(m)[2])
	}
	if sub := lines(survey(m))[2]; !strings.Contains(sub, "revier was shut down at 2026-09-16 09:15.") {
		t.Errorf("subtitle = %q at the next refresh, want the newer shutdown offered", sub)
	}
}

// A save older than the shutdown whose dialog is up leaves that dialog: what it
// offers is newer than the save.
func TestASaveOlderThanTheShutdownLeavesItsDialog(t *testing.T) {
	m, _, root, _ := shutDownWorld(t)
	for _, k := range []string{"down", "enter", "alt+s"} {
		m, _ = press(m, k)
	}
	m, saves := press(m, "enter")
	m, _ = press(m, "esc")
	later := saved(t, root, "", 20, homeOf("project-01"))
	shutDownAt(t, root, time.Now().Add(time.Hour), later.ID)
	m = survey(m)
	if m = run(m, saves); !strings.Contains(barLine(m), "Welcome back") {
		t.Errorf("top line = %q after the older save, want the dialog kept", barLine(m))
	}
}

// A restore confirm of the start dialog whose offer ends elsewhere gives its place
// to the sessions screen and says why: an Enter or an Esc on its way must open no
// project and quit nothing.
func TestTheRestoreConfirmOfAnOfferThatEndedShowsTheSessions(t *testing.T) {
	m, _, root, _ := shutDownWorld(t)
	m, _ = press(m, "enter")
	if err := (&state.State{}).Save(root); err != nil {
		t.Fatal(err)
	}
	m = survey(m)
	if bar, f := barLine(m), footer(m); !strings.Contains(bar, "Sessions") || !strings.Contains(f, "the offer to restore ended: something else was opened or shut down") {
		t.Errorf("top line = %q, footer = %q, want the sessions screen and why", bar, f)
	}
}

// Something opened while the sessions screen stands over the dialog of an end with
// no shutdown ends its offer, as it does for the dialog of a shutdown.
func TestAnOpenElsewhereEndsTheUncleanOfferBehindTheSessions(t *testing.T) {
	root := t.TempDir()
	uncleanEnd(t, root)
	m, rt := seenWorld(t, root)
	m = seenSurvey(seenSurvey(m))
	m, _ = press(m, "down")
	m, _ = press(m, "enter")
	// The end is on record, so whatever ends that of a shutdown ends it.
	st, err := state.Load(root)
	if err != nil || st.Unclean == nil {
		t.Fatalf("end on record = %+v, %v after the pick, want it", st.Unclean, err)
	}
	rt.Add("session:project-00", "kitty")
	if m, _ = press(survey(m), "esc"); !strings.Contains(barLine(m), "revier ended unexpectedly") {
		t.Fatalf("top line = %q with the end on record, want the dialog", barLine(m))
	}
	m, _ = press(m, "enter")
	st.Unclean = nil
	if err := st.Save(root); err != nil {
		t.Fatal(err)
	}
	m, _ = press(survey(m), "esc")
	if bar := barLine(m); !strings.Contains(bar, "sessions s") {
		t.Errorf("top line = %q, want the project list", bar)
	}
}

// A surface that runs keeps its list when another one puts an end with no shutdown
// on record: an Enter meant for a project must not reach the dialog. The next start
// offers it.
func TestAnEndAnotherSurfaceSetsAsideLeavesARunningOneAlone(t *testing.T) {
	for name, keys := range map[string][]string{"pick": {"down", "enter"}, "restore": {"enter"}, "not now": {"esc"}} {
		root := t.TempDir()
		uncleanEnd(t, root)
		a, _ := seenWorld(t, root)
		a = seenSurvey(seenSurvey(a))
		b, _ := seenWorld(t, root)
		b = seenSurvey(seenSurvey(b))
		for _, k := range keys {
			a, _ = press(a, k)
		}
		if st, err := state.Load(root); err != nil || st.Unclean == nil {
			t.Fatalf("%s: end on record = %+v, %v, want it", name, st.Unclean, err)
		}
		if bar := barLine(survey(b)); !strings.Contains(bar, "sessions s") {
			t.Errorf("%s: top line of the other surface = %q, want its list", name, bar)
		}
		if next, _ := seenWorld(t, root); !strings.Contains(barLine(next), "revier ended unexpectedly") {
			t.Errorf("%s: top line of the next start = %q, want the dialog", name, barLine(next))
		}
	}
}

// Where the state cannot be written, the dialog of an end with no shutdown is still
// the way back: its offer is nowhere else.
func TestAnEndThatCannotGoOnRecordKeepsItsDialog(t *testing.T) {
	root := t.TempDir()
	uncleanEnd(t, root)
	m, _ := seenWorld(t, root)
	m = seenSurvey(seenSurvey(m))
	if err := os.Chmod(root, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(root, 0o755) })
	m, _ = press(m, "down")
	m, _ = press(m, "enter")
	if m, _ = press(survey(m), "esc"); !strings.Contains(barLine(m), "revier ended unexpectedly") {
		t.Errorf("top line = %q, want the dialog", barLine(m))
	}
}
