package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/pkg/revier"
)

const pauseUsage = "usage: revier pause [<project>|<address>] [--dry-run] [--json]"

// cmdPause types the stop message once into each working agent of its scope
// whose harness reads a prompt while it works, and prints what it did to each
// agent. The scope is every agent of this machine, one project, or the one
// agent an address names. revier keeps nothing of it.
func cmdPause(ctx context.Context, a *app, args []string) error {
	fs := flag.NewFlagSet("pause", flag.ContinueOnError)
	dry := fs.Bool("dry-run", false, "print what it would ask, and type nothing")
	asJSON := fs.Bool("json", false, "print the agents of the pause as JSON")
	pos, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	if len(pos) > 1 {
		return errors.New(pauseUsage)
	}
	projects := a.projects
	var scope core.PauseScope
	if len(pos) == 1 {
		scope = pauseScope(pos[0])
		p, ok := a.project(scope.Project)
		if !ok {
			return fmt.Errorf("no project named %q", scope.Project)
		}
		projects = []core.Project{p}
	}
	report := a.core.SurveyLocal(ctx, projects)
	var rows []core.PauseRow
	if *dry {
		rows = a.core.PausePlan(report, scope)
	} else {
		rows = a.core.Pause(ctx, report, scope)
	}
	if scope.Address != "" && len(rows) == 0 {
		return fmt.Errorf("%s: no agent of this machine has that address", scope.Address)
	}
	return printPause(a.out, rows, *dry, *asJSON)
}

// pauseScope is the scope an argument names: an agent address
// (project:target:panel) when it holds two colons, else a project.
func pauseScope(arg string) core.PauseScope {
	name, _, _ := strings.Cut(arg, ":")
	scope := core.PauseScope{Project: revier.ProjectName(name)}
	if strings.Count(arg, ":") == 2 {
		scope.Address = arg
	}
	return scope
}

// printPause prints the agents of a pause, one row each, and a last line that
// says how many it asked, or would ask on a dry run. A message that did not
// reach its agent is an error, so the command fails, as text and as JSON; the
// text adds a line that counts them.
func printPause(out io.Writer, rows []core.PauseRow, dry, asJSON bool) error {
	asks, failed := 0, 0
	for _, r := range rows {
		if r.Verb == core.PauseAsk {
			asks++
		}
		if r.Err != "" {
			failed++
		}
	}
	errFailed := fmt.Errorf("could not ask %s", core.Count(failed, "agent"))
	if asJSON {
		if rows == nil {
			rows = []core.PauseRow{}
		}
		if err := printJSON(out, rows); err != nil || failed == 0 {
			return err
		}
		return errFailed
	}
	tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	for _, r := range rows {
		where := r.Address
		if where == "" {
			where = string(r.Project)
		}
		why := r.Reason
		if r.Err != "" {
			why = r.Err
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", where, r.Harness, r.Verb, why)
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	switch {
	case asks == 0:
		_, err := fmt.Fprintln(out, "no agent to ask")
		return err
	case dry:
		_, err := fmt.Fprintf(out, "dry run: would ask %s; typed nothing\n", core.Count(asks, "agent"))
		return err
	}
	if _, err := fmt.Fprintf(out, "asked %s to stop\n", core.Count(asks-failed, "agent")); err != nil {
		return err
	}
	if failed == 0 {
		return nil
	}
	_, _ = fmt.Fprintln(out, errFailed)
	return errFailed
}
