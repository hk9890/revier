package tui

import (
	"io"
	"os/exec"
	"sync/atomic"

	tea "charm.land/bubbletea/v2"
)

// holders counts the commands that hold the terminal now: the assistant, or a
// visit to another machine.
var holders atomic.Int32

// Held reports a command that holds the terminal. The surface has given the
// terminal to it, so a surface that a signal ends while one holds it has no
// terminal to give back.
func Held() bool { return holders.Load() > 0 }

// Exec is tea.Exec for a command that Held reports while it runs.
func Exec(c tea.ExecCommand, fn tea.ExecCallback) tea.Cmd {
	return tea.Exec(holding{c}, fn)
}

// execProcess is tea.ExecProcess for a process that Held reports while it
// runs.
func execProcess(c *exec.Cmd, fn tea.ExecCallback) tea.Cmd {
	return Exec(process{c}, fn)
}

type holding struct{ tea.ExecCommand }

func (h holding) Run() error {
	holders.Add(1)
	defer holders.Add(-1)
	surfaces := swapTabs(ownTabs.Load())
	defer swapTabs(surfaces)
	return h.ExecCommand.Run()
}

// process gives a process the terminal's streams, except a stream it set
// itself, as tea.ExecProcess does.
type process struct{ *exec.Cmd }

func (p process) SetStdin(r io.Reader) {
	if p.Stdin == nil {
		p.Stdin = r
	}
}

func (p process) SetStdout(w io.Writer) {
	if p.Stdout == nil {
		p.Stdout = w
	}
}

func (p process) SetStderr(w io.Writer) {
	if p.Stderr == nil {
		p.Stderr = w
	}
}
