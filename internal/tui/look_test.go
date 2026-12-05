package tui_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/theme"
	"github.com/hk9890/revier/internal/tui"
	"github.com/hk9890/revier/pkg/revier"
)

// On a terminal too narrow for the pane beside the list, the pane stands in
// the list's place with no border: nothing stands left of it to set it off
// from, and a border there met no rule.
func TestThePaneInTheListsPlaceHasNoBorder(t *testing.T) {
	_, _, c, projects := world(t, 2)
	m := resize(refreshed(t, c, projects, stateWith(t, nil), nil), 80, 24)
	m, _ = press(m, "alt+t")
	if !strings.Contains(screen(m), "Targets") {
		t.Fatalf("alt+t did not put the pane in the list's place:\n%s", screen(m))
	}
	for i, line := range lines(m)[3:] {
		if strings.Contains(line, "│") {
			t.Errorf("line %d = %q, want no border", i+3, line)
		}
	}
}

// A close asked for from the pane on a narrow terminal shows its choices in
// the list's place: the pane in their place hid what Enter would do.
func TestANarrowCloseShowsItsChoices(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {60, 20}} {
		_, _, c, projects := world(t, 2)
		m := resize(refreshed(t, c, projects, stateWith(t, nil), nil), size[0], size[1])
		m, _ = press(m, "alt+t")
		m, cmd := press(m, "delete")
		m = run(m, cmd)
		if s := screen(m); !strings.Contains(s, "Cancel") {
			t.Errorf("at %dx%d the close shows no choices:\n%s", size[0], size[1], s)
		}
	}
}

// With no project configured, the directory to add one in wraps after its
// slashes only: a break at a hyphen in a directory's name read as two names.
func TestNoProjectsWrapsTheDirectoryAfterItsSlashes(t *testing.T) {
	root := filepath.Join(t.TempDir(), "tui-fixes-lookmax", "hako-private", "lookmax-surface")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("REVIER_CONFIG_HOME", root)
	_, _, c, _ := world(t, 1)
	m := resize(refreshed(t, c, nil, stateWith(t, nil), nil), 40, 20)
	s := screen(m)
	if !strings.Contains(s, "No projects configured") {
		t.Fatalf("screen = \n%s\nwant the note", s)
	}
	for _, line := range lines(m) {
		if strings.HasSuffix(strings.TrimRight(line, " "), "-") {
			t.Errorf("line %q ends at a hyphen:\n%s", line, s)
		}
	}
}

// A project whose file did not load says so on its second line, where its
// path would be, and Enter on it says why: on a narrow terminal the pane
// with the reason is not on the screen.
func TestAnUnparsedProjectsRowSaysItDoesNotLoad(t *testing.T) {
	_, _, c, projects := world(t, 1)
	projects = append(projects, core.Project{Project: revier.Project{Name: "broken"},
		Invalid: errors.New("/cfg/projects/broken.toml: toml: line 3: expected '.' or ']'")})
	m := resize(refreshed(t, c, projects, stateWith(t, nil), nil), 80, 24)
	m = typeInto(m, "broken")
	if s := screen(m); !strings.Contains(s, "does not load · enter") {
		t.Fatalf("screen = \n%s\nwant the row to say the file does not load", s)
	}
	m, cmd := press(m, "enter")
	if cmd != nil {
		m = run(m, cmd)
	}
	if f := footer(m); !strings.Contains(f, "broken") {
		t.Errorf("footer after enter = %q, want the failure", f)
	}
}

// A pane with no target row says why under the heading, rather than a
// heading over nothing.
func TestAPaneWithNoTargetSaysSo(t *testing.T) {
	_, _, c, projects := world(t, 1)
	projects = append(projects, core.Project{Project: revier.Project{Name: "broken"},
		Invalid: errors.New("/cfg/projects/broken.toml: toml: line 3")})
	m := resize(refreshed(t, c, projects, stateWith(t, nil), nil), 150, 30)
	m = typeInto(m, "broken")
	if body := pane(m); !strings.Contains(body, "No targets: the file did not load.") {
		t.Errorf("pane = \n%s\nwant the reason there are no targets", body)
	}
}

// A git URL in the pane wraps after its slashes, as the path above it does.
func TestThePanesGitURLWrapsAfterItsSlashes(t *testing.T) {
	url := "file:///home/u/dev/github/revier/.claude/worktrees/tui-fixes-lookmax/hako-private/origin.git"
	projects, _ := onDisk(t, []string{"alpha"}, map[string]string{"alpha": "/nowhere/alpha"}, map[string]string{"alpha": url})
	_, _, c, _ := world(t, 1)
	m := resize(refreshed(t, c, projects, stateWith(t, nil), nil), 120, 40)
	var got []string
	in := false
	for _, line := range strings.Split(pane(m), "\n") {
		switch {
		case strings.HasPrefix(line, "Git URL"):
			in = true
			line = strings.TrimSpace(strings.TrimPrefix(line, "Git URL"))
		case in && strings.HasPrefix(line, "Tags"), in && line == "", in && !strings.Contains(url, line):
			in = false
		}
		if in {
			got = append(got, line)
		}
	}
	if strings.Join(got, "") != url {
		t.Fatalf("git URL lines = %q, want all of %q", got, url)
	}
	for _, line := range got[:len(got)-1] {
		if !strings.HasSuffix(line, "/") {
			t.Errorf("git URL line %q ends inside a name: %q", line, got)
		}
	}
}

// An empty agent list offers no key that acts on an agent.
func TestAnEmptyAgentListOffersNoAgentKey(t *testing.T) {
	m, _, _ := listedWorld(t, 80, 24, listed{project: "alpha", status: revier.StatusIdle, on: "one"})
	m = typeInto(m, "zzzz")
	f := footer(m)
	if strings.Contains(f, "go to agent") || strings.Contains(f, "close") || !strings.Contains(f, "quit") {
		t.Errorf("footer = %q, want esc and quit alone", f)
	}
}

// A list the tag filter empties says which key changes it on a line of its
// own, so no word of the sentence is left alone on its last line, and the
// footer keeps that key.
func TestAListTheFilterEmptiesNamesItsKey(t *testing.T) {
	root := configRoot(t, sharedTargets+"\n[filter]\ndefault = \"type=nothing\"\n")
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
	m := resize(survey(tui.NewWithoutWaits(&core.Core{Runtime: rt, View: rt}, projects, stateWith(t, nil), cfg, time.Second, theme.Default(), "")), 120, 40)
	s := screen(m)
	if !strings.Contains(s, "No project holds the filter type=nothing.") || !strings.Contains(s, " alt+f changes it.") {
		t.Errorf("screen = \n%s\nwant the sentence and the key on a line of its own", s)
	}
	if f := footer(m); !strings.Contains(f, "alt+f") {
		t.Errorf("footer = %q, want the filter key", f)
	}
}

// The logs screen with no line offers no key that moves to or opens one.
func TestAnEmptyLogsScreenOffersNoLineKey(t *testing.T) {
	_, _, c, projects := world(t, 2)
	m := resize(refreshed(t, c, projects, stateWith(t, nil), nil), 120, 40)
	m, _ = press(m, "alt+l")
	if !strings.Contains(screen(m), "Nothing went wrong") {
		t.Fatalf("screen = \n%s\nwant the empty logs screen", screen(m))
	}
	if f := footer(m); strings.Contains(f, "enter") || strings.Contains(f, "move") || !strings.Contains(f, "esc back") {
		t.Errorf("footer = %q, want esc, the close key and quit alone", f)
	}
}
