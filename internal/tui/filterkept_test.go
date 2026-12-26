package tui_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/testenv"
	"github.com/hk9890/revier/internal/theme"
	"github.com/hk9890/revier/internal/tui"
	"github.com/hk9890/revier/pkg/revier"
)

// keptOutside fails the test unless the project list shows the project
// called name, with the cursor on it and its name marked as outside the
// filter.
func keptOutside(t *testing.T, m tui.Model, name string) {
	t.Helper()
	if row := selectedRow(t, m); !strings.Contains(row, name) {
		t.Errorf("selected %q, want %s:\n%s", row, name, screen(m))
	}
	th := theme.Default()
	if !strings.Contains(listColumn(m), th.OnSelection(th.Outside.Bold(true)).Render(name)) {
		t.Errorf("%s is not marked as outside the filter:\n%q", name, listColumn(m))
	}
}

// selectListed moves the project list's cursor down to the row of the
// project called name.
func selectListed(t *testing.T, m tui.Model, name string) tui.Model {
	t.Helper()
	for range 10 {
		if strings.Contains(selectedRow(t, m), name) {
			return m
		}
		m, _ = press(m, "down")
	}
	t.Fatalf("no row of the list shows %s:\n%s", name, screen(m))
	return m
}

// A project written on the new-project screen stays on the list under a
// filter that does not hold for it, until the filter changes.
func TestANewProjectStaysListedOutsideTheFilter(t *testing.T) {
	inColour(t)
	m, _ := taggedWorld(t, "type=work")
	testenv.NoTools(t)
	dir := filepath.Join(t.TempDir(), "widget")
	m, _ = press(m, "alt+n")
	m, _ = press(pathInto(m, dir), "enter") // asks to make the folder
	m, _ = press(m, "enter")
	keptOutside(t, m, "widget")

	m, _ = press(typeInto(filterText(m), "lang=go"), "enter")
	if listedName(m, "widget") {
		t.Errorf("widget is still listed under a new filter:\n%s", screen(m))
	}
}

// A tag edit on the project screen that the filter no longer holds for
// leaves the project on the list, and the filter screen counts it as shown
// anyway while the filter is the one in use.
func TestATagEditKeepsTheProjectListedOutsideTheFilter(t *testing.T) {
	inColour(t)
	m, _ := taggedWorld(t, "type=work")
	m = selectListed(t, m, "alpha")
	m, _ = press(m, "alt+e")
	m = configOn(t, m, "type")
	m, _ = press(m, "enter")
	m, _ = press(typeInto(clearField(m), "private"), "enter")
	m, _ = press(m, "esc")
	keptOutside(t, m, "alpha")

	m, _ = press(m, "alt+f")
	if r := ruleLine(m); !strings.Contains(r, "1 of 4 projects · 2 more shown anyway") {
		t.Errorf("rule = %q, want beta counted, and alpha and gamma apart, under the filter in use", r)
	}
	m, _ = press(m, "alt+e")
	m = typeInto(clearField(m), "lang=rust")
	if r := ruleLine(m); !strings.Contains(r, "1 of 4 projects · 1 more shown anyway") {
		t.Errorf("rule = %q, want beta counted, and gamma apart, under another filter", r)
	}
}

// The project the surface starts on is listed whatever the filter says:
// the one of the working directory, and the one the lookup answers.
func TestTheStartingProjectIsListedOutsideTheFilter(t *testing.T) {
	inColour(t)
	m, _ := taggedWorldAt(t, "type=work", "delta")
	keptOutside(t, m, "delta")

	m, _ = taggedWorld(t, "type=work")
	m, _ = update(m, tui.Started("delta"))
	keptOutside(t, m, "delta")
}

// The project a restore ends on is listed whatever the filter says.
func TestARestoreEndsOnAProjectOutsideTheFilter(t *testing.T) {
	inColour(t)
	m, _ := taggedWorld(t, "type=work")
	m, _ = press(m, "alt+s")
	m, _ = press(m, "alt+s")
	m = run(press(m, "enter")) // saves delta and gamma, which run
	m, cmd := restoreConfirmed(t, m)
	keptOutside(t, run(m, cmd), "delta")
}

// A raise of the hidden popup over a project outside the filter lists that
// project until a raise opens on another one, so a popup kept open all day
// does not gather them. A raise with no project keeps the row the hide left.
func TestARaiseListsOnlyItsOwnProjectOutsideTheFilter(t *testing.T) {
	inColour(t)
	m, _ := taggedWorld(t, "type=work")
	m = m.WithPopup()
	raise := func(m tui.Model, over revier.ProjectName) tui.Model {
		m = m.HiddenByEsc()
		if over != "" {
			m, _ = update(m, tui.FocusedOn(over))
		}
		m, _ = update(m, tea.FocusMsg{})
		return m
	}
	m = raise(m, "delta")
	keptOutside(t, m, "delta")
	m = raise(m, "")
	keptOutside(t, m, "delta")

	m = raise(m, "alpha")
	if listedName(m, "delta") {
		t.Errorf("delta is still listed after a raise over alpha:\n%s", screen(m))
	}
}

// A tab in the filter is drawn as a space wherever the filter is drawn: the
// button, the config screen's Filter row, the filter screen's echo of an
// expression that does not parse, and the message of an empty list.
func TestATabInTheFilterIsDrawnAsASpace(t *testing.T) {
	m, _ := taggedWorld(t, `type=work\tand lang=go`)
	if q := query(m); !strings.Contains(q, "filter: type=work a") || strings.Contains(q, "\t") {
		t.Errorf("query line = %q, want the tab drawn as a space", q)
	}

	c, _ := press(m, "alt+c")
	c = configOn(t, c, "Filter")
	if row := selectedRow(t, c); !strings.Contains(row, "type=work and lang=go") {
		t.Errorf("Filter row = %q, want the tab drawn as a space", row)
	}

	m, _ = press(m, "alt+f")
	m, _ = press(m, "alt+e")
	m = typeInto(m, " and (")
	l := lines(m)
	at := -1
	for i := 1; i < len(l); i++ {
		if strings.Contains(l[i], "^ expected a tag key") {
			at = i
		}
	}
	if at < 0 || !strings.HasSuffix(l[at-1], " type=work and lang=go and (") {
		t.Fatalf("the screen does not echo the expression with the tab as a space:\n%s", screen(m))
	}
	if mark, end := column(l[at], "^"), column(l[at-1], "(")+1; mark != end {
		t.Errorf("the mark stands in column %d, want %d, where the expression ends:\n%s", mark, end, screen(m))
	}

	root := configRoot(t, sharedTargets+"\n[filter]\ndefault = \"type=work\\tand lang=go\"\n")
	if err := os.MkdirAll(config.ProjectsDir(root), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config.ProjectFile(root, "solo"), []byte("path = \"/tmp/solo\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, projects, err := config.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	rt := hosttest.NewRuntime("rt")
	empty := resize(survey(tui.NewWithoutWaits(&core.Core{Runtime: rt, View: rt}, projects, emptyState(t), configHome(), cfg, time.Second, theme.Default(), "")), 140, 40)
	if s := screen(empty); !strings.Contains(s, "No project holds the filter type=work and lang=go.") {
		t.Errorf("the empty list does not name the filter with the tab as a space:\n%s", s)
	}
}

// The wheel scrolls the values of a key longer than a short terminal
// shows, and the keys beside them stay.
func TestTheWheelScrollsTheFilterScreensValues(t *testing.T) {
	m, _ := taggedWorld(t, "")
	m = resize(filterScreen(m), 140, 10)
	if !strings.Contains(screen(m), "private") || strings.Contains(screen(m), "(not set)") || !strings.Contains(screen(m), "↓ 2 more") {
		t.Fatalf("the screen does not show the first value and say more are below:\n%s", screen(m))
	}
	m = wheel(m, 80, tea.MouseWheelDown)
	if s := screen(m); strings.Contains(s, "private") || !strings.Contains(s, "work") || !strings.Contains(s, "  lang") {
		t.Errorf("a notch down did not scroll the values alone:\n%s", s)
	}
	m = wheel(m, 80, tea.MouseWheelUp)
	if !strings.Contains(screen(m), "private") {
		t.Errorf("a notch back up does not show the first value again:\n%s", screen(m))
	}
}
