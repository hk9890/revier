//go:build live

// Layer L4 for `revier agent new` against a real hc core, shown in a fake
// view. An agent tab is a tab, and on hc a tab is the
// terminals of the workspace that share a tab's token.
package main

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/events"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/testenv"
	"github.com/hk9890/revier/pkg/revier"
)

// The agent opens in a new tab of the workspace, on the conversation and in
// the directory the command names, with the declared shell split beside it,
// and the view shows it current.
func TestAgentNewOpensATabInTheWorkspace(t *testing.T) {
	args := work(t)
	agent := strings.TrimSuffix(args, ".args")
	dir := t.TempDir()

	fileConversation(t, "abc-123")
	if err := run(io.Discard, []string{"agent", "new", "-p", "work", "--resume", "abc-123", "--dir", dir}); err != nil {
		t.Fatalf("agent new: %v", err)
	}
	// The declared agent writes its own line whenever it gets to run, before
	// or after this one, so the new agent is its line among the lines.
	want := dir + " --resume abc-123"
	testenv.Eventually(t, "an agent started as "+want, func() bool {
		read, _ := os.ReadFile(agent + ".started")
		return slices.Contains(strings.Split(strings.TrimSpace(string(read)), "\n"), want)
	})
	work := instance(t, "work")
	got := tabs(work)
	if len(got) != 2 || len(got[1]) != 2 {
		t.Fatalf("tabs = %+v, want the layout and a second tab of agent and shell", got)
	}
	if cur, _ := liveView.FocusedPanel(t.Context(), work.Ref); cur != got[1][0].ID {
		t.Errorf("current panel %s, want the new agent %s", cur, got[1][0].ID)
	}
}

// A tab that opened is an event of the project and the workspace it opened in,
// with the conversation and the directory it was started on.
func TestANewAgentAndANewShellAreEvents(t *testing.T) {
	work(t)
	root := os.Getenv("REVIER_STATE_HOME")
	// The presses that opened the workspace are events of their own.
	since := time.Now()
	dir := t.TempDir()

	fileConversation(t, "abc-123")
	if err := run(io.Discard, []string{"agent", "new", "-p", "work", "--resume", "abc-123", "--dir", dir}); err != nil {
		t.Fatalf("agent new: %v", err)
	}
	if err := run(io.Discard, []string{"shell", "new", "-p", "work"}); err != nil {
		t.Fatalf("shell new: %v", err)
	}

	got, err := events.Read(root, since)
	if err != nil {
		t.Fatal(err)
	}
	for i := range got {
		got[i].Time = time.Time{}
	}
	want := []revier.Event{
		{Kind: revier.EventAgentNew, Project: "work", Target: "home", Session: "abc-123", Dir: dir},
		{Kind: revier.EventShellNew, Project: "work", Target: "home"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("events = %+v, want %+v", got, want)
	}
}

// Bringing an agent to the front from the command line is the event a press
// on it in the surface is.
func TestAnAgentFocusIsAGoAgentEvent(t *testing.T) {
	work(t)
	root := os.Getenv("REVIER_STATE_HOME")
	// The presses that opened the workspace are events of their own.
	since := time.Now()

	if err := run(io.Discard, []string{"agent", "focus", "work"}); err != nil {
		t.Fatalf("agent focus: %v", err)
	}

	got, err := events.Read(root, since)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Kind != revier.EventGoAgent || got[0].Project != "work" {
		t.Errorf("events = %+v, want one go agent of work", got)
	}
}

// A panel no workspace holds is named where no view opens a tab beside it.
func TestAgentNewNamesAPanelNoWorkspaceHolds(t *testing.T) {
	work(t)
	noView(t)
	err := run(io.Discard, []string{"agent", "new", "--panel", "t999"})
	if err == nil || !strings.Contains(err.Error(), "t999") {
		t.Errorf("err = %v, want the unknown panel named", err)
	}
}

// With outside "agent", in a window of the view's that shows no workspace,
// the agent key opens a tab of the view's own beside it that runs
// config.toml's first named agent, a named agent's key that agent, and the
// shell key a plain shell tab; hc starts none of them.
func TestAgentNewOutsideAWorkspaceRunsTheConfiguredAgent(t *testing.T) {
	scratch(t)
	root := os.Getenv("REVIER_CONFIG_HOME")
	cfg, err := os.OpenFile(config.File(root), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, err = cfg.WriteString("[terminal]\noutside = \"agent\"\n" +
		"[[agent]]\nname = \"first\"\ncommand = [\"first-agent\"]\n" +
		"[[agent]]\nname = \"second\"\ncommand = [\"second-agent\"]\n")
	_ = cfg.Close()
	if err != nil {
		t.Fatal(err)
	}

	for _, args := range [][]string{{"agent", "new", "--panel", "7"}, {"agent", "new", "second", "--panel", "7"}, {"shell", "new", "--panel", "7"}} {
		if err := run(io.Discard, args); err != nil {
			t.Fatalf("%s: %v", strings.Join(args, " "), err)
		}
	}
	var got []string
	for _, tab := range liveView.Beside {
		got = append(got, string(tab.Panel)+" "+string(tab.Spec.Kind)+" "+strings.Join(tab.Spec.Command, " "))
	}
	if want := []string{"7 agent first-agent", "7 agent second-agent", "7 shell "}; !slices.Equal(got, want) {
		t.Errorf("tabs beside the window = %q, want %q", got, want)
	}
	if n := len(instances(t)); n != 0 {
		t.Errorf("hc runs %d instances, want none: the tabs are the view's own", n)
	}
}

// A project's agent new needs its workspace open.
func TestAgentNewNeedsTheWorkspaceOpen(t *testing.T) {
	work(t)
	reboot(t)
	err := run(io.Discard, []string{"agent", "new", "-p", "work"})
	if err == nil || !strings.Contains(err.Error(), "not open") {
		t.Errorf("err = %v, want the workspace named as not open", err)
	}
}

// After a full shutdown, --no-focus starts the workspace on hc with no window,
// prints the address of the agent it added beside the layout's, and says on
// stderr that it started it. The shutdown stays on record, and the restore names
// the conversation it does not resume, once every agent there names its own. The next open shows every tab in one
// window.
func TestAgentNewNoFocusStartsAClosedProjectInNoWindow(t *testing.T) {
	work(t)
	agentStatus(t, "idle")
	capture(t, "shutdown")
	liveView = hosttest.NewView("kitty") // its windows went with their terminals

	var address string
	said, err := stderrOf(t, func() error {
		address = strings.TrimSpace(capture(t, "agent", "new", "-p", "work", "--no-focus"))
		return nil
	})
	if err != nil || said != "revier: work:home was not open: started with no window\n" {
		t.Errorf("stderr = %q, %v; want the workspace said started", said, err)
	}
	workspace := instance(t, "work")
	got := tabs(workspace)
	if len(got) != 2 || len(got[1]) != 2 || address != "work:home:"+string(got[1][0].ID) {
		t.Fatalf("address %q, tabs = %+v; want the layout, and the agent of the address beside a shell", address, got)
	}
	testenv.Eventually(t, "the layout's agent and the new one", func() bool { return len(agentPanes(t)) == 2 })
	if focused, _ := liveView.Focused(t.Context()); len(liveView.Opened) != 0 || !focused.IsZero() {
		t.Errorf("windows opened %v, focused %v; want none", liveView.Opened, focused)
	}
	if shutDownOnRecord(t) == nil {
		t.Error("no shutdown on record, want it kept for the restore")
	}

	if out := capture(t, "session", "restore", "--dry-run"); !strings.Contains(out, "running, unknown whether an agent holds 1 conversation: abc-123") {
		t.Errorf("restore --dry-run printed %q, want no claim while the new agents name no conversation", out)
	}
	for _, pid := range agentPanes(t) {
		listConversation(t, pid, "new-"+pid, "")
	}
	if out := capture(t, "session", "restore", "--dry-run"); !strings.Contains(out, "running, 1 conversation not resumed: abc-123") {
		t.Errorf("restore --dry-run printed %q, want the conversation it leaves named", out)
	}
	capture(t, "open", "work")
	if shown, _ := liveView.Showing(workspace.Ref); len(liveView.Opened) != 1 || len(shown) != len(workspace.Panels) {
		t.Errorf("windows opened %v, panels shown %v; want one window with all %d", liveView.Opened, shown, len(workspace.Panels))
	}
	if shutDownOnRecord(t) != nil {
		t.Error("the shutdown is on record after the open, want it ended")
	}
}

// threeAgentsAtOnce runs `revier agent new --no-focus` in work in three
// processes at once, each of which must print an address of its own.
func threeAgentsAtOnce(t *testing.T) {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "revier")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	var wg sync.WaitGroup
	outs, errs := make([]string, 3), make([]error, 3)
	for i := range outs {
		wg.Go(func() {
			out, err := exec.Command(bin, "agent", "new", "-p", "work", "--no-focus").Output()
			outs[i], errs[i] = strings.TrimSpace(string(out)), err
		})
	}
	wg.Wait()
	slices.Sort(outs)
	if slices.ContainsFunc(errs, func(err error) bool { return err != nil }) || len(slices.Compact(slices.Clone(outs))) != 3 {
		t.Fatalf("addresses %q, errors %v; want three addresses", outs, errs)
	}
}

// uncloned makes work a project that is not open and whose checkout, the
// returned path, is not on this machine; its git_url is a bare repository.
func uncloned(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("MISE_STATE_DIR", t.TempDir())
	work(t)
	reboot(t)
	origin := bareRepo(t)
	file := filepath.Join(config.ProjectsDir(os.Getenv("REVIER_CONFIG_HOME")), "work.toml")
	body, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "work")
	was := config.LoadProject(file, config.Inherited{}).Path
	text := "git_url = \"" + origin + "\"\n" + strings.ReplaceAll(string(body), was, path)
	if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// --no-focus clones a missing checkout and starts the workspace in it. The
// address is alone on stdout, and stderr says what is cloned.
func TestAgentNewNoFocusClonesAMissingCheckout(t *testing.T) {
	path := uncloned(t)
	var address string
	said, _ := stderrOf(t, func() error {
		address = capture(t, "agent", "new", "-p", "work", "--no-focus")
		return nil
	})
	got := tabs(instance(t, "work"))
	if len(got) != 2 || address != "work:home:"+string(got[1][0].ID)+"\n" {
		t.Errorf("stdout = %q, tabs = %+v; want the address of the added agent alone", address, got)
	}
	if !strings.Contains(said, path+" is not on this machine; cloning ") || !strings.HasSuffix(said, "revier: work:home was not open: started with no window\n") {
		t.Errorf("stderr = %q, want the clone and the start said", said)
	}
	if _, err := os.Stat(filepath.Join(path, "README")); err != nil {
		t.Errorf("no checkout: %v", err)
	}
}

// A SIGTERM during the clone ends the command once git has cleaned up, as the
// clone's lock holds until then. One while mise trusts the checkout ends mise.
func TestASIGTERMEndsAnAgentNewThatClones(t *testing.T) {
	path := uncloned(t)
	noView(t)
	bin := filepath.Join(t.TempDir(), "revier")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	reached := filepath.Join(t.TempDir(), "reached")
	endAtReached := func() {
		t.Helper()
		_ = os.Remove(reached)
		asked := exec.Command(bin, "agent", "new", "-p", "work", "--no-focus")
		if err := asked.Start(); err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() { done <- asked.Wait() }()
		t.Cleanup(func() { _ = asked.Process.Kill() })
		testenv.Eventually(t, "the clone's step", func() bool { _, err := os.Stat(reached); return err == nil })
		if err := asked.Process.Signal(syscall.SIGTERM); err != nil {
			t.Fatal(err)
		}
		select {
		case err := <-done:
			if err == nil {
				t.Error("the ended command reported no error")
			}
		case <-time.After(20 * time.Second):
			t.Fatal("the command runs on after the SIGTERM")
		}
	}

	testenv.Tool(t, "git", "for last; do :; done\nmkdir \"$last\"\ntrap 'sleep 0.3; rmdir \"$last\"; exit 1' TERM\ntouch '"+reached+"'\nsleep 600 &\nwait")
	endAtReached()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("stat %s: %v, want the command to end after git removed it", path, err)
	}

	testenv.Tool(t, "git", "for last; do :; done\nmkdir \"$last\"")
	testenv.Tool(t, "mise", "touch '"+reached+"'\nexec sleep 600")
	endAtReached()
	if all := instances(t); len(all) != 0 {
		t.Errorf("instances = %+v, want nothing started", all)
	}
}

// Without --no-focus nothing is cloned, and neither is anything for an agent
// that is refused.
func TestARefusedAgentNewClonesNothing(t *testing.T) {
	path := uncloned(t)
	for want, args := range map[string][]string{
		"not open":          nil,
		"no agent named":    {"nobody", "--no-focus"},
		"cannot be resumed": {"--resume", "never-filed", "--no-focus"},
	} {
		err := run(io.Discard, append([]string{"agent", "new", "-p", "work"}, args...))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: err = %v, want %q", args, err, want)
		}
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("stat %s: %v, want no checkout", path, err)
	}
}

// Processes that ask at once for an agent in a project that is not cloned all
// get one, in one workspace over one checkout.
func TestConcurrentAgentsInAnUnclonedProjectAllStart(t *testing.T) {
	path := uncloned(t)
	noView(t)
	threeAgentsAtOnce(t)
	if all := instances(t); len(all) != 1 || len(all[0].Panels) != 8 {
		t.Errorf("instances = %+v, want one: the layout's agent and shell, and those of three tabs", all)
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil || len(entries) != 1 {
		t.Errorf("beside the checkout: %v, %v; want it alone", entries, err)
	}
}

// Processes that ask at once for an agent in one closed project make one
// workspace and one agent each. The view is none, so none reaches a window.
func TestConcurrentAgentsInAClosedProjectMakeOneWorkspace(t *testing.T) {
	work(t)
	reboot(t)
	noView(t)
	threeAgentsAtOnce(t)
	if all := instances(t); len(all) != 1 || len(all[0].Panels) != 8 {
		t.Errorf("instances = %+v, want one: the layout's agent and shell, and those of three tabs", all)
	}
}

// A refused agent starts no workspace.
func TestARefusedAgentNewLeavesAClosedProjectClosed(t *testing.T) {
	work(t)
	reboot(t)
	gone := filepath.Join(t.TempDir(), "gone")
	for want, args := range map[string][]string{
		"no agent named":    {"nobody"},
		"cannot be resumed": {"--resume", "never-filed"},
		"not a directory":   {"--dir", gone},
	} {
		err := run(io.Discard, append([]string{"agent", "new", "-p", "work", "--no-focus"}, args...))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: err = %v, want %q", args, err, want)
		}
	}
	if all := instances(t); len(all) != 0 {
		t.Errorf("instances = %+v, want none", all)
	}
}
