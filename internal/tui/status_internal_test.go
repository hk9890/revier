package tui

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/statusrun"
	"github.com/hk9890/revier/internal/theme"
	"github.com/hk9890/revier/pkg/revier"
)

// statusSurface is a surveyed surface of the given size over two local
// projects, alpha and beta, with config.toml's statuses as shared. The
// cursor is on alpha. What the first selection started is not run: a test
// feeds the answers it needs.
func statusSurface(t *testing.T, shared []core.Status, w, h int, own ...core.Status) Model {
	t.Helper()
	projects := hosttest.Prepare([]revier.Project{{Name: "alpha", Path: "/p/alpha"}, {Name: "beta", Path: "/p/beta"}})
	projects[0].Status = own
	m := NewWithoutWaits(&core.Core{Runtime: hosttest.NewRuntime("rt")}, projects, t.TempDir(), t.TempDir(), &config.Config{}, time.Second, theme.Default(), "")
	m.status = newStatuses(shared)
	next, _ := m.Update(m.Survey()())
	next, _ = next.Update(tea.WindowSizeMsg{Width: w, Height: h})
	return next.(Model)
}

// forgetRuns is the model with no run started, on the project it has
// selected: a selection that changed would start the pane's places again.
func forgetRuns(m Model) Model {
	selected := m.status.selected
	m.status = newStatuses(m.status.config)
	m.status.selected = selected
	return m
}

// answer is a status command's answer as the run delivers it.
func answer(m Model, key statusKey, err error, segs ...statusrun.Segment) Model {
	ran, _ := m.statusOfPlace(key.at, key.project)
	next, _ := m.Update(statusMsg{key: key, ran: ran, segments: segs, err: err})
	return next.(Model)
}

func plainLines(m Model) []string {
	return strings.Split(ansi.Strip(m.View().Content), "\n")
}

// ruleOf is the thin rule under the action bar, as the screen shows it.
func ruleOf(t *testing.T, m Model) string {
	t.Helper()
	lines := plainLines(m)
	for i, line := range lines {
		if strings.TrimSpace(line) != "" {
			return lines[i+1]
		}
	}
	t.Fatal("the surface draws nothing")
	return ""
}

var (
	ruleLeft   = statusKey{at: core.StatusRuleLeft}
	ruleRight  = statusKey{at: core.StatusRuleRight}
	alphaLine  = statusKey{at: core.StatusProjectLine, project: "alpha"}
	everyPlace = []core.Status{{At: core.StatusRuleLeft, Run: []string{"l"}}, {At: core.StatusRuleRight, Run: []string{"r"}}, {At: core.StatusProjectLine, Run: []string{"pl"}}, {At: core.StatusProject, Run: []string{"p"}}}
	errFailed  = errors.New("exit status 1")
)

// One line holds the segments that fit, whole, from the left: half a
// segment reads as a different value.
func TestStatusFitDropsWholeSegmentsFromTheRight(t *testing.T) {
	th := theme.Default()
	r := statusResult{segments: []statusrun.Segment{{Text: "aaaa"}, {Text: "bbbb"}, {Text: "cc"}}}
	for _, c := range []struct {
		room int
		want string
	}{
		{100, "aaaa  ·  bbbb  ·  cc"},
		{20, "aaaa  ·  bbbb  ·  cc"},
		{19, "aaaa  ·  bbbb"},
		{13, "aaaa  ·  bbbb"},
		{12, "aaaa"},
		{4, "aaaa"},
		{3, ""},
	} {
		if got := ansi.Strip(r.fit(th, c.room)); got != c.want {
			t.Errorf("fit(%d) = %q, want %q", c.room, got, c.want)
		}
	}
}

// A first segment wider than the room is cut, in its level's colour, and
// ends in a mark that says so: a place left blank says nothing at all. A room
// under minStatusCut holds no cut one.
func TestStatusFitCutsAFirstSegmentThatDoesNotFit(t *testing.T) {
	th := theme.Default()
	r := statusResult{segments: []statusrun.Segment{{Text: "CI main: 3 failing checks", Level: "critical"}, {Text: "5h 82%"}}}
	if got := ansi.Strip(r.fit(th, 12)); got != "CI main: 3 …" {
		t.Errorf("fit(12) = %q, want the first segment cut to CI main: 3 …", got)
	}
	if got := r.fit(th, 12); !strings.Contains(got, th.Attention.Render("CI main: 3 …")) {
		t.Errorf("fit(12) = %q, want the cut segment in the critical colour", got)
	}
	if got := ansi.Strip(r.fit(th, minStatusCut-1)); got != "" {
		t.Errorf("fit(%d) = %q, want nothing", minStatusCut-1, got)
	}
}

// Each segment takes its level's colour, and a stale answer is fainter than
// quiet throughout, so one with no level shows its command failed too.
func TestStatusFitColoursByLevel(t *testing.T) {
	th := theme.Default()
	if th.Warning.Render("x") == th.Help.Render("x") || th.Attention.Render("x") == th.Help.Render("x") {
		t.Skip("the theme renders no colour here")
	}
	segs := []statusrun.Segment{{Text: "calm", Level: "normal"}, {Text: "near", Level: "warning"}, {Text: "over", Level: "critical"}, {Text: "bare"}}
	fresh := statusResult{segments: segs}.fit(th, 100)
	for _, want := range []string{th.Help.Render("calm"), th.Warning.Render("near"), th.Attention.Render("over"), th.Help.Render("bare")} {
		if !strings.Contains(fresh, want) {
			t.Errorf("fit = %q, want it to hold %q", fresh, want)
		}
	}
	if want := th.Help.Render(segmentSeparator); !strings.Contains(fresh, want) {
		t.Errorf("fit = %q, want its separator %q as faint as a key hint", fresh, want)
	}
	stale := statusResult{segments: segs, stale: true}.fit(th, 100)
	for _, text := range append(texts(segs), segmentSeparator) {
		if !strings.Contains(stale, th.Stale.Render(text)) {
			t.Errorf("stale fit = %q, want %q drawn stale", stale, text)
		}
	}
}

// A failed run keeps the last good answer, marked stale; the next good one
// replaces it, fresh. A failure with nothing to keep keeps nothing.
func TestStatusKeepsTheLastGoodAnswer(t *testing.T) {
	m := statusSurface(t, everyPlace, 90, 30)
	m = answer(m, ruleLeft, errFailed)
	if _, ok := m.status.results[ruleLeft]; ok {
		t.Errorf("a failure with nothing before it left %+v", m.status.results[ruleLeft])
	}
	m = answer(m, ruleLeft, nil, statusrun.Segment{Text: "good"})
	m = answer(m, ruleLeft, errFailed)
	got := m.status.results[ruleLeft]
	if !got.stale || !slices.Equal(texts(got.segments), []string{"good"}) {
		t.Errorf("after a failure = %+v, want good, stale", got)
	}
	m = answer(m, ruleLeft, nil, statusrun.Segment{Text: "better"})
	if got := m.status.results[ruleLeft]; got.stale || !slices.Equal(texts(got.segments), []string{"better"}) {
		t.Errorf("after a good run = %+v, want better, fresh", got)
	}
}

// A status changed by a reload, in config.toml or in a project file, no
// longer shows the answer of the old one, and is due at once.
func TestStatusChangedByAReloadDropsItsAnswer(t *testing.T) {
	m := forgetRuns(statusSurface(t, everyPlace, 140, 30))
	m = answer(m, ruleLeft, nil, statusrun.Segment{Text: "old rule"})
	m = answer(m, alphaInfo, nil, statusrun.Segment{Text: "old info"})

	changed := slices.Clone(everyPlace)
	for i := range changed {
		changed[i].Run = []string{"other"}
	}
	m.status.config = changed
	if got := m.statusAt(core.StatusRuleLeft, ""); len(got.segments) != 0 {
		t.Errorf("rule-left after config.toml changed = %+v, want nothing", got)
	}
	if got := m.statusAt(core.StatusProject, "alpha"); len(got.segments) != 0 {
		t.Errorf("project after config.toml changed = %+v, want nothing", got)
	}
	m.runDue()
	for _, key := range []statusKey{ruleLeft, alphaInfo} {
		if !m.status.running[key.at] {
			t.Errorf("%+v not run again after its status changed", key)
		}
	}

	m = forgetRuns(statusSurface(t, everyPlace, 140, 30))
	m = answer(m, alphaInfo, nil, statusrun.Segment{Text: "old info"})
	m.projects[0].Status = []core.Status{{At: core.StatusProject, Run: []string{"own"}}}
	if got := m.statusAt(core.StatusProject, "alpha"); len(got.segments) != 0 {
		t.Errorf("project after the project file changed = %+v, want nothing", got)
	}
}

// A failed run of a status that has changed since does not mark the new
// one's answer stale.
func TestStatusFailureOfAnOldRunLeavesTheNewAnswer(t *testing.T) {
	m := forgetRuns(statusSurface(t, everyPlace, 90, 30))
	m = answer(m, ruleLeft, nil, statusrun.Segment{Text: "new"})
	next, _ := m.Update(statusMsg{key: ruleLeft, ran: core.Status{At: core.StatusRuleLeft, Run: []string{"old"}}, err: errFailed})
	m = next.(Model)
	if got := m.statusAt(core.StatusRuleLeft, ""); got.stale {
		t.Errorf("rule-left = %+v, want fresh", got)
	}
}

// The thin rule carries rule-left at its left end and rule-right at its
// right end, beside the pane and without it.
func TestStatusStandsInTheThinRule(t *testing.T) {
	for _, c := range []struct {
		name string
		w    int
		pane bool
	}{{"without the pane", 90, false}, {"beside the pane", 140, true}} {
		t.Run(c.name, func(t *testing.T) {
			m := statusSurface(t, everyPlace, c.w, 30)
			if got := m.paneWidth() > 0; got != c.pane {
				t.Fatalf("pane shown = %v at %d columns, want %v", got, c.w, c.pane)
			}
			m = answer(m, ruleLeft, nil, statusrun.Segment{Text: "left"})
			m = answer(m, ruleRight, nil, statusrun.Segment{Text: "5h 40%"}, statusrun.Segment{Text: "7d 12%"})
			rule := ruleOf(t, m)
			if !strings.Contains(rule, "── left ──") {
				t.Errorf("rule = %q, want left in it", rule)
			}
			if !strings.HasSuffix(strings.TrimRight(rule, " "), " 5h 40%  ·  7d 12% ──") {
				t.Errorf("rule = %q, want the right status at its right end", rule)
			}
			if c.pane && strings.Index(rule, "left") > strings.Index(rule, "┬") {
				t.Errorf("rule = %q, want left over the list", rule)
			}
			if c.pane && strings.Index(rule, "5h") < strings.Index(rule, "┬") {
				t.Errorf("rule = %q, want the right status over the pane", rule)
			}
		})
	}
}

// With nothing to show the rule runs through, as it did before statuses.
func TestStatusAbsentLeavesTheRuleWhole(t *testing.T) {
	m := statusSurface(t, nil, 90, 30)
	if rule := strings.TrimSpace(ruleOf(t, m)); strings.Trim(rule, "─") != "" {
		t.Errorf("rule = %q, want a plain rule", rule)
	}
}

// The pane carries project-line at the right end of its first line, and
// the project status as a section of its own under Info, one segment to a
// line.
func TestStatusStandsInThePane(t *testing.T) {
	m := statusSurface(t, everyPlace, 140, 40)
	m = answer(m, alphaLine, nil, statusrun.Segment{Text: "main ↑2"})
	m = answer(m, alphaInfo, nil, statusrun.Segment{Text: "3 open PRs"}, statusrun.Segment{Text: "CI green"})
	content := ansi.Strip(m.detail.GetContent())
	first := strings.SplitN(content, "\n", 2)[0]
	if !strings.Contains(first, "alpha") || !strings.HasSuffix(strings.TrimRight(first, " "), "main ↑2") {
		t.Errorf("first pane line = %q, want alpha with main ↑2 at its end", first)
	}
	section := strings.Index(content, "Info ─")
	if section < 0 {
		t.Fatalf("pane = %q, want an Info section", content)
	}
	if !strings.Contains(content[section:], "3 open PRs\nCI green\n") {
		t.Errorf("Info section = %q, want one segment to a line", content[section:])
	}
}

// lineSurface is a surface w columns wide on the one project name, whose
// project-line command answered segs.
func lineSurface(t *testing.T, name revier.ProjectName, w int, segs ...statusrun.Segment) Model {
	t.Helper()
	projects := hosttest.Prepare([]revier.Project{{Name: name, Path: "/p/x"}})
	m := NewWithoutWaits(&core.Core{Runtime: hosttest.NewRuntime("rt")}, projects, t.TempDir(), t.TempDir(), &config.Config{}, time.Second, theme.Default(), "")
	m.status = newStatuses(everyPlace)
	m.now = func() time.Time { return time.Unix(0, 0) }
	next, _ := m.Update(m.Survey()())
	next, _ = next.Update(tea.WindowSizeMsg{Width: w, Height: 40})
	return answer(next.(Model), statusKey{at: core.StatusProjectLine, project: name}, nil, segs...)
}

// nameRow is the pane's first line.
func nameRow(m Model) string {
	first, _, _ := strings.Cut(ansi.Strip(m.detail.GetContent()), "\n")
	return strings.TrimRight(first, " ")
}

// The key beside the project's name gives way to a project-line status that
// has no room with it, and to no other: the key stands in the help too, and a
// critical status that goes with no sign is not seen. The name is never cut
// for a status.
func TestTheEditHintGivesWayToTheProjectLineStatus(t *testing.T) {
	const long = "observability-platform-metrics-and-tracing-collector"
	for _, tc := range []struct {
		about string
		name  revier.ProjectName
		width int
		segs  []string
		want  string
	}{
		{"room for both", "api", 140, []string{"crit 92%"}, "Project  api edit alt+e                                   crit 92%"},
		{"no room with the hint", "search-index", 104, []string{"crit 92%"}, "Project  search-index             crit 92%"},
		{"room for a cut segment with the hint", "search-index", 112, []string{"3 failing checks on main"}, "Project  search-index edit alt+e   3 failing chec…"},
		{"no room without it either", long, 140, []string{"crit 92%"}, "Project  observability-platform-metrics-and-tracing-c… edit alt+e"},
		{"no answer", "search-index", 104, nil, "Project  search-index edit alt+e"},
	} {
		var segs []statusrun.Segment
		for _, text := range tc.segs {
			segs = append(segs, statusrun.Segment{Text: text, Level: statusrun.LevelCritical})
		}
		m := lineSurface(t, tc.name, tc.width, segs...)
		if got := nameRow(m); got != tc.want {
			t.Errorf("%s: first pane line = %q, want %q", tc.about, got, tc.want)
		}
		// The pointer's button ends with the name, or the key after it, and the
		// space that pads it.
		_, mc := m.margins()
		start := mc + m.listWidth() + paneChrome
		button := strings.TrimSuffix(tc.want, strings.Join(tc.segs, ""))
		if i := strings.Index(button, "   "); i >= 0 {
			button = button[:i]
		}
		y := slices.IndexFunc(plainLines(m), func(l string) bool { return strings.Contains(l, "Project  ") })
		end := start + ansi.StringWidth(button)
		if on, off := m.hoverAt(end, y).kind, m.hoverAt(end+1, y).kind; on != hoverName || off == hoverName {
			t.Errorf("%s: the pointer finds %v on the button's last cell and %v right of it, want the name button alone on the first", tc.about, on, off)
		}
	}
}

// The hint is back once the project has no project-line status, and stays
// away while an answer is stale.
func TestTheEditHintFollowsTheProjectLineStatus(t *testing.T) {
	key := statusKey{at: core.StatusProjectLine, project: "search-index"}
	m := lineSurface(t, "search-index", 104, statusrun.Segment{Text: "crit 92%"})
	m = answer(m, key, errFailed)
	if got := nameRow(m); strings.Contains(got, "alt+e") || !strings.HasSuffix(got, "crit 92%") {
		t.Errorf("first pane line = %q, want the stale status and no hint", got)
	}
	next, _ := m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	if got := nameRow(next.(Model)); !strings.Contains(got, "edit alt+e") || !strings.HasSuffix(got, "crit 92%") {
		t.Errorf("first pane line = %q on a wide terminal, want the hint and the status", got)
	}
	m = answer(m, key, nil)
	if got := nameRow(m); got != "Project  search-index edit alt+e" {
		t.Errorf("first pane line = %q with the status gone, want the hint back", got)
	}
}

// What stands in the key's place for a project with no file to edit is a
// fact, and gives way to no status.
func TestAFactInTheKeysPlaceGivesWayToNoStatus(t *testing.T) {
	m := lineSurface(t, "search-index", 104, statusrun.Segment{Text: "crit 92%"})
	m.assistant = m.projects[0]
	if got := ansi.Strip(m.nameLine("search-index", m.factsWidth())); !strings.Contains(got, "built in, in no file") {
		t.Errorf("first pane line = %q, want it to say that the project is built in", got)
	}
	m.projects[0].Unparsed = true
	if got := ansi.Strip(m.nameLine("search-index", m.factsWidth())); !strings.Contains(got, "does not load") {
		t.Errorf("first pane line = %q, want it to say that the file does not load", got)
	}
}

// A project with no answer yet shows no section.
func TestStatusSectionWaitsForAnAnswer(t *testing.T) {
	m := statusSurface(t, everyPlace, 140, 40)
	if content := ansi.Strip(m.detail.GetContent()); strings.Contains(content, "Info") {
		t.Errorf("pane = %q, want no Info section before an answer", content)
	}
}

// A title the project's table sets heads the section over the shared one's.
func TestStatusSectionTakesItsTitle(t *testing.T) {
	m := statusSurface(t, everyPlace, 140, 40, core.Status{At: core.StatusProject, Title: "Tickets"})
	m = answer(m, alphaInfo, nil, statusrun.Segment{Text: "2 assigned"})
	content := ansi.Strip(m.detail.GetContent())
	if !strings.Contains(content, "Tickets ─") || strings.Contains(content, "Info") {
		t.Errorf("pane = %q, want the section titled Tickets", content)
	}
}

// Nothing runs while the popup is hidden.
func TestStatusRunsNothingWhileHidden(t *testing.T) {
	m := statusSurface(t, everyPlace, 90, 30)
	m = forgetRuns(m)
	m.sched.hide()
	if cmd := m.runDue(); cmd != nil {
		t.Error("runDue started a run while hidden")
	}
	if len(m.status.running) != 0 || len(m.status.started) != 0 {
		t.Errorf("hidden: running %v, started %v, want neither", m.status.running, m.status.started)
	}
}

// A place whose command is still running, or ran less than its wait ago, is
// not started again; one whose wait is up and whose run answered is.
func TestStatusStartsOneRunOfAPlaceAtATime(t *testing.T) {
	m := statusSurface(t, []core.Status{{At: core.StatusRuleLeft, Run: []string{"l"}}}, 90, 30)
	at := time.Date(2026, 10, 16, 12, 0, 0, 0, time.UTC)
	m.now = func() time.Time { return at }
	m = forgetRuns(m)
	if m.runDue() == nil || !m.status.running[core.StatusRuleLeft] {
		t.Fatal("the first runDue started nothing")
	}
	at = at.Add(2 * statusrun.Every)
	if m.runDue() != nil {
		t.Error("a second run started while the first is running")
	}
	m = answer(m, ruleLeft, nil, statusrun.Segment{Text: "done"})
	if m.runDue() == nil {
		t.Error("a key past its wait with no run out started nothing")
	}
	m = answer(m, ruleLeft, nil, statusrun.Segment{Text: "done"})
	at = at.Add(statusrun.Every / 2)
	if m.runDue() != nil {
		t.Error("a key started again before its wait was up")
	}
}

// The pane's places run for the selected project, told which one it is.
func TestStatusRunsThePaneForTheSelectedProject(t *testing.T) {
	m := statusSurface(t, everyPlace, 90, 30)
	for _, key := range []statusKey{alphaLine, alphaInfo} {
		if _, ok := m.status.started[key]; !ok || !m.status.running[key.at] {
			t.Errorf("%+v not started for the selected project", key)
		}
	}
	for key := range m.status.started {
		if key.project == "beta" {
			t.Errorf("%+v started for a project not selected", key)
		}
	}
}

// A pane place runs once at a time: a cursor moved on while it runs starts
// nothing for the project it reached, and the answer runs the place for
// that project, so a run down the list costs one project's runs.
func TestStatusCursorMovedWhileAPlaceRunsWaitsForItsAnswer(t *testing.T) {
	m := statusSurface(t, everyPlace, 90, 30)
	betaInfo := statusKey{at: core.StatusProject, project: "beta"}
	m.selectName("beta")
	if cmd := m.followSelection(); cmd != nil {
		t.Error("the cursor on beta started a run while alpha's are out")
	}
	if _, ok := m.status.started[betaInfo]; ok {
		t.Errorf("%+v started while alpha's run of the place is out", betaInfo)
	}
	m = answer(m, alphaInfo, nil, statusrun.Segment{Text: "alpha's"})
	if _, ok := m.status.started[betaInfo]; !ok || !m.status.running[core.StatusProject] {
		t.Errorf("%+v not started once alpha's run answered", betaInfo)
	}
	if _, ok := m.status.started[statusKey{at: core.StatusProjectLine, project: "beta"}]; ok {
		t.Error("beta's project-line started while alpha's still runs")
	}
}

// A reload that leaves no status ends the beat, and one that brings a status
// back starts it again.
func TestStatusBeatEndsWithTheLastStatus(t *testing.T) {
	m := statusSurface(t, everyPlace, 90, 30)
	m.status.beating = true
	m.status.config = nil
	if cmd := m.beat(); cmd != nil || m.status.beating {
		t.Error("a beat with no status left set another")
	}
	if cmd := m.retakeStatuses(everyPlace); cmd == nil || !m.status.beating {
		t.Error("a reload that brought a status back started no beat")
	}
}

// New marks the beat out for Init, which runs on a copy: a reload after it
// starts no second beat chain.
func TestStatusInitBeatIsKept(t *testing.T) {
	projects := hosttest.Prepare([]revier.Project{{Name: "alpha", Path: "/p/alpha"}})
	projects[0].Status = []core.Status{{At: core.StatusProject, Run: []string{"p"}}}
	m := NewWithoutWaits(&core.Core{Runtime: hosttest.NewRuntime("rt")}, projects, t.TempDir(), t.TempDir(), &config.Config{}, time.Second, theme.Default(), "")
	if m.firstBeat() == nil || !m.status.beating {
		t.Fatal("a surface with a status starts no beat")
	}
	if cmd := m.retakeStatuses(nil); cmd != nil {
		if _, ok := cmd().(statusBeatMsg); ok {
			t.Error("a reload started a second beat")
		}
	}

	none := NewWithoutWaits(&core.Core{Runtime: hosttest.NewRuntime("rt")}, hosttest.Prepare([]revier.Project{{Name: "beta", Path: "/p/beta"}}), t.TempDir(), t.TempDir(), &config.Config{}, time.Second, theme.Default(), "")
	if none.firstBeat() != nil {
		t.Error("a surface with no status started a beat")
	}
}

// The panel's status is the top bar's, which `revier summary` runs: the
// surface runs none of it, and a config.toml with that status alone starts
// no beat.
func TestStatusOfThePanelRunsNothing(t *testing.T) {
	m := statusSurface(t, []core.Status{{At: core.StatusPanel, Run: []string{"p"}}}, 90, 30)
	m = forgetRuns(m)
	if cmd := m.runDue(); cmd != nil || len(m.status.started) != 0 {
		t.Errorf("runDue started %v, want nothing for the panel", m.status.started)
	}
	if m.anyStatus() {
		t.Error("anyStatus is true for a panel status alone")
	}
}
