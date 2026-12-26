package tui

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/ledger"
	"github.com/hk9890/revier/internal/testenv"
	"github.com/hk9890/revier/internal/theme"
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
	if c.project.Name != "widget" || !c.exists || c.clone {
		t.Errorf("created = %+v, want widget with its folder there", c)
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
	if c, ok := res.then.(created); !ok || c.clone || !c.exists {
		t.Fatalf("result = %+v, want the folder added as it is, with no clone", res)
	}
	if res.err == nil || !strings.Contains(res.err.Error(), url) {
		t.Errorf("err = %v, want the footer to name the URL that is ignored", res.err)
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
