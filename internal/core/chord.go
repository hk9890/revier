package core

import (
	_ "embed"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

// One chord already has three spellings in this repository:
//
//	ctrl-shift-u        a target's key in a project file
//	ctrl+shift+u        what bubbletea reports
//	<Shift><Control>u   what GNOME stores
//
// Comparing them is the whole of "does revier hold this key", so there is one
// canonical form and a parser that accepts every spelling. Canonical is
// bubbletea's separator with one fixed modifier order, because the TUI prints
// it and a user reading `revier setup status` should see the same text the
// footer shows.
type Chord string

// modifiers, in the order a canonical chord lists them.
var modOrder = []string{"ctrl", "alt", "shift", "super"}

// modAlias maps every spelling of a modifier revier accepts to the canonical
// one. GNOME writes <Primary> for control in newer settings and <Control> in
// older ones, and both appear in the same dconf tree.
var modAlias = map[string]string{
	"ctrl": "ctrl", "control": "ctrl", "primary": "ctrl",
	"alt": "alt", "mod1": "alt",
	"shift": "shift",
	"super": "super", "mod4": "super", "meta": "super", "hyper": "super",
}

// gnomeMod is how GNOME spells each canonical modifier.
var gnomeMod = map[string]string{
	"ctrl": "<Control>", "alt": "<Alt>", "shift": "<Shift>", "super": "<Super>",
}

// gnomeKey is how GNOME spells the canonical keys whose name is not a keysym.
// bubbletea says "esc" and "enter", and no keysym has either name, so mutter
// would refuse the accelerator and the key would do nothing while the report
// said it was revier's.
var gnomeKey = map[string]string{
	"enter": "Return", "esc": "Escape", "tab": "Tab",
	"backspace": "BackSpace", "delete": "Delete", "insert": "Insert",
	"up": "Up", "down": "Down", "left": "Left", "right": "Right",
	"home": "Home", "end": "End", "pgup": "Page_Up", "pgdown": "Page_Down",
	"menu": "Menu", "print": "Print",
}

// keyAlias is every other spelling of a canonical key: the keysym names GNOME
// stores, lowercased, and the ones a project file may use instead.
var keyAlias = map[string]string{
	"printscreen": "print", // bubbletea's name
	"return":      "enter", "escape": "esc",
	"page_up": "pgup", "pageup": "pgup", "page_down": "pgdown", "pagedown": "pgdown",
}

// punctKeysym names the punctuation keys. A key is a character in a project
// file and in bubbletea, and a keysym name in GNOME, which reads "," as no key
// at all. + and - are canonically their names, because both already separate
// the parts of a chord.
var punctKeysym = map[string]string{
	",": "comma", ".": "period", "/": "slash", ";": "semicolon", ":": "colon",
	"'": "apostrophe", `"`: "quotedbl", "`": "grave", "~": "asciitilde",
	"[": "bracketleft", "]": "bracketright", "{": "braceleft", "}": "braceright",
	"(": "parenleft", ")": "parenright", `\`: "backslash", "|": "bar",
	"=": "equal", "_": "underscore", "!": "exclam", "?": "question",
	"@": "at", "#": "numbersign", "$": "dollar", "%": "percent",
	"^": "asciicircum", "&": "ampersand", "*": "asterisk",
	"+": "plus", "-": "minus",
}

// punctChar is punctKeysym the other way, for reading GNOME's spelling.
var punctChar = func() map[string]string {
	out := map[string]string{}
	for char, name := range punctKeysym {
		if char != "+" && char != "-" {
			out[name] = char
		}
	}
	return out
}()

var fnKey = regexp.MustCompile(`^f([1-9]|1[0-9]|2[0-4])$`)

// ParseChord accepts any of the three spellings and returns the canonical one.
//
// It is deliberately strict about modifiers: an unknown one is an error naming
// it, because silently dropping a modifier would make two different chords
// compare equal and report a key as held when it is not.
func ParseChord(s string) (Chord, error) { return parseChord(s, named) }

// keyShape is the shape of a key's name, on the desktop and in a terminal.
var keyShape = regexp.MustCompile(`^[a-z0-9_]+$`)

// termKeyAlias is a terminal's own name for a key the desktop has too: kitty's,
// lowercased. "multiply" and "hyphen" name another character on the desktop.
var termKeyAlias = map[string]string{
	"pgdn": "pgdown", "arrowup": "up", "arrowdown": "down", "arrowleft": "left", "arrowright": "right",
	"del": "delete", "spc": "space", "print_screen": "print", "kp_plus": "kp_add", "kp_minus": "kp_subtract",
	"left_bracket": "[", "right_bracket": "]", "tilde": "~", "dot": ".", "hyphen": "minus",
	"star": "*", "multiply": "*", "pipe": "|", "grave_accent": "`",
	"media_play": "xf86audioplay", "media_pause": "xf86audiopause", "media_stop": "xf86audiostop",
	"media_fast_forward": "xf86audioforward", "media_rewind": "xf86audiorewind", "media_record": "xf86audiorecord",
	"media_track_next": "xf86audionext", "media_track_previous": "xf86audioprev",
	"lower_volume": "xf86audiolowervolume", "raise_volume": "xf86audioraisevolume", "mute_volume": "xf86audiomute",
}

// ParseTermChord is ParseChord for a key of a terminal, which has key names of
// its own: one for a key the desktop has too gives that key, and any other is
// taken by its shape, for the terminal to judge. A key on the double quote is
// refused: kitty reads the character as the start of a quoted word where a map
// has a condition, and the name quotedbl as a key few keyboard layouts have.
func ParseTermChord(s string) (Chord, error) {
	c, err := parseChord(s, keyShape.MatchString)
	if err != nil {
		return "", err
	}
	key, held := c.split()
	if key == `"` {
		return "", fmt.Errorf("key %q: a terminal key cannot be on the double quote", s)
	}
	if own, ok := termKeyAlias[key]; ok {
		return joinChord(held, own), nil
	}
	return c, nil
}

func parseChord(s string, known func(key string) bool) (Chord, error) {
	raw := strings.TrimSpace(s)
	if raw == "" {
		return "", errors.New("empty key")
	}

	var mods []string
	var key string
	if strings.HasPrefix(raw, "<") {
		var err error
		if mods, key, err = splitAngle(raw); err != nil {
			return "", err
		}
	} else {
		if strings.ContainsAny(raw, "<>") {
			return "", fmt.Errorf("key %q: a modifier must come before the key", s)
		}
		// bubbletea names a press of + or - with a modifier by the character:
		// "ctrl++", "alt+-". A + or - after a separator is that key, and not
		// a separator with nothing after it.
		head, literal := raw, ""
		if n := len(raw); n >= 2 && strings.ContainsRune("+-", rune(raw[n-1])) && strings.ContainsRune("+-", rune(raw[n-2])) {
			head, literal = raw[:n-1], raw[n-1:]
		}
		// Split rather than FieldsFunc: FieldsFunc drops empty fields, so
		// "ctrl-" would read as the key "ctrl" instead of a chord with a
		// missing key.
		parts := strings.Split(strings.ReplaceAll(head, "-", "+"), "+")
		if literal != "" {
			parts[len(parts)-1] = literal
		}
		for _, p := range parts {
			if p == "" {
				return "", fmt.Errorf("key %q has an empty part", s)
			}
		}
		mods, key = parts[:len(parts)-1], parts[len(parts)-1]
	}

	if key == "" {
		return "", fmt.Errorf("key %q has modifiers but no key", s)
	}
	seen := map[string]bool{}
	for _, m := range mods {
		canon, ok := modAlias[strings.ToLower(m)]
		if !ok {
			return "", fmt.Errorf("key %q: unknown modifier %q", s, m)
		}
		seen[canon] = true
	}

	canon, err := canonicalKey(key, known)
	if err != nil {
		return "", fmt.Errorf("key %q: %w", s, err)
	}
	return joinChord(seen, canon), nil
}

// joinChord is the chord of key with the held modifiers, in modOrder.
func joinChord(held map[string]bool, key string) Chord {
	var out []string
	for _, m := range modOrder {
		if held[m] {
			out = append(out, m)
		}
	}
	return Chord(strings.Join(append(out, key), "+"))
}

// split is the key of c and the modifiers it holds.
func (c Chord) split() (key string, held map[string]bool) {
	// Split never returns nothing, so the last field is always the key.
	parts := strings.Split(string(c), "+")
	held = map[string]bool{}
	for _, m := range parts[:len(parts)-1] {
		held[m] = true
	}
	return parts[len(parts)-1], held
}

// keysymNames is every keysym name libxkbcommon 1.13 reads, lowercased, one a
// line. GNOME reads a key with that library, in any case.
//
//go:embed keysyms.txt
var keysymNames string

var keysyms = sync.OnceValue(func() map[string]bool {
	out := map[string]bool{}
	for name := range strings.Lines(keysymNames) {
		out[strings.TrimSpace(name)] = true
	}
	return out
})

// The key codes a desktop on Linux gives its keys: the kernel's, 0 to 0x2ff,
// each 8 more.
const minKeycode, maxKeycode = 0x8, 0x307

// numbered reports whether k is a key by its number, as GNOME reads one: u and
// the code point of a character, or 0x and a key code of two digits or more.
func numbered(k string) bool {
	if code, ok := strings.CutPrefix(k, "0x"); ok {
		n, err := strconv.ParseUint(code, 16, 32)
		return err == nil && len(code) >= 2 && n >= minKeycode && n <= maxKeycode
	}
	point, ok := strings.CutPrefix(k, "u")
	n, err := strconv.ParseUint(point, 16, 32)
	return ok && err == nil && n <= unicode.MaxRune && utf8.ValidRune(rune(n)) && !unicode.IsControl(rune(n))
}

// named reports whether GNOME has a name for the key k, as canonicalKey
// lowercased it.
func named(k string) bool { return gnomeKey[k] != "" || keysyms()[k] || numbered(k) }

// canonicalKey is the one spelling of a key. A key that is not known is refused
// here, so a project file that asks for one fails at load rather than
// installing an accelerator the desktop ignores.
func canonicalKey(key string, known func(key string) bool) (string, error) {
	if name, ok := punctKeysym[key]; ok {
		if key == "+" || key == "-" {
			return name, nil
		}
		return key, nil
	}
	k := strings.ToLower(key)
	if c, ok := punctChar[k]; ok {
		return c, nil
	}
	if c, ok := keyAlias[k]; ok {
		return c, nil
	}
	if known(k) {
		return k, nil
	}
	// GNOME reads a media key without its XF86 too, and with a line after it.
	if media := "xf86" + strings.TrimPrefix(k, "xf86_"); known(media) {
		return media, nil
	}
	return "", fmt.Errorf("%q is no key name", key)
}

// splitAngle reads the <Modifier> prefixes off a GNOME accelerator.
func splitAngle(raw string) (mods []string, key string, err error) {
	rest := raw
	for strings.HasPrefix(rest, "<") {
		end := strings.Index(rest, ">")
		if end < 0 {
			return nil, "", fmt.Errorf("key %q: unclosed modifier", raw)
		}
		mods = append(mods, rest[1:end])
		rest = rest[end+1:]
	}
	if strings.ContainsAny(rest, "<>") {
		return nil, "", fmt.Errorf("key %q: modifier after the key", raw)
	}
	return mods, rest, nil
}

// GNOME renders the chord the way GNOME stores it. The modifier order is
// GTK's own - shift, control, alt, super - so a chord revier writes reads back
// identical to one the settings UI wrote.
//
// This is the half `setup install` writes with; reading goes the other way,
// through ParseChord. A conversion proved in one direction only is a
// conversion nobody has checked, which is why both are tested.
func (c Chord) GNOME() string {
	key, held := c.split()
	var out strings.Builder
	for _, m := range []string{"shift", "ctrl", "alt", "super"} {
		if held[m] {
			out.WriteString(gnomeMod[m])
		}
	}
	out.WriteString(gnomeKeyName(key))
	return out.String()
}

// Terminal is the chord a press of c reaches the TUI as, which is not always
// c. A terminal that reports key disambiguation delivers c as pressed. One
// without it sends ctrl+shift+<letter> as the byte of ctrl+<letter>, and
// ctrl+i and ctrl+m as the bytes of tab and enter. The TUI folds every press
// to what such a terminal sends, unless a target key binds the press as it was
// made. The TUI binds no super chord, so the second return is false for one.
func (c Chord) Terminal(disambiguates bool) (Chord, bool) {
	key, held := c.split()
	if held["super"] {
		return "", false
	}
	if disambiguates {
		return c, true
	}
	if held["ctrl"] && len(key) == 1 && key >= "a" && key <= "z" {
		delete(held, "shift")
		switch key {
		case "i":
			delete(held, "ctrl")
			key = "tab"
		case "m":
			delete(held, "ctrl")
			key = "enter"
		}
	}
	return joinChord(held, key), true
}

// Typed reports whether a terminal delivers the chord as text: one character,
// alone or with shift. Where a surface filters as you type, that is a filter
// character and cannot also be a command. + and - are such characters,
// though a chord spells them by name.
func (c Chord) Typed() bool {
	key, _ := strings.CutPrefix(string(c), "shift+")
	return key == "plus" || key == "minus" || !strings.Contains(key, "+") && len([]rune(key)) == 1
}

// TakesPlainKey reports whether a desktop shortcut on the chord would take a key
// that every program reads: a character, or a key that edits text or moves in it,
// held with no modifier but shift. Function, media and other keys are none.
func (c Chord) TakesPlainKey() bool {
	key, held := c.split()
	if held["ctrl"] || held["alt"] || held["super"] {
		return false
	}
	switch key {
	case "space", "enter", "esc", "tab", "backspace", "delete", "insert", "up", "down", "left", "right", "home", "end", "pgup", "pgdown":
		return true
	}
	return c.Typed()
}

func gnomeKeyName(key string) string {
	if g, ok := gnomeKey[key]; ok {
		return g
	}
	if g, ok := punctKeysym[key]; ok {
		return g
	}
	if fnKey.MatchString(key) {
		return strings.ToUpper(key)
	}
	return key
}
