package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	usecase "github.com/hk9890/revier/internal/app"
	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/ledger"
	"github.com/hk9890/revier/internal/state"
	"github.com/hk9890/revier/pkg/revier"
)

// cmdNew writes a project file for the working directory. It needs no host,
// so it runs before any is probed: a new checkout on a machine with no
// terminal revier can drive still gets its project.
func cmdNew(ctx context.Context, out io.Writer, args []string) error {
	fs := flag.NewFlagSet("new", flag.ContinueOnError)
	pos, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	if len(pos) > 1 {
		return errors.New("usage: revier new [<name>]")
	}
	if len(pos) == 1 && pos[0] == "" {
		return errors.New("the project name is empty")
	}
	root, err := config.Root()
	if err != nil {
		return err
	}
	cfg, projects, err := config.Load(root)
	if err != nil {
		return err
	}
	warnProblems(cfg, projects)
	name := ""
	if len(pos) > 0 {
		name = pos[0]
	}
	stateRoot, err := state.Root()
	if err != nil {
		return err
	}
	_, err = createProject(ctx, out, root, ledger.File{Root: stateRoot, Cmd: invoked}, projects, revier.ProjectName(name))
	return err
}

// createProject writes the project for the working directory, as
// internal/app's CreateProject writes it. An empty name is the directory's own,
// and a line says so when the project cannot carry it unchanged.
func createProject(ctx context.Context, out io.Writer, root string, l core.Ledger, projects []core.Project, name revier.ProjectName) (core.Project, error) {
	dir, err := os.Getwd()
	if err != nil {
		return core.Project{}, err
	}
	p, err := usecase.CreateProject(ctx, root, l, projects, name, dir, "", os.Stderr)
	if err != nil {
		return core.Project{}, err
	}
	if base := filepath.Base(dir); name == "" && string(p.Name) != base {
		_, _ = fmt.Fprintf(out, "project name %s: the directory name %q cannot be a project name\n", p.Name, base)
	}
	_, _ = fmt.Fprintf(out, "created %s\n", p.File)
	return p, nil
}
