package tui

import (
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/logging"
	"github.com/hk9890/revier/internal/theme"
)

// The logs screen: the WARN and ERROR lines of this machine's log, over the
// days the log keeps, newest first. Enter on a line shows every field of it.
// It opens from every screen on alt+l and a click on the footer's error, from
// the surface on its button on the top bar too, and Esc goes back to the
// screen it came from.
// Every field is drawn as text.

// logsKey opens the screen from any other, and closes it.
const logsKey = "alt+l"

// maxLogMsg and maxLogProject are the widest the message and the project
// columns grow; a longer one is cut.
const (
	maxLogMsg     = 28
	maxLogProject = 20
)

// minLogErr is the least room the error column is drawn in, and
// minLogProject the least the project column is cut to before it is left
// out: a row too narrow for both gives the message what the project cannot
// use.
const (
	minLogErr     = 6
	minLogProject = 8
)

// logErrShare and leastLogErrShare are what the message and the project leave
// the error of a row at the most, the least one where a whole project column
// takes the rest, and leastLogMsg is what the message is cut to for it.
const (
	logErrShare      = 24
	leastLogErrShare = 12
	leastLogMsg      = 14
)

// logPathFields are the fields whose value is a path or a URL: the reading
// view wraps them after their slashes, as the pane wraps a path.
var logPathFields = map[string]bool{"path": true, "git_url": true, "file": true, "dir": true}

// logItem is one row of the screen. err is the row's error: its first line,
// with a mark where more lines follow, without the file it names first, and the
// parser after it, where the line's file field is that file, since the project column names the project
// the file is, and with the home directory written ~, as the reading view
// writes it.
type logItem struct {
	line logging.Line
	err  string
}

func newLogItem(l logging.Line) logItem {
	err, rest, _ := strings.Cut(plainText(l.Err), "\n")
	if strings.TrimSpace(rest) != "" {
		err += " …"
	}
	for _, f := range l.Fields() {
		if f.Key == "file" {
			err = withoutFile(err, plainText(f.Value))
		}
	}
	return logItem{line: l, err: config.ContractHomes(err)}
}

func (i logItem) FilterValue() string { return i.line.Msg }

// logDelegate draws a line as its time, its message, its project and the
// first line of its error, each column as wide as the widest of the log. The
// error is what the screen is opened for, so a row too narrow for them cuts
// the message and then the project to leave it a share. A row with no room for
// that share cuts the message and the project to share the room, as columns,
// and leaves out the error.
// A mark in front of the message carries the level: an ERROR's is the glyph and
// the colour of an error, a WARN's a dot in a warning's, so the two differ where
// a terminal draws no colour.
// hover is the row the pointer is on, or -1.
type logDelegate struct {
	theme     theme.Theme
	hover     int
	today     time.Time // the day a line's time is given without its date
	timeWidth int
	msgWidth  int
	projWidth int
	errWidth  int // the widest error, 0 for a log of none
}

func (d logDelegate) Height() int                         { return 1 }
func (d logDelegate) Spacing() int                        { return 0 }
func (d logDelegate) Update(tea.Msg, *list.Model) tea.Cmd { return nil }

func (d logDelegate) Render(w io.Writer, m list.Model, index int, item list.Item) {
	it, ok := item.(logItem)
	if !ok {
		return
	}
	th, l := d.theme, it.line
	sel := index == m.Index()
	style := rowStyle(th, sel, index == d.hover)
	cell := func(text string, width int, st lipgloss.Style) string {
		return style(st).Render(pad(ellipsis(text, width), width+2))
	}
	// The level is a mark in its colour, and the message is text: a column
	// of messages all in yellow read as one warning, and the red of an error
	// among them was a step away from it.
	mark, level := th.Glyphs.Running, th.Warning
	if l.Level == "ERROR" {
		mark, level = th.Glyphs.Error, th.Attention
	}
	row := rowCursor(th, sel, index == d.hover) + cell(logTime(l.Time, d.today), d.timeWidth, th.Path) +
		style(level).Render(mark) + style(th.Path).Render(" ")
	msgWidth, projWidth := d.columns(m.Width() - lipgloss.Width(row))
	// With nothing to stand in the columns after it, a message takes their room.
	if firstLine(l.Project) == "" && it.err == "" {
		msgWidth, projWidth = m.Width()-lipgloss.Width(row)-2, 0
	}
	row += cell(firstLine(l.Msg), msgWidth, th.ProjectName)
	if projWidth > 0 {
		row += cell(firstLine(l.Project), projWidth, th.ProjectName)
	}
	// An error with too little room to say a word of it is left out: a
	// column of marks alone says nothing on any row.
	if m.Width()-lipgloss.Width(row) >= minLogErr {
		row += style(th.NameDim).Render(it.err)
	}
	_, _ = fmt.Fprint(w, fill(cutLine(row, m.Width()), m.Width(), style))
}

// columns are the widths of the message and the project column in the room
// after the time and the mark, each with its gap of two. For the share of an
// error the message is cut first, down to leastLogMsg, and then the project,
// down to minLogProject. With no error, or no room for its least share beside
// both at their least, the project keeps its width while the message has its
// own, then is cut down to minLogProject, then the message is cut; where the
// message would be cut below the project's least, the project is left out.
func (d logDelegate) columns(room int) (msg, proj int) {
	least, free := min(d.msgWidth, leastLogMsg), room-2
	if d.projWidth > 0 {
		free -= 2
	}
	share := min(max(d.errWidth, minLogErr), logErrShare)
	atLeast := min(share, leastLogErrShare)
	if d.errWidth > 0 && free >= least+min(d.projWidth, minLogProject)+atLeast {
		free -= min(max(free-least-d.projWidth, atLeast), share)
		msg = min(d.msgWidth, max(free-d.projWidth, least))
		return msg, min(d.projWidth, free-msg)
	}
	msg = min(d.msgWidth, room-2)
	if d.projWidth == 0 {
		return msg, 0
	}
	proj = min(d.projWidth, max(room-msg-4, minLogProject))
	if left := room - proj - 4; left < msg {
		msg = left
	}
	if msg < min(d.msgWidth, minLogProject) {
		return min(d.msgWidth, room-2), 0
	}
	return msg, proj
}

// logTime is a line's time as a row gives it: the clock alone on the day it
// is read, and the date with it before.
func logTime(t, today time.Time) string {
	t = t.In(today.Location())
	if y, m, d := t.Date(); y == today.Year() && m == today.Month() && d == today.Day() {
		return t.Format("15:04:05")
	}
	return t.Format("Jan 02 15:04")
}

// firstLine is the first line of a field, as text.
func firstLine(s string) string {
	first, _, _ := strings.Cut(plainText(s), "\n")
	return first
}

// logsScreen is the screen's rows, and whether one line is read in full.
type logsScreen struct {
	list    list.Model
	rows    logDelegate // what draws the list, with its columns measured (open)
	skipped int         // the lines of the log that did not decode
	unread  string      // why the log, or a part of it, was not read; empty for all read
	reading bool        // the line under the cursor is shown in full
	from    screen      // the screen it was opened from, which Esc goes back to
	offset  int         // how far that screen was scrolled, which Esc gives back
}

func newLogsScreen(th theme.Theme) logsScreen {
	d := logDelegate{theme: th}
	return logsScreen{list: plainList(d), rows: d}
}

// logsClosed goes back to the screen the logs were opened from, scrolled as
// it was left.
type logsClosed struct {
	to     screen
	offset int
}

func (c logsClosed) apply(m *Model) tea.Cmd {
	m.screen = c.to
	m.layout()
	// A list stands as after a resize to the size the terminal has now, from
	// the view openLogs noted.
	m.resizing = c.to == nil
	// The screen's own text first: a viewport holds no offset past
	// the end of what it shows.
	m.syncBody()
	if c.to != nil || m.hint() {
		m.body.SetYOffset(c.offset)
	}
	return nil
}

// openLogs is alt+l, a click on the footer's error and a click on its button
// on the top bar. When the footer shows an error, the cursor starts on
// the newest line this process wrote by the time it was set (open). The
// screen it opens over keeps its focus, the pane's cursor and its scroll
// too, for Esc to go back to.
func (m Model) openLogs() (tea.Model, tea.Cmd) {
	at, _ := m.footerErr()
	m.hush()
	m.noteView()
	m.logs.from, m.logs.offset = m.screen, m.body.YOffset()
	m.logs.open(m.surface(), m.now(), at)
	m.err = nil
	if m.logs.readInPart() {
		m.err = errors.New(m.logs.unread)
	}
	m.body.SetYOffset(0)
	m.screen = m.logs
	m.layout()
	return m, nil
}

// open reads the log into the rows. The cursor starts on the newest line
// this process wrote at or before at, when at is a time: the line of the
// error the footer showed. Nothing ties an error to its line but the time
// it was set, so a warning this process wrote between the operation's line
// and the footer would take the cursor. Finding the line
// by its text is no fix, because a reworded error no longer matches.
func (sc *logsScreen) open(sf surface, now, at time.Time) {
	sc.reading = false
	lines, skipped, err := logging.Read(sf.stateRoot, now)
	sc.skipped, sc.unread = skipped, ""
	if err != nil {
		sc.unread = config.ContractHomes(err.Error())
	}
	items := make([]list.Item, 0, len(lines))
	d := logDelegate{theme: sf.theme, today: now}
	cur, pid := -1, os.Getpid()
	for i, l := range lines {
		it := newLogItem(l)
		items = append(items, it)
		d.errWidth = max(d.errWidth, lipgloss.Width(it.err))
		d.timeWidth = max(d.timeWidth, lipgloss.Width(logTime(l.Time, now)))
		d.msgWidth = max(d.msgWidth, lipgloss.Width(firstLine(l.Msg)))
		d.projWidth = max(d.projWidth, lipgloss.Width(firstLine(l.Project)))
		if cur < 0 && !at.IsZero() && l.Pid == pid && !l.Time.After(at) {
			cur = i
		}
	}
	d.msgWidth = min(d.msgWidth, maxLogMsg)
	d.projWidth = min(d.projWidth, maxLogProject)
	sc.rows = d
	sc.list.SetDelegate(d)
	_ = sc.list.SetItems(items)
	sc.list.Select(max(cur, 0))
}

// key is every press on the screen: the movement keys walk the lines, Enter
// shows the one under the cursor in full, Esc goes back from it to the
// lines and from the lines to the screen before, and the key that opened
// the screen closes it. Reading one line, the movement keys scroll it, as
// they scroll the help screen.
func (sc *logsScreen) key(sf surface, msg keyPress) (outcome, tea.Cmd) {
	if sc.reading {
		if by, ok := sf.keys.move(msg, func(int) int { return sf.page }); ok {
			return outcome{err: sf.err, scroll: by}, nil
		}
	}
	var res outcome
	closed := logsClosed{to: sc.from, offset: sc.offset}
	switch {
	case key.Matches(msg, sf.keys.Quit):
		return res, tea.Quit
	case key.Matches(msg, sf.keys.Logs):
		res.then = closed
	case key.Matches(msg, sf.keys.Back):
		if sc.reading {
			sc.reading = false
			return res, nil
		}
		res.then = closed
	case sc.reading:
	case key.Matches(msg, sf.keys.Enter):
		if _, sc.reading = sc.list.SelectedItem().(logItem); sc.reading {
			res.scroll = -allRows
		}
	default:
		if by, ok := sf.keys.move(msg, func(int) int { return sf.page }); ok {
			moveRow(&sc.list, by)
		}
	}
	return res, nil
}

// shape is the lines, each of which opens at one click, or the text of the
// one read in full. The log is about no project, so no pane stands beside it.
func (sc *logsScreen) shape() shape {
	if sc.reading {
		return shape{}
	}
	return shape{list: &sc.list, height: 1, opens: true}
}

func (sc *logsScreen) header(sf surface) header {
	return header{title: "Logs", subtitle: sc.subtitle(sf), count: sc.count()}
}

// body is a line read in full, whose offset is the reader's: a survey
// arriving under it must not move it. Over the lines, it lights the one under
// the pointer.
func (sc *logsScreen) body(sf surface) bodyText {
	if sc.reading {
		return bodyText{text: sc.full(sf), offset: sf.offset, more: true}
	}
	sc.rows.hover = sf.over.at(hoverRow)
	sc.list.SetDelegate(sc.rows)
	return bodyText{text: sc.noLines(sf)}
}

// readInPart reports lines listed from a log of which the rest was not read.
func (sc *logsScreen) readInPart() bool { return sc.unread != "" && len(sc.list.Items()) > 0 }

// noLines says why the list is empty. A log that was not read, or only in
// part, is no log with nothing in it.
func (sc *logsScreen) noLines(sf surface) string {
	switch {
	case sc.unread != "":
		return sayIn(sf.theme.Attention, "The log could not be read: "+sc.unread, sf.list)
	case sc.skipped > 0:
		return sayIn(sf.theme.NameDim, core.Count(sc.skipped, "line")+" of the log could not be read. No other is a warning or an error.", sf.list)
	}
	return sayIn(sf.theme.NameDim, fmt.Sprintf("Nothing went wrong on %s in the last %d days.", sf.here, logging.Keep), sf.list)
}

// mouse is the wheel over a line read in full, which scrolls it.
func (sc *logsScreen) mouse(sf surface, p pointing) (outcome, tea.Cmd) {
	res := outcome{err: sf.err}
	if sc.reading {
		res.scroll = p.wheel
	}
	return res, nil
}

// full is the line under the cursor, every field of it as it was written, with
// a path under the home as ~: its error first, since that is why the line is
// opened, then the others in the order they were written.
func (sc *logsScreen) full(sf surface) string {
	it, ok := sc.list.SelectedItem().(logItem)
	if !ok {
		return ""
	}
	th, w := sf.theme, sf.list
	fields := it.line.Fields()
	if i := slices.IndexFunc(fields, func(f logging.Field) bool { return f.Key == "err" && f.Value != "" }); i > 0 {
		reason := fields[i]
		fields = slices.Insert(slices.Delete(fields, i, i+1), 0, reason)
	}
	label := 0
	for _, f := range fields {
		label = max(label, lipgloss.Width(plainText(f.Key)))
	}
	level := th.Warning
	if it.line.Level == "ERROR" {
		level = th.Attention
	}
	var b strings.Builder
	b.WriteString(" " + level.Render(cutLine(it.line.Level+" "+firstLine(it.line.Msg), w-1)) + "\n\n")
	for _, f := range fields {
		head := " " + th.Label.Render(pad(plainText(f.Key), label+2))
		value := config.ContractHomes(plainText(f.Value))
		if logPathFields[f.Key] {
			b.WriteString(hangLines(head, wrapPath(value, w-lipgloss.Width(head)), th.ProjectName) + "\n")
			continue
		}
		b.WriteString(hang(head, value, w, th.ProjectName) + "\n")
	}
	return strings.TrimSuffix(b.String(), "\n")
}

// help is the footer of the screen. An empty screen has no line to move to
// or open, and a line read in full that fits has nothing to scroll.
func (sc *logsScreen) help(sf surface) []key.Binding {
	k := sf.keys
	if sc.reading {
		keys := []key.Binding{helpKey("esc", "back"), helpKey(logsKey, "close"), k.Quit}
		if sf.scrolls {
			keys = append([]key.Binding{helpKey("↑↓", "scroll")}, keys...)
		}
		return keys
	}
	if len(sc.list.Items()) == 0 {
		return []key.Binding{helpKey("esc", "back"), helpKey(logsKey, "close"), k.Quit}
	}
	return []key.Binding{helpKey("↑↓", "move"), helpKey("enter", "open"), helpKey("esc", "back"), helpKey(logsKey, "close"), k.Quit}
}

// subtitle is the line over the rule: what the rows are, and where they are
// read from.
func (sc *logsScreen) subtitle(sf surface) string {
	return pathNote(sf.theme, "warnings and errors of "+sf.here+", newest first, from ", config.ContractHome(logging.Dir(sf.stateRoot)), "", sf.list-1)
}

// count is the rule's: the lines listed, the lines of the log that could not
// be read, and whether a file of it was not. It is on the rule, which a narrow
// terminal does not cut, and not after the path.
func (sc *logsScreen) count() string {
	text := core.Count(len(sc.list.Items()), "line")
	if sc.skipped > 0 {
		text += ", " + strconv.Itoa(sc.skipped) + " unreadable"
	}
	if sc.readInPart() {
		text += ", not all read"
	}
	return text
}
