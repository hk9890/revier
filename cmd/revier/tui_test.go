package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"golang.org/x/sys/unix"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/state"
	"github.com/hk9890/revier/internal/testenv"
	"github.com/hk9890/revier/internal/tui"
	"github.com/hk9890/revier/pkg/revier"
)

// The surface opens on the project of the directory it was started in, and
// then runs in the home directory, so what it starts later never inherits a
// directory that may be removed under it.
func TestTUIStartOpensOnItsDirectoryThenLeavesForHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	project := t.TempDir()
	worktree := filepath.Join(project, "worktree")
	if err := os.Mkdir(worktree, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(worktree)

	start, popup, _ := tuiStart(tuiApp(project))
	if start != "demo" || popup {
		t.Errorf("start = %q, popup = %v; want demo, false", start, popup)
	}
	if got := cwd(t); got != resolved(t, home) {
		t.Errorf("cwd = %s, want the home directory %s", got, home)
	}
}

// The popup takes its project from the environment, and leaves its directory
// as the surface does.
func TestTUIStartInThePopupLeavesForHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv(core.PopupEnv, "demo")
	t.Setenv(core.PopupAgentEnv, "demo:home:245")
	t.Chdir(t.TempDir())

	start, popup, pick := tuiStart(tuiApp(t.TempDir()))
	if start != "demo" || !popup || pick != (core.PopupPick{Agent: "demo:home:245"}) {
		t.Errorf("start = %q, popup = %v, pick = %+v; want demo, true and the agent", start, popup, pick)
	}
	for _, name := range []string{core.PopupEnv, core.PopupAgentEnv} {
		if _, set := os.LookupEnv(name); set {
			t.Errorf("%s is still set, so what the popup launches takes itself for the popup", name)
		}
	}
	if got := cwd(t); got != resolved(t, home) {
		t.Errorf("cwd = %s, want the home directory %s", got, home)
	}
}

// A home directory that does not exist leaves the surface in the root, which
// cannot be removed under it.
func TestTUIStartWithoutAHomeLeavesForTheRoot(t *testing.T) {
	t.Setenv("HOME", filepath.Join(t.TempDir(), "gone"))
	t.Chdir(t.TempDir())

	tuiStart(tuiApp(t.TempDir()))
	if got := cwd(t); got != "/" {
		t.Errorf("cwd = %s, want /", got)
	}
}

// program is a surface that runs first as soon as it is up.
type program struct{ first tea.Cmd }

func (p program) Init() tea.Cmd                       { return p.first }
func (p program) Update(tea.Msg) (tea.Model, tea.Cmd) { return p, nil }
func (p program) View() tea.View                      { return tea.NewView("") }

// surfaceOf runs a surface that runs first, with no terminal.
func surfaceOf(first tea.Cmd) error {
	return runSurface(program{first: first}, tea.WithInput(nil), tea.WithOutput(io.Discard))
}

// signalled sends the test process a signal, as a terminal that closes does.
func signalled(t *testing.T, sig syscall.Signal) {
	t.Helper()
	if err := syscall.Kill(os.Getpid(), sig); err != nil {
		t.Errorf("kill: %v", err)
	}
}

// wantSignal asserts a surface that ended by sig, with the status a shell
// gives that signal and nothing left to print.
func wantSignal(t *testing.T, err error, sig syscall.Signal) {
	t.Helper()
	var ended signalEnd
	if !errors.As(err, &ended) || ended.sig != sig {
		t.Fatalf("%v: runSurface = %v, want the signal named", sig, err)
	}
	if status, say := outcome(err); status != 128+int(sig) || say {
		t.Errorf("%v: outcome = %d, %v; want %d and nothing printed", sig, status, say, 128+int(sig))
	}
}

// A terminal that closes hangs the surface up. The surface ends and says
// which signal ended it, so the log line of the process names it.
func TestASignalEndsTheSurfaceAndIsNamed(t *testing.T) {
	for _, sig := range []syscall.Signal{syscall.SIGHUP, syscall.SIGTERM} {
		err := surfaceOf(func() tea.Msg {
			signalled(t, sig)
			return nil
		})
		wantSignal(t, err, sig)
	}
}

// styled is a surface that draws one bold, coloured word, then quits.
type styled struct{}

func (styled) Init() tea.Cmd {
	return tea.Tick(50*time.Millisecond, func(time.Time) tea.Msg { return tea.QuitMsg{} })
}
func (styled) Update(tea.Msg) (tea.Model, tea.Cmd) { return styled{}, nil }
func (styled) View() tea.View {
	return tea.NewView(lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#ff0000")).Render("word"))
}

// NO_COLOR with any value that is not empty draws no colour, and keeps bold.
func TestNoColorWithAnyValueDrawsNoColour(t *testing.T) {
	for _, v := range []string{"1", "yes"} {
		var out bytes.Buffer
		opts := append(colourOf(func(string) string { return v }), tea.WithInput(nil), tea.WithOutput(&out), tea.WithWindowSize(20, 2))
		if err := runSurface(styled{}, opts...); err != nil {
			t.Fatalf("NO_COLOR=%s: runSurface = %v", v, err)
		}
		got := out.String()
		if !strings.Contains(got, "word") || !strings.Contains(got, "\x1b[1m") {
			t.Errorf("NO_COLOR=%s: output %q, want the word in bold", v, got)
		}
		if strings.Contains(got, "38;") {
			t.Errorf("NO_COLOR=%s: output %q has a colour", v, got)
		}
	}
	if opts := colourOf(func(string) string { return "" }); opts != nil {
		t.Errorf("colourOf(no NO_COLOR) = %v, want no option", opts)
	}
}

// tabsOf is what the terminal does with a tab.
func tabsOf(t *testing.T, tty *os.File) uint32 {
	t.Helper()
	modes, err := unix.IoctlGetTermios(int(tty.Fd()), unix.TCGETS)
	if err != nil {
		t.Fatal(err)
	}
	return modes.Oflag & unix.TABDLY
}

// looks is a command that reads what the terminal it holds does with a tab.
type looks struct {
	t    *testing.T
	tty  *os.File
	tabs *uint32
}

func (looks) SetStdin(io.Reader)  {}
func (looks) SetStdout(io.Writer) {}
func (looks) SetStderr(io.Writer) {}
func (c looks) Run() error {
	*c.tabs = tabsOf(c.t, c.tty)
	return nil
}

// moving is a surface of a line over a row with an icon and a name. It runs
// first, whose message is true, changes the line and recolours the name, then
// quits.
type moving struct {
	first tea.Cmd
	on    bool
}

func (m moving) Init() tea.Cmd { return m.first }

func (m moving) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg {
	case true:
		return m, tea.Tick(50*time.Millisecond, func(time.Time) tea.Msg { return false })
	case false:
		m.on = true
		return m, tea.Tick(50*time.Millisecond, func(time.Time) tea.Msg { return tea.QuitMsg{} })
	}
	return m, nil
}

func (m moving) View() tea.View {
	mark := lipgloss.NewStyle().Bold(m.on)
	v := tea.NewView(mark.Render("over it") + "\n      " + lipgloss.NewStyle().Faint(true).Render("\uf07b ") + mark.Render("name"))
	v.AltScreen = true
	return v
}

// The surface moves the cursor with no tab character. kitty draws an icon two
// cells wide only where a space follows it, and a tab over that space takes the
// space's place: the icon then shrinks to one cell. A command that holds the
// terminal has the terminal's own tabs, and so has the shell at the end.
func TestTheSurfaceMovesTheCursorWithNoTab(t *testing.T) {
	master, tty, err := openTerminal()
	if err != nil {
		t.Skip("no terminal here:", err)
	}
	defer func() { _ = master.Close() }()
	if err := unix.IoctlSetWinsize(int(tty.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Col: 100, Row: 5}); err != nil {
		t.Fatal(err)
	}
	var out lockedBuffer
	go func() { _, _ = io.Copy(&out, master) }()
	stdin, stdout := os.Stdin, os.Stdout
	os.Stdin, os.Stdout = tty, tty
	held := uint32(unix.TABDLY)
	first := tui.Exec(looks{t: t, tty: tty, tabs: &held}, func(error) tea.Msg { return true })
	err = runSurface(moving{first: first}, tea.WithColorProfile(colorprofile.TrueColor))
	os.Stdin, os.Stdout = stdin, stdout
	if err != nil {
		t.Errorf("runSurface = %v", err)
	}
	if after := tabsOf(t, tty); held != unix.TAB0 || after != unix.TAB0 {
		t.Errorf("tabs under a command %#o, and at the end %#o; want the terminal's own", held, after)
	}
	// The program can still read tty, so it stays open.
	if _, err := tty.WriteString("the end"); err != nil {
		t.Fatal(err)
	}
	testenv.Eventually(t, "all the surface drew", func() bool { return strings.Contains(out.String(), "the end") })
	if got := out.String(); !strings.Contains(got, "\x1b[1mname") || strings.Contains(got, "\t") {
		t.Errorf("the surface drew %q, want the name recoloured and no tab", got)
	}
}

// A surface the user quits ended by no signal.
func TestAQuitSurfaceNamesNoSignal(t *testing.T) {
	if err := surfaceOf(tea.Quit); err != nil {
		t.Errorf("runSurface = %v, want a clean end", err)
	}
}

// ctrl+c in the assistant interrupts that command, and
// the terminal sends the surface the same interrupt. The surface goes on: it
// ends when it is quit, and names no signal.
func TestAnInterruptDoesNotEndTheSurface(t *testing.T) {
	err := surfaceOf(tea.Sequence(
		func() tea.Msg {
			signalled(t, syscall.SIGINT)
			return nil
		},
		tea.Tick(100*time.Millisecond, func(time.Time) tea.Msg { return tea.QuitMsg{} }),
	))
	if err != nil {
		t.Errorf("runSurface = %v, want a clean end", err)
	}
}

// holds is a command that holds the terminal and outlives the signal that
// ended the surface, as a program that ignores a hangup does.
type holds struct {
	t       *testing.T
	release <-chan struct{}
}

func (holds) SetStdin(io.Reader)  {}
func (holds) SetStdout(io.Writer) {}
func (holds) SetStderr(io.Writer) {}
func (c holds) Run() error {
	signalled(c.t, syscall.SIGHUP)
	<-c.release
	return nil
}

// The surface whose terminal closed ends, with its line in the log, when the
// command that held the terminal goes on.
func TestASignalEndsTheSurfaceUnderACommandThatGoesOn(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	// The program reads its input again when the command ends, so it has one.
	in, out, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = in.Close()
		_ = out.Close()
	}()
	first := tui.Exec(holds{t: t, release: release}, func(error) tea.Msg { return nil })
	start := time.Now()
	wantSignal(t, runSurface(program{first: first}, tea.WithInput(in), tea.WithOutput(io.Discard)), syscall.SIGHUP)
	if took := time.Since(start); took >= 2*quitWait {
		t.Errorf("runSurface took %v, want it to end after one quitWait (%v): the command holds the terminal, so nothing is killed", took, quitWait)
	}
}

// endsOn is a command that holds the terminal and ends on the signal that
// ends the surface, as a program does when the process group is terminated.
type endsOn struct {
	t   *testing.T
	sig syscall.Signal
}

func (endsOn) SetStdin(io.Reader)  {}
func (endsOn) SetStdout(io.Writer) {}
func (endsOn) SetStderr(io.Writer) {}
func (c endsOn) Run() error {
	signalled(c.t, c.sig)
	return nil
}

// The surface whose command ended on the same signal takes the terminal
// back and then quits through its event loop, before quitWait runs out.
// Under -race, a surface that ends the program from the signal's goroutine
// races with the event loop taking the terminal back.
func TestASignalEndsTheSurfaceAfterTheCommandItEnded(t *testing.T) {
	in, out, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = in.Close()
		_ = out.Close()
	}()
	first := tui.Exec(endsOn{t: t, sig: syscall.SIGTERM}, func(error) tea.Msg { return nil })
	start := time.Now()
	wantSignal(t, runSurface(program{first: first}, tea.WithInput(in), tea.WithOutput(io.Discard)), syscall.SIGTERM)
	if took := time.Since(start); took >= quitWait {
		t.Errorf("runSurface took %v, want it to quit before quitWait (%v)", took, quitWait)
	}
}

// busyMsg keeps the surface's Update busy past quitWait.
type busyMsg struct{}

// busy is a surface that is signalled while its Update is busy past
// quitWait. The signal comes from inside that Update, so the quit it sends
// reaches the event loop only after the busy Update returns.
type busy struct{ t *testing.T }

func (b busy) Init() tea.Cmd {
	return func() tea.Msg { return busyMsg{} }
}

func (b busy) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if _, ok := msg.(busyMsg); ok {
		signalled(b.t, syscall.SIGTERM)
		time.Sleep(quitWait * 3 / 2)
	}
	return b, nil
}

func (busy) View() tea.View { return tea.NewView("") }

// A surface that holds the terminal itself gets past quitWait to quit
// through its event loop and give the terminal back, and is not killed: a
// kill comes after a second quitWait.
func TestASignalWaitsPastQuitWaitForABusySurface(t *testing.T) {
	start := time.Now()
	wantSignal(t, runSurface(busy{t: t}, tea.WithInput(nil), tea.WithOutput(io.Discard)), syscall.SIGTERM)
	if took := time.Since(start); took < quitWait*3/2 || took >= 2*quitWait {
		t.Errorf("runSurface took %v, want the busy Update's %v and less than two quitWaits", took, quitWait*3/2)
	}
}

// boundedRuntime records whether the survey listed it under a deadline.
type boundedRuntime struct {
	*hosttest.FakeRuntime
	bounded bool
}

func (r *boundedRuntime) Instances(ctx context.Context) ([]revier.Instance, error) {
	_, r.bounded = ctx.Deadline()
	return r.FakeRuntime.Instances(ctx)
}

// `revier | grep` prints the table under the bound `revier list` has: a host
// that hangs must not block the pipe for good.
func TestThePipedTableHasTheBoundOfList(t *testing.T) {
	rt := &boundedRuntime{FakeRuntime: hosttest.NewRuntime("hc")}
	a := tuiApp(t.TempDir())
	a.stateRoot = t.TempDir()
	a.core = &core.Core{Runtime: rt, View: rt}
	withState(t, a, &state.State{})

	ctx, cancel := context.WithTimeout(context.Background(), commandWait)
	defer cancel()
	output(t, a, func() error { return cmdTUI(ctx, a) })
	if !rt.bounded {
		t.Error("the piped table surveyed with no deadline")
	}
}
