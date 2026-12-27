package tui

import (
	"os"
	"strings"
	"unicode/utf8"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// A drag of the left button selects a box of the screen and copies its text.
// The terminal's own selection cannot be used: the surface asks for every
// mouse event, so the terminal selects only with shift held and then tells
// the surface nothing, and a survey rewriting a line under the selection
// clears it.
//
// The box is drawn over the screen as it was when the drag began, and the
// text is taken from that screen, so a survey landing mid-drag moves nothing
// under the pointer. The model keeps updating underneath and is shown again on
// release.
type selection struct {
	active   bool
	from, to pointerCell
	screen   string // the surface as it was when the drag began
	mask     string // screen with the cells of an agent's mirror and of the frame marked (copyMask)
}

// box is the selection's corners, top left first, inclusive. A terminal can
// report the pointer left of the screen or above it, where nothing is drawn.
func (s selection) box() (left, top, right, bottom int) {
	return max(min(s.from.x, s.to.x), 0), max(min(s.from.y, s.to.y), 0), max(s.from.x, s.to.x), max(s.from.y, s.to.y)
}

// cutBox is the cells of a line from left to right, both included.
func cutBox(line string, left, right int) string {
	return truncateLeft(truncate(line, right+1, ""), left)
}

// around is the cells from left to right of a line of plain text, wider by the
// other half of a wide character that either edge cuts: half a character can be
// neither drawn nor copied.
func around(line string, left, right int) (from, to int) {
	from, to = left, right
	at := 0
	for _, c := range screenCells(line, nil) {
		end := at + c.width - 1
		if at < left && left <= end {
			from = at
		}
		if at <= right && right < end {
			to = end
		}
		at = end + 1
	}
	return from, to
}

// text is what the box holds, one line per row, without colour and without
// the spaces a row is padded with. The surface's own drawing is left out
// too: the pane's border, the copy buttons, the mark that says a mirror is
// scrolled up, the rule a heading runs to the edge with, and the empty lines at the box's top and bottom. They are frame, not
// text, and a copy that pasted them was to be cleaned by hand. What an agent's
// mirror shows is the agent's text, its tables and rules included, and is copied
// as it is.
func (s selection) text() string {
	left, top, right, bottom := s.box()
	lines, masks := strings.Split(s.screen, "\n"), strings.Split(s.mask, "\n")
	var out []string
	for y := top; y <= bottom && y < len(lines); y++ {
		line := ansi.Strip(lines[y])
		from, to := around(line, left, right)
		var mask string
		if y < len(masks) {
			mask = cutBox(masks[y], from, to)
		}
		text := trimFrame(cutBox(line, from, to), mask)
		// A button on a line of its own leaves no line behind.
		if text == "" && strings.Contains(mask, buttonCell) {
			continue
		}
		out = append(out, text)
	}
	for len(out) > 0 && out[0] == "" {
		out = out[1:]
	}
	for len(out) > 0 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	return strings.Join(out, "\n")
}

// trimFrame is line without the surface's own drawing in it, and without what its
// end holds after the text: the padding, and a rule of the surface's own. mask is
// the same cells of the mask: the border and a button marked there are left out, and
// a box-drawing character the mirror shows is the agent's, and stays.
func trimFrame(line, mask string) string {
	var marks []string
	for _, c := range screenCells(mask, nil) {
		for range c.width {
			marks = append(marks, c.s)
		}
	}
	var b strings.Builder
	at, end := 0, 0
	for _, c := range screenCells(line, nil) {
		mark := ""
		if at < len(marks) {
			mark = marks[at]
		}
		at += c.width
		// Beside the mirror the mask holds the screen's own text, and an icon in it
		// can be the character of a mark.
		if mark != c.s && (mark == borderCell || mark == buttonCell) {
			continue
		}
		b.WriteString(c.s)
		if !c.space() && (mark == mirrorCell || !boxDrawing(c.s)) {
			end = b.Len()
		}
	}
	return b.String()[:end]
}

// boxDrawing reports a character of the box-drawing block, which a rule and
// a border are drawn with.
func boxDrawing(s string) bool {
	r, size := utf8.DecodeRuneInString(s)
	return size == len(s) && r >= 0x2500 && r <= 0x257f
}

// mirrorCell, borderCell and buttonCell are what the mask draws each cell of an
// agent's mirror as, of the pane's border, and of the copy buttons and the mark
// that a mirror is scrolled up: characters of the private use area, which no part
// of the surface is drawn with.
const (
	mirrorCell = "\ue000"
	borderCell = "\ue001"
	buttonCell = "\ue002"
)

// copyMask is the screen as draw makes it, with each cell of an agent's mirror
// drawn as mirrorCell, the pane's border as borderCell and the copy buttons as
// buttonCell, so a copy can tell the agent's text and the surface's frame by where
// they stand: a button can be drawn as a letter, and an agent draws borders too.
// m is a copy: its mirror and its pane are drawn again for the mask alone.
func (m Model) copyMask() string {
	th := *m.theme
	th.Glyphs.Copy = buttonCell
	m.theme = &th
	m.detail.Style = m.detail.Style.BorderStyle(lipgloss.Border{Left: borderCell})
	m.mirror.masked = true
	m.syncDetail()
	return ansi.Strip(m.draw())
}

// masked is lines with each of their cells drawn as mirrorCell.
func masked(lines []string) []string {
	out := make([]string, len(lines))
	for i, line := range lines {
		var b strings.Builder
		for _, c := range screenCells(line, nil) {
			b.WriteString(strings.Repeat(mirrorCell, c.width))
		}
		out[i] = b.String()
	}
	return out
}

// view is the frozen screen with the box in reverse video. The styles of a
// line resume after the box, because the part after it keeps the escape
// codes of the part cut away.
func (s selection) view() string {
	left, top, right, bottom := s.box()
	lines := strings.Split(s.screen, "\n")
	for y := top; y <= bottom && y < len(lines); y++ {
		line := lines[y]
		from, to := around(ansi.Strip(line), left, right)
		before := truncate(line, from, "")
		inside := cutBox(ansi.Strip(line), from, to)
		lines[y] = pad(before, from) +
			"\x1b[0;7m" + pad(inside, to-from+1) + "\x1b[0m" +
			truncateLeft(line, to+1)
	}
	return strings.Join(lines, "\n")
}

// dragFrom is how far, in cells either way, the pointer moves from the press
// before a drag begins. A hand that shifts one cell during a click is still
// clicking, and a selection there would overwrite the clipboard with two
// characters and run nothing.
const dragFrom = 2

// press is where the left button went down and what it went down on.
type press struct {
	at   pointerCell
	over hovered
	copy string // the value under a copy button pressed, so a refresh before the release cannot change what it copies
}

// held is a mouse event while the left button is down. Only the left button
// moving or coming up moves or ends a drag; a wheel or another button during
// a selection would change the screen the selection stands over, so it is
// dropped. Motion with no button held says the release went to another
// window, so the press is forgotten and nothing is copied. done is false for
// an event that is not the drag's, which the caller handles as usual.
func (m Model) held(msg tea.MouseMsg) (Model, bool) {
	mouse := msg.Mouse()
	switch msg.(type) {
	case tea.MouseMotionMsg:
		switch mouse.Button {
		case tea.MouseLeft:
			return m.drag(mouse), true
		case tea.MouseNone:
			m.press, m.sel = nil, selection{}
		}
	case tea.MouseReleaseMsg:
		if mouse.Button != tea.MouseLeft && mouse.Button != tea.MouseNone {
			return m, true
		}
	case tea.MouseClickMsg, tea.MouseWheelMsg:
		if m.sel.active {
			return m, true
		}
	}
	return m, false
}

// drag follows the left button. A selection begins once the pointer is
// dragFrom cells from the press.
func (m Model) drag(mouse tea.Mouse) Model {
	at := pointerCell{x: mouse.X, y: mouse.Y}
	if !m.sel.active {
		from := m.press.at
		if max(abs(at.x-from.x), abs(at.y-from.y)) < dragFrom {
			return m
		}
		m.sel = selection{active: true, from: from, screen: m.draw(), mask: m.copyMask()}
	}
	m.sel.to = at
	return m
}

func abs(n int) int {
	return max(n, -n)
}

// release ends a press. After a drag it copies the box, unless the box holds
// only blank cells: an empty copy clears the clipboard. After a press with no
// drag, it runs the button or target it landed on, so a drag that begins on
// one runs nothing.
func (m Model) release() (tea.Model, tea.Cmd) {
	p := m.press
	m.press = nil
	if m.sel.active {
		text := m.sel.text()
		m.sel = selection{}
		if strings.TrimSpace(text) == "" {
			return m, nil
		}
		m.copied = len([]rune(strings.ReplaceAll(text, "\n", "")))
		return m, copyText(text)
	}
	if p == nil {
		return m, nil
	}
	return m.clickAction(*p)
}

// selectingKey is a key pressed during a drag. Back drops the selection and
// copies nothing, and quit still quits. Every other key is dropped, because it
// would change a screen the selection stands over.
func (m Model) selectingKey(msg keyPress) (tea.Model, tea.Cmd) {
	switch {
	case key.Matches(msg, m.keys.Back):
		m.sel, m.press = selection{}, nil
	case key.Matches(msg, m.keys.Quit):
		return m, tea.Quit
	}
	return m, nil
}

// copyText puts text on the system clipboard with OSC 52, which reaches the
// clipboard of the machine the terminal runs on, over ssh too. It is one
// write, so it cannot land inside a frame the renderer is writing.
func copyText(text string) tea.Cmd {
	return func() tea.Msg {
		_, _ = os.Stdout.WriteString(ansi.SetSystemClipboard(text))
		return nil
	}
}
