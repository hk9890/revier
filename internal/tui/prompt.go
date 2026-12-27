package tui

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/hk9890/revier/internal/plain"
	"github.com/hk9890/revier/internal/procgroup"
	"github.com/hk9890/revier/internal/theme"
)

// promptMark is what stands in front of the query. It has to render in any
// font, so it is an angle bracket and not a Nerd Font glyph.
const promptMark = "❯ "

// newPrompt is a query field: the prompt mark, the theme's colours and a
// placeholder. A text field gives the query a cursor, word deletion and a
// placeholder that says where to type.
func newPrompt(th theme.Theme, placeholder string) textinput.Model {
	in := textinput.New()
	in.Prompt = promptMark
	styleField(&in, th)
	in.Placeholder = placeholder
	in.CharLimit = 64
	return in
}

// styleField gives a text field the theme's colours. The fields are restyled
// in place when the theme changes, so their text and cursor survive it.
func styleField(in *textinput.Model, th theme.Theme) {
	st := in.Styles()
	for _, state := range []*textinput.StyleState{&st.Focused, &st.Blurred} {
		state.Prompt = th.Accent
		state.Text = th.ProjectName
		state.Placeholder = th.NameDim
		state.Suggestion = th.NameDim
	}
	st.Cursor.Color = th.Accent.GetForeground()
	in.SetStyles(st)
}

// inputView is a text field as the surface draws it. An empty field shows its
// placeholder: whole in a field with no width, and in one with a width cut
// with an ellipsis to the room its text and cursor take, and padded to it
// in the placeholder's style, so a band behind the field has no hole.
// textinput draws a field with no width with the placeholder's first
// character only, and cuts one with a width with no mark, so it is handed a
// placeholder that needs neither.
func inputView(in textinput.Model) string {
	if in.Value() != "" || in.Placeholder == "" {
		return in.View()
	}
	first, _ := ansi.FirstGraphemeCluster(in.Placeholder, ansi.GraphemeWidth)
	rest := in.Placeholder[len(first):]
	pad := 0
	if w := in.Width(); w > 0 {
		room := w + 1 - lipgloss.Width(first)
		rest = truncate(rest, room, "…")
		pad = max(0, room-lipgloss.Width(rest))
	}
	in.Placeholder = first + rest
	in.SetWidth(max(lipgloss.Width(in.Placeholder)-1, 0))
	st := in.Styles().Blurred
	if in.Focused() {
		st = in.Styles().Focused
	}
	return in.View() + st.Placeholder.Render(strings.Repeat(" ", pad))
}

// minTyped is the fewest columns a value typed in place on a row keeps: a
// note that would leave it fewer gives way while the value is typed.
const minTyped = 20

// typedWidth is the columns a value typed in place takes of a row's room,
// its cursor's cell included, and whether the row's note keeps its place
// beside it. A field with no width scrolls nothing: its text runs past the
// row's end, and the cursor with it, typed blind.
func typedWidth(room int, note string) (int, bool) {
	if note != "" {
		if rest := room - lipgloss.Width(note) - 2; rest >= minTyped {
			return rest, true
		}
	}
	return max(room, 2), false
}

// fitted is the columns a field typed in place takes of width: as many as
// its text, the suggestion drawn after the text, or its placeholder, and its
// cursor, so a note after it stands where it stands on the rows not typed into;
// all of width once the text fills it, and it scrolls.
func fitted(in textinput.Model, width int) int {
	text := in.Value()
	if text == "" {
		text = in.Placeholder
	}
	return min(max(lipgloss.Width(text), lipgloss.Width(in.CurrentSuggestion()))+1, width)
}

// typedView is a field typed in place on a selected row: width columns, its
// cursor's cell included, on the row's background. The cursor's cell after
// the text is one of the two blanks before a note, so the note stands where
// it stands on the row not typed into (typedGap). The field is given its
// width here, at each draw, and not when it is opened: a terminal resized
// while it is typed redraws it at the new width. Its text scrolls so the
// cursor stays in view, the end shown while the cursor is in the last
// width of it.
func typedView(in textinput.Model, width int, style func(lipgloss.Style) lipgloss.Style) string {
	refit(&in, max(width-1, 0))
	st := in.Styles()
	st.Focused.Text = style(st.Focused.Text)
	st.Focused.Placeholder = style(st.Focused.Placeholder)
	st.Focused.Suggestion = style(st.Focused.Suggestion)
	in.SetStyles(st)
	return inputView(in)
}

// clipboardMsg is what the clipboard holds, read for a ctrl+v in a text field.
// moves is Model.moves at that press, and after the text in front of the cursor.
type clipboardMsg struct {
	moves int
	after string
	text  string
	err   error
}

// typeIn is a text field of a screen after a press. ctrl+v reads the clipboard,
// and its text comes back as a paste of the terminal does. The field's own read
// answers with a message of a type only the field knows, which no screen hands
// it, and starts a tool that nothing ends.
func typeIn(in textinput.Model, msg keyPress, sf surface) (textinput.Model, tea.Cmd) {
	if sf.typed != nil {
		*sf.typed = true
	}
	if key.Matches(msg, in.KeyMap.Paste) {
		return in, readClipboard(sf.life, sf.moves, string([]rune(in.Value())[:in.Position()]))
	}
	// What was typed since the ctrl+v stays behind the text pasted.
	typed := 0
	if msg.after != nil && strings.HasPrefix(in.Value(), *msg.after) {
		at := utf8.RuneCountInString(*msg.after)
		typed = max(in.Position()-at, 0)
		in.SetCursor(in.Position() - typed)
	}
	in, cmd := in.Update(msg.input())
	if msg.pasted {
		in.SetCursor(in.Position() + typed)
		// A field matches its suggestions again at a key and not at a paste, and
		// tab then cuts one by the length of the text pasted.
		in.SetSuggestions(in.AvailableSuggestions())
	}
	return in, cmd
}

// clipboardWait is how long the tool that reads the clipboard has: wl-paste
// waits for ever where the compositor gives its window no focus.
const clipboardWait = 2 * time.Second

// readClipboard reads the clipboard for a ctrl+v. The tool ends with life, when
// the surface does.
func readClipboard(life context.Context, moves int, after string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(life, clipboardWait)
		defer cancel()
		text, err := clipboard(ctx)
		return clipboardMsg{moves: moves, after: after, text: text, err: err}
	}
}

var (
	errNoText          = errors.New("the clipboard holds no text")
	errNoClipboardTool = errors.New("no clipboard tool found; ctrl+shift+v pastes")
	errClipboardSilent = errors.New("the clipboard did not answer; ctrl+shift+v pastes")
)

// clipboardTool is the command that prints the clipboard, nil where no tool for
// it is on the PATH.
func clipboardTool() []string {
	tools := [][]string{{"xclip", "-out", "-selection", "clipboard"}, {"xsel", "--output", "--clipboard"}}
	if os.Getenv("WAYLAND_DISPLAY") != "" {
		tools = append([][]string{{"wl-paste", "--no-newline"}}, tools...)
	}
	for _, tool := range tools {
		if _, err := exec.LookPath(tool[0]); err == nil {
			return tool
		}
	}
	return nil
}

// clipboard is the text the clipboard holds, read until ctx ends.
func clipboard(ctx context.Context) (string, error) {
	tool := clipboardTool()
	if tool == nil {
		return "", errNoClipboardTool
	}
	var out, said bytes.Buffer
	c := procgroup.CommandContext(ctx, tool[0], tool[1:]...)
	c.Stdout, c.Stderr = &out, &said
	err := procgroup.Run(c)
	switch {
	case err == nil:
		return clipboardText(out.String())
	case ctx.Err() != nil:
		return "", errClipboardSilent
	}
	return "", clipboardFault(err, said.String())
}

// clipboardText is what a tool read from the clipboard, where it is text: one
// can print the bytes of an image too.
func clipboardText(read string) (string, error) {
	if strings.Trim(read, "\r\n") == "" {
		return "", errNoText
	}
	if !utf8.ValidString(read) || strings.ContainsRune(read, 0) {
		return "", errors.New("the clipboard holds no UTF-8 text")
	}
	return read, nil
}

// clipboardFault is why the tool that reads the clipboard failed with err, in
// its own words, the first line of stderr. One that says nothing found no text
// there.
func clipboardFault(err error, stderr string) error {
	if _, ok := errors.AsType[*exec.ExitError](err); !ok {
		return err
	}
	said, _, _ := strings.Cut(strings.TrimSpace(stderr), "\n")
	if said = strings.TrimSpace(plain.Line(said)); said == "" {
		return errNoText
	}
	return errors.New(said)
}

// typedGap is the blank between a field typed in place and its note: one,
// as the field's last cell is its cursor's.
const typedGap = " "

// refit gives a field a width and scrolls its text under its cursor at
// once, the end shown while the cursor is in the last width of it: a field
// given its width alone scrolls only at the next key, so after a resize its
// cursor stood off the line.
func refit(in *textinput.Model, width int) {
	pos := in.Position()
	in.SetWidth(width)
	in.CursorEnd()
	in.SetCursor(pos)
}

// What the query line says when it is empty: which rows a keystroke filters.
const (
	projectPlaceholder = "filter projects"
	agentPlaceholder   = "filter agents"
)

// promptKey reports a key the input gets. Everything else is the surface's:
// up, down, home, end and the page keys move the list, enter activates, esc
// goes back. Without this split the input would swallow the keys that drive
// the list.
func promptKey(msg keyPress) bool {
	if altRune(msg) {
		return false
	}
	if msg.runes() || msg.space() {
		return true
	}
	for _, code := range []rune{tea.KeyBackspace, tea.KeyDelete, tea.KeyLeft, tea.KeyRight} {
		if msg.bare(code) {
			return true
		}
	}
	return slices.Contains(queryKeys, msg.String())
}

// altRune reports an alt chord of a printable key. It is a key of the
// surface's, or of nothing, and never text: a field that took it would type
// its letter, so alt+h on the new-project screen wrote an h into the path,
// and the popup's own key pressed over a screen would write a space.
func altRune(msg keyPress) bool {
	return (msg.runes() || msg.space()) && msg.Mod.Contains(tea.ModAlt)
}

// queryKeys are word and line editing, the readline keys a query field is
// expected to have. ctrl+n and ctrl+p are not here: they move the list.
var queryKeys = []string{"ctrl+w", "ctrl+u", "ctrl+a", "ctrl+e", "alt+backspace"}

// edit feeds a key to the field of the section the cursor is in, and
// re-filters that section if its query changed.
func (m Model) edit(msg keyPress) (Model, tea.Cmd) {
	in := m.field()
	before := in.Value()
	next, cmd := in.Update(msg.input())
	*in = next
	if next.Value() != before {
		m.query(m.focus, next.Value())
	}
	return m, cmd
}

// fieldView is a section's query field. The field the cursor is in shows its
// cursor; the others are dim, so there is one place that looks typed into, and
// lit under the pointer, as a click moves the cursor there.
// A dim field is cut to the width the field has when it is typed into: a
// longer line wraps in the wide pane and moves every row under it off the
// line a click finds it on.
func (m Model) fieldView(in textinput.Model, f focus) string {
	if m.focus == f && m.screen == nil {
		return inputView(in)
	}
	text := in.Value()
	if text == "" {
		text = in.Placeholder
	}
	line := promptMark + text
	if in.Width() > 0 {
		line = ellipsis(line, lipgloss.Width(promptMark)+in.Width()+1)
	}
	style := m.theme.NameDim
	if m.over.is(hoverField, int(f)) {
		style = m.theme.OnHover(style)
	}
	return style.Render(line)
}
