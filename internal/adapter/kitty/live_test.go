//go:build live

// Layer L4: the kitten the host runs is a real process, a script first on
// PATH, and so are kitty and systemd-run; python3 runs the focus watcher. No
// kitty runs.
package kitty_test

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hk9890/revier/internal/adapter/kitty"
	"github.com/hk9890/revier/internal/testenv"
	"github.com/hk9890/revier/pkg/revier"
)

// kitten runs in a process group of its own.
func TestKittenRunsInAProcessGroupOfItsOwn(t *testing.T) {
	h := &kitty.Host{}
	h.SetSockets(func() []string { return []string{"unix:/nonexistent/kitty"} })

	testenv.OwnGroup(t, "kitten", func() { _, _ = h.Instances(context.Background()) })
}

// A kitten whose child holds its output ends with its context, and the child
// with it: a survey runs kitten on every refresh, and one that hangs must not
// hold it.
func TestAKittenWhoseChildHoldsItsOutputEndsWithItsContext(t *testing.T) {
	testenv.Tool(t, "kitten", "sleep 5 &\nsleep 5")
	h := &kitty.Host{}
	h.SetSockets(func() []string { return []string{"unix:/run/user/1000/revier-kitty-4001"} })
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()

	start := time.Now()
	if _, err := h.Instances(ctx); err == nil {
		t.Error("Instances = nil, want the kitten that hangs reported")
	}
	if took := time.Since(start); took > 3*time.Second {
		t.Errorf("Instances took %v, want it over soon after its context", took)
	}
}

// The workspace kitty starts through the user's service manager, so it has
// the session's login environment whoever asks first, as one service, so two
// starts at once start one kitty. A start that fails because that service
// runs already starts nothing more. Where there is no systemd-run, or it
// fails otherwise, kitty starts detached from revier. Scripts named kitty,
// systemd-run and systemctl record how they were called, and exit as the case
// says.
func TestTheWorkspaceKittyStartsThroughTheServiceManager(t *testing.T) {
	const service = "systemd-run --user --quiet --collect --unit=revier-kitty --property=OOMPolicy=continue -- %s --listen-on unix:/s"
	const active = "systemctl --user is-active revier-kitty"
	const detached = "kitty --detach --listen-on unix:/s"
	for _, tc := range []struct {
		name       string
		systemdRun string // the exit status of systemd-run; "" for none on PATH
		state      string // the state is-active prints; it exits 0 for active alone
		want       []string
	}{
		{"started as a service", "0", "inactive", []string{service}},
		{"no systemd-run", "", "inactive", []string{detached}},
		{"the service runs already", "1", "active", []string{service, active}},
		{"no service manager", "1", "", []string{service, active, detached}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out := filepath.Join(t.TempDir(), "argv")
			testenv.NoTools(t)
			record := func(name, status, says string) {
				testenv.Tool(t, name, "echo "+name+" \"$@\" >> '"+out+"'\necho '"+says+"'\nexit "+status)
			}
			status := "3"
			if tc.state == "active" {
				status = "0"
			}
			record("kitty", "0", "")
			program, err := exec.LookPath("kitty")
			if err != nil {
				t.Fatal(err)
			}
			record("systemctl", status, tc.state)
			if tc.systemdRun != "" {
				record("systemd-run", tc.systemdRun, "")
			}

			if err := (&kitty.Host{}).StartProcess(context.Background(), "--listen-on", "unix:/s"); err != nil {
				t.Fatalf("StartProcess: %v", err)
			}
			b, err := os.ReadFile(out)
			if err != nil {
				t.Fatalf("nothing ran: %v", err)
			}
			var want []string
			for _, w := range tc.want {
				if strings.Contains(w, "%s") {
					w = fmt.Sprintf(w, program)
				}
				want = append(want, w)
			}
			if got := strings.Split(strings.TrimSpace(string(b)), "\n"); !slices.Equal(got, want) {
				t.Errorf("ran %q, want %q", got, want)
			}
		})
	}
}

// The focus watcher writes what LastFocused reads: a window that gains the
// focus goes to the front of its instance's list, and one that loses it, or
// attaches no panel, changes nothing. kitty runs a watcher in its own Python;
// python3 stands in for it.
func TestTheFocusWatcherRecordsWhatLastFocusedReads(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 is not on PATH")
	}
	t.Setenv("REVIER_STATE_HOME", t.TempDir())
	watcher, err := kitty.WriteWatcher()
	if err != nil {
		t.Fatal(err)
	}
	const script = `
import runpy, sys
watcher = runpy.run_path(sys.argv[1])
class Window:
    def __init__(self, instance, panel):
        self.user_vars = {'REVIER_VIEW_INSTANCE': instance, 'REVIER_VIEW_PANEL': panel} if instance else {}
for instance, panel, focused in [('c/1', 't1', True), ('c/1', 't2', True), ('c/2', 't9', True),
                                 ('c/1', 't1', True), ('c/1', 't2', False), (None, None, True)]:
    watcher['on_focus_change'](None, Window(instance, panel), {'focused': focused})
`
	if out, err := exec.CommandContext(t.Context(), python, "-I", "-c", script, watcher).CombinedOutput(); err != nil {
		t.Fatalf("the watcher: %v: %s", err, out)
	}
	v := &kitty.View{}
	if got := v.LastFocused(t.Context(), revier.TargetRef{Host: "hc", ID: "c/1"}); !slices.Equal(got, []revier.PanelID{"t1", "t2"}) {
		t.Errorf("LastFocused(c/1) = %v, want t1, t2", got)
	}
	if got := v.LastFocused(t.Context(), revier.TargetRef{Host: "hc", ID: "c/2"}); !slices.Equal(got, []revier.PanelID{"t9"}) {
		t.Errorf("LastFocused(c/2) = %v, want t9", got)
	}
}

// The close key's script, run by sh as kitty runs it: a close that worked runs
// no command of kitty's, which on a kitty before 0.50 would close whatever tab
// is active by then. A close that failed focuses the window and closes its
// tab, and closes none where the window is gone.
func TestTheCloseKeysScriptFallsBackOnlyWhenRevierFails(t *testing.T) {
	dir := kittyDir(t)
	closeKey := revier.TermBinding{Chord: "ctrl+shift+q", Args: []string{"tab", "close"}, ViewOnly: true, Fallback: revier.TermCloseTab}
	if err := (kitty.TermKeyWriter{}).Write(t.Context(), []revier.TermBinding{closeKey}); err != nil {
		t.Fatal(err)
	}
	script := posixWords(t, strings.Split(read(t, filepath.Join(dir, "revier.conf")), "\n")[1])[9]
	for _, tc := range []struct{ name, revier, kitten, want string }{
		{"closed", "exit 0", "exit 0", ""},
		{"failed", "exit 1", "exit 0", "@ focus-window --match id:7\n@ action --match id:7 close_tab\n"},
		{"failed, the window gone", "exit 1", "exit 1", "@ focus-window --match id:7\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ran := filepath.Join(t.TempDir(), "ran")
			testenv.Tool(t, "revier", tc.revier)
			testenv.Tool(t, "kitten", "echo \"$@\" >> '"+ran+"'\n"+tc.kitten)
			_ = exec.CommandContext(t.Context(), "sh", "-c", script, "sh", "7").Run()
			got, err := os.ReadFile(ran)
			if err != nil && !errors.Is(err, fs.ErrNotExist) {
				t.Fatal(err)
			}
			if string(got) != tc.want {
				t.Errorf("kitten ran %q, want %q", got, tc.want)
			}
		})
	}
}
