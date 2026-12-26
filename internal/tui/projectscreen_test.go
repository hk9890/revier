package tui_test

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/state"
	"github.com/hk9890/revier/internal/theme"
	"github.com/hk9890/revier/internal/tui"
	"github.com/hk9890/revier/pkg/revier"
)

// A rename onto the built-in's name takes its place: one row of that name,
// the file's. A rename away from it, or a delete of the file, gives the
// place back to the built-in.
func TestAFileTakesTheBuiltinsPlaceAndGivesItBack(t *testing.T) {
	m, file, _ := projectSurface(t, demoProject, hosttest.NewRuntime("rt"))
	m = resize(m.WithAssistant(config.Builtin(t.TempDir(), []string{"/bin/revier", "assist", "--exec"}, "")), 140, 60)
	cog := theme.Default().Glyphs.Builtin
	// The list's rows: the footer names a file deleted.
	named := func(m tui.Model) (n int, builtin bool) {
		list := rows(m)
		for _, row := range list[:len(list)-1] {
			if strings.Contains(row, string(config.Assistant)) {
				n++
				builtin = builtin || strings.Contains(row, cog)
			}
		}
		return n, builtin
	}
	if n, builtin := named(m); n != 1 || !builtin {
		t.Fatalf("%d rows of the name, built-in %v; want the built-in's alone:\n%s", n, builtin, strings.Join(rows(m), "\n"))
	}
	rename := func(m tui.Model, to string) tui.Model {
		m, _ = press(m, "alt+e")
		m, _ = press(m, "enter")
		m = typeInto(clearField(m), to)
		m, _ = press(m, "enter")
		m, _ = press(m, "esc")
		return m
	}

	m = rename(m, string(config.Assistant))
	if n, builtin := named(m); n != 1 || builtin {
		t.Fatalf("after the rename onto the name: %d rows of it, built-in %v; want the file's alone:\n%s", n, builtin, strings.Join(rows(m), "\n"))
	}
	m = rename(m, "demo")
	if n, builtin := named(m); n != 1 || !builtin {
		t.Fatalf("after the rename away: %d rows of the name, built-in %v; want the built-in back", n, builtin)
	}

	m = rename(m, string(config.Assistant))
	m, _ = press(m, "alt+d")
	m, _ = press(m, "y")
	if _, err := os.Stat(filepath.Join(filepath.Dir(file), string(config.Assistant)+".toml")); !os.IsNotExist(err) {
		t.Fatalf("the file of the name: %v, want it deleted", err)
	}
	if n, builtin := named(m); n != 1 || !builtin {
		t.Errorf("after the delete: %d rows of the name, built-in %v; want the built-in back", n, builtin)
	}
	// The built-in itself is in no file to delete.
	m, _ = press(m, "alt+d")
	if f := footer(m); !strings.Contains(f, "built in and in no file") {
		t.Errorf("footer = %q, want the delete of the built-in refused", f)
	}
}

// alt+e opens the screen on the highlighted project: its values, and every
// target it has with where each comes from. alt+e and Esc both leave it.
func TestAltEOpensTheProjectScreen(t *testing.T) {
	m, _, _ := projectSurface(t, demoProject, hosttest.NewRuntime("rt"))
	for _, leave := range []string{"esc", "alt+e"} {
		m, _ = press(m, "alt+e")
		s := screen(m)
		for _, want := range []string{"Project demo", "demo.toml as it changes", "/tmp/demo", "config.toml · runtime, tabs: agent · home", "config.toml · tab of home, 2 panels", "config.toml, changed here", "add a target"} {
			if !strings.Contains(s, want) {
				t.Errorf("project screen does not say %q:\n%s", want, s)
			}
		}
		m, _ = press(m, leave)
		if strings.Contains(screen(m), "Project demo") {
			t.Errorf("%s did not leave the screen:\n%s", leave, screen(m))
		}
	}
}

// A shared target config.toml refuses reaches no project, and costs the
// screen nothing: the project opens with the targets it has.
func TestTheProjectScreenOpensBesideARefusedSharedTarget(t *testing.T) {
	refused := sharedTargets + "\n[[target]]\nname = \"web\"\nhome = \"yes\"\n  [target.window]\n  launch = [\"firefox\"]\n  match = { class = \"^firefox$\" }\n"
	m, _, _ := projectSurfaceOver(t, refused, demoProject, hosttest.NewRuntime("rt"))
	m, _ = press(m, "alt+e")
	if s := screen(m); !strings.Contains(s, "Project demo") || strings.Contains(s, "incompatible types") {
		t.Errorf("project screen = %q, want demo open without the refused web", s)
	}
}

// A click on a row of the project screen puts the cursor on it, and a second
// click on the same row acts as Enter: on add a tag, the field to type it in.
func TestAClickSelectsAProjectRowAndASecondActsAsEnter(t *testing.T) {
	m, _, _ := projectSurface(t, demoProject, hosttest.NewRuntime("rt"))
	m, _ = clocked(m)
	m, _ = press(m, "alt+e")

	x, y := cellOf(t, m, "add a tag")
	m = clickAt(m, x, y)
	if line := cursorOn(m); !strings.Contains(line, "add a tag") {
		t.Fatalf("cursor on %q after a click on add a tag, want that row", line)
	}
	m = clickAt(m, x, y)
	m = typeInto(m, "lang=go")
	if !strings.Contains(screen(m), "lang=go") {
		t.Errorf("a double click on add a tag did not open its field:\n%s", screen(m))
	}
}

// The name over the pane is a button: it carries its key, and a click opens
// the screen.
func TestTheNameInThePaneOpensTheProjectScreen(t *testing.T) {
	m, _, _ := projectSurface(t, demoProject, hosttest.NewRuntime("rt"))
	x, y := paneCell(t, m, "demo edit alt+e")
	m = clickAt(m, x, y)
	if !strings.Contains(screen(m), "Project demo") {
		t.Errorf("the click did not open the screen:\n%s", screen(m))
	}
}

// The name button starts after the label, with a space around its
// text: the cell before that space opens nothing, and the space after the
// text opens the screen.
func TestTheNameButtonIsWhereItIsDrawn(t *testing.T) {
	m, _, _ := projectSurface(t, demoProject, hosttest.NewRuntime("rt"))
	const button = "demo edit alt+e"
	x, y := paneCell(t, m, button)
	if before := clickAt(m, x-2, y); strings.Contains(screen(before), "Project demo") {
		t.Errorf("a click left of the name opened the project screen:\n%s", screen(before))
	}
	if last := clickAt(m, x+len(button), y); !strings.Contains(screen(last), "Project demo") {
		t.Errorf("a click on the name's last cell did not open the screen:\n%s", screen(last))
	}
}

// A name too long for the facts beside the mirror's column is cut where the
// facts end: the pointer right of them lights nothing, and on the name lights
// it.
func TestThePointerRightOfACutNameLightsNothing(t *testing.T) {
	name := strings.Repeat("n", 90)
	projects := hosttest.Prepare([]revier.Project{{Name: revier.ProjectName(name), Path: t.TempDir()}})
	m := resize(refreshed(t, &core.Core{Runtime: hosttest.NewRuntime("rt")}, projects, emptyState(t)), 300, 40)
	x, y := paneCell(t, m, "Project  n")
	inColour(t)
	before := drawn(m)
	if drawn(motion(m, x+85, y)) != before {
		t.Errorf("the pointer right of the facts lit the name")
	}
	if drawn(motion(m, x+9, y)) == before {
		t.Errorf("the pointer on the name did not light it")
	}
}

func TestTheProjectScreenWritesAValue(t *testing.T) {
	m, file, _ := projectSurface(t, demoProject, hosttest.NewRuntime("rt"))
	m, _ = press(m, "alt+e")
	m = downs(m, 2) // git url
	m, _ = press(m, "enter")
	m = typeInto(m, "git@github.com:me/demo.git")
	m, _ = press(m, "enter")

	want := strings.Replace(demoProject, "path = \"/tmp/demo\"\n", "path = \"/tmp/demo\"\ngit_url = \"git@github.com:me/demo.git\"\n", 1)
	if got := fileText(t, file); got != want {
		t.Errorf("file =\n%s\nwant\n%s", got, want)
	}
	if !strings.Contains(screen(m), "git@github.com:me/demo.git") {
		t.Errorf("screen does not show the new value:\n%s", screen(m))
	}
}

// A new name moves the file, and what state holds under the old name, and the
// surface lists the project under the new one.
func TestTheProjectScreenRenamesTheProject(t *testing.T) {
	m, file, stateRoot := projectSurface(t, demoProject, hosttest.NewRuntime("rt"))
	if _, err := state.Update(stateRoot, func(s *state.State) bool {
		s.Current = "demo"
		return true
	}); err != nil {
		t.Fatal(err)
	}
	m, _ = press(m, "alt+e")
	m, _ = press(m, "enter")
	m = typeInto(clearField(m), "trial")
	m, _ = press(m, "enter")

	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Errorf("old file: %v, want it moved", err)
	}
	if got := fileText(t, filepath.Join(filepath.Dir(file), "trial.toml")); got != demoProject {
		t.Errorf("new file =\n%s\nwant the old text", got)
	}
	if st, _ := state.Load(stateRoot); st.Current != "trial" {
		t.Errorf("state current = %q, want trial", st.Current)
	}
	m, _ = press(m, "esc")
	if row := selectedRow(t, m); !strings.Contains(row, "trial") {
		t.Errorf("selected row = %q, want the renamed project", row)
	}
}

// namedSurface is the surface over a configuration root with a project file for
// each of names, wide enough for the pane.
func namedSurface(t *testing.T, names ...string) tui.Model {
	t.Helper()
	root := configRoot(t, "")
	dir := config.ProjectsDir(root)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		if err := os.WriteFile(filepath.Join(dir, name+".toml"), []byte(demoProject), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	_, projects, err := config.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	c := &core.Core{Runtime: hosttest.NewRuntime("rt")}
	return resize(refreshed(t, c, projects, emptyState(t)), 140, 40)
}

// A project found by a query stays under the cursor through its rename. A
// query the new name matches stays; one it does not match goes, as it would
// hide the project.
func TestARenameUnderAQueryKeepsTheCursorOnTheProject(t *testing.T) {
	for name, line := range map[string]string{"ledger": "filter projects", "svc-07x": "svc-07"} {
		t.Run(name, func(t *testing.T) {
			m := namedSurface(t, "alpha", "svc-06", "svc-07", "svc-08")
			m = typeInto(m, "svc-07")
			m, _ = press(m, "alt+e")
			m, _ = press(m, "enter")
			m = typeInto(clearField(m), name)
			m, _ = press(m, "enter")
			m, _ = press(m, "esc")
			if row := selectedRow(t, m); !strings.Contains(row, name) {
				t.Errorf("selected row = %q, want %s", row, name)
			}
			if p := pane(m); !strings.Contains(p, name) {
				t.Errorf("pane = %q, want %s", p, name)
			}
			if q := query(m); !strings.Contains(q, line) {
				t.Errorf("query line = %q, want %q on it", q, line)
			}
		})
	}
}

// Esc clears a query by going back to the project it began on, under the name
// that project has now.
func TestEscAfterARenameGoesBackToTheProjectTheQueryBeganOn(t *testing.T) {
	m := namedSurface(t, "alpha", "svc-07")
	m, _ = press(m, "down")
	m = typeInto(m, "svc-07")
	m, _ = press(m, "alt+e")
	m, _ = press(m, "enter")
	m = typeInto(m, "x")
	m, _ = press(m, "enter")
	m, _ = press(m, "esc")
	m, _ = press(m, "esc")
	wantSelected(t, m, "svc-07x", "the query began on it")
}

// A running project keeps its name: its session is found by a title the name
// is part of.
func TestTheProjectScreenRefusesToRenameARunningProject(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	rt.Add("session:demo", "sh")
	m, file, _ := projectSurface(t, demoProject, rt)
	m, _ = press(m, "alt+e")
	m, _ = press(m, "enter")
	m = typeInto(clearField(m), "trial")
	m, _ = press(m, "enter")

	if f := footer(m); !strings.Contains(f, "running") {
		t.Errorf("footer = %q, want the refusal", f)
	}
	if _, err := os.Stat(file); err != nil {
		t.Errorf("file: %v, want it where it was", err)
	}
}

// A shared target changed here is written to the project file as what
// differs, and config.toml stays as it was.
func TestTheProjectScreenOverridesASharedTarget(t *testing.T) {
	m, file, _ := projectSurface(t, demoProject, hosttest.NewRuntime("rt"))
	root := filepath.Dir(filepath.Dir(file))
	m, _ = press(m, "alt+e")
	m = downs(m, 3) // home
	m, _ = press(m, "enter")
	if !strings.Contains(screen(m), "from config.toml") {
		t.Errorf("form does not say where its values come from:\n%s", screen(m))
	}
	m = downs(m, 1) // key
	m = typeInto(clearField(m), "ctrl-h")
	m, _ = press(m, "enter")

	want := demoProject + "\n[[target]]\nname = \"home\"\nkey = \"ctrl-h\"\n"
	if got := fileText(t, file); got != want {
		t.Errorf("file =\n%s\nwant\n%s", got, want)
	}
	if got := fileText(t, config.File(root)); got != sharedTargets {
		t.Errorf("config.toml changed:\n%s", got)
	}
	if !strings.Contains(screen(m), "ctrl+h") {
		t.Errorf("screen does not show the new key:\n%s", screen(m))
	}
}

// Deleting an override gives the project config.toml's target back; a
// target the file does not declare has nothing to delete.
func TestTheProjectScreenDropsAnOverride(t *testing.T) {
	m, file, _ := projectSurface(t, demoProject, hosttest.NewRuntime("rt"))
	m, _ = press(m, "alt+e")
	m = downs(m, 3) // home, config.toml's
	m, _ = press(m, "alt+d")
	if f := footer(m); !strings.Contains(f, "nothing to delete") {
		t.Errorf("footer = %q, want the refusal", f)
	}
	m = downs(m, 1) // editor, overridden
	m, _ = press(m, "alt+d")
	if f := footer(m); !strings.Contains(f, `drop this project's changes to target "editor"`) {
		t.Fatalf("footer = %q, want the question", f)
	}
	m, _ = press(m, "y")
	if got := fileText(t, file); strings.Contains(got, "editor") {
		t.Errorf("file =\n%s\nwant the editor entry gone", got)
	}
	if !strings.Contains(screen(m), "ctrl+shift+o") {
		t.Errorf("screen does not show the shared key back:\n%s", screen(m))
	}
}

// A write the file system refuses is named in the footer, and the field
// stays open with what was typed: Enter again, once the file can be written,
// writes it.
func TestTheProjectScreenKeepsTheTypedValueWhenTheWriteFails(t *testing.T) {
	m, file, _ := projectSurface(t, demoProject, hosttest.NewRuntime("rt"))
	m = resize(m, 300, 60)
	m, _ = press(m, "alt+e")
	m = downs(m, 2) // git url
	m, _ = press(m, "enter")
	const typed = "git@github.com:me/demo.git"
	m = typeInto(m, typed)

	// The projects directory is a regular file, so the project file under it
	// can be neither read nor written.
	dir := filepath.Dir(file)
	away := dir + ".away"
	if err := os.Rename(dir, away); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	m, _ = press(m, "enter")
	if f := footer(m); !strings.Contains(f, "not a directory") {
		t.Errorf("footer = %q, want the failed write named", f)
	}
	if !strings.Contains(screen(m), typed) {
		t.Errorf("screen lost the typed value:\n%s", screen(m))
	}

	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(away, dir); err != nil {
		t.Fatal(err)
	}
	press(m, "enter")
	if got := fileText(t, file); !strings.Contains(got, "git_url = \""+typed+"\"") {
		t.Errorf("file =\n%s\nwant the kept value written on the next Enter", got)
	}
}

// An error ends at the next key: the value typed after a refusal is not
// refused yet, and the footer says again what Enter and Esc do.
func TestTheNextKeyEndsARefusalOnTheProjectScreen(t *testing.T) {
	const hints = "enter save"
	m, _, _ := projectSurface(t, demoProject, hosttest.NewRuntime("rt"))
	m, _ = press(m, "alt+e")
	m = downs(m, 1) // path
	m, _ = press(m, "enter")
	m = typeInto(clearField(m), "rel")
	m, _ = press(m, "enter")
	if f := footer(m); !strings.Contains(f, "is not absolute") {
		t.Fatalf("footer = %q, want the relative path refused", f)
	}
	if f := footer(typeInto(m, "x")); !strings.Contains(f, hints) {
		t.Errorf("footer = %q after one more character, want the refusal gone", f)
	}
	m, _ = press(m, "esc")

	m = configOn(t, m, "add a target")
	m, _ = press(m, "enter")
	m, _ = press(m, "enter")
	if f := footer(m); !strings.Contains(f, "needs a name") {
		t.Fatalf("footer = %q, want the target with no name refused", f)
	}
	for _, key := range []string{"down", "up", "x"} {
		if next, _ := press(m, key); !strings.Contains(footer(next), hints) {
			t.Errorf("footer = %q after %s in the form, want the refusal gone", footer(next), key)
		}
	}
}

// A refusal of a write starts with its reason: the subtitle names the file, and
// the footer is too short for the path and the reason.
func TestARefusalOnTheProjectScreenStartsWithItsReason(t *testing.T) {
	m, _, _ := projectSurface(t, demoProject, hosttest.NewRuntime("rt"))
	m, _ = press(m, "alt+e")
	path := configOn(t, m, "Path")
	path, _ = press(path, "enter")
	path, _ = press(typeInto(clearField(path), "rel"), "enter")

	// The screen is one value the models share, so its field closes first.
	form, _ := press(path, "esc")
	form = configOn(t, form, "add a target")
	form, _ = press(form, "enter")
	form = typeInto(form, "home")
	form = configOn(t, form, "run in the project's directory")
	form, _ = press(typeInto(form, "true"), "enter")

	for want, m := range map[string]tui.Model{
		` not written: path "rel" is not absolute; write it in full or from ~`: path,
		` config.toml declares a target named "home"`:                          form,
	} {
		if f := footer(resize(m, 100, 30)); !strings.Contains(f, want) || strings.Contains(f, "demo.toml") {
			t.Errorf("footer = %q, want %q and no file", f, want)
		}
	}
}

// End goes to the last row, home to the first, and a page is the rows the
// body shows.
func TestThePageKeysMoveTheProjectScreensCursor(t *testing.T) {
	m, _, _ := projectSurface(t, manyTagsProject, hosttest.NewRuntime("rt"))
	m = resize(m, 80, 14)
	m, _ = press(m, "alt+e")
	for _, tc := range []struct{ key, row string }{
		{"end", "add a tag"}, {"home", "Name"}, {"pgdown", "add a target"}, {"pgup", "Name"},
	} {
		m, _ = press(m, tc.key)
		if row := cursorOn(m); !strings.Contains(row, tc.row) {
			t.Errorf("cursor on %q after %s, want the row %s:\n%s", row, tc.key, tc.row, screen(m))
		}
	}
}

// A target its file refuses says so on its row, with the reason in the place of
// where it comes from: the screen is where it is mended.
func TestTheProjectScreenMarksARefusedTarget(t *testing.T) {
	inColour(t)
	m, _, _ := projectSurface(t, demoProject+"\n[[target]]\nname = \"diff\"\n  [target.runtime]\n  launch = []\n", hosttest.NewRuntime("rt"))
	m, _ = press(m, "alt+e")
	want := theme.Default().PathMissing.Render("  invalid: runtime realization has an empty match")
	if !strings.Contains(drawn(m), want) {
		t.Errorf("no row says %q:\n%s", want, screen(m))
	}
	if n := strings.Count(screen(m), "invalid"); n != 1 {
		t.Errorf("%d rows are invalid, want diff alone:\n%s", n, screen(m))
	}
}

// A project file changed elsewhere is on its screen once the focus is back: a
// target mended has no mark, Enter on a tag writes back what the file holds, and
// the cursor stays on its row while others come in above it.
func TestTheProjectScreenReadsItsFileAgainAtTheFocus(t *testing.T) {
	const diff = "\n[[target]]\nname = \"diff\"\n  [target.runtime]\n  launch = []\n"
	m, file, _ := projectSurface(t, demoProject+diff+"\n[tags]\ntype = \"private\"\n", hosttest.NewRuntime("rt"))
	changed := func(m tui.Model, body string) tui.Model {
		t.Helper()
		if err := os.WriteFile(file, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return rewritten(t, m, filepath.Dir(filepath.Dir(file)), sharedTargets)
	}
	m, _ = press(m, "alt+e")
	m = configOn(t, m, "type")
	m = changed(m, demoProject+"\n[tags]\nlang = \"go\"\ntype = \"work\"\n")
	if s := screen(m); strings.Contains(s, "invalid") || !strings.Contains(selectedRow(t, m), "work") {
		t.Errorf("the screen does not show the file as it is now, with the cursor on type:\n%s", s)
	}
	m, _ = press(m, "enter")
	m, _ = press(m, "enter")
	if got := fileText(t, file); !strings.Contains(got, `type = "work"`) {
		t.Errorf("file =\n%s\nwant the tag as it was written elsewhere", got)
	}

	m, _ = press(m, "enter")
	m = typeInto(clearField(m), "poc")
	m = changed(m, demoProject+"\n[tags]\narea = \"x\"\ntype = \"work\"\n")
	if row := selectedRow(t, m); !strings.Contains(row, "type") || !strings.Contains(row, "poc") {
		t.Errorf("row = %q, want the value being typed kept on its tag", row)
	}
	m = changed(m, demoProject)
	if f := footer(m); strings.Contains(f, "enter save") {
		t.Errorf("footer = %q once the tag is gone, want its field closed", f)
	}

	window := func(name string) string {
		return "\n[[target]]\nname = \"" + name + "\"\n  [target.window]\n  launch = [\"x\"]\n  match = { class = \"^x$\" }\n"
	}
	m = changed(m, demoProject+window("notes"))
	m, _ = press(m, "home")
	m = configOn(t, m, "notes")
	m, _ = press(m, "enter")
	m = changed(m, demoProject+window("zed")+window("notes"))
	zed, notes := strings.Index(screen(m), "zed"), strings.Index(screen(m), "notes")
	if form := strings.Index(screen(m), "match title"); zed < 0 || notes < zed || form < notes {
		t.Errorf("the open form is not under its target notes, after zed:\n%s", screen(m))
	}
}

// Enter on a field nothing was typed in writes nothing: the file can hold
// another value since the field opened.
func TestEnterOnAnUntouchedFieldKeepsWhatTheFileHolds(t *testing.T) {
	const tags = "\n[tags]\ntype = \"private\"\n"
	moved := strings.NewReplacer("/tmp/demo", "/tmp/moved", "private", "work").Replace(demoProject + tags)
	for _, row := range []string{"Path", "type"} {
		m, file, _ := projectSurface(t, demoProject+tags, hosttest.NewRuntime("rt"))
		m, _ = press(m, "alt+e")
		m = configOn(t, m, row)
		m, _ = press(m, "enter")
		if err := os.WriteFile(file, []byte(moved), 0o644); err != nil {
			t.Fatal(err)
		}
		m = rewritten(t, m, filepath.Dir(filepath.Dir(file)), sharedTargets)
		m, _ = press(m, "enter")
		if got := fileText(t, file); got != moved {
			t.Errorf("file after Enter on the row %s =\n%s\nwant it as it was written elsewhere", row, got)
		}
		if f := footer(m); strings.Contains(f, "enter save") {
			t.Errorf("footer = %q, want the field of %s closed", f, row)
		}
	}
}

// targetSection is the lines of a settings screen's Targets section.
func targetSection(m tui.Model) []string {
	_, section, _ := strings.Cut(screen(m), " Targets ─")
	section, _, _ = strings.Cut(section, " Tags ─")
	return strings.Split(section, "\n")[1:]
}

// A key wider than the label column leaves a blank before the target's name,
// and the names of all targets and of the add row start in one column, on
// both screens.
func TestALongTargetKeyStandsApartFromTheName(t *testing.T) {
	const diff = `
[[target]]
name = "diff"
key = "ctrl-shift-left"
  [target.command]
  run = ["meld"]
`
	onProject, _, _ := projectSurface(t, demoProject+diff, hosttest.NewRuntime("rt"))
	onProject, _ = press(onProject, "alt+e")
	onConfig, _ := targetsSurfaceOver(t, sharedTargets+diff)
	onConfig, _ = press(onConfig, "alt+c")
	row := regexp.MustCompile(`^[ ▌]*(?:(?:ctrl\S+|\+) +)?(home|editor|agent|diff|add a target)(?: |$)`)
	for name, m := range map[string]tui.Model{"config": onConfig, "project": onProject} {
		for _, width := range []int{60, 80, 140} {
			m = resize(m, width, 60)
			if s := screen(m); !strings.Contains(s, "ctrl+shift+left diff") {
				t.Errorf("%s screen at %d does not show the whole key, a blank and the name:\n%s", name, width, s)
			}
			names, columns := map[string]bool{}, map[int]bool{}
			for _, line := range targetSection(m) {
				if at := row.FindStringSubmatchIndex(line); at != nil {
					names[line[at[2]:at[3]]] = true
					columns[lipgloss.Width(line[:at[2]])] = true
				}
			}
			if len(names) != 5 || len(columns) != 1 {
				t.Errorf("%s screen at %d: the names %v start at columns %v, want all five in one:\n%s", name, width, names, columns, screen(m))
			}
			fits(t, m, width)
		}
	}
}

// The project screen scrolls as the config screen does: the wheel scrolls the
// body past the cursor, and the next key brings the cursor's row back.
func TestTheWheelScrollsTheProjectScreen(t *testing.T) {
	m, _, _ := projectSurface(t, demoProject, hosttest.NewRuntime("rt"))
	for _, width := range []int{60, 80} {
		m = resize(m, width, 14)
		m, _ = press(m, "alt+e")
		before := screen(m)
		m = wheel(m, 5, tea.MouseWheelDown)
		if screen(m) == before {
			t.Errorf("at %dx14 the wheel changes nothing:\n%s", width, before)
		}
		for range 20 {
			m = wheel(m, 5, tea.MouseWheelDown)
		}
		if s := screen(m); !strings.Contains(s, "add a tag") || cursorOn(m) != "" {
			t.Errorf("at %dx14 the wheel does not reach the last row, past the cursor:\n%s", width, s)
		}
		if line := cursorOn(downs(m, 1)); !strings.Contains(line, "Path") {
			t.Errorf("at %dx14 the next key shows the cursor on %q, want the row after the first", width, line)
		}
		m, _ = press(m, "esc")
	}
}

// Back on the first row of a section, its heading is in view again.
func TestTheProjectScreensFirstRowKeepsItsHeading(t *testing.T) {
	m, _, _ := projectSurface(t, demoProject, hosttest.NewRuntime("rt"))
	m, _ = press(resize(m, 80, 14), "alt+e")
	m = downs(m, 20)
	if strings.Contains(screen(m), "Project ─") {
		t.Fatalf("the screen does not scroll at this size:\n%s", screen(m))
	}
	for range 20 {
		m, _ = press(m, "up")
	}
	if s := screen(m); !strings.Contains(s, "Project ─") || !strings.Contains(cursorOn(m), "Name") {
		t.Errorf("up to the first row does not show its heading again:\n%s", s)
	}
}

// A form just opened stands at the top of the body where the body is too
// short for all of it, and shows as much of itself as there is room for.
func TestAFormOnTheProjectScreenOpensAtTheTop(t *testing.T) {
	m, _, _ := projectSurface(t, demoProject, hosttest.NewRuntime("rt"))
	m, _ = press(resize(m, 80, 24), "alt+e")
	m = configOn(t, m, "add a target")
	m, _ = press(m, "enter")
	if s := screen(m); !strings.Contains(s, "add a panel") || !strings.Contains(cursorOn(m), "name") {
		t.Errorf("the opened form does not start at the top of the body:\n%s", s)
	}
	m = downs(m, 18)
	if line := cursorOn(m); !strings.Contains(line, "timeout") {
		t.Errorf("the cursor's line is %q at the end of the form, want timeout in view:\n%s", line, screen(m))
	}
}

// The footer offers the delete only where it acts: not on a shared target the
// project does not change.
func TestTheProjectScreenOffersDeleteWhereItActs(t *testing.T) {
	const own = "\n[[target]]\nname = \"diff\"\n  [target.command]\n  run = [\"meld\"]\n\n[tags]\nlang = \"go\"\n"
	m, _, _ := projectSurface(t, demoProject+own, hosttest.NewRuntime("rt"))
	m, _ = press(m, "alt+e")
	for _, row := range []struct {
		text    string
		deletes bool
	}{{"home", false}, {"editor", true}, {"agent in home", false}, {"diff", true}, {"lang", true}} {
		m = configOn(t, m, row.text)
		f := footer(m)
		if got := strings.Contains(f, "alt+del delete"); got != row.deletes || !strings.Contains(f, "enter edit") {
			t.Errorf("footer on %s = %q, want delete offered: %v", row.text, f, row.deletes)
		}
	}
}

// An empty field of a shared target that config.toml leaves empty too says
// none, so the note after it does not read as its value. The field the cursor
// is in shows the note alone, in the words of a value that differs.
func TestAnEmptyFieldOfASharedTargetSaysNone(t *testing.T) {
	m, _, _ := projectSurface(t, demoProject, hosttest.NewRuntime("rt"))
	m, _ = press(m, "alt+e")
	m = configOn(t, m, "home")
	m, _ = press(m, "enter")
	for _, want := range []string{"match class   none  from config.toml", "match title   ^session:{{.Name}}$  from config.toml"} {
		if s := screen(m); !strings.Contains(s, want) {
			t.Errorf("the form does not say %q:\n%s", want, s)
		}
	}
	m = configOn(t, m, "match class")
	if line := cursorOn(m); !strings.Contains(line, "config.toml: none") || strings.Contains(line, "none  from") {
		t.Errorf("the empty field typed into = %q, want its note to say config.toml has none", line)
	}
	m = typeInto(m, "x")
	if line := cursorOn(m); !strings.Contains(line, "x  config.toml: none") {
		t.Errorf("the field typed into = %q, want the note of a value that differs", line)
	}
	m = downs(clearField(m), 1)
	if s := screen(m); !strings.Contains(s, "match class   none  from config.toml") {
		t.Errorf("the field emptied again does not say none:\n%s", s)
	}
}

// The name of a shared target cannot be typed over: the form opens with the
// reason beside it at 80 columns, and nothing typed reaches it. The next row
// takes typing, and so does the name of a target of the project's own.
func TestASharedTargetsNameSaysWhyItIsFixed(t *testing.T) {
	const own = "\n[[target]]\nname = \"diff\"\n  [target.command]\n  run = [\"meld\"]\n"
	m, _, _ := projectSurface(t, demoProject+own, hosttest.NewRuntime("rt"))
	m, _ = press(resize(m, 80, 24), "alt+e")
	m = configOn(t, m, "home")
	m, blinks := press(m, "enter")
	const want = "name          home  config.toml's; a shared target keeps its name"
	if line := cursorOn(m); !strings.Contains(line, want) {
		t.Errorf("the form opens on %q, want %q", line, want)
	}
	if blinks != nil {
		t.Error("the form opens with a text cursor in a name that cannot be typed")
	}
	m = typeInto(m, "abc")
	if line := cursorOn(m); !strings.Contains(line, want) {
		t.Errorf("the name after typing = %q, want it as it was, with its reason", line)
	}
	m, _ = press(m, "down")
	m, _ = press(m, "up")
	if line := cursorOn(m); !strings.Contains(line, want) {
		t.Errorf("back on the name = %q, want its reason", line)
	}
	m = typeInto(downs(m, 1), "ctrl-shift-h")
	if line := cursorOn(m); !strings.Contains(line, "ctrl-shift-h") {
		t.Errorf("the key field = %q, want it typed in", line)
	}
	m, _ = press(m, "esc")
	m = configOn(t, m, "diff")
	m, _ = press(m, "enter")
	if line := cursorOn(typeInto(m, "s")); !strings.Contains(line, "diffs") {
		t.Errorf("a target of the project's own = %q, want its name typed in", line)
	}
}

// A click leaves the rows where they are, wherever the wheel left them, so the
// second click of a double click lands on the row of the first, on both
// settings screens.
func TestADoubleClickOnAScrolledSettingsScreenOpensItsRow(t *testing.T) {
	for name, open := range map[string]func() tui.Model{
		"project": func() tui.Model {
			m, _, _ := projectSurface(t, demoProject, hosttest.NewRuntime("rt"))
			m, _ = press(m, "alt+e")
			return m
		},
		"config": func() tui.Model {
			m, _ := targetsSurface(t)
			m, _ = press(m, "alt+c")
			return m
		},
	} {
		for _, height := range []int{12, 14, 16} {
			for notches := range 12 {
				m := resize(open(), 80, height)
				for range notches {
					m = wheel(m, 5, tea.MouseWheelDown)
				}
				if !strings.Contains(screen(m), "add a target") {
					continue
				}
				before := screen(m)
				x, y := cellOf(t, m, "add a target")
				m = clickAt(m, x, y)
				if _, now := cellOf(t, m, "add a target"); now != y {
					t.Errorf("%s at %d lines, %d notches: the first click moves its row from %d to %d:\n%s", name, height, notches, y, now, before)
				}
				m = clickAt(m, x, y)
				if s := screen(m); !strings.Contains(s, "such as editor") {
					t.Errorf("%s at %d lines, %d notches: the double click opens no form:\n%s", name, height, notches, s)
				}
			}
		}
	}
}

// A row clicked is still in view after the terminal gets shorter.
func TestAClickedSettingsRowStaysInViewOnAShorterTerminal(t *testing.T) {
	m, _, _ := projectSurface(t, demoProject, hosttest.NewRuntime("rt"))
	m, _ = press(resize(m, 80, 14), "alt+e")
	x, y := cellOf(t, m, "editor")
	m = resize(clickAt(m, x, y), 80, 10)
	if line := cursorOn(m); !strings.Contains(line, "editor") {
		t.Errorf("the cursor's line = %q, want the clicked row in view:\n%s", line, screen(m))
	}
}

// A clicked row stays in view when a narrower terminal wraps the problems over
// it into more lines, and a taller terminal keeps the place the wheel reached.
func TestASettingsScreenKeepsItsPlaceAtAResize(t *testing.T) {
	configRoot(t, "[ui]\ntheme = \"nope\"\nglyphs = \"nope\"\n")
	_, _, c, projects := world(t, 1)
	m := resize(refreshed(t, c, projects, emptyState(t)), 98, 16)
	m, _ = press(m, "alt+c")
	for range 8 {
		m = wheel(m, 5, tea.MouseWheelUp)
	}
	x, y := cellOf(t, m, "Trigger key")
	m = resize(clickAt(m, x, y), 40, 16)
	if line := cursorOn(m); !strings.Contains(line, "Trigger key") {
		t.Errorf("the cursor's line = %q on the narrower terminal, want the clicked row in view:\n%s", line, screen(m))
	}

	m, _, _ = projectSurface(t, demoProject, hosttest.NewRuntime("rt"))
	m, _ = press(resize(m, 80, 10), "alt+e")
	m = downs(m, 30)
	for range 30 {
		m = wheel(m, 5, tea.MouseWheelUp)
	}
	if s := screen(resize(m, 80, 11)); !strings.Contains(s, "Project ─") {
		t.Errorf("a taller terminal leaves the place the wheel reached:\n%s", s)
	}
}

// The wheel reaches the vars under the last row, where the line that says more
// is below goes, and the next key brings the cursor's row back.
func TestTheWheelReachesTheVars(t *testing.T) {
	m, _, _ := projectSurface(t, demoProject+"\n[vars]\nalpha = \"1\"\nomega = \"last\"\n", hosttest.NewRuntime("rt"))
	for _, height := range []int{10, 14, 16} {
		m = resize(m, 80, height)
		m, _ = press(m, "alt+e")
		if !saysMore(m) {
			t.Fatalf("at %d lines nothing says that more is below:\n%s", height, screen(m))
		}
		for range 30 {
			m = wheel(m, 5, tea.MouseWheelDown)
		}
		if s := screen(m); !strings.Contains(s, "omega") || saysMore(m) {
			t.Errorf("at %d lines the wheel does not reach the last var:\n%s", height, s)
		}
		if line := cursorOn(downs(m, 1)); !strings.Contains(line, "Path") {
			t.Errorf("at %d lines the next key shows the cursor on %q, want the row after the first", height, line)
		}
		m, _ = press(m, "esc")
	}
}

// The next key brings the cursor's row back after the wheel took it out of view,
// also ↓ on the last row and ↑ on the first, which otherwise scroll on into the
// text past them.
func TestTheEndKeysBringBackARowTheWheelLeft(t *testing.T) {
	onProject, _, _ := projectSurface(t, demoProject+"\n[vars]\nalpha = \"1\"\nomega = \"last\"\n", hosttest.NewRuntime("rt"))
	onProject, _ = press(resize(onProject, 80, 12), "alt+e")
	onProject = configOn(t, onProject, "add a tag")
	for range 30 {
		onProject = wheel(onProject, 5, tea.MouseWheelUp)
	}
	if line := cursorOn(onProject); line != "" {
		t.Fatalf("the wheel leaves the cursor in view: %q", line)
	}
	onProject = downs(onProject, 1)
	if line := cursorOn(onProject); !strings.Contains(line, "add a tag") {
		t.Errorf("↓ on the last row shows the cursor on %q, want its row back:\n%s", line, screen(onProject))
	}
	if s := screen(downs(onProject, 9)); !strings.Contains(s, "omega") {
		t.Errorf("↓ does not go on to the last var:\n%s", s)
	}

	// The wheel past the row is reading on, and ↓ goes on with it.
	onProject, _ = press(onProject, "home")
	onProject, _ = press(onProject, "end")
	onProject = resize(onProject, 80, 9)
	for range 30 {
		onProject = wheel(onProject, 5, tea.MouseWheelDown)
	}
	if onProject = downs(onProject, 1); cursorOn(onProject) != "" || !strings.Contains(screen(onProject), "omega") {
		t.Errorf("↓ under the last row goes back to it:\n%s", screen(onProject))
	}

	configRoot(t, "[ui]\ntheme = \"nope\"\n")
	_, _, c, projects := world(t, 1)
	onConfig, _ := press(resize(refreshed(t, c, projects, emptyState(t)), 60, 10), "alt+c")
	for range 30 {
		onConfig = wheel(onConfig, 5, tea.MouseWheelDown)
	}
	onConfig, _ = press(onConfig, "up")
	if line := cursorOn(onConfig); !strings.Contains(line, "Theme") {
		t.Errorf("↑ on the first row shows the cursor on %q, want its row back:\n%s", line, screen(onConfig))
	}
}

// A project file that is gone while its screen is up leaves nothing to edit: the
// list comes back, also from under the logs screen, and the footer names the
// project.
func TestTheProjectScreenClosesWhenItsFileIsGone(t *testing.T) {
	for _, over := range []string{"", "alt+l"} {
		m, file, _ := projectSurface(t, demoProject, hosttest.NewRuntime("rt"))
		m, _ = press(m, "alt+e")
		if over != "" {
			m, _ = press(m, over)
		}
		if err := os.Remove(file); err != nil {
			t.Fatal(err)
		}
		m = refocused(m)
		if f := footer(m); !strings.Contains(f, "demo: its project file is gone") {
			t.Errorf("over %q: footer = %q, want the project named", over, f)
		}
		if over != "" {
			m, _ = press(m, "esc")
		}
		if s := screen(m); strings.Contains(s, "written to") || !strings.Contains(query(m), "filter projects") {
			t.Errorf("over %q: screen =\n%s\nwant the project list", over, s)
		}
	}
}

// refocused is the surface once the focus was away and is back, and the files
// are read again.
func refocused(m tui.Model) tui.Model {
	m, _ = update(m, tea.BlurMsg{})
	m, cmd := update(m, tea.FocusMsg{})
	return run(m, cmd)
}

// The target form's cursor goes round at both ends, as the panel form's does,
// and the row it lands on is in view.
func TestTheTargetFormsCursorGoesRound(t *testing.T) {
	for _, keys := range [][2]string{{"shift+tab", "tab"}, {"up", "down"}} {
		m, _, _ := projectSurface(t, demoProject, hosttest.NewRuntime("rt"))
		m, _ = press(resize(m, 80, 20), "alt+e")
		for !strings.Contains(cursorOn(m), "add a target") {
			m, _ = press(m, "down")
		}
		m, _ = press(m, "enter")
		m, _ = press(m, keys[0])
		if row := cursorOn(m); !strings.Contains(row, "timeout") {
			t.Errorf("%s on the first field is on %q, want timeout", keys[0], row)
		}
		m, _ = press(m, keys[1])
		if row := cursorOn(m); !strings.Contains(row, "name") {
			t.Errorf("%s on the last field is on %q, want name", keys[1], row)
		}
	}
}

// No survey has looked for a target just added: its row says surveying, also after
// the answer of a survey from before it, a delete of it waits, and the other rows
// stay as the last survey saw them.
func TestATargetJustAddedIsSurveyingUntilASurveyHoldsIt(t *testing.T) {
	const windowed = "\n[[target]]\nname = \"docs\"\n  [target.runtime]\n  name = \"docs\"\n  launch = [\"sh\"]\n  match = { title = \"^docs$\" }\n"
	m, _, _ := projectSurface(t, demoProject+windowed, hosttest.NewRuntime("rt"))
	state := func(name string) string {
		for _, line := range strings.Split(pane(m), "\n") {
			if f := strings.Fields(line); slices.Contains(f, name) {
				return line
			}
		}
		return ""
	}
	before := m.Survey()()
	m, _ = press(m, "alt+e")
	for !strings.Contains(cursorOn(m), "add a target") {
		m, _ = press(m, "down")
	}
	m, _ = press(m, "enter")
	m = typeInto(m, "build")
	m = typeInto(downs(m, 3), "build")
	m = typeInto(downs(m, 1), "make")
	m = typeInto(downs(m, 1), "^build$")
	m, _ = press(m, "enter")
	if f := footer(m); !strings.Contains(f, "move") {
		t.Fatalf("footer = %q, want build saved", f)
	}
	m, _ = press(m, "esc")

	for _, when := range []string{"at once", "after a survey from before"} {
		if row := state("build"); !strings.Contains(row, "surveying") {
			t.Errorf("%s: row = %q, want build surveying:\n%s", when, row, screen(m))
		}
		if row := state("docs"); !strings.Contains(row, "stopped") {
			t.Errorf("%s: row = %q, want docs as the last survey saw it", when, row)
		}
		on, _ := press(m, "alt+t")
		on = downs(on, 9)
		if !strings.Contains(paneCursor(on), "build") {
			t.Fatalf("%s: the pane's last target is not build:\n%s", when, screen(on))
		}
		on, _ = press(on, "alt+delete")
		if f := footer(on); !strings.Contains(f, "no survey has looked for build yet") {
			t.Errorf("%s: footer = %q after alt+del, want it refused", when, f)
		}
		m, _ = update(m, before)
	}
	m = survey(m)
	if row := state("build"); !strings.Contains(row, "stopped") {
		t.Errorf("row = %q, want build stopped once a survey looked", row)
	}
}

// A target is told from another by more than its name: one added in the place of a
// deleted one, and one added to a project just renamed, are surveying too.
func TestATargetOfAKnownNameIsSurveyingWhenItIsNew(t *testing.T) {
	const docs = "\n[[target]]\nname = \"docs\"\n  [target.runtime]\n  name = \"docs\"\n  launch = [\"sh\"]\n  match = { title = \"^docs$\" }\n"
	m, _, _ := projectSurface(t, demoProject+docs, hosttest.NewRuntime("rt"))
	before := m.Survey()()
	to := func(row string) {
		t.Helper()
		for range 20 {
			if strings.Contains(cursorOn(m), row) {
				return
			}
			m, _ = press(m, "down")
		}
		t.Fatalf("no row %q:\n%s", row, screen(m))
	}
	add := func(name string) {
		t.Helper()
		m, _ = press(m, "alt+e")
		to("add a target")
		m, _ = press(m, "enter")
		m = typeInto(m, name)
		m = typeInto(downs(m, 3), name)
		m = typeInto(downs(m, 1), "make")
		m = typeInto(downs(m, 1), "^"+name+"$")
		m, _ = press(m, "enter")
		m, _ = press(m, "esc")
		if p := pane(m); strings.Count(p, "surveying") != 1 {
			t.Errorf("pane =\n%s\nwant %s alone surveying", p, name)
		}
	}
	m, _ = press(m, "alt+e")
	to("docs")
	m, _ = press(m, "alt+delete")
	m, _ = press(m, "y")
	m, _ = press(m, "esc")
	add("docs")
	m, _ = update(m, before)
	if p := pane(m); strings.Count(p, "surveying") != 1 {
		t.Errorf("pane =\n%s\nwant docs surveying after a survey of the one deleted", p)
	}
	asked, _ := press(m, "alt+delete")
	if f := footer(asked); !strings.Contains(f, "no survey has looked for all of demo yet") {
		t.Errorf("footer = %q after alt+del on the project, want it refused while docs is surveying", f)
	}

	m = survey(m)
	m, _ = press(m, "alt+e")
	m, _ = press(m, "enter")
	m, _ = press(typeInto(clearField(m), "gadget"), "enter")
	m, _ = press(m, "esc")
	m, _ = update(m, before)
	add("build")
}

// A target that another program or the config screen adds is surveying as well, also
// after a survey from before it, and holds a delete of the project up. One that is
// gone leaves the pane.
func TestTheRowsFollowTheTargetsOfTheFiles(t *testing.T) {
	const docs = "\n[[target]]\nname = \"docs\"\n  [target.runtime]\n  name = \"docs\"\n  launch = [\"sh\"]\n  match = { title = \"^docs$\" }\n"
	rt := hosttest.NewRuntime("rt")
	m, file, _ := projectSurface(t, demoProject, rt)
	before := m.Survey()()
	written := func(text string) {
		t.Helper()
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		m = refocused(m)
	}
	written(demoProject + docs)
	m, _ = update(m, before)
	if p := pane(m); strings.Count(p, "surveying") != 1 || !strings.Contains(p, "docs") {
		t.Errorf("pane =\n%s\nwant docs alone surveying", p)
	}
	asked, _ := press(m, "alt+delete")
	if f := footer(asked); !strings.Contains(f, "no survey has looked for all of demo yet") {
		t.Errorf("footer = %q after alt+del, want it refused", f)
	}
	m = survey(m)
	written(demoProject)
	if p := pane(m); strings.Contains(p, "docs") || strings.Contains(p, "surveying") {
		t.Errorf("pane =\n%s\nwant docs gone", p)
	}

	m = resize(m, 140, 60)
	m = onTargetRow(m, 3) // the row that adds a shared target
	m, _ = press(m, "enter")
	m = typeInto(m, "notes")
	m = typeInto(downs(m, 3), "notes")
	m = typeInto(downs(m, 1), "make")
	m = typeInto(downs(m, 1), "^notes$")
	m, _ = press(m, "enter")
	m, _ = press(m, "esc")
	if p := pane(m); !strings.Contains(p, "notes") || strings.Count(p, "surveying") != 1 {
		t.Errorf("pane =\n%s\nwant the shared target notes alone surveying", p)
	}
}

// A command target holds nothing to look for: its row says so at once, and names no
// missing host.
func TestACommandTargetJustAddedNeedsNoHost(t *testing.T) {
	m, _, _ := projectSurface(t, demoProject, hosttest.NewRuntime("rt"))
	m, _ = press(m, "alt+e")
	for !strings.Contains(cursorOn(m), "add a target") {
		m, _ = press(m, "down")
	}
	m, _ = press(m, "enter")
	m = typeInto(m, "build")
	m, _ = press(m, "shift+tab")
	m, _ = press(m, "shift+tab")
	m, _ = press(typeInto(m, "make"), "enter")
	m, _ = press(m, "esc")
	for _, line := range strings.Split(pane(m), "\n") {
		if strings.Contains(line, "build") && !strings.Contains(line, "command") {
			t.Errorf("row = %q, want build as a command", line)
		}
	}
	m, _ = press(m, "alt+t")
	m, _ = press(downs(m, 9), "alt+delete")
	if f := footer(m); !strings.Contains(f, `delete target "build"`) {
		t.Errorf("footer = %q after alt+del, want the delete asked", f)
	}
}

// The note of the row that adds a panel counts config.toml's panels in words.
func TestTheNoteOfTheSharedPanelsCountsOne(t *testing.T) {
	logs := "\n[[target]]\nname = \"logs\"\n  [target.runtime]\n  inside = \"home\"\n    [[target.runtime.panels]]\n    kind = \"shell\"\n"
	for shared, want := range map[string]string{
		sharedTargets + logs: "config.toml: 1 panel",
		sharedTargets + logs + "    [[target.runtime.panels]]\n    kind = \"tool\"\n    command = [\"x\"]\n": "config.toml: 2 panels",
	} {
		m, _, _ := projectSurfaceOver(t, shared, demoProject, hosttest.NewRuntime("rt"))
		m, _ = press(m, "alt+e")
		for !strings.Contains(cursorOn(m), "logs") {
			m, _ = press(m, "down")
		}
		m, _ = press(m, "enter")
		for !strings.Contains(cursorOn(m), "panel  ") {
			m, _ = press(m, "down")
		}
		m, _ = press(m, "alt+delete")
		var note string
		for _, line := range lines(m) {
			if strings.Contains(line, "add a panel") {
				note = line
			}
		}
		if !strings.HasSuffix(note, want) {
			t.Errorf("note = %q, want it to end in %q", note, want)
		}
	}
}
