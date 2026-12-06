package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/theme"
	"github.com/hk9890/revier/pkg/revier"
)

const editable = `
path = "/p/alpha"
[[target]]
name = "home"
home = true
  [target.runtime]
  name = "home"
  launch = ["sh"]
  match = { title = "^home$" }
`

// A survey still running holds the project list it started with, on another
// goroutine. A written project goes into a new list; written into that one, it
// would race the survey reading it.
func TestAWrittenProjectLeavesTheListARunningSurveyHolds(t *testing.T) {
	file := filepath.Join(t.TempDir(), "alpha.toml")
	if err := os.WriteFile(file, []byte(editable), 0o644); err != nil {
		t.Fatal(err)
	}
	p := config.LoadProject(file, config.Inherited{})
	m := NewWithoutWaits(&core.Core{Runtime: hosttest.NewRuntime("rt")}, []core.Project{p}, t.TempDir(), &config.Config{}, time.Second, theme.Default(), "")
	held := m.projects // what a running Survey command captured
	if err := os.WriteFile(file, []byte(strings.Replace(editable, "/p/alpha", "/p/moved", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	p = config.LoadProject(file, config.Inherited{})
	m.replaceProject("alpha", p)
	if got := held[0].Path; got != "/p/alpha" {
		t.Errorf("the running survey's list changed under it: path = %q", got)
	}
	if got := m.projects[0].Path; got != "/p/moved" {
		t.Errorf("path = %q, want the written one", got)
	}
}

// A delete question too narrow for its note cuts the path inside it and keeps
// its words whole; narrower, the note goes and its spaces with it, and the
// hints take their short form, so the keys it asks for always fit.
func TestANarrowDeleteQuestionCutsThePathAndKeepsItsKeys(t *testing.T) {
	p := core.Project{Project: revier.Project{Name: "tmp"}, File: "/home/u/dev/github/revier/.claude/worktrees/tui-fixes-lookmax/hako-private/scratch/projects/tmp.toml"}
	for width, want := range map[int][]string{
		72: {"delete tmp? removes /", "…", "tmp.toml  y delete · any other key keep"},
		40: {"delete tmp? y delete · else keep"},
	} {
		m := onTerminal(t, []core.Project{p}, t.TempDir(), width, 20)
		m.confirm = "tmp"
		got := ansi.Strip(m.deletePrompt())
		for _, w := range want {
			if !strings.Contains(got, w) {
				t.Errorf("%d columns: prompt = %q, want %q", width, got, w)
			}
		}
		if lipgloss.Width(got) > m.help.Width() {
			t.Errorf("%d columns: prompt = %q is wider than the footer", width, got)
		}
	}
}
