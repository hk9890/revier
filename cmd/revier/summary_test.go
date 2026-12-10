package main

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/ledger"
	"github.com/hk9890/revier/internal/state"
	"github.com/hk9890/revier/internal/statusrun"
	"github.com/hk9890/revier/pkg/revier"
)

// summaryApp is the demo project open with an agent in each state, over a
// config.toml of cfg and an empty state root.
func summaryApp(t *testing.T, cfg string) *app {
	t.Helper()
	rt := hosttest.NewRuntime("hc")
	rt.Add("home", "",
		revier.Panel{ID: "1", Title: "claude ask may I"},
		revier.Panel{ID: "2", Title: "claude busy one"},
		revier.Panel{ID: "3", Title: "claude busy two"},
		revier.Panel{ID: "4", Title: "claude idle"},
		revier.Panel{ID: "5", Title: "claude lost"},
		revier.Panel{ID: "6", Title: "claude done"},
		revier.Panel{ID: "7", Title: "claude error"},
		revier.Panel{ID: "8", Title: "claude done too"})
	root := t.TempDir()
	if err := os.WriteFile(config.File(root), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := config.Read(root)
	if err != nil {
		t.Fatal(err)
	}
	probes := []revier.AgentProbe{hosttest.TitleProbe{Harness: "claude"}}
	return &app{cfg: c, projects: []core.Project{demoProject(t)}, stateRoot: t.TempDir(),
		core: &core.Core{Runtime: rt, View: rt, Probes: probes}}
}

const panelConfig = "[[status]]\nat = \"panel\"\nrun = [\"usage\"]\n"

// panelRuns puts a fake in runPanel's place that answers with answer and
// counts its runs, and returns the count and the directory of the last run.
func panelRuns(t *testing.T, answer func() ([]statusrun.Segment, error)) (*int, *string) {
	t.Helper()
	runs, dir := 0, ""
	previous := runPanel
	runPanel = func(_ context.Context, _ []string, d string, _ []string) ([]statusrun.Segment, error) {
		runs++
		dir = d
		return answer()
	}
	t.Cleanup(func() { runPanel = previous })
	return &runs, &dir
}

func summaryJSON(t *testing.T, a *app, now time.Time) map[string]any {
	t.Helper()
	out := output(t, a, func() error { return a.summary(t.Context(), true, now) })
	if strings.Count(out, "\n") != 1 {
		t.Errorf("summary --json printed %q, want one line", out)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatal(err)
	}
	return got
}

// The counts are per agent and state, and with no panel status the panel is
// null. Waiting, the top bar's "waiting for you", holds the blocked, error
// and done agents, and working its "running": the user's choice of
// 2026-12-08.
func TestSummaryCountsTheAgentsByState(t *testing.T) {
	a := summaryApp(t, "")
	got := summaryJSON(t, a, time.Now())
	want := map[string]any{
		"agents": map[string]any{
			"waiting": 4.0, "blocked": 1.0, "error": 1.0, "done": 2.0,
			"working": 2.0, "idle": 1.0, "unknown": 1.0,
		},
		"panel":    nil,
		"position": "right",
	}
	if !jsonEqual(got, want) {
		t.Errorf("summary --json = %v, want %v", got, want)
	}
	out := output(t, a, func() error { return a.summary(t.Context(), false, time.Now()) })
	if out != "waiting 4 (blocked 1  error 1  done 2)  working 2  idle 1  unknown 1\n" {
		t.Errorf("summary = %q, want the counts on one line", out)
	}
}

// A program that is no agent counts nowhere: terraform blocked on its yes
// leaves every count as it was, while the survey lists it as a program.
func TestSummaryCountsNoProgramThatIsNoAgent(t *testing.T) {
	a := summaryApp(t, "")
	before := summaryJSON(t, a, time.Now())
	withTerraform(t, a)
	if programs := a.core.Survey(t.Context(), a.projects).Views[0].Programs; len(programs) != 1 {
		t.Fatalf("programs = %+v, want terraform", programs)
	}
	if after := summaryJSON(t, a, time.Now()); !jsonEqual(after, before) {
		t.Errorf("summary --json with terraform = %v, want %v as without it", after, before)
	}
}

// The panel's segments come with their levels and a meter's value, and the
// command runs in the home directory.
func TestSummaryCarriesThePanelStatus(t *testing.T) {
	a := summaryApp(t, panelConfig)
	full := 0.82
	_, dir := panelRuns(t, func() ([]statusrun.Segment, error) {
		return []statusrun.Segment{{Text: "5h 82%", Level: "warning", Value: &full}, {Text: "7d 12%"}}, nil
	})
	got := summaryJSON(t, a, time.Now())
	want := map[string]any{"segments": []any{
		map[string]any{"text": "5h 82%", "level": "warning", "value": 0.82},
		map[string]any{"text": "7d 12%"},
	}, "stale": false}
	if !jsonEqual(got["panel"], want) {
		t.Errorf("panel = %v, want %v", got["panel"], want)
	}
	if home, _ := os.UserHomeDir(); *dir != home {
		t.Errorf("the command ran in %q, want the home directory %q", *dir, home)
	}
	out := output(t, a, func() error { return a.summary(t.Context(), false, time.Now()) })
	if !strings.HasSuffix(out, "\n5h 82%  7d 12%\n") {
		t.Errorf("summary = %q, want the segments on the second line", out)
	}
}

// The summary says where [ui] panel_position puts the top-bar button, so
// the button moves there on its next refresh.
func TestSummarySaysWhereTheButtonSits(t *testing.T) {
	a := summaryApp(t, "[ui]\npanel_position = \"center-after-clock\"\n")
	if got := summaryJSON(t, a, time.Now())["position"]; got != "center-after-clock" {
		t.Errorf("position = %v, want center-after-clock", got)
	}
}

// The command runs when its wait is up or the command changed, and between
// runs the answer comes from the cache.
func TestSummaryRunsThePanelStatusOnlyWhenDue(t *testing.T) {
	a := summaryApp(t, panelConfig)
	runs, _ := panelRuns(t, func() ([]statusrun.Segment, error) {
		return []statusrun.Segment{{Text: "ok"}}, nil
	})
	at := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	summaryJSON(t, a, at)
	got := summaryJSON(t, a, at.Add(statusrun.Every/2))
	if *runs != 1 {
		t.Errorf("runs = %d before the wait was up, want 1", *runs)
	}
	if !jsonEqual(got["panel"], map[string]any{"segments": []any{map[string]any{"text": "ok"}}, "stale": false}) {
		t.Errorf("panel from the cache = %v, want the last answer", got["panel"])
	}
	summaryJSON(t, a, at.Add(statusrun.Every))
	if *runs != 2 {
		t.Errorf("runs = %d once the wait was up, want 2", *runs)
	}

	changed := summaryApp(t, "[[status]]\nat = \"panel\"\nrun = [\"usage\", \"--short\"]\n")
	changed.stateRoot = a.stateRoot
	summaryJSON(t, changed, at.Add(statusrun.Every))
	if *runs != 3 {
		t.Errorf("runs = %d after the command changed, want 3", *runs)
	}
}

// A run that fails keeps the last good answer, stale; a run that prints
// nothing clears it.
func TestSummaryKeepsTheLastGoodAnswerOfAFailedRun(t *testing.T) {
	a := summaryApp(t, panelConfig)
	var answer []statusrun.Segment
	var failure error
	panelRuns(t, func() ([]statusrun.Segment, error) { return answer, failure })
	at := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)

	answer = []statusrun.Segment{{Text: "5h 82%", Level: "critical"}}
	summaryJSON(t, a, at)
	answer, failure = nil, errors.New("timed out after 5s")
	got := summaryJSON(t, a, at.Add(statusrun.Every))
	want := map[string]any{"segments": []any{map[string]any{"text": "5h 82%", "level": "critical"}}, "stale": true}
	if !jsonEqual(got["panel"], want) {
		t.Errorf("panel after a failure = %v, want %v", got["panel"], want)
	}
	out := output(t, a, func() error { return a.summary(t.Context(), false, at.Add(statusrun.Every)) })
	if !strings.HasSuffix(out, "\n5h 82% (stale)\n") {
		t.Errorf("summary = %q, want the stale answer marked", out)
	}

	failure = nil
	got = summaryJSON(t, a, at.Add(2*statusrun.Every))
	if !jsonEqual(got["panel"], map[string]any{"segments": []any{}, "stale": false}) {
		t.Errorf("panel after an empty answer = %v, want no segments", got["panel"])
	}
}

// A summary settles nothing: the state file it found is the state file it
// leaves, and with none there it writes none.
func TestSummaryWritesNoStateFile(t *testing.T) {
	a := summaryApp(t, panelConfig)
	panelRuns(t, func() ([]statusrun.Segment, error) { return nil, nil })
	output(t, a, func() error { return a.summary(t.Context(), true, time.Now()) })
	entries, err := os.ReadDir(a.stateRoot)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if !slices.Equal(names, []string{"summary"}) {
		t.Errorf("state root holds %v, want the summary's cache alone", names)
	}
	if _, err := os.Stat(filepath.Join(a.stateRoot, "summary", "panel.json")); err != nil {
		t.Errorf("no panel cache: %v", err)
	}
}

// A wall clock set back before the cached run makes the status due: the
// cache holds no monotonic reading, and an answer kept until the clock
// passes the old run again would be hours old.
func TestSummaryRunsThePanelStatusWhenTheClockWentBack(t *testing.T) {
	a := summaryApp(t, panelConfig)
	runs, _ := panelRuns(t, func() ([]statusrun.Segment, error) { return []statusrun.Segment{{Text: "ok"}}, nil })
	at := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	summaryJSON(t, a, at)
	summaryJSON(t, a, at.Add(-time.Hour))
	if *runs != 2 {
		t.Errorf("runs = %d after the clock went back, want 2", *runs)
	}
}

// A summary whose own wait is up keeps the cached answer, runs nothing and
// records nothing: the status is not the one that was slow.
func TestSummaryOutOfTimeKeepsThePanelStatusAsItWas(t *testing.T) {
	a := summaryApp(t, panelConfig)
	runs, _ := panelRuns(t, func() ([]statusrun.Segment, error) { return []statusrun.Segment{{Text: "ok"}}, nil })
	at := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	summaryJSON(t, a, at)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	got := a.panelStatus(ctx, a.cfg.Statuses()[0], at.Add(statusrun.Every))
	if *runs != 1 || got.Stale || len(got.Segments) != 1 {
		t.Errorf("runs %d, panel %+v; want the cached answer and no run", *runs, got)
	}
	if c := readPanelCache(panelCachePath(a.stateRoot)); !c.Ran.Equal(at) {
		t.Errorf("cache ran %v, want %v", c.Ran, at)
	}
}

// midLine logs a WARN line of another kind while the handler writes its
// first line, as a goroutine that logs while the panel's line is written
// does.
type midLine struct {
	slog.Handler
	done bool
}

func (h *midLine) Handle(ctx context.Context, r slog.Record) error {
	if !h.done {
		h.done = true
		slog.Warn("probe", "err", "dropped mid line")
	}
	return h.Handler.Handle(ctx, r)
}

// openLog keeps every line of `revier summary` out of the log but the panel
// status's: one WARN when its error changes, and one recovered line with the
// error and when it last failed. A line another goroutine logs while the
// panel's is written stays out too.
func TestSummaryLogsThePanelStatusAlone(t *testing.T) {
	var b strings.Builder
	previous := slog.Default()
	slog.SetDefault(slog.New(&midLine{Handler: slog.NewJSONHandler(&b, &slog.HandlerOptions{Level: logQuiet})}))
	t.Cleanup(func() { slog.SetDefault(previous) })

	a := summaryApp(t, panelConfig)
	var failure error
	panelRuns(t, func() ([]statusrun.Segment, error) { return nil, failure })
	at := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	failure = errors.New("exit status 1: no token")
	summaryJSON(t, a, at)
	summaryJSON(t, a, at.Add(statusrun.Every))
	slog.Warn("probe", "err", "dropped")
	failure = nil
	summaryJSON(t, a, at.Add(2*statusrun.Every))

	var lines []map[string]any
	for line := range strings.Lines(b.String()) {
		var l map[string]any
		if err := json.Unmarshal([]byte(line), &l); err != nil {
			t.Fatal(err)
		}
		lines = append(lines, l)
	}
	if len(lines) != 2 || lines[0]["msg"] != "summary: panel status" || lines[1]["msg"] != "summary: panel status: recovered" {
		t.Fatalf("log = %s", b.String())
	}
	if r := lines[1]; r["was"] != "exit status 1: no token" || r["failures"] != 2.0 || r["last_failed"] != at.Add(statusrun.Every).Format(time.RFC3339) {
		t.Errorf("recovered = %v", r)
	}
}

// A host here that did not list puts its error in the JSON, so the bar
// shows the counts as unknown and not as sure zeros. With none the field is
// left out.
func TestSummarySaysWhyTheCountsMayLeaveAgentsOut(t *testing.T) {
	a := summaryApp(t, "")
	if got := summaryJSON(t, a, time.Now()); got["error"] != nil {
		t.Errorf("error = %v with every host listed, want none", got["error"])
	}
	a.core.Runtime.(*hosttest.FakeRuntime).SetInstancesErr(errors.New("kitty: no answer on the socket"))
	got := summaryJSON(t, a, time.Now())
	if e, _ := got["error"].(string); !strings.Contains(e, "kitty: no answer on the socket") {
		t.Errorf("error = %v, want the host's", got["error"])
	}
}

// A panel status whose first run failed has no answer to mark stale, and
// prints no second line.
func TestSummaryPrintsNoStaleMarkWithNoAnswer(t *testing.T) {
	a := summaryApp(t, panelConfig)
	panelRuns(t, func() ([]statusrun.Segment, error) { return nil, errors.New("exit status 1") })
	out := output(t, a, func() error { return a.summary(t.Context(), false, time.Now()) })
	if out != "waiting 4 (blocked 1  error 1  done 2)  working 2  idle 1  unknown 1\n" {
		t.Errorf("summary = %q, want the counts alone", out)
	}
}

// The agent of a terminal attached by hand counts, as revier list lists it,
// read from the state file and settled by nothing.
func TestSummaryCountsAnAttachedAgent(t *testing.T) {
	a := summaryApp(t, "")
	rt := a.core.Runtime.(*hosttest.FakeRuntime)
	ref := rt.AddInstance(revier.Instance{Title: "scratch", Panels: []revier.Panel{{ID: "9", Title: "claude ask attached"}}})
	st := state.State{Attached: map[revier.ProjectName][]revier.TargetRef{"demo": {ref}}}
	if err := st.Save(a.stateRoot); err != nil {
		t.Fatal(err)
	}
	a.core.Ledger = ledger.File{Root: a.stateRoot}
	got := summaryJSON(t, a, time.Now())
	if c := got["agents"].(map[string]any); c["blocked"] != 2.0 || c["waiting"] != 5.0 {
		t.Errorf("agents = %v, want the attached one counted", c)
	}
}

func jsonEqual(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}
