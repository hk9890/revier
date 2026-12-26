package tui

import (
	"os"
	"strings"
	"unicode/utf8"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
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
	mask     string // screen with each cell of an agent's mirror drawn as mirrorCell; empty for none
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

// text is what the box holds, one line per row, without colour and without
// the spaces a row is padded with. The surface's own drawing is left out
// too: the rule a heading runs to the edge with, and the empty lines at the
// box's top and bottom. They are frame, not text, and a copy that pasted
// them was to be cleaned by hand. What an agent's mirror shows is the agent's
// text, its tables and rules included, and is copied as it is.
func (s selection) text() string {
	left, top, right, bottom := s.box()
	lines, masks := strings.Split(s.screen, "\n"), strings.Split(s.mask, "\n")
	var out []string
	for y := top; y <= bottom && y < len(lines); y++ {
		cut := cutBox(ansi.Strip(lines[y]), left, right)
		var mask string
		if y < len(masks) {
			mask = cutBox(masks[y], left, right)
		}
		out = append(out, trimFrame(cut, mask))
	}
	for len(out) > 0 && out[0] == "" {
		out = out[1:]
	}
	for len(out) > 0 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	return strings.Join(out, "\n")
}

// trimFrame is line without what its end holds after the text: the padding,
// and a rule of the surface's own. mask is the same cells of the mask, where
// a box-drawing character the mirror shows is the agent's, and stays.
func trimFrame(line, mask string) string {
	var mirrored []bool
	for _, c := range screenCells(mask, nil) {
		for range c.width {
			mirrored = append(mirrored, c.s == mirrorCell)
		}
	}
	cells := screenCells(line, nil)
	end := 0
	for _, c := range cells {
		end += c.width
	}
	n := len(cells)
	for ; n > 0; n-- {
		c := cells[n-1]
		start := end - c.width
		agents := start < len(mirrored) && mirrored[start]
		if !c.space() && (agents || !boxDrawing(c.s)) {
			break
		}
		end = start
	}
	var b strings.Builder
	for _, c := range cells[:n] {
		b.WriteString(c.s)
	}
	return b.String()
}

// boxDrawing reports a character of the box-drawing block, which a rule and
// a border are drawn with.
func boxDrawing(s string) bool {
	r, size := utf8.DecodeRuneInString(s)
	return size == len(s) && r >= 0x2500 && r <= 0x257f
}

// mirrorCell is what the mask draws each cell of an agent's mirror as: a
// character of the private use area, which no screen of the surface shows.
const mirrorCell = "\ue000"

// mirrorMask is the screen as draw makes it, with each cell of an agent's
// mirror drawn as mirrorCell, so a copy can tell the agent's text from the
// surface's frame by where it stands. The mirror stands only beside the
// lists, so a screen over them has no mask. m is a copy: its mirror and its
// pane are drawn again for the mask alone.
func (m Model) mirrorMask() string {
	if m.screen != nil {
		return ""
	}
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
	width := right - left + 1
	for y := top; y <= bottom && y < len(lines); y++ {
		line := lines[y]
		before := truncate(line, left, "")
		inside := cutBox(ansi.Strip(line), left, right)
		lines[y] = pad(before, left) +
			"\x1b[0;7m" + pad(inside, width) + "\x1b[0m" +
			truncateLeft(line, right+1)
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
		m.sel = selection{active: true, from: from, screen: m.draw(), mask: m.mirrorMask()}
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
