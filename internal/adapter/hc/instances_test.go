// What Instances costs and how it reads hc's terminal list, against a core
// the test serves itself. No recorded output and no hc, so the default layer
// runs it.
package hc_test

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/hk9890/revier/internal/adapter/hc"
	"github.com/hk9890/revier/internal/testenv"
	"github.com/hk9890/revier/pkg/revier"
)

// One hello and one terminal.list, whatever the project count.
func TestInstancesCostOneHelloAndOneListWhateverTheProjectCount(t *testing.T) {
	const projects = 90
	c, sock := newCore(t)
	for i := range projects {
		for p := range 2 {
			c.add(&fakeTerminal{Address: fmt.Sprintf("t%d%d", i, p), State: "live", Labels: map[string]string{
				"revier.instance": fmt.Sprintf("%016x", i), "revier.name": fmt.Sprintf("project-%d", i), "revier.panel": fmt.Sprint(p),
			}})
		}
	}

	got, err := (&hc.Host{Socket: sock}).Instances(t.Context())
	if err != nil {
		t.Fatalf("Instances: %v", err)
	}
	if len(got) != projects {
		t.Fatalf("got %d instances, want %d", len(got), projects)
	}
	if calls := c.called(); !slices.Equal(calls, []string{"hello", "terminal.list"}) {
		t.Errorf("hc asked %q, want one hello and one terminal.list", calls)
	}
}

// Terminals that share an instance label are one instance, its panels in
// their order; a terminal made by hand is one of its own; a finished one, and
// one on another machine, are left out.
func TestInstancesGroupTheTerminalsByTheirInstanceLabel(t *testing.T) {
	c, sock := newCore(t)
	label := func(panel string) map[string]string {
		return map[string]string{"revier.instance": "0a1b2c3d4e5f6a7b", "revier.name": "home", "revier.panel": panel, "revier_target": "agent"}
	}
	c.add(&fakeTerminal{Address: "t2", State: "live", PID: 20, Argv: []string{"/bin/sh"}, Cwd: "/p", Labels: label("1")})
	c.add(&fakeTerminal{Address: "t1", State: "live", PID: 10, Argv: []string{"sh", "-c", "claude"}, Cwd: "/p", Title: "✳ Claude",
		Labels: label("0"), Foreground: map[string]any{"pid": 11, "name": "claude", "argv": []string{"claude"}, "cwd": "/p/sub"}})
	c.add(&fakeTerminal{Address: "t3", Name: "scratch", State: "live", PID: 30, Argv: []string{"htop"}, Cwd: "/"})
	c.add(&fakeTerminal{Address: "t4", State: "live", PID: 40, Argv: []string{"vim"}, Cwd: "/"})
	c.add(&fakeTerminal{Address: "t5", State: "finished", Argv: []string{"true"}, Labels: label("2")})
	c.add(&fakeTerminal{Address: "box/t1", State: "live", PID: 50, Argv: []string{"sh"}})

	h := &hc.Host{Socket: sock}
	h.SetProcRoot(t.TempDir())
	got, err := h.Instances(t.Context())
	if err != nil {
		t.Fatalf("Instances: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("got %d instances, want home and the two by hand: %+v", len(got), got)
	}
	home := got[0]
	if want := (revier.TargetRef{Host: "hc", ID: "core1/0a1b2c3d4e5f6a7b", Title: "home"}); home.Ref != want || home.Title != "home" {
		t.Errorf("home = %+v titled %q, want %+v", home.Ref, home.Title, want)
	}
	if len(home.Panels) != 2 {
		t.Fatalf("home panels = %+v, want t1 and t2", home.Panels)
	}
	agent, shell := home.Panels[0], home.Panels[1]
	if agent.ID != "t1" || agent.Kind != revier.PanelTool || agent.PID != 11 || agent.Title != "✳ Claude" ||
		!slices.Equal(agent.Command, []string{"claude"}) || agent.Dir != "/p/sub" || agent.Tab != "" {
		t.Errorf("agent panel = %+v, want t1 running its foreground claude, pid 11, in /p/sub", agent)
	}
	if len(agent.Vars) != 1 || agent.Vars["revier_target"] != "agent" {
		t.Errorf("agent vars = %v, want revier_target alone: revier's own labels are not vars", agent.Vars)
	}
	if shell.ID != "t2" || shell.Kind != revier.PanelShell || shell.PID != 20 || shell.Dir != "/p" {
		t.Errorf("shell panel = %+v, want t2, a shell with no foreground read yet, pid 20, in /p", shell)
	}
	if named, bare := got[1], got[2]; named.Title != "scratch" || named.Ref.ID != "core1/t3" ||
		bare.Title != "t4" || bare.Ref.ID != "core1/t4" || len(bare.Panels) != 1 || bare.Panels[0].ID != "t4" {
		t.Errorf("by hand = %+v and %+v, want t3 titled by its name and t4 by its address", named, bare)
	}
}

// hc reports the leader of a terminal's foreground group. Where that is a
// shell that runs an agent without exec, the panel is the agent, by the
// command and pid the Claude probe finds it by. A shell that runs a job in a
// group of its own, and one that runs nothing, stay a shell.
func TestAnAgentAScriptRunsWithoutExecIsThePanel(t *testing.T) {
	root := t.TempDir()
	for _, p := range []struct {
		pid, pgrp int
		cmdline   string
		children  string
	}{
		{10, 10, "/bin/sh\x00/x/agent.sh\x00", "11 "},
		{11, 10, "claude\x00", ""},
		{20, 20, "-zsh\x00", "21 "},
		{21, 21, "sleep\x00100\x00", ""},
		{30, 30, "/bin/bash\x00", ""},
	} {
		id := strconv.Itoa(p.pid)
		for _, dir := range []string{filepath.Join("task", id), "fd"} {
			if err := os.MkdirAll(filepath.Join(root, id, dir), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		for _, fd := range []string{"0", "1"} {
			if err := os.Symlink("/dev/pts/5", filepath.Join(root, id, "fd", fd)); err != nil {
				t.Fatal(err)
			}
		}
		for name, body := range map[string]string{
			"cmdline": p.cmdline, "stat": fmt.Sprintf("%d (x) S 1 %d 1 5 %d", p.pid, p.pgrp, p.pgrp),
			filepath.Join("task", id, "children"): p.children,
		} {
			if err := os.WriteFile(filepath.Join(root, id, name), []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := os.Symlink("/p/sub", filepath.Join(root, "11", "cwd")); err != nil {
		t.Fatal(err)
	}
	c, sock := newCore(t)
	c.add(&fakeTerminal{Address: "t1", State: "live", PID: 10, Argv: []string{"/x/agent.sh"}, Cwd: "/p",
		Foreground: map[string]any{"pid": 10, "argv": []string{"/bin/sh", "/x/agent.sh"}, "cwd": "/p"}})
	c.add(&fakeTerminal{Address: "t2", State: "live", PID: 20, Argv: []string{"-zsh"}, Cwd: "/p"})
	c.add(&fakeTerminal{Address: "t3", State: "live", PID: 30, Argv: []string{"/bin/bash"}, Cwd: "/p"})

	h := &hc.Host{Socket: sock}
	h.SetProcRoot(root)
	got, err := h.Instances(t.Context())
	if err != nil {
		t.Fatalf("Instances: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("got %d instances, want t1, t2 and t3", len(got))
	}
	agent := got[0].Panels[0]
	if agent.Kind != revier.PanelTool || agent.PID != 11 || !agent.Runs("claude") || agent.Dir != "/p/sub" {
		t.Errorf("t1 = %+v, want claude on pid 11 in /p/sub", agent)
	}
	for i, pid := range []int{20, 30} {
		if p := got[i+1].Panels[0]; p.Kind != revier.PanelShell || p.PID != pid || p.Dir != "/p" {
			t.Errorf("%s = %+v, want the shell on pid %d in /p", p.ID, p, pid)
		}
	}
}

// A terminal's OSC 7501 records reach its panel unread: the root record as
// the id "", then each record below it. A child that names no app has its
// parent's. A terminal whose program reported nothing,
// with no fields or null ones, carries none.
func TestAPanelCarriesItsTerminalsProgramStatus(t *testing.T) {
	c, sock := newCore(t)
	c.add(&fakeTerminal{Address: "t1", State: "live", Argv: []string{"codex"},
		Status:  json.RawMessage(`{"state": "blocked", "kind": "permission", "app": "codex", "title": "Größe", "msg": "deploy?"}`),
		Records: json.RawMessage(`{"startup/trust": {"state": "working", "progress": 40}}`)})
	c.add(&fakeTerminal{Address: "t2", State: "live", Argv: []string{"sh"}})
	c.add(&fakeTerminal{Address: "t3", State: "live", Argv: []string{"sh"}, Status: json.RawMessage(`null`), Records: json.RawMessage(`null`)})

	got, err := (&hc.Host{Socket: sock}).Instances(t.Context())
	if err != nil {
		t.Fatalf("Instances: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("got %d instances, want t1, t2 and t3", len(got))
	}
	forty := 40
	want := []revier.ProgramStatus{
		{ID: "", State: "blocked", Kind: "permission", App: "codex", Title: "Größe", Msg: "deploy?"},
		{ID: "startup/trust", State: "working", Progress: &forty, App: "codex"},
	}
	if records := got[0].Panels[0].ProgramStatus; !reflect.DeepEqual(records, want) {
		line, _ := json.Marshal(records)
		t.Errorf("t1 records = %s, want the blocked root and the working child", line)
	}
	for _, in := range got[1:] {
		if records := in.Panels[0].ProgramStatus; records != nil {
			t.Errorf("%s records = %+v, want none", in.Panels[0].ID, records)
		}
	}
}

// A record that does not decode, as one with a fraction for its progress or
// a number for its kind, is left out of its panel alone: the listing keeps
// every terminal, and the panel the other records.
func TestARecordThatDoesNotDecodeFailsNoListing(t *testing.T) {
	c, sock := newCore(t)
	c.add(&fakeTerminal{Address: "t1", State: "live", Argv: []string{"codex"},
		Status:  json.RawMessage(`{"state": "working", "app": "codex"}`),
		Records: json.RawMessage(`{"a": {"state": "working", "progress": 40.5}, "b": {"state": "blocked", "kind": 3}, "c": {"state": "done"}}`)})
	c.add(&fakeTerminal{Address: "t2", State: "live", Argv: []string{"sh"},
		Status: json.RawMessage(`{"state": 1}`), Records: json.RawMessage(`"none"`)})

	got, err := (&hc.Host{Socket: sock}).Instances(t.Context())
	if err != nil {
		t.Fatalf("Instances = %v, want the listing", err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d instances, want t1 and t2", len(got))
	}
	want := []revier.ProgramStatus{{ID: "", State: "working", App: "codex"}, {ID: "c", State: "done", App: "codex"}}
	if records := got[0].Panels[0].ProgramStatus; !reflect.DeepEqual(records, want) {
		line, _ := json.Marshal(records)
		t.Errorf("t1 records = %s, want the root and c", line)
	}
	if records := got[1].Panels[0].ProgramStatus; records != nil {
		t.Errorf("t2 records = %+v, want none", records)
	}
}

// A revier.instance label that is no instance id, as one a user set by hand,
// makes no instance: each terminal that carries it is one of its own, by its
// address, and its ref reaches it.
func TestALabelThatIsNoInstanceIDIsATerminalOfItsOwn(t *testing.T) {
	c, sock := newCore(t)
	for _, address := range []string{"t1", "t2"} {
		c.add(&fakeTerminal{Address: address, State: "live", Labels: map[string]string{"revier.instance": "test", "revier.name": "mine"}})
	}
	h := &hc.Host{Socket: sock}
	got, err := h.Instances(t.Context())
	if err != nil {
		t.Fatalf("Instances: %v", err)
	}
	if len(got) != 2 || got[0].Ref.ID != "core1/t1" || got[1].Ref.ID != "core1/t2" || len(got[0].Panels) != 1 {
		t.Fatalf("instances = %+v, want t1 and t2, each of its own", got)
	}
	if _, err := h.ReadPanel(t.Context(), got[0].Ref, "t1"); err != nil {
		t.Errorf("ReadPanel of t1 by its ref = %v", err)
	}
	if err := h.Close(t.Context(), got[0].Ref); err != nil {
		t.Fatalf("Close of t1 by its ref = %v", err)
	}
	if live := c.live(); !slices.Equal(live, []string{"t2"}) {
		t.Errorf("after Close live = %q, want t2", live)
	}
}

// The probe takes herdr-core, or an hc that links to it, and never runs
// either; an hc that is another program, such as Holochain's CLI, is not
// herdr-core.
func TestProbeTakesHerdrCoreAlone(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "none.sock")
	for name, dir := range map[string]string{"herdr-core": fakeBin(t, "herdr-core"), "an hc link": hcLink(t)} {
		t.Setenv("PATH", dir)
		if err := (&hc.Host{Socket: sock}).Probe(t.Context()); err != nil || ran(dir) {
			t.Errorf("Probe with %s = %v, ran it %v; want nil, not run", name, err, ran(dir))
		}
	}
	other := fakeBin(t, "hc")
	t.Setenv("PATH", other)
	if err := (&hc.Host{Socket: sock}).Probe(t.Context()); !errors.As(err, new(*hc.Unusable)) || !strings.Contains(err.Error(), "the hc there is another program") {
		t.Errorf("Probe with another hc = %v, want it refused", err)
	}
	if _, err := (&hc.Host{}).AttachCommand(home); err == nil {
		t.Error("AttachCommand with another hc passed")
	}
	if ran(other) {
		t.Error("the probe ran hc")
	}
}

// No core is no instances, not an error: Open starts one.
func TestInstancesWithNoCoreAreNone(t *testing.T) {
	t.Setenv("PATH", fakeBin(t, "herdr-core"))
	got, err := (&hc.Host{Socket: filepath.Join(t.TempDir(), "none.sock")}).Instances(t.Context())
	if err != nil || got != nil {
		t.Errorf("Instances = %+v, %v; want none and no error", got, err)
	}
}

// A core that restarts takes its socket away and leaves its programs to its
// holder, which listens beside it: the listing fails, since no instances would
// read as every workspace closed (decisions/0206). After a stop, no holder
// listens, also where a killed one left its socket file.
func TestInstancesOfACoreThatRestartsAreUnknown(t *testing.T) {
	t.Setenv("PATH", fakeBin(t, "herdr-core"))
	dir := testenv.SocketDir(t)
	h := &hc.Host{Socket: filepath.Join(dir, "s.sock")}
	for _, name := range []string{"s.holder.sock", "s.holder.b4e3a170.sock"} {
		holder, err := net.Listen("unix", filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if got, err := h.Instances(t.Context()); !errors.Is(err, revier.ErrRuntimeAway) || !strings.Contains(err.Error(), "run hc server start") {
			t.Errorf("Instances with a holder on %s = %+v, %v; want the restart as the error", name, got, err)
		}
		if err := h.Probe(t.Context()); !errors.Is(err, revier.ErrRuntimeAway) {
			t.Errorf("Probe with a holder on %s = %v, want the restart as the error", name, err)
		}
		holder.(*net.UnixListener).SetUnlinkOnClose(false)
		if err := holder.Close(); err != nil {
			t.Fatal(err)
		}
		if got, err := h.Instances(t.Context()); err != nil || got != nil {
			t.Errorf("Instances with a dead holder's %s = %+v, %v; want none and no error", name, got, err)
		}
	}
	// A holder too busy to take the connection is there.
	busy, err := syscall.Socket(syscall.AF_UNIX, syscall.SOCK_STREAM|syscall.SOCK_CLOEXEC, 0)
	if err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(dir, "s.holder.5e6f7a8b.sock")
	if err := errors.Join(syscall.Bind(busy, &syscall.SockaddrUnix{Name: name}), syscall.Listen(busy, 0)); err != nil {
		t.Fatal(err)
	}
	for i := range 4 {
		if _, err := h.Instances(t.Context()); err == nil {
			t.Errorf("listing %d with a holder that takes no connection = no error, want the core away", i+1)
		}
	}
	_ = syscall.Close(busy)
	// Without hc, nothing can start the core again: the listing says so first.
	alone, err := net.Listen("unix", filepath.Join(dir, "s.holder.0a1b2c3d.sock"))
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", t.TempDir())
	if _, err := h.Instances(t.Context()); !errors.As(err, new(*hc.Unusable)) {
		t.Errorf("Instances with a holder and no hc = %v, want hc said not installed", err)
	}
	_ = alone.Close()
	t.Setenv("PATH", fakeBin(t, "herdr-core"))
	// The holder of another session in the same directory is not this core's.
	other, err := net.Listen("unix", filepath.Join(dir, "other.holder.b4e3a170.sock"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = other.Close() }()
	if got, err := h.Instances(t.Context()); err != nil || got != nil {
		t.Errorf("Instances beside another session's holder = %+v, %v; want none and no error", got, err)
	}
}

// A core that takes the connection and answers nothing, as a stopped process
// does, fails the call long before the caller's own deadline.
func TestACoreThatHangsFailsTheCallSoon(t *testing.T) {
	hc.SetHelloWait(t, 50*time.Millisecond)
	sock := socketFile(t)
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	_, err = (&hc.Host{Socket: sock}).Instances(ctx)
	if err == nil || !strings.Contains(err.Error(), "hc hello: no answer in 50ms") || ctx.Err() != nil {
		t.Errorf("Instances = %v, with the caller's context at %v; want no answer in 50ms", err, ctx.Err())
	}
}

// The wait for the hello bounds the hello alone: a call after it takes as long
// as the caller's context lets it.
func TestACallSlowerThanTheHelloWaitIsAnswered(t *testing.T) {
	c, sock := newCore(t)
	c.add(&fakeTerminal{Address: "t1", State: "running", Labels: map[string]string{"revier.instance": "0123456789abcdef"}})
	c.killDelay = 600 * time.Millisecond
	hc.SetHelloWait(t, 300*time.Millisecond)
	if err := (&hc.Host{Socket: sock}).Request(t.Context(), "terminal.kill", map[string]any{"terminal": "t1"}, nil); err != nil {
		t.Errorf("a kill that takes 600ms = %v, want it answered", err)
	}
}

// Where hc is not installed, every call that needs a core fails with the one
// error that says so and where to get it, a listing too: no instances would
// read as every workspace closed.
func TestWithNoHcEveryCallSaysWhereToGetIt(t *testing.T) {
	testenv.NoTools(t)
	h := &hc.Host{Socket: filepath.Join(t.TempDir(), "none.sock")}
	const want = "hc is not installed: herdr-core not found on PATH; install hc " + hc.Version + " from https://github.com/herdrdev/herdr-core"
	for name, call := range map[string]func() error{
		"Probe":     func() error { return h.Probe(t.Context()) },
		"Instances": func() error { _, err := h.Instances(t.Context()); return err },
		"Open": func() error {
			_, err := h.Open(t.Context(), revier.Realization{Name: "home"})
			return err
		},
		"OpenTab": func() error {
			_, err := h.OpenTab(t.Context(), home, revier.Realization{Launch: []string{"sh"}}, nil)
			return err
		},
		"AttachCommand": func() error { _, err := h.AttachCommand(home); return err },
	} {
		if err := call(); err == nil || err.Error() != want {
			t.Errorf("%s = %v, want %q", name, err, want)
		}
	}
}

// A core of another protocol generation, one that answers the hello and one
// that refuses it, and one with a method missing are refused by every call,
// with what is wrong and where to get an hc that works.
func TestACoreTooOldOrTooNewSaysWhereToGetOneThatWorks(t *testing.T) {
	t.Setenv("PATH", fakeBin(t, "herdr-core"))
	const fix = "; install hc " + hc.Version + " from https://github.com/herdrdev/herdr-core, then run hc server restart"
	for name, tc := range map[string]struct{ answer, want string }{
		"another generation": {`{"result":{"generation":2,"version":"9.0.0"}}`, "hc 9.0.0 speaks protocol generation 2, and revier speaks 1" + fix},
		"refuses the hello":  {`{"error":{"message":"no such generation","data":{"kind":"unsupported"}}}`, "hc hello: no such generation (unsupported)" + fix},
		"a missing method":   {`{"result":{"generation":1,"version":"0.0.1","methods":["hello"]}}`, "hc 0.0.1 has no terminal.run method, which revier calls" + fix},
	} {
		sock := filepath.Join(testenv.SocketDir(t), "s.sock")
		ln, err := net.Listen("unix", sock)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = ln.Close() })
		go func() {
			for {
				conn, err := ln.Accept()
				if err != nil {
					return
				}
				_, _ = bufio.NewReader(conn).ReadBytes('\n')
				_, _ = conn.Write([]byte(tc.answer + "\n"))
			}
		}()
		h := &hc.Host{Socket: sock}
		if err := h.Probe(t.Context()); err == nil || err.Error() != tc.want {
			t.Errorf("%s: Probe = %v, want %q", name, err, tc.want)
		}
		if _, err := h.Instances(t.Context()); !errors.As(err, new(*hc.Unusable)) {
			t.Errorf("%s: Instances = %v, want it refused the same", name, err)
		}
	}
}

// A core that lacks a feature SendText types with, framed mode, the attach
// or automatic input, is refused by the probe, which names it; a socket
// nobody listens on is not.
func TestProbeRefusesACoreThatLacksWhatTheHostNeeds(t *testing.T) {
	t.Setenv("PATH", fakeBin(t, "herdr-core"))

	c, sock := newCore(t)
	if err := (&hc.Host{Socket: sock}).Probe(t.Context()); err != nil {
		t.Errorf("Probe of a core with all it needs = %v", err)
	}
	for _, missing := range []string{"framed", "attach", "automatic_input"} {
		c.mu.Lock()
		c.features = slices.DeleteFunc([]string{"framed", "attach", "automatic_input"}, func(f string) bool { return f == missing })
		c.mu.Unlock()
		if err := (&hc.Host{Socket: sock}).Probe(t.Context()); err == nil || !strings.Contains(err.Error(), missing) {
			t.Errorf("Probe of a core with no %s = %v, want it named", missing, err)
		}
	}
	if err := (&hc.Host{Socket: filepath.Join(t.TempDir(), "none.sock")}).Probe(t.Context()); err != nil {
		t.Errorf("Probe with no core running = %v, want nil", err)
	}
}

// The socket is the one hc's CLI would use: HC_SOCKET, else the session's in
// the runtime directory, else beside the session's state.
func TestTheSocketIsTheOneHcWouldUse(t *testing.T) {
	t.Setenv("HC_SOCKET", "/x/s.sock")
	t.Setenv("HC_SESSION", "")
	t.Setenv("XDG_RUNTIME_DIR", "/run/me")
	if got := hc.SocketPath(); got != "/x/s.sock" {
		t.Errorf("with HC_SOCKET: %s", got)
	}
	t.Setenv("HC_SOCKET", "")
	if got := hc.SocketPath(); got != "/run/me/herdr-core/default.sock" {
		t.Errorf("with a runtime dir: %s", got)
	}
	t.Setenv("HC_SESSION", " work ")
	if got := hc.SocketPath(); got != "/run/me/herdr-core/work.sock" {
		t.Errorf("with a session: %s", got)
	}
	if _, err := os.Stat(fmt.Sprintf("/run/user/%d", os.Getuid())); err == nil {
		return // the state directory is used only on a machine with no /run/user
	}
	t.Setenv("XDG_RUNTIME_DIR", "")
	t.Setenv("XDG_STATE_HOME", "/st")
	if got := hc.SocketPath(); got != "/st/herdr-core/work/work.sock" {
		t.Errorf("with no runtime dir: %s", got)
	}
}

// ran reports whether the fakeBin in dir was run.
func ran(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, "ran"))
	return err == nil
}
