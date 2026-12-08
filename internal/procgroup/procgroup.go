// Package procgroup runs a host command in a process group of its own, and
// ends every such group still running when revier is made to end.
//
// A group of its own keeps the ctrl+c a terminal sends to revier's group from
// ending the command of a shutdown's or a restore's step: the first ctrl+c
// cancels the walk after that step. The same group would outlive revier when
// the second ctrl+c ends revier on a step that hangs, so the groups that run
// are kept here, and at that second ctrl+c KillAll ends them before revier
// exits.
//
// A command made by CommandContext ends with its whole group when its context
// ends: a child it started would otherwise hold its output open past it.
//
// The process Run starts also ends when revier is killed, which KillAll
// cannot see: else a caller that kills a slow `revier list` at its deadline
// leaves `claude agents --json` running, and its next poll starts one more.
// The kernel ends that process alone, not a child it started.
//
// A Spec runs a command elsewhere or ends it with another signal, as the
// clone of a checkout needs: KillAll reaches it all the same.
package procgroup

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
)

// ErrEnded is a command refused because KillAll has run: revier is ending,
// and a command started now would outlive it.
var ErrEnded = errors.New("revier is ending: no command starts")

// ErrKilled wraps the error of a command that KillAll ended: it ran, and
// revier's end stopped it.
var ErrKilled = errors.New("revier is ending: KillAll ended the command")

var groups = struct {
	sync.Mutex
	running map[int]syscall.Signal // the pid a kill takes, a group's negative, to the signal that ends it
	killed  map[int]bool           // the targets KillAll signalled
	ended   bool
}{running: map[int]syscall.Signal{}, killed: map[int]bool{}}

// Spec is where a command runs and the signal that ends it. The zero Spec
// is Run's: a process group of its own, ended with SIGKILL.
type Spec struct {
	Place Place
	// End ends the command at its context's end, at KillAll and at revier's
	// death. Zero is SIGKILL.
	End syscall.Signal
}

// Place is the process group a command runs in.
type Place int

const (
	// OwnGroup is a process group of its own, which a terminal's ctrl+c to
	// revier does not reach. An end reaches the whole group.
	OwnGroup Place = iota
	// OwnSession is a session of its own, with no terminal at all. An end
	// reaches the whole group.
	OwnSession
	// RevierGroup is revier's own process group, which a terminal's ctrl+c
	// reaches and where the command may read the terminal. An end reaches
	// the command alone, not a child of it.
	RevierGroup
)

func (s Spec) signal() syscall.Signal {
	if s.End == 0 {
		return syscall.SIGKILL
	}
	return s.End
}

// target is the pid a kill of the command that has pid takes.
func (s Spec) target(pid int) int {
	if s.Place == RevierGroup {
		return pid
	}
	return -pid
}

// Failed is the error of a command that failed with err, followed by what the
// command wrote to stderr where it wrote anything. A command that failed
// silently ends at err, not at a ": " with nothing after it.
func Failed(err error, stderr []byte) error {
	said := strings.TrimSpace(string(stderr))
	if said == "" {
		return err
	}
	return fmt.Errorf("%w: %s", err, said)
}

// CommandContext is exec.CommandContext for Run: when ctx ends, it kills the
// whole process group, not only the command, and stops waiting for the output
// soon after, which a child that left the group can hold open.
func CommandContext(ctx context.Context, name string, arg ...string) *exec.Cmd {
	return Spec{}.CommandContext(ctx, name, arg...)
}

// CommandContext is exec.CommandContext for s.Run: when ctx ends, it sends
// s's signal where s's place says, and stops waiting for the output soon
// after.
func (s Spec) CommandContext(ctx context.Context, name string, arg ...string) *exec.Cmd {
	c := exec.CommandContext(ctx, name, arg...)
	c.Cancel = func() error { return syscall.Kill(s.target(c.Process.Pid), s.signal()) }
	c.WaitDelay = 50 * time.Millisecond
	return c
}

// Run runs c as Cmd.Run does, in a process group of its own, and keeps the
// group known until c has ended. The kernel kills c, not a child of c, when
// revier dies.
func Run(c *exec.Cmd) error {
	return Spec{}.Run(c)
}

// Run runs c as Cmd.Run does, in s's place, and keeps c known until it has
// ended. The kernel sends c, not a child of c, s's signal when revier dies.
// A c that KillAll ended returns an error that wraps ErrKilled.
func (s Spec) Run(c *exec.Cmd) error {
	if c.SysProcAttr == nil {
		c.SysProcAttr = &syscall.SysProcAttr{}
	}
	c.SysProcAttr.Setpgid = s.Place == OwnGroup
	c.SysProcAttr.Setsid = s.Place == OwnSession
	c.SysProcAttr.Pdeathsig = s.signal()
	// The kernel sends Pdeathsig when the thread that started c ends, not
	// only the process, and Go ends a thread when a goroutine exits locked
	// to it. Holding the thread until c ends keeps every other goroutine
	// off it, so the signal comes only at revier's end.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	// The start is made under the lock, so KillAll never runs between a
	// start and c being known.
	groups.Lock()
	if groups.ended {
		groups.Unlock()
		return ErrEnded
	}
	if err := c.Start(); err != nil {
		groups.Unlock()
		return err
	}
	target := s.target(c.Process.Pid)
	groups.running[target] = s.signal()
	groups.Unlock()

	err := c.Wait()
	groups.Lock()
	delete(groups.running, target)
	killed := groups.killed[target]
	delete(groups.killed, target)
	groups.Unlock()
	if err != nil && killed {
		return fmt.Errorf("%w: %w", ErrKilled, err)
	}
	return err
}

// KillAll ends every command Run started that still runs, each with its
// Spec's signal where its place says, and refuses every later Run. It is for
// the end of the process alone.
func KillAll() {
	groups.Lock()
	defer groups.Unlock()
	groups.ended = true
	for target, sig := range groups.running {
		groups.killed[target] = true
		_ = syscall.Kill(target, sig)
	}
}
