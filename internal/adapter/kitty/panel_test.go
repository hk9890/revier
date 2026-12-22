// A panel as the kitty runtime reads it: its command among the processes of
// its window, and its screen, from a kitten each test plays.
package kitty_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/hk9890/revier/pkg/revier"
)

// panelOf is the one panel of a kitty that lists one window, of pid, with fg
// as its foreground processes.
func panelOf(t *testing.T, pid int, fg ...map[string]any) revier.Panel {
	t.Helper()
	h := newHost()
	h.SetSockets(func() []string { return []string{"unix:@kitty-4000"} })
	h.SetRunner(func(context.Context, string, string, ...string) ([]byte, error) {
		return json.Marshal([]map[string]any{{"id": 1, "wm_name": "session:demo",
			"tabs": []map[string]any{{"windows": []map[string]any{{"id": 1, "pid": pid, "foreground_processes": fg}}}}}})
	})
	got, err := h.Instances(context.Background())
	if err != nil {
		t.Fatalf("Instances: %v", err)
	}
	return got[0].Panels[0]
}

// A harness this adapter was not written with - whatever program the project
// declares - stays the panel's command while it runs a tool, behind the
// run-shell wrapper and a login shell, so its probe keeps claiming it.
// The adapter names no harness: which program is an agent is the probe's.
func TestADeclaredHarnessRunningAToolIsStillTheCommand(t *testing.T) {
	panel := panelOf(t, 6001,
		map[string]any{"pid": 6001, "cmdline": []string{"/opt/kitty/bin/kitten", "run-shell", "--shell=/usr/bin/zsh", "/usr/bin/sh", "-lc", "myagent"}},
		map[string]any{"pid": 6002, "cmdline": []string{"/usr/bin/sh", "-lc", "myagent"}},
		map[string]any{"pid": 6003, "cmdline": []string{"/usr/local/bin/myagent", "--resume"}},
		map[string]any{"pid": 6004, "cmdline": []string{"rg", "TODO"}},
	)
	if !panel.Runs("myagent") || panel.PID != 6003 {
		t.Errorf("panel command = %v, pid %d: want myagent's, 6003, not the rg it runs", panel.Command, panel.PID)
	}
	if panel.Kind == revier.PanelShell {
		t.Error("kind = shell: a shell overrules every probe")
	}
}

// The order kitty listed on a real desktop: a wl-copy Claude Code left holding
// the clipboard, detached from the window's tree, sorted before the agent by
// its lower pid. The agent is still the panel's command; taking wl-copy hid it
// from every probe, so it was neither shown nor saved.
func TestAProcessDetachedFromTheWindowIsNotTheCommand(t *testing.T) {
	wlCopy := map[string]any{"pid": 7003, "cmdline": []string{"wl-copy", "--type", "text/plain"}}
	wrapper := map[string]any{"pid": 7001, "cmdline": []string{"/opt/kitty/bin/kitten", "run-shell", "--shell=/usr/bin/zsh"}}
	agent := map[string]any{"pid": 7002, "cmdline": []string{"claude"}}
	shell := map[string]any{"pid": 7001, "cmdline": []string{"/usr/bin/zsh", "-i"}}
	login := map[string]any{"pid": 7001, "cmdline": []string{"-zsh"}}

	cases := []struct {
		name string
		fg   []map[string]any
		kind revier.PanelKind
		cmd  string
		pid  int
	}{
		{"before the agent", []map[string]any{wlCopy, wrapper, agent}, revier.PanelTool, "claude", 7002},
		{"after the agent", []map[string]any{wrapper, agent, wlCopy}, revier.PanelTool, "claude", 7002},
		{"in a shell", []map[string]any{wlCopy, shell}, revier.PanelShell, "/usr/bin/zsh", 7001},
		{"in a login shell", []map[string]any{wlCopy, login}, revier.PanelShell, "-zsh", 7001},
		{"behind a login shell", []map[string]any{login, agent, wlCopy}, revier.PanelTool, "claude", 7002},
	}
	for _, tc := range cases {
		panel := panelOf(t, 7001, tc.fg...)
		if panel.Kind != tc.kind || len(panel.Command) == 0 || panel.Command[0] != tc.cmd || panel.PID != tc.pid {
			t.Errorf("%s: panel = %s %v pid %d, want %s %s pid %d", tc.name, panel.Kind, panel.Command, panel.PID, tc.kind, tc.cmd, tc.pid)
		}
	}
}

// A process whose parents cannot be read - gone between the listing and the
// read - keeps kitty's order, after every process placed in the window's tree.
func TestAProcessWithUnreadableParentsComesAfterThePlacedOnes(t *testing.T) {
	panel := panelOf(t, 7001,
		map[string]any{"pid": 9999, "cmdline": []string{"gone"}},
		map[string]any{"pid": 7002, "cmdline": []string{"claude"}},
	)
	if !panel.Runs("claude") {
		t.Errorf("panel command = %v, want claude, which is placed in the tree", panel.Command)
	}
}

// A panel whose group holds only the wrapper and shells has no program of its
// own running: it is a shell, and a probe's marker left in it is stale.
func TestAPanelOfOnlyShellsIsAShell(t *testing.T) {
	panel := panelOf(t, 6001,
		map[string]any{"pid": 6001, "cmdline": []string{"/opt/kitty/bin/kitten", "run-shell", "--shell=/usr/bin/zsh"}},
		map[string]any{"pid": 6002, "cmdline": []string{"/usr/bin/zsh", "-i"}},
	)
	if panel.Kind != revier.PanelShell {
		t.Errorf("panel = %+v, want a shell", panel)
	}
}

// A panel's screen is read from one window of the kitty process the instance
// lives in, with its colours, and with its scrollback only when asked.
func TestReadPanelReadsTheWindowsScreenWithItsColours(t *testing.T) {
	h := newHost()
	var got []call
	h.SetSockets(func() []string { return []string{"unix:@kitty-4000"} })
	h.SetRunner(func(_ context.Context, socket, _ string, args ...string) ([]byte, error) {
		got = append(got, call{socket, args})
		return []byte("\x1b[32mgreen\x1b[39m\n"), nil
	})
	var r revier.Runtime = h
	ref := revier.TargetRef{Host: "kitty", ID: "@kitty-4001/2"}
	for _, scrollback := range []bool{false, true} {
		text, err := r.ReadPanel(context.Background(), ref, "7", scrollback)
		if err != nil || text != "\x1b[32mgreen\x1b[39m\n" {
			t.Fatalf("ReadPanel = %q, %v; want what kitten printed", text, err)
		}
	}
	want := []string{
		"get-text --match id:7 --ansi --extent screen",
		"get-text --match id:7 --ansi --extent all",
	}
	for i, c := range got {
		if args := strings.Join(c.args, " "); args != want[i] || c.socket != "unix:@kitty-4001" {
			t.Errorf("call %d = %s %q, want %q on the instance's own socket unix:@kitty-4001", i, c.socket, args, want[i])
		}
	}
	if len(got) != len(want) {
		t.Errorf("kitten invoked %d times, want %d: %+v", len(got), len(want), got)
	}
}
