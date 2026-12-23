package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"time"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/logging"
	"github.com/hk9890/revier/pkg/revier"
)

const panelUsage = `revier panel - close one panel of an open workspace

usage:
  revier panel close --panel <id>

  --panel    the panel to close; kitty's @active-kitty-window-id is the
             window a key was pressed in

close ends the program in the panel, an agent too, and leaves the rest of its
tab. It asks nothing, also while an agent works, saves no session and prints
nothing. It is what a kitty key for one window runs under hc, where kitty's own
close of a window ends no program. A panel that no project's open workspace
holds closes nothing, and the command fails.
`

func cmdPanel(out io.Writer, args []string) error {
	sub := ""
	if len(args) > 0 {
		sub, args = args[0], args[1:]
	}
	switch sub {
	case "close":
		return cmdPanelClose(out, args)
	default:
		return unknownSubcommand("panel", sub)
	}
}

// cmdPanelClose ends one panel. A kitty key runs it, so it prints nothing on
// success: there is no terminal to read it in.
func cmdPanelClose(out io.Writer, args []string) error {
	fs := flag.NewFlagSet("panel close", flag.ContinueOnError)
	panel := panelFlag(fs)
	pos, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 0 || *panel == "" {
		return errors.New("usage: revier panel close --panel <id>")
	}
	ctx, cancel := context.WithTimeout(context.Background(), commandWait)
	defer cancel()
	a, err := newApp(ctx, out)
	if err != nil {
		return err
	}
	return a.closePanel(ctx, revier.PanelID(*panel))
}

func (a *app) closePanel(ctx context.Context, panel revier.PanelID) error {
	start := time.Now()
	project, err := a.core.ClosePanel(ctx, a.projects, panel)
	if errors.As(err, new(core.Elsewhere)) {
		return err
	}
	// A panel of another machine writes no line here: that machine's log has it.
	// Logs "panel close" with panel, the id the key passed, project, empty when
	// no workspace holds the panel, and err when nothing closed.
	logging.Op("panel close", start, err, "panel", panel, "project", project)
	if err != nil {
		return fmt.Errorf("%w; nothing closed", err)
	}
	return nil
}
