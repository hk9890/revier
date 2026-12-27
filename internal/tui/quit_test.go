package tui_test

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/session"
	"github.com/hk9890/revier/internal/state"
	"github.com/hk9890/revier/internal/testenv"
	"github.com/hk9890/revier/internal/tui"
)

// saving is the surface with a named save out, and the command the save runs
// in, which the test has not run yet.
func saving(t *testing.T) (m tui.Model, save tea.Cmd, root string) {
	t.Helper()
	_, _, c, projects := world(t, 2)
	inFiles(projects)
	root = emptyState(t)
	m = resize(refreshed(t, c, projects, root), 120, 30)
	m, _ = press(m, "alt+s")
	m, _ = press(m, "alt+s")
	m = typeInto(m, "two")
	m, save = press(m, "enter")
	return m, save, root
}

// A quit while a save runs waits for it and says so, from every screen, from a
// question and by Esc where Esc quits: the surface's end would lose the session.
// The surface quits once the session is written.
func TestAQuitWhileASaveRunsWaitsForIt(t *testing.T) {
	for _, tc := range []struct {
		name string
		keys []string
	}{
		{"ctrl+c on the sessions", nil},
		{"ctrl+c after a second save was refused", []string{"alt+s"}},
		{"ctrl+c on a delete question", []string{"esc", "down", "alt+delete"}},
		{"ctrl+c on the help", []string{"alt+h"}},
		{"ctrl+c on the config screen", []string{"esc", "alt+c"}},
		{"ctrl+c on the project list", []string{"esc"}},
		{"ctrl+c on the agent list", []string{"esc", "alt+ "}},
		{"esc on the project list", []string{"esc", "esc"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, save, root := saving(t)
			var cmd tea.Cmd
			for _, k := range tc.keys {
				m, cmd = press(m, k)
			}
			if !strings.HasPrefix(tc.name, "esc") {
				m, cmd = send(m, ctrlC)
			}
			if quits(cmd) || !strings.Contains(footer(m), "saving, then quitting; ctrl+c quits now") {
				t.Fatalf("quits = %v, footer = %q; want the quit held and said", quits(cmd), footer(m))
			}
			if next, _ := press(m, "alt+c"); screen(next) != screen(m) {
				t.Errorf("alt+c opened a screen the quit would close:\n%s", screen(next))
			}
			if _, now := send(m, ctrlC); !quits(now) {
				t.Error("a second ctrl+c did not quit")
			}
			_, done := deliver(m, save)
			if !quits(done) {
				t.Error("the end of the save did not quit")
			}
			if all, _ := session.List(root); len(all) != 1 || all[0].Name != "two" {
				t.Errorf("sessions = %+v, want the one named two", all)
			}
		})
	}
}

// A close whose plan answers after the quit does not start: the end of the save
// would cut it off in the middle.
func TestAQuitThatWaitsStartsNoClose(t *testing.T) {
	m, save, _ := saving(t)
	m, _ = press(m, "esc")
	m, _ = press(m, "tab")
	m, plan := press(m, "delete")
	m, _ = send(m, ctrlC)
	m = run(m, plan)
	if !strings.Contains(footer(m), "then quitting") || strings.Contains(screen(m), "Close claude") {
		t.Errorf("screen = %q, want the close dropped and the quit still waiting", screen(m))
	}
	if _, done := deliver(m, save); !quits(done) {
		t.Error("the end of the save did not quit")
	}
}

// A save that fails after the quit keeps the surface up with the error, and
// takes keys again.
func TestAFailedSaveTakesBackTheQuit(t *testing.T) {
	m, _, _ := saving(t)
	m, _ = send(m, ctrlC)
	m, cmd := update(m, tui.SaveFailed(errors.New("disk full")))
	if quits(cmd) || !strings.Contains(footer(m), "session save failed") {
		t.Fatalf("quits = %v, footer = %q; want the surface up with the error", quits(cmd), footer(m))
	}
	if _, cmd := send(m, ctrlC); !quits(cmd) {
		t.Error("ctrl+c after the failed save did not quit")
	}
}

// Esc in the popup hides it and the save goes on: nothing is lost, so nothing
// waits.
func TestEscInThePopupHidesWhileASaveRuns(t *testing.T) {
	m, _, _ := saving(t)
	m, _ = press(m.WithPopup(), "esc")
	m, cmd := press(m, "esc")
	if cmd == nil || strings.Contains(footer(m), "then quitting") {
		t.Errorf("command %v, footer = %q; want the hide and no quit", cmd != nil, footer(m))
	}
}

// A quit while a clone runs cancels the clone, so the first press of the key
// says so and the second quits: from the list Enter left, from the agent list,
// from a screen, a question and the start dialog.
func TestAQuitWhileACloneRunsIsPressedTwice(t *testing.T) {
	for _, tc := range []struct {
		name string
		keys []string
		quit string
	}{
		{"esc on the project list", nil, "esc"},
		{"esc on the agent list", []string{"alt+ "}, "esc"},
		{"ctrl+c on the project list", nil, "ctrl+c"},
		{"ctrl+c on the agent list", []string{"alt+ "}, "ctrl+c"},
		{"ctrl+c on the help", []string{"alt+h"}, "ctrl+c"},
		{"ctrl+c on the config screen", []string{"alt+c"}, "ctrl+c"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, _, m := cloningWorld(t, emptyState(t))
			for _, k := range tc.keys {
				m, _ = press(m, k)
			}
			m, first := pressQuit(m, tc.quit)
			want := tc.quit + " again quits and cancels the clone of cloneable"
			if quits(first) || strings.TrimSpace(footer(m)) != want {
				t.Fatalf("quits = %v, footer = %q; want %q", quits(first), footer(m), want)
			}
			if again := survey(m); strings.TrimSpace(footer(again)) != want {
				t.Errorf("footer = %q after a survey, want the warning kept", footer(again))
			}
			if _, second := pressQuit(m, tc.quit); !quits(second) {
				t.Error("the second press did not quit")
			}
		})
	}
}

// pressQuit presses key, which can be ctrl+c.
func pressQuit(m tui.Model, key string) (tui.Model, tea.Cmd) {
	if key == "ctrl+c" {
		return send(m, ctrlC)
	}
	return press(m, key)
}

// Anything the person does between the two presses ends the warning, and the
// next quit warns again. Esc and ctrl+c are one intent.
func TestAnotherPressEndsTheWarningOfAQuit(t *testing.T) {
	_, _, m := cloningWorld(t, emptyState(t))
	warned, _ := press(m, "esc")
	if _, cmd := send(warned, ctrlC); !quits(cmd) {
		t.Error("ctrl+c after the warning of esc did not quit")
	}
	for what, between := range map[string]func(tui.Model) tui.Model{
		"a key":        func(m tui.Model) tui.Model { m, _ = press(m, "down"); return m },
		"a paste":      func(m tui.Model) tui.Model { m, _ = update(m, tea.PasteMsg{Content: ""}); return m },
		"a click":      func(m tui.Model) tui.Model { return clickAt(m, 5, 5) },
		"a wheel turn": func(m tui.Model) tui.Model { return wheel(m, 5, tea.MouseWheelDown) },
	} {
		m := between(warned)
		if strings.Contains(footer(m), "again quits") {
			t.Errorf("footer = %q after %s, want the warning gone", footer(m), what)
		}
		if m, cmd := press(m, "esc"); quits(cmd) || !strings.Contains(footer(m), "esc again quits") {
			t.Errorf("esc after %s: quits = %v, footer = %q; want the warning again", what, quits(cmd), footer(m))
		}
	}
}

// With no clone to lose one press quits: with none started, once it has ended,
// also under the warning, and once del cancelled it.
func TestAQuitWithNoCloneToLoseIsOnePress(t *testing.T) {
	testenv.NoTools(t)
	_, _, c, projects := world(t, 2)
	if _, cmd := press(refreshed(t, c, projects, emptyState(t)), "esc"); !quits(cmd) {
		t.Error("esc with no clone did not quit")
	}
	_, _, m := cloningWorld(t, emptyState(t))
	cancelled, _ := press(m, "delete")
	if _, cmd := press(cancelled, "esc"); !quits(cmd) {
		t.Error("esc while git cleans up did not quit")
	}
	m, _ = press(m, "esc")
	m, _ = m.Cloned(m.Projects()[0], errors.New("boom"))
	if f := footer(m); strings.Contains(f, "again quits") || !strings.Contains(f, "clone failed") {
		t.Errorf("footer = %q after the clone failed under the warning, want the failure", f)
	}
	if _, cmd := press(m, "esc"); !quits(cmd) {
		t.Error("esc after the clone ended did not quit")
	}
}

// Esc in the popup hides it and the clone goes on; ctrl+c there ends the popup,
// and warns.
func TestEscInThePopupHidesWhileACloneRuns(t *testing.T) {
	_, _, m := cloningWorld(t, emptyState(t))
	m = m.WithPopup()
	if m, cmd := press(m, "esc"); cmd == nil || quits(cmd) || strings.Contains(footer(m), "again") {
		t.Errorf("command %v, footer = %q; want the hide and no warning", cmd != nil, footer(m))
	}
	if m, cmd := send(m, ctrlC); quits(cmd) || !strings.Contains(footer(m), "ctrl+c again quits") {
		t.Errorf("quits = %v, footer = %q; want ctrl+c to warn", quits(cmd), footer(m))
	}
}

// Who comes back to the surface is not taken at their first press for one who
// read the warning before they left.
func TestAFocusRegainedEndsTheWarningOfAQuit(t *testing.T) {
	_, _, m := cloningWorld(t, emptyState(t))
	help, _ := press(m.WithPopup(), "alt+h")
	for what, m := range map[string]tui.Model{"the list": m.WithPopup(), "the help": help} {
		m, _ = send(m, ctrlC)
		m, _ = update(m, tea.BlurMsg{})
		m, _ = update(m, tea.FocusMsg{})
		if f := footer(m); strings.Contains(f, "again quits") {
			t.Errorf("%s: footer = %q once the focus is back, want the warning gone", what, f)
		}
		if m, cmd := send(m, ctrlC); quits(cmd) || !strings.Contains(footer(m), "ctrl+c again quits") {
			t.Errorf("%s: quits = %v, footer = %q; want ctrl+c to warn again", what, quits(cmd), footer(m))
		}
	}
}

// A failure that comes under the warning is shown in its place: the next key
// clears it, so under the warning nobody would read it.
func TestAFailureTakesThePlaceOfTheWarningOfAQuit(t *testing.T) {
	_, _, m := cloningWorld(t, emptyState(t))
	m, _ = press(m, "esc")
	m, _ = update(m, tui.SaveFailed(errors.New("disk full")))
	if f := footer(m); !strings.Contains(f, "session save failed: disk full") {
		t.Errorf("footer = %q, want the failure", f)
	}
	if m, cmd := press(m, "esc"); quits(cmd) || !strings.Contains(footer(m), "esc again quits") {
		t.Errorf("quits = %v, footer = %q after esc on the failure; want the warning again", quits(cmd), footer(m))
	}
}

// A clone that ends while a confirmed quit waits for a save opens nothing. When
// the save fails, the surface stays, and so does the clone.
func TestACloneThatEndsUnderAWaitingQuitOpensNothing(t *testing.T) {
	rt, _, m := cloningWorld(t, emptyState(t))
	rt.Add("session:other", "kitty")
	m, _ = press(m, "alt+s")
	m, _ = press(m, "alt+s")
	m, _ = press(typeInto(m, "two"), "enter")
	m, _ = send(m, ctrlC)
	m, _ = send(m, ctrlC)
	if !strings.Contains(footer(m), "then quitting") {
		t.Fatalf("footer = %q, want the quit waiting for the save", footer(m))
	}
	if _, cmd := update(m, tui.Saved()); !quits(cmd) {
		t.Error("the end of the save did not quit while the clone runs")
	}
	if _, opens := m.Cloned(m.Projects()[0], nil); opens != nil {
		t.Error("the clone's end opened something under a quit")
	}
	m, _ = update(m, tui.SaveFailed(errors.New("disk full")))
	m, _ = press(step(m, "esc"), "esc")
	if f := footer(m); !strings.Contains(f, "cloning cloneable") && !strings.Contains(f, "cancels the clone of cloneable") {
		t.Errorf("footer = %q after the save failed, want the clone still running", f)
	}
}

// The warning says the key, what it does and to what, also where the project's
// name is longer than the line: the name is what the cut takes. The surface of
// another machine goes back instead.
func TestTheWarningOfAQuitKeepsWhatItDoes(t *testing.T) {
	testenv.NoTools(t)
	name := "a-project-with-a-name-longer-than-the-line"
	projects, _ := onDisk(t, []string{name}, map[string]string{name: filepath.Join(t.TempDir(), "gone")}, map[string]string{name: "/srv/git/a.git"})
	rt := hosttest.NewRuntime("rt")
	m := resize(refreshed(t, &core.Core{Runtime: rt, View: rt}, projects, emptyState(t)), 60, 20)
	m, _ = press(m, "enter")
	for want, m := range map[string]tui.Model{
		"esc again quits and cancels the clone of a-project":     m,
		"esc again goes back and cancels the clone of a-project": m.WithReturn("laptop"),
	} {
		m, _ = press(m, "esc")
		if f := strings.TrimSpace(footer(m)); !strings.HasPrefix(f, want) || !strings.HasSuffix(f, "…") {
			t.Errorf("footer = %q, want %q and the name cut", f, want)
		}
		fits(t, m, 60)
	}
}

// ctrl+c on a delete question keeps the project, as any key but y does, and the
// warning stands where the question stood.
func TestAQuitOnADeleteQuestionWarnsInItsPlace(t *testing.T) {
	testenv.NoTools(t)
	projects, dir := onDisk(t, []string{"other", "cloneable"}, map[string]string{"cloneable": filepath.Join(t.TempDir(), "gone")}, map[string]string{"cloneable": "/srv/git/a.git"})
	rt := hosttest.NewRuntime("rt")
	m := resize(refreshed(t, &core.Core{Runtime: rt, View: rt}, projects, emptyState(t)), 120, 30)
	m = typeInto(m, "cloneable")
	m, _ = press(m, "enter")
	m, _ = press(typeInto(m, "other"), "alt+delete")
	if !strings.Contains(footer(m), "delete other?") {
		t.Fatalf("footer = %q, want the question", footer(m))
	}
	m, _ = send(m, ctrlC)
	if !strings.Contains(footer(m), "ctrl+c again quits") {
		t.Errorf("footer = %q, want the warning", footer(m))
	}
	m, _ = press(m, "y")
	if fileText(t, filepath.Join(dir, "other.toml")) == "" || !listedName(m, "other") {
		t.Error("y after the warning deleted the project")
	}
}

// The delete question of a screen goes with the warning too: a y after it, which
// answers no question on the screen, deletes nothing.
func TestAQuitOnAScreensDeleteQuestionDropsIt(t *testing.T) {
	testenv.NoTools(t)
	for name, keys := range map[string][]string{"the project screen": {"alt+e"}, "the config screen": {"alt+c"}} {
		m, project, _ := projectSurface(t, "git_url = \"/srv/git/a.git\"\n"+strings.Replace(demoProject, "/tmp/demo", filepath.Join(t.TempDir(), "gone"), 1), hosttest.NewRuntime("rt"))
		m, _ = press(m, "enter")
		if !strings.Contains(footer(m), "cloning demo") {
			t.Fatalf("footer = %q, want the clone to run", footer(m))
		}
		for _, k := range keys {
			m, _ = press(m, k)
		}
		m, _ = press(configOn(t, m, "editor"), "alt+d")
		if !strings.Contains(footer(m), "delete ") {
			t.Fatalf("%s: footer = %q, want the question", name, footer(m))
		}
		before := fileText(t, project) + fileText(t, config.File(configHome()))
		m, _ = send(m, ctrlC)
		if !strings.Contains(footer(m), "ctrl+c again quits") {
			t.Errorf("%s: footer = %q, want the warning", name, footer(m))
		}
		_, _ = press(m, "y")
		if after := fileText(t, project) + fileText(t, config.File(configHome())); after != before {
			t.Errorf("%s: y after the warning wrote\n%s\nwant\n%s", name, after, before)
		}
	}
}

// Not now on the start dialog ends the surface too: the dialog stays up under
// the warning, and the second press ends it.
func TestNotNowWhileACloneRunsIsPressedTwice(t *testing.T) {
	root := emptyState(t)
	_, _, m := cloningWorld(t, root)
	s := saved(t, root, "work", 10, homeOf("cloneable"))
	shutDownAt(t, root, time.Now(), s.ID)
	m = survey(m)
	if !strings.Contains(barLine(m), "Welcome back") {
		t.Fatalf("screen = \n%s\nwant the start dialog", screen(m))
	}
	m, cmd := press(m, "esc")
	if quits(cmd) || !strings.Contains(footer(m), "esc again quits and cancels the clone of cloneable") || !strings.Contains(barLine(m), "Welcome back") {
		t.Fatalf("quits = %v, screen = \n%s\nwant the dialog under the warning", quits(cmd), screen(m))
	}
	if _, cmd := press(m, "esc"); !quits(cmd) {
		t.Error("the second esc did not quit")
	}
	m, _ = press(m, "down")
	m, _ = press(m, "down")
	m, _ = press(m, "down")
	m, _ = press(m, "enter")
	if !strings.Contains(footer(m), "enter again quits") {
		t.Errorf("footer = %q after Enter on Not now, want it to name the key pressed", footer(m))
	}
	if _, cmd := press(m, "enter"); !quits(cmd) {
		t.Error("the second enter did not quit")
	}
	x, y := cellOf(t, m, "Not now")
	m, _ = press(m, "up") // the warning is gone
	dialog := m
	for i, want := range []bool{false, true} {
		m, _ = clickCell(m, x, y)
		m, cmd = clickCell(m, x, y)
		if quits(cmd) != want {
			t.Errorf("double click %d on Not now: quits = %v, footer = %q; want %v", i+1, !want, footer(m), want)
		}
	}
	warned, _ := press(dialog, "enter")
	x, y = cellOf(t, warned, "Start fresh")
	if moved, _ := clickCell(warned, x, y); strings.Contains(footer(moved), "again quits") {
		t.Errorf("footer = %q after a click on another choice, want the warning gone", footer(moved))
	}
	m, _ = press(dialog, "esc")
	if err := (&state.State{}).Save(root); err != nil {
		t.Fatal(err)
	}
	if m = survey(m); strings.Contains(barLine(m), "Welcome back") || strings.Contains(footer(m), "again quits") {
		t.Errorf("screen = \n%s\nwant neither the dialog nor its warning once its shutdown is off the record", screen(m))
	}
}
