package main

import (
	"context"
	"errors"
	"flag"
	"fmt"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/pkg/revier"
)

func cmdGo(ctx context.Context, a *app, args []string) error {
	fs := flag.NewFlagSet("go", flag.ContinueOnError)
	project := projectFlag(fs)
	picker := fs.Bool("picker", false, "open the popup when no project resolves; over the focused popup, run the target for its selected row")
	pos, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return fmt.Errorf("usage: revier go <target> [-p <project>] [--picker]")
	}
	// A target key the desktop took over the focused popup is the popup's,
	// for the row under its cursor.
	ask := a.ask(*project)
	ask.Popup = *picker
	p, err := a.core.ProjectFor(ctx, a.projects, ask)
	if errors.Is(err, core.ErrOverPopup) {
		return a.core.GoInPopup(ctx, revier.TargetName(pos[0]))
	}
	if errors.Is(err, core.ErrNoProject) && *picker {
		return cmdPopup(ctx, a, core.PopupPick{})
	}
	if err != nil {
		return err
	}
	ref, res, err := a.goTarget(ctx, p, revier.TargetName(pos[0]))
	if err != nil {
		return err
	}
	landed := describe(ref)
	if res.Tab != "" {
		// A tab is inside the instance ref names; the press reached the tab.
		landed = string(res.Tab) + " in " + landed
	}
	if res.Ran {
		// A command target binds nothing, so there is no instance to name.
		landed = "ran " + string(res.Target)
	}
	_, _ = fmt.Fprintf(a.out, "%s: %s\n", p.Name, landed)
	return nil
}
