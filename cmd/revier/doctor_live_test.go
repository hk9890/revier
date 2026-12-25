//go:build live

// Layer L4 for `revier doctor`: scripts named systemd-run, systemctl and loginctl first
// on PATH say whether the user lingers. No service manager is reached, and
// the kitty and hc on PATH are never run.
package main

import (
	"strings"
	"testing"

	"github.com/hk9890/revier/internal/testenv"
)

// Where the user's service manager runs the core and the user does not linger,
// doctor says that the core ends at the last logout, and how to keep it. A user
// who lingers reads nothing of it.
func TestDoctorSaysTheHcCoreEndsAtTheLastLogout(t *testing.T) {
	const line = "the hc core stops at your last logout, and every agent with it; run loginctl enable-linger to keep it running"
	for linger, want := range map[string]bool{"no": true, "yes": false} {
		kittyOnPath(t, true)
		for name, body := range map[string]string{
			"systemd-run": "exit 0",
			"systemctl":   "exit 0",
			"loginctl":    "echo " + linger,
		} {
			testenv.Tool(t, name, body)
		}
		configRoot(t, "[hosts]\nwindow = [\"none\"]\n", map[string]string{"sound.toml": sound})
		var out strings.Builder
		if err := doctor(t, &out); err != nil {
			t.Fatalf("cmdDoctor: %v", err)
		}
		if got := strings.Contains(out.String(), line); got != want {
			t.Errorf("linger %s: says the core ends at the last logout = %v, want %v:\n%s", linger, got, want, out.String())
		}
	}
}
