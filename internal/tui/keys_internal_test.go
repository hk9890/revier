package tui

import (
	"io"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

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
