package tui

import (
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/theme"
	"github.com/hk9890/revier/pkg/revier"
)

// The help screen runs with no root model: it lists the keys of the
// configuration it stands over, a scroll key and the wheel move it, and the
// key that opened it closes it. No press on it takes the footer's error.
func TestTheHelpScreenReadsTheSurfaceWithNoRootModel(t *testing.T) {
	th := theme.Default()
	sf := surface{
		theme: th, spun: th, keys: newKeyMap(), list: 100, page: 10, offset: 7,
		tkeys: map[core.Chord]revier.TargetName{"ctrl+g": "pulls"},
		popup: true, ui: config.UI{TriggerKey: "super+r"}, err: errors.New("boom"),
	}
	b := helpScreen{}.body(sf)
	text := ansi.Strip(b.text)
	for _, want := range []string{"go to pulls", "super+r", "hide the popup"} {
		if !strings.Contains(text, want) {
			t.Errorf("the screen does not say %q", want)
		}
	}
	if b.offset != sf.offset {
		t.Errorf("offset = %d, want the reader's, %d", b.offset, sf.offset)
	}

	for name, c := range map[string]struct {
		press tea.KeyPressMsg
		want  outcome
	}{
		"down":   {tea.KeyPressMsg{Code: tea.KeyDown}, outcome{err: sf.err, scroll: 1}},
		"pgdown": {tea.KeyPressMsg{Code: tea.KeyPgDown}, outcome{err: sf.err, scroll: sf.page}},
		"home":   {tea.KeyPressMsg{Code: tea.KeyHome}, outcome{err: sf.err, scroll: -allRows}},
		"letter": {tea.KeyPressMsg{Code: 'x', Text: "x"}, outcome{err: sf.err}},
		"esc":    {tea.KeyPressMsg{Code: tea.KeyEscape}, outcome{err: sf.err, then: goes{layout: true}}},
		"alt+h":  {tea.KeyPressMsg{Code: 'h', Mod: tea.ModAlt}, outcome{err: sf.err, then: goes{layout: true}}},
	} {
		if res, _ := (helpScreen{}).key(sf, pressedKey(c.press)); res != c.want {
			t.Errorf("%s = %+v, want %+v", name, res, c.want)
		}
	}
	if res, _ := (helpScreen{}).mouse(sf, pointing{wheel: -1}); res != (outcome{err: sf.err, scroll: -1}) {
		t.Errorf("wheel up = %+v, want a line back", res)
	}

	if keys := (helpScreen{}).help(sf); keys[0].Help().Key != "esc" {
		t.Errorf("footer starts with %q, want no scroll key on a screen that fits", keys[0].Help().Key)
	}
	sf.scrolls = true
	if keys := (helpScreen{}).help(sf); keys[0].Help().Desc != "scroll" {
		t.Errorf("footer starts with %q, want the scroll keys", keys[0].Help().Desc)
	}
}
