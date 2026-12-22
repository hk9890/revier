package core

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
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
func ParseChord(s string) (Chord, error) {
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

	canon, err := canonicalKey(key)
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

// keysymName is the shape of every keysym name, lowercased.
var keysymName = regexp.MustCompile(`^[a-z0-9_]+$`)

// canonicalKey is the one spelling of a key. A key GNOME has no name for is
// refused here, so a project file that asks for one fails at load rather than
// installing an accelerator the desktop ignores.
func canonicalKey(key string) (string, error) {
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
	if !keysymName.MatchString(k) {
		return "", fmt.Errorf("%q is not a key the desktop has a name for", key)
	}
	return k, nil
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
// to what such a terminal sends, unless a target key or an action binds the
// press as it was made. The TUI binds no super chord, so the second return is false for
// one.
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

// terminalKey is a key bubbletea names that GNOME has no name of gnomeKey for:
// a function key above f24 included, the keys of a keyboard that plays media,
// and three of the keypad. A modifier and a lock key are left out, as no press of one alone
// reaches the TUI.
var terminalKey = regexp.MustCompile(`^(f[1-9][0-9]?|space|plus|minus|pause|scrolllock|begin|find|select|media[a-z]+|lowervol|raisevol|mute|mul|div|sep)$`)

// Readable reports whether the TUI can read a press of c's key: a character,
// or a key bubbletea has the same name for. Any other is a name only GNOME
// has, such as xf86tools.
func (c Chord) Readable() bool {
	key, _ := c.split()
	_, named := gnomeKey[key]
	return named || len([]rune(key)) == 1 || terminalKey.MatchString(key)
}

// Typed reports whether a terminal delivers the chord as text: one character,
// alone or with shift. Where a surface filters as you type, that is a filter
// character and cannot also be a command. + and - are such characters,
// though a chord spells them by name.
func (c Chord) Typed() bool {
	key, _ := strings.CutPrefix(string(c), "shift+")
	return key == "plus" || key == "minus" || !strings.Contains(key, "+") && len([]rune(key)) == 1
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
