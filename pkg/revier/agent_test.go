package revier_test

import (
	"maps"
	"testing"

	"github.com/hk9890/revier/pkg/revier"
)

// A panel runs a program when the program is its command, or the script an
// interpreter was started on. An argument is data: a probe claiming `nvim
// claude` would have `revier agent prompt` type into the editor.
func TestPanelRunsTheProgramNotAnArgument(t *testing.T) {
	cases := []struct {
		name    string
		command []string
		want    bool
	}{
		{"the command", []string{"claude"}, true},
		{"by absolute path", []string{"/home/u/.local/bin/claude", "--resume"}, true},
		{"a script under node", []string{"node", "/home/u/.npm-global/bin/claude"}, true},
		{"a script under node, flags first", []string{"/usr/bin/node", "--no-warnings", "/opt/claude/cli/claude"}, true},
		{"a module under python", []string{"python3", "-m", "claude"}, true},
		{"a file an editor holds", []string{"nvim", "claude"}, false},
		{"a path a pager reads", []string{"less", "notes/claude"}, false},
		{"another script under node", []string{"node", "server.js", "claude"}, false},
		{"no command", nil, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := (revier.Panel{Command: tc.command}).Runs("claude"); got != tc.want {
				t.Errorf("Runs(claude) on %q = %v, want %v", tc.command, got, tc.want)
			}
		})
	}
}

// Program names what a panel runs as Runs reads it, so a declared agent with no
// record is named after its script and not after the interpreter that runs it.
func TestPanelProgramIsWhatRunsReads(t *testing.T) {
	for _, tc := range []struct {
		command []string
		want    string
	}{
		{[]string{"/usr/bin/codex", "--yolo"}, "codex"},
		{[]string{"node", "--no-warnings", "/opt/lib/qwen/cli.js"}, "cli.js"},
		{[]string{"python3", "-m"}, "python3"},
		{[]string{"bun"}, "bun"},
		{nil, ""},
	} {
		if got := (revier.Panel{Command: tc.command}).Program(); got != tc.want {
			t.Errorf("Program() of %q = %q, want %q", tc.command, got, tc.want)
		}
	}
}

// One list of shells for every runtime, so a panel has the same kind whichever
// host reports it. A login shell carries a dash in argv[0], and a harness is
// never a shell: a probe says what it is.
func TestIsShellKnowsAShellByItsProgram(t *testing.T) {
	cases := []struct {
		program string
		want    bool
	}{
		{"zsh", true},
		{"-zsh", true},
		{"/usr/bin/bash", true},
		{"sh", true},
		{"fish", true},
		{"dash", true},
		{"ksh", true},
		{"ash", true},
		{"mksh", true},
		{"tcsh", true},
		{"-tcsh", true},
		{"csh", true},
		{"nu", true},
		{"/usr/bin/nu", true},
		{"elvish", true},
		{"xonsh", true},
		{"pwsh", true},
		{"nvim", false},
		{"claude", false},
		{"/home/u/.local/bin/opencode", false},
		{"", false},
	}
	for _, tc := range cases {
		if got := revier.IsShell(tc.program); got != tc.want {
			t.Errorf("IsShell(%q) = %v, want %v", tc.program, got, tc.want)
		}
	}
}

// A blocked record leads wherever it stands, since the program waits for the
// person. Else the root record leads, so a part that finished or failed does
// not hide a main record that works; with no root, the most urgent part does,
// and the first of two parts as urgent as each other. The id tells which
// record leads where two carry the same word.
func TestLeadingRecord(t *testing.T) {
	root := func(state string) revier.ProgramStatus { return revier.ProgramStatus{State: state, App: "codex"} }
	part := func(id, state string) revier.ProgramStatus {
		return revier.ProgramStatus{ID: id, State: state, App: "codex"}
	}
	cases := []struct {
		name    string
		records []revier.ProgramStatus
		want    string
		wantID  string
	}{
		{"root working, part done", []revier.ProgramStatus{root("working"), part("task/1", "done")}, "working", ""},
		{"root working, part error", []revier.ProgramStatus{part("task/1", "error"), root("working")}, "working", ""},
		{"root idle, part blocked", []revier.ProgramStatus{root("idle"), part("task/1", "blocked")}, "blocked", "task/1"},
		{"no root: the most urgent part", []revier.ProgramStatus{part("a", "working"), part("b", "error")}, "error", "b"},
		{"no root: the first of two parts as urgent", []revier.ProgramStatus{part("a", "working"), part("b", "working")}, "working", "a"},
		{"a root in an unknown word counts as none", []revier.ProgramStatus{root("thinking"), part("a", "done")}, "done", "a"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := revier.Leading(tc.records, func(revier.ProgramStatus) bool { return true })
			if !ok || got.State != tc.want || got.ID != tc.wantID {
				t.Errorf("Leading = %+v, %v; want the %s record with the id %q", got, ok, tc.want, tc.wantID)
			}
		})
	}
	if _, ok := revier.Leading([]revier.ProgramStatus{root("working")}, func(revier.ProgramStatus) bool { return false }); ok {
		t.Error("Leading found a record that keep refuses")
	}
}

// A host sets the tab's vars on each panel, the agent's declaration on an
// agent's panel, and the link's mark on a panel the core opened for a link,
// and leaves the tab's vars as they were.
func TestPanelVarsAddTheDeclarationAndTheLinksMark(t *testing.T) {
	tab := map[string]string{"revier_target": "agent"}
	cases := []struct {
		name string
		spec revier.PanelSpec
		want map[string]string
	}{
		{"a shell", revier.PanelSpec{Kind: revier.PanelShell}, tab},
		{"an agent", revier.PanelSpec{Kind: revier.PanelAgent}, map[string]string{"revier_target": "agent", revier.PanelKindVar: "agent"}},
		{"a link's shell", revier.PanelSpec{Kind: revier.PanelShell, Link: true}, map[string]string{"revier_target": "agent", revier.PanelLinkVar: "1"}},
		{"a link's agent", revier.PanelSpec{Kind: revier.PanelAgent, Link: true},
			map[string]string{"revier_target": "agent", revier.PanelKindVar: "agent", revier.PanelLinkVar: "1"}},
	}
	for _, tc := range cases {
		if got := tc.spec.PanelVars(tab); !maps.Equal(got, tc.want) {
			t.Errorf("%s: PanelVars = %v, want %v", tc.name, got, tc.want)
		}
	}
	if len(tab) != 1 {
		t.Errorf("tab vars = %v, want them unchanged", tab)
	}
}
