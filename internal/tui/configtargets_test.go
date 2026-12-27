package tui_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/theme"
	"github.com/hk9890/revier/internal/tui"
)

// The screen lists every shared target with its key and where it opens: a
// target that lists its tabs with them, and a tab with the target it is inside.
func TestTheConfigScreenListsTheSharedTargets(t *testing.T) {
	m, _ := targetsSurface(t)
	m, _ = press(m, "alt+c")
	for _, want := range []string{"ctrl+shift+u", "runtime, tabs: agent · home", "ctrl+shift+o", "window: idea {{.Path}}", "tab of home, 2 panels", "add a target"} {
		if !strings.Contains(screen(m), want) {
			t.Errorf("config screen does not say %q:\n%s", want, screen(m))
		}
	}
}

// Both screens list the targets in the file's order, so a tab is not under
// its container there: its row names the container after its name.
func TestATabsRowNamesItsContainerOnBothScreens(t *testing.T) {
	onConfig, _ := targetsSurface(t)
	onConfig, _ = press(onConfig, "alt+c")
	onProject, _, _ := projectSurface(t, demoProject, hosttest.NewRuntime("rt"))
	onProject, _ = press(onProject, "alt+e")
	for name, m := range map[string]tui.Model{"config": onConfig, "project": onProject} {
		if !strings.Contains(screen(m), "agent in home") {
			t.Errorf("%s screen does not name the tab's container after its name:\n%s", name, screen(m))
		}
	}
}

// A field changed in the form is written in place, its comment kept, and the
// screen shows it.
func TestTheConfigScreenChangesASharedTarget(t *testing.T) {
	m, root := targetsSurface(t)
	m, _ = press(onTargetRow(m, 1), "enter")
	m = downs(m, 13) // name, key, home, the runtime's eight fields, add a panel, the window's name: its command
	m = typeInto(clearField(m), "code {{.Path}}")
	m, _ = press(m, "enter")

	want := strings.Replace(sharedTargets, `launch = ["idea", "{{.Path}}"] # IntelliJ`, `launch = ["code", "{{.Path}}"] # IntelliJ`, 1)
	if got := fileText(t, config.File(root)); got != want {
		t.Errorf("config.toml =\n%s\nwant\n%s", got, want)
	}
	if !strings.Contains(screen(m), "window: code {{.Path}}") {
		t.Errorf("config screen does not show the new command:\n%s", screen(m))
	}
}

// Panels are a list in the form: one deleted, one added with a kind, a title
// and a command, and all of it written when the target is saved.
func TestTheConfigScreenEditsPanels(t *testing.T) {
	m, root := targetsSurface(t)
	m, _ = press(onTargetRow(m, 2), "enter")
	m = downs(m, 11) // the agent panel
	m, _ = press(m, "alt+d")
	m = downs(m, 1) // add a panel
	m, _ = press(m, "enter")
	m, _ = press(m, "right") // shell to tool
	m, _ = press(m, "tab")
	m = typeInto(m, "tests")
	m, _ = press(m, "tab")
	m = typeInto(m, "mise watch")
	m, _ = press(m, "enter")
	if got := fileText(t, config.File(root)); got != sharedTargets {
		t.Fatalf("config.toml changed before the target was saved:\n%s", got)
	}
	m, _ = press(m, "up")
	m, _ = press(m, "up") // active
	m, _ = press(m, "enter")
	if !strings.Contains(screen(m), "tab of home, 2 panels") {
		t.Errorf("config screen does not show the saved panels:\n%s", screen(m))
	}

	want := strings.Replace(sharedTargets, `    # the agent
    [[target.runtime.panels]]
    kind = "agent"
    title = "Claude Code"
    command = ["claude"]
    [[target.runtime.panels]]
    kind = "shell"
    title = "shell"
`, `    # the agent
    [[target.runtime.panels]]
    kind = "shell"
    title = "shell"
    [[target.runtime.panels]]
    kind = "tool"
    title = "tests"
    command = ["mise", "watch"]
`, 1)
	if got := fileText(t, config.File(root)); got != want {
		t.Errorf("config.toml =\n%s\nwant\n%s", got, want)
	}
}

// A panel names an agent in the place of its command, and the screen shows
// the name.
func TestTheConfigScreenNamesAPanelsAgent(t *testing.T) {
	const agent = "[[agent]]\nname = \"claude\"\ncommand = [\"claude\"]\n"
	m, root := targetsSurfaceOver(t, agent+sharedTargets)
	m, _ = press(onTargetRow(m, 2), "enter")
	m = downs(m, 11) // the agent panel
	m, _ = press(m, "enter")
	m, _ = press(m, "tab")
	m, _ = press(m, "tab") // its command
	m = clearField(m)
	m, _ = press(m, "tab")
	m = typeInto(m, "claude")
	m, _ = press(m, "enter")
	if !strings.Contains(screen(m), "agent claude") {
		t.Errorf("target form does not show the panel's agent:\n%s", screen(m))
	}
	m, _ = press(m, "up") // active
	_, _ = press(m, "enter")

	want := agent + strings.Replace(sharedTargets, `    title = "Claude Code"
    command = ["claude"]
`, `    title = "Claude Code"
    agent = "claude"
`, 1)
	if got := fileText(t, config.File(root)); got != want {
		t.Errorf("config.toml =\n%s\nwant\n%s", got, want)
	}
}

// A new target is written at the end and listed.
func TestTheConfigScreenAddsASharedTarget(t *testing.T) {
	m, root := targetsSurface(t)
	m, _ = press(onTargetRow(m, 3), "enter")
	m = typeInto(m, "notes")
	m = downs(m, 13) // the window's command
	m = typeInto(m, "gedit")
	m = downs(m, 2) // its match class
	m = typeInto(m, "^gedit$")
	m, _ = press(m, "enter")

	want := sharedTargets + "\n[[target]]\nname = \"notes\"\n  [target.window]\n  launch = [\"gedit\"]\n  match = { class = \"^gedit$\" }\n"
	if got := fileText(t, config.File(root)); got != want {
		t.Errorf("config.toml =\n%s\nwant\n%s", got, want)
	}
	if !strings.Contains(screen(m), "window: gedit") {
		t.Errorf("config screen does not list the new target:\n%s", screen(m))
	}
}

// The form makes a tab: the target it is inside is a field of the runtime,
// and its panels are written under it. The command's note says what starts a
// target that has none.
func TestTheConfigScreenAddsATabWithAPanel(t *testing.T) {
	m, root := targetsSurface(t)
	m, _ = press(onTargetRow(m, 3), "enter")
	if !strings.Contains(screen(m), "empty when tabs or panels are what starts") {
		t.Errorf("the form does not say what starts a target with no command:\n%s", screen(m))
	}
	m = typeInto(m, "tickets")
	m = downs(m, 8) // inside
	m = typeInto(m, "home")
	m = downs(m, 3) // add a panel
	m, _ = press(m, "enter")
	m, _ = press(m, "right") // shell to tool
	m, _ = press(m, "tab")
	m = typeInto(m, "tests")
	m, _ = press(m, "tab")
	m = typeInto(m, "tt")
	m, _ = press(m, "enter")
	m, _ = press(m, "up") // active
	m, _ = press(m, "enter")

	want := sharedTargets + "\n[[target]]\nname = \"tickets\"\n  [target.runtime]\n  inside = \"home\"\n    [[target.runtime.panels]]\n    kind = \"tool\"\n    title = \"tests\"\n    command = [\"tt\"]\n"
	if got := fileText(t, config.File(root)); got != want {
		t.Errorf("config.toml =\n%s\nwant\n%s", got, want)
	}
	if !strings.Contains(screen(m), "tab of home, 1 panel") {
		t.Errorf("config screen does not list the new tab:\n%s", screen(m))
	}
}

// A target that says only what it is inside is still a runtime realization:
// the form hands it on, and the reason it is not written is the rule's, which
// names what the tab lacks.
func TestTheConfigScreenKeepsATabThatHasOnlyItsInside(t *testing.T) {
	m, root := targetsSurface(t)
	m, _ = press(onTargetRow(m, 3), "enter")
	m = typeInto(m, "tickets")
	m = downs(m, 8) // inside
	m = typeInto(m, "home")
	m, _ = press(m, "enter")
	if f := footer(m); !strings.Contains(f, `is inside "home" and has no launch argv and no panels`) {
		t.Errorf("footer = %q, want the tab refused for having nothing to run", f)
	}
	if got := fileText(t, config.File(root)); got != sharedTargets {
		t.Errorf("config.toml changed:\n%s", got)
	}
}

// A target of the form before tabs, panels on a runtime realization that is
// no tab, is refused in every project. Naming the target it is inside
// repairs it from the form.
func TestTheConfigScreenRepairsPanelsOnATargetThatIsNoTab(t *testing.T) {
	const oldForm = sharedTargets + `
[[target]]
name = "logs"
  [target.runtime]
  name = "logs:{{.Name}}"
  match = { title = "^logs:{{.Name}}$" }
    [[target.runtime.panels]]
    kind = "tool"
    command = ["tail"]
`
	m, root := targetsSurfaceOver(t, oldForm)
	if probs := problems(t, root); len(probs) != 1 || !strings.Contains(probs[0].Error(), `target "logs" runtime realization declares panels; only a tab has them`) {
		t.Fatalf("Problems = %v, want logs refused for its panels", probs)
	}

	m, _ = press(onTargetRow(m, 3), "enter")
	m = downs(m, 8) // inside
	m = typeInto(m, "home")
	m, _ = press(m, "enter")

	if got := fileText(t, config.File(root)); !strings.Contains(got, "  inside = \"home\"\n    [[target.runtime.panels]]\n    kind = \"tool\"") {
		t.Errorf("config.toml =\n%s\nwant logs inside home, its panel kept", got)
	}
	if probs := problems(t, root); len(probs) > 0 {
		t.Errorf("Problems = %v, want none", probs)
	}
	if !strings.Contains(screen(m), "tab of home, 1 panel") {
		t.Errorf("config screen does not list logs as a tab:\n%s", screen(m))
	}
}

// The form makes the target that lists its tabs: a home with a name, a match
// and the tab it opens with, beside a tab that was inside no declared target.
func TestTheConfigScreenAddsATargetThatListsItsTabs(t *testing.T) {
	const tabAlone = `[[target]]
name = "agent"
  [target.runtime]
  inside = "home"
    [[target.runtime.panels]]
    kind = "agent"
    command = ["claude"]
`
	m, root := targetsSurfaceOver(t, tabAlone)

	m, _ = press(onTargetRow(m, 1), "enter")
	m = typeInto(m, "home")
	m = downs(m, 2) // home
	m, _ = press(m, "right")
	m = downs(m, 1) // the runtime's name
	m = typeInto(m, "session:{{.Name}}")
	m = downs(m, 2) // its match title
	m = typeInto(m, "^session:{{.Name}}$")
	m = downs(m, 4) // tabs
	m = typeInto(m, "agent")
	m, _ = press(m, "enter")

	want := tabAlone + "\n[[target]]\nname = \"home\"\nhome = true\n  [target.runtime]\n  name = \"session:{{.Name}}\"\n  tabs = [\"agent\"]\n  match = { title = \"^session:{{.Name}}$\" }\n"
	if got := fileText(t, config.File(root)); got != want {
		t.Fatalf("config.toml =\n%s\nwant\n%s", got, want)
	}
	if probs := problems(t, root); len(probs) > 0 {
		t.Errorf("Problems = %v, want none", probs)
	}
	if !strings.Contains(screen(m), "runtime, tabs: agent · home") {
		t.Errorf("config screen does not list the tabs of home:\n%s", screen(m))
	}
}

// The list of tabs and the active tab are fields of the form: a tab added to
// the list and made the active one is written in place.
func TestTheConfigScreenChangesTheTabsAndTheActiveTab(t *testing.T) {
	const withNotes = sharedTargets + `
[[target]]
name = "notes"
  [target.runtime]
  inside = "home"
  launch = ["vi", "notes.md"]
`
	m, root := targetsSurfaceOver(t, withNotes)

	m, _ = press(onTargetRow(m, 0), "enter")
	for _, want := range []string{"the tabs it opens with, in order", "the tab that has the focus"} {
		if !strings.Contains(screen(m), want) {
			t.Errorf("the form does not say %q:\n%s", want, screen(m))
		}
	}
	m = downs(m, 9) // tabs
	m = typeInto(clearField(m), "notes, agent")
	m = downs(m, 1) // active
	m = typeInto(m, "agent")
	m, _ = press(m, "enter")

	want := strings.Replace(withNotes, `  tabs = ["agent"]`, "  tabs = [\"notes\", \"agent\"]\n  active = \"agent\"", 1)
	if got := fileText(t, config.File(root)); got != want {
		t.Fatalf("config.toml =\n%s\nwant\n%s", got, want)
	}
	if !strings.Contains(screen(m), "runtime, tabs: notes, agent · home") {
		t.Errorf("config screen does not list the new order:\n%s", screen(m))
	}

	m, _ = press(m, "enter") // the cursor is on the target that was saved
	m = downs(m, 10)         // active
	m = typeInto(clearField(m), "editor")
	m, _ = press(m, "enter")
	if f := footer(m); !strings.Contains(f, `has active "editor", which is not an entry of its tabs`) {
		t.Errorf("footer = %q, want the active tab refused", f)
	}
	if got := fileText(t, config.File(root)); got != want {
		t.Errorf("config.toml changed:\n%s", got)
	}
}

// Delete asks first. A target a project needs is not deleted, and the footer
// says why; one no project needs is.
func TestTheConfigScreenDeletesASharedTarget(t *testing.T) {
	m, root := targetsSurface(t)
	m, _ = press(onTargetRow(m, 0), "alt+d")
	if f := footer(m); !strings.Contains(f, `delete target "home" from every project?`) {
		t.Errorf("footer = %q, want the question", f)
	}
	m, _ = press(m, "y")
	if f := footer(m); !strings.Contains(f, "it would break") {
		t.Errorf("footer = %q, want the refusal", f)
	}
	if got := fileText(t, config.File(root)); got != sharedTargets {
		t.Errorf("config.toml changed:\n%s", got)
	}

	m, _ = press(m, "down")
	m, _ = press(m, "alt+d")
	m, _ = press(m, "y")
	if got := fileText(t, config.File(root)); strings.Contains(got, "editor") || !strings.Contains(got, "# IntelliJ") {
		t.Errorf("config.toml =\n%s\nwant editor gone and its comment kept", got)
	}
	if strings.Contains(screen(m), "window: idea") {
		t.Errorf("config screen still lists editor:\n%s", screen(m))
	}
}

// The form saves to the target it was opened on, also when config.toml got a
// target above it while the surface was away: the target now at the form's
// old place is not written over.
func TestTheTargetFormSavesToItsTargetAfterOneIsAddedAbove(t *testing.T) {
	m, root := targetsSurface(t)
	m, _ = press(onTargetRow(m, 1), "enter")
	m = rewritten(t, m, root, notesTarget+sharedTargets)
	m = downs(m, 13) // the window's command
	m = typeInto(clearField(m), "code {{.Path}}")
	m, _ = press(m, "enter")

	want := notesTarget + strings.Replace(sharedTargets, `launch = ["idea", "{{.Path}}"]`, `launch = ["code", "{{.Path}}"]`, 1)
	if got := fileText(t, config.File(root)); got != want {
		t.Errorf("config.toml =\n%s\nwant\n%s\nfooter: %s", got, want, footer(m))
	}
}

// The panels the form holds are written to the target they came from: a
// target with panels renamed and saved after another was added above it
// does not write them into the target now at its old place.
func TestTheTargetFormSavesItsPanelsAfterATargetIsAddedAbove(t *testing.T) {
	m, root := targetsSurface(t)
	m, _ = press(onTargetRow(m, 2), "enter")
	noTabs := notesTarget + strings.Replace(sharedTargets, "  tabs = [\"agent\"]\n", "", 1)
	m = rewritten(t, m, root, noTabs)
	m = typeInto(clearField(m), "helper")
	m, _ = press(m, "enter")

	if got, want := fileText(t, config.File(root)), strings.Replace(noTabs, `name = "agent"`, `name = "helper"`, 1); got != want {
		t.Errorf("config.toml =\n%s\nwant\n%s\nfooter: %s", got, want, footer(m))
	}
}

// The form saves to the target it was opened on when the list shrank to the
// form's old place: the edit is not taken for a new target.
func TestTheTargetFormSavesToItsTargetAfterOneAboveIsRemoved(t *testing.T) {
	m, root := targetsSurface(t)
	m, _ = press(onTargetRow(m, 2), "enter")
	m = rewritten(t, m, root, strings.Replace(sharedTargets, editorTarget, "", 1))
	m = downs(m, 1) // the key
	m = typeInto(m, "ctrl-shift-a")
	m, _ = press(m, "enter")

	got := fileText(t, config.File(root))
	if !strings.Contains(got, `key = "ctrl-shift-a"`) || strings.Count(got, `name = "agent"`) != 1 {
		t.Errorf("config.toml =\n%s\nwant agent's key written to agent\nfooter: %s", got, footer(m))
	}
}

// A target that left config.toml while its form was open is not written: the
// footer says so, and the form stays.
func TestTheTargetFormRefusesATargetThatIsGone(t *testing.T) {
	m, root := targetsSurface(t)
	m, _ = press(onTargetRow(m, 1), "enter")
	without := strings.Replace(sharedTargets, editorTarget, "", 1)
	m = rewritten(t, m, root, without)
	m, _ = press(m, "enter")

	if got := fileText(t, config.File(root)); got != without {
		t.Errorf("config.toml =\n%s\nwant it untouched", got)
	}
	if f := footer(m); !strings.Contains(f, `target "editor" is no longer in config.toml`) {
		t.Errorf("footer = %q, want it to say the target is gone", f)
	}
	if !strings.Contains(screen(m), "jetbrains-idea") {
		t.Errorf("the form is gone:\n%s", screen(m))
	}
}

// y answers the question for the target it was asked about, also when
// config.toml got a target above it while the question waited: the target
// now under the cursor is not deleted.
func TestTheDeleteQuestionDeletesItsTargetAfterOneIsAddedAbove(t *testing.T) {
	m, root := targetsSurface(t)
	m, _ = press(onTargetRow(m, 1), "alt+d")
	m = rewritten(t, m, root, notesTarget+sharedTargets)
	if f := footer(m); !strings.Contains(f, `delete target "editor"`) {
		t.Errorf("footer = %q, want the question about editor", f)
	}
	m, _ = press(m, "y")

	if got := fileText(t, config.File(root)); !strings.Contains(got, `name = "notes"`) || strings.Contains(got, `name = "editor"`) {
		t.Errorf("config.toml =\n%s\nwant editor gone and notes kept\nfooter: %s", got, footer(m))
	}
}

// A target that left config.toml while the question waited is not deleted,
// nor is the one now in its place: the footer says it is gone.
func TestTheDeleteQuestionRefusesATargetThatIsGone(t *testing.T) {
	m, root := targetsSurface(t)
	m, _ = press(onTargetRow(m, 1), "alt+d")
	without := strings.Replace(sharedTargets, editorTarget, "", 1)
	m = rewritten(t, m, root, without)
	m, _ = press(m, "y")

	if got := fileText(t, config.File(root)); got != without {
		t.Errorf("config.toml =\n%s\nwant it untouched", got)
	}
	if f := footer(m); !strings.Contains(f, `target "editor" is no longer in config.toml`) {
		t.Errorf("footer = %q, want it to say the target is gone", f)
	}
}

// problems is what config.Problems says of the first project under root.
func problems(t *testing.T, root string) []error {
	t.Helper()
	_, projects, err := config.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	return config.Problems(projects[0])
}

// A shared target the projects refuse says so on its row, with the reason, until
// it is mended there.
func TestTheConfigScreenMarksARefusedSharedTarget(t *testing.T) {
	inColour(t)
	web := "\n[[target]]\nname = \"web\"\nkey = \"ctrl-shift-o\"\n  [target.command]\n  run = [\"true\"]\n"
	m, root := targetsSurfaceOver(t, sharedTargets+web)
	m = onTargetRow(m, 3)
	want := `invalid: targets "editor" and "web" share key "ctrl+shift+o"`
	if row := selectedRow(t, m); !strings.Contains(row, "web") || !strings.Contains(row, want) {
		t.Errorf("row = %q, want web with %q", row, want)
	}
	m, _ = press(m, "up")
	if warned := theme.Default().PathMissing.Render("  " + want + `: "ctrl-shift-o" and "ctrl-shift-o"`); !strings.Contains(drawn(m), warned) {
		t.Errorf("no row says %q in the colour of a mistake:\n%s", warned, screen(m))
	}
	if n := strings.Count(screen(m), "invalid"); n != 1 {
		t.Errorf("%d rows are invalid, want web alone:\n%s", n, screen(m))
	}

	m = rewritten(t, m, root, sharedTargets)
	if s := screen(m); strings.Contains(s, "invalid") {
		t.Errorf("the mark stands after the file was mended elsewhere:\n%s", s)
	}
	m = rewritten(t, m, root, sharedTargets+web)
	if s := screen(m); !strings.Contains(s, "invalid") {
		t.Errorf("no mark after the file was broken elsewhere:\n%s", s)
	}

	m, _ = press(m, "down")
	m, _ = press(m, "enter")
	m = typeInto(clearField(downs(m, 1)), "ctrl-shift-i")
	m, _ = press(m, "enter")
	if s := screen(m); strings.Contains(s, "invalid") || !strings.Contains(s, "ctrl+shift+i") {
		t.Errorf("the mark stands after the key was changed on the screen:\n%s", s)
	}
}

// A shared target that config.toml's own rules refuse reaches no project, and is
// marked too.
func TestTheConfigScreenMarksASharedTargetOfTheWrongType(t *testing.T) {
	m, _ := targetsSurfaceOver(t, sharedTargets+"\n[[target]]\nname = \"web\"\nhome = \"yes\"\n")
	if row := selectedRow(t, onTargetRow(m, 3)); !strings.Contains(row, "web") || !strings.Contains(row, "invalid: ") {
		t.Errorf("row = %q, want web marked invalid", row)
	}
}

// A realization that starts nothing is named with nothing after it.
func TestATargetWithNoLaunchNamesItsHostAlone(t *testing.T) {
	m, _ := targetsSurfaceOver(t, sharedTargets+"\n[[target]]\nname = \"bare\"\n  [target.window]\n  match = { class = \"^bare$\" }\n")
	m = resize(onTargetRow(m, 0), 60, 40)
	for _, line := range lines(m) {
		if strings.HasSuffix(strings.TrimSpace(line), ":") {
			t.Errorf("row %q ends in a colon", line)
		}
	}
}

// A hint of a form is a note, in the notes' colour, and never a word that
// reads as a value filled in. The panel form's hints are true for the kind
// chosen: only a shell's speak of a shell.
func TestAFormsHintsAreNotesTrueForTheKind(t *testing.T) {
	m, _ := targetsSurface(t)
	m, _ = press(onTargetRow(resize(m, 80, 46), 3), "enter")
	if line := cursorOn(m); !strings.Contains(line, "name            such as editor; letters") {
		t.Errorf("a new target's name = %q, want an empty field and its note", line)
	}
	m = downs(m, 11) // add a panel
	m, _ = press(m, "enter")
	// The hints of the panel form follow its kind row.
	hints := func() (title, command, agent string) {
		t.Helper()
		l := lines(m)
		at := slices.IndexFunc(l, func(line string) bool { return strings.Contains(line, "kind  ") })
		if at < 0 || at+3 >= len(l) {
			t.Fatalf("no panel form:\n%s", screen(m))
		}
		return l[at+1], l[at+2], l[at+3]
	}
	if _, command, _ := hints(); !strings.Contains(command, "empty for your shell") {
		t.Errorf("a shell panel's command = %q, want it to say what empty means", command)
	}
	for _, kind := range []string{"tool", "agent"} {
		m, _ = press(m, "right")
		title, command, agent := hints()
		if !strings.Contains(cursorOn(m), kind) {
			t.Fatalf("the kind = %q, want %s", cursorOn(m), kind)
		}
		for _, line := range []string{title, command, agent} {
			if strings.Contains(line, "shell") {
				t.Errorf("a hint of the kind %s speaks of a shell: %q", kind, line)
			}
		}
		if !strings.Contains(command, "the program and its arguments") {
			t.Errorf("the command of the kind %s = %q, want what goes there", kind, command)
		}
	}

	inColour(t)
	note := theme.Default().Path.Render("the panel's first title")
	if !strings.Contains(m.View().Content, note) {
		t.Error("the title's hint is not in the colour of the notes around it")
	}
}

// A save that finds config.toml changed since the form was opened reads the
// files again and says how to go on: no restart, and no change of the focus.
func TestASaveOverAChangedConfigReadsItAgain(t *testing.T) {
	m, root := targetsSurface(t)
	m, _ = press(onTargetRow(m, 1), "enter")
	now := strings.Replace(sharedTargets, `"idea", `, `"zed", `, 1)
	if err := os.WriteFile(config.File(root), []byte(now), 0o644); err != nil {
		t.Fatal(err)
	}
	m, cmd := press(m, "enter")
	m, _ = deliver(m, cmd)
	if f := footer(m); strings.Contains(f, "restart") || !strings.Contains(f, "config.toml changed; Esc and open the form again") {
		t.Errorf("footer = %q, want it to say how to go on", f)
	}
	if got := fileText(t, config.File(root)); got != now {
		t.Errorf("config.toml =\n%s\nwant it untouched", got)
	}

	m, _ = press(m, "esc")
	m, _ = press(m, "enter")
	if !strings.Contains(screen(m), "zed {{.Path}}") {
		t.Fatalf("the form does not hold the new launch:\n%s", screen(m))
	}
	m = typeInto(clearField(downs(m, 1)), "ctrl-shift-e")
	m, _ = press(m, "enter")
	if got, want := fileText(t, config.File(root)), strings.Replace(now, "ctrl-shift-o", "ctrl-shift-e", 1); got != want {
		t.Errorf("config.toml =\n%s\nwant\n%s\nfooter: %s", got, want, footer(m))
	}
}

// A delete that finds config.toml changed since it asked deletes nothing, and
// the next one is asked over the files read again.
func TestADeleteOverAChangedConfigReadsItAgain(t *testing.T) {
	m, root := targetsSurface(t)
	m, _ = press(onTargetRow(m, 1), "alt+d")
	if err := os.WriteFile(config.File(root), []byte(notesTarget+sharedTargets), 0o644); err != nil {
		t.Fatal(err)
	}
	m, cmd := press(m, "y")
	m, _ = deliver(m, cmd)
	if f := footer(m); !strings.Contains(f, "config.toml changed; nothing is deleted") {
		t.Errorf("footer = %q, want it to say that nothing is deleted", f)
	}
	if row := selectedRow(t, m); !strings.Contains(row, "editor") {
		t.Errorf("cursor on %q, want it on editor still", row)
	}
	m, _ = press(m, "alt+d")
	press(m, "y")
	if got := fileText(t, config.File(root)); strings.Contains(got, "editor") || !strings.Contains(got, "notes") {
		t.Errorf("config.toml =\n%s\nwant editor gone and notes kept\nfooter: %s", got, footer(m))
	}
}

// A target typed while config.toml changed is kept: nothing of it is in the
// file, so the next Enter adds it over the files read again.
func TestANewTargetIsKeptOverAChangedConfig(t *testing.T) {
	m, root := targetsSurface(t)
	m, _ = press(onTargetRow(m, 3), "enter")
	m = downs(typeInto(m, "notes"), 13)
	m = downs(typeInto(m, "notes"), 2)
	m = typeInto(m, "^notes$") // the class it matches
	now := strings.Replace(sharedTargets, `"idea", `, `"zed", `, 1)
	if err := os.WriteFile(config.File(root), []byte(now), 0o644); err != nil {
		t.Fatal(err)
	}
	m, cmd := press(m, "enter")
	m, _ = deliver(m, cmd)
	if f := footer(resize(m, 60, 20)); !strings.Contains(f, "alt+s tries again") {
		t.Errorf("footer = %q, want it to say that alt+s tries again", f)
	}
	m, _ = press(m, "enter")
	if got := fileText(t, config.File(root)); !strings.HasPrefix(got, now) || !strings.Contains(got, `name = "notes"`) {
		t.Errorf("config.toml =\n%s\nwant notes added to what it holds now\nfooter: %s", got, footer(m))
	}
}

// An edit of a target that config.toml still holds as the form read it is kept
// too, when another target changed.
func TestAnEditIsKeptWhenAnotherTargetChanged(t *testing.T) {
	m, root := targetsSurface(t)
	m, _ = press(onTargetRow(m, 1), "enter")
	m = typeInto(clearField(downs(m, 1)), "ctrl-shift-e")
	if err := os.WriteFile(config.File(root), []byte(notesTarget+sharedTargets), 0o644); err != nil {
		t.Fatal(err)
	}
	m, cmd := press(m, "enter")
	m, _ = deliver(m, cmd)
	if f := footer(m); !strings.Contains(f, "alt+s tries again") {
		t.Errorf("footer = %q, want it to say that alt+s tries again", f)
	}
	m, _ = press(m, "enter")
	if got, want := fileText(t, config.File(root)), notesTarget+strings.Replace(sharedTargets, "ctrl-shift-o", "ctrl-shift-e", 1); got != want {
		t.Errorf("config.toml =\n%s\nwant\n%s\nfooter: %s", got, want, footer(m))
	}
}

// The cursor on the second of two targets with one name, which revier refuses,
// stays on the second when the file changes: alt+d there must not delete the
// good one.
func TestTheConfigCursorStaysOnADuplicateTarget(t *testing.T) {
	second := strings.Replace(editorTarget, `"idea"`, `"code"`, 1)
	m, root := targetsSurfaceOver(t, sharedTargets+"\n"+second)
	m = onTargetRow(m, 3)
	if row := selectedRow(t, m); !strings.Contains(row, "invalid") {
		t.Fatalf("row = %q, want the refused duplicate", row)
	}
	m = rewritten(t, m, root, notesTarget+sharedTargets+"\n"+strings.Replace(second, `"code"`, `"zed"`, 1))
	if row := selectedRow(t, m); !strings.Contains(row, "invalid") {
		t.Errorf("cursor on %q after a reload, want it on the duplicate:\n%s", row, screen(m))
	}
}

// Two targets of one name that change places in the file keep the cursor on the
// one it was on.
func TestTheConfigCursorFollowsADuplicateTargetThatMoves(t *testing.T) {
	second := strings.Replace(editorTarget, `"idea"`, `"code"`, 1)
	m, root := targetsSurfaceOver(t, editorTarget+second)
	m = onTargetRow(m, 0)
	m = rewritten(t, m, root, second+editorTarget)
	press(m, "alt+d")
	press(m, "y")
	if got := fileText(t, config.File(root)); !strings.Contains(got, `"code"`) || strings.Contains(got, `"idea"`) {
		t.Errorf("config.toml =\n%s\nwant the target the cursor was on gone\nfooter: %s", got, footer(m))
	}
}

// Of two targets that read the same, the cursor stays on the second when that
// one is changed: the first is the good one.
func TestTheConfigCursorStaysOnATwinThatChanges(t *testing.T) {
	m, root := targetsSurfaceOver(t, editorTarget+editorTarget)
	m = onTargetRow(m, 1)
	m = rewritten(t, m, root, editorTarget+strings.Replace(editorTarget, `"idea"`, `"code"`, 1))
	if row := selectedRow(t, m); !strings.Contains(row, "invalid") {
		t.Errorf("cursor on %q, want it on the second, refused target:\n%s", row, screen(m))
	}
}

// A file that lost every target leaves the cursor on a row the screen has.
func TestTheConfigCursorHasARowOnceTheTargetsAreGone(t *testing.T) {
	m, root := targetsSurface(t)
	m = rewritten(t, onTargetRow(m, 2), root, "")
	if row := selectedRow(t, m); !strings.Contains(row, "Filter") {
		t.Errorf("cursor on %q, want the last row left", row)
	}
}

// brokenTwins are two shared targets with one name and a key of the wrong
// type each, which leaves nothing to tell them apart by.
const brokenTwins = "[[target]]\nname = \"web\"\nkey = 3\n\n[[target]]\nname = \"web\"\nkey = 4\n"

// Of two targets that read the same, y deletes the one the question was asked
// on.
func TestTheDeleteQuestionDeletesTheTwinUnderTheCursor(t *testing.T) {
	for i, kept := range []string{"key = 4", "key = 3"} {
		m, root := targetsSurfaceOver(t, brokenTwins)
		m, _ = press(onTargetRow(m, i), "alt+d")
		m, _ = press(m, "y")
		if got := fileText(t, config.File(root)); strings.Count(got, "[[target]]") != 1 || !strings.Contains(got, kept) {
			t.Errorf("config.toml =\n%s\nafter a delete on target %d, want the one with %s left\nfooter: %s", got, i, kept, footer(m))
		}
	}
}

// Once one of two targets that read the same is gone, the question deletes
// neither: the one left is another, or nothing says which of them it is.
func TestTheDeleteQuestionRefusesATwinLeftAlone(t *testing.T) {
	const left = "[[target]]\nname = \"web\"\nkey = 3\n"
	for _, twins := range []string{brokenTwins, left + left} {
		m, root := targetsSurfaceOver(t, twins)
		m, _ = press(onTargetRow(m, 1), "alt+d")
		m = rewritten(t, m, root, left)
		m, _ = press(m, "y")
		if got := fileText(t, config.File(root)); got != left {
			t.Errorf("config.toml =\n%s\nwant it untouched", got)
		}
		if f := footer(m); !strings.Contains(f, `target "web" is no longer in config.toml`) {
			t.Errorf("footer = %q, want it to say that the target is not as it was", f)
		}
	}
}

// Two targets that read the same and change places while the question waits:
// the one asked about is deleted.
func TestTheDeleteQuestionFollowsATwinThatMoves(t *testing.T) {
	m, root := targetsSurfaceOver(t, brokenTwins)
	m, _ = press(onTargetRow(m, 1), "alt+d")
	m = rewritten(t, m, root, strings.NewReplacer("3", "4", "4", "3").Replace(brokenTwins))
	m, _ = press(m, "y")
	if got := fileText(t, config.File(root)); strings.Contains(got, "key = 4") || !strings.Contains(got, "key = 3") {
		t.Errorf("config.toml =\n%s\nwant the target with key = 4 gone\nfooter: %s", got, footer(m))
	}
}

// The form saves to the one of two targets that read the same it was opened on,
// and stands under it.
func TestTheTargetFormSavesToTheTwinItWasOpenedOn(t *testing.T) {
	keyless := strings.Replace(editorTarget, "key = \"ctrl-shift-o\"\n", "", 1)
	m, root := targetsSurfaceOver(t, keyless+keyless)
	m, _ = press(resize(onTargetRow(m, 1), 120, 60), "enter")
	if rows := targetSection(m); !strings.Contains(rows[1], "invalid") {
		t.Errorf("the form does not stand under the second target:\n%s", screen(m))
	}
	m, _ = press(typeInto(clearField(m), "code"), "enter")
	want := keyless + strings.Replace(keyless, `"editor"`, `"code"`, 1)
	if got := fileText(t, config.File(root)); got != want {
		t.Errorf("config.toml =\n%s\nwant\n%s\nfooter: %s", got, want, footer(m))
	}
}

// The notes of the Targets section start in one column, that of the add row
// too, on both screens; a long name leaves the notes of the short ones in view.
func TestTheNotesOfTheTargetsStandInOneColumn(t *testing.T) {
	const web = "\n[[target]]\nname = \"web\"\n  [target.command]\n  run = [\"true\"]\n"
	long := strings.Replace(web, "web", strings.Repeat("w", 50), 1)
	for _, tc := range []struct{ shared, web string }{{sharedTargets, web}, {sharedTargets, long}, {editorTarget, web}} {
		onConfig, _ := targetsSurfaceOver(t, tc.shared+tc.web)
		onConfig, _ = press(onConfig, "alt+c")
		onProject, _, _ := projectSurfaceOver(t, tc.shared, "path = \"/tmp/demo\"\n"+tc.web, hosttest.NewRuntime("rt"))
		onProject, _ = press(onProject, "alt+e")
		for _, screenOf := range []struct {
			m           tui.Model
			target, add string
		}{{onConfig, "window: ", "every project has it"}, {onProject, "config.toml · window: ", "this project only"}} {
			for _, width := range []int{60, 80, 140} {
				m := resize(screenOf.m, width, 60)
				target, add := -1, -1
				for _, line := range targetSection(m) {
					target, add = max(target, column(line, screenOf.target)), max(add, column(line, screenOf.add))
				}
				if target < 0 || target != add {
					t.Errorf("at %d the note of editor starts at %d and that of the add row at %d:\n%s", width, target, add, screen(m))
				}
			}
		}
	}
}

// targetScreens opens each of the two screens with a target form, over the same
// shared targets, with the cursor on the first one.
func targetScreens(t *testing.T) map[string]func() tui.Model {
	t.Helper()
	return map[string]func() tui.Model{
		"config": func() tui.Model {
			m, _ := targetsSurface(t)
			return onTargetRow(m, 0)
		},
		"project": func() tui.Model {
			m, _, _ := projectSurface(t, demoProject, hosttest.NewRuntime("rt"))
			m, _ = press(m, "alt+e")
			return downs(m, 3)
		},
	}
}

// The names of a form's sections stand out from the labels of its fields, in
// the colour of the screen's headings.
func TestTheSectionsOfATargetFormAreHeadings(t *testing.T) {
	inColour(t)
	th := theme.Default()
	for name, open := range targetScreens(t) {
		m, _ := press(open(), "enter")
		if !strings.Contains(drawn(m), th.Heading.Render("Targets")) {
			t.Fatalf("%s screen: the Targets heading is not in the heading's style", name)
		}
		for _, section := range []string{"runtime", "window", "command"} {
			if !strings.Contains(drawn(m), th.Heading.Render(section)) {
				t.Errorf("%s screen: the section %s is not in the style of the headings:\n%s", name, section, drawn(m))
			}
		}
	}
}

// One blank line stands between a form and the row after it. A form that ends the
// section has the blank line of the next heading.
func TestABlankLineEndsATargetForm(t *testing.T) {
	for name, open := range targetScreens(t) {
		for row, next := range []string{"editor", "agent in home", "add a target", "Tags"} {
			m, _ := press(downs(open(), row), "enter")
			all := lines(m)
			last := slices.IndexFunc(all, func(l string) bool { return strings.Contains(l, "timeout") })
			if last < 0 || len(all) < last+3 || all[last+1] != "" || !strings.Contains(all[last+2], next) {
				t.Errorf("%s screen, form of row %d: want one blank line, then %q:\n%s", name, row, next, screen(m))
			}
		}
	}
}

// A click on a field of the target form or of the panel form puts the cursor and
// the typing there, wherever the wheel left the body, and keeps what is typed.
// The body stays, so the field is still under the pointer.
func TestAClickOnAFieldOfAFormGoesThere(t *testing.T) {
	for name, open := range targetScreens(t) {
		for _, notches := range []int{0, 5} {
			m, _ := press(downs(resize(open(), 80, 16), 3), "enter")
			m = typeInto(m, "notes")
			for range notches {
				m = wheel(m, 5, tea.MouseWheelDown)
			}
			x, y := cellOf(t, m, "match title")
			m = clickAt(clickAt(m, x, y), x, y)
			m = typeInto(m, "^n$")
			if row := lines(m)[y]; !strings.Contains(row, "▌ match title   ^n$") {
				t.Errorf("%s screen, %d notches: the clicked line = %q, want the cursor and what was typed:\n%s", name, notches, row, screen(m))
			}
			m = resize(m, 80, 60)
			if s := screen(m); !strings.Contains(s, "name          notes") {
				t.Errorf("%s screen: the name typed before the click is gone:\n%s", name, s)
			}

			x, y = cellOf(t, m, "add a panel")
			m, _ = press(clickAt(m, x, y), "enter")
			x, y = cellOf(t, m, "empty for your shell")
			m = typeInto(clickAt(m, x, y), "tt")
			if row := cursorOn(m); !strings.Contains(row, "command       tt") {
				t.Errorf("%s screen: the panel form's cursor is on %q, want its command:\n%s", name, row, screen(m))
			}
		}
	}
}

// A panel's command and a note of config.toml's value can hold a newline. Each row
// of the form is one line still, so a click goes to the row under it.
func TestARowWithANewlineTakesOneLineOfTheForm(t *testing.T) {
	const script = `["sh", "-c", "echo a\necho b"]`
	shared := strings.Replace(strings.Replace(sharedTargets, `command = ["claude"]`, "command = "+script, 1), `launch = ["idea", "{{.Path}}"]`, "launch = "+script, 1)
	for row, target := range map[string]string{"match class": "editor", "timeout": "agent in home"} {
		m, _, _ := projectSurfaceOver(t, shared, "path = \"/tmp/demo\"\n[[target]]\nname = \"editor\"\n  [target.window]\n  launch = [\"code\"]\n", hosttest.NewRuntime("rt"))
		m, _ = press(m, "alt+e")
		m, _ = press(configOn(t, m, target), "enter")
		y := 0
		for i, l := range lines(m) {
			if strings.Contains(l, row) {
				y = i // the last one: the window's, under the row with a newline
			}
		}
		top, _ := margins(m)
		if m = clickAt(m, 10, top+y); !strings.Contains(cursorOn(m), row) {
			t.Errorf("a click on %q of %s puts the cursor on %q:\n%s", row, target, cursorOn(m), screen(m))
		}
	}
}

// While a form is open its own rows alone take the pointer: a row of the screen,
// a section's name and the blank line after the form take none, nor does a row of
// the target form while a panel is open in it.
func TestTheRestOfTheScreenTakesNoClickUnderAForm(t *testing.T) {
	inColour(t)
	for name, open := range targetScreens(t) {
		m, _ := press(open(), "enter")
		still := func(m tui.Model, text string, below int) {
			t.Helper()
			x, y := cellOf(t, m, text)
			if got := clickAt(motion(m, x, y+below), x, y+below); drawn(got) != drawn(m) {
				t.Errorf("%s screen: a click %d lines below %q changes the screen:\n%s", name, below, text, drawn(got))
			}
		}
		still(m, "editor", 0)
		still(m, "timeout", 1)
		still(m, "add a panel", 1)

		x, y := cellOf(t, m, "match title")
		if lit := theme.Default().OnHover(theme.Default().Label).Render("match title   "); !strings.Contains(drawn(motion(m, x, y)), lit) {
			t.Errorf("%s screen: the field under the pointer is not lit", name)
		}
		x, y = cellOf(t, m, "add a panel")
		m, _ = press(clickAt(m, x, y), "enter")
		still(m, "match title", 0)
	}
}

// alt+s saves the target from every row of its form, those where Enter opens a
// panel among them, and the footer of these rows says so. One that is refused
// stays open.
func TestAltSSavesTheTargetFromAnyRowOfItsForm(t *testing.T) {
	for name, open := range targetScreens(t) {
		for row, does := range map[string]string{"panel         shell": "enter edit", "add a panel": "enter add"} {
			m := downs(open(), 2)
			m, _ = press(m, "enter")
			m = typeInto(downs(m, 1), "ctrl-shift-y") // its key
			m = configOn(t, m, row)
			if f := footer(resize(m, 80, 24)); !strings.Contains(f, does) || !strings.Contains(f, "alt+s save") || !strings.Contains(f, "esc cancel") || strings.Contains(f, "…") {
				t.Errorf("%s screen: footer on %q at 80 columns = %q, want every key", name, row, f)
			}
			if f := footer(resize(m, 60, 20)); !strings.Contains(f, "alt+s save") || !strings.Contains(f, "esc cancel") {
				t.Errorf("%s screen: footer on %q at 60 columns = %q, want the save and esc", name, row, f)
			}
			m, _ = press(m, "alt+s")
			if s := screen(m); strings.Contains(s, "match title") || !strings.Contains(cursorOn(m), "ctrl+shift+y") {
				t.Errorf("%s screen: alt+s on %q did not save the target:\n%s", name, row, s)
			}
		}

		m := open()
		m = downs(m, 3)
		m, _ = press(m, "enter") // a new target, with no name
		m = configOn(t, m, "add a panel")
		m, _ = press(m, "alt+s")
		if f := footer(m); !strings.HasPrefix(strings.TrimSpace(f), "a target needs a name") || !strings.Contains(screen(m), "match title") {
			t.Errorf("%s screen: footer = %q, want the refusal and the form still open", name, f)
		}
		m, _ = press(m, "enter")
		m, _ = press(m, "alt+s")
		if !strings.Contains(footer(m), "enter keep") {
			t.Errorf("%s screen: alt+s in the panel form = %q, want it still open", name, footer(m))
		}
		if f := footer(resize(m, 60, 20)); !strings.Contains(f, "enter keep") || !strings.Contains(f, "esc cancel") {
			t.Errorf("%s screen: footer of the panel form at 60 columns = %q, want what keeps the panel and what drops it", name, f)
		}
	}
}

// A target's key is held to the trigger key's rule where it is changed. A file
// that holds such a key already still saves with another field changed.
func TestATargetsNewKeyIsNoPlainKey(t *testing.T) {
	for name, open := range targetScreens(t) {
		m, _ := press(downs(open(), 1), "enter")
		m = typeInto(clearField(downs(m, 1)), "x")
		m, _ = press(resize(m, 60, 20), "enter")
		if f := footer(m); !strings.Contains(f, "x needs ctrl, alt or super, else every program loses it") || !strings.Contains(cursorOn(m), "key           x") {
			t.Errorf("%s screen: footer = %q, want x refused and the form open:\n%s", name, f, screen(m))
		}
	}

	plain := strings.Replace(sharedTargets, "ctrl-shift-o", "x", 1)
	own, file, _ := projectSurfaceOver(t, plain, demoProject, hosttest.NewRuntime("rt"))
	own, _ = press(own, "alt+e")
	own, _ = press(configOn(t, own, "editor"), "enter")
	own, _ = press(typeInto(clearField(downs(own, 1)), "x"), "enter")
	if got := fileText(t, file); strings.Contains(got, "ctrl-o") {
		t.Errorf("the project file =\n%s\nwant config.toml's key back; footer: %s", got, footer(own))
	}

	m, root := targetsSurfaceOver(t, strings.Replace(plain, `"x"`, `" x "`, 1))
	m, _ = press(onTargetRow(m, 1), "enter")
	m = typeInto(clearField(downs(m, 13)), "code") // the window's command
	m, _ = press(m, "enter")
	if got := fileText(t, config.File(root)); !strings.Contains(got, `launch = ["code"]`) || !strings.Contains(got, `key = "x"`) {
		t.Errorf("config.toml =\n%s\nwant the new command beside the old key; footer: %s", got, footer(m))
	}
}

// A target saved with another key than its form opened with leaves the old one on
// the desktop, so the footer names the install on both screens, for a key that is
// new, changed, cleared or goes to another name, and for a target that is
// deleted. A save that leaves the key says nothing.
func TestATargetsChangedKeyNamesTheInstall(t *testing.T) {
	retyped := func(m tui.Model, row int, text string) tui.Model {
		m, _ = press(m, "enter")
		m, _ = press(typeInto(clearField(downs(m, row)), text), "enter")
		return m
	}
	for name, open := range targetScreens(t) {
		check := func(m tui.Model, what, note string) {
			t.Helper()
			f := strings.TrimSpace(footer(m))
			if (f == setupNote) != (note != "") || strings.Contains(f, "revier setup") && f != note || strings.Contains(screen(m), "match title") {
				t.Errorf("%s screen, %s: footer = %q, want the target saved and the note %q", name, what, f, note)
			}
		}
		m := retyped(downs(open(), 1), 13, "code") // the window's command
		check(m, "another field", "")
		check(retyped(m, 1, "ctrl-shift-y"), "changed", setupNote)

		for key, note := range map[string]string{"": "", "f9": setupNote} {
			m, _ := press(downs(open(), 3), "enter") // a new target
			m = typeInto(downs(typeInto(m, "notes"), 1), key)
			m = typeInto(downs(m, 12), "notes")  // the window's command
			m = typeInto(downs(m, 2), "^notes$") // its match class
			m, _ = press(m, "enter")
			check(m, "new with the key "+key, note)
			if key == "" {
				continue
			}
			m = retyped(m, 0, "memo")
			check(m, "renamed", setupNote)
			deleted, _ := press(m, "alt+d")
			deleted, _ = press(deleted, "y")
			check(deleted, "deleted", setupNote)
		}

		m, _ = press(downs(open(), 3), "enter")
		m = typeInto(downs(typeInto(m, "notes"), 1), "f9")
		m = typeInto(downs(typeInto(downs(m, 12), "notes"), 2), "^notes$")
		m, _ = press(m, "enter")
		check(retyped(m, 1, ""), "cleared", setupNote)
	}
}

// A target of the project's own that is reset has config.toml's key again: the
// desktop hears of it only where that is another one.
func TestAResetTargetNamesTheInstallWhereItsKeyChanges(t *testing.T) {
	for own, note := range map[string]string{`key = "ctrl-o"`: setupNote, `prefer = "window"`: "↑↓ move · enter edit · esc back · ctrl+c quit"} {
		m, _, _ := projectSurface(t, strings.Replace(demoProject, `key = "ctrl-o"`, own, 1), hosttest.NewRuntime("rt"))
		m, _ = press(m, "alt+e")
		m, _ = press(configOn(t, m, "editor"), "alt+d")
		m, _ = press(m, "y")
		if f := strings.TrimSpace(footer(m)); f != note {
			t.Errorf("footer after the reset of %s = %q, want %q", own, f, note)
		}
	}
}

// The desktop gives the trigger key to the popup alone: a target takes it on
// neither screen, however it is spelled, and the form stays open. A file that
// holds the two on one key already still saves with another field changed.
func TestATargetsNewKeyIsNotTheTriggerKey(t *testing.T) {
	for name, open := range targetScreens(t) {
		m, _ := press(downs(open(), 1), "enter")
		m = typeInto(clearField(downs(m, 1)), "Alt+Space")
		m, _ = press(m, "enter")
		if f := footer(m); !strings.Contains(f, `target "editor" and ui.trigger_key share key "alt+space": "Alt+Space" and "alt-space"`) || !strings.Contains(cursorOn(m), "key           Alt+Space") {
			t.Errorf("%s screen: footer = %q, want the key refused and the form open:\n%s", name, f, screen(m))
		}
		m, _ = press(typeInto(clearField(m), "alt-j"), "enter")
		if f := strings.TrimSpace(footer(m)); f != setupNote {
			t.Errorf("%s screen: footer after a free key = %q, want the target saved", name, f)
		}
	}

	m, root := targetsSurfaceOver(t, sharedTargets+"\n[ui]\ntrigger_key = \"ctrl+shift+o\"\n")
	m, _ = press(onTargetRow(m, 1), "enter")
	m = typeInto(clearField(downs(m, 13)), "code") // the window's command
	m, _ = press(m, "enter")
	if got := fileText(t, config.File(root)); !strings.Contains(got, `launch = ["code"]`) {
		t.Errorf("config.toml =\n%s\nwant the new command; footer: %s", got, footer(m))
	}
}

// The trigger key is no key of a target, of config.toml or of a project, and an
// empty one is the default: the field stays open and nothing is written.
func TestTheTriggerKeyIsNoTargetsKey(t *testing.T) {
	own := demoProject + "  [target.window]\n  launch = [\"code\"]\n\n[[target]]\nname = \"docs\"\nkey = \"alt-space\"\n  [target.command]\n  run = [\"true\"]\n"
	for typed, want := range map[string]string{
		"Ctrl+Shift+O": `target "editor" and ui.trigger_key share key "ctrl+shift+o": "ctrl-shift-o" and "Ctrl+Shift+O"`,
		"ctrl+o":       `demo: target "editor" and ui.trigger_key share key "ctrl+o": "ctrl-o" and "ctrl+o"`,
		"":             `demo: target "docs" and ui.trigger_key share key "alt+space": "alt-space" and "alt-space"`,
	} {
		shared := "[ui]\ntrigger_key = \"alt-j\"\n\n" + sharedTargets
		m, file, _ := projectSurfaceOver(t, shared, own, hosttest.NewRuntime("rt"))
		m, _ = press(m, "alt+c")
		m = configOn(t, m, "Trigger key")
		m, _ = press(m, "enter")
		m, _ = press(typeInto(clearField(m), typed), "enter")
		if f := footer(m); !strings.Contains(f, want) {
			t.Errorf("footer after %q = %q, want %q", typed, f, want)
		}
		if got := fileText(t, config.File(filepath.Dir(filepath.Dir(file)))); got != shared {
			t.Errorf("config.toml after %q =\n%s\nwant it untouched", typed, got)
		}
		m, _ = press(typeInto(clearField(m), "f9"), "enter")
		if f := strings.TrimSpace(footer(m)); f != setupNote {
			t.Errorf("footer after a free key = %q, want it written and the field closed", f)
		}
	}
}

// A shared target that the configuration refuses is in no project, and its key can
// be on the desktop from an install before it broke: its delete names the install.
func TestADeletedRefusedSharedTargetNamesTheInstall(t *testing.T) {
	m, _ := targetsSurfaceOver(t, sharedTargets+"\n[[target]]\nname = \"editor\"\nkey = \"f9\"\n  [target.command]\n  run = [\"true\"]\n")
	m, _ = press(onTargetRow(m, 3), "alt+d")
	if m, _ = press(m, "y"); strings.TrimSpace(footer(m)) != setupNote {
		t.Errorf("footer = %q, want %q", footer(m), setupNote)
	}
}
