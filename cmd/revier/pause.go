package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"slices"
	"text/tabwriter"
	"time"

	"github.com/hk9890/revier/internal/core"
)

const pauseUsage = "usage: revier pause [--wait [--timeout <seconds>]] [--json] | revier pause --cancel"

const resumeUsage = "usage: revier resume [--json]"

// errPauseHeld is a `revier pause --wait` that ran out of time with an agent
// still working or waiting for an answer: a shutdown now would end its turn.
var errPauseHeld = fmt.Errorf("%w with agents still busy; a shutdown would end their turn", errWaitTimeout)

// pausePoll is how often `revier pause --wait` surveys again. A variable, so a
// test need not wait this long.
var pausePoll = 2 * time.Second

// cmdPause asks each working agent of this machine to finish its step and
// stop, and prints where each agent of the pause stands. --wait surveys again
// until no agent holds a shutdown back, and asks an agent that waited for an
// answer once it works again. --cancel ends the pause with no message to
// any agent. It runs on an app of its own: a wait takes as long as the
// agents' steps do, past any keypress's bound.
func cmdPause(out io.Writer, args []string) error {
	return pause(out, args, newApp)
}

// pause is cmdPause on the app that open makes: a test makes it on a fake
// host.
func pause(out io.Writer, args []string, open func(context.Context, io.Writer) (*app, error)) error {
	fs := flag.NewFlagSet("pause", flag.ContinueOnError)
	wait := fs.Bool("wait", false, "wait until no agent works or waits for an answer")
	timeout := fs.Float64("timeout", 0, "seconds before --wait gives up; 0 waits for good")
	cancelPause := fs.Bool("cancel", false, "end the pause and tell no agent")
	asJSON := fs.Bool("json", false, "print the agents of the pause as JSON")
	pos, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 0 || (*cancelPause && (*wait || *asJSON)) || (*timeout != 0 && !*wait) {
		return errors.New(pauseUsage)
	}
	// A timeout below a nanosecond is no time.Duration: it would read as 0,
	// which waits for good.
	if *timeout < 0 || math.IsNaN(*timeout) || *timeout >= time.Duration(math.MaxInt64).Seconds() || *timeout > 0 && time.Duration(*timeout*float64(time.Second)) == 0 {
		return fmt.Errorf("--timeout %g is not a number of seconds revier can wait; 0 waits for good", *timeout)
	}
	bound := commandWait
	switch {
	case *wait && *timeout > 0:
		bound = time.Duration(*timeout * float64(time.Second))
	case *wait:
		bound = 0
	}
	ctx, cancel := context.WithCancel(context.Background())
	if bound > 0 {
		ctx, cancel = context.WithTimeout(ctx, bound)
	}
	defer cancel()
	a, err := open(ctx, out)
	if err != nil {
		return err
	}
	if *cancelPause {
		_, _ = fmt.Fprintf(out, "pause ended: %s forgotten, none told\n", core.Count(a.core.CancelPause(), "agent"))
		return nil
	}

	// Each round of a wait pauses again: an agent that started working, or
	// that answered and works again, is asked too. A round the deadline cut
	// short may have missed an agent, so its rows prove nothing.
	rows := a.core.Pause(ctx, a.core.SurveyLocal(ctx, a.projects))
	for *wait && (ctx.Err() != nil || !core.Ready(rows)) {
		select {
		case <-ctx.Done():
		case <-time.After(pausePoll):
			rows = a.core.Pause(ctx, a.core.SurveyLocal(ctx, a.projects))
			continue
		}
		if err := printPause(out, rows, *asJSON); err != nil {
			return err
		}
		return errPauseHeld
	}
	return printPause(out, rows, *asJSON)
}

// printPause prints the agents of a pause, one row each, and a last line that
// says whether a shutdown would end a turn.
func printPause(out io.Writer, rows []core.PauseRow, asJSON bool) error {
	if asJSON {
		if rows == nil {
			rows = []core.PauseRow{}
		}
		return printJSON(out, rows)
	}
	if len(rows) == 0 {
		_, err := fmt.Fprintln(out, "no agent works or waits for an answer")
		return err
	}
	if err := printPauseRows(out, rows); err != nil {
		return err
	}
	if core.Ready(rows) {
		_, err := fmt.Fprintln(out, "every agent stopped: a shutdown ends no turn")
		return err
	}
	_, err := fmt.Fprintln(out, "agents still work or wait for an answer: a shutdown now would end their turn")
	return err
}

func printPauseRows(out io.Writer, rows []core.PauseRow) error {
	tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	for _, r := range rows {
		where := r.Address
		if where == "" {
			where = string(r.Project)
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", where, r.Harness, r.Phase, r.Err)
	}
	return tw.Flush()
}

// cmdResume asks every agent the pause stopped, and that is at rest here now,
// to continue: what a surface does by itself after a restart, for a machine
// that runs none. An agent not back yet, or waiting for an answer, stays in
// the pause, as does one the continue message did not reach, unless its text
// already sits in the panel; each such agent is listed apart, with why.
func cmdResume(ctx context.Context, a *app, args []string) error {
	fs := flag.NewFlagSet("resume", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "print the agents asked to continue, those the message did not reach, and those left in the pause, as JSON")
	pos, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 0 {
		return errors.New(resumeUsage)
	}
	left, continued := a.core.Resume(ctx, a.core.SurveyLocal(ctx, a.projects))
	failed := slices.DeleteFunc(slices.Clone(continued), func(r core.PauseRow) bool { return r.Err == "" })
	asked := slices.DeleteFunc(continued, func(r core.PauseRow) bool { return r.Err != "" })
	if *asJSON {
		return printJSON(a.out, resumed{Continued: orEmpty(asked), Failed: orEmpty(failed), Paused: orEmpty(left)})
	}
	if len(asked) == 0 && len(failed) == 0 && len(left) == 0 {
		_, err := fmt.Fprintln(a.out, "no agent is paused")
		return err
	}
	for _, group := range []struct {
		head string
		rows []core.PauseRow
	}{{"asked to continue", asked}, {"could not ask to continue", failed}} {
		if len(group.rows) == 0 {
			continue
		}
		_, _ = fmt.Fprintf(a.out, "%s: %s\n", group.head, core.Count(len(group.rows), "agent"))
		if err := printPauseRows(a.out, group.rows); err != nil {
			return err
		}
	}
	if len(left) > 0 {
		_, _ = fmt.Fprintf(a.out, "still paused: %s\n", core.Count(len(left), "agent"))
		return printPauseRows(a.out, left)
	}
	return nil
}

// resumed is what `revier resume --json` prints: the agents asked to
// continue, those the message did not reach, with why, and those left in the
// pause.
type resumed struct {
	Continued []core.PauseRow `json:"continued"`
	Failed    []core.PauseRow `json:"failed"`
	Paused    []core.PauseRow `json:"paused"`
}

func orEmpty(rows []core.PauseRow) []core.PauseRow {
	if rows == nil {
		return []core.PauseRow{}
	}
	return rows
}
