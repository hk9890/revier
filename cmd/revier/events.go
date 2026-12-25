package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"slices"
	"time"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/events"
	"github.com/hk9890/revier/internal/state"
	"github.com/hk9890/revier/pkg/revier"
)

const eventsUsage = `revier events - what revier did in each project

usage:
  revier events [--days <n>] [--by-project]

  --days        how far back to read, in days of 24 hours (default 7)
  --by-project  one line per project instead, the most used first

One JSON line per event, oldest first:

  time      when
  event     go, go agent, agent new, shell new, agent session
  project   the project
  target    where a go landed: the tab, the target, or home on a press
            back; for a new tab, the workspace it opened in
  launched  true when a go started its target instead of raising it
  agent     the harness of the agent a go agent or an agent session is of;
            for an agent new, the named agent the tab runs, absent for the
            default agent
  session   the conversation an agent holds, as its harness names it
  dir       the directory the agent works in, or a tab started in

An agent session is written when the surface first sees an agent hold a
conversation, and once on each later day it still does. A session restore
writes no go. Release 0.44 and older also wrote an event named action.

With --by-project, one JSON line per project, the one used on most days first:

  project   the project
  days      the days on which revier did something there; empty where an
            agent was only open
  last      the time of the newest event
  events    how many of each event, without the agent sessions
  sessions  each conversation an agent held there: session, agent, and dir,
            absent where no event in these days names it
`

// cmdEvents prints the event file, or with --by-project how much each project
// was used (core.UseByProject).
func cmdEvents(out io.Writer, args []string) error {
	if len(args) > 0 && slices.Contains([]string{"help", "--help", "-h"}, args[0]) {
		_, _ = fmt.Fprint(out, eventsUsage)
		return nil
	}
	fs := flag.NewFlagSet("events", flag.ContinueOnError)
	days := fs.Int("days", 7, "how far back to read, in days")
	byProject := fs.Bool("by-project", false, "one line per project")
	pos, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 0 {
		return errors.New("usage: revier events [--days <n>] [--by-project]")
	}
	if *days < 1 {
		return fmt.Errorf("--days %d: at least 1", *days)
	}
	if *days > maxDays {
		return fmt.Errorf("--days %d: at most %d", *days, maxDays)
	}

	root, err := state.Root()
	if err != nil {
		return err
	}
	return writeEvents(out, root, *days, *byProject)
}

// maxDays is the most days of 24 hours a Duration holds. A count past it
// wraps, and the read would start in the future.
const maxDays = int(math.MaxInt64 / (24 * time.Hour))

// writeEvents prints what this machine recorded in the last days, in the order
// it happened, or with byProject one line per project.
//
// The order is by time and not the file's: the file is in the order it was
// written, which a clock set back between two writes is not.
func writeEvents(out io.Writer, root string, days int, byProject bool) error {
	recorded, err := events.Read(root, time.Now().Add(-time.Duration(days)*24*time.Hour))
	if err != nil {
		return err
	}
	slices.SortStableFunc(recorded, func(a, b revier.Event) int { return a.Time.Compare(b.Time) })
	if byProject {
		return writeLines(out, core.UseByProject(recorded))
	}
	return writeLines(out, recorded)
}

// writeLines prints one JSON line per value. It is buffered: a read of years
// is a line per keypress, and each would otherwise be a write of its own.
func writeLines[T any](out io.Writer, values []T) error {
	w := bufio.NewWriter(out)
	enc := json.NewEncoder(w)
	for _, v := range values {
		if err := enc.Encode(v); err != nil {
			return err
		}
	}
	return w.Flush()
}
