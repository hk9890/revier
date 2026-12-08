package kitty

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/hk9890/revier/pkg/revier"
)

// A panel's directory is its process's, as --cwd=current takes it: an agent
// under `kitten run-shell` that moved into a worktree reports the worktree,
// not the window's first process's directory. Without the process's own
// directory, the window's stands in. This is the window up to kitty 0.49,
// whose own process is the wrapper.
func TestAPanelsDirectoryIsItsProcesss(t *testing.T) {
	noParents := func(int) (int, bool) { return 0, false }
	w := window{ID: 4, PID: 10, CWD: "/p", Foreground: []process{
		{PID: 10, Cmdline: []string{"kitten", "run-shell"}, CWD: "/p"},
		{PID: 11, Cmdline: []string{"claude"}, CWD: "/p/wt"},
	}}
	if got := panelOf(w, noParents); got.PID != 11 || got.Dir != "/p/wt" {
		t.Errorf("panel = pid %d in %q, want claude's 11 in /p/wt", got.PID, got.Dir)
	}
	w.Foreground[1].CWD = ""
	if got := panelOf(w, noParents).Dir; got != "/p" {
		t.Errorf("dir = %q, want the window's /p", got)
	}
}

// From kitty 0.50 the window's own process, cmdline and cwd are the program
// the wrapper runs, while the group still lists the wrapper, whose parent is
// kitty. The panel is the same as up to 0.49: the agent, in its worktree, and
// not the wrapper or the tool the agent runs.
func TestAPanelUnderKitty050IsTheProgramTheWrapperRuns(t *testing.T) {
	tree := map[int]int{10: 5, 5: 1, 11: 10, 12: 11}
	parents := func(pid int) (int, bool) {
		ppid, ok := tree[pid]
		return ppid, ok
	}
	w := window{ID: 4, PID: 11, CWD: "/p/wt", Foreground: []process{
		{PID: 10, Cmdline: []string{"kitten", "run-shell"}, CWD: "/p"},
		{PID: 11, Cmdline: []string{"claude"}, CWD: "/p/wt"},
		{PID: 12, Cmdline: []string{"sleep", "1800"}, CWD: "/p/wt"},
	}}
	got := panelOf(w, parents)
	if got.Kind != revier.PanelTool || !got.Runs("claude") || got.PID != 11 || got.Dir != "/p/wt" {
		t.Errorf("panel = %s %v pid %d in %q, want the tool claude, 11, in /p/wt", got.Kind, got.Command, got.PID, got.Dir)
	}
}

// Once the program a --hold window runs ends, the wrapper becomes the held
// shell in place, and kitty 0.50 reports that shell as the window's process:
// the panel is a shell, at its own pid and directory.
func TestAHeldWindowUnderKitty050IsTheShellOnceItsProgramEnds(t *testing.T) {
	noParents := func(int) (int, bool) { return 0, false }
	w := window{ID: 4, PID: 10, CWD: "/p", Foreground: []process{
		{PID: 10, Cmdline: []string{"/usr/bin/zsh"}, CWD: "/p"},
	}}
	if got := panelOf(w, noParents); got.Kind != revier.PanelShell || got.PID != 10 || got.Dir != "/p" {
		t.Errorf("panel = %s pid %d in %q, want the shell 10 in /p", got.Kind, got.PID, got.Dir)
	}
}

// kitty 0.50 keeps a window's OSC 7501 records as program_status. A panel
// carries each, unread, with its text as kitty decoded it and a progress of
// -1 as none; no panel variable stands in for them.
func TestAPanelCarriesItsWindowsProgramStatus(t *testing.T) {
	noParents := func(int) (int, bool) { return 0, false }
	vars := `"user_vars": {"revier_target": "agent"}`
	records := `, "program_status": [
		{"id": "", "state": "blocked", "kind": "permission", "progress": -1, "app": "dtop", "title": "Größe", "msg": "deploy?\nnow"},
		{"id": "build/step", "state": "working", "kind": "", "progress": 40, "app": "dtop", "title": "", "msg": ""}]`
	forty := 40
	want := []revier.ProgramStatus{
		{ID: "", State: "blocked", Kind: "permission", App: "dtop", Title: "Größe", Msg: "deploy?\nnow"},
		{ID: "build/step", State: "working", Progress: &forty, App: "dtop"},
	}
	cases := map[string]struct {
		window string
		want   []revier.ProgramStatus
	}{
		"records":            {vars + records, want},
		"records, null vars": {`"user_vars": null` + records, want},
		"no record":          {vars + `, "program_status": []`, nil},
		"kitty 0.49":         {vars, nil},
	}
	for name, c := range cases {
		var w window
		if err := json.Unmarshal([]byte(`{"id": 4, "pid": 10, `+c.window+"}"), &w); err != nil {
			t.Fatal(err)
		}
		panel := panelOf(w, noParents)
		if !reflect.DeepEqual(panel.ProgramStatus, c.want) {
			t.Errorf("%s: records = %s, want %s", name, show(panel.ProgramStatus), show(c.want))
		}
		if _, ok := panel.Vars["kitty_program_status"]; ok {
			t.Errorf("%s: vars = %v, want no kitty_program_status", name, panel.Vars)
		}
		if w.UserVars["revier_target"] != "" && panel.Vars["revier_target"] != "agent" {
			t.Errorf("%s: vars = %v, want revier_target kept", name, panel.Vars)
		}
	}
}

func show(records []revier.ProgramStatus) string {
	line, _ := json.Marshal(records)
	return string(line)
}
