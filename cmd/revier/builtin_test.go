package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/hk9890/revier/internal/adapter/claude"
	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/state"
	"github.com/hk9890/revier/internal/testenv"
	"github.com/hk9890/revier/pkg/revier"
)

// A runtime starts the panel in its own environment, so the roots this
// command resolved go with the panel's command, in full: the agent edits the
// configuration the surface reads, and starts in the project's directory.
func TestTheAssistantRunsWithTheRootsItWasGiven(t *testing.T) {
	here, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	st := t.TempDir()
	p, err := assistProject("cfg", st)
	if err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(p.Path); err != nil || !info.IsDir() {
		t.Fatalf("the assistant's directory %s is not there: %v", p.Path, err)
	}
	tab := slices.IndexFunc(p.Targets, func(t revier.Target) bool { return t.Name == "agent" })
	command := p.Targets[tab].Runtime.Panels[0].Command
	for _, want := range []string{"REVIER_CONFIG_HOME=" + filepath.Join(here, "cfg"), "REVIER_STATE_HOME=" + st} {
		if !slices.Contains(command, want) {
			t.Errorf("panel command = %q, want %q in it", command, want)
		}
	}
	if !slices.Equal(command[len(command)-2:], []string{"assist", "--exec"}) {
		t.Errorf("panel command = %q, want it to end in assist --exec", command)
	}
}

// The panel runs env first, and a runtime titles an untitled panel after its
// command's first word: the assistant's row said "env" as what the agent is
// on. Its title is the one Claude gives itself before it has a summary,
// which the probe reads as none, so the row shows the harness, dimmed.
func TestTheAssistantsPanelIsTitledAsNoSummary(t *testing.T) {
	p, err := assistProject("cfg", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	tab := slices.IndexFunc(p.Targets, func(t revier.Target) bool { return t.Name == "agent" })
	title := p.Targets[tab].Runtime.Panels[0].Title
	if title == "" || claude.Activity(title) != "" {
		t.Errorf("panel title = %q, want a title the probe reads as no summary", title)
	}
}

// The assistant is no project of the user's: a list of it alone still says
// where to add one.
func TestAListOfTheAssistantAloneSaysWhereToAddOne(t *testing.T) {
	configRoot(t, "", nil)
	builtin := config.Builtin(t.TempDir(), []string{"/bin/revier", "assist", "--exec"}, "")
	c := &core.Core{Runtime: hosttest.NewRuntime("hc"), Window: hosttest.New("gnome")}
	a := withState(t, &app{cfg: &config.Config{}, projects: []core.Project{builtin}, assistant: builtin, stateRoot: t.TempDir(), core: c}, &state.State{})

	out := output(t, a, func() error { return cmdList(context.Background(), a, nil) })
	if !strings.Contains(out, string(config.Assistant)) || !strings.Contains(out, "no projects. add one") {
		t.Errorf("list = %q, want the assistant's row and where to add a project", out)
	}
}

// A failure of --exec is returned at once on a terminal too, with its own exit
// status.
func TestAssistExecWithNoAgentFailsAtOnce(t *testing.T) {
	configRoot(t, "", nil)
	t.Setenv("REVIER_STATE_HOME", t.TempDir())
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	t.Setenv("HC_TERMINAL_ID", "")
	testenv.NoTools(t)
	master, tty, err := openTerminal()
	if err != nil {
		t.Skip(err)
	}
	was := os.Stdin
	os.Stdin = tty
	failed := make(chan error, 1)
	go func() { failed <- run(&strings.Builder{}, []string{"assist", "--exec"}) }()
	select {
	case err = <-failed:
	case <-time.After(10 * time.Second):
		t.Error("assist --exec waits for a key")
		_, _ = master.WriteString("\n")
		err = <-failed
	}
	os.Stdin = was
	_ = tty.Close()
	_ = master.Close()
	if !errors.Is(err, errNoAssistant) {
		t.Errorf("err = %v, want %v", err, errNoAssistant)
	}
}

// In hc's terminal, a failure of --exec is said once and the program goes on for
// a while: an open refuses a panel whose program has ended, and shows no window.
// It takes no key, as the window holds a panel whose program ended.
func TestAssistExecInAPanelSaysOnceWhyItFailed(t *testing.T) {
	configRoot(t, "", nil)
	t.Setenv("REVIER_STATE_HOME", t.TempDir())
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	t.Setenv("HC_TERMINAL_ID", "t1")
	testenv.NoTools(t)
	stays, attach := panelStays, panelAttach
	t.Cleanup(func() { panelStays, panelAttach = stays, attach })
	panelStays, panelAttach = 100*time.Millisecond, 100*time.Millisecond

	for _, exec := range []string{"--exec", "-exec", "--exec=true"} {
		start := time.Now()
		printed, err := stderrOf(t, func() error { return run(&strings.Builder{}, []string{"assist", exec}) })
		if took := time.Since(start); took < panelAttach+panelStays {
			t.Errorf("%s: the program ended after %v, want it to stay %v", exec, took, panelAttach+panelStays)
		}
		if status, say := outcome(err); status != exitNoAssistant || say || strings.Count(printed, errNoAssistant.Error()) != 1 {
			t.Errorf("%s: outcome = %d, %v, printed %q; want %d and the reason once", exec, status, say, printed, exitNoAssistant)
		}
	}
}

// The wait for the window ends once one resized the terminal, as an attach does.
func TestAFailedPanelEndsSoonAfterItsWindowCame(t *testing.T) {
	stays, attach := panelStays, panelAttach
	t.Cleanup(func() { panelStays, panelAttach = stays, attach })
	panelStays, panelAttach = 0, time.Minute
	resize := time.AfterFunc(200*time.Millisecond, func() { _ = syscall.Kill(os.Getpid(), syscall.SIGWINCH) })
	defer resize.Stop()
	start := time.Now()
	if _, err := stderrOf(t, func() error { return saidInPanel(errNoAssistant) }); !errors.Is(err, errNoAssistant) {
		t.Errorf("err = %v, want %v", err, errNoAssistant)
	}
	if took := time.Since(start); took < 100*time.Millisecond || took > 30*time.Second {
		t.Errorf("the panel ended after %v, want it just after the resize", took)
	}
}
