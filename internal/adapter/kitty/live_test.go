//go:build live

// Layer L4: the kitten the host runs is a real process, a script first on
// PATH, and so are kitty and systemd-run; python3 runs the focus watcher. No
// kitty runs.
package kitty_test

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/hk9890/revier/internal/adapter/kitty"
	"github.com/hk9890/revier/pkg/revier"
)

// kitten runs in a process group of its own, so the ctrl+c a terminal sends
// to revier's group, which cancels a shutdown or a restore after its step,
// does not end the call that step makes.
func TestKittenRunsInAProcessGroupOfItsOwn(t *testing.T) {
	bin := t.TempDir()
	file := filepath.Join(bin, "pgrp")
	script := "#!/bin/sh\ncut -d' ' -f5 /proc/$$/stat > '" + file + "'\necho '[]'\n"
	if err := os.WriteFile(filepath.Join(bin, "kitten"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	h := &kitty.Host{}
	h.SetSockets(func() []string { return []string{"unix:/nonexistent/kitty"} })

	_, _ = h.Instances(context.Background())
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatalf("kitten never ran: %v", err)
	}
	if pgrp, _ := strconv.Atoi(strings.TrimSpace(string(b))); pgrp == 0 || pgrp == syscall.Getpgrp() {
		t.Errorf("kitten's process group = %d, want one other than revier's (%d)", pgrp, syscall.Getpgrp())
	}
}

// A kitten whose child holds its output ends with its context, and the child
// with it: a survey runs kitten on every refresh, and one that hangs must not
// hold it.
func TestAKittenWhoseChildHoldsItsOutputEndsWithItsContext(t *testing.T) {
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "kitten"), []byte("#!/bin/sh\nsleep 5 &\nsleep 5\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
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
	const service = "systemd-run --user --quiet --collect --unit=revier-kitty --property=OOMPolicy=continue -- %s/kitty --listen-on unix:/s"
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
			bin, out := t.TempDir(), filepath.Join(t.TempDir(), "argv")
			record := func(name, status, says string) {
				script := "#!/bin/sh\necho " + name + " \"$@\" >> '" + out + "'\necho '" + says + "'\nexit " + status + "\n"
				if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			status := "3"
			if tc.state == "active" {
				status = "0"
			}
			record("kitty", "0", "")
			record("systemctl", status, tc.state)
			if tc.systemdRun != "" {
				record("systemd-run", tc.systemdRun, "")
			}
			t.Setenv("PATH", bin)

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
					w = fmt.Sprintf(w, bin)
				}
				want = append(want, w)
			}
			if got := strings.Split(strings.TrimSpace(string(b)), "\n"); !slices.Equal(got, want) {
				t.Errorf("ran %q, want %q", got, want)
			}
		})
	}
}

// kitty is usable where kitty and kitten are installed: Open starts the
// workspace kitty itself, so a running kitty whose socket does not answer, as
// one that asks a password, does not make revier fall back to another
// runtime, and Probe asks no socket. Without kitty there is nothing to start.
func TestKittyIsUsableWhereKittyAndKittenAreInstalled(t *testing.T) {
	bin, asked := t.TempDir(), filepath.Join(t.TempDir(), "asked")
	write := func(name, script string) {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write("kitten", "echo \"$@\" >> '"+asked+"'\nexit 1\n")
	t.Setenv("PATH", bin)
	h := &kitty.Host{}
	h.SetSockets(func() []string { return []string{"unix:/run/user/1000/kitty-4001"} })

	if err := h.Probe(context.Background()); err == nil {
		t.Error("Probe = nil without kitty on PATH, want an error: there is no kitty to start")
	}
	write("kitty", "exit 0\n")
	if err := h.Probe(context.Background()); err != nil {
		t.Errorf("Probe = %v, want kitty usable while a socket does not answer", err)
	}
	if b, err := os.ReadFile(asked); err == nil {
		t.Errorf("Probe ran kitten %q, want no socket asked", b)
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
