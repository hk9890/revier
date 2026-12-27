package tui

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/theme"
	"github.com/hk9890/revier/pkg/revier"
)

// tagSurface is what a screen reads of a surface over three projects with a
// type each, two of them work, with an error in its footer.
func tagSurface() surface {
	th := theme.Default()
	sf := surface{theme: th, spun: th, keys: newKeyMap(), list: 100, page: 20, room: 20, err: errors.New("boom")}
	for name, kind := range map[revier.ProjectName]string{"alpha": "work", "beta": "work", "gamma": "private"} {
		sf.views = append(sf.views, revier.ProjectView{Project: revier.Project{Name: name, Tags: map[string]string{"type": kind}}})
	}
	return sf
}

// The number of a value has one colour in every row: a value that no project has
// dims its name alone, and does not draw the eye to its 0.
func TestTheNumberOfAValueHasOneColour(t *testing.T) {
	sf := tagSurface()
	fs := newFilterScreen(sf.theme)
	some := fs.valueLine(sf, tagValueRow{key: "type", value: "work"}, 1, false, false, 12, 40)
	none := fs.valueLine(sf, tagValueRow{key: "type", value: "work"}, 0, false, false, 12, 40)
	number := func(n int) string { return sf.theme.Count.Render(fmt.Sprintf("%4d", n)) }
	if !strings.Contains(some, number(1)) || !strings.Contains(none, number(0)) {
		t.Errorf("rows = %q and %q, want both numbers in one colour", some, none)
	}
	if name := sf.theme.NameDim.Render(pad("work", 12)); !strings.Contains(none, name) || strings.Contains(some, name) {
		t.Errorf("rows = %q and %q, want the name dim where no project has the value", some, none)
	}
}

// The filter screen runs with no root model: a value chosen narrows the
// count, and Enter and the save key ask the surface for the filter it shows.
func TestTheFilterScreenAsksForItsFilterWithNoRootModel(t *testing.T) {
	sf := tagSurface()
	enter := pressedKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	fs := newFilterScreen(sf.theme)
	if got := fs.header(sf).count; got != "3 of 3 projects" {
		t.Errorf("count = %q, want every project under no filter", got)
	}
	if res, _ := fs.key(sf, pressedKey(tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})); res != (outcome{}) {
		t.Errorf("space = %+v, want nothing asked and the footer's error gone", res)
	}
	if got := fs.header(sf).count; got != "2 of 3 projects" {
		t.Errorf("count = %q, want the two with the most used value", got)
	}
	if text := ansi.Strip(fs.body(sf).text); !strings.Contains(text, " type=work ") || !strings.Contains(text, "[x] work") {
		t.Errorf("body = %q, want the expression and the value chosen", text)
	}

	for _, save := range []bool{false, true} {
		press := enter
		if save {
			press = pressedKey(tea.KeyPressMsg{Code: 's', Mod: tea.ModAlt})
		}
		res, _ := fs.key(sf, press)
		if c, ok := res.then.(filterChosen); !ok || c.text != "type=work" || c.filter.String() != "type=work" || c.save != save {
			t.Errorf("result = %+v, want the filter type=work with save %v", res, save)
		}
	}
	if res, _ := fs.key(sf, pressedKey(tea.KeyPressMsg{Code: tea.KeyEscape})); res.then != (goes{layout: true}) {
		t.Errorf("result = %+v, want Esc back on the surface, sized again", res)
	}

	// An expression that does not parse asks for nothing: the screen stays,
	// and the footer says why.
	fs.edit()
	fs.text.SetValue("type=work and (")
	var parse *core.FilterError
	if res, _ := fs.key(sf, enter); res.then != nil || !errors.As(res.err, &parse) || !fs.editing {
		t.Errorf("result = %+v, want the expression refused and still typed", res)
	}
}

// The pointer on the filter screen: a click chooses the row it lands on and
// leaves the footer's error, the edit button takes the error, and the wheel
// scrolls the values and leaves the cursor.
func TestThePointerOnTheFilterScreenWithNoRootModel(t *testing.T) {
	sf := tagSurface()
	fs := newFilterScreen(sf.theme)
	at := func(text string) hovered {
		t.Helper()
		for i, l := range strings.Split(ansi.Strip(fs.body(sf).text), "\n") {
			if before, _, ok := strings.Cut(l, text); ok {
				return fs.shape().at(ansi.StringWidth(before), i)
			}
		}
		t.Fatalf("no line of the body holds %q", text)
		return hovered{}
	}

	over := at("private")
	if over != (hovered{kind: hoverTagRow, index: 1}) {
		t.Fatalf("over = %+v, want the second value", over)
	}
	if res, _ := fs.mouse(sf, pointing{over: over}); res != (outcome{err: sf.err}) {
		t.Errorf("result = %+v, want the click to leave the footer's error", res)
	}
	if got := fs.expression(); got != "type=private" {
		t.Errorf("expression = %q, want the value clicked", got)
	}

	sf.room = 5
	fs.body(sf)
	if res, _ := fs.mouse(sf, pointing{wheel: 1}); res != (outcome{err: sf.err}) || fs.top != 1 || fs.row != 1 {
		t.Errorf("result = %+v, top = %d, row = %d, want the values a row on under the same cursor", res, fs.top, fs.row)
	}

	if res, cmd := fs.mouse(sf, pointing{over: at("edit")}); res != (outcome{}) || cmd == nil || !fs.editing {
		t.Errorf("result = %+v, want the expression typed and the error gone", res)
	}
}
