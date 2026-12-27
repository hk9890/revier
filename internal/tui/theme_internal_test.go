package tui

import (
	"image/color"
	"testing"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"

	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/theme"
)

// A theme change repaints the field of every screen, also of a screen that is
// not up: the next visit must not show a field in the old theme's colours.
func TestAThemeChangeRepaintsTheFieldOfEveryScreen(t *testing.T) {
	m := NewWithoutWaits(&core.Core{Runtime: hosttest.NewRuntime("rt")}, nil, t.TempDir(), t.TempDir(), &config.Config{}, time.Second, theme.Default(), "")
	th, err := theme.Lookup("catppuccin-latte", "")
	if err != nil {
		t.Fatal(err)
	}
	if th.Accent.GetForeground() == theme.Default().Accent.GetForeground() {
		t.Fatal("the two themes have one accent, so the test would prove nothing")
	}

	m.applyTheme(th)

	for name, in := range map[string]textinput.Model{
		"project query": m.input, "agent query": m.ainput, "agent list query": m.agents.query,
		"new-project path": m.create.path, "session name": m.sessions.name,
		"trigger key": m.config.chord, "project field": m.proj.edit,
	} {
		if in.Styles().Focused.Prompt.GetForeground() != th.Accent.GetForeground() {
			t.Errorf("the %s is still in the old theme's colours", name)
		}
	}
}

// A terminal with 16 or 256 colours gets the theme in the indices revier has
// always drawn it with, and so does a theme chosen after it said so.
func TestTheThemeIsInTheColoursTheTerminalShows(t *testing.T) {
	m := NewWithoutWaits(&core.Core{Runtime: hosttest.NewRuntime("rt")}, nil, t.TempDir(), t.TempDir(), &config.Config{}, time.Second, theme.Default(), "")
	next, _ := m.Update(tea.ColorProfileMsg{Profile: colorprofile.ANSI})
	m = next.(Model)

	want := theme.Default().In(colorprofile.ANSI)
	if got := m.theme.ProjectName.GetForeground(); got != want.ProjectName.GetForeground() {
		t.Errorf("a name in 16 colours = %v, want %v", got, want.ProjectName.GetForeground())
	}
	if got := m.input.Styles().Focused.Prompt.GetForeground(); got != want.Accent.GetForeground() {
		t.Errorf("query prompt in 16 colours = %v, want %v", got, want.Accent.GetForeground())
	}

	latte, err := theme.Lookup("catppuccin-latte", "")
	if err != nil {
		t.Fatal(err)
	}
	m.applyTheme(latte)
	if got, want := m.theme.ProjectName.GetForeground(), latte.In(colorprofile.ANSI).ProjectName.GetForeground(); got != want {
		t.Errorf("a name of latte's in 16 colours = %v, want %v", got, want)
	}
}

// The light theme sets the terminal's own background and text colour, on the
// surface and on the curtain, and the dark ones leave them. A step from the
// light theme to a dark one gives them back. A terminal that shows no colour, or
// has not said which it shows, or has the 16 of its own palette, keeps its own.
func TestTheLightThemeSetsTheTerminalsColours(t *testing.T) {
	latte, err := theme.Lookup("catppuccin-latte", "")
	if err != nil {
		t.Fatal(err)
	}
	wantColours := func(what string, v tea.View, ground, text color.Color) {
		t.Helper()
		if v.BackgroundColor != ground || v.ForegroundColor != text {
			t.Errorf("%s: background %v, text %v; want %v and %v", what, v.BackgroundColor, v.ForegroundColor, ground, text)
		}
	}
	light, dark := lipgloss.Color("#eff1f5"), lipgloss.Color("#4c4f69")
	for _, tc := range []struct {
		name         string
		th           theme.Theme
		profile      colorprofile.Profile
		ground, text color.Color
	}{
		{"latte in true colour", latte, colorprofile.TrueColor, light, dark},
		{"latte in 256 colours", latte, colorprofile.ANSI256, light, dark},
		{"latte in 16 colours", latte, colorprofile.ANSI, nil, nil},
		{"latte with no colour", latte, colorprofile.ASCII, nil, nil},
		{"mocha in true colour", theme.Default(), colorprofile.TrueColor, nil, nil},
	} {
		m := NewWithoutWaits(&core.Core{Runtime: hosttest.NewRuntime("rt")}, nil, t.TempDir(), t.TempDir(), &config.Config{}, time.Second, tc.th, "")
		wantColours("the surface before its terminal said its colours, "+tc.name, m.View(), nil, nil)
		next, _ := m.Update(tea.ColorProfileMsg{Profile: tc.profile})
		m = next.(Model)
		wantColours("the surface, "+tc.name, m.View(), tc.ground, tc.text)
		m.applyTheme(theme.Default())
		wantColours("the surface after a step to mocha, "+tc.name, m.View(), nil, nil)

		c, _ := NewCurtain(nil, true, tc.th, func() {}).Update(tea.ColorProfileMsg{Profile: tc.profile})
		wantColours("the curtain, "+tc.name, c.View(), tc.ground, tc.text)
	}
}
