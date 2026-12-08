package kitty

import (
	"context"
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
// carries each, unread, with its text as kitty decoded it and a null progress
// as none, as a negative one, which kitty 0.50.0's docs gave; no panel
// variable stands in for them.
func TestAPanelCarriesItsWindowsProgramStatus(t *testing.T) {
	noParents := func(int) (int, bool) { return 0, false }
	vars := `"user_vars": {"revier_target": "agent"}`
	records := `, "program_status": [
		{"id": "", "state": "blocked", "kind": null, "progress": null, "app": "dtop", "title": "Größe", "msg": "deploy?\nnow"},
		{"id": "build/step", "state": "working", "kind": "", "progress": 40, "app": "dtop", "title": "", "msg": ""}]`
	forty := 40
	want := []revier.ProgramStatus{
		{ID: "", State: "blocked", App: "dtop", Title: "Größe", Msg: "deploy?\nnow"},
		{ID: "build/step", State: "working", Progress: &forty, App: "dtop"},
	}
	cases := map[string]struct {
		window string
		want   []revier.ProgramStatus
	}{
		"records":            {vars + records, want},
		"records, null vars": {`"user_vars": null` + records, want},
		"no record":          {vars + `, "program_status": []`, nil},
		"progress -1 and 0": {vars + `, "program_status": [{"id": "", "state": "working", "progress": -1}, {"id": "a", "state": "working", "progress": 0}]`,
			[]revier.ProgramStatus{{ID: "", State: "working"}, {ID: "a", State: "working", Progress: new(int)}}},
		"kitty 0.49": {vars, nil},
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

// A record that does not decode, as one with a fraction for its progress or
// a number for its kind, is left out of its panel alone: the listing keeps
// every window, and the panel the other records.
func TestARecordThatDoesNotDecodeFailsNoListing(t *testing.T) {
	listing := `[{"id": 1, "tabs": [{"id": 1, "windows": [
		{"id": 4, "pid": 10, "program_status": [
			{"id": "", "state": "working", "app": "codex"},
			{"id": "a", "state": "working", "progress": 40.5, "app": "codex"},
			{"id": "b", "state": "blocked", "kind": 3, "app": "codex"}]},
		{"id": 5, "pid": 11, "program_status": "none"}]}]}]`
	h := &Host{run: func(context.Context, string, string, ...string) ([]byte, error) { return []byte(listing), nil }}
	windows, err := h.ls(t.Context(), "unix:/k")
	if err != nil {
		t.Fatalf("ls = %v, want the listing", err)
	}
	if len(windows) != 1 || len(windows[0].Tabs[0].Windows) != 2 {
		t.Fatalf("ls = %+v, want one OS window with both windows", windows)
	}
	noParents := func(int) (int, bool) { return 0, false }
	want := []revier.ProgramStatus{{ID: "", State: "working", App: "codex"}}
	if got := panelOf(windows[0].Tabs[0].Windows[0], noParents).ProgramStatus; !reflect.DeepEqual(got, want) {
		t.Errorf("window 4 records = %s, want the root alone", show(got))
	}
	if got := panelOf(windows[0].Tabs[0].Windows[1], noParents).ProgramStatus; got != nil {
		t.Errorf("window 5 records = %s, want none", show(got))
	}
}

func show(records []revier.ProgramStatus) string {
	line, _ := json.Marshal(records)
	return string(line)
}
