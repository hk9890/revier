package main

import (
	"context"
	"errors"
	"flag"
	"fmt"

	"github.com/hk9890/revier/internal/core"
)

func cmdStatus(ctx context.Context, a *app, args []string) error {
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	project := projectFlag(fs)
	pos, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	if len(pos) > 0 {
		return errors.New("usage: revier status [-p <project>]")
	}
	p, err := a.resolveProject(ctx, *project)
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintf(a.out, "project   %s\npath      %s\n", p.Name, p.Path)
	runtime := a.core.Runtime.Name()
	if err := a.core.Runtime.Probe(ctx); err != nil {
		runtime = fmt.Sprintf("- (%v)", err)
	}
	_, _ = fmt.Fprintf(a.out, "runtime   %s\nview      %s\nwindow    %s\n", runtime, hostName(a.core.View), hostName(a.core.Window))
	if attached := a.core.Ledger.State().Attached[p.Name]; len(attached) > 0 {
		_, _ = fmt.Fprintf(a.out, "attached  %s\n", core.Count(len(attached), "window"))
	}
	return nil
}

func hostName(h interface{ Name() string }) string {
	if h == nil {
		return "-"
	}
	return h.Name()
}
