//go:build integration

// Layer L3: the kitten @ ls parser and the remote-control sequences, against
// recorded output and a recording runner. No kitty, no display. The fixture is
// the shape kitty 0.48 emits, reduced to the fields the host reads and
// sanitised: real output carries the user's window titles and paths.
package kitty_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/hk9890/revier/internal/adapter/kitty"
	"github.com/hk9890/revier/internal/testenv"
	"github.com/hk9890/revier/pkg/revier"
)

func fixture(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/ls.json")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	return b
}

// host returns a Host whose kitten answers from the fixture on every socket
// given, recording each call.
func host(t *testing.T, sockets ...string) (*kitty.Host, *recorder) {
	t.Helper()
	return hostWith(fixture(t), sockets...)
}

// hostWith is host with raw as the answer to ls.
func hostWith(raw []byte, sockets ...string) (*kitty.Host, *recorder) {
	h := newHost()
	rec := &recorder{}
	h.SetSockets(func() []string { return sockets })
	h.SetRunner(func(_ context.Context, socket, _ string, args ...string) ([]byte, error) {
		rec.add(socket, args)
		if args[0] == "ls" {
			return raw, nil
		}
		return []byte("9\n"), nil
	})
	return h, rec
}

func TestInstancesParseOSWindowsWithPanels(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", "/run/user/1000")
	h, _ := host(t, "unix:/run/user/1000/kitty-4000")
	got, err := h.Instances(context.Background())
	if err != nil {
		t.Fatalf("Instances: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d instances, want 2 OS windows", len(got))
	}

	// The first window carries kitty's default name, which identifies
	// nothing; the adapter reports that as no title, and the core learns one
	// from the window manager. The second was named by
	// revier and identifies itself.
	legacy, ws := got[0], got[1]
	if legacy.Title != "" || legacy.Ref.Title != "" {
		t.Errorf("unnamed window title = %q, ref title = %q, want both empty",
			legacy.Title, legacy.Ref.Title)
	}
	if ws.Title != "session:revier" {
		t.Errorf("title = %q: the identity is wm_name", ws.Title)
	}
	if legacy.PID != 4000 {
		t.Errorf("unnamed window pid = %d, want 4000: it is how the core pairs it", legacy.PID)
	}
	if ws.Ref.Host != "kitty" || ws.Ref.ID != "/run/user/1000/kitty-4000/2" {
		t.Errorf("ref = %+v, want kitty//run/user/1000/kitty-4000/2: the socket rides in the id", ws.Ref)
	}
	if ws.PID != 4000 {
		t.Errorf("pid = %d, want 4000 from the socket name", ws.PID)
	}
	if len(ws.Panels) != 3 {
		t.Fatalf("got %d panels, want 3 across both tabs", len(ws.Panels))
	}
	if ws.Panels[0].Dir != "/home/user/dev/revier" {
		t.Errorf("panel dir = %q, want the window's cwd", ws.Panels[0].Dir)
	}
}

// The identity a project matches on must survive the decode, or a workspace
// revier opened is never found again.
func TestDecodedInstancesMatchARealization(t *testing.T) {
	h, _ := host(t, "unix:@kitty-4000")
	got, _ := h.Instances(context.Background())
	m, err := (revier.Match{Title: "^session:revier$"}).Compile()
	if err != nil {
		t.Fatal(err)
	}
	var hits []string
	for _, inst := range got {
		if m.Matches(inst) {
			hits = append(hits, inst.Ref.ID)
		}
	}
	if len(hits) != 1 || hits[0] != "@kitty-4000/2" {
		t.Errorf("matched %v, want only the revier workspace", hits)
	}
}

// A title of the user's survives the decode as it went: the colon of a title
// template, a newline and a non-ASCII letter, in the OS window's name and in a
// panel's title alike.
func TestInstancesKeepFreeTextTitles(t *testing.T) {
	const title = "session:shop: ü\nnext"
	quoted, err := json.Marshal(title)
	if err != nil {
		t.Fatal(err)
	}
	raw := strings.Replace(string(fixture(t)), `"wm_name": "session:revier"`, `"wm_name": `+string(quoted), 1)
	raw = strings.Replace(raw, `"title": "⠧ Investigating setup"`, `"title": `+string(quoted), 1)
	h, _ := hostWith([]byte(raw), "unix:@kitty-4000")
	got, err := h.Instances(t.Context())
	if err != nil {
		t.Fatalf("Instances: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d instances, want 2 OS windows", len(got))
	}
	if inst := got[1]; inst.Title != title || inst.Ref.Title != title {
		t.Errorf("title = %q, ref title = %q, want %q", inst.Title, inst.Ref.Title, title)
	}
	if panel := got[1].Panels[0]; panel.Title != title {
		t.Errorf("panel title = %q, want %q", panel.Title, title)
	}
}

// The Claude probe reads Vars, Title, and Command; each must arrive.
func TestPanelsCarryWhatTheProbeReads(t *testing.T) {
	h, _ := host(t, "unix:@kitty-4000")
	got, _ := h.Instances(context.Background())
	panels := got[1].Panels

	agent := panels[0]
	if agent.Vars["CS_TAB"] != "1" {
		t.Errorf("CS_TAB did not come through user_vars: %+v", agent.Vars)
	}
	if agent.Kind == revier.PanelShell {
		t.Errorf("kind = shell: claude is in the foreground group")
	}
	if len(agent.Command) == 0 || agent.Command[0] != "claude" {
		t.Errorf("command = %v, want the agent's own argv, not the run-shell wrapper or the git it runs", agent.Command)
	}
	if agent.PID != 5002 {
		t.Errorf("pid = %d, want the agent's 5002", agent.PID)
	}
	if agent.Title != "⠧ Investigating setup" {
		t.Errorf("title = %q", agent.Title)
	}

	if shell := panels[1]; shell.Kind != revier.PanelShell || shell.ID != "3" {
		t.Errorf("shell panel = %+v", shell)
	}
	if tool := panels[2]; tool.Kind != revier.PanelTool || tool.Command[0] != "taskmgr-ui" {
		t.Errorf("tool panel = %+v: the program inside the wrapper is the command", tool)
	}
}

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

// A harness this adapter was not written with - one a probe declared in
// config exists for - stays the panel's command while it runs a tool, behind
// the run-shell wrapper and a login shell, so its probe keeps claiming it.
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

// launched is the joined arguments of every launch, in order.
func launched(rec *recorder) []string {
	var out []string
	for _, c := range rec.all() {
		if c.args[0] == "launch" {
			out = append(out, strings.Join(c.args, " "))
		}
	}
	return out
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

// One ls per kitty process, whatever the project count. The socket list is
// the only thing that scales it.
func TestInstancesIssueOneCallPerSocket(t *testing.T) {
	h, rec := host(t, "unix:@kitty-4000", "unix:@kitty-4001", "unix:@kitty-4002")
	got, err := h.Instances(context.Background())
	if err != nil {
		t.Fatalf("Instances: %v", err)
	}
	calls := rec.all()
	if len(calls) != 3 {
		t.Fatalf("kitten invoked %d times, want 3: one ls per socket", len(calls))
	}
	for _, c := range calls {
		if len(c.args) != 1 || c.args[0] != "ls" {
			t.Errorf("unexpected invocation %v", c.args)
		}
	}
	if len(got) != 6 {
		t.Errorf("got %d instances, want 2 per socket", len(got))
	}
}

// A socket that does not answer is a kitty on its way out; the others still
// report.
func TestInstancesSkipASocketThatDoesNotAnswer(t *testing.T) {
	h := newHost()
	h.SetSockets(func() []string { return []string{"unix:@kitty-4000", "unix:@kitty-dead"} })
	raw := fixture(t)
	h.SetRunner(func(_ context.Context, socket, _ string, args ...string) ([]byte, error) {
		if socket == "unix:@kitty-dead" {
			return nil, os.ErrNotExist
		}
		return raw, nil
	})
	got, err := h.Instances(context.Background())
	if err != nil {
		t.Fatalf("Instances: %v", err)
	}
	if len(got) != 2 {
		t.Errorf("got %d instances, want the 2 from the live socket", len(got))
	}
}

func TestFocusedReportsTheOSWindowWithOSFocus(t *testing.T) {
	h, _ := host(t, "unix:@kitty-4000")
	ref, err := h.Focused(context.Background())
	if err != nil {
		t.Fatalf("Focused: %v", err)
	}
	if ref.ID != "@kitty-4000/2" || ref.Title != "session:revier" {
		t.Errorf("ref = %+v", ref)
	}
}

// markedLast is the recorded listing with its focused workspace window
// marked as the one that had the keyboard last and no longer focused, as
// kitty marks it while a browser has the keyboard.
func markedLast(t *testing.T) []byte {
	t.Helper()
	raw := string(fixture(t))
	return []byte(strings.Replace(raw, "\n    \"is_focused\": true,", "\n    \"is_focused\": false,\n    \"last_focused\": true,", 1))
}

// The workspace window kitty marks as focused last is the instance that had
// the keyboard last. A kitty of the user's marks one of its own, and is not
// asked.
func TestLastFocusedInstanceIsTheWorkspaceWindowKittyMarks(t *testing.T) {
	h, rec := hostWith(markedLast(t), "unix:@kitty-4000", workspace)
	ref, err := h.LastFocusedInstance(t.Context())
	want := revier.TargetRef{Host: "kitty", ID: "/run/user/1000/revier-kitty-6000/2", Title: "session:revier"}
	if err != nil || ref != want {
		t.Errorf("LastFocusedInstance = %+v, %v; want %+v", ref, err, want)
	}
	for _, c := range rec.all() {
		if c.socket != workspace {
			t.Errorf("asked %s %q; want the workspace kitty alone asked", c.socket, c.args)
		}
	}
}

// Two workspace kitties that each mark a window leave no order between them,
// so none is reported. One that does not answer may hold the mark, and fails
// the search.
func TestLastFocusedInstanceNeedsTheOneMark(t *testing.T) {
	h, _ := hostWith(markedLast(t), workspace, "unix:/run/user/1000/revier-kitty-7000")
	if ref, err := h.LastFocusedInstance(t.Context()); err != nil || !ref.IsZero() {
		t.Errorf("LastFocusedInstance over two marks = %+v, %v; want none", ref, err)
	}

	const dead = "unix:/run/user/1000/revier-kitty-7000"
	raw := markedLast(t)
	h = newHost()
	h.SetSockets(func() []string { return []string{workspace, dead} })
	h.SetRunner(func(_ context.Context, socket, _ string, _ ...string) ([]byte, error) {
		if socket == dead {
			return nil, os.ErrNotExist
		}
		return raw, nil
	})
	if ref, err := h.LastFocusedInstance(t.Context()); err == nil {
		t.Errorf("LastFocusedInstance with a workspace kitty that does not answer = %+v; want an error", ref)
	}
}

// Focus lands on the active window of the active tab, so the user comes back
// to where they left the workspace.
func TestFocusSelectsTheActiveWindow(t *testing.T) {
	h, rec := host(t, "unix:@kitty-4000")
	if err := h.Focus(context.Background(), revier.TargetRef{Host: "kitty", ID: "@kitty-4000/2"}); err != nil {
		t.Fatalf("Focus: %v", err)
	}
	calls := rec.all()
	last := calls[len(calls)-1]
	want := "focus-window --match id:4"
	if got := strings.Join(last.args, " "); got != want || last.socket != "unix:@kitty-4000" {
		t.Errorf("last call = %s %q, want %q on unix:@kitty-4000", last.socket, got, want)
	}
}

// An agent tab is a group of panels: the first opens the tab, last among the
// OS window's tabs so a save records its agents in the same order, and every
// later one splits into it by the id the tab's launch reported. Each panel
// starts in its own directory and gets its title. An OS window of the kitty
// holds the keyboard, so every launch is told to leave it there.
func TestOpenTabOpensAPanelGroupAsOneTab(t *testing.T) {
	h, rec := host(t, "unix:@kitty-4000")
	panel, err := h.OpenTab(context.Background(), revier.TargetRef{Host: "kitty", ID: "@kitty-4000/2"}, revier.Realization{
		Dir: "/home/user/dev/demo",
		Panels: []revier.PanelSpec{
			{Kind: revier.PanelAgent, Title: "Claude Code", Command: []string{"claude", "--resume", "b"}, Dir: "/home/user/dev/demo/wt"},
			{Kind: revier.PanelShell, Title: "shell", Dir: "/home/user/dev/demo/wt"},
		},
	}, nil)
	if err != nil {
		t.Fatalf("OpenTab: %v", err)
	}
	if panel != "9" {
		t.Errorf("panel = %s, want the id the tab's launch reported", panel)
	}
	var launches, titles []string
	for _, c := range rec.all() {
		switch c.args[0] {
		case "launch":
			launches = append(launches, strings.Join(c.args, " "))
		case "set-window-title":
			titles = append(titles, strings.Join(c.args, " "))
		}
	}
	want := []string{
		"launch --type=tab --location=last --match window_id:4 --hold --var revier_kind=agent --var REVIER_KITTY_OPEN=M --keep-focus --cwd /home/user/dev/demo/wt claude --resume b",
		"launch --type=window --match window_id:9 --var REVIER_KITTY_OPEN=M --keep-focus --cwd /home/user/dev/demo/wt",
	}
	if !slices.Equal(launches, want) {
		t.Errorf("launches =\n%s\nwant\n%s", strings.Join(launches, "\n"), strings.Join(want, "\n"))
	}
	if len(titles) != 2 || !strings.HasSuffix(titles[0], "Claude Code") || !strings.HasSuffix(titles[1], "shell") {
		t.Errorf("titles = %q, want each panel's own", titles)
	}
	// The shell's launch made it current in the tab, which kitty titles and
	// lands on; the agent is made current again, in its tab alone.
	calls := rec.all()
	if last := strings.Join(calls[len(calls)-1].args, " "); last != "action --match id:9 first_window" {
		t.Errorf("last call = %q, want the agent's window made current in its tab", last)
	}
}

// Every window of a tab carries the tab's vars, so the tab is found by any of
// them after its first window has closed.
func TestOpenTabMarksEveryWindowOfTheTab(t *testing.T) {
	h, rec := host(t, "unix:@kitty-4000")
	if _, err := h.OpenTab(context.Background(), revier.TargetRef{Host: "kitty", ID: "@kitty-4000/2"}, revier.Realization{
		Panels: []revier.PanelSpec{
			{Kind: revier.PanelAgent, Command: []string{"claude"}},
			{Kind: revier.PanelShell},
		},
	}, map[string]string{"revier_target": "agent", "revier_home": "home"}); err != nil {
		t.Fatalf("OpenTab: %v", err)
	}
	launches := launched(rec)
	want := []string{
		"launch --type=tab --location=last --match window_id:4 --hold --var revier_home=home --var revier_kind=agent --var revier_target=agent --var REVIER_KITTY_OPEN=M --keep-focus claude",
		"launch --type=window --match window_id:9 --var revier_home=home --var revier_target=agent --var REVIER_KITTY_OPEN=M --keep-focus",
	}
	if !slices.Equal(launches, want) {
		t.Errorf("launches =\n%s\nwant\n%s", strings.Join(launches, "\n"), strings.Join(want, "\n"))
	}
}

// A plain shell tab, the one a key opens outside a workspace, is kitty's own
// shell: it is launched without --hold, so its window closes when the shell
// exits instead of showing a new shell prompt.
func TestOpenTabOfAPlainShellDoesNotHold(t *testing.T) {
	h, rec := host(t, "unix:@kitty-4000")
	if _, err := h.OpenTab(context.Background(), revier.TargetRef{Host: "kitty", ID: "@kitty-4000/2"}, revier.Realization{
		Dir:    "/home/user",
		Panels: []revier.PanelSpec{{Kind: revier.PanelShell, Dir: "/home/user"}},
	}, nil); err != nil {
		t.Fatalf("OpenTab: %v", err)
	}
	launches := launched(rec)
	want := []string{"launch --type=tab --location=last --match window_id:4 --var REVIER_KITTY_OPEN=M --keep-focus --cwd /home/user"}
	if !slices.Equal(launches, want) {
		t.Errorf("launches =\n%s\nwant\n%s", strings.Join(launches, "\n"), strings.Join(want, "\n"))
	}
}

// A shell panel of a workspace Open builds is kitty's own shell too, as the
// first panel and as a later one: it is launched without --hold, so `exit`
// closes its window. A panel with a command keeps --hold, so its output stays
// readable after it ends.
func TestOpenHoldsOnlyAPanelWithACommand(t *testing.T) {
	for _, tc := range []struct {
		name   string
		panels []revier.PanelSpec
		want   []string
	}{
		{"shell first", []revier.PanelSpec{{Kind: revier.PanelShell}, {Kind: revier.PanelAgent, Command: []string{"claude"}}}, []string{
			"launch --type=os-window --os-window-name session:demo --os-window-title session:demo --var REVIER_KITTY_OPEN=M",
			"launch --type=window --match window_id:7 --hold --var revier_kind=agent --var REVIER_KITTY_OPEN=M claude",
		}},
		{"shell later", []revier.PanelSpec{{Kind: revier.PanelAgent, Command: []string{"claude"}}, {Kind: revier.PanelShell}}, []string{
			"launch --type=os-window --os-window-name session:demo --os-window-title session:demo --hold --var revier_kind=agent --var REVIER_KITTY_OPEN=M claude",
			"launch --type=window --match window_id:7 --var REVIER_KITTY_OPEN=M",
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHost()
			var launches []string
			h.SetSockets(func() []string { return []string{"unix:/run/user/1000/revier-kitty-4000"} })
			h.SetRunner(func(_ context.Context, _, _ string, args ...string) ([]byte, error) {
				if args[0] == "launch" {
					launches = append(launches, strings.Join(args, " "))
					if slices.Contains(args, "--type=os-window") {
						return []byte("7\n"), nil
					}
					return []byte("8\n"), nil
				}
				return json.Marshal([]map[string]any{{"id": 1, "wm_name": "session:demo",
					"tabs": []map[string]any{{"windows": []map[string]any{{"id": 7}, {"id": 8}}}}}})
			})
			if _, err := h.Open(context.Background(), revier.Realization{
				Name: "session:demo", Match: revier.Match{Title: "^session:demo$"}, Panels: tc.panels,
			}); err != nil {
				t.Fatalf("Open: %v", err)
			}
			if !slices.Equal(launches, tc.want) {
				t.Errorf("launches =\n%s\nwant\n%s", strings.Join(launches, "\n"), strings.Join(tc.want, "\n"))
			}
		})
	}
}

// The agent tab a key opens outside a workspace with outside "agent" is one
// agent panel and no vars: kitty runs the agent's command in the window's
// directory, held as an agent tab of a workspace is.
func TestOpenTabOfAnAgentOutsideAWorkspaceRunsItInTheDirectory(t *testing.T) {
	h, rec := host(t, "unix:@kitty-4000")
	if _, err := h.OpenTab(context.Background(), revier.TargetRef{Host: "kitty", ID: "@kitty-4000/2"}, revier.Realization{
		Dir:    "/home/user",
		Panels: []revier.PanelSpec{{Kind: revier.PanelAgent, Command: []string{"claude"}, Dir: "/home/user"}},
	}, nil); err != nil {
		t.Fatalf("OpenTab: %v", err)
	}
	launches := launched(rec)
	want := []string{"launch --type=tab --location=last --match window_id:4 --hold --var revier_kind=agent --var REVIER_KITTY_OPEN=M --keep-focus --cwd /home/user claude"}
	if !slices.Equal(launches, want) {
		t.Errorf("launches =\n%s\nwant\n%s", strings.Join(launches, "\n"), strings.Join(want, "\n"))
	}
}

// While no OS window of the kitty holds the keyboard, a launch moves none, and
// --keep-focus would have kitty ask the desktop to focus its last OS window:
// the tab opens without it.
func TestOpenTabAsksForNoFocusWhileKittyHoldsNoKeyboard(t *testing.T) {
	unfocused := []byte(strings.ReplaceAll(string(fixture(t)), `"is_focused": true`, `"is_focused": false`))
	h, rec := hostWith(unfocused, "unix:@kitty-4000")
	_, err := h.OpenTab(context.Background(), revier.TargetRef{Host: "kitty", ID: "@kitty-4000/2"}, revier.Realization{
		Panels: []revier.PanelSpec{
			{Kind: revier.PanelAgent, Command: []string{"claude"}},
			{Kind: revier.PanelShell},
		},
	}, nil)
	if err != nil {
		t.Fatalf("OpenTab: %v", err)
	}
	launches := 0
	for _, c := range rec.all() {
		if c.args[0] != "launch" {
			continue
		}
		launches++
		if slices.Contains(c.args, "--keep-focus") {
			t.Errorf("launch %q carries --keep-focus, want none while kitty is unfocused", strings.Join(c.args, " "))
		}
	}
	if launches != 2 {
		t.Errorf("launches = %d, want the tab and its split", launches)
	}
}

// An OS window that is gone has nothing to open a tab in, and nothing is
// launched into another one.
func TestOpenTabRefusesAnOSWindowThatIsGone(t *testing.T) {
	h, rec := host(t, "unix:@kitty-4000")
	_, err := h.OpenTab(context.Background(), revier.TargetRef{Host: "kitty", ID: "@kitty-4000/999"},
		revier.Realization{Panels: []revier.PanelSpec{{Kind: revier.PanelAgent, Command: []string{"claude"}}}}, nil)
	if err == nil {
		t.Fatal("OpenTab into a missing OS window: want an error")
	}
	for _, c := range rec.all() {
		if c.args[0] == "launch" {
			t.Errorf("launched %q into a kitty without the OS window", c.args)
		}
	}
}

// Open is a launch sequence into the workspace kitty: the first panel opens the
// OS window and carries its identity, later panels split into it. Never a
// session file, which a running kitty answers with a second process.
func TestOpenBuildsTheLayoutWithLaunchSequences(t *testing.T) {
	h := newHost()
	var calls []call
	h.SetSockets(func() []string { return []string{"unix:/run/user/1000/revier-kitty-4000"} })
	h.SetRunner(func(_ context.Context, socket, _ string, args ...string) ([]byte, error) {
		calls = append(calls, call{socket, args})
		switch args[0] {
		case "launch":
			if strings.Contains(strings.Join(args, " "), "--type=os-window") {
				return []byte("7\n"), nil
			}
			return []byte("8\n"), nil
		case "set-window-title", "action":
			return nil, nil
		case "ls":
			return json.Marshal([]map[string]any{{
				"id": 3, "wm_name": "session:demo", "wm_class": "kitty",
				"tabs": []map[string]any{{"is_active": true, "windows": []map[string]any{{"id": 7, "is_active": true}, {"id": 8}}}},
			}})
		}
		t.Fatalf("unexpected call %v", args)
		return nil, nil
	})

	ref, err := h.Open(context.Background(), revier.Realization{
		Name: "session:demo", Dir: "/home/user/dev/demo",
		Match: revier.Match{Title: "^session:demo$"},
		Panels: []revier.PanelSpec{
			{Kind: revier.PanelAgent, Title: "agent", Command: []string{"claude"}, Dir: "/home/user/dev/demo"},
			{Kind: revier.PanelShell, Title: "shell", Dir: "/home/user/dev/demo"},
		},
	})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if ref.ID != "/run/user/1000/revier-kitty-4000/3" || ref.Title != "session:demo" {
		t.Errorf("ref = %+v, want the OS window around window 7", ref)
	}

	var seq []string
	for _, c := range calls {
		seq = append(seq, strings.Join(c.args, " "))
	}
	if len(seq) != 7 || seq[0] != "ls" {
		t.Fatalf("got %d calls, want ls, launch, title, launch, title, action, ls:\n%s", len(seq), strings.Join(seq, "\n"))
	}
	seq = seq[1:]
	for _, want := range []string{
		"launch --type=os-window",
		"--os-window-name session:demo", "--os-window-title session:demo",
		"--cwd /home/user/dev/demo", " claude",
	} {
		if !strings.Contains(seq[0], want) {
			t.Errorf("first launch %q lacks %q", seq[0], want)
		}
	}
	// Titles are set afterwards and temporarily: a title pinned at launch
	// would hide the agent's live title from the probe.
	if seq[1] != "set-window-title --temporary --match id:7 agent" {
		t.Errorf("first title call = %q", seq[1])
	}
	for _, want := range []string{"launch --type=window", "--match window_id:7", "--cwd /home/user/dev/demo"} {
		if !strings.Contains(seq[2], want) {
			t.Errorf("second launch %q lacks %q", seq[2], want)
		}
	}
	if seq[3] != "set-window-title --temporary --match id:8 shell" {
		t.Errorf("second title call = %q", seq[3])
	}
	// The shell's launch made it current in the tab; the agent is made
	// current again, so the tab is titled and lands as the agent's.
	if seq[4] != "action --match id:7 first_window" {
		t.Errorf("call after the titles = %q, want the first window made current in its tab", seq[4])
	}
	for _, c := range calls {
		if strings.Contains(strings.Join(c.args, " "), "--title ") || strings.Contains(strings.Join(c.args, " "), "--tab-title") {
			t.Errorf("a launch pinned a title: %v", c.args)
		}
	}
	for _, c := range calls {
		for _, a := range c.args {
			if strings.Contains(a, "--session") {
				t.Fatalf("Open used a session file: %v", c.args)
			}
		}
	}

	// Open produces what Match finds: the listing kitty gives back after the
	// launch decodes to an instance the realization's match selects.
	instances, err := h.Instances(context.Background())
	if err != nil {
		t.Fatalf("Instances: %v", err)
	}
	m, err := revier.Match{Title: "^session:demo$"}.Compile()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, inst := range instances {
		if m.Matches(inst) && inst.Ref == ref {
			found = true
		}
	}
	if !found {
		t.Errorf("Match does not find what Open produced: %+v", instances)
	}
}

func TestOpenWithoutPanelsLaunchesTheArgv(t *testing.T) {
	h := newHost()
	var calls []call
	h.SetSockets(func() []string { return []string{"unix:/run/user/1000/revier-kitty-4000"} })
	h.SetRunner(func(_ context.Context, socket, _ string, args ...string) ([]byte, error) {
		calls = append(calls, call{socket, args})
		if args[0] == "launch" {
			return []byte("7\n"), nil
		}
		return json.Marshal([]map[string]any{{"id": 1, "wm_name": "tickets:demo",
			"tabs": []map[string]any{{"windows": []map[string]any{{"id": 7}}}}}})
	})
	if _, err := h.Open(context.Background(), revier.Realization{
		Name: "tickets:demo", Launch: []string{"taskmgr-ui", "--all"}, Match: revier.Match{Title: "^tickets:demo$"},
	}); err != nil {
		t.Fatalf("Open: %v", err)
	}
	launched := false
	for _, c := range calls {
		if c.args[0] != "launch" {
			continue
		}
		launched = true
		if got := strings.Join(c.args, " "); !strings.HasSuffix(got, "taskmgr-ui --all") {
			t.Errorf("launch %q should end with the argv", got)
		}
	}
	if !launched {
		t.Error("nothing was launched")
	}
}

// The vars the core gives an Open become user vars of every window it opens,
// the first included, which is how the panel a return home lands in is found
// again. Each launch carries them as --var, so no window opens unmarked and
// no second call marks it.
func TestOpenMarksEveryWindowWithItsVars(t *testing.T) {
	h := newHost()
	var calls []string
	h.SetSockets(func() []string { return []string{"unix:/run/user/1000/revier-kitty-4000"} })
	h.SetRunner(func(_ context.Context, _, _ string, args ...string) ([]byte, error) {
		calls = append(calls, strings.Join(args, " "))
		if args[0] == "launch" {
			if slices.Contains(args, "--type=os-window") {
				return []byte("7\n"), nil
			}
			return []byte("8\n"), nil
		}
		return json.Marshal([]map[string]any{{"id": 1, "wm_name": "session:demo",
			"tabs": []map[string]any{{"windows": []map[string]any{{"id": 7}, {"id": 8}}}}}})
	})
	if _, err := h.Open(context.Background(), revier.Realization{
		Name: "session:demo", Match: revier.Match{Title: "^session:demo$"},
		Vars: map[string]string{"revier_home": "home"},
		Panels: []revier.PanelSpec{
			{Kind: revier.PanelAgent, Command: []string{"claude"}},
			{Kind: revier.PanelShell},
		},
	}); err != nil {
		t.Fatalf("Open: %v", err)
	}
	for _, want := range []string{
		"launch --type=os-window --os-window-name session:demo --os-window-title session:demo --hold --var revier_home=home --var revier_kind=agent --var REVIER_KITTY_OPEN=M claude",
		"launch --type=window --match window_id:7 --var revier_home=home --var REVIER_KITTY_OPEN=M",
	} {
		if !slices.Contains(calls, want) {
			t.Errorf("calls = %q, want %q among them", calls, want)
		}
	}
	for _, c := range calls {
		if strings.HasPrefix(c, "set-user-vars") {
			t.Errorf("calls = %q, want no second call to mark a window", calls)
		}
	}
}

// Open launches into a workspace kitty that answers, never into the kitty it
// runs in or another one listed first: that kitty's options, such as the
// popup's hidden decorations, would reach the workspace. A workspace kitty
// that is gone stays listed until the kernel drops its socket, and a launch
// into it would fail.
func TestOpenLaunchesOnlyIntoAWorkspaceKittyThatAnswers(t *testing.T) {
	h := newHost()
	var launches []call
	h.SetSockets(func() []string {
		return []string{"unix:/run/user/1000/kitty-4001", "unix:@kitty-4002", "unix:/run/user/1000/revier-kitty-4003", "unix:/run/user/1000/revier-kitty-4000"}
	})
	h.SetStarter(func(context.Context, ...string) error {
		t.Fatal("started a kitty while one answers")
		return nil
	})
	h.SetRunner(func(_ context.Context, socket, _ string, args ...string) ([]byte, error) {
		if socket == "unix:/run/user/1000/revier-kitty-4003" {
			return nil, os.ErrNotExist
		}
		if args[0] == "launch" {
			launches = append(launches, call{socket, args})
			return []byte("7\n"), nil
		}
		return json.Marshal([]map[string]any{{"id": 1, "wm_name": "tickets:demo",
			"tabs": []map[string]any{{"windows": []map[string]any{{"id": 7}}}}}})
	})
	ref, err := h.Open(context.Background(), revier.Realization{
		Name: "tickets:demo", Launch: []string{"taskmgr-ui"}, Match: revier.Match{Title: "^tickets:demo$"},
	})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if len(launches) != 1 || launches[0].socket != "unix:/run/user/1000/revier-kitty-4000" {
		t.Errorf("launches = %+v, want one, into the live workspace kitty", launches)
	}
	if ref.ID != "/run/user/1000/revier-kitty-4000/1" {
		t.Errorf("ref = %+v, want the OS window in the live workspace kitty", ref)
	}
}

// With no workspace kitty running, Open starts one on a socket discovery
// recognises, waits for it to answer, and opens the workspace in it as it
// opens every other: the kitty starts hidden, with no workspace of its own,
// also while the popup's kitty answers. The socket is a file in the runtime
// directory, which only the user can enter. The kitty's name is its own, never
// a workspace's: a window opened in it with no name takes that name, and must
// not be a second copy of the workspace. The window it hides is listed as no
// instance.
func TestOpenStartsTheWorkspaceKittyWhenNoneRuns(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", "/run/user/1000")
	h := newHost()
	var started []string
	running := false
	h.SetStarter(func(_ context.Context, args ...string) error {
		started = args
		running = true
		return nil
	})
	h.SetSockets(func() []string {
		if running {
			return []string{"unix:/run/user/1000/kitty-4001", "unix:/run/user/1000/revier-kitty-5000"}
		}
		return []string{"unix:/run/user/1000/kitty-4001"}
	})
	hidden := map[string]any{"id": 1, "wm_name": "revier-kitty",
		"tabs": []map[string]any{{"is_active": true, "windows": []map[string]any{{"id": 1, "is_active": true}}}}}
	rec := &recorder{}
	launched := 0
	h.SetRunner(func(_ context.Context, socket, _ string, args ...string) ([]byte, error) {
		rec.add(socket, args)
		if socket == "unix:/run/user/1000/kitty-4001" {
			if args[0] == "launch" {
				t.Errorf("launched %q into the popup's kitty", args)
			}
			return json.Marshal([]map[string]any{{"id": 1, "wm_name": "revier-popup"}})
		}
		switch args[0] {
		case "ls":
			windows := []map[string]any{hidden}
			if launched > 0 {
				windows = append(windows, map[string]any{"id": 2, "wm_name": "session:demo",
					"tabs": []map[string]any{{"is_active": true, "windows": []map[string]any{{"id": 2, "is_active": true}, {"id": 3}}}}})
			}
			return json.Marshal(windows)
		case "launch":
			launched++
			return []byte(strconv.Itoa(launched+1) + "\n"), nil
		}
		return nil, nil
	})

	ref, err := h.Open(context.Background(), revier.Realization{
		Name: "session:demo", Dir: "/d", Match: revier.Match{Title: "^session:demo$"},
		Panels: []revier.PanelSpec{{Title: "agent", Command: []string{"claude"}, Dir: "/d"}, {Title: "shell", Dir: "/d"}},
	})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if ref.ID != "/run/user/1000/revier-kitty-5000/2" {
		t.Errorf("ref = %+v, want the OS window launched into the workspace kitty", ref)
	}
	joined := strings.Join(started, " ")
	for _, want := range []string{"--listen-on unix:/run/user/1000/revier-kitty-{kitty_pid}", "--name revier-kitty", "--start-as=hidden"} {
		if !strings.Contains(joined, want) {
			t.Errorf("kitty started with %q, lacks %q", joined, want)
		}
	}
	for _, unwanted := range []string{"session:demo", "--title", "claude"} {
		if strings.Contains(joined, unwanted) {
			t.Errorf("kitty started with %q, holds %q: the kitty is no workspace's", joined, unwanted)
		}
	}
	var first, split bool
	for _, c := range rec.all() {
		args := strings.Join(c.args, " ")
		first = first || c.args[0] == "launch" && strings.Contains(args, "--type=os-window --os-window-name session:demo")
		split = split || c.args[0] == "launch" && strings.Contains(args, "--type=window")
	}
	if !first || !split {
		t.Errorf("calls = %+v, want the workspace and its second panel launched into the new kitty", rec.all())
	}

	instances, err := h.Instances(context.Background())
	if err != nil {
		t.Fatalf("Instances: %v", err)
	}
	for _, inst := range instances {
		if inst.Ref.ID == "/run/user/1000/revier-kitty-5000/1" {
			t.Errorf("instances = %+v, want the hidden window left out", instances)
		}
	}
}

// A kitty of the user's whose socket does not answer, as one that asks a
// password, fails no listing: it holds no workspace a survey would lose, and
// Open starts the workspace kitty past it. A workspace kitty that does not
// answer, with nothing else answering, fails the listing.
func TestAKittyOfTheUsersThatDoesNotAnswerFailsNoListing(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", "/run/user/1000")
	h := newHost()
	sockets := []string{"unix:/run/user/1000/kitty-4001"}
	h.SetSockets(func() []string { return sockets })
	h.SetRunner(func(context.Context, string, string, ...string) ([]byte, error) {
		return nil, errors.New("kitty: remote control needs a password")
	})
	started := false
	h.SetStarter(func(context.Context, ...string) error {
		started = true
		return errors.New("no kitty in this test")
	})

	if got, err := h.Instances(context.Background()); err != nil || len(got) != 0 {
		t.Errorf("Instances = %+v, %v, want none and no error", got, err)
	}
	if _, err := h.Open(context.Background(), revier.Realization{Name: "session:demo", Match: revier.Match{Title: "^session:demo$"}}); err == nil || !started {
		t.Errorf("Open = %v, started %v: want the workspace kitty started", err, started)
	}

	sockets = append(sockets, "unix:/run/user/1000/revier-kitty-4000")
	if _, err := h.Instances(context.Background()); err == nil {
		t.Error("Instances = no error while the workspace kitty does not answer, want its failure")
	}
}

// With no runtime directory, the only socket Open could ask for is one every
// user of the machine can connect to. It starts no kitty and says why. A
// relative path is no runtime directory: kitty resolves it under the
// temporary directory.
func TestOpenStartsNoKittyWithoutARuntimeDirectory(t *testing.T) {
	for _, dir := range []string{"", "run"} {
		t.Setenv("XDG_RUNTIME_DIR", dir)
		h := newHost()
		started := false
		h.SetStarter(func(context.Context, ...string) error {
			started = true
			return nil
		})
		h.SetSockets(func() []string { return nil })

		_, err := h.Open(context.Background(), revier.Realization{
			Name: "session:demo", Match: revier.Match{Title: "^session:demo$"},
			Panels: []revier.PanelSpec{{Title: "shell", Dir: "/d"}},
		})
		if err == nil || !strings.Contains(err.Error(), "XDG_RUNTIME_DIR") {
			t.Errorf("XDG_RUNTIME_DIR=%q: Open = %v, want an error that names XDG_RUNTIME_DIR", dir, err)
		}
		if started {
			t.Errorf("XDG_RUNTIME_DIR=%q: a kitty was started with no private directory for its socket", dir)
		}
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

// A tab opens after the OS window's tabs, carries the vars the core gives it
// as user vars, and runs the launch argv in the directory given.
func TestOpenTabLaunchesATabWithItsVars(t *testing.T) {
	h, rec := host(t, "unix:@kitty-4000")
	var opener revier.Runtime = h
	panel, err := opener.OpenTab(context.Background(), revier.TargetRef{Host: "kitty", ID: "@kitty-4000/2"},
		revier.Realization{Launch: []string{"taskmgr-ui"}, Dir: "/p"}, map[string]string{"revier_target": "tickets"})
	if err != nil {
		t.Fatalf("OpenTab: %v", err)
	}
	if panel != "9" {
		t.Errorf("panel = %s, want the id launch reported", panel)
	}
	calls := rec.all()
	last := calls[len(calls)-1]
	want := "launch --type=tab --location=last --match window_id:4 --hold --var revier_target=tickets --var REVIER_KITTY_OPEN=M --keep-focus --cwd /p taskmgr-ui"
	if got := strings.Join(last.args, " "); got != want || last.socket != "unix:@kitty-4000" {
		t.Errorf("last call = %s %q, want %q on unix:@kitty-4000", last.socket, got, want)
	}
}

func TestFocusPanelFocusesThatWindow(t *testing.T) {
	h, rec := host(t, "unix:@kitty-4000")
	if err := h.FocusPanel(context.Background(), revier.TargetRef{Host: "kitty", ID: "@kitty-4001/2"}, "7"); err != nil {
		t.Fatalf("FocusPanel: %v", err)
	}
	calls := rec.all()
	want := "focus-window --match id:7"
	if len(calls) != 1 || strings.Join(calls[0].args, " ") != want || calls[0].socket != "unix:@kitty-4001" {
		t.Errorf("calls = %+v, want one %q on the instance's own socket", calls, want)
	}
}

// A tab is focused by a window it holds, so kitty lands on the window it
// keeps current in that tab.
func TestFocusTabFocusesTheTabOfThatWindow(t *testing.T) {
	h, rec := host(t, "unix:@kitty-4000")
	if err := h.FocusTab(t.Context(), revier.TargetRef{Host: "kitty", ID: "@kitty-4001/2"}, "7"); err != nil {
		t.Fatalf("FocusTab: %v", err)
	}
	calls := rec.all()
	want := "focus-tab --match window_id:7"
	if len(calls) != 1 || strings.Join(calls[0].args, " ") != want || calls[0].socket != "unix:@kitty-4001" {
		t.Errorf("calls = %+v, want one %q on the instance's own socket", calls, want)
	}
}

func TestFocusedPanelIsTheActiveWindow(t *testing.T) {
	h, _ := host(t, "unix:@kitty-4000")
	panel, err := h.FocusedPanel(context.Background(), revier.TargetRef{Host: "kitty", ID: "@kitty-4000/2"})
	if err != nil {
		t.Fatalf("FocusedPanel: %v", err)
	}
	if panel != "4" {
		t.Errorf("panel = %s, want 4, the window Focus selects", panel)
	}
}

// A kitty window id is one kitty process's: both sockets here hold window 3.
// The id means the window of the kitty the command was started from, which
// KITTY_LISTEN_ON names; with no such kitty answering, the id must be in one
// kitty only.
func TestFindPanelTakesTheWindowOfTheKittyTheCommandRunsIn(t *testing.T) {
	h, _ := host(t, "unix:@kitty-4000", "unix:@kitty-4001")

	h.SetOwnSocket(func() string { return "unix:@kitty-4001" })
	ref, err := findPanel(h, listed(t, h), "3")
	if err != nil || ref.ID != "@kitty-4001/2" {
		t.Errorf("from kitty 4001: ref = %+v, %v, want @kitty-4001/2", ref, err)
	}
	if ref, err := findPanel(h, listed(t, h), "99"); err != nil || !ref.IsZero() {
		t.Errorf("unknown window: ref = %+v, %v, want none", ref, err)
	}

	for _, own := range []string{"", "unix:@kitty-9999"} {
		h.SetOwnSocket(func() string { return own })
		if _, err := findPanel(h, listed(t, h), "3"); err == nil || !strings.Contains(err.Error(), "2 kitty processes") {
			t.Errorf("own socket %q: err = %v, want the id refused as held by two kitties", own, err)
		}
	}

	one, _ := host(t, "unix:@kitty-4000")
	one.SetOwnSocket(func() string { return "" })
	if ref, err := findPanel(one, listed(t, one), "3"); err != nil || ref.ID != "@kitty-4000/2" {
		t.Errorf("one kitty: ref = %+v, %v, want @kitty-4000/2", ref, err)
	}
}

// findPanel is the host's FindPanel, which hands back the id it is given:
// under kitty the view's window id is the runtime's panel.
func findPanel(h *kitty.Host, instances []revier.Instance, panel revier.PanelID) (revier.TargetRef, error) {
	ref, own, err := h.FindPanel(context.Background(), instances, panel)
	if own != panel {
		return ref, fmt.Errorf("FindPanel handed back panel %s for %s", own, panel)
	}
	return ref, err
}

// listed is the host's own listing, the one the core hands FindPanel.
func listed(t *testing.T, h *kitty.Host) []revier.Instance {
	t.Helper()
	instances, err := h.Instances(context.Background())
	if err != nil {
		t.Fatalf("Instances: %v", err)
	}
	return instances
}

// FindPanel reads the listing it is handed and lists nothing itself: the key
// press has already listed every kitty.
func TestFindPanelListsNothing(t *testing.T) {
	h, rec := host(t, "unix:@kitty-4000", "unix:@kitty-4001")
	h.SetOwnSocket(func() string { return "unix:@kitty-4001" })
	instances := listed(t, h)
	before := len(rec.all())
	if _, err := findPanel(h, instances, "3"); err != nil {
		t.Fatalf("FindPanel: %v", err)
	}
	if calls := rec.all()[before:]; len(calls) != 0 {
		t.Errorf("FindPanel ran %+v, want no kitten call", calls)
	}
}

// An OS window closes as every kitty window in it, across its tabs, in one
// call on its own process's socket.
func TestCloseClosesEveryWindowOfTheOSWindow(t *testing.T) {
	h, rec := host(t, "unix:@kitty-4000")
	if err := h.Close(context.Background(), revier.TargetRef{Host: "kitty", ID: "@kitty-4000/2"}); err != nil {
		t.Fatalf("Close: %v", err)
	}
	calls := rec.all()
	last := calls[len(calls)-1]
	if got := strings.Join(last.args, " "); last.socket != "unix:@kitty-4000" || got != "close-window --match id:2 or id:3 or id:4" {
		t.Errorf("last call = %q on %s, want windows 2, 3 and 4 closed", got, last.socket)
	}
	if err := h.Close(context.Background(), revier.TargetRef{Host: "kitty", ID: "@kitty-4000/7"}); err == nil {
		t.Error("Close of an OS window ls does not list succeeded")
	}
}

// A panel closes as its one kitty window.
func TestClosePanelClosesOneWindow(t *testing.T) {
	h, rec := host(t, "unix:@kitty-4000")
	if err := h.ClosePanel(context.Background(), revier.TargetRef{Host: "kitty", ID: "@kitty-4000/2"}, "3"); err != nil {
		t.Fatalf("ClosePanel: %v", err)
	}
	calls := rec.all()
	if got := strings.Join(calls[len(calls)-1].args, " "); got != "close-window --match id:3" {
		t.Errorf("last call = %q, want window 3 closed", got)
	}
}

// Each panel carries the id of the kitty tab that holds it, so the core can
// tell a panel group's windows from the other tabs' windows.
func TestPanelsCarryTheirTab(t *testing.T) {
	h, _ := host(t, "unix:@kitty-4000")
	got, err := h.Instances(context.Background())
	if err != nil {
		t.Fatalf("Instances: %v", err)
	}
	var tabs []string
	for _, p := range got[1].Panels {
		tabs = append(tabs, p.ID.String()+"@"+p.Tab)
	}
	if want := []string{"2@2", "3@2", "4@3"}; !slices.Equal(tabs, want) {
		t.Errorf("panels = %v, want %v", tabs, want)
	}
}

// Every foreground process is walked up to its window's root. A parent the
// walks share is read once per listing, not once per walk.
func TestInstancesReadsEachParentOncePerListing(t *testing.T) {
	h, _ := host(t, "unix:@kitty-4000")
	reads := map[int]int{}
	h.SetParents(func(pid int) (int, bool) {
		reads[pid]++
		ppid, ok := parents[pid]
		return ppid, ok
	})
	listed(t, h)
	if len(reads) == 0 {
		t.Fatal("no parent read: the fixture no longer exercises the walk")
	}
	for pid, n := range reads {
		if n > 1 {
			t.Errorf("parent of %d read %d times in one listing, want once", pid, n)
		}
	}
}

// A tab of several panels whose first window kitty will not make current
// again still opens: the action only decides which window the tab is titled
// after and lands on, so its failure is logged and every window that started
// stays, for Open and for OpenTab alike.
func TestAFailedFirstWindowActionFailsNoLaunch(t *testing.T) {
	logged := testenv.CaptureLog(t)
	h := newHost()
	h.SetSockets(func() []string { return []string{"unix:/run/user/1000/revier-kitty-4000"} })
	h.SetRunner(func(_ context.Context, _, _ string, args ...string) ([]byte, error) {
		switch args[0] {
		case "launch":
			if strings.Contains(strings.Join(args, " "), "--type=os-window") {
				return []byte("7\n"), nil
			}
			return []byte("8\n"), nil
		case "set-window-title":
			return nil, nil
		case "action":
			return nil, errors.New("no such action")
		case "ls":
			return json.Marshal([]map[string]any{{
				"id": 3, "wm_name": "session:demo", "wm_class": "kitty",
				"tabs": []map[string]any{{"is_active": true, "windows": []map[string]any{{"id": 7, "is_active": true}, {"id": 8}}}},
			}})
		}
		t.Errorf("unexpected call %v", args)
		return nil, nil
	})
	panels := []revier.PanelSpec{{Kind: revier.PanelAgent, Command: []string{"claude"}}, {Kind: revier.PanelShell}}
	if _, err := h.Open(t.Context(), revier.Realization{Name: "session:demo", Panels: panels}); err != nil {
		t.Errorf("Open: %v, want the launch to stand", err)
	}
	if _, err := h.OpenTab(t.Context(), revier.TargetRef{Host: "kitty", ID: "/run/user/1000/revier-kitty-4000/3"}, revier.Realization{Panels: panels}, nil); err != nil {
		t.Errorf("OpenTab: %v, want the tab to stand", err)
	}
	if n := strings.Count(logged.String(), `"msg":"kitty: first window current"`); n != 2 {
		t.Errorf("logged %d lines of the failed action, want 2:\n%s", n, logged)
	}
}
