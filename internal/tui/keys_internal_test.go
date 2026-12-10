package tui

import (
	"io"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
)

// config.Load refuses an action on a key the surface takes for itself, and it
// can know those keys only from its own list. Every chord the surface claims
// that is not typed text is on that list, and nothing else is.
func TestConfigSurfaceKeysAreTheSurfaceKeys(t *testing.T) {
	k := newKeyMap(nil)
	var claimed []core.Chord
	for _, name := range k.surfaceKeys() {
		c, err := core.ParseChord(name)
		if err != nil {
			t.Fatalf("surface key %q: %v", name, err)
		}
		if !c.Typed() {
			claimed = append(claimed, c)
		}
	}
	// A screen's button can repeat a surface key, as the pause screen's
	// shutdown does.
	slices.Sort(claimed)
	claimed = slices.Compact(claimed)
	want := slices.Clone(config.SurfaceKeys)
	slices.Sort(want)
	if !slices.Equal(claimed, want) {
		t.Errorf("surface claims %v, config.SurfaceKeys = %v", claimed, want)
	}
	// The config screen refuses an action's key through reserved: one it
	// lets through, config.Load would refuse on the next start.
	for _, c := range config.SurfaceKeys {
		if !k.reserved(c) {
			t.Errorf("reserved(%v) = false, want true: config.SurfaceKeys refuses it", c)
		}
	}
	// A key of the pause screen's buttons alone is not the surface's: off
	// that screen it reaches a target.
	if c, _ := core.ParseChord(endPauseKey); k.claims(c) {
		t.Errorf("claims(%s) = true, want false: a target may take it", endPauseKey)
	}
}

// keyRecorder is a program that keeps the first key it is sent and quits.
type keyRecorder struct{ got *[]tea.KeyPressMsg }

func (r keyRecorder) Init() tea.Cmd  { return nil }
func (r keyRecorder) View() tea.View { return tea.NewView("") }
func (r keyRecorder) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if k, ok := msg.(tea.KeyPressMsg); ok {
		*r.got = append(*r.got, k)
		return r, tea.Quit
	}
	return r, nil
}

// alt+space as a terminal sends it, read by bubbletea's own input reader as a
// terminal's bytes are and folded as the surface folds every press, is the
// press the surface switches its list on.
func TestAltSpaceTypedInATerminalIsTheSwitch(t *testing.T) {
	var got []tea.KeyPressMsg
	p := tea.NewProgram(keyRecorder{&got}, tea.WithInput(strings.NewReader("\x1b ")), tea.WithOutput(io.Discard))
	if _, err := p.Run(); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(got) != 1 || !switches(fold(got[0])) {
		t.Errorf("read %q, want the one press that switches the list", got)
	}
}
