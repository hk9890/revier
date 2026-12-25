package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"text/tabwriter"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/pkg/revier"
)

const pauseUsage = "usage: revier pause [<project>|<address>] [-n] [--json]"

// cmdPause types the stop message once into each working agent of its scope
// whose harness reads a prompt while it works, and prints what it did to each
// agent. The scope is every agent of this machine, one project, or the one
// agent an address names. revier keeps nothing of it.
func cmdPause(ctx context.Context, a *app, args []string) error {
	fs := flag.NewFlagSet("pause", flag.ContinueOnError)
	dry := dryRunFlag(fs, "print what it would ask, and type nothing")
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
		name, addr, byAddress := strings.Cut(pos[0], ":")
		p, ok := a.project(revier.ProjectName(name))
		if !ok {
			return fmt.Errorf("no project named %q", name)
		}
		scope = core.PauseScope{Project: p.Name}
		if byAddress {
			if scope, err = core.PauseScopeIn(p, addr); err != nil {
				return err
			}
		}
		projects = []core.Project{p}
	}
	report, err := a.surveyRuntime(ctx, projects)
	if err != nil {
		return err
	}
	var rows []core.PauseRow
	if *dry {
		rows = a.core.PausePlan(report, scope)
	} else {
		// An interrupt ends the pause and not the process: the rows say which
		// agent has the message unsent.
		asking, stop := signal.NotifyContext(ctx, os.Interrupt)
		rows = a.core.Pause(asking, report, scope)
		stop()
	}
	if byAddress := len(pos) == 1 && strings.Contains(pos[0], ":"); byAddress && len(rows) == 0 {
		return fmt.Errorf("%s: no agent of this machine has that address", pos[0])
	}
	return printPause(a.out, rows, *dry, *asJSON)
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
