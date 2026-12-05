package tui_test

import (
	"io"
	"os"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/hk9890/revier/internal/tui"
)

// heldDuring records what Held reported while it ran.
type heldDuring struct{ held *bool }

func (heldDuring) SetStdin(io.Reader)  {}
func (heldDuring) SetStdout(io.Writer) {}
func (heldDuring) SetStderr(io.Writer) {}
func (c heldDuring) Run() error {
	*c.held = tui.Held()
	return nil
}

// execThenQuit runs first as soon as it is up.
type execThenQuit struct{ first tea.Cmd }

func (m execThenQuit) Init() tea.Cmd                       { return m.first }
func (m execThenQuit) Update(tea.Msg) (tea.Model, tea.Cmd) { return m, nil }
func (execThenQuit) View() tea.View                        { return tea.NewView("") }

// A command run with Exec is held while it runs, and not after.
func TestExecHoldsTheTerminalWhileTheCommandRuns(t *testing.T) {
	in, out, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = in.Close()
		_ = out.Close()
	}()
	var held bool
	first := tui.Exec(heldDuring{held: &held}, func(error) tea.Msg { return tea.QuitMsg{} })
	if _, err := tea.NewProgram(execThenQuit{first: first}, tea.WithInput(in), tea.WithOutput(io.Discard), tea.WithoutSignalHandler()).Run(); err != nil {
		t.Fatalf("Run = %v", err)
	}
	if !held {
		t.Error("Held = false while the command ran, want true")
	}
	if tui.Held() {
		t.Error("Held = true after the command ended, want false")
	}
}
