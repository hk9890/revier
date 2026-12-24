package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"time"

	usecase "github.com/hk9890/revier/internal/app"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/logging"
	"github.com/hk9890/revier/pkg/revier"
)

const tabUsage = `revier tab - close a tab of an open workspace

usage:
  revier tab close --panel <id>

  --panel    the panel whose tab closes; kitty's @active-kitty-window-id
             is the window a key was pressed in

close ends every terminal of the tab that holds the panel, the agents in it
included, as kitty's own close of a tab does under the kitty runtime. It asks
nothing about them, also while an agent works, saves no session and prints
nothing. The tab goes at once, and its programs end after it: each has about a
second to save. Until they have ended, a close of another tab of the project
does nothing. A split of kitty's own in the tab closes too, and kitty asks
about its program where confirm_os_window_close says so.
[terminal] close_key runs it in a kitty window that shows an hc terminal. A
panel that no project's open workspace holds closes nothing, and the command
fails.
`

func cmdTab(out io.Writer, args []string) error {
	sub := ""
	if len(args) > 0 {
		sub, args = args[0], args[1:]
	}
	switch sub {
	case "close":
		return cmdTabClose(out, args)
	default:
		return unknownSubcommand("tab", sub)
	}
}

// cmdTabClose closes the tab of a panel, and every terminal in it. It is
// what a kitty key runs, so it prints nothing on success: there is no
// terminal to read it in.
func cmdTabClose(out io.Writer, args []string) error {
	fs := flag.NewFlagSet("tab close", flag.ContinueOnError)
	panel := panelFlag(fs)
	pos, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 0 || *panel == "" {
		return errors.New("usage: revier tab close --panel <id>")
	}
	ctx, cancel := context.WithTimeout(context.Background(), commandWait)
	defer cancel()
	a, err := newApp(ctx, out)
	if err != nil {
		return err
	}
	start := time.Now()
	project, err := a.closeTab(ctx, revier.PanelID(*panel))
	if errors.As(err, new(core.Elsewhere)) {
		return err
	}
	// A panel of another machine writes no line here: that machine's log has it.
	// Logs "tab close" with panel, the id the key passed, and project, empty
	// when no workspace holds the panel; err when nothing closed, a panel of
	// the tab is still open, or the view could not list its own windows of
	// the tab or run their close. A window of its own that kitty asks about
	// can stay open with no err. A panel a workspace holds first writes
	// "tab hide" when the view could not close the tab's windows, then
	// "shutdown recheck", "shutdown step" and "shutdown". It writes no
	// "shutdown survey", "shutdown save" or "session saved".
	logging.Op("tab close", start, err, "panel", *panel, "project", project)
	return err
}

// closeTab closes every panel of the tab that holds panel, with no busy guard
// (decisions/0229). The tab leaves the screen before its programs end, so a
// second press does not follow a first that seemed to do nothing. A press while
// another tab of the project closes does nothing. It names the project that
// held the tab.
func (a *app) closeTab(ctx context.Context, panel revier.PanelID) (revier.ProjectName, error) {
	tc, err := a.core.TabClosePlan(ctx, a.projects, panel)
	if err != nil {
		return "", fmt.Errorf("%w; nothing closed", err)
	}
	name := tc.Project.Name
	release, ok := a.core.HoldTabClose(tc)
	if !ok {
		// Logs "tab close: another runs" at Info with panel and project when the
		// press closed nothing, because a tab of the project still closes. The
		// "tab close" line follows with no err.
		slog.Info("tab close: another runs", "panel", panel, "project", name)
		return name, nil
	}
	defer release()
	a.core.HideTab(ctx, tc)
	endErr := a.endTab(ctx, tc)
	// The rest closes also where a terminal did not end: the key's fallback
	// closes the tab by the window of the press, which is hidden.
	restErr := a.core.CloseTabRest(ctx, tc)
	if restErr != nil {
		restErr = fmt.Errorf("the rest of the tab is open: %w", restErr)
	}
	if err := errors.Join(endErr, restErr); err != nil {
		return name, fmt.Errorf("panel %s: %w", panel, err)
	}
	return name, nil
}

// endTab ends every terminal of the tab.
func (a *app) endTab(ctx context.Context, tc core.TabClose) error {
	res, err := usecase.Close(ctx, usecase.CloseRequest{
		Core: a.core, Plan: tc.Plan, Projects: []core.Project{tc.Project}, Project: tc.Project.Name,
		Force: true, CloseUnread: true, Wait: closeWait,
	})
	if err != nil {
		return fmt.Errorf("%w; no terminal ended", err)
	}
	if r := res.Closed[0]; r.Action.Leaves() || r.Err != nil || r.Open {
		return errors.New(r.Note())
	}
	return nil
}
