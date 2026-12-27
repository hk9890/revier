package tui

import (
	"slices"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// The action bar is the top line: what the surface can do that is not about
// the row under the cursor. Adding a project, going to another machine and
// opening the configuration are all about the installation, so none of them has
// a row to hang off, and none of them can take a bare letter - every printable
// rune is a filter character.
//
// A button carries its key. The bar is a second way to reach the same thing,
// never the only way: a button with no key would be unreachable from the
// keyboard, which is where this surface is driven from. The one that shows none
// is the switch in the popup on another machine (switchKey), where the desktop's
// trigger key does the same.

// barAction is one button: what it says, the key that does the same, and
// what it runs.
type barAction struct {
	label string
	key   string
	run   func(Model) (tea.Model, tea.Cmd)
}

var barActions = []barAction{
	{label: "new", key: newBarKey, run: Model.openCreate},
	{label: "machines", key: machinesKey, run: Model.openMachines},
	{label: "sessions", key: sessionsBarKey, run: Model.openSessions},
	{label: "config", key: configKey, run: Model.openConfig},
	{label: "logs", key: logsKey, run: Model.openLogs},
	{label: "assist", key: "alt+a", run: Model.openAssist},
	{label: "help", key: helpBarKey, run: Model.openHelp},
}

// barCell is a button's place on the bar: the columns it covers, counted
// from the frame's content. Render and the hit test both read it, so a button
// is never drawn somewhere the pointer does not find it.
type barCell struct {
	action barAction
	x0, x1 int
}

// barLine is the bar's line: the surface's first. What can be
// done to the installation stands above what is on it, and the query line
// then sits directly over the rows it filters.
const barLine = 0

// barSeparator stands between two buttons. It is the footer's mark between
// two keys too: the eye already reads it on this surface as "these are
// separate things", where a wider gap alone did not. A button brings a space
// on each side, so the mark needs none of its own; with them the bar was too
// wide for a terminal of 130 columns.
const barSeparator = "·"

// buttons are the bar's buttons on the screen in view: the surface's, or the
// screen's own, which most screens have none of.
func (m Model) buttons() []barAction {
	switch {
	case m.confirm != "":
		return nil
	case m.screen == nil:
		// The switch to the other list leads: it is the one button about
		// what the surface shows, and its label changes with it.
		return append([]barAction{m.switchButton()}, barActions...)
	}
	return screenBar(m.header().buttons)
}

// screenBar is a screen's own buttons as the bar runs them: a click on one is
// the press of its key.
func screenBar(buttons []paneButton) []barAction {
	out := make([]barAction, len(buttons))
	for i, b := range buttons {
		out[i] = barAction{label: b.label, key: b.press.String(), run: func(m Model) (tea.Model, tea.Cmd) {
			return m.key(pressedKey(b.press))
		}}
	}
	return out
}

// barLead is what stands on the bar before the buttons: the machine's name and
// that of the screen, where a screen has buttons of its own, then, where modified
// says so, the modifier every key shares (barModifier).
func (m Model) barLead(modified bool) string {
	lead := m.machineLead()
	if len(m.header().buttons) > 0 {
		lead = m.titled() + "  "
	}
	if modifier := m.barModifier(); modifier != "" && modified {
		if lead == "" {
			lead = " "
		}
		lead += m.theme.Help.Render(modifier)
	}
	return lead
}

// burgerLabel is the button a bar too narrow for its buttons ends in: three
// lines, which every font draws.
const burgerLabel = "≡"

// barPage is the buttons on the bar now. A terminal wide enough has them
// all. A narrower one splits them into pages, each as many whole buttons as
// fit beside the burger, which turns the bar to the next page and from the
// last back to the first: a button cut at the edge cannot be pressed, and a
// line cut in the middle of a label reads as broken. Every page ends in the
// burger, in the same column on each (burgerAt), so the pointer that turned
// the bar is still on it: a second click turns the page again and opens
// nothing. The burger has no key, because it only leads to buttons that have
// theirs.
func (m Model) barPage() []barAction {
	pages := m.barPages()
	if len(pages) == 1 {
		return pages[0]
	}
	burger := barAction{label: burgerLabel, run: Model.turnBar}
	return append(pages[m.barTurn%len(pages)], burger)
}

// burgerAt is the column the burger starts in on every page: the bar's right
// edge. A page whose buttons alone are wider than the bar, on a terminal
// narrower than one button and the burger, puts it after them instead.
func (m Model) burgerAt() int {
	return m.barRoom() - burgerWidth()
}

// burgerWidth is the columns the burger takes.
func burgerWidth() int {
	label, _ := barText(barAction{label: burgerLabel}, "")
	return lipgloss.Width(label)
}

// barRoom is the columns the bar's line has, its lead included.
func (m Model) barRoom() int {
	w, _ := m.inner()
	return w
}

// barPages is the buttons split into the pages of a bar too narrow for all of
// them, or one page with all of them. A page holds at least one button, so a
// terminal narrower than one button and the burger still reaches every page.
func (m Model) barPages() [][]barAction {
	all := m.buttons()
	modifier := m.barModifier()
	room := m.barRoom() - lipgloss.Width(m.barLead(true))
	if firstKeyed(all) > 0 {
		room-- // the space in front of a modifier that stands between two buttons
	}
	if barWidth(all, modifier) <= room {
		return [][]barAction{all}
	}
	burger := barAction{label: burgerLabel}
	var pages [][]barAction
	for len(all) > 0 {
		n := 1
		for n < len(all) && barWidth(append(slices.Clone(all[:n+1]), burger), modifier) <= room {
			n++
		}
		pages = append(pages, slices.Clone(all[:n]))
		all = all[n:]
	}
	return pages
}

// barTurned reports a page of the bar on screen other than the first, which
// Esc turns back before it does anything else.
func (m Model) barTurned() bool {
	pages := m.barPages()
	return len(pages) > 1 && m.barTurn%len(pages) != 0
}

// turnBar is the burger: the bar shows its next page, and a click as fast as a
// double click's second turns the next (replaced).
func (m Model) turnBar() (tea.Model, tea.Cmd) {
	m.barTurn = (m.barTurn + 1) % len(m.barPages())
	m.sclick.page = m.barTurn
	return m, nil
}

// barText is a button's two runs as they are drawn: the label, and the key
// after it where it has one, without the modifier the bar writes once in
// front of every button (barModifier).
func barText(a barAction, modifier string) (label, key string) {
	if a.key == "" {
		return " " + a.label + " ", ""
	}
	return " " + a.label + " ", strings.TrimPrefix(a.key, modifier) + " "
}

// barModifier is the modifier every key on the bar starts with, which the bar
// writes once in front of its buttons and not in each key: "alt+" eight times
// took a quarter of the line. It stands before the first button that has a key
// (firstKeyed), so it reads as no key of one that has none. It is empty where one
// key differs, as the switch key does in the popup when the trigger key does not
// start with alt+: each key then stands whole. A screen's own bar keeps its keys whole: it has few buttons
// and a name in front of them.
func (m Model) barModifier() string {
	if m.screen != nil {
		return ""
	}
	buttons := m.buttons()
	if len(buttons) == 0 {
		return ""
	}
	for _, a := range buttons {
		if a.key != "" && !strings.HasPrefix(a.key, barSharedModifier) {
			return ""
		}
	}
	return barSharedModifier
}

// firstKeyed is the first of buttons that has a key, or -1 for none.
func firstKeyed(buttons []barAction) int {
	return slices.IndexFunc(buttons, func(a barAction) bool { return a.key != "" })
}

// barSharedModifier is the one modifier the bar can write once: the modifier
// of every key the surface's own bar shows.
const barSharedModifier = "alt+"

// barWidth is the columns buttons take side by side.
func barWidth(buttons []barAction, modifier string) int {
	w := 0
	for i, a := range buttons {
		if i > 0 {
			w += lipgloss.Width(barSeparator)
		}
		label, key := barText(a, modifier)
		w += lipgloss.Width(label + key)
	}
	return w
}

func (m Model) barCells() []barCell {
	buttons := m.barPage()
	modifier := m.barModifier()
	out := make([]barCell, 0, len(buttons))
	// A button's own leading space is the line's gutter, so the first label
	// starts in the column every other line starts in. A lead takes the
	// gutter's place.
	keyed := firstKeyed(buttons)
	x := lipgloss.Width(m.barLead(keyed == 0))
	for i, a := range buttons {
		if i > 0 && i == keyed {
			x += lipgloss.Width(" " + modifier)
		}
		label, key := barText(a, modifier)
		w := lipgloss.Width(label + key)
		if a.label == burgerLabel && i > 0 {
			x = max(x, m.burgerAt())
		}
		out = append(out, barCell{action: a, x0: x, x1: x + w})
		x += w + lipgloss.Width(barSeparator)
	}
	return out
}

// bar is the buttons as they are drawn. The button under the pointer takes
// the hover's mark, a step below the selected row's. A delete question
// blanks the line rather than removing it: the rows below must not jump by
// one while an answer is waited for.
func (m Model) bar() string {
	th := *m.theme
	var b strings.Builder
	keyed := firstKeyed(m.barPage())
	lead := m.barLead(keyed == 0)
	b.WriteString(lead)
	at := lipgloss.Width(lead)
	modifier := m.barModifier()
	for i, c := range m.barCells() {
		switch {
		case c.action.label == burgerLabel:
			// The burger stands apart at the right edge: the gap before it
			// is blank, as a separator padded to reach it read as a cut.
			b.WriteString(strings.Repeat(" ", max(c.x0-at, 0)))
		case i > 0:
			b.WriteString(th.Path.Render(barSeparator))
		}
		if i > 0 && i == keyed {
			b.WriteString(" " + th.Help.Render(modifier))
		}
		at = c.x1
		label, key := th.ProjectName, th.Help
		if m.over.is(hoverBar, i) {
			label, key = th.OnHover(label).Bold(true), th.OnHover(key)
		}
		text, hint := barText(c.action, modifier)
		b.WriteString(label.Render(text))
		if hint != "" {
			b.WriteString(key.Render(hint))
		}
	}
	return b.String()
}

// barAt is the button under a terminal cell, or -1 where there is none.
func (m Model) barAt(x, y int) int {
	if len(m.buttons()) == 0 {
		return -1
	}
	mr, mc := m.margins()
	if y != mr+barLine {
		return -1
	}
	cx := x - mc
	for i, c := range m.barCells() {
		if cx >= c.x0 && cx < c.x1 {
			return i
		}
	}
	return -1
}

// barKey runs the button a press names, if a button declares it. The
// shutdown's and the pause's buttons are on the sessions screen, and their
// keys reach them from here too, for the row under the cursor.
func (m Model) barKey(msg keyPress) (tea.Model, tea.Cmd, bool) {
	for _, a := range barActions {
		if msg.String() == a.key {
			next, cmd := a.run(m)
			return next, cmd, true
		}
	}
	if key.Matches(msg, m.keys.Shutdown) {
		next, cmd := m.shutdownHere()
		return next, cmd, true
	}
	if key.Matches(msg, m.keys.Pause) {
		next, cmd := m.pauseHere()
		return next, cmd, true
	}
	return m, nil, false
}
