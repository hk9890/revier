package tui

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/ledger"
	"github.com/hk9890/revier/internal/testenv"
	"github.com/hk9890/revier/internal/theme"
	"github.com/hk9890/revier/pkg/revier"
)

// The new-project screen runs with no root model: a path typed into the
// field, the question about a folder that is not there, and the project it
// then writes and hands to the surface.
func TestTheNewProjectScreenWritesAProjectWithNoRootModel(t *testing.T) {
	root := t.TempDir()
	// The folder is new, so no git and no mise run on it; with no tool on the
	// PATH none can.
	testenv.NoTools(t)
	dir := filepath.Join(t.TempDir(), "widget")

	th := theme.Default()
	sf := surface{theme: th, spun: th, keys: newKeyMap(), configRoot: root, core: &core.Core{Ledger: ledger.File{Root: t.TempDir()}}, list: 60, life: t.Context()}
	enter := pressedKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	s := newCreateScreen(th)
	s.open()
	s.path.SetValue(dir)

	if res, _ := s.key(sf, enter); res.err != nil || res.then != nil || s.step != newMkdir {
		t.Fatalf("step = %v, result = %+v, want the question about the folder", s.step, res)
	}
	res, _ := s.key(sf, enter)
	c, ok := res.then.(created)
	if res.err != nil || !ok {
		t.Fatalf("result = %+v, want the project written", res)
	}
	if c.project.Name != "widget" || c.clone {
		t.Errorf("created = %+v, want widget and no clone", c)
	}
	if _, err := os.Stat(config.ProjectFile(root, "widget")); err != nil {
		t.Errorf("the project's file: %v", err)
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		t.Errorf("the folder: %v", err)
	}

	s.open()
	if res, _ := s.key(sf, pressedKey(tea.KeyPressMsg{Code: tea.KeyEscape})); res.then != (goes{layout: true}) {
		t.Errorf("result = %+v, want Esc on the field to close the screen", res)
	}
}

// Enter on the list of folders clones a URL into the chosen one at once, as
// the footer and the step say: no second question.
func TestEnterOnTheFolderListClonesAtOnce(t *testing.T) {
	root := t.TempDir()
	testenv.NoTools(t)
	parent := t.TempDir()
	const url = "https://example.com/owner/widget.git"

	th := theme.Default()
	sf := surface{theme: th, spun: th, keys: newKeyMap(), configRoot: root, core: &core.Core{Ledger: ledger.File{Root: t.TempDir()}}, list: 60, life: t.Context()}
	enter := pressedKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	s := newCreateScreen(th)
	s.open()
	s.path.SetValue(url)
	s.key(sf, enter)
	if help := s.help(sf); len(help) == 0 || help[0].Help().Desc != "add the project" {
		t.Errorf("footer = %+v, want Enter to add the project", help)
	}
	s.rows, s.row = []string{parent}, 0

	res, _ := s.key(sf, enter)
	if c, ok := res.then.(created); res.err != nil || !ok || !c.clone {
		t.Fatalf("step = %v, result = %+v, want the project written to be cloned", s.step, res)
	}
	if _, err := os.Stat(config.ProjectFile(root, "widget")); err != nil {
		t.Errorf("the project's file: %v", err)
	}
}

// A folder that is there when Enter clones into it is added as it is: the
// project is not cloned, and the footer names the clone URL that is not its
// origin.
func TestAFolderThatIsThereKeepsTheURLInSight(t *testing.T) {
	root := t.TempDir()
	testenv.NoTools(t)
	parent := t.TempDir()
	const url = "https://example.com/owner/widget.git"

	th := theme.Default()
	sf := surface{theme: th, spun: th, keys: newKeyMap(), configRoot: root, core: &core.Core{Ledger: ledger.File{Root: t.TempDir()}}, list: 60, life: t.Context()}
	enter := pressedKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	s := newCreateScreen(th)
	s.open()
	s.path.SetValue(url)
	s.key(sf, enter)
	s.rows, s.row = []string{parent}, 0
	if err := os.Mkdir(filepath.Join(parent, "widget"), 0o755); err != nil {
		t.Fatal(err)
	}

	res, _ := s.key(sf, enter)
	if c, ok := res.then.(created); !ok || c.clone {
		t.Fatalf("result = %+v, want the folder added as it is, with no clone", res)
	}
	if res.err == nil || !strings.Contains(res.err.Error(), url) {
		t.Errorf("err = %v, want the footer to name the URL that is ignored", res.err)
	}
}

// The project file stands on a line that says it is one, in the same place
// whatever is typed: with no label it read as the folder the line over it names.
func TestTheNewProjectScreenLabelsWhatItWrites(t *testing.T) {
	th := theme.Default()
	inherited := config.Inherited{Targets: []map[string]any{{"name": "home", "home": true, "runtime": map[string]any{"launch": []any{"sh"}}}, {"name": "editor"}}}
	sf := surface{
		theme: th, spun: th, keys: newKeyMap(), configRoot: "/cfg", list: 100,
		usable: inherited, targets: []revier.Target{{Name: "home"}, {Name: "editor"}},
	}
	there := filepath.Join(t.TempDir(), "newthing")
	if err := os.Mkdir(there, 0o755); err != nil {
		t.Fatal(err)
	}
	absent := filepath.Join(t.TempDir(), "newthing")
	for _, tc := range []struct {
		name, typed string
		step        newStep
		verb        string
		targets     bool
	}{
		{"a name", "newthing", newField, "Enter chooses the folder for newthing", true},
		{"a clone URL", "https://example.com/o/newthing.git", newField, "Enter chooses the folder to clone newthing into", true},
		{"a full path", there, newField, "Enter adds the project newthing", true},
		{"the folder of a name", "newthing", newRoot, "Enter puts newthing in the folder chosen below", true},
		{"the folder of a clone", "https://example.com/o/newthing.git", newRoot, "Enter clones https://example.com/o/newthing.git into the folder chosen below", true},
		{"a folder to create", absent, newMkdir, "Enter creates it and adds the project newthing", false},
	} {
		s := newCreateScreen(th)
		s.open()
		s.path.SetValue(tc.typed)
		s.step, s.dir = tc.step, tc.typed
		if tc.step == newRoot {
			s.rows, s.row = []string{t.TempDir()}, 0
		}
		var got []string
		for line := range strings.SplitSeq(ansi.Strip(s.body(sf).text), "\n") {
			got = append(got, strings.TrimRight(line, " "))
		}
		want := []string{" " + tc.verb, " File          /cfg/projects/newthing.toml"}
		if tc.targets {
			want = append(want, " Targets       home, editor")
		}
		at := slices.Index(got, want[0])
		if at < 0 || at+len(want) > len(got) || !slices.Equal(got[at:at+len(want)], want) {
			t.Errorf("%s: body =\n%s\nwant the lines\n%s", tc.name, strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
	}
}

// A value too long for its line goes on under itself and not under its label.
func TestALongValueOnTheNewProjectScreenHangsUnderItself(t *testing.T) {
	th := theme.Default()
	sf := surface{theme: th, spun: th, keys: newKeyMap(), configRoot: "/a-configuration/that-is/some-levels/deep", list: 40}
	s := newCreateScreen(th)
	s.open()
	s.path.SetValue("newthing")
	_, facts, _ := strings.Cut(ansi.Strip(s.body(sf).text), "newthing")
	for _, line := range strings.Split(strings.TrimSpace(facts), "\n") {
		label, _, _ := strings.Cut(strings.TrimSpace(line), " ")
		if hangs := strings.HasPrefix(line, strings.Repeat(" ", 1+configLabelWidth)+label); !hangs && label != "File" && label != "Targets" {
			t.Errorf("line %q stands under a label:\n%s", line, facts)
		}
	}
}

// An error ends at the next key on every step, also a key that only moves the
// cursor, scrolls or does nothing there.
func TestTheNextKeyEndsARefusalOnTheNewProjectScreen(t *testing.T) {
	th := theme.Default()
	sf := surface{theme: th, spun: th, keys: newKeyMap(), configRoot: t.TempDir(), list: 80, err: errors.New("give a full path")}
	for _, step := range []newStep{newField, newRoot, newMkdir} {
		for _, rows := range [][]string{nil, {"/a", "/b"}} {
			for _, press := range []tea.KeyPressMsg{{Code: tea.KeyUp}, {Code: tea.KeyDown}, {Code: tea.KeyTab}, {Code: 'x', Mod: tea.ModAlt}} {
				s := newCreateScreen(th)
				s.open()
				s.step, s.rows = step, rows
				if res, _ := s.key(sf, pressedKey(press)); res.err != nil {
					t.Errorf("step %d with %d rows: %s leaves the error %q", step, len(rows), press, res.err)
				}
			}
		}
	}
}
