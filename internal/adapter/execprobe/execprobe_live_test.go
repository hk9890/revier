//go:build live

// Layer L4: the probe as a real process, a shell script on this machine.
package execprobe_test

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/hk9890/revier/internal/adapter/execprobe"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/pkg/revier"
)

// script writes an executable probe into a scratch directory.
func script(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "probe")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

// The wire form: the panel in, the state out, status as its name.
func TestInspectRoundTrip(t *testing.T) {
	path := script(t, `read -r panel; printf '{"harness":"aider","status":"working","activity":"got %s"}' "$(printf %s "$panel" | sed 's/.*"title":"\([^"]*\)".*/\1/')"`)
	p := execprobe.New("aider", path)
	got, err := p.Inspect(context.Background(), revier.Panel{ID: "3", Kind: revier.PanelTool, Title: "refactoring", Command: []string{"aider"}})
	if err != nil {
		t.Fatalf("Inspect: %v", err)
	}
	if got.Status != revier.StatusWorking || got.Harness != "aider" || got.Activity != "got refactoring" {
		t.Errorf("state = %+v", got)
	}
}

// A probe reads a panel's OSC 7501 records as program_status, the same on
// every runtime: the records of a kitty panel, whose progress kitty may give
// as none, and of an hc panel, with a record below the root.
func TestAProbeReadsThePanelsProgramStatus(t *testing.T) {
	if _, err := exec.LookPath("jq"); err != nil {
		t.Skip("jq is not installed; the probe runs it")
	}
	path := script(t, `jq -c '{status: "idle", activity: (.program_status | tojson)}'`)
	forty := 40
	panels := map[string]struct {
		records []revier.ProgramStatus
		want    string
	}{
		"kitty": {
			[]revier.ProgramStatus{{State: "blocked", Kind: "permission", App: "dtop", Msg: "deploy?"}},
			`[{"id":"","state":"blocked","kind":"permission","app":"dtop","msg":"deploy?"}]`,
		},
		"hc": {
			[]revier.ProgramStatus{{State: "blocked", Kind: "permission", App: "codex"}, {ID: "startup/trust", State: "working", Progress: &forty, App: "codex"}},
			`[{"id":"","state":"blocked","kind":"permission","app":"codex"},{"id":"startup/trust","state":"working","progress":40,"app":"codex"}]`,
		},
	}
	for name, c := range panels {
		got, err := execprobe.New("dtop", path).Inspect(t.Context(), revier.Panel{ID: "3", Command: []string{"dtop"}, ProgramStatus: c.records})
		if err != nil {
			t.Fatalf("%s: Inspect: %v", name, err)
		}
		if got.Activity != c.want {
			t.Errorf("%s: the probe read %s, want %s", name, got.Activity, c.want)
		}
	}
}

// Every failure mode is an error, never a state: the core maps it to unknown.
func TestInspectFailures(t *testing.T) {
	cases := map[string]string{
		"non-zero exit":  `exit 1`,
		"malformed json": `echo '{"status": nope'`,
		"unknown status": `echo '{"status":"tired"}'`,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			p := execprobe.New("aider", script(t, body))
			if _, err := p.Inspect(context.Background(), revier.Panel{Command: []string{"aider"}}); err == nil {
				t.Fatal("want an error")
			}
		})
	}
}

// A hanging probe is cut off well under the refresh interval.
func TestInspectEnforcesTheTimeout(t *testing.T) {
	p := execprobe.New("aider", script(t, `sleep 5; echo '{"status":"idle"}'`)).WithWait(100 * time.Millisecond)
	start := time.Now()
	_, err := p.Inspect(context.Background(), revier.Panel{Command: []string{"aider"}})
	if err == nil {
		t.Fatal("want a timeout error")
	}
	if took := time.Since(start); took > time.Second {
		t.Errorf("Inspect took %s, want the 100ms bound to hold", took)
	}
	if !strings.Contains(err.Error(), "timed out after 100ms") {
		t.Errorf("err = %v, want the bound that was reached", err)
	}
}

// A read that the caller ended is not a probe that was slow: the error names
// what ended it, so the log sends nobody to the probe.
func TestInspectSaysThatTheCallerEndedTheRead(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	p := execprobe.New("aider", script(t, `echo '{"status":"idle"}'`))
	_, err := p.Inspect(ctx, revier.Panel{Command: []string{"aider"}})
	if !errors.Is(err, context.Canceled) || strings.Contains(err.Error(), "timed out") {
		t.Errorf("err = %v, want the cancellation and no timeout", err)
	}
}

// A probe that leaves a process behind in its own session, outside the group
// the timeout kills, still lets Inspect return: the pipe that process holds
// open is abandoned shortly after the probe itself exits.
func TestInspectReturnsWhenAnEscapedGrandchildHoldsThePipe(t *testing.T) {
	if _, err := exec.LookPath("setsid"); err != nil {
		t.Skip("setsid is not installed")
	}
	pidFile := filepath.Join(t.TempDir(), "pid")
	p := execprobe.New("aider", script(t, `setsid sh -c 'echo $$ > `+pidFile+`; exec sleep 30' & echo '{"status":"idle"}'`)).WithWait(time.Second)
	t.Cleanup(func() {
		if b, err := os.ReadFile(pidFile); err == nil {
			if pid, err := strconv.Atoi(strings.TrimSpace(string(b))); err == nil {
				_ = syscall.Kill(pid, syscall.SIGKILL)
			}
		}
	})
	start := time.Now()
	_, _ = p.Inspect(context.Background(), revier.Panel{Command: []string{"aider"}})
	if took := time.Since(start); took > 500*time.Millisecond {
		t.Errorf("Inspect took %s with a grandchild holding stdout, want it back well under the timeout", took)
	}
}

// A probe written for a revier before the protocol's words prints attention
// and running, which read as blocked and working.
func TestInspectReadsTheFormerWords(t *testing.T) {
	for word, want := range map[string]revier.Status{"attention": revier.StatusBlocked, "running": revier.StatusWorking} {
		p := execprobe.New("aider", script(t, `echo '{"status":"`+word+`"}'`))
		got, err := p.Inspect(t.Context(), revier.Panel{Command: []string{"aider"}})
		if err != nil || got.Status != want {
			t.Errorf("%s: state = %+v, %v; want %v", word, got, err, want)
		}
	}
}

// The whole path: a survey over a fake runtime with an aider pane reaches the
// script and shows its answer, and a broken probe leaves other panels intact.
func TestSurveyThroughAScriptProbe(t *testing.T) {
	good := execprobe.New("aider", script(t, `echo '{"status":"blocked","activity":"waiting for you"}'`))
	broken := execprobe.New("goose", script(t, `exit 2`))
	rt := hosttest.NewRuntime("rt")
	rt.Add("session:p", "kitty",
		revier.Panel{ID: "1", Kind: revier.PanelTool, Title: "x", Command: []string{"aider"}},
		revier.Panel{ID: "2", Kind: revier.PanelTool, Title: "y", Command: []string{"goose"}},
	)
	c := &core.Core{Runtime: rt, View: rt, Probes: []revier.AgentProbe{good, broken}}
	p := core.PrepareProject(revier.Project{Name: "p", Targets: []revier.Target{{Name: "home", Home: true,
		Runtime: &revier.Realization{Name: "session:p", Launch: []string{"x"}, Match: revier.Match{Title: "^session:p$"}}}}})
	report := c.Survey(context.Background(), []core.Project{p})
	views := report.Views
	agents := views[0].Agents
	if len(agents) != 2 {
		t.Fatalf("got %d agents, want 2", len(agents))
	}
	if a := agents[0]; a.State.Status != revier.StatusBlocked || a.State.Harness != "aider" || a.State.Activity != "waiting for you" {
		t.Errorf("aider = %+v", a.State)
	}
	if b := agents[1]; b.State.Status != revier.StatusUnknown || b.State.Harness != "goose" {
		t.Errorf("goose = %+v, want unknown with the harness named", b.State)
	}
	if !views[0].WaitsForYou() {
		t.Error("the aider panel's blocked agent should reach the project")
	}
}
