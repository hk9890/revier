package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"

	"github.com/hk9890/revier/internal/adapter/gnome"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/pkg/revier"
)

// setupRefresh is what `revier setup refresh` prints as JSON: the panel
// button's plan, null where this machine has no shell for it, with the reason
// under Skipped.
type setupRefresh struct {
	Panel   *core.ShellPanelPlan `json:"panel"`
	Skipped map[string]string    `json:"skipped"`
	Failed  map[string]string    `json:"failed"`
}

func cmdSetupRefresh(out io.Writer, args []string) error {
	return refreshSetup(out, args, refreshedPanel)
}

// refreshedPanel is the panel button a refresh writes. A machine without
// GNOME Shell is an ErrNoShellPanel. Settings that do not answer in time are
// not: the button may be there, and stale.
func refreshedPanel(ctx context.Context) (revier.ShellPanel, error) {
	ctx, cancel := context.WithTimeout(ctx, keyBinderWait)
	defer cancel()
	panel := &gnome.ShellPanelWriter{}
	err := panel.ProbeSettings(ctx)
	switch {
	case err == nil:
		return panel, nil
	case ctx.Err() != nil:
		return nil, fmt.Errorf("the shell's settings did not answer in time: %w", err)
	}
	return nil, fmt.Errorf("%w: %w", core.ErrNoShellPanel, err)
}

// refreshSetup writes what an upgrade of the binary makes stale, the panel
// button's files, and nothing else. A hook runs it unattended after each
// upgrade, on any machine, so a machine without the shell is no failure,
// where an install exits with errSetupIncomplete. It holds no other store,
// and reads no configuration: none of it bears on the button, and a fault in
// it would stop the hook.
func refreshSetup(out io.Writer, args []string, open func(context.Context) (revier.ShellPanel, error)) error {
	fs := flag.NewFlagSet("setup refresh", flag.ContinueOnError)
	var dryRun bool
	fs.BoolVar(&dryRun, "dry-run", false, "print what would happen and change nothing")
	fs.BoolVar(&dryRun, "n", false, "print what would happen and change nothing (shorthand)")
	asJSON := fs.Bool("json", false, "emit the plan as JSON")
	pos, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	if len(pos) > 0 {
		return errors.New("usage: revier setup refresh [-n] [--json]")
	}
	ctx, cancel := context.WithTimeout(context.Background(), setupWait)
	defer cancel()

	res := setupRefresh{Skipped: map[string]string{}, Failed: map[string]string{}}
	parts := partResults{skipped: res.Skipped, failed: res.Failed}
	r := setupRun{a: &app{out: out}, sub: "refresh", dryRun: dryRun}
	var plan core.ShellPanelPlan
	panel, err := open(ctx)
	if err == nil {
		r.a.core = &core.Core{ShellPanel: panel}
		plan, err = r.applyPanel(ctx)
	}
	if parts.ok("panel", err, core.ErrNoShellPanel, "") {
		res.Panel = &plan
	}

	if *asJSON {
		if err := r.a.printJSON(res); err != nil {
			return err
		}
	} else {
		r.printHead(out)
		_, _ = fmt.Fprintln(out, "panel button:")
		if res.Panel != nil {
			printPanelPlan(out, plan, dryRun)
		} else {
			parts.print(out, "panel")
		}
	}
	if err := setupFailed(r.sub, res.Failed); err != nil {
		return err
	}
	if plan.Err != "" {
		return errSetupIncomplete
	}
	return nil
}
