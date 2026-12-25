// Package userunit starts a long-lived program as a service of the user's
// service manager, so it has the session's login environment whichever
// process asks first: a program started from a shell keeps that shell's
// environment, a venv's or a credential's, and hands it to everything it
// starts for its whole life. A fixed list of variables is
// no answer: it drops each desktop variable revier does not know.
package userunit

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"github.com/hk9890/revier/internal/procgroup"
)

// Unit is a service of the user's service manager.
type Unit struct {
	// Name is the unit's one name: a second start while it runs fails, so
	// two starts at once start one program, and the user stops it by it.
	Name string
	// Properties are systemd unit properties, as KEY=VALUE.
	Properties []string
	// Env is what the program is given beside the manager's environment, as
	// KEY=VALUE.
	Env []string
}

// Start runs argv as u through systemd-run. A start that fails because u runs
// already, or is starting, is one another process made, and no error: a
// forking unit is starting until its program has forked. Where there is no
// systemd-run, or it cannot start u, Start calls detached, which starts the
// program apart from the service manager. Where revier ends before the manager
// says whether u runs, Start starts nothing more and returns procgroup's error.
//
// The unit runs on when the kernel's OOM killer ends one of its processes:
// the service manager's default stops the whole unit, and with the hc core
// every agent, with the workspace kitty every window.
//
// When systemd-run fails and u neither runs nor is starting, Start writes one
// WARN "the service manager did not start the unit; starting it detached",
// with unit and err. With no systemd-run it writes nothing. Its callers
// start the workspace kitty and the hc core.
func Start(ctx context.Context, u Unit, argv []string, detached func(context.Context) error) error {
	run, err := exec.LookPath("systemd-run")
	if err != nil {
		return detached(ctx)
	}
	args := []string{"--user", "--quiet", "--collect", "--unit=" + u.Name, "--property=OOMPolicy=continue"}
	for _, p := range u.Properties {
		args = append(args, "--property="+p)
	}
	for _, e := range u.Env {
		args = append(args, "--setenv="+e)
	}
	err = Run(ctx, run, append(append(args, "--"), argv...)...)
	if err == nil {
		return nil
	}
	if on, ending := running(ctx, u.Name); on || ending != nil {
		return ending
	}
	slog.Warn("the service manager did not start the unit; starting it detached", "unit", u.Name, "err", err)
	return detached(ctx)
}

// running reports whether the service manager runs the unit name, or is
// starting it. Its error is that revier ended the question unanswered.
func running(ctx context.Context, name string) (bool, error) {
	// is-active exits non-zero for a unit that is starting, and prints its
	// state whatever it exits with.
	state, err := query(ctx, "systemctl", "--user", "is-active", name)
	if errors.Is(err, procgroup.ErrKilled) || errors.Is(err, procgroup.ErrEnded) {
		return false, err
	}
	switch state {
	case "active", "activating", "reloading":
		return true, nil
	}
	return false, nil
}

// query runs a command that starts nothing and returns what it printed, also
// beside the error of one that exits non-zero.
func query(ctx context.Context, name string, args ...string) (string, error) {
	var out bytes.Buffer
	c := procgroup.CommandContext(ctx, name, args...)
	c.Stdout = &out
	err := procgroup.Run(c)
	return strings.TrimSpace(out.String()), err
}

// Outlives reports whether a unit Start starts outlives the user's last
// login session: the service manager stops with that session, and every unit
// in it, unless the user lingers. known is false where Start would start the
// program detached, as with no systemd-run or no service manager that
// answers, and where loginctl cannot say.
func Outlives(ctx context.Context) (lingers, known bool) {
	if _, err := exec.LookPath("systemd-run"); err != nil {
		return false, false
	}
	if _, err := query(ctx, "systemctl", "--user", "--quiet", "show-environment"); err != nil {
		return false, false
	}
	linger, err := query(ctx, "loginctl", "show-user", strconv.Itoa(os.Getuid()), "--property=Linger", "--value")
	if err != nil {
		return false, false
	}
	switch linger {
	case "yes":
		return true, true
	case "no":
		return false, true
	}
	return false, false
}

// Run runs a command that starts a program, with no terminal to read or write,
// in a process group of its own: the ctrl+c a terminal sends to revier's group
// cancels a shutdown or a restore after its step, and must not end the step's
// command with it. It does not go through procgroup, whose commands end with
// revier: what this one starts outlives it.
func Run(ctx context.Context, name string, args ...string) error {
	c := exec.CommandContext(ctx, name, args...)
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := c.Run(); err != nil {
		return fmt.Errorf("%s: %w", filepath.Base(name), err)
	}
	return nil
}
