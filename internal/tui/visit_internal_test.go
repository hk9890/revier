package tui

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/state"
	"github.com/hk9890/revier/internal/theme"
	"github.com/hk9890/revier/pkg/revier"
)

// closing is a buffer that says when it was closed.
type closing struct {
	bytes.Buffer
	closed bool
}

func (c *closing) Close() error { c.closed = true; return nil }

// visitor is the popup over the machines buildbox and farbox, and what it did
// to show one of them.
type visitor struct {
	m       Model
	reached []string
	presses *closing
	ctx     context.Context
}

// noVersion is a machine whose check says nothing a visit reads.
func noVersion(context.Context, string) (string, error) { return "", nil }

func newVisitor(t *testing.T) *visitor {
	t.Helper()
	sshConfig := filepath.Join(t.TempDir(), "config")
	if err := os.WriteFile(sshConfig, []byte("Host router\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("REVIER_SSH_CONFIG", sshConfig)
	root := t.TempDir()
	for _, host := range []string{"buildbox", "farbox"} {
		if err := config.AddMachine(root, host); err != nil {
			t.Fatal(err)
		}
	}
	cfg, projects, err := config.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	c := &core.Core{Ledger: &hosttest.FakeLedger{}}
	v := &visitor{presses: &closing{}}
	v.m = New(c, projects, t.TempDir(), root, cfg, 0, theme.Default(), "").WithPopup().
		WithMachines("here", true, func(ctx context.Context, host string) (*exec.Cmd, io.WriteCloser, error) {
			v.reached, v.ctx = append(v.reached, host), ctx
			return exec.CommandContext(ctx, "true"), v.presses, nil
		}, noVersion)
	return v
}

func (v *visitor) send(msg tea.Msg) tea.Cmd {
	next, cmd := v.m.Update(msg)
	v.m = next.(Model)
	return cmd
}

// raise is a press of the desktop's key on the hidden popup.
func (v *visitor) raise(t *testing.T) {
	t.Helper()
	v.send(tea.BlurMsg{})
	if err := v.m.core.Ledger.MarkPopupHidden(); err != nil {
		t.Fatal(err)
	}
	v.send(tea.FocusMsg{})
}

func (v *visitor) press(k tea.KeyPressMsg) tea.Cmd { return v.send(k) }

var (
	keyAltR  = tea.KeyPressMsg{Code: 'r', Mod: tea.ModAlt}
	keyEnter = tea.KeyPressMsg{Code: tea.KeyEnter}
	keyUp    = tea.KeyPressMsg{Code: tea.KeyUp}
	keyEsc   = tea.KeyPressMsg{Code: tea.KeyEscape}
)

// exitStatus is the end of a process with that status.
type exitStatus int

func (e exitStatus) Error() string { return fmt.Sprintf("exit status %d", int(e)) }
func (e exitStatus) ExitCode() int { return int(e) }

// alt+r Enter goes to the other machine, and alt+r there and Enter here come
// back: the cursor is on the machine that is not on the screen.
func TestAltREnterGoesToTheOtherMachineAndBack(t *testing.T) {
	v := newVisitor(t)
	if lead := v.m.machineLead(); !strings.Contains(lead, "here") {
		t.Errorf("bar = %q, want this machine named", lead)
	}
	v.press(keyAltR)
	if cmd := v.press(keyEnter); cmd == nil || len(v.reached) != 1 || v.reached[0] != "buildbox" {
		t.Fatalf("reached %q, want buildbox", v.reached)
	}
	v.send(backMsg{host: "buildbox", err: exitStatus(LeftForMachines)})
	if v.m.screen != v.m.machines {
		t.Fatal("alt+r there opened no list of machines here")
	}
	v.press(keyEnter)
	if v.m.screen != nil || len(v.reached) != 1 || !v.presses.closed {
		t.Errorf("screen %v, reached %q; want this machine's own list", v.m.screen, v.reached)
	}
	// The machine shown last is the one alt+r Enter goes to next.
	v.press(keyAltR)
	v.press(tea.KeyPressMsg{Code: tea.KeyDown})
	v.press(keyEnter)
	v.send(backMsg{host: "farbox", err: exitStatus(LeftForMachines)})
	v.press(keyEnter)
	v.press(keyAltR)
	v.press(keyEnter)
	if got := strings.Join(v.reached, " "); got != "buildbox farbox farbox" {
		t.Errorf("reached %q, want the machine shown last again", got)
	}
}

// leftFor is a visit to buildbox that alt+r there ended: the list of machines
// is up, with the cursor on this machine.
func leftFor(t *testing.T) *visitor {
	t.Helper()
	v := newVisitor(t)
	v.press(keyAltR)
	v.press(keyEnter)
	v.send(backMsg{host: "buildbox", err: exitStatus(LeftForMachines)})
	return v
}

// Esc on the list goes back to the machine the list was opened from, and so does
// the key that opened it.
func TestEscOnTheMachinesGoesBackToTheOneTheyWereOpenedFrom(t *testing.T) {
	for _, k := range []tea.KeyPressMsg{keyEsc, keyAltR} {
		v := leftFor(t)
		v.press(k)
		if got := strings.Join(v.reached, " "); got != "buildbox buildbox" || !v.m.visit.is() {
			t.Errorf("reached %q after %s, want buildbox shown again", got, k)
		}
	}
}

// A third machine that did not come up, for whatever reason, is no step on the
// way: Esc on the list that stands again still goes back to the first.
func TestEscOnTheMachinesSkipsOneThatDidNotComeUp(t *testing.T) {
	for _, status := range []int{1, FailedThere, NoRevierThere, LeftConnecting, FailedHere} {
		v := leftFor(t)
		v.press(tea.KeyPressMsg{Code: tea.KeyDown})
		v.press(tea.KeyPressMsg{Code: tea.KeyDown})
		v.press(keyEnter)
		v.send(backMsg{host: "farbox", err: exitStatus(status)})
		v.press(keyEsc)
		if got := strings.Join(v.reached, " "); got != "buildbox farbox buildbox" {
			t.Errorf("status %d: reached %q, want buildbox shown again", status, got)
		}
	}
}

// A third machine that came up, and was then lost or failed, is where the person
// was last: Esc on the list goes to this machine, and not to the one they left
// for it. So it does where the lost machine is tried again and does not come up.
func TestEscOnTheMachinesGoesHomeOnceAThirdOneCameUp(t *testing.T) {
	for status, says := range map[int]string{LostThere: "does not answer", FailedOnceUp: "revier failed"} {
		for _, again := range []bool{false, true} {
			v := leftFor(t)
			v.press(tea.KeyPressMsg{Code: tea.KeyDown})
			v.press(tea.KeyPressMsg{Code: tea.KeyDown})
			v.press(keyEnter)
			v.send(backMsg{host: "farbox", err: exitStatus(status), said: "revier: farbox: the connection ended\n"})
			want := "buildbox farbox"
			if again {
				v.raise(t)
				v.send(backMsg{host: "farbox", err: exitStatus(1)})
				want += " farbox"
			}
			if it, _ := v.m.machines.other(); it.host != "farbox" || it.check.err == nil {
				t.Errorf("status %d: row = %+v, want farbox with the reason", status, it)
			} else if text, _ := it.check.state(theme.Default()); !again && text != says {
				t.Errorf("status %d: the row says %q, want %q", status, text, says)
			}
			v.press(keyEsc)
			if got := strings.Join(v.reached, " "); got != want || v.m.screen != nil {
				t.Errorf("status %d, tried again %v: reached %q, screen %v; want %q and this machine's own list", status, again, got, v.m.screen, want)
			}
		}
	}
}

// Esc goes to this machine's own list where the one the list was opened from is
// gone, was left for this one, or did not come up when Esc went back to it.
func TestEscOnTheMachinesGoesHomeWithNoMachineToGoBackTo(t *testing.T) {
	altD := tea.KeyPressMsg{Code: 'd', Mod: tea.ModAlt}
	for name, c := range map[string]struct {
		do      func(*visitor)
		reached string
	}{
		"tried again": {func(v *visitor) {
			v.press(tea.KeyPressMsg{Code: tea.KeyDown})
			v.press(keyEnter)
			v.send(backMsg{host: "buildbox", err: exitStatus(1)})
		}, "buildbox buildbox"},
		"opened here":    {func(v *visitor) { v.press(keyEnter); v.press(keyAltR) }, "buildbox"},
		"taken off":      {func(v *visitor) { v.press(tea.KeyPressMsg{Code: tea.KeyDown}); v.press(altD) }, "buildbox"},
		"cancelled":      {func(v *visitor) { v.press(keyEsc); v.send(backMsg{host: "buildbox", err: exitStatus(LeftConnecting)}) }, "buildbox buildbox"},
		"lost":           {func(v *visitor) { v.press(keyEsc); v.send(backMsg{host: "buildbox", err: exitStatus(1)}) }, "buildbox buildbox"},
		"not begun here": {func(v *visitor) { v.press(keyEsc); v.send(backMsg{host: "buildbox", err: exitStatus(FailedHere)}) }, "buildbox buildbox"},
		"another visited": {func(v *visitor) {
			v.press(keyEnter)
			v.press(keyAltR)
			v.press(keyEnter)
			v.send(backMsg{host: "buildbox", err: exitStatus(1)})
		}, "buildbox buildbox"},
	} {
		t.Run(name, func(t *testing.T) {
			v := leftFor(t)
			c.do(v)
			if v.m.screen != v.m.machines {
				t.Fatal("the list of machines is not up")
			}
			v.press(keyEsc)
			if got := strings.Join(v.reached, " "); got != c.reached || v.m.screen != nil {
				t.Errorf("reached %q, screen %v; want %q and this machine's own list", got, v.m.screen, c.reached)
			}
		})
	}
}

// What the person presses as another machine is shown is meant for it: nothing
// of it is kept for this machine, whose list lies under it.
func TestWhatIsPressedOverAnotherMachineNeverActsHere(t *testing.T) {
	v := newVisitor(t)
	v.press(keyAltR)
	v.press(keyEnter)
	before := v.m.errands
	for _, msg := range []tea.Msg{keyEnter, keyEsc, tea.PasteMsg{Content: "x"}, tea.MouseClickMsg{}, tea.FocusMsg{}, switchMsg{}, goMsg{target: "editor"}, focusedMsg{project: "demo"}} {
		v.send(msg)
	}
	if v.m.errands != before || v.m.screen != v.m.machines || v.m.filter != "" || v.m.agents.shown {
		t.Errorf("a press acted here: errands %d after %d, agents %v", v.m.errands, before, v.m.agents.shown)
	}
	for _, msg := range []core.PopupMessage{core.PopupSwitch{}, core.PopupFocused{Project: "demo"}, core.PopupGo{Target: "editor"}} {
		if !v.m.visit.takes(msg) {
			t.Errorf("%T was left for this machine", msg)
		}
	}
	if got := v.presses.String(); got != "switch\ngo editor\n" {
		t.Errorf("the machine was told %q, want the switch and the target key", got)
	}
	// A pick names an agent of this machine: it ends the visit.
	if v.m.visit.takes(core.PopupPick{Agent: "abc"}) || v.ctx.Err() == nil {
		t.Error("a pick of an agent here did not end the visit")
	}
	// The pick is what the surface shows then, and not a lost machine.
	v.send(backMsg{host: "buildbox", err: exitStatus(-1)})
	if v.m.screen != nil || v.m.redial != "" {
		t.Errorf("screen %v, redial %q; want this machine's surface for the pick", v.m.screen, v.m.redial)
	}
	if v.m.visit.takes(core.PopupSwitch{}) {
		t.Error("a press after the visit still goes to the machine")
	}
}

// A line that is lost puts the reason on the machine's row, and the next raise
// of the popup tries that machine again first, until the person leaves it.
func TestALostMachineSaysWhyAndIsTriedAtTheNextRaise(t *testing.T) {
	v := newVisitor(t)
	v.press(keyAltR)
	v.press(keyEnter)
	v.send(backMsg{host: "buildbox", err: exitStatus(1), said: "revier: warning: x\nrevier: buildbox: no answer on port 22\n"})
	it, ok := v.m.machines.other()
	if !ok || it.host != "buildbox" || it.check.err == nil || it.check.err.Error() != "buildbox: no answer on port 22" {
		t.Fatalf("row = %+v, want buildbox with the reason", it)
	}
	// The version ask sent as the list opened must not hide the reason.
	v.send(checkedMsg{host: "buildbox", ask: 1, version: "1"})
	if it, _ := v.m.machines.other(); it.check.err == nil {
		t.Error("an answer to an earlier ask took the reason off the row")
	}
	// A focus that no press of the key gave is the person at work elsewhere.
	v.send(tea.BlurMsg{})
	v.send(tea.FocusMsg{})
	if len(v.reached) != 1 {
		t.Fatalf("reached %q, want no try at a focus alone", v.reached)
	}
	v.raise(t)
	if got := strings.Join(v.reached, " "); got != "buildbox buildbox" {
		t.Fatalf("reached %q, want buildbox tried again at the raise", got)
	}
	v.send(backMsg{host: "buildbox", err: exitStatus(1)})
	v.send(switchMsg{})
	if len(v.reached) != 3 {
		t.Fatalf("reached %q, want buildbox tried again at a press over the popup", v.reached)
	}
	v.send(backMsg{host: "buildbox", err: exitStatus(1)})
	v.press(keyUp)
	v.press(keyEnter)
	v.raise(t)
	if len(v.reached) != 3 || v.m.screen != nil {
		t.Errorf("reached %q, want this machine kept once the person chose it", v.reached)
	}
}

// On another machine's desktop the list of machines is that desktop's: alt+r
// ends the surface for it, and the bar names this machine.
func TestAltROnAnotherDesktopLeaves(t *testing.T) {
	v := newVisitor(t)
	left := false
	v.m = v.m.WithDesktop("box", func() { left = true })
	if lead := v.m.machineLead(); !strings.Contains(lead, "box") {
		t.Errorf("bar = %q, want the machine named", lead)
	}
	cmd := v.press(keyAltR)
	if !left || cmd == nil || v.m.screen != nil {
		t.Fatalf("left %v, screen %v; want the surface to end for the desktop's list", left, v.m.screen)
	}
	if _, quits := cmd().(tea.QuitMsg); !quits {
		t.Error("alt+r did not end the surface")
	}
}

// On another desktop every screen says which machine it is of, in front of its
// title, and no text on it calls that machine this one. This machine's own
// screens name none.
func TestEveryScreenOfAnotherMachineNamesIt(t *testing.T) {
	alt := func(k rune) tea.KeyPressMsg { return tea.KeyPressMsg{Code: k, Mod: tea.ModAlt} }
	pressed := func(keys ...tea.KeyPressMsg) func(*testing.T, *visitor) {
		return func(_ *testing.T, v *visitor) {
			for _, k := range keys {
				v.press(k)
			}
		}
	}
	for name, open := range map[string]func(*testing.T, *visitor){
		"new": pressed(alt('n')), "sessions": pressed(alt('s')), "shutdown": pressed(alt('s'), alt('q')), "pause": pressed(alt('s'), alt('p')),
		"config": pressed(alt('c')), "filter": pressed(alt('f')), "help": pressed(alt('h')), "logs": pressed(alt('l')),
		"the start dialog": func(_ *testing.T, v *visitor) { v.m.openResume(state.ShutDown{At: time.Now()}, true) },
		"a project": func(t *testing.T, v *visitor) {
			file := filepath.Join(t.TempDir(), "demo.toml")
			if err := os.WriteFile(file, []byte("path = \"/p/demo\"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := v.m.proj.open(core.Project{Project: revier.Project{Name: "demo"}, File: file}, v.m.usable); err != nil {
				t.Fatal(err)
			}
			v.m.screen = v.m.proj
		},
	} {
		t.Run(name, func(t *testing.T) {
			for _, away := range []bool{true, false} {
				v := newVisitor(t)
				if away {
					v.m = v.m.WithDesktop("box", func() {})
				}
				v.send(tea.WindowSizeMsg{Width: 80, Height: 200})
				open(t, v)
				if v.m.screen == nil {
					t.Fatal("no screen opened")
				}
				text := ansi.Strip(v.m.View().Content)
				first, _, _ := strings.Cut(text, "\n")
				if named := strings.Contains(first, "box"); named != away || strings.Contains(first, "here") {
					t.Errorf("away %v: first line = %q", away, first)
				}
				if away && strings.Contains(strings.Join(strings.Fields(text), " "), "this machine") {
					t.Errorf("the screen calls box this machine:\n%s", text)
				}
			}
		})
	}
}

// The name in front of a screen's own buttons moves them, and a click still
// finds each: at 80 columns every one of them is on the line.
func TestTheSessionsButtonsStandAfterTheMachinesName(t *testing.T) {
	v := newVisitor(t)
	v.m = v.m.WithDesktop("workstation", func() {})
	v.send(tea.WindowSizeMsg{Width: 80, Height: 24})
	v.press(tea.KeyPressMsg{Code: 's', Mod: tea.ModAlt})
	line := []rune(ansi.Strip(v.m.topLine(80)))
	cells := v.m.barCells()
	if len(cells) != len(v.m.header().buttons) {
		t.Fatalf("%d buttons on %q, want all", len(cells), string(line))
	}
	for i, c := range cells {
		if got := string(line[c.x0:c.x1]); !strings.Contains(got, c.action.label) || v.m.barAt(c.x0+1, 0) != i {
			t.Errorf("button %d is %q at its columns, want %q", i, got, c.action.label)
		}
	}
}

// A long name leaves the bar its buttons.
func TestALongMachineNameLeavesTheBarItsButtons(t *testing.T) {
	for name, named := range map[string]func(Model) Model{
		"laptop": func(m Model) Model {
			return m.WithMachines("laptop-of-the-platform-team-001", true, nil, noVersion)
		},
		"workstation": func(m Model) Model {
			return m.WithDesktop("workstation-in-the-office-of-the-platform-team.internal.example.com", func() {})
		},
	} {
		v := newVisitor(t)
		v.m = named(v.m)
		still := time.Now()
		v.m.now = func() time.Time { return still }
		for _, w := range []int{50, 60, 80} {
			v.send(tea.WindowSizeMsg{Width: w, Height: 14})
			burger := -1
			for page := range v.m.barPages() {
				line, cells := ansi.Strip(v.m.topLine(w)), v.m.barCells()
				last := cells[len(cells)-1]
				if !strings.Contains(line, name) || !strings.Contains(line, "…") || last.action.label != burgerLabel || last.x1 > w || len(cells) < 2 {
					t.Errorf("at %d columns page %d of the top line = %q, want the start of the name, a button and the burger", w, page, line)
				}
				if burger >= 0 && last.x0 != burger {
					t.Errorf("at %d columns the burger moved from %d to %d", w, burger, last.x0)
				}
				burger = last.x0
				v.send(tea.MouseClickMsg{X: burger + 1, Y: 0, Button: tea.MouseLeft})
				v.send(tea.MouseReleaseMsg{X: burger + 1, Y: 0, Button: tea.MouseLeft})
				if turned := v.m.barTurn; turned == page {
					t.Errorf("at %d columns a click on the burger did not turn page %d", w, page)
				}
			}
		}
	}
}

// A screen's title stands between the name and its buttons: on a narrow
// terminal the name gives way for both, and every page keeps its burger.
func TestTheNameLeavesAScreensButtonsTheirRoom(t *testing.T) {
	for _, name := range []string{"workstation", "workstation-in-the-office-of-the-platform-team.internal.example.com"} {
		v := newVisitor(t)
		v.m = v.m.WithDesktop(name, func() {})
		for _, w := range []int{40, 50, 60} {
			v.send(tea.WindowSizeMsg{Width: w, Height: 14})
			v.press(tea.KeyPressMsg{Code: 's', Mod: tea.ModAlt})
			for range v.m.barPages() {
				cells := v.m.barCells()
				if last := cells[len(cells)-1]; last.action.label != burgerLabel || last.x1 > w {
					t.Errorf("at %d columns the top line = %q, want the burger whole", w, ansi.Strip(v.m.topLine(w)))
				}
				v.m.barTurn++
			}
			v.press(keyEsc)
			v.press(keyEsc)
		}
	}
}

// A machine that cannot be reached at all stays on the list, with the reason.
func TestAMachineThatCannotBeReachedSaysSo(t *testing.T) {
	v := newVisitor(t)
	v.m = v.m.WithMachines("here", true, func(context.Context, string) (*exec.Cmd, io.WriteCloser, error) {
		return nil, nil, errors.New("no pipe")
	}, noVersion)
	v.press(keyAltR)
	if v.press(keyEnter); v.m.err == nil || v.m.visit.is() {
		t.Errorf("err = %v, visiting %v; want the failure and no visit", v.m.err, v.m.visit.is())
	}
}

// Once the person turned to something else, nothing goes back to a machine that
// was lost: not after another screen, and not once it is off the list.
func TestALostMachineIsForgottenOnceThePersonMovesOn(t *testing.T) {
	for name, movesOn := range map[string]func(*visitor){
		"the ssh hosts":      func(v *visitor) { v.press(tea.KeyPressMsg{Code: 'n', Mod: tea.ModAlt}) },
		"taken off the list": func(v *visitor) { v.press(tea.KeyPressMsg{Code: 'd', Mod: tea.ModAlt}) },
		"a pick":             func(v *visitor) { v.send(pickMsg{pick: core.PopupPick{Agent: "abc"}}) },
	} {
		t.Run(name, func(t *testing.T) {
			v := newVisitor(t)
			v.press(keyAltR)
			v.press(keyEnter)
			v.send(backMsg{host: "buildbox", err: exitStatus(1)})
			movesOn(v)
			v.raise(t)
			v.send(switchMsg{})
			if len(v.reached) != 1 {
				t.Errorf("reached %q, want buildbox left alone", v.reached)
			}
		})
	}
}

// A machine whose revier came up and failed answers: the row says so, with the
// reason, and does not send the person to look at ssh.
func TestAMachineWhoseRevierFailedIsNotOneThatDoesNotAnswer(t *testing.T) {
	v := newVisitor(t)
	v.press(keyAltR)
	v.press(keyEnter)
	v.send(backMsg{host: "buildbox", err: exitStatus(FailedThere), said: "revier: buildbox: unknown theme \"nope\"\n"})
	it, _ := v.m.machines.other()
	state, _ := it.check.state(theme.Default())
	if state != "revier failed" || !strings.Contains(it.check.err.Error(), "unknown theme") {
		t.Errorf("row says %q, %v; want the failure of its revier", state, it.check.err)
	}
}

// The person who left while the machine was connected to is back on the list,
// on that machine: nothing says that it failed, and no raise goes back to it.
func TestLeavingWhileItConnectsIsNoLostMachine(t *testing.T) {
	v := newVisitor(t)
	v.press(keyAltR)
	v.press(tea.KeyPressMsg{Code: tea.KeyDown})
	v.press(keyEnter)
	v.send(backMsg{host: "farbox", err: exitStatus(LeftConnecting)})
	it, ok := v.m.machines.other()
	if v.m.screen != v.m.machines || !ok || it.host != "farbox" {
		t.Fatalf("screen %v, row %+v; want the list, on farbox", v.m.screen, it)
	}
	if state, _ := it.check.state(theme.Default()); state != "checking…" || v.m.redial != "" {
		t.Errorf("row says %q, redial %q; want farbox asked again and not dialled", state, v.m.redial)
	}
}

// A machine that answers and has no revier says so after Enter too: its row is
// not one that ssh cannot reach.
func TestAMachineWithNoRevierStaysOneAfterEnter(t *testing.T) {
	v := newVisitor(t)
	v.press(keyAltR)
	v.press(keyEnter)
	v.send(backMsg{host: "buildbox", err: exitStatus(NoRevierThere), said: "revier: buildbox: no revier on the PATH of the login shell there\n"})
	it, _ := v.m.machines.other()
	if state, _ := it.check.state(theme.Default()); state != "no revier" || it.check.err.Error() != "buildbox: no revier on the PATH of the login shell there" {
		t.Errorf("row says %q, %v; want no revier, with the reason", state, it.check.err)
	}
}

// A visit that this desktop could not begin says nothing of the machine: its row
// keeps what the machine answered, no machine is asked again, and the footer says
// what is wrong here. The next raise tries the machine again.
func TestAFailureOfThisDesktopLeavesTheMachinesRow(t *testing.T) {
	for _, w := range []int{60, 80, 140} {
		v := newVisitor(t)
		v.send(tea.WindowSizeMsg{Width: w, Height: 24})
		v.press(keyAltR)
		v.send(checkedMsg{host: "buildbox", ask: 1, version: "0.21.0"})
		asked := v.m.machines.asks
		v.press(keyEnter)
		v.send(backMsg{host: "buildbox", err: exitStatus(FailedHere), said: "revier: this desktop cannot show the windows of buildbox: no kitty\n"})
		it, _ := v.m.machines.other()
		if state, _ := it.check.state(theme.Default()); it.host != "buildbox" || state != "revier 0.21.0" || v.m.machines.asks != asked {
			t.Errorf("row of %s says %q after %d asks, want what it answered before and %d", it.host, state, v.m.machines.asks, asked)
		}
		text := ansi.Strip(v.m.View().Content)
		if !strings.Contains(text, "this desktop cannot show") || strings.Contains(text, "does not answer") {
			t.Errorf("at %d columns the screen =\n%s\nwant the desktop's failure in the footer", w, text)
		}
		v.raise(t)
		if got := strings.Join(v.reached, " "); got != "buildbox buildbox" {
			t.Errorf("reached %q, want buildbox tried again at the raise", got)
		}
		if v.send(backMsg{host: "buildbox"}); v.m.err != nil {
			t.Errorf("err = %v after a visit that went well, want none", v.m.err)
		}
	}
}

// A failure of this desktop that does not name the machine says which visit it
// ended, and in the log too.
func TestAFailureOfThisDesktopNamesTheVisit(t *testing.T) {
	v := newVisitor(t)
	v.press(keyAltR)
	v.press(keyEnter)
	v.send(backMsg{host: "buildbox", err: exitStatus(FailedHere), said: "revier: no runtime directory\n"})
	if v.m.err == nil || v.m.err.Error() != "cannot show buildbox: no runtime directory" {
		t.Errorf("err = %v, want the visit named", v.m.err)
	}
}

// The footer that says how to stop a run, or what waits for a save, says that the
// surface of a visit goes back too.
func TestAFooterThatWaitsSaysWhereAVisitEnds(t *testing.T) {
	for visit, want := range map[bool][2]string{
		true:  {"then back; ctrl+c goes back now", "ctrl+c again goes back"},
		false: {"then quitting; ctrl+c quits now", "ctrl+c again quits"},
	} {
		v := newVisitor(t)
		if visit {
			v.m = v.m.WithReturn("laptop")
		}
		v.send(tea.WindowSizeMsg{Width: 120, Height: 24})
		v.m.quits, v.m.sessions.saving = true, true
		if f := ansi.Strip(v.m.footer()); !strings.Contains(f, want[0]) {
			t.Errorf("visit %v: footer over a save = %q, want %q", visit, f, want[0])
		}
		v.m.shut.running, v.m.shut.walk.cancelled = true, true
		if f := ansi.Strip(v.m.footer()); !strings.Contains(f, want[1]) {
			t.Errorf("visit %v: footer over a shutdown = %q, want %q", visit, f, want[1])
		}
	}
}

// The keys of another machine's targets are bound on the desktop that shows it
// from that desktop's own configuration: a changed key there names no install.
func TestAChangedKeyOnAnotherDesktopNamesNoInstall(t *testing.T) {
	for away, want := range map[bool]string{false: setupKeysNote, true: ""} {
		v := newVisitor(t)
		if away {
			v.m = v.m.WithDesktop("box", func() {})
		}
		v.press(tea.KeyPressMsg{Code: 'c', Mod: tea.ModAlt})
		for _, k := range []tea.KeyPressMsg{{Code: tea.KeyDown}, {Code: tea.KeyDown}, keyEnter, {Code: 'u', Mod: tea.ModCtrl}} {
			v.press(k)
		}
		v.m.config.chord.SetValue("f9")
		v.press(keyEnter)
		if v.m.said != want {
			t.Errorf("away %v: note = %q, want %q", away, v.m.said, want)
		}
	}
}

// On another desktop, the end of the surface would end a clone it runs, and a
// target key before the first rows would act on a row nobody saw.
func TestASurfaceOnAnotherDesktopLosesNoWorkAndGuessesNoRow(t *testing.T) {
	v := newVisitor(t)
	left := false
	v.m = v.m.WithDesktop("box", func() { left = true })
	v.m.cloning = "shop"
	if v.press(keyAltR); left || v.m.err == nil || !strings.Contains(v.m.err.Error(), "shop") {
		t.Errorf("left %v, err %v; want the clone named and the surface kept", left, v.m.err)
	}
	before := v.m.errands
	if v.send(goMsg{target: "editor"}); v.m.errands != before {
		t.Error("a target key before the first survey acted on a row")
	}
}

// The key that opens the popup is the one of the desktop the person sits at, and
// the trigger key of the machine the popup shows is on that machine's: neither
// the bar nor the help names it. A click still switches the lists.
func TestThePopupOfAnotherMachineNamesNoTriggerKeyOfIts(t *testing.T) {
	for away, named := range map[bool]bool{false: true, true: false} {
		v := newVisitor(t)
		v.m = v.m.WithPopup()
		if away {
			v.m = v.m.WithDesktop("box", func() {})
		}
		v.m.config.ui.TriggerKey = "alt+f8"
		v.send(tea.WindowSizeMsg{Width: 160, Height: 400})
		bar := ansi.Strip(v.m.topLine(160))
		first := map[bool]string{false: "alt+ agents f8 · new n ", true: "box   agents · alt+ new n "}[away]
		if !strings.Contains(bar, first) || strings.Contains(bar, "f8") != named {
			t.Errorf("away %v: bar = %q, want %q", away, bar, first)
		}
		for _, width := range []int{60, 80, 160} {
			v.send(tea.WindowSizeMsg{Width: width, Height: 400})
			line := []rune(ansi.Strip(v.m.topLine(width)))
			for i, c := range v.m.barCells() {
				if c.x1 > len(line) {
					t.Fatalf("away %v, %d columns: button %d ends at column %d of %d", away, width, i, c.x1, len(line))
				}
				if got := string(line[c.x0:c.x1]); !strings.HasPrefix(got, " "+c.action.label) {
					t.Errorf("away %v, %d columns: button %d is %q at its columns, want %q", away, width, i, got, c.action.label)
				}
			}
		}
		at := v.m.barCells()[0]
		next, _ := at.action.run(v.m)
		if !next.(Model).agents.shown {
			t.Errorf("away %v: the button does not switch", away)
		}

		v.press(tea.KeyPressMsg{Code: 'h', Mod: tea.ModAlt})
		help := ansi.Strip(v.m.View().Content)
		if strings.Contains(help, "f8") != named || !strings.Contains(help, "switch between the projects and the agents") {
			t.Errorf("away %v: help names the trigger key: %v, want %v:\n%s", away, !named, named, help)
		}
	}
}
