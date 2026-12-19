package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/pkg/revier"
)

// runRefresh runs `revier setup refresh` on the panel, or on a machine whose
// probe ended with why.
func runRefresh(w *hosttest.FakeShellPanelWriter, why error, args ...string) (string, error) {
	var b bytes.Buffer
	err := refreshSetup(&b, args, func(context.Context) (revier.ShellPanel, error) {
		if why != nil {
			return nil, why
		}
		return w, nil
	})
	return b.String(), err
}

// A refresh rewrites the button's old files and says when the shell reads
// them, and a second one changes nothing.
func TestSetupRefreshRewritesOldPanelFiles(t *testing.T) {
	w := hosttest.NewShellPanelWriter()
	w.Files, w.Enabled, w.Loaded = hosttest.PanelFilesOld, true, revier.ShellPanelActive

	out, err := runRefresh(w, nil, "-n")
	if err != nil || !strings.Contains(out, hosttest.FakePanelDir+" would be written") || len(w.Calls) != 0 {
		t.Errorf("dry run: err %v, calls %v:\n%s", err, w.Calls, out)
	}
	out, err = runRefresh(w, nil)
	if err != nil || !strings.Contains(out, "The shell runs the button as written from the next login.") {
		t.Errorf("refresh: err %v:\n%s", err, out)
	}
	if !slices.Equal(w.Calls, []string{"write"}) {
		t.Errorf("calls = %v, want the files alone written", w.Calls)
	}
	out, err = runRefresh(w, nil, "--json")
	var got setupRefresh
	if uerr := json.Unmarshal([]byte(out), &got); err != nil || uerr != nil || got.Panel == nil || got.Panel.Action != core.ShellPanelOK || len(w.Calls) != 1 {
		t.Errorf("second refresh: err %v, %v, calls %v:\n%s", err, uerr, w.Calls, out)
	}
}

// A hook hears of a button that stayed stale: settings that did not answer
// exit 1, and a write that failed exits 4. Only a machine without the shell is
// skipped with exit 0.
func TestSetupRefreshExits(t *testing.T) {
	refused := hosttest.NewShellPanelWriter()
	refused.Files, refused.FailAt = hosttest.PanelFilesOld, 1
	for name, tc := range map[string]struct {
		panel  *hosttest.FakeShellPanelWriter
		why    error
		says   string
		status int
	}{
		"no shell":   {nil, errors.Join(core.ErrNoShellPanel, errors.New("gsettings not on PATH")), "- skipped: ", 0},
		"no answer":  {nil, errors.New("the shell's settings did not answer in time"), "! failed: the shell's settings did not answer", 1},
		"no writing": {refused, nil, "! failed: write: refused", 4},
	} {
		t.Run(name, func(t *testing.T) {
			out, err := runRefresh(tc.panel, tc.why)
			status := 0
			if err != nil {
				status, _ = outcome(err)
			}
			if status != tc.status || !strings.Contains(out, tc.says) {
				t.Errorf("exit %d, want %d with %q:\n%s", status, tc.status, tc.says, out)
			}
		})
	}
}

// A refresh reads no configuration, so none can stop the hook: not a host this
// machine lacks, and not a key that does not parse. XDG_CURRENT_DESKTOP names
// another desktop, so nothing is asked of the one the test runs on.
func TestSetupRefreshReadsNoConfiguration(t *testing.T) {
	root := t.TempDir()
	t.Setenv("REVIER_CONFIG_HOME", root)
	t.Setenv("XDG_CURRENT_DESKTOP", "KDE")
	cfg := "[hosts]\nwindow = [\"gnome\"]\n[ui]\ntrigger_key = \"<Nonsense>u\"\n[broken"
	if err := os.WriteFile(filepath.Join(root, "config.toml"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err := run(&b, []string{"setup", "refresh"}); err != nil || !strings.Contains(b.String(), "- skipped: ") {
		t.Errorf("err = %v, want the part skipped:\n%s", err, b.String())
	}
}
