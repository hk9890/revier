package tui

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"charm.land/bubbles/v2/list"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/session"
	"github.com/hk9890/revier/internal/theme"
	"github.com/hk9890/revier/pkg/revier"
)

// A restore step that failed, with no state to claim while the walk runs,
// keeps no state column, and its reason goes on lines of its own under the
// step at the pane's width: in the narrow column right of the name it broke
// mid-word over a dozen lines.
func TestAFailedStepsReasonTakesThePanesWidth(t *testing.T) {
	th := theme.Default()
	sf := surface{theme: th, spun: th}
	why := "hc: open srv: the command did not start: exec format error: \"/home/u/dev/github/revier/.claude/worktrees/tui-fixes-lookmax/srvbin\""
	blocks := restoreSteps(sf, session.Session{}, core.Restored{{RestoreStep: core.RestoreStep{Project: "broken", Target: "srv", Action: core.RestoreLaunch}, Err: errors.New(why)}}, 56, false)
	lines := strings.Split(strings.TrimSuffix(ansi.Strip(blocks[0].rows), "\n"), "\n")
	if len(lines) < 3 || !strings.Contains(lines[1], "failed") || strings.TrimRight(lines[1], " ") != lines[1] {
		t.Fatalf("lines = %q, want the step alone on its row", lines)
	}
	for _, l := range lines[2:] {
		if !strings.HasPrefix(l, strings.Repeat(" ", planRestIndent)) || lipgloss.Width(l) > 56 {
			t.Errorf("line %q, want it under the operation, within the pane", l)
		}
	}
	if len(lines)-2 > 4 {
		t.Errorf("reason takes %d lines, want it at the pane's width:\n%s", len(lines)-2, strings.Join(lines, "\n"))
	}
	if flat := strings.Join(strings.Fields(strings.Join(lines[2:], " ")), " "); !strings.Contains(strings.ReplaceAll(flat, "/ ", "/"), "tui-fixes-lookmax/srvbin") {
		t.Errorf("reason = %q, want the path broken only after a slash", flat)
	}
}

// A plan taller than the pane folds the projects that only keep or open to
// a line each, then cuts projects with a line that counts them: the first
// ones while a walk runs, so the last step stays in view, else the last.
func TestARestorePlanTallerThanThePaneFoldsAndCounts(t *testing.T) {
	th := theme.Default()
	var blocks []planBlock
	for i := range 8 {
		blocks = append(blocks, planBlock{
			rows:   fmt.Sprintf("p%d\n home\n claude\n", i),
			folded: fmt.Sprintf("p%d kept\n", i),
		})
	}
	if got := fitPlan(th, blocks, 0, 60, false); lineCount(got) != 8*3+7 {
		t.Errorf("no room given: %d lines, want every project whole", lineCount(got))
	}
	if got := ansi.Strip(fitPlan(th, blocks, 10, 60, false)); lineCount(got) != 8 || strings.Contains(got, "more") {
		t.Errorf("folded = %q, want a line a project", got)
	}
	got := ansi.Strip(fitPlan(th, blocks, 5, 60, true))
	if lineCount(got) > 5 || !strings.HasPrefix(got, "… 4 more projects") || !strings.HasSuffix(got, "p7 kept\n") {
		t.Errorf("cut while running = %q, want the last projects and the count of the first", got)
	}
	got = ansi.Strip(fitPlan(th, blocks, 5, 60, false))
	if !strings.HasPrefix(got, "p0 kept") || !strings.HasSuffix(got, "… 4 more projects\n") {
		t.Errorf("cut plan = %q, want the first projects and the count of the rest", got)
	}
}

// A cut plan keeps the projects the reader must see, in the plan's order, and
// drops the others first. Where those do not fit either, the line that counts
// what is cut says what they hold.
func TestACutPlanKeepsWhatMustBeRead(t *testing.T) {
	th := theme.Default()
	var blocks []planBlock
	for i := range 8 {
		blocks = append(blocks, planBlock{rows: fmt.Sprintf("p%d\n home\n claude\n", i), folded: fmt.Sprintf("p%d idle\n", i)})
	}
	for _, i := range []int{4, 7} {
		blocks[i].folded, blocks[i].must = "", []string{mustWorking}
	}
	got := ansi.Strip(fitPlan(th, blocks, 10, 60, false))
	if want := "p0 idle\n\np4\n home\n claude\n\np7\n home\n claude\n… 5 more projects\n"; got != want {
		t.Errorf("cut plan = %q, want %q", got, want)
	}
	if got := ansi.Strip(fitPlan(th, blocks, 5, 60, false)); !strings.HasPrefix(got, "p4\n") || !strings.HasSuffix(got, "… 7 more projects · 1 working\n") {
		t.Errorf("plan cut further = %q, want the first working project and the other one counted", got)
	}
	if got := ansi.Strip(fitPlan(th, blocks, 5, 60, true)); !strings.HasPrefix(got, "… 7 more projects · 1 working\n") || !strings.Contains(got, "p7\n") {
		t.Errorf("cut while running = %q, want the last project kept", got)
	}
}

// A project whose agents are at rest, and one that only opens as recorded,
// fold to a line where the plan is too long; a project with a working agent or
// with a skip does not, and is counted by it where it is cut.
func TestAPlanFoldsWhatNeedsNoReading(t *testing.T) {
	th := theme.Default()
	plan := func(status revier.Status) planBlock {
		s := shutdown{step: shutConfirm, planned: true, plan: []core.CloseStep{{Project: "shop", Target: "home",
			Agents: []revier.AgentView{{State: revier.AgentState{Harness: "claude", Status: status}}}}}}
		return s.planBlocks(th, 60)[0]
	}
	for _, at := range []revier.Status{revier.StatusIdle, revier.StatusDone, revier.StatusUnknown} {
		if b := plan(at); !strings.Contains(ansi.Strip(b.folded), "shop") || len(b.must) != 0 {
			t.Errorf("%v: folded %q, must %q; want one line", at, b.folded, b.must)
		}
	}
	for at, word := range map[revier.Status]string{revier.StatusWorking: mustWorking, revier.StatusBlocked: mustAnswer} {
		if b := plan(at); b.folded != "" || !slices.Equal(b.must, []string{word}) {
			t.Errorf("%v: folded %q, must %q; want it whole and counted as %q", at, b.folded, b.must, word)
		}
	}

	sf := surface{theme: th, spun: th}
	c := &core.Core{}
	saved := session.Session{Projects: []session.Project{{Name: "gone", Targets: []session.Target{{Name: "home"}}}}}
	if b := restoreSteps(sf, saved, c.RestorePreview(saved, core.Report{}, nil), 60, true)[0]; b.folded != "" || !slices.Equal(b.must, []string{mustSkip}) {
		t.Errorf("skip: folded %q, must %q; want it whole and counted", b.folded, b.must)
	}
	// An agent that ended in a workspace still open is skipped too: the restore
	// keeps the workspace as it is.
	kept := core.Restored{{RestoreStep: core.RestoreStep{Project: "shop", Target: "home", Action: core.RestoreRunning, Resumes: []core.Resume{{Harness: "claude"}}}}}
	if b := restoreSteps(sf, session.Session{}, kept, 60, true)[0]; !slices.Equal(b.must, []string{mustSkip}) {
		t.Errorf("an agent gone from an open workspace: must %q, want it counted", b.must)
	}
}

// A workspace that ran already can hold another agent where a recorded one was.
// The plan names the conversation the restore leaves, and not that agent.
func TestThePlanNamesTheConversationARunningWorkspaceDoesNotResume(t *testing.T) {
	th := theme.Default()
	ref := revier.TargetRef{Host: "hc", ID: "1"}
	sf := surface{theme: th, spun: th, views: []revier.ProjectView{{
		Project: revier.Project{Name: "shop"}, Targets: []revier.TargetView{{Name: "home", Ref: ref}},
		Agents: []revier.AgentView{{Ref: ref, State: revier.AgentState{Harness: "claude", Activity: "another task"}}},
	}}}
	plan := core.Restored{{
		RestoreStep: core.RestoreStep{Project: "shop", Target: "home", Action: core.RestoreRunning, Resumes: []core.Resume{{Harness: "claude", Session: "abc-123"}}},
		Agents:      []core.AgentOutcome{core.AgentNotResumed},
	}}
	b := restoreSteps(sf, session.Session{}, plan, 80, true)[0]
	rows := strings.Join(strings.Fields(ansi.Strip(b.rows)), " ")
	if !strings.Contains(rows, "abc-123 not resumed: its workspace ran already") || strings.Contains(rows, "another task") {
		t.Errorf("rows = %q, want the conversation named as not resumed", rows)
	}
	if !slices.Equal(b.must, []string{mustSkip}) {
		t.Errorf("must = %q, want it counted as a skip", b.must)
	}
}

// A recorded agent's row shows the live agent that holds its conversation,
// wherever that one runs in the workspace. One the survey could not read makes
// no claim.
func TestThePlanPairsARecordedAgentWithTheOneThatHoldsItsConversation(t *testing.T) {
	th := theme.Default()
	ref := revier.TargetRef{Host: "hc", ID: "1"}
	live := func(id revier.SessionID, activity string) revier.AgentView {
		return revier.AgentView{Ref: ref, State: revier.AgentState{Harness: "claude", Session: id, Activity: activity}}
	}
	saved := session.Session{Projects: []session.Project{{Name: "shop", Targets: []session.Target{{Name: "home", Agents: []session.Agent{
		{Harness: "claude", Session: "aaa"}, {Harness: "claude", Session: "bbb"},
	}}}}}}
	for name, tc := range map[string]struct {
		agents []revier.AgentView
		want   []string
	}{
		"the second alone": {[]revier.AgentView{live("bbb", "task b")}, []string{"aaa not resumed: its workspace ran already", "task b"}},
		"in another order": {[]revier.AgentView{live("bbb", "task b"), live("aaa", "task a")}, []string{"task a", "task b"}},
		"one not read":     {[]revier.AgentView{live("", "task c"), live("bbb", "task b")}, []string{"aaa unknown whether an agent holds it", "task b"}},
	} {
		sf := surface{theme: th, spun: th, views: []revier.ProjectView{{
			Project: revier.Project{Name: "shop"}, Targets: []revier.TargetView{{Name: "home", Host: "hc", Available: true, Ref: ref}}, Agents: tc.agents,
		}}}
		c := &core.Core{Runtime: hosttest.NewRuntime("hc")}
		rows := strings.Join(strings.Fields(ansi.Strip(restoreSteps(sf, saved, c.RestorePreview(saved, core.Report{Views: sf.views}, nil), 100, true)[0].rows)), " ")
		first, second := strings.Index(rows, tc.want[0]), strings.Index(rows, tc.want[1])
		if first < 0 || second < first || strings.Contains(rows, "not running") {
			t.Errorf("%s: rows = %q, want %q in order", name, rows, tc.want)
		}
	}
}

// A conversation that may run must be read, so a cut plan counts it.
func TestACutPlanCountsAConversationThatMayRun(t *testing.T) {
	th := theme.Default()
	plan := core.Restored{{
		RestoreStep: core.RestoreStep{Project: "shop", Target: "home", Action: core.RestoreRunning, Resumes: []core.Resume{{Harness: "claude", Session: "abc-123"}}},
		Agents:      []core.AgentOutcome{core.AgentMayRun},
	}}
	b := restoreSteps(surface{theme: th, spun: th}, session.Session{}, plan, 80, true)[0]
	if got := countWords(b.must); got != "1 unknown" {
		t.Errorf("counted as %q, want 1 unknown", got)
	}
}

// The footer names what a restore left out and why: a project whose file is
// gone once, a target of any other by its project, and the agents by their
// count. It names what failed first. A window, which no restore opens, and a
// restore that opened or kept every target say nothing.
func TestTheFooterNamesWhatARestoreSkipped(t *testing.T) {
	step := func(project revier.ProjectName, target revier.TargetName, action core.RestoreAction) core.RestoreResult {
		return core.RestoreResult{RestoreStep: core.RestoreStep{Project: project, Target: target, Action: action}}
	}
	failed := step("shop", "home", core.RestoreLaunch)
	failed.Err = errors.New("broke")
	half := step("shop", "home", core.RestoreLaunch)
	half.Agents = []core.AgentOutcome{core.AgentResumed, core.AgentDropped, core.AgentDropped}
	half.Resumes = make([]core.Resume, 3)
	left := step("shop", "home", core.RestoreRunning)
	left.Agents = []core.AgentOutcome{0, core.AgentNotResumed}
	left.Resumes = make([]core.Resume, 2)
	doubt := step("shop", "home", core.RestoreRunning)
	doubt.Agents = []core.AgentOutcome{core.AgentMayRun, core.AgentNotResumed}
	doubt.Resumes = make([]core.Resume, 2)
	for _, tc := range []struct {
		name     string
		restored core.Restored
		back     error
		want     string
	}{
		{"projects gone", core.Restored{
			step("deleted", "home", core.RestoreNoProject), step("deleted", "agent", core.RestoreNoProject),
			step("billing", "home", core.RestoreRunning), step("renamed", "home", core.RestoreNoProject),
		}, nil, "the restore of work: deleted, renamed skipped (no such project)"},
		{"refused and failed", core.Restored{step("broken", "home", core.RestoreRefused), failed}, nil,
			"the restore of work: shop:home did not open; broken:home skipped (refused by its project file; see revier doctor)"},
		{"agents", core.Restored{half}, nil, "the restore of work: 2 agents of shop skipped (no agent panel to start in)"},
		{"left in an open workspace", core.Restored{left}, nil, "the restore of work: 1 agent of shop skipped (not resumed: its workspace ran already)"},
		{"in doubt", core.Restored{doubt}, nil,
			"the restore of work: 1 agent of shop skipped (not resumed: its workspace ran already); unknown whether an agent holds 1 conversation"},
		{"no way home", core.Restored{step("deleted", "home", core.RestoreNoProject)}, errors.New("could not return to shop: boom"),
			"the restore of work: deleted skipped (no such project); return home failed: shop"},
		{"nothing skipped", core.Restored{step("a", "home", core.RestoreRunning), step("b", "home", core.RestoreLaunch), step("b", "editor", core.RestoreWindow)}, nil, ""},
	} {
		sc := newSessionsScreen(theme.Default())
		err := sc.restored(restoredMsg{id: "1", name: "work", current: "shop", restored: tc.restored, back: tc.back})
		got := ""
		if err != nil {
			got, _ = short(err, true)
		}
		if got != tc.want {
			t.Errorf("%s: footer = %q, want %q", tc.name, got, tc.want)
		}
	}
}

// The footer names a few targets that did not open, and counts the rest.
func TestNamedFewCountsPastTwo(t *testing.T) {
	for names, want := range map[string]string{
		"a":       "a",
		"a,b,c":   "a, b, c",
		"a,b,c,d": "a, b and 2 more",
	} {
		if got := namedFew(strings.Split(names, ","), 2); got != want {
			t.Errorf("namedFew(%s) = %q, want %q", names, got, want)
		}
	}
}

// A sessions list too narrow for the name column cuts the name with a mark,
// not the row at the list's edge.
func TestANarrowSessionRowMarksItsCutName(t *testing.T) {
	th := theme.Default()
	s := session.Session{ID: "2026-12-05T15-55-12", Name: "a-very-long-session-name"}
	d := sessionDelegate{theme: th, idWidth: len(s.ID), nameWidth: lipgloss.Width(s.Name)}
	l := list.New([]list.Item{sessionItem{session: s}}, d, 40, 5)
	var b strings.Builder
	d.Render(&b, l, 1, sessionItem{session: s})
	if row := strings.TrimRight(ansi.Strip(b.String()), " "); !strings.HasSuffix(row, "…") || lipgloss.Width(row) > 40 {
		t.Errorf("row = %q, want the name cut with a mark within 40 cells", row)
	}
}

// With no session saved, the footer offers no Enter, and the save key the
// empty screen points to keeps its place.
func TestAnEmptySessionsScreenOffersNoRestore(t *testing.T) {
	sc := newSessionsScreen(theme.Default())
	for _, k := range sc.help(surface{keys: newKeyMap()}) {
		if k.Help().Desc == "restore" {
			t.Errorf("footer offers %q with no session, want no restore", k.Help().Key)
		}
	}
}

// The name step's lines each keep their last word on a 40-column terminal.
func TestTheNameStepsHintsKeepTheirLastWord(t *testing.T) {
	th := theme.Default()
	sc := newSessionsScreen(th)
	for _, line := range strings.Split(ansi.Strip(sc.nameScreen(surface{theme: th, list: 38})), "\n") {
		if words := strings.Fields(line); len(words) == 1 {
			t.Errorf("line %q holds one word alone", line)
		}
	}
	silent, rt := agentSurface(t, "agent idle")
	rt.SetInstancesErr(errors.New("no answer"))
	silent.views = silent.core.Survey(t.Context(), silent.projects).Views
	for found, sf := range map[string]surface{
		"Surveying what is open now":  {},
		"Nothing is open to save":     {settled: core.Settled{Surveyed: true}},
		"What is open now is unknown": silent,
	} {
		sf.theme, sf.list = th, 80
		text := ansi.Strip(sc.nameScreen(sf))
		for line := range strings.Lines(text) {
			if first := strings.TrimSpace(line)[:1]; first != strings.ToUpper(first) {
				t.Errorf("line %q starts in lower case", line)
			}
		}
		if !strings.Contains(text, found) || !strings.Contains(text, "A restore finds the session by its name too") {
			t.Errorf("text = %q, want %q and the session named", text, found)
		}
	}
}

// The start dialog's title takes its short form where the long one would
// lose the time at its end.
func TestANarrowStartDialogTitleKeepsTheTime(t *testing.T) {
	at := time.Date(2026, 12, 5, 16, 1, 0, 0, time.Local)
	m := onTerminal(t, nil, t.TempDir(), 36, 10)
	m.now = func() time.Time { return at }
	m.screen, *m.resume = m.resume, resumeScreen{at: at, unclean: true}
	if got := m.resume.when(m.surface()); got != "Ended without shutdown · 16:01" {
		t.Errorf("title = %q, want the short form with the time", got)
	}
	m.resume.unclean = false
	if got := m.resume.when(m.surface()); got != "revier was shut down at 16:01." {
		t.Errorf("title = %q, want the long form where it fits", got)
	}
	m.resume.at = at.AddDate(0, 0, -1)
	if got := m.resume.when(m.surface()); got != "Shut down at 2026-12-04 16:01" {
		t.Errorf("title = %q, want the short form with the date and time", got)
	}
	m = onTerminal(t, nil, t.TempDir(), 120, 40)
	m.now = func() time.Time { return at }
	m.screen, *m.resume = m.resume, resumeScreen{at: at, unclean: true}
	if got := m.resume.when(m.surface()); got != "What was open last changed at 16:01." {
		t.Errorf("title = %q, want the long form where it fits", got)
	}
}

// The names of a running restore's plan stand in a column measured over the
// whole session: a longer name that a later step brings moves no reason.
func TestTheColumnsOfARunningRestoreStandStill(t *testing.T) {
	th := theme.Default()
	sf := surface{theme: th, spun: th}
	step := func(project revier.ProjectName, target revier.TargetName) core.RestoreResult {
		return core.RestoreResult{RestoreStep: core.RestoreStep{Project: project, Target: target, Action: core.RestoreRefused}}
	}
	held := func(name revier.ProjectName, target revier.TargetName) session.Project {
		return session.Project{Name: name, Targets: []session.Target{{Name: target}}}
	}
	s := session.Session{Projects: []session.Project{held("shop", "home"), held("docs", "documentation-site")}}
	steps := core.Restored{step("shop", "home"), step("docs", "documentation-site")}
	reason := func(steps core.Restored) int {
		row := strings.Split(ansi.Strip(restoreSteps(sf, s, steps, 80, false)[0].rows), "\n")[1]
		at := strings.Index(row, "refused")
		if at < 0 {
			t.Fatalf("row = %q, want the reason on it", row)
		}
		return at
	}
	if first, last := reason(steps[:1]), reason(steps); first != last {
		t.Errorf("the reason stands at column %d after the first step and at %d after the last, want it to stand still", first, last)
	}
}

// What folded projects hold stands in one column under names of any length, and
// a name too long for its column keeps its end.
func TestFoldedProjectsHoldTheirCountsInOneColumn(t *testing.T) {
	th := theme.Default()
	names := []revier.ProjectName{"infra", "api-gateway", "observability-platform-metrics-and-tracing-collector"}
	var s session.Session
	var steps core.Restored
	var plan []core.CloseStep
	for _, name := range names {
		s.Projects = append(s.Projects, session.Project{Name: name, Targets: []session.Target{{Name: "home"}}})
		steps = append(steps, core.RestoreResult{RestoreStep: core.RestoreStep{Project: name, Target: "home", Action: core.RestoreRunning}})
		plan = append(plan, core.CloseStep{Project: name, Target: "1 target"})
	}
	closing := shutdown{plan: plan}
	for what, blocks := range map[string][]planBlock{
		"restore":  restoreSteps(surface{theme: th, spun: th}, s, steps, 56, true),
		"shutdown": closing.planBlocks(th, 56),
	} {
		column := -1
		for i, b := range blocks {
			row := strings.TrimSuffix(ansi.Strip(b.folded), "\n")
			before, _, ok := strings.Cut(row, "1 target")
			if at := lipgloss.Width(before); !ok || column >= 0 && at != column || lipgloss.Width(row) > 56 {
				t.Errorf("%s: row %q, want its count at column %d within the pane", what, row, column)
			} else {
				column = at
			}
			if end := string(names[i][max(len(names[i])-9, 0):]); !strings.Contains(row, end) {
				t.Errorf("%s: row %q, want the end of the name %q", what, row, end)
			}
		}
	}
}

// A plan costs what its projects do: the spinner draws it again eight times a
// second. Cut on each row anew, the names of the whole plan made it the square.
func TestAPlanCostsAsManyDrawsAsItHasProjects(t *testing.T) {
	th := theme.Default()
	cost := func(projects int) float64 {
		var plan []core.CloseStep
		for i := range projects {
			for _, target := range []revier.TargetName{"home", "agent"} {
				plan = append(plan, core.CloseStep{Project: revier.ProjectName(fmt.Sprintf("a-project-of-the-platform-team-%03d", i)), Target: target})
			}
		}
		s := shutdown{plan: plan}
		return testing.AllocsPerRun(3, func() { s.planBlocks(th, 56) })
	}
	if few, many := cost(20), cost(80); many > 6*few {
		t.Errorf("a plan of 80 projects takes %.0f allocations and one of 20 %.0f, want about four times as many", many, few)
	}
}

// A short name leaves its free cells to the steps that a long list of them
// needs: beside one long name, no row of a close said whole what it closes.
func TestAFoldedCloseSaysItsStepsBesideALongName(t *testing.T) {
	th := theme.Default()
	var plan []core.CloseStep
	for _, project := range []revier.ProjectName{"infra-0", "infra-1", "observability-platform-metrics-and-tracing"} {
		for _, target := range []revier.TargetName{"home", "tests", "server", "database"} {
			plan = append(plan, core.CloseStep{Project: project, Target: target})
		}
	}
	s := shutdown{plan: plan}
	blocks := s.planBlocks(th, 56)
	var at []int
	for i, b := range blocks {
		row := strings.TrimSuffix(ansi.Strip(b.folded), "\n")
		if lipgloss.Width(row) > 56 {
			t.Errorf("row %q is %d wide", row, lipgloss.Width(row))
		}
		if i < 2 {
			before, _, ok := strings.Cut(row, "home, tests, server, database")
			if !ok {
				t.Errorf("row %q, want every step that closes", row)
			}
			at = append(at, lipgloss.Width(before))
		} else if !strings.Contains(row, "tracing ") || !strings.Contains(row, "home") {
			t.Errorf("row %q, want the end of the name and the first step", row)
		}
	}
	if at[0] != at[1] {
		t.Errorf("the steps start at columns %v, want one", at)
	}
}

// A name that fits beside what its project holds is whole.
func TestAFoldedNameThatFitsIsWhole(t *testing.T) {
	const name = "observability-platform-metrics-agent"
	s := shutdown{plan: []core.CloseStep{{Project: name, Target: "home"}, {Project: "infra", Target: "home"}}}
	for _, b := range s.planBlocks(theme.Default(), 56) {
		if row := ansi.Strip(b.folded); strings.Contains(row, "…") || !strings.Contains(row, "home") {
			t.Errorf("row %q, want the name and the step whole", row)
		}
	}
}

// A project whose host stopped answering can still run, so its folded row says
// that its state is unknown, as its whole rows do (decisions/0206). It says it no
// more once the host answers.
func TestAFoldedProjectOfASilentHostIsUnknown(t *testing.T) {
	sf, rt := agentSurface(t, "agent idle")
	saved := session.Session{Projects: []session.Project{{Name: "demo", Targets: []session.Target{{Name: "home"}}}}}
	folded := func() string {
		views := sf.core.Survey(t.Context(), sf.projects).Views
		sf.views = views
		plan := sf.core.RestorePreview(saved, core.Report{Views: views}, sf.projects)
		return strings.Join(strings.Fields(ansi.Strip(restoreSteps(sf, saved, plan, 56, true)[0].folded)), " ")
	}
	answers := folded()
	if !strings.Contains(answers, "keep demo 1 target") {
		t.Errorf("row = %q, want the project kept", answers)
	}
	rt.SetInstancesErr(errors.New("no answer"))
	if row := folded(); !strings.Contains(row, "open demo unknown") {
		t.Errorf("row of a silent host = %q, want its state unknown", row)
	}
	rt.SetInstancesErr(nil)
	if row := folded(); row != answers {
		t.Errorf("row = %q once the host answers, want %q", row, answers)
	}
}
