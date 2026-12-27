package tui_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/testenv"
	"github.com/hk9890/revier/internal/tui"
)

// What the new-project screen says Enter does is what Enter does, and its rows
// answer the pointer as the rows of every other screen.

// A config.toml that makes no new project is said as soon as the field holds
// what Enter would take, with the file to repair: no other path or name helps.
// Once it is mended, the same field is taken.
func TestTheNewScreenNamesConfigTomlWhenItMakesNoProject(t *testing.T) {
	testenv.NoTools(t)
	home, agent, _ := strings.Cut(sharedTargets, "\n[[target]]\nname = \"editor\"")
	_, agent, _ = strings.Cut(agent, "\n[[target]]\n")
	agent = "\n[[target]]\n" + agent
	m, file, _ := projectSurfaceOver(t, home, demoProject+"  [target.command]\n  run = [\"x\"]\n"+agent, hosttest.NewRuntime("rt"))
	m = step(resize(m, 100, 30), "alt+n")
	for _, typed := range []string{filepath.Join(t.TempDir(), "zz"), "zz", "https://example.com/owner/zz.git"} {
		m = pathInto(clearField(m), typed)
		for range 2 {
			s := oneLine(m)
			if !strings.Contains(s, `config.toml's target "home" lists the tab "agent", which config.toml does not declare`) ||
				!strings.Contains(s, "Enter writes nothing until config.toml changes") {
				t.Errorf("%s: the screen does not name config.toml:\n%s", typed, screen(m))
			}
			m, _ = press(m, "enter")
		}
		if f := footer(m); strings.Contains(f, "enter") {
			t.Errorf("%s: footer = %q, want no enter", typed, f)
		}
	}
	root := filepath.Dir(filepath.Dir(file))
	m = typeInto(rewritten(t, m, root, home+agent), "x")
	if s := oneLine(m); strings.Contains(s, "writes nothing") || !strings.Contains(footer(m), "enter") {
		t.Errorf("the screen still refuses once config.toml is mended:\n%s", screen(m))
	}
}

// The screen promises a file only where Enter writes one: a path that is no
// full path, that is a file or whose name is no project name is refused before
// Enter, with the reason, and Enter changes nothing.
func TestTheNewScreenPromisesOnlyWhatEnterDoes(t *testing.T) {
	file := filepath.Join(t.TempDir(), "passwd")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	for typed, reason := range map[string]string{
		"~root/x":     "~root/x is not a full path",
		file:          "passwd is not a folder",
		file + "/sub": "not a directory",
		"/":           `project name "/" contains`,
	} {
		m := pathInto(newScreen(t, 1, 100), typed)
		if s := oneLine(m); !strings.Contains(s, reason) || !strings.Contains(s, "Enter writes nothing until the field changes") {
			t.Errorf("%s: the screen does not refuse it with %q:\n%s", typed, reason, screen(m))
		}
		if f := footer(m); strings.Contains(f, "enter") {
			t.Errorf("%s: footer = %q, want no enter", typed, f)
		}
		before := screen(m)
		if m, _ = press(m, "enter"); screen(m) != before {
			t.Errorf("%s: the screen after Enter:\n%s\nwant it as it was:\n%s", typed, screen(m), before)
		}
	}
	for _, typed := range []string{t.TempDir(), filepath.Join(t.TempDir(), "new")} {
		m := pathInto(newScreen(t, 1, 100), typed)
		if s := screen(m); !strings.Contains(s, "Enter adds the project") || strings.Contains(s, "nothing") || !strings.Contains(footer(m), "enter") {
			t.Errorf("%s: the screen does not promise its file:\n%s", typed, s)
		}
	}
}

// newScreenAt is the new-project screen of a width by height terminal over one
// project at each of paths, with typed in the field.
func newScreenAt(t *testing.T, typed string, width, height int, paths ...string) tui.Model {
	t.Helper()
	t.Setenv("REVIER_CONFIG_HOME", t.TempDir())
	testenv.NoTools(t)
	_, _, c, projects := world(t, len(paths))
	for i := range projects {
		projects[i].Path = paths[i]
	}
	inFiles(projects)
	m := resize(refreshed(t, c, projects, emptyState(t)), width, height)
	return pathInto(step(m, "alt+n"), typed)
}

// folderStep is that screen on its folder step for name, with a project in
// each of parents.
func folderStep(t *testing.T, name string, width, height int, parents ...string) tui.Model {
	t.Helper()
	paths := make([]string, len(parents))
	for i, parent := range parents {
		paths[i] = filepath.Join(parent, fmt.Sprintf("project-%02d", i))
	}
	return step(newScreenAt(t, name, width, height, paths...), "enter")
}

// folderRows is the rows of the folder step: what stands between the blank
// line under its text and the one after them.
func folderRows(m tui.Model) []string {
	var out []string
	_, listed, _ := strings.Cut(strings.Join(rows(m), "\n"), "\n\n")
	for _, line := range strings.Split(listed, "\n") {
		if line == "" {
			break
		}
		out = append(out, strings.TrimLeft(line, " ▌"))
	}
	return out
}

// The rows of the folder step differ in the folder chosen, so a name too long
// for them is cut and not the folder: no two rows read the same, also where the
// folders are too long themselves. A row that fits is whole.
func TestTheFolderRowsShowWhereEachGoes(t *testing.T) {
	name := "some-repository-" + strings.Repeat("name-", 6) + "end!"
	for _, parents := range [][]string{
		{"/srv/work/dev", "/srv/work/other"},
		{"/srv/a-long-folder-for-work/dev-and-more-things/checkouts", "/srv/a-long-folder-for-home/dev-and-more-things/checkouts"},
	} {
		for _, width := range []int{40, 60, 80} {
			m := folderStep(t, name, width, 40, parents...)
			got := folderRows(m)
			seen := map[string]bool{}
			for _, row := range got {
				seen[row] = true
				if !strings.Contains(row, "/some-re") {
					t.Errorf("at %d, row %q does not say what goes in the folder", width, row)
				}
			}
			if len(got) != 3 || len(seen) != 3 {
				t.Errorf("at %d, rows = %q, want one for each folder, all different:\n%s", width, got, screen(m))
			}
			fits(t, m, width)
		}
	}
	got := folderRows(folderStep(t, name, 60, 40, "/srv/work/dev", "/srv/work/other"))
	if len(got) != 3 || !strings.HasPrefix(got[0], "/srv/work/dev/some-") || !strings.HasPrefix(got[1], "/srv/work/other/some-") {
		t.Errorf("rows = %q, want each folder whole", got)
	}
	got = folderRows(folderStep(t, name, 120, 40, "/srv/work/dev", "/srv/work/other"))
	if len(got) != 3 || got[0] != "/srv/work/dev/"+name || got[1] != "/srv/work/other/"+name || got[2] != "~/"+name {
		t.Errorf("rows = %q, want each path whole where it fits", got)
	}
}

// The rows of the folder step take the pointer as the rows of every screen do:
// a click puts the cursor on one, a double click runs Enter on it, and the
// wheel moves the choice.
func TestTheFolderStepTakesThePointer(t *testing.T) {
	first, second := t.TempDir(), t.TempDir()
	m, hand := clocked(folderStep(t, "fresh", 140, 30, first, second))
	x, y := cellOf(t, m, second+"/fresh")
	m = clickAt(m, x, y)
	if line := cursorOn(m); !strings.Contains(line, second+"/fresh") {
		t.Fatalf("cursor on %q after a click on the second folder", line)
	}
	m = wheel(m, 5, tea.MouseWheelUp)
	if line := cursorOn(m); !strings.Contains(line, first+"/fresh") {
		t.Errorf("cursor on %q after a turn of the wheel up, want the first folder", line)
	}
	m = wheel(m, 5, tea.MouseWheelDown)
	if line := cursorOn(m); !strings.Contains(line, second+"/fresh") {
		t.Errorf("cursor on %q after a turn of the wheel down, want the second folder", line)
	}
	*hand = hand.Add(time.Second)
	m = clickAt(clickAt(m, x, y), x, y)
	if info, err := os.Stat(filepath.Join(second, "fresh")); err != nil || !info.IsDir() {
		t.Errorf("a double click does not make the project in its folder: %v\n%s", err, screen(m))
	}
}

// A folder listed under a full path takes the pointer too, and the text over
// the rows follows it. The rows stand still under the second click, also when
// the first one changes how long that text is, and in a list the wheel
// scrolled.
func TestAListedFolderTakesThePointer(t *testing.T) {
	base := t.TempDir()
	for i := range 30 {
		if err := os.Mkdir(filepath.Join(base, fmt.Sprintf("folder-%02d", i)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	added := func(m tui.Model, name string) bool {
		return !strings.Contains(barLine(m), "Add a project") && strings.Contains(selectedRow(t, m), name)
	}
	// The folder typed is a project already, which is refused in fewer lines
	// than a file is promised in.
	m := newScreenAt(t, base+"/", 100, 20, base)
	x, y := cellOf(t, m, "folder-03")
	m = clickAt(m, x, y)
	if s := screen(m); !strings.Contains(cursorOn(m), "folder-03") || !strings.Contains(s, "folder-03.toml") {
		t.Fatalf("a click does not choose the folder under it:\n%s", s)
	}
	if m = clickAt(m, x, y); !added(m, "folder-03") {
		t.Errorf("a double click does not add the folder under it:\n%s", screen(m))
	}

	m = newScreenAt(t, base+"/", 100, 20, "/p/other")
	for range 40 {
		m = wheel(m, 5, tea.MouseWheelDown)
	}
	if !strings.Contains(cursorOn(m), "folder-29") {
		t.Fatalf("the wheel does not reach the last folder:\n%s", screen(m))
	}
	x, y = cellOf(t, m, "folder-24")
	if m = clickAt(clickAt(m, x, y), x, y); !added(m, "folder-24") {
		t.Errorf("a double click in a scrolled list does not add the folder under it:\n%s", screen(m))
	}
}

// A step with no folder to choose says that more is below only while a line of
// its text is, and never over the last one.
func TestTheNewScreensTextSaysMoreOnlyOverText(t *testing.T) {
	for name, open := range map[string]func(h int) tui.Model{
		"nothing typed": func(h int) tui.Model { return resize(newScreen(t, 1, 80), 80, h) },
		"a name":        func(h int) tui.Model { return resize(typeInto(newScreen(t, 1, 80), "newthing"), 80, h) },
		"the question": func(h int) tui.Model {
			return resize(step(pathInto(newScreen(t, 1, 80), filepath.Join(t.TempDir(), "absent")), "enter"), 80, h)
		},
	} {
		last := ""
		tall := rows(open(40))
		for _, line := range tall[:len(tall)-1] {
			if line = strings.TrimSpace(line); line != "" {
				last = line
			}
		}
		// The root of the configuration is another in each model, and its path
		// can wrap: the end of the last line is the same.
		last = last[max(0, len(last)-9):]
		for h := 7; h < 16; h++ {
			m := open(h)
			if shown := strings.Contains(screen(m), last); shown == saysMore(m) {
				t.Errorf("%s at height %d: the last line %q shows = %v, and more is said to be below = %v:\n%s", name, h, last, shown, saysMore(m), screen(m))
			}
		}
	}
}

// A terminal too narrow for a value beside its label has it under the label,
// whole.
func TestTheNewScreenSaysWhatItWritesOnANarrowTerminal(t *testing.T) {
	for _, width := range []int{13, 15, 16, 17, 20, 27, 28, 40} {
		m := resize(typeInto(newScreen(t, 1, 80), "newthing"), width, 60)
		s := strings.Join(strings.Fields(screen(m)), "")
		for _, want := range []string{"File", "newthing.toml", "Targets", "anagent,ashellandaneditor"} {
			if !strings.Contains(s, want) {
				t.Errorf("at %d the screen does not say %q:\n%s", width, want, screen(m))
			}
		}
		fits(t, m, width)
	}
}

// The folder step promises the project only on a folder that Enter takes. On any
// other it gives the reason in place of the promise, with no enter in the
// footer, and Enter writes no file. The promise follows the choice, and the rows
// stand still under it, so a double click runs the row it lands on.
func TestTheFolderStepPromisesOnlyWhatEnterWrites(t *testing.T) {
	testenv.NoTools(t)
	const web = "\n[[target]]\nname = \"web\"\n  [target.command]\n  run = [\"repo-web\", \"{{.GitURL}}\"]\n"
	for name, tc := range map[string]struct {
		typed, shared, reason string
		// or is what else can change so that Enter takes the folder.
		or string
		// refuse makes Enter refuse what is typed in the folder refused.
		refuse func(t *testing.T, refused string)
		// taken is typed in place of what Enter refuses in every folder.
		taken string
	}{
		"a folder that is another project": {
			typed: "demo-folder", reason: `demo-folder is already project "demo"`,
			refuse: func(t *testing.T, refused string) {
				if err := os.Mkdir(filepath.Join(refused, "demo-folder"), 0o755); err != nil {
					t.Fatal(err)
				}
			},
		},
		"a plain file": {
			typed: "afile", reason: "afile is not a folder",
			refuse: func(t *testing.T, refused string) {
				if err := os.WriteFile(filepath.Join(refused, "afile"), nil, 0o644); err != nil {
					t.Fatal(err)
				}
			},
		},
		"a path that cannot be read": {
			typed: strings.Repeat("n", 300), reason: "file name too long", taken: "short",
			refuse: func(*testing.T, string) {},
		},
		"a shared target that needs the git URL": {
			typed: "fresh", shared: web, reason: "{{.GitURL}}", or: " or config.toml", taken: "https://example.com/owner/fresh.git",
			refuse: func(*testing.T, string) {},
		},
	} {
		t.Run(name, func(t *testing.T) {
			refused, good := t.TempDir(), t.TempDir()
			t.Setenv("HOME", good)
			tc.refuse(t, refused)
			demo := strings.Replace(demoProject, "/tmp/demo", filepath.Join(refused, "demo-folder"), 1)
			m, file, _ := projectSurfaceOver(t, sharedTargets+tc.shared, demo, hosttest.NewRuntime("rt"))
			projectFiles := func() int {
				files, err := os.ReadDir(filepath.Dir(file))
				if err != nil {
					t.Fatal(err)
				}
				return len(files)
			}
			was := projectFiles()
			promises := func(m tui.Model, want bool) {
				t.Helper()
				s := oneLine(m)
				if got := strings.Contains(s, "the folder chosen below"); got != want {
					t.Errorf("the body promises the project = %v, want %v:\n%s", got, want, screen(m))
				}
				if got := strings.Contains(s, "Enter writes nothing until the folder or the field"+tc.or+" changes") && strings.Contains(s, tc.reason); got == want {
					t.Errorf("the body gives the reason %q = %v, want %v:\n%s", tc.reason, got, !want, screen(m))
				}
				if got := strings.Contains(footer(m), "enter"); got != want {
					t.Errorf("footer = %q, want enter in it: %v", footer(m), want)
				}
			}
			m = step(resize(m, 200, 30), "alt+n")
			m = step(pathInto(m, tc.typed), "enter")
			if !strings.Contains(cursorOn(m), refused) {
				t.Fatalf("cursor on %q, want the folder %s first:\n%s", cursorOn(m), refused, screen(m))
			}
			promises(m, false)
			if m = step(m, "enter"); projectFiles() != was {
				t.Fatalf("Enter writes a project on a folder it refuses:\n%s", screen(m))
			}
			promises(m, false)
			if !strings.Contains(footer(m), "choose") {
				t.Errorf("footer = %q after Enter on a refused folder, want its keys: the body gives the reason", footer(m))
			}
			if tc.taken != "" {
				promises(step(m, "down"), false)
				m = step(pathInto(clearField(step(m, "esc")), tc.taken), "enter")
			} else {
				_, y := cellOf(t, m, "~/"+tc.typed)
				m = step(m, "down")
				promises(m, true)
				if _, got := cellOf(t, m, "~/"+tc.typed); got != y {
					t.Errorf("the rows move from line %d to %d with the choice:\n%s", y, got, screen(m))
				}
				m = step(m, "up")
				promises(m, false)
				m = step(m, "down")
			}
			promises(m, true)
			if m, _ = press(m, "enter"); projectFiles() != was+1 {
				t.Errorf("Enter writes no project where the screen promises it:\n%s", screen(m))
			}
		})
	}
}

// Folders under the last line in view are said there, until the last folder is
// in view, and the folder chosen is never under that mark: down the list, back
// up, and after a resize. A double click still takes the row it lands on.
func TestTheFoldersBelowTheLastLineAreSaid(t *testing.T) {
	base := t.TempDir()
	for i := range 26 {
		if err := os.Mkdir(filepath.Join(base, fmt.Sprintf("folder-%02d", i)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	m := newScreenAt(t, base+"/", 60, 20, "/p/other")
	if !saysMore(m) {
		t.Fatalf("the screen does not say that more folders are below:\n%s", screen(m))
	}
	chosen := func(m tui.Model, i int) {
		t.Helper()
		if name := fmt.Sprintf("folder-%02d", i); !strings.Contains(cursorOn(m), name) {
			t.Errorf("the cursor is on %q, want %s in view:\n%s", cursorOn(m), name, screen(m))
		}
	}
	for i := range 26 {
		m, _ = press(m, "down")
		chosen(m, i)
		if more := !strings.Contains(screen(m), "folder-25"); saysMore(m) != more {
			t.Errorf("on folder %d the screen says more = %v, want %v:\n%s", i, !more, more, screen(m))
		}
	}
	for i := 24; i >= 0; i-- {
		m, _ = press(m, "up")
		chosen(m, i)
	}
	if !saysMore(m) {
		t.Errorf("back on the first folder the mark is gone:\n%s", screen(m))
	}
	for range 11 {
		m, _ = press(m, "down")
	}
	for _, h := range []int{12, 9, 20, 50} {
		m = resize(m, 60, h)
		chosen(m, 11)
	}
	if saysMore(m) {
		t.Errorf("the screen says more with every folder in view:\n%s", screen(m))
	}
	m = resize(m, 60, 20)
	all := lines(m)
	last := strings.TrimSpace(strings.Trim(all[len(all)-3], " ▌"))
	x, y := cellOf(t, m, last)
	m = clickAt(m, x, y)
	if !strings.Contains(cursorOn(m), last) {
		t.Fatalf("a click on the row over the mark chose %q, want %q", cursorOn(m), last)
	}
	if m = clickAt(m, x, y); strings.Contains(barLine(m), "Add a project") || !strings.Contains(selectedRow(t, m), filepath.Base(last)) {
		t.Errorf("a double click on the row over the mark does not add %s:\n%s", last, screen(m))
	}
}

// The text over the rows, which says what Enter writes, comes back with the
// first row and with a key typed.
func TestTheTextOverTheFoldersComesBack(t *testing.T) {
	base := t.TempDir()
	for i := range 30 {
		if err := os.Mkdir(filepath.Join(base, fmt.Sprintf("folder-%02d", i)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	m := downs(newScreenAt(t, base+"/", 100, 20, "/p/other"), 30)
	if strings.Contains(screen(m), " File ") {
		t.Fatalf("the rows do not scroll at this size:\n%s", screen(m))
	}
	typed := typeInto(m, "folder")
	for range 30 {
		m, _ = press(m, "up")
	}
	for name, m := range map[string]tui.Model{"a key typed": typed, "up to the first row": m} {
		if !strings.Contains(screen(m), " File ") {
			t.Errorf("%s does not bring the text over the rows back:\n%s", name, screen(m))
		}
	}
}

// A shared target that needs the project's git URL refuses, before Enter, only a
// folder that is to be created: it has no URL, and a clone has. A folder that is
// there can have an origin, which Enter reads.
func TestTheNewScreenRefusesForTheURLOnlyWhatHasNone(t *testing.T) {
	testenv.NoTools(t)
	const web = "\n[[target]]\nname = \"web\"\n  [target.command]\n  run = [\"repo-web\", \"{{.GitURL}}\"]\n"
	m, _, _ := projectSurfaceOver(t, sharedTargets+web, demoProject, hosttest.NewRuntime("rt"))
	m = step(resize(m, 100, 30), "alt+n")
	for typed, refused := range map[string]bool{
		"https://example.com/owner/zz.git":   false,
		t.TempDir():                          false,
		filepath.Join(t.TempDir(), "absent"): true,
	} {
		m = pathInto(clearField(m), typed)
		s := oneLine(m)
		if got := strings.Contains(s, "Enter writes nothing until the field or config.toml changes") && strings.Contains(s, "{{.GitURL}}"); got != refused {
			t.Errorf("%s: refused = %v, want %v:\n%s", typed, got, refused, screen(m))
		}
		if got := !strings.Contains(footer(m), "enter"); got != refused {
			t.Errorf("%s: footer = %q, want enter left out: %v", typed, footer(m), refused)
		}
	}
}

// The rows stand still under a double click also where a choice is refused in
// more lines than a file is promised in, and the other way round.
func TestARefusalOfManyLinesMovesNoFolder(t *testing.T) {
	base := filepath.Join(t.TempDir(), "a-folder-to-make-the-path-long", "and-one-more-to-wrap-it", "checkouts")
	for _, name := range []string{"foo-a", "foo-b", "foo-c"} {
		if err := os.MkdirAll(filepath.Join(base, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, width := range []int{40, 56, 60, 64, 80, 120} {
		for name, taken := range map[string]string{"the folder typed": base, "a folder listed": filepath.Join(base, "foo-b")} {
			m := newScreenAt(t, base+"/", width, 40, taken)
			// The last line that names it is its row: the text over the rows can
			// name it too.
			line := func() int {
				at := -1
				for i, line := range lines(m) {
					if strings.Contains(line, "foo-c") {
						at = i
					}
				}
				return at
			}
			want := line()
			for range 3 {
				m, _ = press(m, "down")
				if got := line(); got != want {
					t.Errorf("at %d with %s taken, foo-c is on line %d, want %d:\n%s", width, name, got, want, screen(m))
				}
			}
		}
	}
}

// The wheel and ↑ go back over the first folder to the path typed, which Enter
// then adds, and the footer has enter on each folder that Enter adds.
func TestTheChoiceGoesBackToThePathTyped(t *testing.T) {
	base := t.TempDir()
	for _, name := range []string{"one", "two"} {
		if err := os.Mkdir(filepath.Join(base, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	m := newScreenAt(t, base+"/", 100, 30, filepath.Join(base, "one"))
	m = wheel(m, 5, tea.MouseWheelDown)
	m, _ = press(m, "enter")
	if f := footer(m); strings.Contains(f, "enter") {
		t.Fatalf("footer = %q, want no enter on a folder that is a project", f)
	}
	m = wheel(m, 5, tea.MouseWheelDown)
	if f := footer(m); !strings.Contains(f, "enter add the project") {
		t.Errorf("footer = %q after the wheel, want the keys of the folder now chosen", f)
	}
	for range 2 {
		m = wheel(m, 5, tea.MouseWheelUp)
	}
	if s := screen(m); cursorOn(m) != "" || !strings.Contains(s, filepath.Base(base)+".toml") {
		t.Errorf("the choice does not go back to the path typed:\n%s", s)
	}
}

// Enter reads config.toml as it is now, so a file mended while the terminal said
// nothing of the focus is taken at once.
func TestEnterOnTheNewScreenReadsConfigTomlAgain(t *testing.T) {
	testenv.NoTools(t)
	broken, _, _ := strings.Cut(sharedTargets, "\n[[target]]\nname = \"editor\"")
	m, file, _ := projectSurfaceOver(t, broken, demoProject, hosttest.NewRuntime("rt"))
	dir := filepath.Join(t.TempDir(), "zz")
	m = pathInto(step(resize(m, 100, 30), "alt+n"), dir)
	if s := oneLine(m); !strings.Contains(s, "until config.toml changes") {
		t.Fatalf("the screen does not refuse:\n%s", screen(m))
	}
	if err := os.WriteFile(filepath.Join(filepath.Dir(filepath.Dir(file)), "config.toml"), []byte(sharedTargets), 0o644); err != nil {
		t.Fatal(err)
	}
	if m = step(m, "enter"); !strings.Contains(screen(m), "This folder is not there") {
		t.Errorf("Enter does not take the path once config.toml is mended:\n%s", screen(m))
	}
	m, _ = press(m, "esc")
	if s := oneLine(m); strings.Contains(s, "writes nothing") || !strings.Contains(s, "home, editor, agent") {
		t.Errorf("the screen still speaks of config.toml as it was:\n%s", screen(m))
	}
}

// A press that changes nothing in the field, as ctrl+v with nothing to paste,
// keeps the folder chosen under it.
func TestAPressThatTypesNothingKeepsTheChoice(t *testing.T) {
	base := t.TempDir()
	if err := os.Mkdir(filepath.Join(base, "one"), 0o755); err != nil {
		t.Fatal(err)
	}
	m := downs(newScreenAt(t, base+"/", 100, 30, "/p/other"), 1)
	m, _ = send(m, tea.KeyPressMsg{Code: 'v', Mod: tea.ModCtrl})
	if line := cursorOn(m); !strings.Contains(line, "/one") {
		t.Errorf("the choice after ctrl+v = %q, want the folder chosen before", line)
	}
}

// The rows stand still too where the path typed is refused for itself and every
// folder under it for config.toml.
func TestAConfigTomlRefusalMovesNoFolder(t *testing.T) {
	base := t.TempDir()
	if err := os.Mkdir(filepath.Join(base, "one"), 0o755); err != nil {
		t.Fatal(err)
	}
	testenv.NoTools(t)
	broken, _, _ := strings.Cut(sharedTargets, "\n[[target]]\nname = \"editor\"")
	broken += "\n[[target]]\nname = \"agent\"\nkey = 5\n"
	m, _, _ := projectSurfaceOver(t, broken, strings.Replace(demoProject, "/tmp/demo", base, 1), hosttest.NewRuntime("rt"))
	for _, width := range []int{60, 80, 100} {
		m := pathInto(step(resize(m, width, 30), "alt+n"), base+"/")
		_, want := cellOf(t, m, "/one")
		m, _ = press(m, "down")
		if _, got := cellOf(t, m, "/one"); got != want {
			t.Errorf("at %d the folder moves from line %d to %d:\n%s", width, want, got, screen(m))
		}
	}
}

// Enter that finds config.toml changed takes the change into the surface also
// where it adds the project at once, and where only an [[agent]] changed.
func TestEnterTakesEveryChangeOfConfigToml(t *testing.T) {
	testenv.NoTools(t)
	const late = "\n[[target]]\nname = \"late\"\n  [target.command]\n  run = [\"x\"]\n"
	m, file, _ := projectSurface(t, demoProject, hosttest.NewRuntime("rt"))
	cfg := filepath.Join(filepath.Dir(filepath.Dir(file)), "config.toml")
	if err := os.WriteFile(cfg, []byte(sharedTargets+late), 0o644); err != nil {
		t.Fatal(err)
	}
	m = step(pathInto(step(m, "alt+n"), t.TempDir()), "enter")
	if strings.Contains(barLine(m), "Add a project") {
		t.Fatalf("the folder is not added:\n%s", screen(m))
	}
	if m, _ = press(m, "alt+c"); !strings.Contains(screen(m), "late") {
		t.Errorf("the config screen does not have the new target:\n%s", screen(m))
	}

	reviewed := strings.Replace(sharedTargets, "command = [\"claude\"]", "agent = \"review\"", 1)
	m, file, _ = projectSurfaceOver(t, reviewed, demoProject, hosttest.NewRuntime("rt"))
	cfg = filepath.Join(filepath.Dir(filepath.Dir(file)), "config.toml")
	m = pathInto(step(m, "alt+n"), filepath.Join(t.TempDir(), "zz"))
	if !strings.Contains(oneLine(m), "until config.toml changes") {
		t.Fatalf("the screen takes a panel of an agent nobody declares:\n%s", screen(m))
	}
	if err := os.WriteFile(cfg, []byte(reviewed+"\n[[agent]]\nname = \"review\"\ncommand = [\"claude\"]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m, _ = press(step(m, "enter"), "esc")
	if s := oneLine(m); strings.Contains(s, "writes nothing") {
		t.Errorf("the screen still refuses once the agent is declared:\n%s", screen(m))
	}
}

// A folder that has the name already takes room for its note on its own row
// alone: the other rows keep as much of their folder as with no such row.
func TestOneRowsNoteCutsNoOtherFolder(t *testing.T) {
	long := filepath.Join(t.TempDir(), "one/two/three/four/five/six/seven/eight/nine/ten/checkouts")
	const name = "a-project-of-twenty-c"
	other := t.TempDir()
	row := func() string {
		for _, r := range folderRows(folderStep(t, name, 90, 40, long, other)) {
			if strings.Contains(r, "checkouts") {
				return r
			}
		}
		return ""
	}
	before := row()
	if err := os.Mkdir(filepath.Join(other, name), 0o755); err != nil {
		t.Fatal(err)
	}
	if after := row(); before == "" || after != before {
		t.Errorf("row = %q beside a folder that is there, want %q", after, before)
	}
}

// The screen says why Enter does nothing, so the footer does not say it again:
// it keeps the key that leaves the screen, and the log gets no line. A reason
// scrolled out of view is the footer's.
func TestARefusedNameIsSaidOnce(t *testing.T) {
	t.Setenv("REVIER_CONFIG_HOME", t.TempDir())
	_, _, c, projects := world(t, 1)
	log := testenv.CaptureLog(t)
	m := resize(refreshed(t, c, projects, emptyState(t)), 100, 30)
	m, _ = press(m, "alt+n")
	m, _ = press(m, "enter")
	if f := footer(m); !strings.Contains(f, "give a full path, a name, or a clone URL") {
		t.Errorf("footer = %q on an empty field, want what to give", f)
	}
	logged := log.String()
	m, _ = press(typeInto(m, "my proj"), "enter")
	if n := strings.Count(screen(m), "contains whitespace"); n != 1 {
		t.Errorf("the reason is on the screen %d times, want once:\n%s", n, screen(m))
	}
	if f := footer(m); !strings.Contains(f, "esc back") || !strings.Contains(f, "ctrl+c quit") {
		t.Errorf("footer = %q, want its keys", f)
	}
	if got := log.String(); got != logged {
		t.Errorf("log = %q after the refused name, want nothing new", got)
	}
}

// A reason longer than the body is the footer's too, which leads to the whole of it.
func TestAReasonLongerThanTheBodyIsInTheFooter(t *testing.T) {
	m := newScreenAt(t, "https://github.com/owner/widget/tree/main/widget", 40, 7, "/p/one")
	m, _ = press(m, "enter")
	if f := footer(m); !strings.Contains(f, "clone URL") {
		t.Errorf("footer = %q, want why Enter did nothing", f)
	}
}

func TestAReasonScrolledAwayIsInTheFooter(t *testing.T) {
	t.Setenv("REVIER_CONFIG_HOME", t.TempDir())
	base := t.TempDir()
	for i := range 30 {
		if err := os.Mkdir(filepath.Join(base, fmt.Sprintf("d%02d", i)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	_, _, c, projects := world(t, 1)
	projects[0].Path = filepath.Join(base, "d29")
	m := resize(refreshed(t, c, projects, emptyState(t)), 100, 14)
	m, _ = press(m, "alt+n")
	m = downs(typeInto(m, base+"/"), 30)
	if strings.Contains(screen(m), "already project") {
		t.Fatalf("the reason is in view:\n%s", screen(m))
	}
	m, _ = press(m, "enter")
	if f := footer(m); !strings.Contains(f, "already project") {
		t.Errorf("footer = %q, want why Enter did nothing", f)
	}
	m = wheel(m, 5, tea.MouseWheelUp)
	if f := footer(m); !strings.Contains(f, "enter add the project") {
		t.Errorf("footer = %q after the wheel, want the keys of the folder now chosen", f)
	}
}

// No survey has looked at a project just written: its targets are surveying,
// not absent and not stopped, and a delete or a rename waits. A survey that
// began before the project was written says nothing of it either.
func TestANewProjectIsSurveyingUntilASurveyHoldsIt(t *testing.T) {
	root := t.TempDir()
	t.Setenv("REVIER_CONFIG_HOME", root)
	testenv.NoTools(t)
	dir := filepath.Join(t.TempDir(), "widget")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	_, _, c, projects := world(t, 1)
	m := resize(refreshed(t, c, projects, emptyState(t)), 140, 40)
	stale := m.Survey()
	m, _ = press(m, "alt+n")
	m, _ = press(pathInto(m, dir), "enter")

	unseen := func(when string) {
		t.Helper()
		p := pane(m)
		if strings.Contains(p, "No targets.") || strings.Contains(p, "stopped") || strings.Count(p, "surveying") < 2 {
			t.Errorf("%s: pane =\n%s\nwant its status and its targets surveying", when, p)
		}
		asked, _ := press(m, "alt+delete")
		if f := footer(asked); !strings.Contains(f, "no survey has looked for all of widget yet") {
			t.Errorf("%s: footer = %q after alt+del, want it refused", when, f)
		}
		renamed, _ := press(m, "alt+e")
		renamed, _ = press(renamed, "enter")
		renamed, _ = press(typeInto(clearField(renamed), "gadget"), "enter")
		if f := footer(renamed); !strings.Contains(f, "no survey has looked for all of widget yet") {
			t.Errorf("%s: footer = %q after a rename, want it refused", when, f)
		}
	}
	unseen("at once")
	m = run(m, stale)
	unseen("after a survey from before")

	m = survey(m)
	if p := pane(m); strings.Contains(p, "surveying") || !strings.Contains(p, "stopped") {
		t.Errorf("pane =\n%s\nwant its targets stopped once a survey looked", p)
	}
	m, _ = press(m, "alt+delete")
	if f := footer(m); !strings.Contains(f, "delete widget?") {
		t.Errorf("footer = %q, want the delete asked", f)
	}
}

// A new name is no new project: what the last survey said of it stands.
func TestARenamedProjectIsNotSurveyedAgain(t *testing.T) {
	m, _, _ := projectSurface(t, demoProject, hosttest.NewRuntime("rt"))
	m, _ = press(m, "alt+e")
	m, _ = press(m, "enter")
	m, _ = press(typeInto(clearField(m), "gadget"), "enter")
	m, _ = press(m, "esc")
	if p := pane(m); !strings.Contains(p, "gadget") || strings.Contains(p, "surveying") {
		t.Errorf("pane =\n%s\nwant gadget as the last survey saw it", p)
	}
}

// A survey or a read of the files that began before a rename answers with the old
// name. The new one stays, on its screen too, as the survey before saw it.
func TestARenameStandsOverAnswersFromBeforeIt(t *testing.T) {
	m, _, _ := projectSurface(t, demoProject, hosttest.NewRuntime("rt"))
	m, _ = press(m, "alt+e")
	m, _ = press(m, "enter")
	m = typeInto(clearField(m), "gadget")
	stale := m.Survey()
	m, _ = update(m, tea.BlurMsg{})
	m, read := update(m, tea.FocusMsg{})
	m, _ = press(m, "enter")
	m = run(m, stale)
	m, again := deliver(m, read)
	if s := screen(m); !strings.Contains(s, "Project gadget") || !strings.Contains(s, "gadget.toml") || strings.Contains(s, "is gone") {
		t.Errorf("screen =\n%s\nwant gadget still on its screen", s)
	}
	m = run(m, again)
	m, _ = press(m, "esc")
	if p := pane(m); !strings.Contains(p, "gadget") || strings.Contains(p, "surveying") {
		t.Errorf("pane =\n%s\nwant gadget as the last survey saw it", p)
	}
}

// A survey from before a project was added can hold another one of its name, the
// built-in: it says nothing of the new one.
func TestASurveyOfAnOlderProjectOfTheNameSaysNothingOfTheNewOne(t *testing.T) {
	m, _, _ := projectSurface(t, demoProject, hosttest.NewRuntime("rt"))
	testenv.NoTools(t)
	m = m.WithAssistant(config.Builtin(t.TempDir(), []string{"/bin/revier", "assist", "--exec"}, ""))
	m = survey(m)
	dir := filepath.Join(t.TempDir(), string(config.Assistant))
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	stale := m.Survey()
	m, _ = press(m, "alt+n")
	m, _ = press(pathInto(m, dir), "enter")
	m = run(m, stale)
	if p := pane(m); !strings.Contains(p, "surveying") || strings.Contains(p, "stopped") {
		t.Errorf("pane =\n%s\nwant the new project surveying", p)
	}
	if p := pane(survey(m)); strings.Contains(p, "surveying") {
		t.Errorf("pane =\n%s\nwant the new project surveyed", p)
	}
}

// The project just added is under the cursor on the project list, whatever was up
// before: a query that hides it, the agent list, or rows that no survey has
// answered for, which its answer sorts anew. The next Enter opens it and no other.
func TestAProjectJustAddedIsUnderTheCursor(t *testing.T) {
	for name, before := range map[string]func(tui.Model) tui.Model{
		"a query":             func(m tui.Model) tui.Model { return typeInto(survey(m), "project-01") },
		"the agent list":      func(m tui.Model) tui.Model { return step(survey(m), "alt+ ") },
		"no survey answering": func(m tui.Model) tui.Model { return m },
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("REVIER_CONFIG_HOME", t.TempDir())
			testenv.NoTools(t)
			dir := filepath.Join(t.TempDir(), "aaa")
			if err := os.Mkdir(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			_, _, c, projects := world(t, 2)
			inFiles(projects)
			m := before(resize(popupOf(c, projects, emptyState(t)), 120, 20))
			m, _ = press(m, "alt+n")
			m, _ = press(pathInto(m, dir), "enter")
			m = survey(m)
			wantSelected(t, m, "aaa", "it was just added")
			if q := query(m); !strings.Contains(q, "filter projects") {
				t.Errorf("query line = %q, want the project list with no query", q)
			}
		})
	}
}
