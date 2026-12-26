package tui

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/hk9890/revier/internal/app"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/session"
	"github.com/hk9890/revier/internal/theme"
	"github.com/hk9890/revier/pkg/revier"
)

// shutdownOver is a model on the shutdown screen with s up, w by h cells.
func shutdownOver(t *testing.T, s shutdown, w, h int) Model {
	t.Helper()
	m := onTerminal(t, nil, t.TempDir(), w, h)
	m.screen, *m.shut = m.shut, s
	return m
}

var homeStep = core.CloseStep{Project: "demo", Target: "home", Ref: revier.TargetRef{Host: "rt", ID: "1"}}

// shutRowsText is the text of the shutdown confirm.
func shutRowsText(m Model) string {
	text, _ := m.shut.text(m.surface())
	return text
}

// A step the walk asked to close and still waits for, and the step that
// runs, draw the spinner's frame and not the check a done step has; a step
// the wait confirmed closed draws the check in the colour of a step that
// went well. The start glyph, which a restore plan draws for an open, is on
// none of them.
func TestAStepNotClosedYetDrawsNoCheck(t *testing.T) {
	m := shutdownOver(t, shutdown{
		step: shutConfirm, running: true, plan: []core.CloseStep{homeStep, homeStep},
		walk: walk{closed: core.Closed{{CloseStep: homeStep}}, last: core.Progress{Phase: core.PhaseClose, Label: "editor"}},
	}, 120, 40)
	g := m.theme.Glyphs
	p := ansi.Strip(m.shut.detail(m.surface()))
	if strings.Contains(p, g.Keep) || strings.Contains(p, g.Start) {
		t.Errorf("pane = %q, want no step marked done or started while it runs", p)
	}
	if !strings.Contains(p, g.Working+" waiting") || !strings.Contains(p, g.Working+" closing") {
		t.Errorf("pane = %q, want the step waited for and the one that runs in the spinner's frame", p)
	}

	m.shut.running, m.shut.step, m.shut.closed = false, shutDone, core.Closed{{CloseStep: homeStep}}
	done := m.shut.detail(m.surface())
	if !strings.Contains(done, m.theme.Running.Render(g.Keep+" closed")) {
		t.Errorf("pane = %q, want the step closed drawn with the check", done)
	}
}

// A close the plan holds will happen, so it draws the close mark, not the
// mark a restore plan draws for a step it skips: with that mark a close read
// as one refused.
func TestAPlannedCloseIsNotMarkedAsASkip(t *testing.T) {
	m := shutdownOver(t, shutdown{step: shutConfirm, planned: true, plan: []core.CloseStep{homeStep}}, 120, 40)
	g := m.theme.Glyphs
	p := ansi.Strip(m.shut.detail(m.surface()))
	if !strings.Contains(p, g.Close+" close") || strings.Contains(p, g.Skip) {
		t.Errorf("pane = %q, want the close marked %q and no skip mark %q", p, g.Close, g.Skip)
	}
}

// While a close runs, the list's column says what it does and leaves the
// key that stops it to the footer: the two said it twice, and the column
// wrapped its last word alone.
func TestARunningCloseSaysItsKeyOnlyInTheFooter(t *testing.T) {
	m := shutdownOver(t, shutdown{step: shutConfirm, running: true, plan: []core.CloseStep{homeStep},
		walk: walk{last: core.Progress{Phase: core.PhaseClose, N: 1, Of: 1, Label: "home", Closed: core.CloseResult{CloseStep: homeStep}}}}, 120, 40)
	if rows := ansi.Strip(shutRowsText(m)); strings.Contains(rows, "ctrl+c") || !strings.Contains(rows, "closing 1 of 1: demo home") {
		t.Errorf("rows = %q, want what runs and no key", rows)
	}
	if foot := ansi.Strip(m.footer()); !strings.Contains(foot, "ctrl+c cancels") {
		t.Errorf("footer = %q, want the cancel key", foot)
	}
}

// A shutdown whose cancel ended only the wait shows its result in the
// colour of what went wrong, not in that of a shutdown complete, and says
// the cancel ended the wait.
func TestAShutdownCancelledWhileWaitingSaysSo(t *testing.T) {
	m := shutdownOver(t, shutdown{step: shutConfirm, running: true, plan: []core.CloseStep{homeStep},
		walk: walk{cancelled: true}}, 120, 40)
	next, _ := m.shutDown(shutdownMsg{closed: core.Closed{{CloseStep: homeStep, Open: true}}})
	m = next.(Model)
	rows := shutRowsText(m)
	if !strings.Contains(rows, m.theme.Attention.Render("0 targets closed · 1 still open")) {
		t.Errorf("rows = %q, want the result in the attention colour", rows)
	}
	if !strings.Contains(ansi.Strip(rows), "cancelled while waiting; they may still close") {
		t.Errorf("rows = %q, want the cancel of the wait said", ansi.Strip(rows))
	}
}

// A del whose cancel ended only the wait names what it closed and says the
// cancel, rather than a bare count of steps still open.
func TestADelCancelledWhileWaitingNamesItAndTheCancel(t *testing.T) {
	m := onTerminal(t, nil, t.TempDir(), 120, 40)
	closing := shutdown{step: shutConfirm, running: true, one: true, project: "demo", plan: []core.CloseStep{homeStep},
		walk: walk{cancelled: true}}
	*m.shut = closing
	next, _ := m.shutDown(shutdownMsg{closed: core.Closed{{CloseStep: homeStep, Open: true}}})
	if err := next.(Model).err; err == nil || err.Error() != "demo: close cancelled while waiting; the next survey shows what closed" {
		t.Errorf("err = %v, want the project and the cancel of the wait named", err)
	}

	closing.walk.cancelled = false
	*m.shut = closing
	next, _ = m.shutDown(shutdownMsg{closed: core.Closed{{CloseStep: homeStep, Open: true}}})
	if err := next.(Model).err; err == nil || err.Error() != "demo: 1 step still open: home" {
		t.Errorf("err = %v, want the project and the step left open named", err)
	}
}

// An application that asks about unsaved text keeps its window: once the wait
// for one lasts, the footer says what it can be waiting for, and a cancel then
// says the same as the end of the wait. A cancel before that says only that: the
// window may be about to close.
func TestTheWaitForAWindowSaysThatItMayAsk(t *testing.T) {
	at := time.Now()
	m := onTerminal(t, nil, t.TempDir(), 80, 24)
	m.now = func() time.Time { return at }
	editor := core.CloseStep{Project: "demo", Target: "editor", Ref: revier.TargetRef{Host: "wm", ID: "1"}}
	*m.shut = shutdown{one: true, project: "demo", pick: core.CloseRow{Target: "editor"}, label: "editor", plan: []core.CloseStep{editor}, window: true}
	_ = m.shut.run(m.surface(), false)
	w := &m.shut.walk
	w.take(core.Progress{Phase: core.PhaseClose, Done: true, Closed: core.CloseResult{CloseStep: editor}})
	w.take(core.Progress{Phase: core.PhaseWait})
	if foot := ansi.Strip(m.footer()); !strings.Contains(foot, "waiting for 1 to close… ctrl+c cancels") {
		t.Errorf("footer = %q as the wait starts", foot)
	}
	early := m
	early.shut = new(*m.shut)
	early.shut.walk.cancelled = true
	next, _ := early.shutDown(shutdownMsg{closed: core.Closed{{CloseStep: editor, Open: true}}})
	if err := next.(Model).err; err == nil || err.Error() != "editor of demo: close cancelled while waiting; the next survey shows what closed" {
		t.Errorf("err = %v after an early cancel, want the cancel alone", err)
	}
	at = at.Add(2 * time.Second)
	if foot := ansi.Strip(m.footer()); !strings.Contains(foot, "editor has not closed: it may ask to save… ctrl+c cancels") {
		t.Errorf("footer = %q after 2 s, want what the editor may wait for", foot)
	}
	w.cancelled = true
	next, _ = m.shutDown(shutdownMsg{closed: core.Closed{{CloseStep: editor, Open: true}}})
	if err := next.(Model).err; err == nil || err.Error() != "editor of demo is still open: it may ask to save; enter shows it" {
		t.Errorf("err = %v after the cancel, want the editor and the key that shows it", err)
	}
}

// A close of one agent's own panel names the agent once, with its state on
// the step's row.
func TestAClosePlanOfAnAgentNamesItOnce(t *testing.T) {
	agent := revier.AgentView{Panel: "2", State: revier.AgentState{Harness: "claude", Status: revier.StatusWorking, Activity: "editing"}}
	step := core.CloseStep{Project: "demo", Ref: homeStep.Ref, Panel: "2", Agents: []revier.AgentView{agent}}
	m := shutdownOver(t, shutdown{step: shutConfirm, planned: true, one: true, project: "demo",
		pick: core.CloseRow{Agent: homeStep.Ref, Panel: "2"}, label: "claude", plan: []core.CloseStep{step}}, 120, 40)
	p := ansi.Strip(m.shut.detail(m.surface()))
	if n := strings.Count(p, "claude"); n != 1 {
		t.Errorf("pane names claude %d times, want once:\n%s", n, p)
	}
	if !strings.Contains(p, "working") || !strings.Contains(p, "editing") {
		t.Errorf("pane = %q, want the agent's state and activity on its row", p)
	}
}

// The plan's note puts the sessions directory on lines of its own, broken
// after its slashes: in the sentence it broke at a hyphen in a name.
func TestAClosePlanPutsThePathOnItsOwnLine(t *testing.T) {
	m := shutdownOver(t, shutdown{step: shutConfirm, planned: true, project: "demo", plan: []core.CloseStep{homeStep}}, 120, 40)
	root := "/tmp/a/worktrees/tui-fixes-lookmax/hako-private/state"
	m.stateRoot = root
	p := strings.Split(ansi.Strip(m.shut.detail(m.surface())), "\n")
	for i, line := range p {
		if strings.Contains(line, "the session is saved first when it changed, in") {
			if i+1 >= len(p) || !strings.HasPrefix(p[i+1], "/tmp/a/") {
				t.Errorf("pane = %q, want the path on the line after the note", p)
			}
			for _, l := range p[i+1:] {
				if strings.HasSuffix(strings.TrimSpace(l), "-") {
					t.Errorf("pane line %q breaks at a hyphen", l)
				}
			}
			return
		}
	}
	t.Errorf("pane = %q, want the save note", p)
}

// The agents a shutdown would end are counted on a line of their own over
// the choices, whole at every width: in the choice's label the list's column
// cut the count before its last word.
func TestTheBusyAgentsAreCountedWholeOverTheChoices(t *testing.T) {
	step := homeStep
	step.Agents = []revier.AgentView{
		{State: revier.AgentState{Harness: "claude", Status: revier.StatusWorking}},
		{State: revier.AgentState{Harness: "claude", Status: revier.StatusBlocked}},
	}
	for _, width := range []int{40, 80, 120} {
		m := shutdownOver(t, shutdown{step: shutConfirm, whole: true, planned: true, plan: []core.CloseStep{step}, pauses: &core.PauseScope{}}, width, 40)
		rows := ansi.Strip(shutRowsText(m))
		if said := strings.Join(strings.Fields(rows), " "); !strings.Contains(said, "1 working · 1 needs you") || !strings.Contains(said, "Shut down every project anyway") {
			t.Errorf("at %d columns rows = %q, want the count whole and the choice", width, rows)
		}
		for _, line := range strings.Split(rows, "\n") {
			if strings.Contains(line, "…") || ansi.StringWidth(line) > m.listWidth() {
				t.Errorf("at %d columns line %q is cut, want it within the list's %d columns", width, line, m.listWidth())
			}
		}
	}
}

// A shutdown of more projects than the pane holds fits them as a restore
// does: the plan counts the projects past the cut and the agents that work in
// them and keeps its note, the walk keeps the step that runs and the steps to go, and the result
// names every project. On a 30-row terminal the pane cut the last projects
// with no mark, and the plan lost its note.
func TestAShutdownOfManyProjectsFitsThePane(t *testing.T) {
	var plan []core.CloseStep
	for i := range 10 {
		plan = append(plan, core.CloseStep{
			Project: revier.ProjectName(fmt.Sprintf("project-%02d", i)), Target: "home",
			Ref:    revier.TargetRef{Host: "rt", ID: fmt.Sprint(i)},
			Agents: []revier.AgentView{{State: revier.AgentState{Harness: "claude", Status: revier.StatusWorking}}},
		})
	}
	drawn := func(m Model) string {
		m.syncDetail()
		return ansi.Strip(m.View().Content)
	}
	m := shutdownOver(t, shutdown{step: shutConfirm, whole: true, planned: true, plan: plan}, 120, 30)
	got := drawn(m)
	if !regexp.MustCompile(`… \d+ more projects · \d+ working`).MatchString(got) || !strings.Contains(got, "the session is saved first") {
		t.Errorf("plan:\n%s\nwant the projects past the cut counted and the note kept", got)
	}

	var closed core.Closed
	for _, step := range plan {
		closed = append(closed, core.CloseResult{CloseStep: step})
	}
	m.shut.running = true
	m.shut.walk = walk{closed: closed[:8], last: core.Progress{Phase: core.PhaseClose, Closed: closed[8], Label: "home"}}
	got = drawn(m)
	if !strings.Contains(got, "closing") || !strings.Contains(got, "1 step to go") || !strings.Contains(got, "project-08") {
		t.Errorf("walk:\n%s\nwant the step that runs and the steps to go", got)
	}

	m.shut.running, m.shut.step, m.shut.closed = false, shutDone, closed
	got = drawn(m)
	for _, step := range plan {
		if !strings.Contains(got, string(step.Project)) {
			t.Errorf("result:\n%s\nwant %s named", got, step.Project)
		}
	}
}

// The line over the result says how the shutdown ended, and names the project of
// a project's shutdown, also of a part of it, within the list's column.
func TestTheResultSaysWhatWasShutDown(t *testing.T) {
	closed := core.Closed{{CloseStep: homeStep}}
	one := make([]revier.AgentView, 1)
	agents := core.Closed{{CloseStep: core.CloseStep{Project: "multi", Panel: "1", Agents: one}}, {CloseStep: core.CloseStep{Project: "multi", Panel: "2", Agents: one}}}
	failed := core.Closed{{CloseStep: homeStep, Err: errors.New("broke")}}
	long := revier.ProjectName("a-project-with-" + strings.Repeat("a-really-quite-long-", 8) + "name-of-its-own")
	for _, tc := range []struct {
		name string
		s    shutdown
		want []string
	}{
		{"every project", shutdown{whole: true, closed: closed}, []string{"Every project is shut down"}},
		{"a project", shutdown{project: "multi", closed: closed}, []string{"multi is shut down"}},
		{"its agents", shutdown{project: "multi", scope: core.ShutdownAgents, closed: agents}, []string{"multi: agents closed", "Closed 2 agents."}},
		{"its targets", shutdown{project: "multi", scope: core.ShutdownTargets, closed: closed}, []string{"multi: targets with no agent closed", "Closed 1 target."}},
		{"a long name", shutdown{project: long, scope: core.ShutdownTargets, closed: closed}, []string{"a-proj", "…", "name-of-its-own: targets with no agent closed"}},
		{"a failure", shutdown{whole: true, closed: failed}, []string{"Shutdown finished with problems", "0 targets closed · 1 failed"}},
		{"a cancel", shutdown{whole: true, plan: []core.CloseStep{homeStep}, walk: walk{cancelled: true}}, []string{"Shutdown cancelled", "nothing closed · 1 not reached"}},
	} {
		tc.s.step = shutDone
		for _, width := range []int{60, 80, 120, 140} {
			m := shutdownOver(t, tc.s, width, 40)
			m.syncDetail()
			m.syncBody()
			got := ansi.Strip(m.View().Content)
			for _, want := range tc.want {
				if !strings.Contains(got, want) {
					t.Errorf("%s at %d columns:\n%s\nwant %q", tc.name, width, got, want)
				}
			}
			if strings.Contains(got, "Closed ──") {
				t.Errorf("%s at %d columns has the heading Closed over its steps", tc.name, width)
			}
		}
	}
}

// With no pane, the result names each project that has something left, with the
// steps and why, a line a project, and the page keys reach the last one where
// they do not fit. An arrow, with no row to move to, leaves the text where it
// is.
func TestANarrowResultNamesWhatIsLeft(t *testing.T) {
	var plan []core.CloseStep
	for i := range 20 {
		for _, target := range []revier.TargetName{"home", "notes"} {
			plan = append(plan, core.CloseStep{Project: revier.ProjectName(fmt.Sprintf("project-%02d", i)), Target: target,
				Ref: revier.TargetRef{Host: "rt", ID: fmt.Sprint(i, target)}})
		}
	}
	m := shutdownOver(t, shutdown{step: shutDone, whole: true, plan: plan, walk: walk{cancelled: true}, closed: core.Closed{
		{CloseStep: plan[0]}, {CloseStep: plan[1], Err: errors.New("hc: timeout")}, {CloseStep: plan[2]},
	}}, 80, 24)
	m.syncBody()
	shown := func() string {
		return ansi.Strip(m.View().Content)
	}
	got := shown()
	for _, want := range []string{"2 targets closed · 1 failed · 37 not reached", "project-00: notes (hc: timeout)", "project-01: notes (not reached)", "project-02: home, notes (not reached)", "pgup/pgdown scroll"} {
		if !strings.Contains(got, want) {
			t.Errorf("result lacks %q:\n%s", want, got)
		}
	}
	press := func(code rune) {
		next, _ := m.Update(tea.KeyPressMsg{Code: code})
		m = next.(Model)
	}
	for range 3 {
		press(tea.KeyPgDown)
	}
	if got = shown(); !strings.Contains(got, "project-19: home, notes (not reached)") {
		t.Errorf("scrolled result:\n%s\nwant the last project", got)
	}
	press(tea.KeyDown)
	if after := shown(); after != got {
		t.Errorf("result after an arrow:\n%s\nwant it unmoved from\n%s", after, got)
	}
}

// A project whose name takes most of a narrow line has its steps on lines of
// their own, with no word broken, and no line leaves the screen.
func TestANarrowResultBreaksNoWordBesideALongName(t *testing.T) {
	step := core.CloseStep{Project: "observability-platform-metrics-and-tracing-collector", Target: "home", Ref: homeStep.Ref}
	for _, width := range []int{40, 60, 80} {
		m := shutdownOver(t, shutdown{step: shutDone, whole: true, plan: []core.CloseStep{step}, walk: walk{cancelled: true}}, width, 20)
		rows := ansi.Strip(shutRowsText(m))
		if !strings.Contains(rows, "home (not reached)") {
			t.Errorf("at %d columns:\n%s\nwant the step and why whole", width, rows)
		}
		for line := range strings.Lines(rows) {
			if lipgloss.Width(strings.TrimRight(line, "\n")) > width {
				t.Errorf("at %d columns the line %q is wider", width, line)
			}
		}
	}
}

// A close that failed for each panel of a workspace with the same words says them
// once, on the row of the step, and different words in one line.
func TestAFailedCloseSaysItsReasonOnce(t *testing.T) {
	gone := errors.New("hc terminal.kill: refused")
	for _, tc := range []struct {
		err  error
		want string
	}{
		{errors.Join(gone, gone), "hc terminal.kill: refused"},
		{errors.Join(gone, errors.New("other"), gone), "hc terminal.kill: refused; other"},
		{errors.New("hc terminal.kill: refused\n\nsee the log"), "hc terminal.kill: refused; see the log"},
	} {
		res := core.CloseResult{CloseStep: homeStep, Err: tc.err}
		m := shutdownOver(t, shutdown{step: shutDone, project: "demo", plan: []core.CloseStep{homeStep}, closed: core.Closed{res}}, 160, 40)
		p := ansi.Strip(m.shut.detail(m.surface()))
		if !strings.Contains(p, "open      home      "+tc.want+"\n") || strings.Count(p, "terminal.kill") != 1 {
			t.Errorf("pane = %q, want %q once, on the step's row", p, tc.want)
		}
		if row := closeRow(res); row.Note != tc.want {
			t.Errorf("curtain's note = %q, want %q", row.Note, tc.want)
		}
	}
}

// Two projects that share the start of a long name stay two on a narrow result.
func TestANarrowResultKeepsTheEndOfALongName(t *testing.T) {
	var plan []core.CloseStep
	for _, end := range []string{"collector", "dashboard"} {
		plan = append(plan, core.CloseStep{Project: revier.ProjectName("observability-platform-metrics-and-tracing-" + end), Target: "home", Ref: revier.TargetRef{Host: "rt", ID: end}})
	}
	m := shutdownOver(t, shutdown{step: shutDone, whole: true, plan: plan, walk: walk{cancelled: true}}, 40, 20)
	if rows := ansi.Strip(shutRowsText(m)); !strings.Contains(rows, "collector:") || !strings.Contains(rows, "dashboard:") {
		t.Errorf("rows:\n%s\nwant the end of both names", rows)
	}
}

// The result of a full shutdown on another machine says that its end goes back, as
// its footer does.
func TestAFullShutdownOnAVisitGoesBack(t *testing.T) {
	for waits, want := range map[bool]string{false: "revier goes back; the next start", true: "press any key to go back; the next start"} {
		m := shutdownOver(t, shutdown{step: shutDone, whole: true, quitting: true, waitsKey: waits}, 120, 40).WithReturn("laptop")
		if rows := ansi.Strip(shutRowsText(m)); !strings.Contains(rows, want) {
			t.Errorf("rows = %q, want %q", rows, want)
		}
		if f := ansi.Strip(m.footer()); !strings.Contains(f, "any key back to laptop") {
			t.Errorf("footer = %q, want the machine named", f)
		}
		m = m.WithReturn("laptop-of-the-platform-team-001")
		for w := 24; w < 40; w++ {
			m.help.SetWidth(w)
			if f := ansi.Strip(m.footer()); lipgloss.Width(f) > w+1 || !strings.Contains(f, "any key back") {
				t.Errorf("in %d columns the footer = %q, want the name cut to fit", w, f)
			}
		}
	}
}

// A full shutdown on record that left a workspace of an agent open keeps its
// result up until a key, and that key quits.
func TestAFullShutdownWithAStepLeftWaitsForAKey(t *testing.T) {
	m := shutdownOver(t, shutdown{step: shutConfirm, running: true, whole: true, plan: []core.CloseStep{homeStep}}, 120, 40)
	next, cmd := m.shutDown(shutdownMsg{closed: core.Closed{{CloseStep: homeStep, Open: true}}, recorded: true})
	m = next.(Model)
	if rows := ansi.Strip(shutRowsText(m)); !strings.Contains(rows, "press any key to quit") {
		t.Errorf("rows = %q, want the key that quits", rows)
	}
	if cmd != nil || !m.shut.quitting {
		t.Errorf("command %v, quitting %v; want no timed quit, and a quit on the next key", cmd != nil, m.shut.quitting)
	}
}

// A project folded to one row keeps the end of its name, which tells it from
// the projects that share its start: cut to the line from its end, four
// projects with a 43-letter prefix folded to four identical rows. What it
// holds gives way first, and the row stays in the pane at every width.
func TestAFoldedRowKeepsTheEndThatTellsTheProjectApart(t *testing.T) {
	th := theme.Default()
	var names []string
	for i := range 4 {
		names = append(names, fmt.Sprintf("shell-only-project-with-a-rather-long-name-%d", i))
	}
	for _, w := range []int{36, 56, 76, 116} {
		for i, name := range names {
			row := strings.TrimSuffix(foldedRow(th, runOp(th, "close"), revier.ProjectName(name), "editor, tests", foldedColumn(names, []string{"editor, tests"}, w), w), "\n")
			if got := lipgloss.Width(row); got > w {
				t.Errorf("row at %d = %q is %d wide", w, ansi.Strip(row), got)
			}
			if plain := ansi.Strip(row); !strings.Contains(plain, fmt.Sprintf("name-%d", i)) {
				t.Errorf("row at %d = %q, want the end of the name kept", w, plain)
			}
		}
	}
	short := ansi.Strip(foldedRow(th, runOp(th, "close"), "demo", "editor, tests", foldedColumn([]string{"demo"}, []string{"editor, tests"}, 56), 56))
	if !strings.Contains(short, "demo") || !strings.Contains(short, "editor, tests") {
		t.Errorf("row = %q, want a short name and what it holds whole", short)
	}
}

// A choice row cut to the list's column ends a cell short of the pane's
// border, as the rule over it does, and its band still runs to the border, as
// the list's does: the cut name of the project to shut down ran into the
// border.
func TestAChosenLongProjectEndsACellShortOfTheBorder(t *testing.T) {
	long := revier.ProjectName("a-project-with-a-really-quite-long-name-for-the-close-dialog")
	for _, cols := range []int{40, 60, 80, 120} {
		plan := []core.CloseStep{homeStep}
		m := shutdownOver(t, shutdown{project: long, planned: true, plan: plan, plans: [][]core.CloseStep{plan, nil, nil}}, cols, 30)
		row, _, _ := strings.Cut(shutRowsText(m), "\n")
		w := m.listWidth()
		buf := uv.NewScreenBuffer(w, 1)
		uv.NewStyledString(row).Draw(buf, buf.Bounds())
		last := buf.CellAt(w-1, 0)
		if last == nil || last.Content != " " || !sameColor(last.Style.Bg, m.theme.Cursor.GetBackground()) {
			t.Errorf("at %d columns the row %q ends in %v, want a blank on the band", cols, ansi.Strip(row), last)
		}
		if strings.Contains(ansi.Strip(row), string(long)) {
			continue // the list holds the name whole
		}
		if before := buf.CellAt(w-2, 0); before == nil || before.Content != "…" {
			t.Errorf("at %d columns the row %q, want the cut marked a cell short of the border", cols, ansi.Strip(row))
		}
	}
}

// A close cancelled while it waited says so in the footer whole, after the
// target and its project's name cut in the middle: cut from its end, the
// line lost what the close came to.
func TestACancelledCloseOfALongProjectSaysItsResultWhole(t *testing.T) {
	long := revier.ProjectName("a-project-with-a-really-quite-long-name-for-the-close-dialog")
	step := core.CloseStep{Project: long, Target: "viewer", Ref: revier.TargetRef{Host: "rt", ID: "1"}}
	m := shutdownOver(t, shutdown{step: shutConfirm, one: true, running: true, project: long,
		pick: core.CloseRow{Target: "viewer"}, label: "viewer", plan: []core.CloseStep{step},
		walk: walk{cancelled: true}}, 120, 30)
	next, _ := m.closed(shutdownMsg{closed: core.Closed{{CloseStep: step, Open: true}}}, false)
	foot := ansi.Strip(next.(Model).footer())
	for _, want := range []string{"viewer of a-project", "close-dialog: close cancelled while waiting; the next survey shows what closed"} {
		if !strings.Contains(foot, want) {
			t.Errorf("footer = %q, want %q", foot, want)
		}
	}
	if w := lipgloss.Width(foot); w > 120 {
		t.Errorf("footer = %q is %d wide", foot, w)
	}
}

// A close whose name at its floor still leaves the sentence wider than the
// line ends the line with a mark, not at the terminal's edge. The sentence
// waits for a survey that started after the close.
func TestACompleteCloseTooWideForTheLineEndsInAMark(t *testing.T) {
	long := revier.ProjectName("stub-project-with-a-default-zzz")
	step := core.CloseStep{Project: long, Target: "sh", Ref: revier.TargetRef{Host: "rt", ID: "1"}}
	for _, width := range []int{40, 60, 80, 120} {
		m := shutdownOver(t, shutdown{step: shutConfirm, one: true, running: true, project: long,
			pick: core.CloseRow{Target: "sh"}, label: "sh", plan: []core.CloseStep{step}}, width, 30)
		next, _ := m.closed(shutdownMsg{closed: core.Closed{{CloseStep: step}}}, false)
		next, _ = next.(Model).update(surveyMsg{asked: time.Now()})
		foot := ansi.Strip(next.(Model).footer())
		if lipgloss.Width(foot) > width {
			t.Errorf("at %d, footer = %q is %d wide", width, foot, lipgloss.Width(foot))
		}
		if !strings.HasPrefix(foot, " sh of stub") || !strings.HasSuffix(foot, "complete") && !strings.HasSuffix(foot, "…") {
			t.Errorf("at %d, footer = %q, want the close's sentence whole or ending in a mark", width, foot)
		}
	}
}

// The step a close walks turns with the spinner while no agent works: the
// spinner stopped with no agent in a turn, and the walk stood on one frame
// from its first step to its last. Once the walk ends, the spinner stops.
func TestACloseWalkSpinsWithNoAgentWorking(t *testing.T) {
	m := shutdownOver(t, shutdown{step: shutConfirm, running: true, plan: []core.CloseStep{homeStep},
		walk: walk{last: core.Progress{Phase: core.PhaseClose, N: 1, Of: 1, Label: "home"}}}, 120, 30)
	if m.startSpin() == nil {
		t.Fatal("a close walk started no spinner")
	}
	m.syncDetail()
	before := m.detail.View()
	next, cmd := m.Update(spinMsg{})
	if cmd == nil {
		t.Error("a spin while the walk runs scheduled no next frame")
	}
	if after := next.(Model).detail.View(); after == before {
		t.Errorf("pane %q stood still at a spin", ansi.Strip(after))
	}
	m = next.(Model)
	m.shut.running = false
	if _, cmd := m.Update(spinMsg{}); cmd != nil {
		t.Error("a spin after the walk ended scheduled another frame")
	}
}

// The save before a close names the session by its name where it has one,
// as the sessions screen does.
func TestTheSaveBeforeACloseNamesTheSessionByItsName(t *testing.T) {
	named := session.Session{ID: "2026-12-17T01-33-11", Name: "first-save"}
	if got, want := savedNote(&app.Saved{Session: named}), "session first-save already holds what was open"; got != want {
		t.Errorf("note = %q, want %q", got, want)
	}
}

// A close asked for over a list scrolled down, by its plan or by the refusal
// of one that ran with no confirm, asks from the top: its choices are in view.
func TestACloseOverAScrolledListAsksFromTheTop(t *testing.T) {
	step := homeStep
	for range 40 {
		step.Agents = append(step.Agents, revier.AgentView{State: revier.AgentState{Harness: "claude", Status: revier.StatusWorking}})
	}
	plan := []core.CloseStep{step}
	for name, ask := range map[string]func(Model) (tea.Model, tea.Cmd){
		"planned": func(m Model) (tea.Model, tea.Cmd) {
			return m.closePlanned(closePlannedMsg{project: "demo", label: "demo", plan: plan})
		},
		"refused": func(m Model) (tea.Model, tea.Cmd) {
			*m.shut = shutdown{step: shutConfirm, planned: true, running: true, one: true, project: "demo", plan: plan}
			return m.shutDown(shutdownMsg{recheck: plan})
		},
	} {
		m := onTerminal(t, nil, t.TempDir(), 80, 24)
		m.body.SetContent(strings.Repeat("a row\n", 100))
		m.body.SetYOffset(50)
		next, _ := ask(m)
		m = next.(Model)
		m.syncBody()
		if got := ansi.Strip(m.body.View()); !strings.Contains(got, "Cancel") {
			t.Errorf("%s: body = %q, want the choices", name, got)
		}
	}
}

// With no pane, the steps of a project that wrap start under the first one, a
// project whose name leaves them no column beside it included.
func TestAWrappedShortPlanStartsUnderItsFirstStep(t *testing.T) {
	var plan []core.CloseStep
	for _, name := range []revier.TargetName{"a-target-with-a-long-name-one", "a-target-with-a-long-name-two"} {
		plan = append(plan, core.CloseStep{Project: "longtargets", Target: name})
	}
	for _, project := range []revier.ProjectName{"longtargets", "observability-platform-metrics-and-tracing"} {
		plan[0].Project, plan[1].Project = project, project
		text := ansi.Strip(shortPlan(theme.Default(), plan, 38))
		starts := map[int]bool{}
		for line := range strings.Lines(text) {
			line = strings.TrimSuffix(line, "\n")
			if _, steps, named := strings.Cut(line, ": "); named {
				starts[len(line)-len(steps)] = true
			} else if !strings.HasSuffix(line, ":") {
				starts[len(line)-len(strings.TrimLeft(line, " "))] = true
			}
			if lipgloss.Width(line) > 38 {
				t.Errorf("line %q is wider than the list", line)
			}
		}
		if lines := strings.Count(text, "\n"); len(starts) != 1 || lines < 2 {
			t.Errorf("plan:\n%s\nwant its steps wrapped and in one column, they start in %v", text, starts)
		}
	}
}
