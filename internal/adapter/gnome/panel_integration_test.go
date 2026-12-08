//go:build integration

// Layer L3: the panel extension's reader, against recorded gsettings and
// gnome-extensions output of GNOME Shell 50. No GNOME session, no display.
// The info fixture is another extension's, as the shell printed it with its
// multi-line description; its home path is a stand-in.
package gnome_test

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hk9890/revier/internal/adapter/gnome"
	"github.com/hk9890/revier/pkg/revier"
)

// recordedShell answers each read from a fixture: info is the fixture of
// `gnome-extensions info`, and a name that ends in "missing" fails with its
// text as the standard error, as a uuid the shell has not read does.
func recordedShell(t *testing.T, enabled, info string) *gnome.ShellPanel {
	t.Helper()
	p := &gnome.ShellPanel{}
	p.SetRunner(func(_ context.Context, bin string, args ...string) ([]byte, error) {
		if bin == "gnome-extensions" {
			if strings.HasSuffix(info, "missing.txt") {
				return nil, errors.New("gnome-extensions info: exit status 2: " + strings.TrimSpace(string(read(t, info))))
			}
			return read(t, info), nil
		}
		switch args[2] {
		case "enabled-extensions":
			return read(t, enabled), nil
		case "disabled-extensions":
			return read(t, "shell-disabled-extensions.txt"), nil
		}
		return read(t, "shell-disable-user-extensions.txt"), nil
	})
	return p
}

func TestPanelReadsRecordedShellOutput(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	for _, tc := range []struct {
		name, enabled, info string
		load                revier.ShellPanelLoad
		old                 bool
	}{
		{"active, another version", "shell-enabled-extensions.txt", "extensions-info-active.txt", revier.ShellPanelActive, true},
		{"not read by the shell", "shell-extensions-empty.txt", "extensions-info-missing.txt", revier.ShellPanelUnknown, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state, err := recordedShell(t, tc.enabled, tc.info).Read(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if state.Loaded != tc.load || state.LoadedOld != tc.old || state.Enabled || state.UserExtensionsOff {
				t.Errorf("state = %+v, want loaded %q, old %v, not enabled, user extensions on", state, tc.load, tc.old)
			}
			if filepath.Base(state.Dir) != gnome.PanelUUID {
				t.Errorf("dir = %s", state.Dir)
			}
		})
	}
}
