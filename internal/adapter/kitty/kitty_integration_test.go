//go:build integration

// Layer L3: the kitten @ ls parser and the remote-control sequences, against
// recorded output and a recording runner. No kitty, no display. The fixture is
// the shape kitty 0.48 emits, reduced to the fields the host reads and
// sanitised: real output carries the user's window titles and paths.
package kitty_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/hk9890/revier/internal/adapter/kitty"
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
