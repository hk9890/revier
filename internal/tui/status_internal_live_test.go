//go:build live

// Layer L4 for runStatus: the project variables it gives a real command. The
// runner itself is internal/statusrun's live test.
package tui

import (
	"os/exec"
	"slices"
	"testing"

	"github.com/hk9890/revier/internal/core"
)

// A command runs without a shell, and its output is read as a status.
func TestStatusRunsTheCommand(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("sh not installed")
	}
	s := core.Status{At: core.StatusProject, Run: []string{"sh", "-c", `echo "$REVIER_PROJECT"`}}
	msg := runStatus(alphaInfo, s, []string{"REVIER_PROJECT=alpha"})().(statusMsg)
	if msg.err != nil || msg.key != alphaInfo || !sameStatus(msg.ran, s) || !slices.Equal(texts(msg.segments), []string{"alpha"}) {
		t.Errorf("runStatus = %+v, want alpha", msg)
	}
}
