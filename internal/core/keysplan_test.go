package core_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/pkg/revier"
)

func planInstall(t *testing.T, w *hosttest.FakeKeyWriter, projects ...core.Project) (*core.Core, core.KeyPlan) {
	t.Helper()
	c := &core.Core{KeyBinder: w}
	plan, err := c.PlanInstallKeys(context.Background(), projects, "alt+space", "")
	if err != nil {
		t.Fatalf("PlanInstallKeys: %v", err)
	}
	return c, plan
}

func step(t *testing.T, plan core.KeyPlan, chord core.Chord) core.KeyStep {
	t.Helper()
	for _, s := range plan.Steps {
		if s.Chord == chord {
			return s
		}
	}
	t.Fatalf("no step for %q in %+v", chord, plan.Steps)
	return core.KeyStep{}
}

// Without force, install adds only what is free. A key somebody else holds is
// left exactly as it was: revier does not take a key nobody gave it.
func TestInstallWithoutForceTakesNothingFromAnybody(t *testing.T) {
	w := theShellTool()
	c, plan := planInstall(t, w, keyProject(t, "revier"))

	if got := step(t, plan, "ctrl+shift+u").Action; got != core.KeyTakeOver {
		t.Errorf("ctrl+shift+u action = %q, want a take over", got)
	}
	done := c.ApplyKeys(context.Background(), plan, false)

	for _, s := range done.Steps {
		if s.Action.Blocked() && s.Done {
			t.Errorf("%s was taken without --force", s.Chord)
		}
	}
	if len(w.Calls) != 0 {
		t.Errorf("the desktop was changed: %v", w.Calls)
	}
	// The other program's shortcuts are untouched, and still the ones that fire.
	for _, chord := range []string{"<Alt>space", "<Shift><Control>u", "<Shift><Control>o"} {
		held := w.Held(chord)
		if len(held) != 1 || strings.Contains(held[0].Command, "revier") {
			t.Errorf("%s is held by %+v, want the shell tool's own shortcut", chord, held)
		}
	}
}

// A machine where some keys are free and some are not gets the free ones. All
// or nothing would leave a user with no keys because of one they cannot have.
func TestInstallWithoutForceStillTakesTheFreeKeys(t *testing.T) {
	w := theShellTool()
	c, plan := planInstall(t, w, keyProject(t, "revier"), theWebProject(t))

	done := c.ApplyKeys(context.Background(), plan, false)

	web := step(t, done, "ctrl+shift+i")
	if web.Action != core.KeyCreate || !web.Done {
		t.Fatalf("the free key was not taken: %+v", web)
	}
	held := w.Held("<Shift><Control>i")
	if len(held) != 1 || held[0].Command != `sh -lc "revier go web --picker"` {
		t.Errorf("ctrl+shift+i is held by %+v, want revier's own shortcut", held)
	}
	installed := 0
	for _, s := range done.Steps {
		if s.Action == core.KeyOK || s.Done {
			installed++
		}
	}
	if installed != 1 {
		t.Errorf("installed %d keys, want 1", installed)
	}
}

// With force the key becomes revier's, and the shortcut that held it stops
// firing without losing a word of itself: whatever wrote it can switch it
// back on.
func TestForceTakesTheKeyAndDestroysNothing(t *testing.T) {
	w := theShellTool()
	c, plan := planInstall(t, w, keyProject(t, "revier"))

	done := c.ApplyKeys(context.Background(), plan, true)
	for _, s := range done.Steps {
		if !s.Done || s.Err != "" {
			t.Errorf("%s: done=%v err=%q", s.Chord, s.Done, s.Err)
		}
	}

	held := w.Held("<Shift><Control>u")
	if len(held) != 1 || held[0].Command != `sh -lc "revier go home --picker"` {
		t.Fatalf("ctrl+shift+u is held by %+v, want revier's own shortcut alone", held)
	}
	// The evicted shortcut is still there, switched off, with its command
	// intact. Nothing was stored anywhere, because nothing was destroyed.
	var evicted *revier.Binding
	for i, b := range w.Bindings {
		if b.Label == "to-session-terminal" {
			evicted = &w.Bindings[i]
		}
	}
	if evicted == nil {
		t.Fatal("the evicted shortcut was deleted, not switched off")
	}
	if evicted.Enabled {
		t.Error("the evicted shortcut still fires")
	}
	if evicted.Command != sessionTerminal {
		t.Errorf("the evicted shortcut's command = %q, want it untouched", evicted.Command)
	}
}

// A shortcut that is in the desktop's store but switched off fires on no
// press, so taking its key does not need it touched.
func TestASwitchedOffShortcutIsNotEvicted(t *testing.T) {
	off := hosttest.Custom("<Shift><Control>u", sessionTerminal, "to-session-terminal")
	off.Enabled = false
	w := hosttest.NewKeyWriter("gnome", off)
	c, plan := planInstall(t, w, keyProject(t, "revier"))

	s := step(t, plan, "ctrl+shift+u")
	if s.Action != core.KeyCreate {
		t.Fatalf("action = %q, want create: nothing fires on that key", s.Action)
	}
	c.ApplyKeys(context.Background(), plan, false)
	for _, call := range w.Calls {
		if strings.HasPrefix(call, "disable") {
			t.Errorf("a shortcut that fires on no press was switched off: %v", w.Calls)
		}
	}
}

// Clearing a desktop default changes a setting of GNOME rather than another
// program's shortcut, so the step carries the one command that returns it.
func TestClearingADesktopDefaultCarriesItsUndo(t *testing.T) {
	w := hosttest.NewKeyWriter("gnome",
		hosttest.Builtin("<Alt>space", "org.gnome.desktop.wm.keybindings", "activate-window-menu"),
	)
	c, plan := planInstall(t, w, keyProject(t, "revier"))

	s := step(t, plan, "alt+space")
	if s.Action != core.KeyClear {
		t.Fatalf("action = %q, want clear", s.Action)
	}
	for _, want := range []string{"gsettings reset", "org.gnome.desktop.wm.keybindings", "activate-window-menu"} {
		if !strings.Contains(s.Undo, want) {
			t.Errorf("undo = %q, want it to name %q", s.Undo, want)
		}
	}
	c.ApplyKeys(context.Background(), plan, true)
	if got := w.Held("<Alt>space"); len(got) != 1 || got[0].Source != revier.BindingCustom {
		t.Errorf("alt+space is held by %+v, want revier's own shortcut", got)
	}
}

// Running install twice is not a second install. The second run has nothing to
// do, so it writes nothing.
func TestInstallingTwiceChangesNothingTheSecondTime(t *testing.T) {
	w := theShellTool()
	c, plan := planInstall(t, w, keyProject(t, "revier"))
	c.ApplyKeys(context.Background(), plan, true)
	w.Calls = nil

	_, again := planInstall(t, w, keyProject(t, "revier"))
	for _, s := range again.Steps {
		if s.Action != core.KeyOK {
			t.Errorf("%s = %q on the second run, want ok", s.Chord, s.Action)
		}
	}
	c.ApplyKeys(context.Background(), again, true)
	if len(w.Calls) != 0 {
		t.Errorf("the second run changed the desktop: %v", w.Calls)
	}
}

// An older install left the target under a name it no longer has. The chord is
// revier's, so the command is rewritten where it already is, without --force
// and without a second entry.
func TestAnOldCommandIsRewrittenInPlace(t *testing.T) {
	w := hosttest.NewKeyWriter("gnome",
		hosttest.Custom("<Shift><Control>o", `sh -lc "revier go edit --picker"`, "revier-editor"),
	)
	c, plan := planInstall(t, w, keyProject(t, "revier"))

	s := step(t, plan, "ctrl+shift+o")
	if s.Action != core.KeyUpdate {
		t.Fatalf("action = %q, want update", s.Action)
	}
	c.ApplyKeys(context.Background(), plan, false)

	held := w.Held("<Shift><Control>o")
	if len(held) != 1 {
		t.Fatalf("ctrl+shift+o is held by %d shortcuts, want 1: %+v", len(held), held)
	}
	if held[0].Command != `sh -lc "revier go editor --picker"` {
		t.Errorf("command = %q, want the current one", held[0].Command)
	}
}

// Uninstall removes what revier wrote, including a shortcut on a key nothing
// asks for any more, and touches nothing else.
func TestUninstallRemovesOnlyRevierOwnShortcuts(t *testing.T) {
	w := hosttest.NewKeyWriter("gnome",
		hosttest.Custom("<Alt>space", `sh -lc "revier popup"`, "revier-picker"),
		hosttest.Custom("<Shift><Control>y", `sh -lc "revier go diff --picker"`, "revier-diff"),
		hosttest.Custom("<Shift><Control>o", sessionEditor, "to-editor-window"),
	)
	c := &core.Core{KeyBinder: w}
	plan, err := c.PlanUninstallKeys(context.Background(), []core.Project{keyProject(t, "revier")}, "alt+space")
	if err != nil {
		t.Fatalf("PlanUninstallKeys: %v", err)
	}
	done := c.ApplyKeys(context.Background(), plan, false)

	// The orphan is covered: a renamed target must not leave a shortcut that
	// nothing removes.
	if got := step(t, done, "ctrl+shift+y").Action; got != core.KeyRemove {
		t.Errorf("the orphan = %q, want remove", got)
	}
	for _, b := range w.Bindings {
		if strings.Contains(b.Command, "revier") {
			t.Errorf("%+v survived the uninstall", b)
		}
	}
	if len(w.Bindings) != 1 || w.Bindings[0].Label != "to-editor-window" {
		t.Errorf("bindings after uninstall = %+v, want the shell tool's own left alone", w.Bindings)
	}
}

// A user's own shortcut that runs revier among other things is theirs. Read as
// revier's, install rewrote it without --force and uninstall deleted it.
func TestAShortcutThatMerelyRunsRevierIsNotRevierOwn(t *testing.T) {
	wrapper := `sh -lc "revier go editor --picker && notify-send editor"`
	popup := `sh -c "revier popup; logger picked"`
	w := hosttest.NewKeyWriter("gnome",
		hosttest.Custom("<Shift><Control>o", wrapper, "my-editor"),
		hosttest.Custom("<Super>p", popup, "my-picker"),
	)
	c, plan := planInstall(t, w, keyProject(t, "revier"))

	if got := step(t, plan, "ctrl+shift+o").Action; got != core.KeyTakeOver {
		t.Errorf("ctrl+shift+o action = %q, want a take over: the shortcut is the user's", got)
	}
	c.ApplyKeys(context.Background(), plan, false)

	back, err := c.PlanUninstallKeys(context.Background(), []core.Project{keyProject(t, "revier")}, "alt+space")
	if err != nil {
		t.Fatalf("PlanUninstallKeys: %v", err)
	}
	c.ApplyKeys(context.Background(), back, false)

	for label, command := range map[string]string{"my-editor": wrapper, "my-picker": popup} {
		held := false
		for _, b := range w.Bindings {
			if b.Label == label && b.Command == command && b.Enabled {
				held = true
			}
		}
		if !held {
			t.Errorf("%s was rewritten, switched off or deleted: %+v", label, w.Bindings)
		}
	}
}

// A key moves between targets: home leaves ctrl+shift+u for ctrl+shift+j, and
// web takes ctrl+shift+u. web rewrites the entry revier-home in place, so
// home's new key written to the same entry would overwrite one of the two -
// and both steps would still report done.
func TestAKeyMovingBetweenTargetsLosesNeither(t *testing.T) {
	w := hosttest.NewKeyWriter("gnome",
		hosttest.Custom("<Shift><Control>u", `sh -lc "revier go home --picker"`, "revier-home"),
	)
	moved := prepared(t, revier.Project{
		Name: "setup", Path: "/home/user/setup",
		Targets: []revier.Target{
			{
				Name: "home", Home: true, Key: "ctrl-shift-j",
				Runtime: &revier.Realization{Launch: []string{"kitty"}, Match: revier.Match{Title: "^session:setup$"}},
			},
			{
				Name: "web", Key: "ctrl-shift-u",
				Window: &revier.Realization{Launch: []string{"chrome"}, Match: revier.Match{Class: "^chrome$"}},
			},
		},
	})
	c, plan := planInstall(t, w, moved)
	done := c.ApplyKeys(context.Background(), plan, false)
	for _, s := range done.Steps {
		if s.Err != "" || (!s.Done && s.Action != core.KeyOK) {
			t.Errorf("%s: done=%v err=%q", s.Chord, s.Done, s.Err)
		}
	}

	for chord, command := range map[string]string{
		"<Shift><Control>j": `sh -lc "revier go home --picker"`,
		"<Shift><Control>u": `sh -lc "revier go web --picker"`,
	} {
		held := w.Held(chord)
		if len(held) != 1 || held[0].Command != command {
			t.Errorf("%s is held by %+v, want %s alone", chord, held, command)
		}
	}
}

// An entry revier names is revier's whatever it runs. An older revier's keys
// ran scripts that are gone; read as somebody else's, --force switched them
// off and wrote a second entry beside each.
func TestAnOlderReviersEntriesAreRewrittenInPlace(t *testing.T) {
	w := hosttest.NewKeyWriter("gnome",
		hosttest.Custom("<Alt>space", `sh -lc "revier-popup"`, "revier-picker"),
		hosttest.Custom("<Shift><Control>o", `sh -lc "revier-go editor"`, "revier-editor"),
	)
	c, plan := planInstall(t, w, keyProject(t, "revier"))
	for _, chord := range []core.Chord{"alt+space", "ctrl+shift+o"} {
		if s := step(t, plan, chord); s.Action.Blocked() || s.Own != core.KeyUpdate {
			t.Errorf("%s: action %q, own %q; want revier's own entry updated without --force", chord, s.Action, s.Own)
		}
	}
	c.ApplyKeys(context.Background(), plan, false)

	for chord, command := range map[string]string{
		"<Alt>space":        `sh -lc "revier popup"`,
		"<Shift><Control>o": `sh -lc "revier go editor --picker"`,
	} {
		if held := w.Held(chord); len(held) != 1 || held[0].Command != command {
			t.Errorf("%s is held by %+v, want %s alone", chord, held, command)
		}
	}
	for _, b := range w.Bindings {
		if strings.Contains(b.Command, "revier-") {
			t.Errorf("%+v is left behind, want every old entry rewritten", b)
		}
	}
}

// Install then uninstall leaves the desktop as it was, except that what was
// evicted has to be switched back on by whatever wrote it. revier did not
// write it, so revier stores nothing to put it back from.
func TestUninstallDoesNotRestoreWhatItNeverWrote(t *testing.T) {
	w := theShellTool()
	c, plan := planInstall(t, w, keyProject(t, "revier"))
	c.ApplyKeys(context.Background(), plan, true)

	back, err := c.PlanUninstallKeys(context.Background(), []core.Project{keyProject(t, "revier")}, "alt+space")
	if err != nil {
		t.Fatalf("PlanUninstallKeys: %v", err)
	}
	c.ApplyKeys(context.Background(), back, false)

	if held := w.Held("<Shift><Control>u"); len(held) != 0 {
		t.Errorf("ctrl+shift+u is held by %+v, want nothing until os init runs", held)
	}
	// Every word of the evicted shortcut is still there to be switched on.
	found := false
	for _, b := range w.Bindings {
		if b.Label == "to-session-terminal" && b.Command == sessionTerminal {
			found = true
		}
	}
	if !found {
		t.Error("the shell tool's shortcut is gone, so os init has nothing to repair")
	}
}

// A disagreement in the configuration cannot be installed: writing either
// spelling of it is a guess. The report says the same thing and carries on,
// which is the difference between a diagnostic and a change.
func TestAPlanRefusesAConfigurationDisagreement(t *testing.T) {
	other := editorWanting(t, "setup", "ctrl-shift-e")
	c := &core.Core{KeyBinder: theShellTool()}
	_, err := c.PlanInstallKeys(context.Background(), []core.Project{keyProject(t, "revier"), other}, "alt+space", "")
	if !errors.Is(err, core.ErrKeyConflict) {
		t.Fatalf("err = %v, want ErrKeyConflict", err)
	}
	if !strings.Contains(err.Error(), "editor") {
		t.Errorf("error = %q, want it to name the target", err)
	}
	// The same state is a report, not a refusal.
	if _, err := c.KeyReport(context.Background(), []core.Project{keyProject(t, "revier"), other}, "alt+space"); err != nil {
		t.Errorf("Keys refused a state it is supposed to report: %v", err)
	}
}

// The refusal names every spelling once, as a sentence: two are joined by
// "and", three by a comma and an "and".
func TestARefusalNamesEverySpellingOnce(t *testing.T) {
	c := &core.Core{KeyBinder: theShellTool()}
	for want, projects := range map[string][]core.Project{
		"editor wants ctrl+shift+e and editor wants ctrl+shift+o.":                            {editorWanting(t, "setup", "ctrl-shift-e"), editorWanting(t, "revier", "ctrl-shift-o")},
		"editor wants ctrl+shift+e, editor wants ctrl+shift+o and editor wants ctrl+shift+w.": {editorWanting(t, "setup", "ctrl-shift-e"), editorWanting(t, "revier", "ctrl-shift-o"), editorWanting(t, "notes", "ctrl-shift-w")},
	} {
		_, err := c.PlanInstallKeys(context.Background(), projects, "alt+space", "")
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("error = %v, want it to say %q", err, want)
		}
	}
}

// One key that cannot be written must not take the others with it. Stopping
// would hide the reason behind the first failure.
func TestOneFailedKeyDoesNotStopTheRest(t *testing.T) {
	w := hosttest.NewKeyWriter("gnome")
	w.FailAt = 1
	c, plan := planInstall(t, w, keyProject(t, "revier"))

	done := c.ApplyKeys(context.Background(), plan, false)
	if len(done.Steps) != 3 {
		t.Fatalf("got %d steps, want 3", len(done.Steps))
	}
	if s := done.Steps[0]; s.Done || !strings.Contains(s.Err, "refused") {
		t.Errorf("%s: done %v, error %q; want the reason", s.Chord, s.Done, s.Err)
	}
	for _, s := range done.Steps[1:] {
		if !s.Done || s.Err != "" {
			t.Errorf("%s: done %v, error %q; want it written", s.Chord, s.Done, s.Err)
		}
	}
}

// With --force the shortcut in the way is switched off before revier's is
// written. When the write then fails, the key may run nothing at all, and the
// error against it has to say what was switched off, or the user is left with
// a dead key and a reason that does not explain it.
func TestAFailedWriteNamesWhatItAlreadySwitchedOff(t *testing.T) {
	w := theShellTool()
	c, plan := planInstall(t, w, keyProject(t, "revier"))
	plan.Steps = []core.KeyStep{step(t, plan, "ctrl+shift+u")}
	w.FailAt = 2

	s := step(t, c.ApplyKeys(context.Background(), plan, true), "ctrl+shift+u")
	for _, want := range []string{"bind revier-home: refused", "to-session-terminal", "switched off"} {
		if !strings.Contains(s.Err, want) {
			t.Errorf("error = %q, want it to name %q", s.Err, want)
		}
	}
}

// A desktop revier can read and not change must say so, rather than reporting
// a plan that quietly did nothing.
func TestADesktopThatCannotBeWrittenIsReported(t *testing.T) {
	c := &core.Core{KeyBinder: hosttest.NewKeys("gnome")}
	plan, err := c.PlanInstallKeys(context.Background(), []core.Project{keyProject(t, "revier")}, "alt+space", "")
	if err != nil {
		t.Fatalf("PlanInstallKeys: %v", err)
	}
	done := c.ApplyKeys(context.Background(), plan, true)
	for _, s := range done.Steps {
		if !strings.Contains(s.Err, "cannot be changed") {
			t.Errorf("%s error = %q, want it to say the desktop cannot be changed", s.Chord, s.Err)
		}
	}
}

func theWebProject(t *testing.T) core.Project {
	t.Helper()
	return prepared(t, revier.Project{
		Name: "setup", Path: "/home/user/setup",
		Targets: []revier.Target{
			{
				Name: "web", Key: "ctrl-shift-i",
				Window: &revier.Realization{Launch: []string{"chrome"}, Match: revier.Match{Class: "^chrome$"}},
			},
		},
	})
}

// A desktop default sitting on a chord another program's shortcut also holds
// is still a setting nothing else puts back, so it carries its undo. The
// status names the shortcut, because that is what a user acts on first; what
// the step has to evict is read off the chord instead.
func TestADefaultEvictedBesideAShortcutStillCarriesItsUndo(t *testing.T) {
	w := hosttest.NewKeyWriter("gnome",
		hosttest.Custom("<Alt>space", sessionSelector, "start-session-selector"),
		hosttest.Builtin("<Alt>space", "org.gnome.desktop.wm.keybindings", "activate-window-menu"),
	)
	c, plan := planInstall(t, w, keyProject(t, "revier"))

	s := step(t, plan, "alt+space")
	if s.Action != core.KeyTakeOver {
		t.Fatalf("action = %q, want a take over", s.Action)
	}
	if !strings.Contains(s.Undo, "gsettings reset org.gnome.desktop.wm.keybindings activate-window-menu") {
		t.Errorf("undo = %q, want the line that returns the desktop default", s.Undo)
	}
	c.ApplyKeys(context.Background(), plan, true)
	if held := w.Held("<Alt>space"); len(held) != 1 || held[0].Source != revier.BindingCustom {
		t.Errorf("alt+space is held by %+v, want revier's own shortcut alone", held)
	}
}

// Two desktop defaults on one chord are two settings to put back, so both
// lines are printed. One of them alone would be a way back that does not work.
func TestTwoDefaultsOnOneChordCarryBothUndoLines(t *testing.T) {
	w := hosttest.NewKeyWriter("gnome",
		hosttest.Builtin("<Alt>space", "org.gnome.desktop.wm.keybindings", "activate-window-menu"),
		hosttest.Builtin("<Alt>space", "org.gnome.shell.keybindings", "toggle-overview"),
	)
	_, plan := planInstall(t, w, keyProject(t, "revier"))

	s := step(t, plan, "alt+space")
	for _, want := range []string{"activate-window-menu", "toggle-overview"} {
		if !strings.Contains(s.Undo, want) {
			t.Errorf("undo = %q, want it to name %q", s.Undo, want)
		}
	}
}

// revier's own shortcut with an old command, and a desktop default on the same
// key. Rewriting the command alone would report the key as revier's while the
// default is still what fires, so the default has to go - and taking it needs
// --force like any other key revier was not given.
func TestAStaleShortcutUnderADesktopDefaultNeedsForce(t *testing.T) {
	w := hosttest.NewKeyWriter("gnome",
		hosttest.Custom("<Shift><Control>o", `sh -lc "revier go edit --picker"`, "revier-editor"),
		hosttest.Builtin("<Shift><Control>o", "org.gnome.desktop.wm.keybindings", "toggle-maximized"),
	)
	c, plan := planInstall(t, w, keyProject(t, "revier"))

	s := step(t, plan, "ctrl+shift+o")
	if !s.Action.Blocked() {
		t.Fatalf("action = %q, want one that --force has to allow", s.Action)
	}
	if !strings.Contains(s.Undo, "toggle-maximized") {
		t.Errorf("undo = %q, want the line that returns the desktop default", s.Undo)
	}

	c.ApplyKeys(context.Background(), plan, false)
	for _, call := range w.Calls {
		if strings.HasPrefix(call, "disable") {
			t.Errorf("the desktop default was cleared without --force: %v", w.Calls)
		}
	}

	_, again := planInstall(t, w, keyProject(t, "revier"))
	c.ApplyKeys(context.Background(), again, true)
	held := w.Held("<Shift><Control>o")
	if len(held) != 1 || held[0].Command != `sh -lc "revier go editor --picker"` {
		t.Errorf("ctrl+shift+o is held by %+v, want revier's own shortcut alone", held)
	}
}

// Installing either spelling of a disagreement is a guess; removing what
// revier wrote is not. Refusing here would leave a user unable to give the
// keys back until the file that disagrees is fixed.
func TestUninstallDoesNotRefuseAConfigurationDisagreement(t *testing.T) {
	other := editorWanting(t, "setup", "ctrl-shift-e")
	w := hosttest.NewKeyWriter("gnome",
		hosttest.Custom("<Alt>space", `sh -lc "revier popup"`, "revier-picker"),
	)
	c := &core.Core{KeyBinder: w}
	projects := []core.Project{keyProject(t, "revier"), other}

	plan, err := c.PlanUninstallKeys(context.Background(), projects, "alt+space")
	if err != nil {
		t.Fatalf("PlanUninstallKeys refused a state it can act on: %v", err)
	}
	c.ApplyKeys(context.Background(), plan, false)
	if len(w.Bindings) != 0 {
		t.Errorf("bindings after uninstall = %+v, want revier's own gone", w.Bindings)
	}
}

// A shortcut an older revier installed for a misspelled key is still revier's:
// the target that asks for the key is refused, and uninstall removes it.
func TestUninstallRemovesAShortcutOnAMisspelledKey(t *testing.T) {
	w := hosttest.NewKeyWriter("gnome", hosttest.Custom("<Alt>spcae", `sh -lc "revier popup"`, "revier-picker"))
	c := &core.Core{KeyBinder: w}
	report, err := c.KeyReport(t.Context(), nil, "alt+space")
	if err != nil || len(report.Orphaned) != 1 || report.Orphaned[0].Status != core.KeyInert {
		t.Errorf("orphaned = %+v, %v, want the shortcut, inert", report.Orphaned, err)
	}
	plan, err := c.PlanUninstallKeys(t.Context(), nil, "alt+space")
	if err != nil {
		t.Fatalf("PlanUninstallKeys: %v", err)
	}
	c.ApplyKeys(t.Context(), plan, false)
	if len(w.Bindings) != 0 {
		t.Errorf("bindings after uninstall = %+v, want the misspelled key's gone", w.Bindings)
	}
}

// A step removes everything of revier's on its chord, so two shortcuts on one
// chord are one step. Two would remove each entry twice and print the key
// twice.
func TestTwoOrphansOnOneChordAreOneStep(t *testing.T) {
	w := hosttest.NewKeyWriter("gnome",
		hosttest.Custom("<Shift><Control>y", `sh -lc "revier go diff --picker"`, "revier-diff"),
		hosttest.Custom("<Shift><Control>y", `sh -lc "revier go review --picker"`, "revier-review"),
	)
	c := &core.Core{KeyBinder: w}
	plan, err := c.PlanUninstallKeys(context.Background(), []core.Project{keyProject(t, "revier")}, "alt+space")
	if err != nil {
		t.Fatalf("PlanUninstallKeys: %v", err)
	}

	n := 0
	for _, s := range plan.Steps {
		if s.Chord == "ctrl+shift+y" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("ctrl+shift+y got %d steps, want 1: %+v", n, plan.Steps)
	}
	c.ApplyKeys(context.Background(), plan, false)
	if len(w.Calls) != 2 {
		t.Errorf("calls = %v, want one remove per shortcut", w.Calls)
	}
}

// revier's own shortcut being right does not make the key revier's while a
// desktop default sits on the same chord: GNOME still has the setting, and a
// run that reported "ok" would be reporting a key that does not work.
func TestADesktopDefaultBesideRevierOwnShortcutIsNotOK(t *testing.T) {
	w := hosttest.NewKeyWriter("gnome",
		hosttest.Custom("<Alt>space", `sh -lc "revier popup"`, "revier-picker"),
		hosttest.Builtin("<Alt>space", "org.gnome.desktop.wm.keybindings", "activate-window-menu"),
	)
	c, plan := planInstall(t, w, keyProject(t, "revier"))

	s := step(t, plan, "alt+space")
	if s.Action != core.KeyClear {
		t.Fatalf("action = %q, want clear: the desktop default still fires", s.Action)
	}
	if !strings.Contains(s.Undo, "activate-window-menu") {
		t.Errorf("undo = %q, want the reset for the setting it clears", s.Undo)
	}
	// And it needs --force, because clearing a GNOME setting always does.
	c.ApplyKeys(context.Background(), plan, false)
	for _, call := range w.Calls {
		if strings.HasPrefix(call, "disable") {
			t.Errorf("a GNOME setting was cleared without --force: %v", w.Calls)
		}
	}
}

// The state left when another program switches its evicted shortcut on again:
// revier's shortcut is right, and the other one is on beside it, so both fire.
// The step takes the key from the other one alone - revier's own is never what
// is in the way - and says revier's own is already right rather than about to
// be created.
func TestAnotherShortcutBesideRevierOwnIsTheOnlyThingInTheWay(t *testing.T) {
	w := hosttest.NewKeyWriter("gnome",
		hosttest.Custom("<Alt>space", `sh -lc "revier popup"`, "revier: picker"),
		hosttest.Custom("<Alt>space", sessionSelector, "start-session-selector"),
	)
	c, plan := planInstall(t, w, keyProject(t, "revier"))

	s := step(t, plan, "alt+space")
	if s.Action != core.KeyTakeOver {
		t.Fatalf("action = %q, want a take over", s.Action)
	}
	if s.HeldBy != "start-session-selector" {
		t.Errorf("held by = %q, want only the shell tool's shortcut", s.HeldBy)
	}
	if s.Own != core.KeyOK {
		t.Errorf("own = %q, want ok: revier's shortcut is already right", s.Own)
	}

	c.ApplyKeys(context.Background(), plan, true)
	held := w.Held("<Alt>space")
	if len(held) != 1 || held[0].Label != "revier: popup" {
		t.Errorf("alt+space is held by %+v, want revier's own shortcut alone", held)
	}
}

// legacyPopupKey is the trigger key as a revier that named its row "picker"
// wrote it: in its own entry, under the name revier: picker.
func legacyPopupKey() revier.Binding {
	b := hosttest.Custom("<Alt>space", `sh -lc "revier popup"`, "revier-picker")
	b.Label = "revier: picker"
	return b
}

// A trigger key an older revier wrote under the name revier: picker is still
// revier's: status reports it active and not as an orphan, and install renames
// it in place rather than writing a second entry beside it.
func TestATriggerKeyUnderTheOldNameIsRevierOwnAndRenamed(t *testing.T) {
	w := hosttest.NewKeyWriter("gnome", legacyPopupKey())
	c := &core.Core{KeyBinder: w}

	report, err := c.KeyReport(context.Background(), nil, "alt+space")
	if err != nil {
		t.Fatalf("Keys: %v", err)
	}
	if row := report.Rows[0]; row.Target != core.PopupTarget || row.Status != core.KeyActive {
		t.Errorf("row = %+v, want the popup's row active", row)
	}
	if len(report.Orphaned) != 0 {
		t.Errorf("orphaned = %+v, want none", report.Orphaned)
	}

	_, plan := planInstall(t, w)
	if got := step(t, plan, "alt+space").Action; got != core.KeyRename {
		t.Fatalf("action = %q, want rename", got)
	}
	c.ApplyKeys(context.Background(), plan, false)
	held := w.Held("<Alt>space")
	if len(held) != 1 || held[0].ID != "revier-picker" || held[0].Label != "revier: popup" {
		t.Errorf("alt+space is held by %+v, want the old entry renamed revier: popup", held)
	}
}

// A trigger key moved to another chord rewrites the entry an older revier
// wrote, so the old chord stops opening the popup.
func TestAMovedTriggerKeyRewritesTheOldEntry(t *testing.T) {
	w := hosttest.NewKeyWriter("gnome", legacyPopupKey())
	c := &core.Core{KeyBinder: w}

	plan, err := c.PlanInstallKeys(context.Background(), nil, "ctrl+alt+p", "")
	if err != nil {
		t.Fatalf("PlanInstallKeys: %v", err)
	}
	c.ApplyKeys(context.Background(), plan, false)
	if held := w.Held("<Alt>space"); len(held) != 0 {
		t.Errorf("alt+space is still held by %+v", held)
	}
	held := w.Held("<Control><Alt>p")
	if len(held) != 1 || held[0].ID != "revier-picker" {
		t.Errorf("ctrl+alt+p is held by %+v, want the old entry moved there", held)
	}
}

// A target with a key cannot take the name of the trigger key's row, nor of
// the entry the desktop keeps it in.
func TestATargetWithAKeyCannotTakeTheTriggerKeyNames(t *testing.T) {
	for _, name := range []revier.TargetName{core.PopupTarget, "picker"} {
		if core.ValidateKeyTarget(name) == nil {
			t.Errorf("a keyed target named %q was accepted", name)
		}
	}
}

// Uninstall removes a trigger key an older revier wrote under the old name.
func TestUninstallRemovesATriggerKeyUnderTheOldName(t *testing.T) {
	w := hosttest.NewKeyWriter("gnome", legacyPopupKey())
	c := &core.Core{KeyBinder: w}
	plan, err := c.PlanUninstallKeys(context.Background(), nil, "alt+space")
	if err != nil {
		t.Fatalf("PlanUninstallKeys: %v", err)
	}
	c.ApplyKeys(context.Background(), plan, false)
	if len(w.Bindings) != 0 {
		t.Errorf("bindings after uninstall = %+v, want none", w.Bindings)
	}
}

// A shortcut a user bound by hand to revier's command, in an entry of their
// own, keeps the name the user gave it.
func TestAHandBoundTriggerKeyKeepsItsName(t *testing.T) {
	w := hosttest.NewKeyWriter("gnome", hosttest.Custom("<Alt>space", `sh -lc "revier popup"`, "my-popup"))
	_, plan := planInstall(t, w)
	if got := step(t, plan, "alt+space").Action; got != core.KeyOK {
		t.Errorf("action = %q, want ok", got)
	}
}

// goKey is a shortcut that runs revier's command for a target, in the entry id.
func goKey(chord, target, id string) revier.Binding {
	return hosttest.Custom(chord, `sh -lc "revier go `+target+` --picker"`, id)
}

// A shortcut an install wrote for a target that is gone, or that has no key any
// more, still fires and holds the key from every other program. The install takes
// it away, and neither what the user bound by hand nor what they made of an entry
// of revier's.
func TestInstallRemovesTheShortcutsNoTargetWants(t *testing.T) {
	w := hosttest.NewKeyWriter("gnome",
		goKey("F9", "notes", "revier-notes"),
		goKey("F9", "notes", "custom0"),
		goKey("F10", "notes", "custom1"),
		hosttest.Custom("F11", "firefox", "revier-web"),
		hosttest.Custom("F12", "firefox", "custom2"),
		hosttest.Custom("F8", `sh -lc "revier-go notes"`, "revier-notes-2"),
		hosttest.Custom("<Alt>space", sessionSelector, "start-session-selector"),
		goKey("F7", "popup", "revier-popup"),
	)
	c, plan := planInstall(t, w, keyProject(t, "revier"))
	if s := step(t, plan, "f9"); s.Action != core.KeyRemove || s.HeldBy != "revier-notes" {
		t.Errorf("f9 = %+v, want revier's own shortcut removed", s)
	}
	if len(w.Calls) != 0 {
		t.Errorf("the plan changed the desktop: %v", w.Calls)
	}

	if s := step(t, c.ApplyKeys(t.Context(), plan, false), "f9"); !s.Done || s.Err != "" {
		t.Errorf("f9 = %+v, want it done", s)
	}
	if held := w.Held("F9"); len(held) != 1 || held[0].ID != "custom0" {
		t.Errorf("f9 is held by %+v, want the user's own shortcut alone", held)
	}
	if held := append(w.Held("F8"), w.Held("F7")...); len(held) != 0 {
		t.Errorf("%+v stay, want what v0.5.0 wrote and the key of a target named popup removed", held)
	}
	for _, chord := range []string{"F10", "F11", "F12"} {
		if len(w.Held(chord)) != 1 {
			t.Errorf("%s lost the user's own shortcut", chord)
		}
	}
}

// The key of a target that did not load is not known, so a shortcut that no
// loaded target wants can be its own. The install after the file is mended
// removes what nothing wants then.
func TestInstallRemovesNoShortcutWhileAKeyIsNotKnown(t *testing.T) {
	broken := core.PrepareProject(revier.Project{Name: "demo"})
	broken.Invalid, broken.Unparsed = errors.New("demo.toml: no such key"), true
	refused := editorWanting(t, "demo", "ctrl-shift-o")
	refused.Refuse(0, errors.New("target editor: refused"))

	for what, tc := range map[string]struct {
		projects []core.Project
		unread   string
		kept     string
	}{
		"a project file that does not load": {[]core.Project{keyProject(t, "revier"), broken}, "", "project demo did not load whole"},
		"a refused target":                  {[]core.Project{keyProject(t, "revier"), refused}, "", "project demo did not load whole"},
		"a refused shared target":           {[]core.Project{keyProject(t, "revier")}, "config.toml did not load whole", "config.toml did not load whole"},
	} {
		w := hosttest.NewKeyWriter("gnome", goKey("F9", "notes", "revier-notes"))
		c := &core.Core{KeyBinder: w}
		plan, err := c.PlanInstallKeys(t.Context(), tc.projects, "alt+space", tc.unread)
		if err != nil {
			t.Fatalf("%s: PlanInstallKeys: %v", what, err)
		}
		if s := step(t, plan, "f9"); s.Action != core.KeyKeep || s.Kept != tc.kept {
			t.Errorf("%s: f9 = %+v, want it kept for %q", what, s, tc.kept)
		}
		c.ApplyKeys(t.Context(), plan, true)
		if len(w.Held("F9")) != 1 || len(w.Held("<Alt>space")) != 1 {
			t.Errorf("%s: bindings = %+v, want f9 kept and the free keys installed", what, w.Bindings)
		}

		c, plan = planInstall(t, w, keyProject(t, "revier"))
		c.ApplyKeys(t.Context(), plan, false)
		if held := w.Held("F9"); len(held) != 0 {
			t.Errorf("%s: f9 is held by %+v after the file is mended", what, held)
		}
	}
}

// A key that goes to another target, whether its old target goes or takes a key
// of its own, is right after one install, which the next one has nothing to add to.
func TestAKeyMovedToAnotherTargetTakesOneInstall(t *testing.T) {
	for what, tc := range map[string]struct {
		had  []revier.Binding
		want string
	}{
		"the old target is gone":      {[]revier.Binding{goKey("<Shift><Control>o", "notes", "revier-notes"), goKey("F9", "editor", "revier-editor")}, "<Shift><Control>o"},
		"the key is new":              {[]revier.Binding{goKey("F9", "editor", "revier-editor")}, "<Shift><Control>o"},
		"the two targets change keys": {[]revier.Binding{goKey("<Shift><Control>o", "home", "revier-home"), goKey("<Shift><Control>u", "editor", "revier-editor")}, "<Shift><Control>o"},
	} {
		w := hosttest.NewKeyWriter("gnome", tc.had...)
		c, plan := planInstall(t, w, keyProject(t, "revier"))
		c.ApplyKeys(t.Context(), plan, false)

		if held := w.Held(tc.want); len(held) != 1 || held[0].Command != `sh -lc "revier go editor --picker"` {
			t.Errorf("%s: %s is held by %+v, want the editor's shortcut", what, tc.want, held)
		}
		if held := w.Held("F9"); len(held) != 0 {
			t.Errorf("%s: f9 is held by %+v, want nothing", what, held)
		}
		if len(w.Bindings) != 3 {
			t.Errorf("%s: bindings = %+v, want one for each of the three keys", what, w.Bindings)
		}
		_, again := planInstall(t, w, keyProject(t, "revier"))
		for _, s := range again.Steps {
			if s.Action != core.KeyOK {
				t.Errorf("%s: the next install has %+v to do", what, s)
			}
		}
	}
}

// A target's new key that something else holds is not written without --force,
// and a write can fail: the target keeps the key it had until the new one is
// there, also in an entry that an earlier move left under another target's name.
func TestATargetKeepsItsOldKeyUntilItsNewOneIsWritten(t *testing.T) {
	old := goKey("F9", "editor", "revier-notes")
	old.Command = `sh -lc "revier-go editor"`
	for id, had := range map[string]revier.Binding{
		"its own entry":          goKey("F9", "editor", "revier-editor"),
		"another target's entry": goKey("F9", "editor", "revier-notes"),
		"an entry of v0.5.0":     old,
	} {
		w := hosttest.NewKeyWriter("gnome",
			had,
			hosttest.Custom("<Shift><Control>o", sessionEditor, "to-editor-window"),
		)
		c, plan := planInstall(t, w, editorWanting(t, "revier", "ctrl-shift-o"))
		c.ApplyKeys(t.Context(), plan, false)
		if s := step(t, plan, "ctrl+shift+o"); len(w.Held("F9")) != 1 || !slices.Equal(s.Old, []core.Chord{"f9"}) {
			t.Errorf("%s: step %+v, bindings %+v, want f9 kept and named", id, s, w.Bindings)
		}

		_, plan = planInstall(t, w, editorWanting(t, "revier", "ctrl-shift-o"))
		w.FailAt = len(w.Calls) + 2 // what holds the key is switched off, and the write fails
		plan.Steps = []core.KeyStep{step(t, plan, "ctrl+shift+o")}
		if s := c.ApplyKeys(t.Context(), plan, true).Steps[0]; s.Err == "" || len(w.Held("F9")) != 1 {
			t.Errorf("%s: step %+v, bindings %+v, want it failed and f9 kept", id, s, w.Bindings)
		}

		_, plan = planInstall(t, w, editorWanting(t, "revier", "ctrl-shift-o"))
		c.ApplyKeys(t.Context(), plan, true)
		if held := w.Held("F9"); len(held) != 0 || len(w.Held("<Shift><Control>o")) == 0 {
			t.Errorf("%s: bindings = %+v after --force, want the new key alone", id, w.Bindings)
		}
	}
}

// The entry named after a target can run another one's command after a key moved
// between them. That other target is gone, so its shortcut goes, also while the
// first one's new key is held.
func TestInstallRemovesAGoneTargetsShortcutFromAnotherOnesEntry(t *testing.T) {
	w := hosttest.NewKeyWriter("gnome",
		goKey("F9", "notes", "revier-editor"),
		hosttest.Custom("<Shift><Control>o", sessionEditor, "to-editor-window"),
	)
	c, plan := planInstall(t, w, editorWanting(t, "revier", "ctrl-shift-o"))
	c.ApplyKeys(t.Context(), plan, false)
	if held := w.Held("F9"); len(held) != 0 {
		t.Errorf("f9 is held by %+v, want nothing", held)
	}
}

// An entry of revier's that the user gave another command is not written over for
// a target's new key.
func TestInstallWritesOverNoCommandOfTheUsers(t *testing.T) {
	w := hosttest.NewKeyWriter("gnome", hosttest.Custom("F9", "firefox", "revier-editor"))
	c, plan := planInstall(t, w, editorWanting(t, "revier", "ctrl-shift-o"))
	c.ApplyKeys(t.Context(), plan, false)
	if len(w.Held("F9")) != 1 || len(w.Held("<Shift><Control>o")) != 1 {
		t.Errorf("bindings = %+v, want the user's f9 beside the editor's key", w.Bindings)
	}
}

// A project that a rule refused has parsed, so its keys are known.
func TestInstallRemovesAShortcutBesideAProjectThatARuleRefused(t *testing.T) {
	refused := keyProject(t, "revier")
	refused.Invalid = errors.New("git_url: no such form")
	w := hosttest.NewKeyWriter("gnome", goKey("F9", "notes", "revier-notes"))
	c, plan := planInstall(t, w, refused)
	c.ApplyKeys(t.Context(), plan, false)
	if len(w.Held("F9")) != 0 || len(w.Held("<Shift><Control>o")) != 1 {
		t.Errorf("bindings = %+v, want f9 gone and the project's keys there", w.Bindings)
	}
}

// A shortcut that is switched off runs nothing, so no line says that the target
// keeps it.
func TestAnOldKeyThatIsSwitchedOffIsNotSaidToBeKept(t *testing.T) {
	off := goKey("F9", "editor", "revier-notes")
	off.Enabled = false
	w := hosttest.NewKeyWriter("gnome", off)
	c, plan := planInstall(t, w, editorWanting(t, "revier", "ctrl-shift-o"))
	if s := step(t, plan, "ctrl+shift+o"); len(s.Old) != 0 {
		t.Errorf("old = %v, want none", s.Old)
	}
	c.ApplyKeys(t.Context(), plan, false)
	if len(w.Bindings) != 2 {
		t.Errorf("bindings = %+v, want the old entry gone", w.Bindings)
	}
}
