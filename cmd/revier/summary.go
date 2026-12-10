package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/fsutil"
	"github.com/hk9890/revier/internal/statusrun"
	"github.com/hk9890/revier/pkg/revier"
)

// summaryWait bounds `revier summary`. The top bar's extension runs it every
// 10 seconds, so one run ends before the next one starts.
const summaryWait = 10 * time.Second

// runPanel runs the panel's status command. A variable, so a test runs no
// command.
var runPanel = statusrun.Run

// summary is what `revier summary` prints: how many agents here wait for
// you and are in each state, the panel's status, and where the top-bar
// button sits. Panel is nil when config.toml has no status there. Error is
// why the counts may leave agents out: a host here that did not list, or the
// summary's wait that ran out; it is left out when there is none. Position
// is [ui] panel_position: the button reads it on every refresh and moves
// there (decisions/0213).
type summary struct {
	Agents   agentCounts   `json:"agents"`
	Panel    *panelSummary `json:"panel"`
	Position string        `json:"position"`
	Error    string        `json:"error,omitempty"`
}

// agentCounts holds an agent in its state's count, and in Waiting as well
// when its state waits for you (revier.Status.WaitsForYou). The top bar
// shows each state's count that is not 0.
type agentCounts struct {
	Waiting int `json:"waiting"`
	Blocked int `json:"blocked"`
	Error   int `json:"error"`
	Done    int `json:"done"`
	Working int `json:"working"`
	Idle    int `json:"idle"`
	Unknown int `json:"unknown"`
}

// panelSummary is the panel status's last good answer. Stale is a run since
// then that failed.
type panelSummary struct {
	Segments []statusrun.Segment `json:"segments"`
	Stale    bool                `json:"stale"`
}

// panelCache is the panel status as the last `revier summary` left it: when
// it ran which command, its last good answer, and the error of the run that
// failed last, with how many runs failed since the last good one. A command
// or an every that changed makes the status due, and the answer of the old
// one is not shown.
type panelCache struct {
	Ran      time.Time           `json:"ran"`
	Run      []string            `json:"run"`
	Every    time.Duration       `json:"every"`
	Segments []statusrun.Segment `json:"segments"`
	Stale    bool                `json:"stale"`
	Err      string              `json:"err,omitempty"`
	Failures int                 `json:"failures,omitempty"`
}

func cmdSummary(out io.Writer, args []string) error {
	fs := flag.NewFlagSet("summary", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "emit the summary as JSON on one line")
	pos, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	if len(pos) > 0 {
		return errors.New("usage: revier summary [--json]")
	}
	ctx, cancel := context.WithTimeout(context.Background(), summaryWait)
	defer cancel()
	a, err := newApp(ctx, out)
	if err != nil {
		return err
	}
	return a.summary(ctx, *asJSON, time.Now())
}

// summary prints the agents' counts and the panel's status. It writes no
// state file and settles nothing: it surveys this machine alone and asks no
// linked host, so a poll every few seconds costs no lock and no state write
// here or on a host (decisions/0205). It counts the agents of the terminals
// attached by hand as the state file holds them, unsettled. It writes only
// the panel status: its command runs when it is due, and its last answer is
// kept under the state root between runs.
func (a *app) summary(ctx context.Context, asJSON bool, now time.Time) error {
	report := a.core.SurveyLocalAttached(ctx, a.projects)
	s := summary{Agents: countAgents(a.core.Shown(report.Views)), Position: a.cfg.PanelPosition()}
	if err := cmp.Or(report.HostErr(), ctx.Err()); err != nil {
		fmt.Fprintf(os.Stderr, "revier: warning: %v\n", err)
		s.Error = err.Error()
	}
	if i := slices.IndexFunc(a.cfg.Statuses(), func(s core.Status) bool { return s.At == core.StatusPanel }); i >= 0 {
		panel := a.panelStatus(ctx, a.cfg.Statuses()[i], now)
		s.Panel = &panel
	}
	if asJSON {
		// One line: the extension reads the last line of what its login
		// shell printed, since a profile may print before revier does.
		return json.NewEncoder(a.out).Encode(s)
	}
	return printAgentSummary(a.out, s)
}

func countAgents(views []revier.ProjectView) agentCounts {
	var c agentCounts
	for _, v := range views {
		for _, ag := range v.Agents {
			if ag.State.Status.WaitsForYou() {
				c.Waiting++
			}
			switch ag.State.Status {
			case revier.StatusBlocked:
				c.Blocked++
			case revier.StatusError:
				c.Error++
			case revier.StatusDone:
				c.Done++
			case revier.StatusWorking:
				c.Working++
			case revier.StatusIdle:
				c.Idle++
			default:
				c.Unknown++
			}
		}
	}
	return c
}

func printAgentSummary(out io.Writer, s summary) error {
	a := s.Agents
	if _, err := fmt.Fprintf(out, "waiting %d (blocked %d  error %d  done %d)  working %d  idle %d  unknown %d\n",
		a.Waiting, a.Blocked, a.Error, a.Done, a.Working, a.Idle, a.Unknown); err != nil {
		return err
	}
	if s.Panel == nil {
		return nil
	}
	texts := make([]string, len(s.Panel.Segments))
	for i, seg := range s.Panel.Segments {
		texts[i] = seg.Text
	}
	line := strings.Join(texts, "  ")
	if s.Panel.Stale && line != "" {
		line += " (stale)"
	}
	if line == "" {
		return nil
	}
	_, err := fmt.Fprintln(out, line)
	return err
}

func panelCachePath(stateRoot string) string {
	return filepath.Join(stateRoot, "summary", "panel.json")
}

// panelStatus is the panel status's answer: the cached one while the status
// is not due, else the answer of a run now. A failed run keeps the last good
// answer, stale; an empty answer of a run that succeeded clears it. The
// command runs in the home directory, as a surface's status does.
//
// A summary whose own wait ran out before or during the run keeps the cached
// answer and records nothing: the survey took the time, not the command, so
// the command is due again at the next summary.
func (a *app) panelStatus(ctx context.Context, s core.Status, now time.Time) panelSummary {
	path := panelCachePath(a.stateRoot)
	last := readPanelCache(path)
	if !slices.Equal(last.Run, s.Run) || last.Every != s.Every {
		last = panelCache{}
	}
	// A wall clock set back makes the age negative, which is due: the
	// cache keeps no monotonic reading.
	if age := now.Sub(last.Ran); last.Run != nil && age >= 0 && age < cmp.Or(s.Every, statusrun.Every) {
		return answerOf(last)
	}
	if ctx.Err() != nil {
		return answerOf(last)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		home = "/"
	}
	segments, err := runPanel(ctx, s.Run, home, nil)
	if ctx.Err() != nil {
		return answerOf(last)
	}
	next := panelCache{Ran: now, Run: s.Run, Every: s.Every, Segments: segments}
	switch {
	case err != nil:
		next.Segments, next.Stale, next.Err, next.Failures = last.Segments, true, err.Error(), last.Failures+1
		// Written when a run of the panel's status fails with an error the
		// run before it did not give, so a failing command writes one line
		// each time its error changes, not one per poll. It carries err and
		// run, the command.
		if next.Err != last.Err {
			logPanel(ctx, slog.LevelWarn, "summary: panel status", "err", err, "run", s.Run)
		}
	case last.Err != "":
		// Written when a run of the panel's status succeeds after one that
		// failed. It carries run, the command; was, the error of the last
		// failed run; last_failed, when that run was; and failures, how many
		// runs failed since the last good one.
		logPanel(ctx, slog.LevelInfo, "summary: panel status: recovered",
			"run", s.Run, "was", last.Err, "last_failed", last.Ran, "failures", last.Failures)
	}
	if err := writePanelCache(path, next); err != nil {
		fmt.Fprintf(os.Stderr, "revier: warning: could not save the panel status: %v\n", err)
	}
	return answerOf(next)
}

// logPanel writes one line of the panel status straight to the log's
// handler, past the level openLog gives `revier summary`, which keeps every
// other line of it out. The level stays where it is, so a line another
// goroutine logs meanwhile is still kept out. A cache that outlives the
// process keeps these lines to one per failure.
func logPanel(ctx context.Context, level slog.Level, msg string, args ...any) {
	r := slog.NewRecord(time.Now(), level, msg, 0)
	r.Add(args...)
	_ = slog.Default().Handler().Handle(ctx, r)
}

func answerOf(c panelCache) panelSummary {
	segments := c.Segments
	if segments == nil {
		segments = []statusrun.Segment{}
	}
	return panelSummary{Segments: segments, Stale: c.Stale}
}

// readPanelCache is the cache at path, or the zero cache when there is none
// or it does not read: the status is then due.
func readPanelCache(path string) panelCache {
	var c panelCache
	data, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(data, &c) != nil {
		return panelCache{}
	}
	return c
}

// writePanelCache writes the cache whole or not at all: two summaries that
// overlap each leave a whole file, the later one's.
func writePanelCache(path string, c panelCache) error {
	data, err := json.Marshal(c)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return fsutil.WriteFile(path, data, 0o644)
}
