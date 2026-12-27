package core_test

import (
	"strings"
	"testing"

	"github.com/hk9890/revier/internal/core"
)

// Every spelling of a chord that exists in this system has to reach the same
// canonical form, or "does revier hold this key" answers no for a key it
// holds.
func TestParseChordAcceptsEverySpelling(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want core.Chord
	}{
		{"ctrl-shift-u", "ctrl+shift+u"},
		{"ctrl+shift+u", "ctrl+shift+u"},
		{"<Shift><Control>u", "ctrl+shift+u"},
		{"<Control><Shift>u", "ctrl+shift+u"},
		{"<CONTROL><shift>U", "ctrl+shift+u"},
		{"<Primary>u", "ctrl+u"},
		{"<Primary><Shift>U", "ctrl+shift+u"},
		{"alt-space", "alt+space"},
		{"<Alt>space", "alt+space"},
		{"<Super>Return", "super+enter"},
		{"super-enter", "super+enter"},
		{"ctrl-esc", "ctrl+esc"},
		{"<Control>Escape", "ctrl+esc"},
		{"super-pgup", "super+pgup"},
		{"<Super>Page_Down", "super+pgdown"},
		{"alt-,", "alt+,"},
		{"<Alt>comma", "alt+,"},
		{"alt-comma", "alt+,"},
		{"<Alt>+", "alt+plus"},
		{"<Alt>-", "alt+minus"},
		{"ctrl-minus", "ctrl+minus"},
		{"ctrl++", "ctrl+plus"},
		{"alt+-", "alt+minus"},
		{"ctrl--", "ctrl+minus"},
		{"ctrl-shift-+", "ctrl+shift+plus"},
		{"<Mod4>q", "super+q"},
		{"<Alt>F4", "alt+f4"},
		{"f12", "f12"},
		{"ctrl-shift-f10", "ctrl+shift+f10"},
		{"kp_enter", "kp_enter"},
		{"xf86audioplay", "xf86audioplay"},
		{"<Super>AudioPlay", "super+xf86audioplay"},
		{"XF86_AudioPlay", "xf86audioplay"},
		{"alt-pgdown", "alt+pgdown"},
		{"alt-adiaeresis", "alt+adiaeresis"},
		{"alt-u20ac", "alt+u20ac"},
		{"alt-ue4", "alt+ue4"},
		{"<Super>0x5E", "super+0x5e"},
		{"  <Alt>space  ", "alt+space"},
	} {
		got, err := core.ParseChord(tc.in)
		if err != nil {
			t.Errorf("ParseChord(%q): %v", tc.in, err)
			continue
		}
		if got != tc.want {
			t.Errorf("ParseChord(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// A modifier revier does not know must not be dropped. Dropping it makes two
// different chords compare equal, which reports a key as held when it is not.
func TestParseChordRejectsWhatItCannotRead(t *testing.T) {
	for _, in := range []string{
		"", "   ", "<Hyper", "u<Alt>", "<Nonsense>u", "ctrl-", "ctrl+", "<Alt>",
		"alt-ä", "<Alt>a+b", "<Alt>page-up", "ctrl-shift-nope", "alt-spcae", "alt-pagedwn",
		"alt-u110000", "alt-u0000", "alt-ud800", "alt-0x", "alt-0xzz", "alt-0x0", "alt-0x9", "alt-0xffffffff", "xf86_nope",
	} {
		if got, err := core.ParseChord(in); err == nil {
			t.Errorf("ParseChord(%q) = %q, want an error", in, got)
		}
	}
}

// An unknown modifier names itself, so a typo in a project file is fixable
// without reading this source.
func TestUnknownModifierNamesItself(t *testing.T) {
	_, err := core.ParseChord("<Nonsense>u")
	if err == nil {
		t.Fatal("want an error")
	}
	if !strings.Contains(err.Error(), "Nonsense") {
		t.Errorf("error = %q, want it to name the modifier", err)
	}
}

// A misspelled key is named too: nothing else says why the key does nothing.
func TestAMisspelledKeyNamesItself(t *testing.T) {
	_, err := core.ParseChord("alt-spcae")
	if err == nil || !strings.Contains(err.Error(), `"spcae" is no key name`) {
		t.Errorf("error = %v, want it to name the word that is no key", err)
	}
}

// A terminal has key names of its own. One for a key the desktop has too is that
// key, so the two spellings compare equal; any other is taken by its shape.
func TestATerminalKeyIsNotHeldToTheDesktopsNames(t *testing.T) {
	for in, want := range map[string]core.Chord{
		"ctrl-shift-print_screen": "ctrl+shift+print", "media_play": "xf86audioplay",
		"ctrl+left_bracket": "ctrl+[", "pgdn": "pgdown", "alt+hyphen": "alt+minus", "media_play_pause": "media_play_pause",
		"0x1008ff81": "0x1008ff81", "<Alt>Page_Down": "alt+pgdown", "ctrl+,": "ctrl+,",
	} {
		if got, err := core.ParseTermChord(in); err != nil || got != want {
			t.Errorf("ParseTermChord(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"", "alt-ä", "hyperish+d", `ctrl+"`, "ctrl+quotedbl"} {
		if got, err := core.ParseTermChord(in); err == nil {
			t.Errorf("ParseTermChord(%q) = %q, want an error", in, got)
		}
	}
}

// GNOME's own spelling, back out. The key is a keysym name: "esc", "enter" and
// "," name no keysym, so mutter would refuse the accelerator and the key would
// do nothing.
func TestChordRendersTheWayGNOMEStoresIt(t *testing.T) {
	for _, tc := range []struct {
		in   core.Chord
		want string
	}{
		{"ctrl+shift+u", "<Shift><Control>u"},
		{"alt+space", "<Alt>space"},
		{"super+enter", "<Super>Return"},
		{"ctrl+esc", "<Control>Escape"},
		{"super+pgup", "<Super>Page_Up"},
		{"super+pgdown", "<Super>Page_Down"},
		{"alt+,", "<Alt>comma"},
		{"ctrl+.", "<Control>period"},
		{"alt+plus", "<Alt>plus"},
		{"alt+f4", "<Alt>F4"},
		{"ctrl+alt+delete", "<Control><Alt>Delete"},
		{"u", "u"},
	} {
		if got := tc.in.GNOME(); got != tc.want {
			t.Errorf("Chord(%q).GNOME() = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// The round trip is what the comparison relies on: whatever GNOME reports,
// rendered back, has to reach the same canonical chord again.
func TestRoundTrip(t *testing.T) {
	for _, in := range []string{
		"<Shift><Control>u", "<Alt>space", "<Super>Return", "<Alt>F4",
		"<Primary><Alt>Delete", "<Super>Page_Up", "<Alt>comma", "<Control>bracketleft",
		"alt-esc", "ctrl-.", "<Alt>+",
	} {
		first, err := core.ParseChord(in)
		if err != nil {
			t.Errorf("ParseChord(%q): %v", in, err)
			continue
		}
		again, err := core.ParseChord(first.GNOME())
		if err != nil {
			t.Errorf("ParseChord(%q.GNOME() = %q): %v", first, first.GNOME(), err)
			continue
		}
		if again != first {
			t.Errorf("%q: round trip %q -> %q -> %q", in, first, first.GNOME(), again)
		}
	}
}

// A terminal without key disambiguation has one byte for ctrl+o and
// ctrl+shift+o, and tab's byte for ctrl+i; one with it reports each chord as
// pressed. What it reports is the chord a surface in it can match on.
func TestTheChordATerminalReports(t *testing.T) {
	for _, tc := range []struct {
		in     core.Chord
		legacy core.Chord // a terminal without key disambiguation
	}{
		{"ctrl+shift+o", "ctrl+o"},
		{"ctrl+shift+z", "ctrl+z"},
		{"ctrl+alt+shift+o", "ctrl+alt+o"},
		{"ctrl+shift+i", "tab"},
		{"ctrl+i", "tab"},
		{"ctrl+m", "enter"},
		{"ctrl+alt+o", "ctrl+alt+o"},
		{"alt+shift+o", "alt+shift+o"},
		{"ctrl+shift+up", "ctrl+shift+up"},
		{"ctrl+o", "ctrl+o"},
	} {
		if got, ok := tc.in.Terminal(false); !ok || got != tc.legacy {
			t.Errorf("Chord(%q).Terminal(false) = %q, %v; want %q", tc.in, got, ok, tc.legacy)
		}
		if got, ok := tc.in.Terminal(true); !ok || got != tc.in {
			t.Errorf("Chord(%q).Terminal(true) = %q, %v; want it as pressed", tc.in, got, ok)
		}
	}
	for _, disambiguates := range []bool{false, true} {
		if got, ok := core.Chord("super+o").Terminal(disambiguates); ok {
			t.Errorf("Chord(super+o).Terminal(%v) = %q; want the TUI to bind no super chord", disambiguates, got)
		}
	}
}

// Typed text is one character, alone or shifted: what a filter takes. + and
// - are characters too, though a chord spells them by name.
func TestTypedChords(t *testing.T) {
	for c, want := range map[core.Chord]bool{
		"o": true, "shift+o": true, "ctrl+o": false, "alt+o": false, "f5": false, "shift+f5": false,
		"plus": true, "minus": true, "shift+plus": true, "ctrl+plus": false, "alt+minus": false,
	} {
		if got := c.Typed(); got != want {
			t.Errorf("Chord(%q).Typed() = %v, want %v", c, got, want)
		}
	}
}

// A chord takes a plain key where no ctrl, alt or super is held, under every name
// the key has, but not on the keys that are there for shortcuts.
func TestAChordThatTakesAPlainKey(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want bool
	}{
		{"x", true}, {"shift+x", true}, {"1", true}, {",", true}, {"plus", true}, {"shift-minus", true},
		{"space", true}, {"enter", true}, {"Return", true}, {"esc", true}, {"tab", true}, {"shift+tab", true},
		{"backspace", true}, {"delete", true}, {"insert", true}, {"up", true}, {"down", true}, {"left", true},
		{"right", true}, {"home", true}, {"end", true}, {"pgup", true}, {"pgdown", true},
		{"next", true}, {"adiaeresis", true}, {"u78", true}, {"kp_enter", true},
		{"alt+space", false}, {"super+x", false}, {"ctrl+enter", false}, {"ctrl+shift+x", false},
		{"f12", false}, {"shift+f12", false}, {"f25", false}, {"menu", false}, {"print", false}, {"pause", false}, {"scroll_lock", false}, {"xf86audioplay", false},
	} {
		c, err := core.ParseChord(tc.in)
		if err != nil {
			t.Fatalf("ParseChord(%q): %v", tc.in, err)
		}
		if got := c.TakesPlainKey(); got != tc.want {
			t.Errorf("%q takes a plain key: %v, want %v", tc.in, got, tc.want)
		}
	}
}
