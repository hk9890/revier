package main

import (
	"context"
	"errors"
	"flag"
	"io"
	"path/filepath"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/pkg/revier"
)

const shellUsage = `revier shell - open a shell in a workspace

usage:
  revier shell new [-p <project>[:<target>]] [--dir <path>]
  revier shell new --panel <id> [--split] [--dir <path>]
  revier shell exec -p <project> [--tag <tag>] [--dir <path>]

  --panel    the open workspace that holds this panel; kitty's
             @active-kitty-window-id is the window a key was pressed in
  --split    open the shell as a split beside the panel, not as a tab; the
             runtime must be hc: under kitty, kitty's own split is a panel
  --dir      start the shell here, not where the target's shell starts;
             with --panel, the default is the directory the runtime
             reports for that panel

new opens a tab in an open workspace: the target's shell panel, or the
runtime's shell where it declares none. The target is the home target unless
-p names one. Without a project in -p and without --panel the project is the
one --dir is in, or without --dir the one this directory is in; a directory
in no project is an error, which exits 3. For a project on another machine
the tab is a shell there, and --dir, a path on this machine, is dropped. With
--panel in a window that is no project's open workspace, it opens what
[terminal] outside says: a plain shell tab beside the window, or nothing. With
--split it opens nothing there and fails, so a key can fall back to the
terminal's own split. A shell that cannot be focused is ended, and the
command fails. With --panel, a window that cannot be raised is no failure: the
shell is there, and the log says why.

exec becomes the project's shell in this terminal. It is what the shell panel
of a link runs on the project's machine over ssh; --tag is that panel's name
for the shell, which a survey there reports it under.
`

func cmdShell(out io.Writer, args []string) error {
	sub := ""
	if len(args) > 0 {
		sub, args = args[0], args[1:]
	}
	switch sub {
	case "new":
		return cmdShellNew(out, args)
	case "exec":
		return cmdShellExec(args)
	default:
		return unknownSubcommand("shell", sub)
	}
}

// cmdShellNew adds a shell tab, or with --split a split, to an open workspace. Like `revier agent new`
// it is what a kitty key runs, so it prints nothing on success.
func cmdShellNew(out io.Writer, args []string) error {
	fs := flag.NewFlagSet("shell new", flag.ContinueOnError)
	project := projectFlag(fs)
	panel := panelFlag(fs)
	split := fs.Bool("split", false, "open a split beside the panel, not a tab")
	dir := fs.String("dir", "", "the directory the shell starts in")
	pos, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 0 || (*project != "" && *panel != "") || (*split && *panel == "") {
		return errors.New("usage: revier shell new [-p <project>[:<target>] | --panel <id> [--split]] [--dir <path>]")
	}
	if *dir != "" {
		if *dir, err = filepath.Abs(*dir); err != nil {
			return err
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), commandWait)
	defer cancel()
	a, err := newApp(ctx, out)
	if err != nil {
		return err
	}
	return a.newShell(ctx, *project, *panel, *dir, *split)
}

// newShell opens the shell tab or split where the core places it.
func (a *app) newShell(ctx context.Context, project, panel, dir string, split bool) error {
	req, err := tabRequest(revier.PanelShell, project, panel, dir)
	if err != nil {
		return err
	}
	req.Outside, req.Split = a.cfg.OutsideKey(""), split
	_, err = a.core.PlaceTab(ctx, a.projects, req)
	return err
}

// cmdShellExec becomes the project's shell, as cmdAgentExec becomes its agent.
func cmdShellExec(args []string) error {
	fs := flag.NewFlagSet("shell exec", flag.ContinueOnError)
	project := projectFlag(fs)
	tag := fs.String("tag", "", "the name the terminal that shows the shell knows it by")
	dir := fs.String("dir", "", "the directory the shell starts in")
	pos, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 0 || *project == "" {
		return errors.New("usage: revier shell exec -p <project> [--tag <tag>] [--dir <path>]")
	}
	return serve(*project, *tag, func(c *core.Core, p core.Project) (core.Served, error) {
		return c.ServeShell(p, *dir)
	})
}
