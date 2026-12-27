package tui

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"charm.land/bubbles/v2/list"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/logging"
	"github.com/hk9890/revier/internal/theme"
	"github.com/hk9890/revier/pkg/revier"
)

// wrap breaks at spaces, and a path in the text only after a slash: a break
// at a hyphen inside a directory's name read as two names.
func TestWrapBreaksAPathOnlyAfterASlash(t *testing.T) {
	text := "Clone failed: fatal: '/home/u/dev/tui-fixes-lookmax/hako-private/lookmax-surface/origin.git' does not exist"
	got := wrap(text, 40)
	want := []string{
		"Clone failed: fatal: '/home/u/dev/",
		"tui-fixes-lookmax/hako-private/",
		"lookmax-surface/origin.git' does not",
		"exist",
	}
	if !slices.Equal(got, want) {
		t.Errorf("wrap = %q, want %q", got, want)
	}
}

// A word with no space and no slash wider than the line is cut where the
// line ends, in pieces the width of the line: a time cut at its hyphen left
// most of the line empty and took three lines for one value.
func TestWrapCutsAWordWiderThanTheLineAtItsEnd(t *testing.T) {
	got := wrap("2026-12-05T15:59:30.161075547+01:00", 20)
	want := []string{"2026-12-05T15:59:30.", "161075547+01:00"}
	if !slices.Equal(got, want) {
		t.Errorf("wrap = %q, want %q", got, want)
	}
}

// Each line wrap gives is a run of the text, so a filter match found in the
// text is found in the line; a break keeps the spaces of the text inside a
// line, and the text's own line breaks.
func TestWrapKeepsEachLineARunOfTheText(t *testing.T) {
	got := wrap("one  two three\nfour", 9)
	want := []string{"one  two", "three", "four"}
	if !slices.Equal(got, want) {
		t.Errorf("wrap = %q, want %q", got, want)
	}
}

// keycaps is text with two keycap emojis, each a digit, U+FE0F and U+20E3 and
// two cells wide.
const keycaps = "1️⃣2️⃣ keycaps and then some more text"

// Every cut keeps to its width: a keycap emoji is two cells of the terminal.
func TestACutIsNeverWiderThanItsWidth(t *testing.T) {
	red := lipgloss.NewStyle().Foreground(lipgloss.Color("#ff0000"))
	for width := 1; width <= 30; width++ {
		cuts := map[string]string{
			"ellipsis":           ellipsis(keycaps, width),
			"ellipsis of styled": ellipsis(red.Render(keycaps), width),
			"clipTo":             clipTo(keycaps, width),
			"tailAtWidth":        tailAtWidth("then 1️⃣2️⃣3️⃣", width),
		}
		if width > 1 { // a character wider than the line has a line of its own
			cuts["wrap"] = strings.Join(wrap(strings.Repeat("1️⃣", 20)+" "+keycaps, width), "\n")
		}
		for name, cut := range cuts {
			if got := lipgloss.Width(cut); got > width {
				t.Errorf("%s to %d is %d wide: %q", name, width, got, cut)
			}
		}
	}
	if got, want := ellipsis(keycaps, 7), "1️⃣2️⃣ k…"; got != want {
		t.Errorf("ellipsis to 7 = %q, want %q", got, want)
	}
}

// A match lit in a name leaves an emoji of several code points whole: cut
// apart by the styles, a keycap measures one cell where the terminal draws two.
func TestALitMatchLeavesAKeycapWhole(t *testing.T) {
	red := lipgloss.NewStyle().Foreground(lipgloss.Color("#ff0000"))
	at := strings.Index(keycaps, "keycaps")
	if got := lipgloss.Width(highlight(keycaps, []int{at}, lipgloss.NewStyle().Bold(true), red)); got != lipgloss.Width(keycaps) {
		t.Errorf("the lit text is %d wide, want %d", got, lipgloss.Width(keycaps))
	}
}

// A terminal can report the pointer left of the screen or above it: the box
// ends at the screen's edge, and moves nothing beside it.
func TestABoxEndsAtTheEdgeOfTheScreen(t *testing.T) {
	const screen = "one two\nsix ten"
	for _, to := range []pointerCell{{x: -33, y: 1}, {x: 0, y: -33}, {x: -1, y: -1}} {
		s := selection{screen: screen, from: pointerCell{x: 2, y: 1}, to: to}
		want := "one\nsix"
		if to.y == 1 {
			want = "six"
		}
		if got := s.text(); got != want {
			t.Errorf("to %+v: copied %q, want %q", to, got, want)
		}
		if got := ansi.Strip(s.view()); got != screen {
			t.Errorf("to %+v: the screen reads %q with the box, want %q", to, got, screen)
		}
	}
}

// A box right of a keycap emoji holds the cells the pointer dragged over, and
// moves nothing beside it.
func TestABoxAfterAKeycapHoldsTheCellsUnderThePointer(t *testing.T) {
	screen := lipgloss.NewStyle().Bold(true).Render("Step 1️⃣ of two") + " │ pane"
	s := selection{screen: screen, from: pointerCell{x: 8}, to: pointerCell{x: 9}}
	if got := s.text(); got != "of" {
		t.Errorf("copied %q, want %q", got, "of")
	}
	if got, want := ansi.Strip(s.view()), ansi.Strip(screen); got != want {
		t.Errorf("the line reads %q with the box, want %q", got, want)
	}
}

// A drag copies text, not frame: the rule a heading runs to the edge with
// and the empty lines at the box's top and bottom stay behind.
func TestACopyLeavesTheRulesAndTheEmptyEdgeLines(t *testing.T) {
	s := selection{
		screen: "\n CI ────────────\n build passing on main\n\n",
		from:   pointerCell{x: 0, y: 0},
		to:     pointerCell{x: 30, y: 3},
	}
	if got, want := s.text(), " CI\n build passing on main"; got != want {
		t.Errorf("copied %q, want %q", got, want)
	}
}

// An open tags row under the pointer is one band: every line as wide as the
// pane, the indent under the label included, as a hovered row of the list is.
func TestAHoveredOpenTagsRowIsOneBand(t *testing.T) {
	th := theme.Default()
	tags := tagList("repo", "https://github.com/org/a-long-name-that-wraps-the-line", "type", "home")
	row, _ := tagsRow(th, tags, core.TagDoc{}, 40, true, true)
	lines := strings.Split(strings.TrimSuffix(row, "\n"), "\n")
	if len(lines) < 3 {
		t.Fatalf("open row = %q, want a tag wrapped and a second tag", lines)
	}
	band := th.OnHover(lipgloss.NewStyle()).Render(strings.Repeat(" ", detailLabelWidth))
	for i, line := range lines {
		if w := lipgloss.Width(line); w != 40 {
			t.Errorf("line %d = %q is %d wide, want 40", i, ansi.Strip(line), w)
		}
		if i > 0 && !strings.HasPrefix(line, band) {
			t.Errorf("line %d = %q, want its indent in the band", i, line)
		}
	}
}

// The project column is the same whatever state the agents are in: a column
// sized to the states of the moment moved the counts and cut the paths anew
// each time one agent changed state.
func TestTheProjectColumnDoesNotChangeWithAnAgentsState(t *testing.T) {
	th := theme.Default()
	path := "/home/u/dev/github/revier/.claude/worktrees/tui-fixes-lookmax/hako-private/lookmax-surface/s"
	widths := map[revier.Status]int{}
	for _, status := range statusOrder {
		l := newProjectList(th)
		l.SetSize(100, 10)
		view := revier.ProjectView{
			Project: revier.Project{Name: "a-long-project-name-for-the-list", Path: path},
			Agents:  []revier.AgentView{{State: revier.AgentState{Status: status}}},
		}
		_ = l.SetItems([]list.Item{projectItem{view: view}})
		widths[status] = projectDelegate{theme: th}.projectColumn(l)
	}
	for _, status := range statusOrder {
		if widths[status] != widths[revier.StatusBlocked] {
			t.Errorf("project column = %v by state, want one width", widths)
			break
		}
	}
}

// The footer's error has a space of its own style after it, as before it, so
// the band under the pointer has the air a button has; it is there unhovered
// too, so the line keeps its width.
func TestTheFootersErrorEndsInASpaceOfItsStyle(t *testing.T) {
	m := spinModel(t, revier.StatusIdle)
	m.width, m.height = 120, 40
	m.layout()
	m.err = errors.New("boom")
	plain := m.footer()
	if !strings.HasSuffix(plain, m.theme.Attention.Render(" ")) {
		t.Errorf("footer = %q, want it to end in a space of the error's style", plain)
	}
	m.over = hovered{kind: hoverFooter}
	if got := m.footer(); lipgloss.Width(got) != lipgloss.Width(plain) || !strings.HasSuffix(got, m.theme.OnHover(m.theme.Attention).Render(" ")) {
		t.Errorf("hovered footer = %q, want the same width and the band to its last space", got)
	}
}

// The rule's working total turns with the spinner, as the rows' counts do.
func TestTheRulesWorkingTotalSpins(t *testing.T) {
	m := spinModel(t, revier.StatusWorking)
	m.width, m.height, m.surveyed = 120, 40, true
	m.views[0].Project.Name = "alpha"
	m.reload()
	m.layout()
	m.syncBody()
	before := m.rule(m.headWidth())
	if !strings.Contains(before, m.spun().Glyphs.Working) {
		t.Fatalf("rule = %q, want the spinner's frame %q in it", before, m.spun().Glyphs.Working)
	}
	m.frame++
	if after := m.rule(m.headWidth()); after == before || !strings.Contains(after, m.spun().Glyphs.Working) {
		t.Errorf("rule = %q after a frame, want the next frame %q", after, m.spun().Glyphs.Working)
	}
}

// The log's error column is left out where it has no room for a word: a
// column of marks alone says nothing.
func TestTheLogsErrorColumnGoesWhereItHasNoRoom(t *testing.T) {
	th := theme.Default()
	d := logDelegate{theme: th, timeWidth: 8, msgWidth: 12, hasErr: true}
	l := plainList(d)
	l.SetSize(30, 5)
	var b strings.Builder
	d.Render(&b, l, 0, newLogItem(logging.Line{Level: "ERROR", Msg: "clone", Err: "fatal: repository not found"}))
	if got := ansi.Strip(b.String()); strings.Contains(got, "…") {
		t.Errorf("row = %q, want no error column", got)
	}
}

// A narrow log row cuts its message and its project to share the room, in
// columns, and ends in no mark where it cut only blanks: a lone mark at the
// edge read as text cut away.
func TestANarrowLogRowKeepsItsMessageAndProject(t *testing.T) {
	d := logDelegate{theme: theme.Default(), timeWidth: 8, msgWidth: 28, projWidth: 20, hasErr: true}
	l := plainList(d)
	l.SetSize(38, 5)
	render := func(line logging.Line) string {
		var b strings.Builder
		d.Render(&b, l, 1, newLogItem(line))
		return ansi.Strip(b.String())
	}
	long := render(logging.Line{Level: "WARN", Msg: "config problem in a long sentence", Project: "filler-30-and-more", Err: "bad"})
	short := render(logging.Line{Level: "WARN", Msg: "clone", Project: "twins", Err: "bad"})
	if !strings.Contains(long, "config prob…") || !strings.Contains(long, "filler-…") {
		t.Errorf("row = %q, want the message and the project both cut to their columns", long)
	}
	if lipgloss.Width(long[:strings.Index(long, "filler")]) != lipgloss.Width(short[:strings.Index(short, "twins")]) {
		t.Errorf("rows %q and %q, want the project in one column", long, short)
	}
	if strings.Contains(short, "…") || lipgloss.Width(short) != 38 {
		t.Errorf("row = %q, want it whole, 38 wide and with no mark", short)
	}
}

// An agent that says nothing it is on is named by its harness, as dim in the
// pane's heading as on its row.
func TestTheAgentPaneDimsAHarnessName(t *testing.T) {
	th := theme.Default()
	it := agentItem{text: "claude", says: false, agent: revier.AgentView{State: revier.AgentState{Status: revier.StatusUnknown}}}
	facts, _ := agentFacts(th, it, time.Now(), 60, -1)
	head, _, _ := strings.Cut(facts, "\n")
	if !strings.Contains(head, th.NameDim.Render("claude")) {
		t.Errorf("heading = %q, want the harness in the dim of its row", head)
	}
}

// A subtitle too long for its line ends in a mark: one cut with none reads as
// the whole sentence. A line wider by its trailing blanks alone loses them
// with no mark.
func TestALongSubtitleEndsInAMark(t *testing.T) {
	if got := cutLine(" Shut down All: its targets and agents on this machine", 40); got != " Shut down All: its targets and agents …" {
		t.Errorf("cut = %q, want it marked", got)
	}
	if got := cutLine(" query    ", 8); got != " query  " {
		t.Errorf("cut = %q, want the blanks dropped unmarked", got)
	}
}

// A sentence in the list's place leaves the column before the pane's divider
// blank, as the rule over it does, also where a line fills its width.
func TestASentenceStopsShortOfTheDivider(t *testing.T) {
	for _, line := range strings.Split(sayIn(lipgloss.NewStyle(), "twelve cells and more words after", 14), "\n") {
		if got := ansi.Strip(line); lipgloss.Width(got) != 14 || !strings.HasPrefix(got, " ") || !strings.HasSuffix(got, " ") {
			t.Errorf("line = %q, want 14 cells with the first and the last blank", got)
		}
	}
}
