package main

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"github.com/hk9890/revier/internal/adapter/kitty"
	"github.com/hk9890/revier/internal/adapter/relay"
	"github.com/hk9890/revier/internal/adapter/ssh"
	"github.com/hk9890/revier/internal/build"
	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/fsutil"
	"github.com/hk9890/revier/internal/procgroup"
	"github.com/hk9890/revier/internal/tui"
	"github.com/hk9890/revier/pkg/revier"
)

// onFlag is the first argument of a run on another machine: its revier runs
// the command, and the windows it opens are on this desktop.
const onFlag = "--on"

// visitCmd is what the surface runs to show another machine in its place: `revier
// --on`, told whether the surface is the popup, and with each press of a desktop
// key over the popup as a line on file 3.
const visitCmd = "_visit"

// thereCmd is what `revier --on` runs on the machine. Its first argument is the
// version of the relay, so that a revier which does not know the command, or
// speaks another version, refuses and never runs without this desktop.
const thereCmd = "_there"

const thereUsage = "usage: revier _there <version> <socket> <instance in front, or -> [<command>..]"

// noFront is a command for no window in particular.
const noFront = "-"

// checkSocket is the socket of a run that greets no desktop: it only says
// whether the machine can be worked on.
const checkSocket = "check"

const onUsage = "usage: revier --on <machine> [<command> [<argument>..]]"

// remoteMachine is the host the user named, once it can be another machine.
func remoteMachine(host string) (*ssh.Remote, error) {
	if err := config.ValidHost(host); err != nil {
		return nil, err
	}
	if strings.Contains(host, "/") {
		return nil, fmt.Errorf("%q is no host name: a \"/\" ends the machine in what its windows carry", host)
	}
	if config.ThisMachine().Is(host) {
		return nil, fmt.Errorf("%s is this machine", host)
	}
	return ssh.New(host), nil
}

// cmdOn runs the revier of another machine, the TUI or one command, and draws
// its windows here until it ends. Its output and its exit status are the
// command's own.
func cmdOn(out io.Writer, args []string) error {
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		return errors.New(onUsage)
	}
	err := awayRun{host: args[0], command: args[1:], out: out}.on(context.Background())
	var end farEnd
	if len(args) == 1 && errors.As(err, &end) && end == tui.LeftForMachines {
		// No surface here waits to show the list.
		return nil
	}
	return err
}

// cmdVisit is visitCmd. Each line of presses is a desktop key pressed over the
// popup.
func cmdVisit(out io.Writer, args []string, presses io.Reader) error {
	if len(args) != 2 {
		return fmt.Errorf("usage: revier %s <machine> popup|terminal", visitCmd)
	}
	// The surface that waits ends this one with SIGTERM, and needs its terminal
	// back whole.
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM)
	defer stop()
	ctx, leave := context.WithCancel(ctx)
	defer leave()
	page, err := showConnecting(os.Stdin, out, args[0], leave)
	if err != nil {
		return endOfVisit(failedHere{err}, false)
	}
	defer page.end()
	pressed := make(chan string, 8)
	greeted := make(chan struct{})
	go func() {
		lines := bufio.NewScanner(presses)
		for lines.Scan() {
			// A key pressed before the machine's surface is there was pressed
			// over nothing: it would act on a row the person never saw.
			select {
			case <-greeted:
				pressed <- lines.Text()
			default:
			}
		}
	}()
	err = awayRun{host: args[0], page: page, out: out, visit: true, desktop: func(d *relay.Desktop) {
		d.Visit = true
		if args[1] == visitPopup {
			d.Popup, d.Presses = &core.Core{Window: d.Window}, pressed
		}
	}, greeted: func() { page.greeted.Store(true); close(greeted) }}.on(ctx)
	if page.left.Load() {
		return farEnd(tui.LeftConnecting)
	}
	return endOfVisit(err, page.greeted.Load())
}

// visitPopup is visitCmd's word for a surface that is the popup.
const visitPopup = "popup"

// reachFrom is what the surface runs to show a machine, itself the popup or
// not.
func reachFrom(popup bool) tui.Reach {
	in := "terminal"
	if popup {
		in = visitPopup
	}
	return func(ctx context.Context, host string) (*exec.Cmd, io.WriteCloser, error) {
		self, err := os.Executable()
		if err != nil {
			return nil, nil, err
		}
		r, w, err := os.Pipe()
		if err != nil {
			return nil, nil, err
		}
		c := exec.CommandContext(ctx, self, visitCmd, host, in)
		c.Cancel = func() error { return c.Process.Signal(syscall.SIGTERM) }
		c.ExtraFiles = []*os.File{r}
		return c, bothEnds{w, r}, nil
	}
}

// bothEnds is a pipe's end to write to, whose close closes the other one too,
// which a process started with it holds a copy of.
type bothEnds struct {
	io.WriteCloser
	other io.Closer
}

func (b bothEnds) Close() error { return errors.Join(b.WriteCloser.Close(), b.other.Close()) }

// awayRun is one run of another machine's revier: the TUI, or command. visit is
// one that shows its TUI in place of the surface here. desktop says more of this
// desktop than its windows, before the machine is asked, and greeted hears that
// it answered. front is the instance of the window here the command is for, by
// its id there, "" for none: the person can be in another window by the time
// the machine asks.
type awayRun struct {
	front   string
	host    string
	command []string
	page    *connecting // the terminal ssh gets in place of this one's; nil for none
	out     io.Writer
	errOut  io.Writer // what the command writes to stderr; nil is this one's own
	visit   bool
	desktop func(*relay.Desktop)
	greeted func()
}

// on runs it until it ends, or ctx does.
func (r awayRun) on(ctx context.Context) error {
	host := r.host
	remote, err := remoteMachine(host)
	if err != nil {
		return failedHere{err}
	}
	desktop, err := desktopFor(ctx, host)
	if err != nil {
		return failedHere{err}
	}
	if r.desktop != nil {
		r.desktop(desktop)
	}
	var failed atomic.Pointer[string]
	desktop.Failed = func(why string) { failed.Store(&why) }
	here, there, err := relaySockets()
	if err != nil {
		return failedHere{err}
	}
	ln, err := fsutil.ListenPrivate(here)
	if err != nil {
		return failedHere{err}
	}
	defer func() { _ = ln.Close() }()
	ctx, end := context.WithCancel(ctx)
	defer end()
	greeting := make(chan error, 1)
	greeted := make(chan struct{})
	go func() {
		conn, err := ln.Accept()
		// The first connection is the only one.
		_ = ln.Close()
		if err != nil {
			return
		}
		greeting <- desktop.Serve(ctx, conn, func() {
			if r.greeted != nil {
				r.greeted()
			}
			close(greeted)
			markAnswered(host)
		})
	}()

	tty := terminal(os.Stdin, r.out)
	c := remote.Relay(ctx, there, here, tty, append([]string{"revier", thereCmd, strconv.Itoa(relay.Version), there, cmp.Or(r.front, noFront)}, r.command...)...)
	said := &heldBack{greeted: greeted, out: os.Stderr}
	if r.errOut != nil {
		said.out = r.errOut
	}
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, r.out, said
	if tty && r.page != nil {
		c.Stdin, c.Stdout = r.page.keys, r.page
	}
	err = procgroup.Spec{Place: procgroup.RevierGroup, End: syscall.SIGTERM}.Run(c)
	select {
	case <-greeted:
		if code, ended := ssh.Ended(err); ended {
			// What the machine wrote to the terminal went with its surface.
			if why := failed.Load(); r.visit && why != nil {
				return failedThere{fmt.Errorf("%s: %s", host, *why)}
			}
			return farStatus(code)
		}
		if tty {
			_, _ = io.WriteString(r.out, restoreTerminal)
		}
		why, _ := remote.Reason(said.String(), err)
		return why
	default:
	}
	if _, ended := ssh.Ended(err); !ended {
		why, _ := remote.Reason(said.String(), err)
		if errors.Is(err, exec.ErrNotFound) {
			return failedHere{why}
		}
		return why
	}
	select {
	case refused := <-greeting:
		if refused != nil {
			return failedThere{refused}
		}
	default:
	}
	if err == nil {
		return failedThere{fmt.Errorf("%s: its revier ended before it greeted this desktop", host)}
	}
	return whyNot(ctx, remote, host, said.String(), err)
}

// heldBack keeps what the other machine writes to stderr until it has greeted
// this desktop, and passes on what comes after: an error before the greeting
// is told once, in the words of this side.
type heldBack struct {
	greeted <-chan struct{}
	out     io.Writer
	kept    bytes.Buffer
	passed  int
}

func (h *heldBack) Write(p []byte) (int, error) {
	select {
	case <-h.greeted:
	default:
		return h.kept.Write(p)
	}
	// What ssh says as the line ends is read later too.
	h.kept.Write(p)
	if h.passed < h.kept.Len() {
		_, err := h.out.Write(h.kept.Bytes()[h.passed:])
		h.passed = h.kept.Len()
		return len(p), err
	}
	return len(p), nil
}

func (h *heldBack) String() string { return h.kept.String() }

// whyNot is why the machine's revier ended without a greeting: what it said,
// else, since a terminal mixes its words with what it drew, what it says when
// it is asked alone.
func whyNot(ctx context.Context, remote *ssh.Remote, host, said string, err error) error {
	if why := remote.Refusal(said, err); why != nil {
		return failedThere{why}
	}
	ctx, cancel := context.WithTimeout(ctx, commandWait)
	defer cancel()
	if why := remote.Check(ctx, "revier", thereCmd, strconv.Itoa(relay.Version), checkSocket, noFront); why != nil {
		if ssh.RefusedThere(why) {
			return failedThere{why}
		}
		return why
	}
	return failedThere{fmt.Errorf("%s: its revier ended before it greeted this desktop: %w", host, err)}
}

// failedThere is why the revier of a machine that ssh reached could not be
// shown: it refused, it is missing, or its surface came up and failed.
type failedThere struct{ error }

func (f failedThere) Unwrap() error { return f.error }

// failedHere is why this desktop could not begin to work on a machine, which it
// has not asked anything yet.
type failedHere struct{ error }

func (f failedHere) Unwrap() error { return f.error }

// visitEnd is the end of a visit with a status of its own, which tells the
// surface that waits here what became of it.
type visitEnd struct {
	error
	status int
}

// endOfVisit is err with the status that tells a machine that answers from one
// that ssh does not reach, both from a failure of this desktop, and each from
// what ended a surface that came up there.
func endOfVisit(err error, cameUp bool) error {
	var far farEnd
	switch {
	case errors.Is(err, revier.ErrNoRevier):
		return visitEnd{err, tui.NoRevierThere}
	case errors.As(err, new(failedThere)) && cameUp:
		return visitEnd{err, tui.FailedOnceUp}
	case errors.As(err, new(failedThere)):
		return visitEnd{err, tui.FailedThere}
	case errors.As(err, new(failedHere)):
		return visitEnd{err, tui.FailedHere}
	case err == nil, !cameUp, errors.As(err, &far) && far == tui.LeftForMachines:
		return err
	case far != 0:
		return errSaid{visitEnd{err, tui.LostThere}}
	}
	return visitEnd{err, tui.LostThere}
}

// farEnd is the status the command on the other machine ended with, once it
// has said why itself.
type farEnd int

func (s farEnd) Error() string {
	return "the command on the machine ended with status " + strconv.Itoa(int(s))
}

func farStatus(code int) error {
	if code == 0 {
		return nil
	}
	return farEnd(code)
}

// relaySockets is the socket of one run at each end: here in the user's own
// runtime directory, under a short name as a socket's path is at most 107
// bytes, and there under /tmp, whose name nobody can guess and
// which sshd makes the user's alone. The machine removes it as it connects.
func relaySockets() (here, there string, err error) {
	dir, err := relayDir()
	if err != nil {
		return "", "", err
	}
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	name := hex.EncodeToString(b)
	return filepath.Join(dir, "on-"+name[:8]), farSocket(farSockets, name), nil
}

// farSockets is the directory of the sockets on the other machine. A variable,
// so a test has one of its own.
var farSockets = "/tmp"

func farSocket(dir, name string) string { return filepath.Join(dir, "revier-"+name+".sock") }

// relayName is the name of a socket relaySockets made, here or in an older
// revier, and of no other socket of revier's.
var relayName = regexp.MustCompile(`^revier-[0-9a-f]{16,32}\.sock$`)

// leftSocketAge is far longer than a machine takes from the connection to its
// revier.
const leftSocketAge = 10 * time.Minute

// removeLeftSockets removes the user's sockets in dir that no revier here
// connected to: sshd leaves the one of a connection that ended first, as when
// the person left while a machine was connected to. One another connection made
// a moment ago stays.
func removeLeftSockets(dir string) {
	left, _ := filepath.Glob(farSocket(dir, "*"))
	for _, path := range left {
		if !relayName.MatchString(filepath.Base(path)) {
			continue
		}
		if info, err := os.Lstat(path); err == nil && info.Mode().Type() == os.ModeSocket && time.Since(info.ModTime()) > leftSocketAge {
			_ = os.Remove(path)
		}
	}
}

func relayDir() (string, error) {
	dir := fsutil.RuntimeDir()
	if dir == "" {
		return "", errors.New("XDG_RUNTIME_DIR names no directory of the user's own, which the connection needs")
	}
	dir = filepath.Join(dir, "revier")
	return dir, os.MkdirAll(dir, 0o700)
}

// desktopFor is this desktop as the machine's view. A variable, so a live test
// draws in a view that opens no window.
var desktopFor = kittyDesktop

// kittyDesktop is the kitty that draws the windows, and the window host that
// raises them.
func kittyDesktop(ctx context.Context, host string) (*relay.Desktop, error) {
	self, err := os.Executable()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, commandWait)
	defer cancel()
	view := &kitty.View{Runtime: farTerminals{host: host, self: self}}
	if err := view.Probe(ctx); err != nil {
		return nil, fmt.Errorf("this desktop cannot show the windows of %s: %w", host, err)
	}
	cfgRoot, err := config.Root()
	if err != nil {
		return nil, err
	}
	cfg, _, err := config.Load(cfgRoot)
	if err != nil {
		return nil, err
	}
	win, err := selectWindow(ctx, cfg)
	if err != nil {
		return nil, err
	}
	d := &relay.Desktop{Machine: host, Name: cmp.Or(cfg.OwnName(), "the desktop"), View: view}
	if win != nil {
		d.Window = win
	}
	d.Run = desktopRunner(host, cfg, win)
	return d, nil
}

// farTerminals is the hc of another machine as a view here attaches it.
type farTerminals struct{ host, self string }

func (farTerminals) Name() string { return "hc" }

func (f farTerminals) AttachPanel(ref revier.TargetRef, panel revier.PanelID) ([]string, error) {
	_, there := ref.Machine()
	argv := []string{f.self, windowCmd, f.host, panel.String(), there.ID}
	// The window's kitty can run in a session that knows nothing of the ssh
	// agent this command reached the machine with.
	if agent := os.Getenv("SSH_AUTH_SOCK"); agent != "" {
		argv = append([]string{"env", "SSH_AUTH_SOCK=" + agent}, argv...)
	}
	return argv, nil
}

// relayed is the view on another machine's desktop that this process draws
// in, nil for its own.
var relayed *relay.View

// windowInFront is the instance of the window there that the command of this
// process is for, zero for none.
var windowInFront revier.TargetRef

// desktopMatches is why the desktop's version of the relay does not work with this
// machine's (relay.Mismatch).
func desktopMatches(version string) error {
	desktop, err := strconv.Atoi(version)
	if err != nil {
		return fmt.Errorf("%q is no version of the relay", version)
	}
	return relay.Mismatch(relay.Version, desktop)
}

// cmdThere is `revier --on` on the machine whose programs run: it checks that
// the machine can be worked on, connects to the desktop, and runs the command
// as any revier here does, but for its view.
func cmdThere(out io.Writer, args []string) error {
	if len(args) == 0 {
		return errors.New(thereUsage)
	}
	// The login shell hands on a copy of the connection's output. An hc core
	// that this command starts would keep it, and ssh waits for its end.
	_ = unix.CloseRange(3, math.MaxInt32, unix.CLOSE_RANGE_CLOEXEC)
	if err := desktopMatches(args[0]); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), commandWait)
	defer cancel()
	if len(args) > 1 && args[1] != checkSocket {
		removeLeftSockets(filepath.Dir(args[1]))
	}
	if err := workable(ctx); err != nil {
		return err
	}
	if len(args) < 3 {
		return errors.New(thereUsage)
	}
	socket, front, command := args[1], args[2], args[3:]
	if front != noFront {
		windowInFront = revier.TargetRef{Host: "hc", ID: front}
	}
	if socket == checkSocket {
		return nil
	}
	if len(command) > 0 && (command[0] == "popup" || command[0] == onFlag || strings.HasPrefix(command[0], "_")) {
		return fmt.Errorf("%s runs on the desktop it is for, not through another one", command[0])
	}
	view, err := relay.Dial(ctx, socket, "hc", build.Version)
	if err != nil {
		return err
	}
	relayed = view
	config.WorkForDesktop()
	go endWithDesktop(view)
	err = run(out, command)
	if _, say := outcome(err); err != nil && say {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = view.Fail(ctx, err)
	}
	return err
}

// workable refuses a machine whose configuration does not load, that has no hc
// to run its programs, or whose programs would end with the connection.
func workable(ctx context.Context) error {
	root, err := config.Root()
	if err != nil {
		return err
	}
	if _, _, err := config.Load(root); err != nil {
		return err
	}
	if err := newRuntime().Probe(ctx); err != nil {
		return err
	}
	if !outlivesLogin(ctx) {
		return errors.New("its programs end when you log out there, so they would end with this connection; run `loginctl enable-linger` there")
	}
	return nil
}

// outlivesLogin reports whether what the user's service manager runs goes on
// once the connection is closed: the user lingers, or is at the desktop of the
// machine. The session of the connection itself is no such login. A machine
// without systemd-logind ends nothing.
func outlivesLogin(ctx context.Context) bool {
	user, err := loginctl(ctx, "show-user", strconv.Itoa(os.Getuid()))
	if err != nil || user["Linger"] == "yes" {
		return true
	}
	if user["Display"] == "" {
		return false
	}
	session, err := loginctl(ctx, "show-session", user["Display"])
	return err == nil && (session["Type"] == "wayland" || session["Type"] == "x11")
}

// loginctl is the properties a show command of loginctl prints.
func loginctl(ctx context.Context, show, of string) (map[string]string, error) {
	out, err := exec.CommandContext(ctx, "loginctl", show, of).Output()
	if err != nil {
		return nil, err
	}
	properties := map[string]string{}
	for l := range strings.Lines(string(out)) {
		k, v, _ := strings.Cut(strings.TrimSpace(l), "=")
		properties[k] = v
	}
	return properties, nil
}

// endWithDesktop ends this process once its desktop is gone, as the end of its
// terminal would: nobody sees what it does, and it could hold a lock the next
// command waits for.
func endWithDesktop(view *relay.View) {
	<-view.Lost()
	_ = syscall.Kill(os.Getpid(), syscall.SIGTERM)
}

// markAnswered marks that the machine just answered, for the windows that wait
// to try it again. A mark it cannot leave costs them the wait, and logs a WARN
// "relay: mark the machine as answering" with machine and err.
func markAnswered(host string) {
	path, err := answeredPath(host)
	if err == nil {
		err = os.WriteFile(path, nil, 0o600)
	}
	if err == nil {
		now := time.Now()
		err = os.Chtimes(path, now, now)
	}
	if err != nil {
		slog.Warn("relay: mark the machine as answering", "machine", host, "err", err)
	}
}

// reachedAny reports whether a machine answered since the login, as
// markAnswered marks it: `revier --on` takes one that is not on the list too.
func reachedAny() bool {
	dir := fsutil.RuntimeDir()
	if dir == "" {
		return false
	}
	marks, _ := filepath.Glob(filepath.Join(dir, "revier", "answered-*"))
	return len(marks) > 0
}

func answeredPath(host string) (string, error) {
	dir, err := relayDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "answered-"+hex.EncodeToString([]byte(host))), nil
}
