package theme

import (
	"image/color"
	"math"
	"reflect"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	catppuccin "github.com/catppuccin/go"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"
	"github.com/lucasb-eyer/go-colorful"
)

// The indices are the ones termenv chose, which revier drew with before it
// rendered through lipgloss v2, such as dim text in bright blue in 16 colours.
// The colours chosen apart from termenv's (In) are pinned with them.
func TestA256Or16ColourTerminalGetsTheIndexRevierAlwaysDrew(t *testing.T) {
	type pair struct{ c256, c16 int }
	const none = -1
	roles := []struct {
		name string
		of   func(Theme) color.Color
	}{
		{"Path", func(th Theme) color.Color { return th.Path.GetForeground() }},
		{"NameDim", func(th Theme) color.Color { return th.NameDim.GetForeground() }},
		{"Hover", func(th Theme) color.Color { return th.Hover.GetBackground() }},
		{"Cursor", func(th Theme) color.Color { return th.Cursor.GetBackground() }},
		{"ProjectName", func(th Theme) color.Color { return th.ProjectName.GetForeground() }},
		{"Accent", func(th Theme) color.Color { return th.Accent.GetForeground() }},
		{"Attention", func(th Theme) color.Color { return th.Attention.GetForeground() }},
		{"PathMissing", func(th Theme) color.Color { return th.PathMissing.GetForeground() }},
		{"Idle", func(th Theme) color.Color { return th.Idle.GetForeground() }},
		{"Meta", func(th Theme) color.Color { return th.Meta.GetForeground() }},
	}
	for flavour, want := range map[string][]pair{
		"catppuccin-mocha":     {{103, 12}, {146, 12}, {236, none}, {237, 8}, {189, 13}, {183, 13}, {211, 9}, {223, 11}, {117, 14}, {146, 12}},
		"catppuccin-macchiato": {{103, 12}, {146, 12}, {237, none}, {238, 8}, {189, 13}, {183, 13}, {210, 9}, {223, 11}, {116, 14}, {146, 12}},
		"catppuccin-frappe":    {{103, 12}, {146, 12}, {238, none}, {239, 8}, {189, 13}, {182, 13}, {174, 9}, {186, 11}, {116, 14}, {146, 12}},
		"catppuccin-latte":     {{60, 12}, {60, 12}, {254, none}, {188, none}, {59, 8}, {99, 12}, {161, 9}, {95, 3}, {67, 6}, {60, 12}},
	} {
		th, err := Lookup(flavour, DefaultGlyphs)
		if err != nil {
			t.Fatal(err)
		}
		in256, in16 := th.In(colorprofile.ANSI256), th.In(colorprofile.ANSI)
		for i, role := range roles {
			if got := role.of(in256); got != ansi.IndexedColor(want[i].c256) {
				t.Errorf("%s %s in 256 colours = %v, want index %d", flavour, role.name, got, want[i].c256)
			}
			var want16 color.Color = lipgloss.NoColor{}
			if want[i].c16 != none {
				want16 = ansi.BasicColor(want[i].c16)
			}
			if got := role.of(in16); got != want16 {
				t.Errorf("%s %s in 16 colours = %v, want %v", flavour, role.name, got, want16)
			}
		}
		if got := th.In(colorprofile.TrueColor).Hover.GetBackground(); got != th.Hover.GetBackground() {
			t.Errorf("%s hover in true colour = %v, want the hex colour %v", flavour, got, th.Hover.GetBackground())
		}
	}
}

// Red is the colour of what needs the user, in every flavour and any number
// of colours: never a grey, nor the colour of a name, a warning or a match.
func TestAttentionIsRedInEveryProfile(t *testing.T) {
	for _, name := range Themes() {
		th, err := Lookup(name, DefaultGlyphs)
		if err != nil {
			t.Fatal(err)
		}
		in256, in16 := th.In(colorprofile.ANSI256), th.In(colorprofile.ANSI)
		for role, of := range map[string]func(Theme) lipgloss.Style{
			"Attention": func(th Theme) lipgloss.Style { return th.Attention },
			"Expiring":  func(th Theme) lipgloss.Style { return th.Expiring },
		} {
			if got := of(in16).GetForeground(); got != ansi.BrightRed {
				t.Errorf("%s %s in 16 colours = %v, want bright red", name, role, got)
			}
			if got, ok := of(in256).GetForeground().(ansi.IndexedColor); !ok || got < 16 || got > 231 {
				t.Errorf("%s %s in 256 colours = %v, want a colour of the cube", name, role, got)
			}
			for _, in := range []Theme{in256, in16} {
				for other, s := range map[string]lipgloss.Style{"ProjectName": in.ProjectName, "Warning": in.Warning, "PathMissing": in.PathMissing, "Match": in.Match} {
					if sameColor(of(in).GetForeground(), s.GetForeground()) {
						t.Errorf("%s: %s is the %s colour %v", name, role, other, s.GetForeground())
					}
				}
			}
		}
	}
}

func TestDefaultsResolve(t *testing.T) {
	th := Default()
	if th.Name != DefaultTheme {
		t.Fatalf("default theme = %q, want %q", th.Name, DefaultTheme)
	}
	if th.Glyphs != glyphSets[DefaultGlyphs] {
		t.Fatalf("default glyphs = %+v, want %+v", th.Glyphs, glyphSets[DefaultGlyphs])
	}
}

func TestEmptyNamesMeanTheDefault(t *testing.T) {
	th, err := Lookup("", "")
	if err != nil {
		t.Fatalf("Lookup(\"\", \"\"): %v", err)
	}
	if th.Name != DefaultTheme || th.Glyphs != glyphSets[DefaultGlyphs] {
		t.Fatalf("empty names resolved to %q/%+v", th.Name, th.Glyphs)
	}
}

func TestUnknownNameListsTheValidOnes(t *testing.T) {
	for _, tc := range []struct {
		name, glyphs, wantKind, wantValid string
	}{
		{"dracula", "unicode", "theme", "catppuccin-mocha"},
		{"catppuccin-mocha", "emoji", "glyph set", "unicode"},
	} {
		_, err := Lookup(tc.name, tc.glyphs)
		if err == nil {
			t.Fatalf("Lookup(%q, %q) = no error", tc.name, tc.glyphs)
		}
		msg := err.Error()
		if !strings.Contains(msg, tc.wantKind) || !strings.Contains(msg, tc.wantValid) {
			t.Fatalf("Lookup(%q, %q) error = %q, want it to name the kind and a valid name",
				tc.name, tc.glyphs, msg)
		}
	}
}

// Every flavour must fill every role. A zero style renders unstyled text,
// which is invisible against nothing and silently different from the rest.
func TestEveryRoleIsSetInEveryFlavour(t *testing.T) {
	for _, name := range Themes() {
		th, err := Lookup(name, DefaultGlyphs)
		if err != nil {
			t.Fatalf("Lookup(%q): %v", name, err)
		}
		v := reflect.ValueOf(th)
		for i := range v.NumField() {
			f := v.Type().Field(i)
			if !f.IsExported() {
				continue
			}
			style, ok := v.Field(i).Interface().(lipgloss.Style)
			if !ok {
				continue
			}
			if backgroundOnly[f.Name] {
				if _, unset := style.GetBackground().(lipgloss.NoColor); unset {
					t.Errorf("%s: role %s has no background", name, f.Name)
				}
				continue
			}
			if _, unset := style.GetForeground().(lipgloss.NoColor); unset {
				t.Errorf("%s: role %s has no foreground", name, f.Name)
			}
		}
	}
}

// backgroundOnly are the roles that lend a background to text styled by
// another role and never render text themselves.
var backgroundOnly = map[string]bool{"Hover": true}

// optional are the glyphs a set may leave out: the folder column, which a set
// draws for both states or not at all, and the pane's kind column, likewise.
var optional = map[string]bool{"Folder": true, "NoFolder": true, "Remote": true, "Builtin": true, "Window": true, "Container": true}

// The comment on Glyphs promises one cell each. A two-cell glyph in a row
// built from padded columns moves every column after it.
func TestEveryGlyphIsOneCell(t *testing.T) {
	for setName, g := range glyphSets {
		v := reflect.ValueOf(g)
		for i := range v.NumField() {
			name, glyph := v.Type().Field(i).Name, v.Field(i).String()
			if glyph == "" && optional[name] {
				continue
			}
			if w := lipgloss.Width(glyph); w != 1 {
				t.Errorf("%s glyph %s = %q, width %d, want 1", setName, name, glyph, w)
			}
		}
	}
}

// A spinner frame stands where the working glyph does, so it is one cell too.
func TestEverySetSpinsInOneCell(t *testing.T) {
	for setName := range glyphSets {
		if len(spinners[setName]) < 2 {
			t.Errorf("%s glyph set has no spinner", setName)
			continue
		}
		// The header's still glyph is the icon the rows animate.
		if first := spinners[setName][0]; glyphSets[setName].Working != first {
			t.Errorf("%s working glyph = %q, want the spinner's first frame %q", setName, glyphSets[setName].Working, first)
		}
		for _, frame := range spinners[setName] {
			if w := lipgloss.Width(frame); w != 1 {
				t.Errorf("%s spinner frame %q, width %d, want 1", setName, frame, w)
			}
		}
	}
}

func TestAGlyphSetDrawsEachColumnWhole(t *testing.T) {
	for setName, g := range glyphSets {
		if (g.Folder == "") != (g.NoFolder == "") || (g.Folder == "") != (g.Remote == "") || (g.Folder == "") != (g.Builtin == "") {
			t.Errorf("%s glyph set draws one folder state and not the others", setName)
		}
		if (g.Window == "") != (g.Container == "") {
			t.Errorf("%s glyph set draws one target kind and not the other", setName)
		}
	}
}

// On the selected row a dim grey goes up its flavour's ladder, so the row
// being read is not the hardest to read; a colour that is not dim keeps its
// own. It holds in every profile a terminal can have. A dim name that already
// is the grey right under the text, as in 256 colours, has no step to go.
func TestTheSelectedRowLiftsADimGrey(t *testing.T) {
	for _, name := range Themes() {
		th, err := Lookup(name, DefaultGlyphs)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range []colorprofile.Profile{colorprofile.TrueColor, colorprofile.ANSI256, colorprofile.ANSI} {
			in := th.In(p)
			if in.Cursor.GetReverse() {
				continue // no text there has a colour (TestLattesSelectedRowReadsIn16Colours)
			}
			// In 16 colours a grey and its lift can be one colour, but no
			// text on the band is drawn in the band's own colour.
			for role, s := range map[string]lipgloss.Style{
				"Path": in.Path, "NameDim": in.NameDim, "Count": in.Count, "Help": in.Help,
				"Label": in.Label, "Open": in.Open, "Meta": in.Meta, "ProjectName": in.ProjectName,
			} {
				if got := in.OnSelection(s).GetForeground(); sameColor(got, in.Cursor.GetBackground()) {
					t.Errorf("%s in %v: %s on the selection is the band's colour %v", name, p, role, got)
				}
			}
			if p == colorprofile.ANSI {
				continue
			}
			underText := inProfile(flavors[name].Subtext1().Hex, p)
			for role, s := range map[string]lipgloss.Style{"Path": in.Path, "NameDim": in.NameDim} {
				if role == "NameDim" && sameColor(s.GetForeground(), underText) {
					continue
				}
				if got := in.OnSelection(s).GetForeground(); sameColor(got, s.GetForeground()) {
					t.Errorf("%s in %v: %s on the selection keeps its colour %v", name, p, role, got)
				}
			}
			for role, s := range map[string]lipgloss.Style{"ProjectName": in.ProjectName, "Attention": in.Attention} {
				if got := in.OnSelection(s).GetForeground(); !sameColor(got, s.GetForeground()) {
					t.Errorf("%s in %v: %s on the selection = %v, want its own colour", name, p, role, got)
				}
			}
		}
	}
}

// Colour is for agent state: an open project's mark is not the colour of an
// agent in a turn, and no grey of the ladder is a state's colour, in any
// profile. On the selected row a state keeps its colour too, except where the
// row is in reverse video.
func TestOnlyAnAgentStateIsColoured(t *testing.T) {
	for _, name := range Themes() {
		th, err := Lookup(name, DefaultGlyphs)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range []colorprofile.Profile{colorprofile.TrueColor, colorprofile.ANSI256, colorprofile.ANSI} {
			in := th.In(p)
			states := []lipgloss.Style{in.Working, in.Done, in.Idle, in.Attention}
			for role, s := range map[string]lipgloss.Style{"Open": in.Open, "Meta": in.Meta, "Label": in.Label, "Path": in.Path} {
				for _, state := range states {
					if sameColor(s.GetForeground(), state.GetForeground()) {
						t.Errorf("%s in %v: %s is an agent state's colour %v", name, p, role, s.GetForeground())
					}
				}
			}
			if in.Cursor.GetReverse() {
				continue
			}
			for _, state := range states {
				if got := in.OnSelection(state).GetForeground(); !sameColor(got, state.GetForeground()) {
					t.Errorf("%s in %v: a state's colour %v is %v on the selection", name, p, state.GetForeground(), got)
				}
			}
		}
	}
}

// On the selected row a stopped project's name is still not an open one's, in
// the dark flavours, where the ladder has a step between the dim grey and the
// text. Latte has none: its dim name lifts to the text colour, as it did.
func TestTheSelectedRowKeepsADimNameUnderTheText(t *testing.T) {
	for _, name := range []string{"catppuccin-mocha", "catppuccin-macchiato", "catppuccin-frappe"} {
		th, err := Lookup(name, DefaultGlyphs)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range []colorprofile.Profile{colorprofile.TrueColor, colorprofile.ANSI256} {
			in := th.In(p)
			if dim, text := in.OnSelection(in.NameDim).GetForeground(), in.OnSelection(in.ProjectName).GetForeground(); sameColor(dim, text) {
				t.Errorf("%s in %v: a dim name on the selection is the name's colour %v", name, p, text)
			}
		}
	}
}

// The minutes of an expiring cache never look like a name: where red and the
// text fall on one colour, they are bold.
func TestAnExpiringCacheIsNotDrawnAsAName(t *testing.T) {
	for _, name := range Themes() {
		th, err := Lookup(name, DefaultGlyphs)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range []colorprofile.Profile{colorprofile.TrueColor, colorprofile.ANSI256, colorprofile.ANSI} {
			in := th.In(p)
			if sameColor(in.Expiring.GetForeground(), in.ProjectName.GetForeground()) && !in.Expiring.GetBold() {
				t.Errorf("%s in %v: an expiring cache is drawn as a name", name, p)
			}
		}
	}
}

// A done agent is not drawn as a warning, nor as an agent in a turn, in any
// flavour and any profile: in the warning colour it read as one more
// warning, and done and working are the two states a glance tells apart most.
func TestDoneIsNeitherAWarningNorWorking(t *testing.T) {
	for _, name := range Themes() {
		th, err := Lookup(name, DefaultGlyphs)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range []colorprofile.Profile{colorprofile.TrueColor, colorprofile.ANSI256, colorprofile.ANSI} {
			in := th.In(p)
			for role, s := range map[string]lipgloss.Style{"Warning": in.Warning, "Working": in.Working} {
				if sameColor(in.Done.GetForeground(), s.GetForeground()) {
					t.Errorf("%s in %v: done is the %s colour %v", name, p, role, s.GetForeground())
				}
			}
		}
	}
}

// A stale status is told from a fresh one in every profile: where the two
// greys are one colour, or the terminal shows none, it is faint.
func TestAStaleStatusDiffersFromAFreshOne(t *testing.T) {
	for _, name := range Themes() {
		th, err := Lookup(name, DefaultGlyphs)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range []colorprofile.Profile{colorprofile.TrueColor, colorprofile.ANSI256, colorprofile.ANSI} {
			in := th.In(p)
			if sameColor(in.Stale.GetForeground(), in.Help.GetForeground()) && !in.Stale.GetFaint() {
				t.Errorf("%s in %v: a stale status is drawn as a fresh one", name, p)
			}
		}
		if !th.In(colorprofile.ASCII).Stale.GetFaint() {
			t.Errorf("%s with no colour: a stale status is drawn as a fresh one", name)
		}
		if th.Stale.GetFaint() {
			t.Errorf("%s in true colour: a stale status is faint, want its own grey alone", name)
		}
	}
}

// contrast is the WCAG contrast ratio of two colours.
func contrast(a, b color.Color) float64 {
	hi, lo := luminance(a), luminance(b)
	return (max(hi, lo) + 0.05) / (min(hi, lo) + 0.05)
}

func luminance(col color.Color) float64 {
	c, _ := colorful.MakeColor(col)
	r, g, b := c.LinearRgb()
	return 0.2126*r + 0.7152*g + 0.0722*b
}

// The row under the pointer is marked, and not as the selected row is, in any
// flavour and any profile: which of the two Enter means must be readable. In
// the dark flavours its band is the darker one. With no colour to tell it by, it
// is underlined.
func TestTheRowUnderThePointerDoesNotLookSelected(t *testing.T) {
	for _, name := range Themes() {
		th, err := Lookup(name, DefaultGlyphs)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range []colorprofile.Profile{colorprofile.TrueColor, colorprofile.ANSI256, colorprofile.ANSI} {
			in := th.In(p)
			selected, over := in.OnSelection(in.ProjectName), in.OnHover(in.ProjectName)
			if selected.GetReverse() == over.GetReverse() && sameColor(selected.GetBackground(), over.GetBackground()) {
				t.Errorf("%s in %v: both rows have the band %v", name, p, over.GetBackground())
			}
			if over.Render("x") == in.ProjectName.Render("x") {
				t.Errorf("%s in %v: the row under the pointer has no mark", name, p)
			}
			if p != colorprofile.ANSI && name != "catppuccin-latte" && luminance(over.GetBackground()) >= luminance(selected.GetBackground()) {
				t.Errorf("%s in %v: the band under the pointer, %v, is not darker than the selection's, %v", name, p, over.GetBackground(), selected.GetBackground())
			}
			// Seen at a glance: a step from the ground, and one more to the selection.
			if p == colorprofile.TrueColor {
				ground := contrast(over.GetBackground(), lipgloss.Color(flavors[name].Base().Hex))
				if apart := contrast(over.GetBackground(), selected.GetBackground()); ground < 1.2 || apart < 1.15 {
					t.Errorf("%s: the band under the pointer has a contrast of %.2f to the ground and %.2f to the selection", name, ground, apart)
				}
			}
		}
		if in := th.In(colorprofile.ASCII); !in.OnHover(in.ProjectName).GetUnderline() || in.OnSelection(in.ProjectName).GetUnderline() {
			t.Errorf("%s with no colour: the row under the pointer is not told apart by an underline", name)
		}
	}
}

// The selected row is the one being read: its path has no less contrast with
// the band than the path of another row has with the background, or WCAG AA's
// 4.5. In 256 colours latte's falls short of it: its lifted text is no
// darker than its path there.
func TestTheSelectedRowReadsAsWellAsTheOthers(t *testing.T) {
	for _, name := range Themes() {
		th, err := Lookup(name, DefaultGlyphs)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range []colorprofile.Profile{colorprofile.TrueColor, colorprofile.ANSI256} {
			if name == "catppuccin-latte" && p == colorprofile.ANSI256 {
				continue
			}
			in := th.In(p)
			path := in.OnSelection(in.Path)
			on, off := contrast(path.GetForeground(), path.GetBackground()), contrast(in.Path.GetForeground(), lipgloss.Color(flavors[name].Base().Hex))
			if on < min(off, 4.5) {
				t.Errorf("%s in %v: a path has a contrast of %.2f on the selected row and %.2f on another", name, p, on, off)
			}
		}
	}
}

// A path under the pointer, and a key hint, which has its colour, reads no worse
// than before the pointer came: it has no less contrast with the band than with
// the background. In 256 colours latte's falls short of it, as on the selected
// row. In 16 colours and in none the ground stays, and so does the text's colour.
func TestTheRowUnderThePointerReadsAsWellAsTheOthers(t *testing.T) {
	for _, name := range Themes() {
		th, err := Lookup(name, DefaultGlyphs)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range []colorprofile.Profile{colorprofile.TrueColor, colorprofile.ANSI256} {
			if name == "catppuccin-latte" && p == colorprofile.ANSI256 {
				continue
			}
			in := th.In(p)
			path := in.OnHover(in.Path)
			on, off := contrast(path.GetForeground(), path.GetBackground()), contrast(in.Path.GetForeground(), lipgloss.Color(flavors[name].Base().Hex))
			if on < off {
				t.Errorf("%s in %v: a path has a contrast of %.2f under the pointer and %.2f without it", name, p, on, off)
			}
		}
		for _, p := range []colorprofile.Profile{colorprofile.ANSI, colorprofile.ASCII} {
			if in := th.In(p); !sameColor(in.OnHover(in.Path).GetForeground(), in.Path.GetForeground()) {
				t.Errorf("%s in %v: the pointer changes the colour of a path", name, p)
			}
		}
	}
}

// On latte's light ground a coloured text reads no worse than a path, the
// weakest grey text there is.
func TestLattesColoursReadAsWellAsAPath(t *testing.T) {
	th, err := Lookup("catppuccin-latte", DefaultGlyphs)
	if err != nil {
		t.Fatal(err)
	}
	base := lipgloss.Color(catppuccin.Latte.Base().Hex)
	least := contrast(th.Path.GetForeground(), base)
	for role, s := range map[string]lipgloss.Style{
		"Warning": th.Warning, "PathMissing": th.PathMissing, "Idle": th.Idle, "Working": th.Working,
		"Done": th.Done, "Running": th.Running, "Match": th.Match,
	} {
		if got := contrast(s.GetForeground(), base); got < least {
			t.Errorf("%s has a contrast of %.2f, want a path's %.2f at least", role, got, least)
		}
	}
	// 256 colours have no such colours that are not a grey: no accent there is
	// left as pale as the flavour's own.
	in := th.In(colorprofile.ANSI256)
	for role, s := range map[string]lipgloss.Style{"Warning": in.Warning, "Idle": in.Idle, "Done": in.Done, "Working": in.Working, "Match": in.Match} {
		if got := contrast(s.GetForeground(), base); got < 3 {
			t.Errorf("%s in 256 colours has a contrast of %.2f, want 3 at least", role, got)
		}
	}
}

// In 16 colours latte's band and the text on it had one lightness. Reverse
// video is the terminal's own two colours, so all of the row reads: the cursor
// bar, the names, and the state of an agent, whose glyph still tells it.
func TestLattesSelectedRowReadsIn16Colours(t *testing.T) {
	th, err := Lookup("catppuccin-latte", DefaultGlyphs)
	if err != nil {
		t.Fatal(err)
	}
	in := th.In(colorprofile.ANSI)
	for role, s := range map[string]lipgloss.Style{
		"Cursor": in.Cursor, "ProjectName": in.OnSelection(in.ProjectName), "Path": in.OnSelection(in.Path),
		"NameDim": in.OnSelection(in.NameDim), "Meta": in.OnSelection(in.Meta), "Attention": in.OnSelection(in.Attention),
		"Working": in.OnSelection(in.Working), "Done": in.OnSelection(in.Done), "Idle": in.OnSelection(in.Idle),
	} {
		fg, bg := s.GetForeground(), s.GetBackground()
		_, ownFg := fg.(lipgloss.NoColor)
		_, ownBg := bg.(lipgloss.NoColor)
		if s.GetReverse() && ownFg && ownBg {
			continue
		}
		if got := contrast(fg, bg); got < 4.5 {
			t.Errorf("%s is %v on %v, a contrast of %.2f", role, fg, bg, got)
		}
	}
}

// A path and a key hint are the grey of the flavour's ladder whose contrast on
// its base is nearest to WCAG AA's 4.5.
func TestAPathIsTheGreyNearestToAAOnTheGround(t *testing.T) {
	for _, name := range Themes() {
		th, err := Lookup(name, DefaultGlyphs)
		if err != nil {
			t.Fatal(err)
		}
		f := flavors[name]
		base := lipgloss.Color(f.Base().Hex)
		nearest, off := "", math.Inf(1)
		for _, grey := range []catppuccin.Color{f.Overlay0(), f.Overlay1(), f.Overlay2(), f.Subtext0(), f.Subtext1(), f.Text()} {
			if d := math.Abs(contrast(lipgloss.Color(grey.Hex), base) - 4.5); d < off {
				nearest, off = grey.Hex, d
			}
		}
		for role, s := range map[string]lipgloss.Style{"Path": th.Path, "Help": th.Help} {
			if got := s.GetForeground(); !sameColor(got, lipgloss.Color(nearest)) {
				t.Errorf("%s: %s is %v, a contrast of %.2f; want %s", name, role, got, contrast(got, base), nearest)
			}
		}
	}
}

// In the dark flavours a stopped project's name is told from an open one's at a
// glance, as only the mark in front of it says it too.
func TestAStoppedNameIsTellableFromAnOpenOne(t *testing.T) {
	for _, name := range []string{"catppuccin-mocha", "catppuccin-macchiato", "catppuccin-frappe"} {
		th, err := Lookup(name, DefaultGlyphs)
		if err != nil {
			t.Fatal(err)
		}
		if got := contrast(th.ProjectName.GetForeground(), th.NameDim.GetForeground()); got < 1.4 {
			t.Errorf("%s: a stopped name has a contrast of %.2f to an open one, want 1.4 at least", name, got)
		}
	}
}
