package kitty

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/hk9890/revier/pkg/revier"
)

// tree reads a parent out of a process tree each test writes, child to parent.
func tree(parents map[int]int) func(int) (int, bool) {
	return func(pid int) (int, bool) {
		ppid, ok := parents[pid]
		return ppid, ok
	}
}

// at is a process of the window's foreground group that works in dir.
func at(pid int, dir string, cmdline ...string) process {
	return process{PID: pid, Cmdline: cmdline, CWD: dir}
}

// A window's directory is its program's, as --cwd=current takes it: that of the
// program nearest the window's own process that is neither kitty's wrapper nor a
// shell, whatever tool it runs and whatever kitty lists first. A process
// detached from the window, as the wl-copy that holds the clipboard, is not the
// window's, though its lower pid sorts it first. With shells alone it is the
// shell's, and without a directory of the process's own the window's stands in.
func TestAWindowsDirectoryIsItsProgramsOwn(t *testing.T) {
	wrapper := func(pid int) process {
		return at(pid, "/p", "/opt/kitty/bin/kitten", "run-shell", "--shell=/usr/bin/zsh")
	}
	for _, tc := range []struct {
		name    string
		pid     int
		parents map[int]int
		fg      []process
		want    string
	}{
		{"the program behind the wrapper", 10, map[int]int{11: 10}, []process{wrapper(10), at(11, "/p/wt", "claude")}, "/p/wt"},
		{"the program without a directory", 10, map[int]int{11: 10}, []process{wrapper(10), at(11, "", "claude")}, "/p/own"},
		{"a program that runs a tool", 10, map[int]int{11: 10, 12: 11, 13: 12},
			[]process{wrapper(10), at(11, "/p", "/usr/bin/sh", "-lc", "myagent"), at(12, "/p/wt", "myagent"), at(13, "/p/tool", "rg", "TODO")}, "/p/wt"},
		// From kitty 0.50 the window's own process is the program, and the
		// group still lists the wrapper, whose parent is kitty.
		{"kitty 0.50", 11, map[int]int{10: 5, 5: 1, 11: 10, 12: 11}, []process{wrapper(10), at(11, "/p/wt", "claude"), at(12, "/p/tool", "sleep", "1800")}, "/p/wt"},
		{"a held window whose program ended", 10, nil, []process{at(10, "/p/shell", "/usr/bin/zsh")}, "/p/shell"},
		{"a detached process first", 20, map[int]int{21: 20, 19: 1}, []process{at(19, "/clip", "wl-copy"), wrapper(20), at(21, "/p/wt", "claude")}, "/p/wt"},
		{"a detached process in a shell", 20, map[int]int{19: 1}, []process{at(20, "/p/shell", "-zsh"), at(19, "/clip", "wl-copy")}, "/p/shell"},
		{"a process whose parents cannot be read", 20, map[int]int{21: 20}, []process{at(99, "/gone", "gone"), at(21, "/p/wt", "claude")}, "/p/wt"},
		{"no process", 20, nil, nil, "/p/own"},
	} {
		w := window{ID: 4, PID: tc.pid, CWD: "/p/own", Foreground: tc.fg}
		if got := dirOf(w, tree(tc.parents)); got != tc.want {
			t.Errorf("%s: dir = %q, want %q", tc.name, got, tc.want)
		}
	}
}

// A record that does not decode, as one with a fraction for its progress or
// a number for its kind, is left out of its window alone: the listing keeps
// every window, and the window the other records.
func TestARecordThatDoesNotDecodeFailsNoListing(t *testing.T) {
	listing := `[{"id": 1, "tabs": [{"id": 1, "windows": [
		{"id": 4, "pid": 10, "program_status": [
			{"id": "", "state": "working", "app": "codex"},
			{"id": "a", "state": "working", "progress": 40.5, "app": "codex"},
			{"id": "b", "state": "blocked", "kind": 3, "app": "codex"}]},
		{"id": 5, "pid": 11, "program_status": "none"}]}]}]`
	r := &remote{run: func(context.Context, string, ...string) ([]byte, error) { return []byte(listing), nil }}
	windows, err := r.ls(t.Context(), "unix:/k")
	if err != nil {
		t.Fatalf("ls = %v, want the listing", err)
	}
	if len(windows) != 1 || len(windows[0].Tabs[0].Windows) != 2 {
		t.Fatalf("ls = %+v, want one OS window with both windows", windows)
	}
	want := []revier.ProgramStatus{{ID: "", State: "working", App: "codex"}}
	if got := recordsOf(windows[0].Tabs[0].Windows[0]); !reflect.DeepEqual(got, want) {
		t.Errorf("window 4 records = %s, want the root alone", show(got))
	}
	if got := recordsOf(windows[0].Tabs[0].Windows[1]); got != nil {
		t.Errorf("window 5 records = %s, want none", show(got))
	}
}

func show(records []revier.ProgramStatus) string {
	line, _ := json.Marshal(records)
	return string(line)
}
