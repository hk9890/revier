package theme

import (
	"image/color"
	"math"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"
	"github.com/lucasb-eyer/go-colorful"
)

// In is the theme as a terminal with profile p shows it. A terminal with 256
// colours or 16 gets the palette index revier has always drawn each colour
// with, chosen as termenv chose it. The renderer's own choice is darker for
// the greys. Some are chosen apart, as termenv's do not say what they mean: the
// red of what needs the user (attentionRed), latte's yellow in 16 colours, the
// band under the pointer (hoverBand), and the selected row's in the dark
// flavours in 256 colours and in latte in 16 (cursorBand). Latte, the light
// flavour, sets the terminal's own colours too (Ground), except in 16 colours,
// which are the terminal's own palette.
func (t Theme) In(p colorprofile.Profile) Theme {
	in := fromFlavor(t.Name, flavors[t.Name], t.Glyphs, p)
	in.Spinner = t.Spinner
	if t.Name == "catppuccin-latte" && (p == colorprofile.TrueColor || p == colorprofile.ANSI256) {
		in.Ground, in.Text = lipgloss.Color(flavors[t.Name].Base().Hex), lipgloss.Color(flavors[t.Name].Text().Hex)
	}
	return in
}

// inProfile is a palette colour for a terminal with profile p. An index passes
// the renderer unchanged; a hex colour is converted by it.
func inProfile(hex string, p colorprofile.Profile) color.Color {
	switch p {
	case colorprofile.ANSI256:
		return indexed(hex)
	case colorprofile.ANSI:
		return basic(indexed(hex))
	}
	return lipgloss.Color(hex)
}

// attentionRed is the red of what needs the user, for a terminal with profile
// p. indexed makes latte's red the darkest grey, and basic makes mocha's the
// colour of a name, so it is the nearest colour of the cube, and bright red.
func attentionRed(hex string, p colorprofile.Profile) color.Color {
	switch p {
	case colorprofile.ANSI256:
		r, g, b := cube(hex)
		return cubeIndex(r, g, b)
	case colorprofile.ANSI:
		return ansi.BrightRed
	}
	return lipgloss.Color(hex)
}

// cube is the coordinates of the nearest colour of the 256-colour cube.
func cube(hex string) (r, g, b int) {
	c, _ := colorful.Hex(hex)
	near := func(v float64) int {
		switch {
		case v < 48:
			return 0
		case v < 115:
			return 1
		}
		return int((v - 35) / 40)
	}
	return near(c.R * 255), near(c.G * 255), near(c.B * 255)
}

func cubeIndex(r, g, b int) ansi.IndexedColor { return ansi.IndexedColor(16 + 36*r + 6*g + b) }

// indexed is the 256-colour index termenv gives a hex colour: the nearer of
// the nearest cube colour and a grey. Its grey is taken from the average of
// the cube coordinates, not of the colour, so it is almost always the darkest.
// That is a termenv bug, kept because it is what revier drew.
func indexed(hex string) ansi.IndexedColor {
	c, _ := colorful.Hex(hex)
	r, g, b := cube(hex)
	level := [6]float64{0, 0x5f, 0x87, 0xaf, 0xd7, 0xff}
	nearCube := colorful.Color{R: level[r] / 255, G: level[g] / 255, B: level[b] / 255}

	grey := 23
	if average := (r + g + b) / 3; average <= 238 {
		grey = (average - 3) / 10
	}
	gv := float64(8+10*grey) / 255
	nearGrey := colorful.Color{R: gv, G: gv, B: gv}

	if c.DistanceHSLuv(nearCube) <= c.DistanceHSLuv(nearGrey) {
		return cubeIndex(r, g, b)
	}
	return ansi.IndexedColor(232 + grey)
}

// nearestGrey is the 256-colour grey that looks most like a colour.
func nearestGrey(c colorful.Color) ansi.IndexedColor {
	var nearest ansi.IndexedColor
	least := math.MaxFloat64
	for grey := range ansi.IndexedColor(24) {
		gc, _ := colorful.MakeColor(232 + grey)
		if d := c.DistanceLab(gc); d < least {
			nearest, least = 232+grey, d
		}
	}
	return nearest
}

// basic is the one of the 16 colours termenv gives a 256-colour index: the
// nearest by HSLuv distance.
func basic(i ansi.IndexedColor) ansi.BasicColor {
	c, _ := colorful.MakeColor(i)
	var nearest ansi.BasicColor
	least := math.MaxFloat64
	for b := range ansi.BasicColor(16) {
		bc, _ := colorful.MakeColor(ansi.IndexedColor(b))
		if d := c.DistanceHSLuv(bc); d < least {
			nearest, least = b, d
		}
	}
	return nearest
}
