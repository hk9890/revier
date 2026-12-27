package tui

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/logging"
	"github.com/hk9890/revier/internal/theme"
	"github.com/hk9890/revier/pkg/revier"
)

// The mirror is the part of a pane that shows an agent: what the panel of the
// agent under the cursor shows, read from its terminal once a second, so the
// user watches the agent work without going to it. The
// agent list's pane and the project list's pane draw it alike, each for the
// agent under its own cursor. No line above it names the turn the
// agent is in: the screen shows that already.
//
// It is the terminal's own drawing, laid out for the agent's window, and that
// window is wider than the pane: a line that does not fit continues on the
// next at a word, under its own first word, and a rule and the empty end of a
// row in a box are shortened to fit instead. A cut line would lose the end of every sentence. The screen is
// shown whole, as text alone: what an agent's screen holds cannot repaint the
// surface that shows it.

// mirrorInterval is how often the mirror reads the panel. It has its own
// timer: a survey lists every host here, and the mirror must not wait for
// one.
const mirrorInterval = time.Second

// mirrorNotch is the lines one notch of the wheel scrolls the mirror by.
const mirrorNotch = 3

// mirror is the screen of one agent as last read.
type mirror struct {
	key     listedKey       // the agent it shows
	text    string          // the screen as read
	err     error           // why the last read gave none
	read    bool            // a read for key has answered
	off     int             // the lines the view is scrolled up from the end
	room    int             // the lines the pane last had for it
	width   int             // the columns the pane last set its lines at
	seq     int             // the number of the last read asked for
	took    int             // the number of the last read taken
	ticking bool            // whether a tick is out, so a switch starts no second one
	gen     int             // the number of the tick that is out; an older one is dropped
	held    bool            // reads wait for the survey a raise asked for: the last one is from before the hide
	masked  bool            // the screen is drawn as mirrorCell, for the mask a drag tells the agent's text by (selection.go)
	gone    map[string]bool // the panels a read found closed, each logged once

	// The lines text was last set as, and the width they were set at: the
	// pane is drawn again on every message. A read that brings another text drops them; one that brings the same text, as
	// every read of an agent at rest does, keeps them.
	lines  []string
	linesW int
}

// mirroredMsg is one read of an agent's screen.
type mirroredMsg struct {
	key  listedKey
	seq  int
	text string
	err  error
}

// mirrorTickMsg starts the next read. gen is the number of the tick.
type mirrorTickMsg struct{ gen int }

func mirrorTick(d time.Duration, gen int) tea.Cmd {
	return tea.Tick(d, func(time.Time) tea.Msg { return mirrorTickMsg{gen: gen} })
}

// mirrorEvery is how often the mirror reads the panel: once a second with
// the focus, as often as the surface refreshes without it.
func (m Model) mirrorEvery() time.Duration {
	if m.sched.blurred {
		return blurredRefresh
	}
	return m.mirrorGap
}

// restart drops the tick that is out, so the next ask reads at once and
// starts a tick at the interval of now: the focus is back on a mirror that
// read slowly.
func (mi *mirror) restart() {
	mi.gen++
	mi.ticking = false
}

// mirrored is the agent the pane mirrors, and the row that names it: the one
// under the agent list's cursor, or beside the project list the one under the
// pane's cursor. None is a pane off the screen, a screen standing over it, or
// a project with no agent.
func (m Model) mirrored() (listedKey, revier.AgentView, bool) {
	if m.sched.hidden || m.screen != nil || m.paneCols() == 0 {
		return listedKey{}, revier.AgentView{}, false
	}
	if m.agents.shown {
		it, ok := m.agents.selected()
		return it.key(), it.agent, ok
	}
	v, ok := m.selected()
	rows := m.agentRows()
	if !ok || m.acursor >= len(rows) {
		return listedKey{}, revier.AgentView{}, false
	}
	a := rows[m.acursor].agent
	return listedKey{project: v.Project.Name, agent: keyOf(a)}, a, true
}

// mirroring is mirrored for a pane that had room for the mirror when it was
// last drawn. A pane with none shows no mirror: nothing is read for it, and
// the wheel over it scrolls the pane. Nothing is read either for an agent the
// project pane has not settled on (chooseAgent).
func (m Model) mirroring() (listedKey, revier.AgentView, bool) {
	key, a, ok := m.mirrored()
	return key, a, ok && m.mirror.room > 0 && (m.agents.shown || m.pane.settled())
}

// ask sends for the screen of the agent the pane mirrors: at once when
// another agent comes under the cursor, and when the mirror comes back into
// view with a screen read before it left, and on every tick after. It starts
// the tick when the mirror comes into view, and the tick ends itself when it
// leaves. After a raise it asks nothing until the raise's survey answers: a
// panel that closed while the popup was hidden is still in the survey from
// before the hide, and a read of it fails.
func (mi *mirror) ask(c *core.Core, key listedKey, a revier.AgentView, msg tea.Msg, every time.Duration) tea.Cmd {
	if mi.held {
		return nil
	}
	var cmds []tea.Cmd
	back := !mi.ticking
	if back {
		mi.ticking = true
		cmds = append(cmds, mirrorTick(every, mi.gen))
	}
	t, tick := msg.(mirrorTickMsg)
	tick = tick && t.gen == mi.gen
	if key != mi.key {
		*mi = mirror{key: key, ticking: true, gen: mi.gen, seq: mi.seq, room: mi.room, width: mi.width}
	} else if !tick && !back {
		return tea.Batch(cmds...)
	}
	return tea.Batch(append(cmds, mi.readScreen(c, a))...)
}

// readScreen is one read of the agent's panel, off the update loop.
func (mi *mirror) readScreen(c *core.Core, a revier.AgentView) tea.Cmd {
	mi.seq++
	key, seq := mi.key, mi.seq
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), detailWait)
		defer cancel()
		text, err := c.Runtime.ReadPanel(ctx, a.Ref, a.Panel)
		return mirroredMsg{key: key, seq: seq, text: text, err: err}
	}
}

// take takes in a read. One for an agent the cursor has since left is
// dropped, and so is one older than the read already taken. A read that
// failed keeps the screen the mirror was showing: one hc call that timed
// out must not blank it. While the user is scrolled up, the view stays on the
// lines it shows as more are written under them.
func (mi *mirror) take(msg mirroredMsg) {
	if msg.key != mi.key || msg.seq <= mi.took {
		return
	}
	at := msg.key.agent
	panel := "mirror\x00" + at.host + "\x00" + at.id + "\x00" + string(at.panel)
	switch {
	case errors.Is(msg.err, revier.ErrPanelGone):
		// A panel that closed while it was read is no failure, as a close of
		// its project reads it last as it ends. take logs "mirror: panel gone"
		// at INFO in its place, with panel and err, once while the cursor stays
		// on that panel: that line still shows a panel that stays unmatched. A
		// TUI that dropped only the reads its own close ended would miss a
		// panel closed by hand.
		if !mi.gone[panel] {
			if mi.gone == nil {
				mi.gone = map[string]bool{}
			}
			mi.gone[panel] = true
			slog.Info("mirror: panel gone", "panel", at.panel, "err", msg.err)
		}
	default:
		// Logs "mirror" at WARN with panel and err, once per panel and
		// distinct err until a read of that panel succeeds: a key for them
		// all would log again each time the cursor went from a panel that
		// reads to one that does not. The first read of that panel that
		// succeeds writes "mirror: recovered"; a panel that closes before
		// it reads again, or that the cursor does not come back to, writes
		// none.
		logging.Repeat(panel, "mirror", msg.err, "panel", at.panel)
	}
	before := len(mi.screenLines())
	mi.took, mi.read, mi.err = msg.seq, true, msg.err
	if msg.err != nil {
		return
	}
	if msg.text != mi.text {
		mi.text, mi.lines = msg.text, nil
	}
	if mi.off > 0 {
		mi.off += max(len(mi.screenLines())-before, 0)
	}
	mi.boundScroll()
}

// scroll moves the mirror's view of the agent's screen by lines, up for a
// positive count.
func (mi *mirror) scroll(by int) {
	mi.off = max(mi.off+by, 0)
	mi.boundScroll()
}

// boundScroll keeps the view within the screen. At its end the mirror follows
// what the panel writes.
func (mi *mirror) boundScroll() {
	mi.off = min(mi.off, max(len(mi.screenLines())-mi.room, 0))
}

// screenLines is the mirror's text as the pane's lines, at the width the pane
// last drew it, kept while the text and the width stay.
func (mi *mirror) screenLines() []string {
	if mi.lines == nil || mi.linesW != mi.width {
		mi.lines, mi.linesW = screenLines(mi.text, mi.width), mi.width
	}
	return mi.lines
}

// view is the mirror in rows lines, w wide: the end of the screen of the
// agent key names, or the part the user scrolled to. A mirror that holds
// another agent's screen has not been asked for this one yet and says it is
// reading, so an agent is never drawn over the screen of the one the cursor
// left. Scrolled up it follows nothing, and its last line says that more is
// below.
//
// The room and the width are kept: a read and a wheel that come before the
// next draw bound the scroll by what is on the screen.
func (mi *mirror) view(th theme.Theme, key listedKey, w, rows int) string {
	mi.room, mi.width = rows, w
	if rows < 1 {
		return ""
	}
	note := func(s string) string {
		parts := wrap(s, w)
		parts = parts[:min(len(parts), rows)]
		for i := range parts {
			parts[i] = th.Meta.Render(parts[i])
		}
		return strings.Join(parts, "\n")
	}
	if key != mi.key {
		return note("reading…")
	}
	lines := mi.screenLines()
	switch {
	case !mi.read:
		return note("reading…")
	case mi.err != nil && len(lines) == 0:
		return note("The screen of this agent could not be read.")
	}
	end := len(lines) - min(mi.off, max(len(lines)-rows, 0))
	shown := lines[max(end-rows, 0):end]
	if mi.masked {
		shown = masked(shown)
	}
	if end < len(lines) && rows > 1 {
		more := th.Glyphs.More + " more"
		if mi.masked {
			more = strings.Repeat(buttonCell, lipgloss.Width(more))
		}
		shown = append(slices.Clone(shown[:rows-1]), th.Meta.Render(more))
	}
	return strings.Join(shown, "\n")
}

// screenLines sets a panel's screen as lines no wider than w. A row too long
// continues on the next line at a space, under the row's first word, and
// mid-word only where a word is wider than the line; a rule and the empty end of
// a row in a box are shortened to fit instead. Every escape and control character is dropped, so a line is as
// wide measured as it is drawn and can do nothing but be read. The blank lines a
// screen ends in are dropped, so the mirror ends on the last thing the agent's
// terminal shows.
func screenLines(text string, w int) []string {
	if w < 1 || text == "" {
		return nil
	}
	var out []string
	var cells []cell
	for row := range strings.SplitSeq(plainText(text), "\n") {
		cells = screenCells(row, cells[:0])
		out = append(out, setRow(cells, w)...)
	}
	for len(out) > 0 && strings.TrimSpace(out[len(out)-1]) == "" {
		out = out[:len(out)-1]
	}
	return out
}

// cell is a character of a row of the screen, as wide as it is drawn.
type cell struct {
	s     string
	width int
}

func (c cell) space() bool { return c.s == " " }

// visible reports a cell that draws something: a character but a space.
func visible(c cell) bool { return c.width > 0 && !c.space() }

// screenCells is one row of plain text as cells, appended to cells: a screen is
// set a row at a time into one slice.
func screenCells(row string, cells []cell) []cell {
	for i := 0; i < len(row); {
		c := firstCell(row[i:])
		cells = append(cells, c)
		i += len(c.s)
	}
	return cells
}

// firstCell is the first character of plain text that is not empty, measured
// with what joins it, as the terminal draws it: an emoji and its variation
// selector are one, two cells wide, where the two measured apart come to one.
func firstCell(s string) cell {
	if s[0] < utf8.RuneSelf && (len(s) == 1 || s[1] < utf8.RuneSelf) {
		return cell{s: s[:1], width: 1}
	}
	cluster, cols := ansi.FirstGraphemeCluster(s, ansi.GraphemeWidth)
	return cell{s: cluster, width: cols}
}

// setRow sets one row of the screen as lines no wider than w.
func setRow(cells []cell, w int) []string {
	if overflow(cells, w) > 0 {
		for len(cells) > 0 && cells[len(cells)-1].space() {
			cells = cells[:len(cells)-1]
		}
	}
	cells = fitBox(fitRule(cells, w), w)
	// A line under the indent has room for a wide character, and for more
	// than the indent.
	indent := hangingIndent(cells)
	if indent > w/2 || w-indent < 2 {
		indent = 0
	}
	var out []string
	pad := 0
	for start := 0; ; {
		end, next := breakAt(cells, start, w-pad)
		// A row indented past the line, as a harness centres a word, shows
		// the word and not a line of its indent.
		if next == len(cells) || slices.ContainsFunc(cells[start:end], visible) {
			out = append(out, setLine(cells[start:end], pad))
		}
		if next == len(cells) {
			return out
		}
		start, pad = next, indent
	}
}

// breakAt is where a line that starts at cells[start] with room columns ends,
// and where the next line starts. It ends at the last space after a word, and
// the spaces there are dropped; a word wider than the room is cut. A rest of
// spaces alone is dropped too, so it starts no line of its own.
func breakAt(cells []cell, start, room int) (end, next int) {
	width, space, inWord := 0, -1, false
	for i := start; i < len(cells); i++ {
		c := cells[i]
		switch {
		case c.space():
			if inWord {
				space = i
			}
			inWord = false
		case c.width > 0:
			inWord = true
		}
		if width+c.width <= room {
			width += c.width
			continue
		}
		end = i
		switch {
		case space > start:
			end = space
		case i == start:
			end = i + 1 // one character wider than the whole line
		}
		next = end
		for next < len(cells) && cells[next].space() {
			next++
		}
		return end, next
	}
	return len(cells), len(cells)
}

// setLine is one line: indent columns of space, then the cells.
func setLine(cells []cell, indent int) string {
	var b strings.Builder
	b.WriteString(strings.Repeat(" ", indent))
	for _, c := range cells {
		b.WriteString(c.s)
	}
	return b.String()
}

// hangingIndent is the column a row's continuation lines start at: its first
// word, past the row's indent and past the mark a list item starts with - a
// bullet, a symbol, or a number with a dot or a parenthesis - and the spaces
// after that mark.
func hangingIndent(cells []cell) int {
	const (
		inIndent = iota
		inNumber
		pastMark
		pastSpace
	)
	lead, col, at := 0, 0, inIndent
	for _, c := range cells {
		digit := len(c.s) == 1 && c.s[0] >= '0' && c.s[0] <= '9'
		switch {
		case at == inIndent && c.space():
			lead++
		case at == inIndent && digit:
			at, col = inNumber, lead+1
		case at == inIndent && listMark(c.s):
			at, col = pastMark, lead+c.width
		case at == inNumber && digit:
			col++
		case at == inNumber && (c.s == "." || c.s == ")"):
			at, col = pastMark, col+1
		case (at == pastMark || at == pastSpace) && c.space():
			at, col = pastSpace, col+1
		case at == pastSpace:
			return col
		default:
			return lead
		}
	}
	if at == pastSpace {
		return col
	}
	return lead
}

// listMark reports a character that marks a list item or a block when a
// space follows it: an ASCII bullet, or any symbol that is no letter or
// digit, such as the dots and corners a harness marks its turns with.
func listMark(s string) bool {
	r, _ := utf8.DecodeRuneInString(s)
	switch r {
	case '-', '*', '+', '>':
		return true
	}
	return r >= utf8.RuneSelf && !unicode.IsLetter(r) && !unicode.IsDigit(r)
}

// ruleRun is the fewest characters of a rule that still read as one.
const ruleRun = 3

// fitRule shortens a row wider than w that holds a rule - a run of one
// line-drawing character - by what the row overflows, so the rule and any
// label on it stay on one line. A row with no run that long is left to wrap.
func fitRule(cells []cell, w int) []cell {
	over := overflow(cells, w)
	if over <= 0 {
		return cells
	}
	at, run := 0, 0
	for i := 0; i < len(cells); {
		j := i
		for j < len(cells) && isRule(cells[j].s) && cells[j].s == cells[i].s {
			j++
		}
		if j-i > run {
			at, run = i, j-i
		}
		i = max(j, i+1)
	}
	if run-over < ruleRun {
		return cells
	}
	return append(slices.Clip(cells[:at+run-over]), cells[at+run:]...)
}

// fitBox shortens a row wider than w that ends in the right border of a box by
// what the row overflows, out of the spaces in front of the border: they carry
// no text, and the box stays one. Where these are too few, as in a box in a box,
// the ones in front of the border before give way. A row with no space to spare
// is left to wrap.
func fitBox(cells []cell, w int) []cell {
	over := overflow(cells, w)
	if over <= 0 || !isBorder(cells[len(cells)-1].s) {
		return cells
	}
	for border := len(cells) - 1; border > 0 && isBorder(cells[border].s); {
		text := border
		for text > 0 && cells[text-1].space() {
			text--
		}
		if border-text > over {
			return append(slices.Clip(cells[:border-over]), cells[border:]...)
		}
		border = text - 1
	}
	return cells
}

// overflow is the columns a row takes past w, zero or less for one that fits.
func overflow(cells []cell, w int) int {
	over := -w
	for _, c := range cells {
		over += c.width
	}
	return over
}

// isBorder reports a character a harness draws the side of a box with.
func isBorder(s string) bool { return s == "│" || s == "┃" || s == "║" }

// isRule reports a character a harness draws a horizontal rule with.
func isRule(s string) bool {
	switch s {
	case "─", "━", "═", "╌", "┄":
		return true
	}
	return false
}
