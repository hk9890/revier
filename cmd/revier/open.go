package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"

	usecase "github.com/hk9890/revier/internal/app"
	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/procgroup"
	"github.com/hk9890/revier/pkg/revier"
)

func cmdOpen(ctx context.Context, a *app, args []string) error {
	fs := flag.NewFlagSet("open", flag.ContinueOnError)
	attach := fs.Bool("attach", false, "end with this terminal on the workspace")
	pos, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	if len(pos) > 1 {
		return errors.New("usage: revier open [<name>] [--attach]")
	}
	name := ""
	if len(pos) > 0 {
		name = pos[0]
		if name == "" {
			// An empty name from a script is no name it meant to leave out:
			// resolved as none, it would open a project nobody named.
			return errors.New("the project name is empty")
		}
	}
	// A name revier does not know, typed in a directory, is a project being
	// started: the file is written and the workspace opened in one command.
	// An open that then fails keeps the file, and its error
	// says so. Removing the file would also have to undo
	// the mise trust, without untrusting a directory the user trusted before.
	// Without a name there is nothing to call it, and the usual resolution
	// applies.
	createdFile := ""
	if _, known := a.project(revier.ProjectName(name)); name != "" && !known {
		// <project>@<host> asks for a project of another machine, not for a new
		// one here.
		if project, host, _ := strings.Cut(name, "@"); project != "" && host != "" {
			return fmt.Errorf("no project named %q; to open project %q of machine %q, run `revier --on %s open %s`", name, project, host, host, project)
		}
		// With no hc the workspace cannot open, and a file is not left behind.
		if err := a.core.Runtime.Probe(ctx); err != nil {
			return err
		}
		// Without the command's deadline: git and mise run as long as they
		// take, as for revier new.
		p, err := createProject(context.WithoutCancel(ctx), a.out, a.cfgRoot, a.core.Ledger, a.projects, revier.ProjectName(name))
		if err != nil {
			return err
		}
		a.projects = append(a.projects, p)
		createdFile = p.File
	}
	err = a.openProject(ctx, name, *attach)
	if err != nil && createdFile != "" {
		return fmt.Errorf("%w (the project file %s stays)", err, createdFile)
	}
	return err
}

// openProject opens the project name resolves to, clones its directory when
// it is missing, and goes to its home target.
func (a *app) openProject(ctx context.Context, name string, attach bool) error {
	p, err := a.resolveProject(ctx, name)
	if err != nil {
		return err
	}
	var ref revier.TargetRef
	err = a.onCheckout(ctx, os.Stderr, func(ctx context.Context) error {
		p, _ = a.project(p.Name)
		home, _ := p.Home()
		open, err := core.Open(p, func() (bool, error) {
			return a.core.Running(ctx, p, home.Name)
		})
		if err != nil {
			return err
		}
		if open == core.OpenClone {
			return &core.MissingCheckout{Project: p}
		}
		ref, _, err = a.goTarget(ctx, p, home.Name)
		return err
	})
	if err != nil {
		return err
	}
	if attach {
		if err := a.attach(ref); err != nil {
			return err
		}
	}
	_, _ = fmt.Fprintf(a.out, "%s: %s\n", p.Name, describe(ref))
	return nil
}

// onCheckout runs start, and runs it again after each clone, or wait for
// another's, that a core.MissingCheckout of it asks for. git's output goes to
// out. The clone runs without a deadline. The host calls after it still need
// one, and the one set at startup may have been spent waiting for git.
func (a *app) onCheckout(ctx context.Context, out io.Writer, start func(context.Context) error) error {
	for {
		err := start(ctx)
		missing, ok := errors.AsType[*core.MissingCheckout](err)
		if !ok {
			return err
		}
		if err := a.clone(ctx, missing.Project, out); err != nil {
			return err
		}
		after, cancel := context.WithTimeout(context.Background(), commandWait)
		defer cancel()
		ctx = after
	}
}

// clone clones p, or waits for the clone of another revier, and reads the
// project files again: a clone takes minutes, and p may be gone from them or
// have moved since. An interrupt or a SIGTERM ends git or mise first and then
// the command: the clone's lock holds until git has removed what it cloned.
func (a *app) clone(ctx context.Context, p core.Project, out io.Writer) error {
	ctx, stop := signal.NotifyContext(context.WithoutCancel(ctx), os.Interrupt, syscall.SIGTERM)
	defer stop()
	defer context.AfterFunc(ctx, procgroup.KillAll)()
	if _, err := usecase.Clone(ctx, a.core.Ledger, p.Project, out); err != nil {
		return err
	}
	_, projects, err := config.Load(a.cfgRoot)
	if err != nil {
		return err
	}
	if now, ok := core.ProjectNamed(projects, p.Name); !ok || now.Path != p.Path {
		return fmt.Errorf("%s is cloned to %s, but no project %s has that directory now, so nothing started", p.Name, p.Path, p.Name)
	}
	a.projects = projects
	// Last, as KillAll has run by then and refuses every later command.
	if ctx.Err() != nil {
		return fmt.Errorf("%s is cloned; interrupted before anything started", p.Name)
	}
	return nil
}

// attach ends the command with this terminal on the instance: the process
// becomes the runtime's attach, so the pane that ran `revier open --attach`
// is the workspace from here on, for a user who starts revier inside a
// terminal.
func (a *app) attach(ref revier.TargetRef) error {
	if ref.IsZero() {
		return errors.New("--attach: the workspace has not come up yet, so there is nothing to attach to")
	}
	argv, err := a.core.Runtime.AttachCommand(ref)
	if err != nil {
		return err
	}
	path, err := exec.LookPath(argv[0])
	if err != nil {
		return err
	}
	// The exec replaces the process, so the command's own line is never
	// written: this "attach" line, at Info with ref and argv, stands for it.
	slog.Info("attach", "ref", ref, "argv", argv)
	return execve(path, argv, os.Environ())
}

// execve replaces the process. A variable, so a test sees the attach without
// its process being replaced.
var execve = syscall.Exec

// describe is how a command names the instance it landed on.
func describe(ref revier.TargetRef) string {
	if ref.IsZero() {
		return "launching"
	}
	if ref.Title == "" {
		return ref.Host + " " + ref.ID
	}
	return fmt.Sprintf("%s (%s %s)", ref.Title, ref.Host, ref.ID)
}
