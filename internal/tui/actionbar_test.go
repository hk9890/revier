package tui_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"

	"github.com/hk9890/revier/internal/build"
	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/testenv"
	"github.com/hk9890/revier/internal/theme"
	"github.com/hk9890/revier/internal/tui"
	"github.com/hk9890/revier/pkg/revier"
)

// The bar is the top line, and every button says its key: the bar is
// a second way to what the keyboard already reaches. The modifier every key
// shares stands once, in front of the buttons.
func TestTheActionBarNamesEveryButtonAndItsKey(t *testing.T) {
	_, _, c, projects := world(t, 2)
	m := resize(refreshed(t, c, projects, emptyState(t)), 140, 20)

	bar := barLine(m)
	for _, want := range []string{"alt+ agents space", "new n", "machines r", "config c", "logs l", "help h"} {
		if !strings.Contains(bar, want) {
			t.Errorf("bar = %q, want it to name %q", bar, want)
		}
	}
	if n := strings.Count(bar, "alt+"); n != 1 {
		t.Errorf("bar = %q names alt+ %d times, want once", bar, n)
	}
}

// In the popup the switch button's key is the desktop's trigger key. Where
// that is no alt key, the keys share no modifier, and each stands whole.
func TestAPopupWithAnotherTriggerKeyNamesEveryKeyWhole(t *testing.T) {
	_, _, c, projects := world(t, 2)
	cfg := &config.Config{UI: config.UI{TriggerKey: "super+space"}}
	m, _ := clocked(tui.NewWithoutWaits(c, projects, emptyState(t), configHome(), cfg, time.Second, theme.Default(), "").WithPopup().StaticCursors())
	m = resize(survey(m), 140, 20)

	bar := barLine(m)
	for _, want := range []string{"agents super+space", "new alt+n", "help alt+h"} {
		if !strings.Contains(bar, want) {
			t.Errorf("bar = %q, want it to name %q", bar, want)
		}
	}
}

// The pointer resting on a button lights it as the selected row is lit, and
// moving off it puts the button back.
func TestThePointerLightsTheButtonUnderIt(t *testing.T) {
	// The highlight is a colour.
	inColour(t)

	_, _, c, projects := world(t, 2)
	m := resize(refreshed(t, c, projects, emptyState(t)), 120, 20)
	x, y := barCell(t, m)

	plain := drawn(m)
	m = motion(m, x, y)
	if drawn(m) == plain {
		t.Error("the surface is unchanged with the pointer on a button")
	}
	m = motion(m, x, y+3) // down onto the rows
	if back := drawn(m); back != plain {
		t.Errorf("the surface with the pointer off the bar is not the surface before it:\n%q\n%q", back, plain)
	}
}

// One click on a button runs it: a button has no state worth selecting.
func TestOneClickOnAButtonOpensItsScreen(t *testing.T) {
	_, _, c, projects := world(t, 2)
	m := resize(refreshed(t, c, projects, emptyState(t)), 120, 20)

	x, y := barCell(t, m)
	m = clickAt(m, x, y) // the first button, "new"
	if head := barLine(m); !strings.Contains(head, "Add a project") {
		t.Errorf("top line = %q after a click on the new button, want the new-project screen", head)
	}
}

// alt+n reaches the same screen as the button, and Esc leaves it.
func TestAltNOpensAndEscapesTheNewProjectScreen(t *testing.T) {
	_, _, c, projects := world(t, 2)
	m := resize(refreshed(t, c, projects, emptyState(t)), 120, 20)

	m, _ = press(m, "alt+n")
	if head := barLine(m); !strings.Contains(head, "Add a project") {
		t.Fatalf("top line = %q after alt+n, want the new-project screen", head)
	}
	m, _ = press(m, "esc")
	if r := ruleLine(m); !strings.Contains(r, " 2 ") {
		t.Errorf("rule = %q after esc, want the surface back", r)
	}
}

// The screen writes the project file `revier new` writes, names it after the
// directory, and the project is a row at once.
func TestTheNewProjectScreenWritesTheProjectFile(t *testing.T) {
	root := t.TempDir()
	t.Setenv("REVIER_CONFIG_HOME", root)
	testenv.NoTools(t)
	dir := filepath.Join(t.TempDir(), "widget")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	_, _, c, projects := world(t, 1)
	m := resize(refreshed(t, c, projects, emptyState(t)), 120, 20)

	m, _ = press(m, "alt+n")
	m = pathInto(m, dir)
	m, _ = press(m, "enter")

	if _, err := os.Stat(filepath.Join(root, "projects", "widget.toml")); err != nil {
		t.Fatalf("no project file written: %v\n%s", err, footer(m))
	}
	if row := selectedRow(t, m); !strings.Contains(row, "widget") {
		t.Errorf("selected %q after adding, want the new project", row)
	}
}

// A survey that began before a project was written answers after it, from the
// list it began with. The new row stays, and the cursor on it.
func TestANewProjectSurvivesASurveyThatPredatesIt(t *testing.T) {
	t.Setenv("REVIER_CONFIG_HOME", t.TempDir())
	testenv.NoTools(t)
	dir := filepath.Join(t.TempDir(), "widget")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	_, _, c, projects := world(t, 1)
	m := resize(refreshed(t, c, projects, emptyState(t)), 120, 20)
	stale := m.Survey()

	m, _ = press(m, "alt+n")
	m, _ = press(pathInto(m, dir), "enter")
	m = run(m, stale)
	if row := selectedRow(t, m); !strings.Contains(row, "widget") {
		t.Errorf("selected %q, want the new project still under the cursor", row)
	}
}

// Enter on a row chosen under the field adds that row's folder, not the
// folder the field names.
func TestEnterAddsTheChosenDirectory(t *testing.T) {
	root := t.TempDir()
	t.Setenv("REVIER_CONFIG_HOME", root)
	testenv.NoTools(t)
	base := filepath.Join(t.TempDir(), "base")
	if err := os.MkdirAll(filepath.Join(base, "widget"), 0o755); err != nil {
		t.Fatal(err)
	}
	_, _, c, projects := world(t, 1)
	m := resize(refreshed(t, c, projects, emptyState(t)), 200, 20)

	m, _ = press(m, "alt+n")
	m = pathInto(m, base+"/")
	m, _ = press(m, "down")
	m, _ = press(m, "enter")

	if _, err := os.Stat(filepath.Join(root, "projects", "widget.toml")); err != nil {
		t.Fatalf("no project file for the chosen folder: %v\n%s", err, footer(m))
	}
	if _, err := os.Stat(filepath.Join(root, "projects", "base.toml")); err == nil {
		t.Error("wrote the project for the folder the field names")
	}
}

// The home directory is refused, as `revier new` refuses it: it would own
// every folder no other project claims.
func TestTheHomeDirectoryIsRefused(t *testing.T) {
	root := t.TempDir()
	t.Setenv("REVIER_CONFIG_HOME", root)
	t.Setenv("HOME", t.TempDir())
	testenv.NoTools(t)
	_, _, c, projects := world(t, 1)
	m := resize(refreshed(t, c, projects, emptyState(t)), 120, 20)

	m, _ = press(m, "alt+n")
	m = typeInto(m, "~/")
	m, _ = press(m, "enter")

	if s := screen(m); !strings.Contains(s, "the home directory cannot be a project; make a folder in it the project") || strings.Contains(s, "run this") {
		t.Errorf("screen = %q, want the home directory refused, in words that fit a field", s)
	}
	if entries, err := os.ReadDir(filepath.Join(root, "projects")); err == nil && len(entries) > 0 {
		t.Errorf("wrote %v for the home directory", entries)
	}
}

// With shared targets in config.toml of which none is home, the written file
// declares a home of its own and nothing else, so the screen names that home
// and the shared targets rather than promise the template's agent, shell and
// editor.
func TestTheNewProjectScreenNamesItsOwnHomeAndTheSharedTargets(t *testing.T) {
	t.Setenv("REVIER_CONFIG_HOME", t.TempDir())
	_, _, c, projects := world(t, 1)
	shared := []map[string]any{{
		"name": "browser",
		"window": map[string]any{
			"launch": []any{"firefox"}, "match": map[string]any{"class": "^firefox$"},
		},
	}}
	m := tui.NewWithoutWaits(c, projects, emptyState(t), configHome(), &config.Config{Targets: shared}, time.Second, theme.Default(), "")
	m = resize(m, 120, 20)

	m, _ = press(m, "alt+n")
	m = pathInto(m, "~/dev/widget")

	body := screen(m)
	if !strings.Contains(body, "its own home, and the shared browser") {
		t.Errorf("screen = %q, want its own home and the shared targets named", body)
	}
	if strings.Contains(body, "an agent, a shell and an editor") {
		t.Errorf("screen = %q, want no promise of the template's targets", body)
	}
}

// With a shared home the written file declares no targets, so the screen
// names the shared targets alone.
func TestTheNewProjectScreenNamesTheSharedTargetsWhenOneIsHome(t *testing.T) {
	t.Setenv("REVIER_CONFIG_HOME", t.TempDir())
	_, _, c, projects := world(t, 1)
	shared := []map[string]any{{
		"name": "home", "home": true,
		"runtime": map[string]any{
			"name": "session:{{.Name}}", "launch": []any{"zsh"}, "match": map[string]any{"title": "^session:{{.Name}}$"},
		},
	}}
	m := tui.NewWithoutWaits(c, projects, emptyState(t), configHome(), &config.Config{Targets: shared}, time.Second, theme.Default(), "")
	m = resize(m, 120, 20)

	m, _ = press(m, "alt+n")
	m = pathInto(m, "~/dev/widget")

	body := screen(m)
	if !strings.Contains(oneLine(m), "Targets home ") || strings.Contains(body, "its own home") {
		t.Errorf("screen = %q, want the shared targets alone named", body)
	}
}

// An alt chord is a key, not text: pressed on the new-project screen, or on the
// list, it types nothing.
func TestAnAltChordTypesNothing(t *testing.T) {
	t.Setenv("REVIER_CONFIG_HOME", t.TempDir())
	_, _, c, projects := world(t, 2)
	m := resize(refreshed(t, c, projects, emptyState(t)), 120, 20)

	m, _ = press(m, "alt+x")
	if q := query(m); strings.Contains(q, "x") {
		t.Errorf("query = %q after alt+x, want nothing typed", q)
	}
	m, _ = press(m, "alt+n")
	m = typeInto(m, "/tmp/w")
	m, _ = press(m, "alt+c")
	m, _ = press(m, "alt+x")
	if head := barLine(m); !strings.Contains(head, "Add a project") {
		t.Fatalf("top line = %q, want the new-project screen still up", head)
	}
	if body := screen(m); !strings.Contains(body, "❯ /tmp/w\n") {
		t.Errorf("screen = %q, want the path as typed and no letter of an alt chord", body)
	}
}

// A full path that is not there is asked about: Esc writes nothing, and
// Enter creates the folder and the project.
func TestAMissingFullPathIsCreatedAfterAsking(t *testing.T) {
	root := t.TempDir()
	t.Setenv("REVIER_CONFIG_HOME", root)
	testenv.NoTools(t)
	dir := filepath.Join(t.TempDir(), "fresh")
	_, _, c, projects := world(t, 1)
	m := resize(refreshed(t, c, projects, emptyState(t)), 120, 20)

	m, _ = press(m, "alt+n")
	m = pathInto(m, dir)
	m, _ = press(m, "enter")
	if body := screen(m); !strings.Contains(body, "is not there") {
		t.Fatalf("screen = %q, want the folder asked about", body)
	}
	m, _ = press(m, "esc")
	if _, err := os.Stat(dir); err == nil {
		t.Fatal("esc created the folder")
	}
	m, _ = press(m, "enter")
	m, _ = press(m, "enter")

	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		t.Fatalf("no folder created: %v\n%s", err, footer(m))
	}
	if _, err := os.Stat(filepath.Join(root, "projects", "fresh.toml")); err != nil {
		t.Fatalf("no project file written: %v", err)
	}
	if row := selectedRow(t, m); !strings.Contains(row, "fresh") {
		t.Errorf("selected %q after adding, want the new project", row)
	}
}

// A name goes on to the folders the projects live in, the fullest first and
// the home directory among them; a folder that is there is added at once.
func TestANameIsAddedInTheChosenFolder(t *testing.T) {
	root := t.TempDir()
	t.Setenv("REVIER_CONFIG_HOME", root)
	testenv.NoTools(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	if err := os.Mkdir(filepath.Join(home, "widget"), 0o755); err != nil {
		t.Fatal(err)
	}
	_, _, c, projects := world(t, 2)
	m := resize(refreshed(t, c, projects, emptyState(t)), 120, 20)

	m, _ = press(m, "alt+n")
	m = typeInto(m, "widget")
	m, _ = press(m, "enter")
	body := screen(m)
	if p, h := strings.Index(body, "/p/widget"), strings.Index(body, "~/widget  (already there)"); p < 0 || h < p {
		t.Fatalf("screen = %q, want /p, where both projects live, over ~", body)
	}
	m, _ = press(m, "down")
	m, _ = press(m, "enter")

	file, err := os.ReadFile(filepath.Join(root, "projects", "widget.toml"))
	if err != nil {
		t.Fatalf("no project file written: %v\n%s", err, footer(m))
	}
	if !strings.Contains(string(file), `path = "~/widget"`) {
		t.Errorf("project file = %q, want the folder in the home directory", file)
	}
}

// A name whose folder is not there gets it on Enter, with no second
// question: the footer says Enter adds the project, and the step says where.
func TestANameInAMissingFolderIsCreatedOnEnter(t *testing.T) {
	root, home := t.TempDir(), t.TempDir()
	t.Setenv("REVIER_CONFIG_HOME", root)
	t.Setenv("HOME", home)
	_, _, c, projects := world(t, 1)
	m := resize(refreshed(t, c, projects, emptyState(t)), 120, 20)

	m, _ = press(m, "alt+n")
	m = typeInto(m, "widget")
	m, _ = press(m, "enter")
	if foot := footer(m); !strings.Contains(foot, "enter add the project") {
		t.Errorf("footer = %q, want Enter to add the project", foot)
	}
	m, _ = press(m, "down")
	m, _ = press(m, "enter")
	if body := screen(m); strings.Contains(body, "is not there") {
		t.Fatalf("screen = %q, want no second question", body)
	}
	if _, err := os.ReadFile(filepath.Join(root, "projects", "widget.toml")); err != nil {
		t.Errorf("no project file written: %v\n%s", err, footer(m))
	}
	if info, err := os.Stat(filepath.Join(home, "widget")); err != nil || !info.IsDir() {
		t.Errorf("the folder: %v", err)
	}
}

// Tab completes the part the subdirectories share, then the one chosen. A
// hidden directory is not offered until a dot is typed.
func TestTabCompletesADirectory(t *testing.T) {
	t.Setenv("REVIER_CONFIG_HOME", t.TempDir())
	base := t.TempDir()
	for _, d := range []string{"alpha", "alps", "beta", ".hidden"} {
		if err := os.Mkdir(filepath.Join(base, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	_, _, c, projects := world(t, 1)
	m := resize(refreshed(t, c, projects, emptyState(t)), 200, 20)

	m, _ = press(m, "alt+n")
	m = pathInto(m, base+"/")
	body := screen(m)
	if !strings.Contains(body, base+"/beta") || strings.Contains(body, ".hidden") {
		t.Errorf("screen = %q, want the subdirectories without the hidden one", body)
	}
	m = typeInto(m, "a")
	m, _ = press(m, "tab")
	if body := screen(m); !strings.Contains(body, "❯ "+base+"/alp\n") {
		t.Fatalf("screen = %q, want the shared part completed", body)
	}
	m, _ = press(m, "down")
	m, _ = press(m, "tab")
	if body := screen(m); !strings.Contains(body, "❯ "+base+"/alpha/\n") {
		t.Errorf("screen = %q, want the chosen directory taken", body)
	}
}

// A clone URL clones into the chosen folder under the repository's name on
// Enter, as the step says: it writes the project with the URL and starts the
// clone.
func TestACloneURLWritesTheProjectAndClones(t *testing.T) {
	root := t.TempDir()
	t.Setenv("REVIER_CONFIG_HOME", root)
	t.Setenv("HOME", t.TempDir())
	_, _, c, projects := world(t, 1)
	m := resize(refreshed(t, c, projects, emptyState(t)), 120, 20)

	m, _ = press(m, "alt+n")
	m = typeInto(m, "git@github.com:owner/widget.git")
	m, _ = press(m, "enter")
	if body := screen(m); !strings.Contains(body, "/p/widget") || !strings.Contains(body, "~/widget") {
		t.Fatalf("screen = %q, want each folder with the clone's directory in it", body)
	}
	if body := screen(m); !strings.Contains(body, "Enter clones git@github.com:owner/widget.git into the folder chosen below\n") ||
		!strings.Contains(body, "an agent, a shell and an editor") {
		t.Fatalf("screen = %q, want what Enter does, with its targets", body)
	}
	m, _ = press(m, "down")
	m, cmd := press(m, "enter")

	file, err := os.ReadFile(filepath.Join(root, "projects", "widget.toml"))
	if err != nil {
		t.Fatalf("no project file written: %v\n%s", err, footer(m))
	}
	for _, want := range []string{`path = "~/widget"`, `git_url = "git@github.com:owner/widget.git"`} {
		if !strings.Contains(string(file), want) {
			t.Errorf("project file = %q, want %s", file, want)
		}
	}
	if cmd == nil {
		t.Error("no clone started")
	}
	if row := selectedRow(t, m); !strings.Contains(row, "widget") {
		t.Errorf("selected %q after adding, want the new project", row)
	}
}

// A browser's link to a page of a repository is refused in the field, naming
// the repository to clone, before a folder is chosen or a file written.
func TestAPageLinkIsRefusedAsACloneURL(t *testing.T) {
	root := t.TempDir()
	t.Setenv("REVIER_CONFIG_HOME", root)
	t.Setenv("HOME", t.TempDir())
	_, _, c, projects := world(t, 1)
	m := resize(refreshed(t, c, projects, emptyState(t)), 200, 20)

	m, _ = press(m, "alt+n")
	m = typeInto(m, "https://github.com/owner/widget/tree/main/widget")
	m, cmd := press(m, "enter")
	if s := screen(m); cmd != nil || !strings.Contains(s, "its repository is https://github.com/owner/widget") || !strings.Contains(s, "Enter writes nothing") {
		t.Errorf("screen = %q, want the page refused, naming the repository", s)
	}
	if _, err := os.Stat(filepath.Join(root, "projects", "widget.toml")); !os.IsNotExist(err) {
		t.Error("a project file was written for a page link")
	}
}

// A file:// URL is a clone URL, as git takes it: it goes on to choose the
// folder the repository is cloned into, under the repository's name, and is
// not refused as a project name with a / in it.
func TestAFileURLIsCloned(t *testing.T) {
	root := t.TempDir()
	t.Setenv("REVIER_CONFIG_HOME", root)
	t.Setenv("HOME", t.TempDir())
	_, _, c, projects := world(t, 1)
	m := resize(refreshed(t, c, projects, emptyState(t)), 120, 20)

	m, _ = press(m, "alt+n")
	m = typeInto(m, "file:///srv/git/widget.git")
	if body := screen(m); !strings.Contains(body, "Enter chooses the folder to clone widget into") {
		t.Fatalf("screen = %q, want the clone of widget previewed", body)
	}
	m, _ = press(m, "enter")
	if body := screen(m); !strings.Contains(body, "~/widget") {
		t.Errorf("screen = %q, footer = %q, want the folders to clone into", body, footer(m))
	}
}

// What Enter refuses is said in the preview, before Enter: a folder that is
// already a project, and a name that cannot be one.
func TestTheNewProjectPreviewSaysWhatEnterRefuses(t *testing.T) {
	t.Setenv("REVIER_CONFIG_HOME", t.TempDir())
	_, _, c, projects := world(t, 1)
	m := resize(refreshed(t, c, projects, emptyState(t)), 120, 20)

	m, _ = press(m, "alt+n")
	for _, field := range []string{"/p/project-00", "dev/widget", "project-00"} {
		m = typeInto(clearField(m), field)
		body := screen(m)
		if !strings.Contains(body, "Enter writes nothing") || strings.Contains(body, "Enter adds") {
			t.Errorf("screen for %q = %q, want the refusal before Enter", field, body)
		}
	}
}

// What Enter refused goes with the screen: Esc leaves the list with its keys
// in the footer.
func TestEscFromTheNewProjectScreenDropsItsError(t *testing.T) {
	t.Setenv("REVIER_CONFIG_HOME", t.TempDir())
	_, _, c, projects := world(t, 1)
	m := resize(refreshed(t, c, projects, emptyState(t)), 120, 20)

	m, _ = press(m, "alt+n")
	m, _ = press(m, "enter")
	if f := footer(m); !strings.Contains(f, "give a full path") {
		t.Fatalf("footer = %q, want the empty field refused", f)
	}
	m, _ = press(m, "esc")
	if f := footer(m); strings.Contains(f, "give a full path") || !strings.Contains(f, "ctrl+c quit") {
		t.Errorf("footer = %q after esc, want the list's keys", f)
	}
}

// A low terminal shows the screen's help from its first line: with no row
// chosen there is nothing below it to scroll to.
func TestTheNewProjectHelpStartsAtItsFirstLineInALowTerminal(t *testing.T) {
	t.Setenv("REVIER_CONFIG_HOME", t.TempDir())
	_, _, c, projects := world(t, 1)
	m := resize(refreshed(t, c, projects, emptyState(t)), 40, 10)

	m, _ = press(m, "alt+n")
	if body := screen(m); !strings.Contains(body, "A full path, starting with / or ~") {
		t.Errorf("screen = %q, want the help from its first line", body)
	}
}

// A clone URL whose folder is already there adds that folder, clones
// nothing, and says the URL, which is not the folder's origin, is ignored.
func TestACloneURLAddsAnExistingFolder(t *testing.T) {
	root := t.TempDir()
	t.Setenv("REVIER_CONFIG_HOME", root)
	testenv.NoTools(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	if err := os.Mkdir(filepath.Join(home, "widget"), 0o755); err != nil {
		t.Fatal(err)
	}
	_, _, c, projects := world(t, 1)
	m := resize(refreshed(t, c, projects, emptyState(t)), 120, 20)

	m, _ = press(m, "alt+n")
	m = typeInto(m, "https://github.com/owner/widget")
	m, _ = press(m, "enter")
	m, _ = press(m, "down")
	m, cmd := press(m, "enter")

	if f := footer(m); !strings.Contains(f, "the URL is ignored") {
		t.Errorf("footer = %q, want the URL said to be ignored", f)
	}
	if cmd != nil {
		t.Error("a clone started into an existing directory")
	}
	file, err := os.ReadFile(filepath.Join(root, "projects", "widget.toml"))
	if err != nil {
		t.Fatalf("no project file written: %v", err)
	}
	if strings.Contains(string(file), "git_url") {
		t.Errorf("project file = %q, want no git_url the folder does not have", file)
	}

	// The same folder again is a project already, and nothing is written.
	m, _ = press(m, "alt+n")
	m = pathInto(m, filepath.Join(home, "widget"))
	m, _ = press(m, "enter")
	if s := screen(m); !strings.Contains(s, "already project") {
		t.Errorf("screen = %q, want the folder refused as a project already", s)
	}
}

// A folder that is a project already under another name is refused.
func TestAFolderThatIsAProjectIsRefused(t *testing.T) {
	root := t.TempDir()
	t.Setenv("REVIER_CONFIG_HOME", root)
	_, _, c, _ := world(t, 1)
	projects := hosttest.Prepare([]revier.Project{{Name: "other", Path: "/p/widget"}})
	m := resize(refreshed(t, c, projects, emptyState(t)), 120, 20)

	m, _ = press(m, "alt+n")
	m = pathInto(m, "/p/widget/")
	m, _ = press(m, "enter")
	if s := screen(m); !strings.Contains(s, `already project "other"`) {
		t.Errorf("screen = %q, want the folder refused", s)
	}
	if entries, err := os.ReadDir(filepath.Join(root, "projects")); err == nil && len(entries) > 0 {
		t.Errorf("wrote %v for a folder that is a project already", entries)
	}
}

// alt+h lists every key: the surface's own, the target keys and the desktop key
// that opens revier. Esc goes back to the list.
func TestAltHListsEveryKeyAndEscLeaves(t *testing.T) {
	_, _, c, projects := world(t, 2)
	m := resize(refreshed(t, c, projects, emptyState(t)), 120, 300)

	m, _ = press(m, "alt+h")
	if head := barLine(m); !strings.Contains(head, "Help") {
		t.Fatalf("top line = %q after alt+h, want the help screen", head)
	}
	help := screen(m)
	for _, want := range []string{
		"alt+n", "alt+r", "alt+s", "alt+q", "alt+c", "alt+h", "alt+e", "alt+d", "ctrl+w", "ctrl+c",
		"ctrl+shift+u", "go to home",
		"alt+space", "open revier", "switch between the projects and the agents",
	} {
		if !strings.Contains(help, want) {
			t.Errorf("help screen does not name %q:\n%s", want, help)
		}
	}

	m, _ = press(m, "esc")
	if r := ruleLine(m); !strings.Contains(r, " 2 ") {
		t.Errorf("rule = %q after esc, want the surface back", r)
	}
}

// A terminal too narrow for every button ends its bar in the burger, with
// every button before it whole. A click on the burger turns the bar to the
// rest, with the burger in the same column, a click on one of those opens its
// screen, and the bar it comes back to is the first again.
func TestANarrowBarKeepsItsLastButtonsBehindTheBurger(t *testing.T) {
	_, _, c, projects := world(t, 2)
	m := resize(refreshed(t, c, projects, emptyState(t)), 80, 20)
	mr, _ := margins(m)

	bar := barLine(m)
	if !strings.Contains(bar, "new n") || !strings.HasSuffix(strings.TrimRight(strings.Split(bar, "dev")[0], " "), "≡") {
		t.Fatalf("bar = %q, want its first buttons and the burger after them", bar)
	}
	if strings.Contains(bar, "help") || strings.Contains(bar, "assist") {
		t.Errorf("bar = %q, want the buttons with no room behind the burger", bar)
	}

	burger := column(bar, "≡")
	m = clickAt(m, burger, mr)
	bar = barLine(m)
	if !strings.Contains(bar, "help h") || !strings.Contains(bar, "assist a") || strings.Contains(bar, "new n") {
		t.Fatalf("bar = %q after the burger, want the remaining buttons", bar)
	}
	if column(bar, "≡") != burger {
		t.Errorf("bar = %q, want the burger in column %d, where the pointer is", bar, burger)
	}

	m = clickAt(m, column(bar, "help"), mr)
	if head := barLine(m); !strings.Contains(head, "Help") {
		t.Fatalf("top line = %q after a click on help, want its screen", head)
	}
	m, _ = press(m, "esc")
	if bar := barLine(m); !strings.Contains(bar, "new n") {
		t.Errorf("bar = %q after the screen, want the first buttons again", bar)
	}
}

// A terminal too narrow for the rest of the buttons on one more line turns
// through as many pages as they need. Every button is whole on one of them,
// and the burger on the last turns the bar back to the first.
func TestAVeryNarrowBarTurnsThroughEveryButtonWhole(t *testing.T) {
	_, _, c, projects := world(t, 2)
	for _, width := range []int{30, 40, 50, 60} {
		m := resize(refreshed(t, c, projects, emptyState(t)), width, 20)
		mr, _ := margins(m)
		first := barLine(m)

		// Every click lands where the first burger was: the burger keeps
		// its column, so a click there only ever turns the page.
		var seen strings.Builder
		bar, burger := first, column(first, "≡")
		for range 10 {
			seen.WriteString(bar)
			if column(bar, "≡") != burger {
				t.Fatalf("at %d columns bar = %q, want the burger in column %d", width, bar, burger)
			}
			m = clickAt(m, burger, mr)
			bar = barLine(m)
			if bar == first {
				break
			}
		}
		if bar != first {
			t.Fatalf("at %d columns the burger never turned the bar back to %q", width, first)
		}
		for _, want := range []string{"agents space", "new n", "machines r", "sessions s", "config c", "logs l", "assist a", "help h"} {
			if !strings.Contains(seen.String(), want) {
				t.Errorf("at %d columns no page shows %q whole: %q", width, want, seen.String())
			}
		}
	}
}

// Esc on a later page of the bar turns it back to the first, as it closes
// an open menu, and does not leave the surface: on the project list, and on
// the agent list, where Esc with no query leaves at once.
func TestEscTurnsTheBarBackToItsFirstPage(t *testing.T) {
	_, _, c, projects := world(t, 2)
	for _, agents := range []bool{false, true} {
		m := resize(refreshed(t, c, projects, emptyState(t)), 80, 20)
		if agents {
			m = switched(m)
		}
		mr, _ := margins(m)
		first := barLine(m)

		m = clickAt(m, column(first, "≡"), mr)
		if barLine(m) == first {
			t.Fatalf("agents %v: the burger did not turn the bar", agents)
		}
		m, cmd := press(m, "esc")
		if bar := barLine(m); bar != first {
			t.Errorf("agents %v: bar = %q after esc, want the first page %q", agents, bar, first)
		}
		if cmd != nil {
			t.Errorf("agents %v: esc on a later page of the bar returned a command, want the surface to stay", agents)
		}
	}
}

// The key that opens the help screen closes it, and a letter typed on it
// does not reach the filter behind it.
func TestAltHClosesTheHelpScreenAndFiltersNothing(t *testing.T) {
	_, _, c, projects := world(t, 2)
	m := resize(refreshed(t, c, projects, emptyState(t)), 120, 40)

	m, _ = press(m, "alt+h")
	m, _ = press(m, "x")
	m, _ = press(m, "alt+h")
	if head := barLine(m); !strings.Contains(head, "new n") {
		t.Fatalf("top line = %q after alt+h twice, want the bar back", head)
	}
	if q := query(m); strings.Contains(q, "x") {
		t.Errorf("query = %q, want the letter typed on the help screen dropped", q)
	}
}

// The help says what a close of an agent takes, as agent close does: the tab
// agent new opened, and in a tab the workspace declares, any of them, the
// panel alone. It once said the panel closed alone in the workspace's own tab
// only.
func TestTheHelpSaysAnAgentInADeclaredTabClosesAlone(t *testing.T) {
	_, _, c, projects := world(t, 2)
	m := resize(refreshed(t, c, projects, emptyState(t)), 400, 300)

	m, _ = press(m, "alt+h")
	help := strings.Join(strings.Fields(drawn(m)), " ")
	if n := strings.Count(help, `close the agent, with its whole tab when "revier agent new" opened that tab, else its panel alone`); n != 4 {
		t.Errorf("help says %d times how del and alt+q close an agent, want 4, in Agents and in Agent list:\n%s", n, help)
	}
	if strings.Contains(help, "workspace's own tab") {
		t.Errorf("help = %q, says the panel closes alone in the workspace's own tab only", help)
	}
}

// On a terminal shorter than the list of keys, the arrows scroll the screen.
func TestTheHelpScreenScrolls(t *testing.T) {
	_, _, c, projects := world(t, 2)
	m := resize(refreshed(t, c, projects, emptyState(t)), 120, 16)

	m, _ = press(m, "alt+h")
	top := drawn(m)
	m, _ = press(m, "down")
	if drawn(m) == top {
		t.Error("the help screen is unchanged after down on a short terminal")
	}
}

// The pointer lights a row of the list and a target in the pane, and the
// light is not the selection's: two rows can be marked at once, and which of
// them Enter means must stay readable.
func TestThePointerLightsARowAndATarget(t *testing.T) {
	inColour(t)

	_, _, c, projects := world(t, 3)
	m := resize(refreshed(t, c, projects, emptyState(t)), 120, 20)
	_, mc := margins(m)

	plain := drawn(m)
	m = motion(m, mc+6, rowTop(m)+2) // the second row, not the selected one
	if drawn(m) == plain {
		t.Error("the list is unchanged with the pointer on a row")
	}
	if lit := selectedRow(t, m); !strings.Contains(lit, "project-02") {
		t.Errorf("selected %q, want the pointer to have moved nothing", lit)
	}

	x, y := paneCell(t, m, "editor")
	before := drawn(m)
	if m = motion(m, x, y); drawn(m) == before {
		t.Error("the pane is unchanged with the pointer on a target")
	}
}

// The first line below the last row is not a row: the pointer lights nothing
// there, and a click chooses nothing.
func TestThePointerBelowTheLastRowLightsNothing(t *testing.T) {
	inColour(t)

	_, _, c, projects := world(t, 3)
	m := resize(refreshed(t, c, projects, emptyState(t)), 120, 30) // room under the rows
	_, mc := margins(m)
	below := rowTop(m) + 3*2 // three rows of two lines each

	plain := drawn(m)
	if m = motion(m, mc+6, below); drawn(m) != plain {
		t.Errorf("the list changed with the pointer below its last row:\n%s", drawn(m))
	}
	was := selectedRow(t, m)
	if m = clickAt(m, mc+6, below); selectedRow(t, m) != was {
		t.Errorf("selected %q after a click below the last row, want %q", selectedRow(t, m), was)
	}
}

// A list room with an odd number of lines leaves one under its whole rows. It
// is no row, though more rows follow below the view: a click there chooses
// nothing and scrolls nothing. Each line of the last row in view is that row's.
func TestAClickOnTheLineLeftOverUnderTheRowsChoosesNothing(t *testing.T) {
	_, _, c, projects := world(t, 24)
	m := resize(refreshed(t, c, projects, emptyState(t)), 120, 24)
	mr, mc := margins(m)
	all := lines(m)
	over := len(all) - 2 // the line above the footer
	list := func(m tui.Model, line int) string {
		left, _, _ := strings.Cut(lines(m)[line], "│")
		return strings.TrimSpace(left)
	}
	if got := list(m, over); got != "" {
		t.Fatalf("the line above the footer = %q, want one left over", got)
	}
	last := strings.Fields(list(m, over-2))

	before := drawn(m)
	if after := drawn(clickAt(m, mc+6, mr+over)); after != before {
		t.Errorf("after a click on the line left over:\n%s\nwant nothing changed:\n%s", after, before)
	}
	for _, line := range []int{over - 2, over - 1} {
		if row := selectedRow(t, clickAt(m, mc+6, mr+line)); !strings.Contains(row, last[len(last)-1]) {
			t.Errorf("a click on line %d selected %q, want %s", line, row, last[len(last)-1])
		}
	}
}

// A key press puts the pointer's light out: one band says where the keys act,
// and a pointer resting over the window lit a row the keys know nothing of.
// The next move of the pointer lights what is under it, after a scroll too.
func TestAKeyPressPutsThePointerLightOut(t *testing.T) {
	inColour(t)

	_, _, c, projects := world(t, 12)
	m := resize(refreshed(t, c, projects, emptyState(t)), 120, 14)
	_, mc := margins(m)
	x, y := mc+6, rowTop(m)

	got, keys := motion(m, x, y), m
	for range 11 {
		got, _ = press(got, "down")
		keys, _ = press(keys, "down")
	}
	if drawn(got) != drawn(keys) {
		t.Errorf("after the keys the pointer's light is still on:\n%s\nwant:\n%s", drawn(got), drawn(keys))
	}
	if lit := motion(got, x, y); drawn(lit) == drawn(got) {
		t.Errorf("a move of the pointer after the keys lights nothing:\n%s", drawn(lit))
	}
}

// Moving the pointer within one row redraws nothing that differs.
func TestThePointerMovingWithinARowChangesNothing(t *testing.T) {
	_, _, c, projects := world(t, 3)
	m := resize(refreshed(t, c, projects, emptyState(t)), 120, 20)
	_, mc := margins(m)

	m = motion(m, mc+6, rowTop(m)+2)
	before := drawn(m)
	if m = motion(m, mc+9, rowTop(m)+2); drawn(m) != before {
		t.Error("the surface changed with the pointer still on the same row")
	}
}

// The new-project screen stands over the list: a double click where the rows
// were moves no selection behind it, and runs nothing.
func TestAClickOnTheNewProjectScreenReachesNoRow(t *testing.T) {
	_, _, c, projects := world(t, 3)
	m := resize(refreshed(t, c, projects, emptyState(t)), 120, 20)
	_, mc := margins(m)
	was := selectedRow(t, m)

	m, _ = press(m, "alt+n")
	m = clickAt(m, mc+6, rowTop(m)+2)
	m = clickAt(m, mc+6, rowTop(m)+2)
	if head := barLine(m); !strings.Contains(head, "Add a project") {
		t.Fatalf("top line = %q after a double click, want the new-project screen", head)
	}
	m, _ = press(m, "esc")
	if now := selectedRow(t, m); now != was {
		t.Errorf("selected %q after clicks on the new-project screen, want %q", now, was)
	}
}

// The version stands at the right end of the bar, dim: it says which revier
// this is, and nothing else on the screen is about the installation.
func TestTheBarCarriesTheVersionAtItsRightEdge(t *testing.T) {
	inColour(t)

	_, _, c, projects := world(t, 2)
	m := resize(refreshed(t, c, projects, emptyState(t)), 160, 20)

	bar := barLine(m)
	dim := theme.Default().Help.Render(build.Version)
	at := strings.Index(bar, dim)
	switch {
	case at < 0:
		t.Errorf("bar = %q, want the version on it as %q", bar, dim)
	case at < strings.LastIndex(bar, "alt+h"):
		t.Errorf("bar = %q, want the version right of the last button", bar)
	}
	// The rule under the bar runs the width of the surface, so a bar as wide
	// as the rule is a bar whose last column is the version's last column.
	if got, want := lipgloss.Width(bar), lipgloss.Width(lines(m)[1]); got != want {
		t.Errorf("bar is %d columns wide, want %d: the version is not at the right edge", got, want)
	}
}

// A terminal of 130 columns holds every button and the version, with no
// burger. The shutdown's button is the sessions screen's, so the surface's
// bar has none.
func TestThe130ColumnBarHoldsEveryButton(t *testing.T) {
	_, _, c, projects := world(t, 2)
	bar := barLine(resize(refreshed(t, c, projects, emptyState(t)), 130, 38))
	if strings.Contains(bar, "≡") || !strings.Contains(bar, "help h") || !strings.HasSuffix(bar, build.Version) || strings.Contains(bar, "shut down") {
		t.Errorf("bar = %q, want every button, no burger, no shutdown, and the version", bar)
	}
}

// The footer says the keys the screen has and leaves out what the query line
// says, that typing filters; quit is the last of them, since a narrow footer
// cuts its end and every terminal program quits on ctrl+c. The tag filter has
// a key of its own, which its button names.
func TestTheFooterEndsInQuitAndLeavesTheFilterToTheQuery(t *testing.T) {
	_, _, c, projects := world(t, 2)
	m := resize(refreshed(t, c, projects, emptyState(t)), 300, 38)
	agents, _ := press(m, "alt+space")
	for _, f := range []string{footer(m), footer(agents)} {
		if strings.Contains(f, "type") || !strings.HasSuffix(f, "ctrl+c quit") {
			t.Errorf("footer = %q, want no typing key and quit last", f)
		}
	}
	if q, f := query(m), footer(m); !strings.Contains(q, "filter alt+f") || strings.Contains(f, "alt+f") {
		t.Errorf("query line = %q, footer = %q, want the filter key on its button alone", q, f)
	}
	// A footer too narrow for its keys cuts before the last one, and says so.
	if f := footer(resize(m, 60, 20)); !strings.HasSuffix(f, "ctrl+c quit") || !strings.Contains(f, "…") {
		t.Errorf("narrow footer = %q, want a cut marked and quit last", f)
	}
}

// A terminal with no room for both drops the version. The buttons are what
// the line is for, and they do not move for it.
func TestANarrowBarDropsTheVersion(t *testing.T) {
	inColour(t)

	_, _, c, projects := world(t, 2)
	m := refreshed(t, c, projects, emptyState(t))
	wide := resize(m, 160, 20)
	// The buttons that fit in 52 columns, and the burger after them, end
	// three columns short of the edge: less than the version and its air.
	narrow := resize(m, 52, 20)
	dim := theme.Default().Help.Render(build.Version)

	if !strings.Contains(barLine(wide), dim) {
		t.Fatalf("the wide bar %q has no version to drop", barLine(wide))
	}
	if strings.Contains(barLine(narrow), dim) {
		t.Errorf("narrow bar = %q, want no version on it", barLine(narrow))
	}
}

// Two columns of air, or nothing: a version against what stands left of it
// would read as part of it. A dialog puts its title there and the version
// keeps its place, so the title is also what the boundary is measured
// against: the longest version that fits beside it, and one column more.
func TestTheVersionGivesWayBeforeItTouchesTheTitle(t *testing.T) {
	was := build.Version
	t.Cleanup(func() { build.Version = was })

	_, _, c, projects := world(t, 2)
	m := resize(refreshed(t, c, projects, emptyState(t)), 120, 20)
	m, _ = press(m, "alt+q")

	build.Version = strings.Repeat("x", 200)
	room := lipgloss.Width(lines(m)[1]) - lipgloss.Width(barLine(m))

	build.Version = strings.Repeat("x", room-2)
	if bar := barLine(m); !strings.Contains(bar, build.Version) {
		t.Errorf("bar = %q, want the %d columns that leave two of air", bar, room-2)
	}
	build.Version = strings.Repeat("x", room-1)
	if bar := barLine(m); strings.Contains(bar, build.Version) {
		t.Errorf("bar = %q, want no version where one column of air is all there is", bar)
	}
}

// A page turned on one list or screen is not a page of the next: the agent
// list and a screen opened by its key start on their first page, and Esc
// there does what it does on the first page.
func TestAnotherListOrScreenStartsOnTheFirstPageOfItsBar(t *testing.T) {
	_, _, c, projects := world(t, 2)
	turned := func() tui.Model {
		m := resize(refreshed(t, c, projects, emptyState(t)), 80, 20)
		mr, _ := margins(m)
		first := barLine(m)
		m = clickAt(m, column(first, "≡"), mr)
		if barLine(m) == first {
			t.Fatal("the burger did not turn the bar")
		}
		return m
	}
	agentsFirst := barLine(switched(resize(refreshed(t, c, projects, emptyState(t)), 80, 20)))

	m := switched(turned())
	if bar := barLine(m); bar != agentsFirst {
		t.Errorf("bar = %q on the agent list, want its first page %q", bar, agentsFirst)
	}
	if _, cmd := press(m, "esc"); cmd == nil {
		t.Error("esc on the agent list's first page did not leave")
	}

	m, _ = press(turned(), "alt+h")
	m, _ = press(m, "esc")
	if bar := barLine(m); !strings.Contains(bar, "new n") {
		t.Errorf("bar = %q after the help screen, want the first page", bar)
	}
}

// The second click of a double click lands on the bar the first one put under
// the pointer, and runs nothing there: on "sessions" it asked to shut down
// every project, and on "agents" it went back to the projects.
func TestADoubleClickOnTheBarRunsOneButton(t *testing.T) {
	_, _, c, projects := world(t, 2)
	probeOf(c).State.Status = revier.StatusIdle
	for button, want := range map[string]string{"sessions s": "Sessions", "agents space": "projects space"} {
		t.Run(button, func(t *testing.T) {
			m, now := clocked(resize(refreshed(t, c, projects, emptyState(t)), 120, 36))
			mr, _ := margins(m)
			x := column(barLine(m), button) + 1
			for click := range 3 {
				m = clickAt(m, x, mr)
				if bar := barLine(m); !strings.Contains(bar, want) {
					t.Fatalf("top line = %q after click %d, want %q on it", bar, click+1, want)
				}
				*now = now.Add(300 * time.Millisecond)
			}
		})
	}
}

// Two clicks a second apart are two choices: the shutdown's button works on
// the screen a click opened.
func TestASlowSecondClickOnTheBarRunsItsButton(t *testing.T) {
	_, _, c, projects := world(t, 2)
	m, now := clocked(resize(refreshed(t, c, projects, emptyState(t)), 120, 36))
	mr, _ := margins(m)
	m = clickAt(m, column(barLine(m), "sessions s"), mr)
	*now = now.Add(time.Second)
	m = clickAt(m, column(barLine(m), "shut down"), mr)
	if s := screen(m); !strings.Contains(s, "Shut down every project?") {
		t.Errorf("screen after the second click:\n%s\nwant the shutdown's confirm", s)
	}
}

// On a narrow terminal each page of the bar puts other buttons under the
// pointer, and a button of a later page sets the bar back to its first: the
// second click of a double click still runs nothing. The fold button alone
// takes fast clicks, and turns a page with each.
func TestADoubleClickRunsOneButtonOnEveryPageOfTheBar(t *testing.T) {
	_, _, c, projects := world(t, 2)
	probeOf(c).State.Status = revier.StatusIdle
	builtin := core.PrepareProject(revier.Project{Name: config.Assistant, Path: "/a", Targets: []revier.Target{
		{Name: "home", Home: true, Runtime: &revier.Realization{Name: string(config.Assistant), Launch: []string{"x"}, Match: revier.Match{Title: "^assistant$"}}}}})
	narrow := func() (tui.Model, *time.Time) {
		return clocked(resize(refreshed(t, c, projects, emptyState(t)).WithAssistant(builtin), 60, 30))
	}
	first, _ := narrow()
	mr, _ := margins(first)
	fold := column(barLine(first), "≡")
	if fold < 0 {
		t.Fatalf("bar = %q, want the fold button", barLine(first))
	}
	tried := 0
	turned, now := narrow()
	for page := 0; page == 0 || barLine(turned) != barLine(first); page++ {
		for _, button := range strings.Split(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(barLine(turned)), "≡")), "·") {
			name := strings.Fields(strings.TrimPrefix(strings.TrimSpace(button), "alt+"))[0]
			m, now := narrow()
			for range page {
				m = clickAt(m, fold, mr)
				*now = now.Add(time.Second)
			}
			x := column(barLine(m), name)
			once, _ := clickCell(m, x, mr)
			*now = now.Add(100 * time.Millisecond)
			twice, cmd := clickCell(once, x, mr)
			*now = now.Add(100 * time.Millisecond)
			thrice, again := clickCell(twice, x, mr)
			if screen(twice) != screen(once) || screen(thrice) != screen(once) || cmd != nil || again != nil {
				t.Errorf("page %d, %s: after a fast second and third click:\n%s\nwant what the first left:\n%s", page+1, name, screen(thrice), screen(once))
			}
			tried++
		}
		*now = now.Add(100 * time.Millisecond)
		was := barLine(turned)
		if turned = clickAt(turned, fold, mr); barLine(turned) == was {
			t.Fatalf("bar = %q after a fast click on the fold button, want the next page", was)
		}
	}
	if tried != 8 {
		t.Errorf("tried %d buttons, want all 8", tried)
	}
}
