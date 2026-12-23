package tui

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os/exec"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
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

func newVisitor(t *testing.T) *visitor {
	t.Helper()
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
	c := &core.Core{Ledger: &hosttest.FakeLedger{}, NewRemote: func(host string) revier.Remote { return hosttest.NewRemote(host) }}
	v := &visitor{presses: &closing{}}
	v.m = New(c, projects, t.TempDir(), root, cfg, 0, theme.Default(), "").WithPopup().
		WithMachines("here", true, func(ctx context.Context, host string) (*exec.Cmd, io.WriteCloser, error) {
			v.reached, v.ctx = append(v.reached, host), ctx
			return exec.CommandContext(ctx, "true"), v.presses, nil
		})
	return v
}

func (v *visitor) send(msg tea.Msg) tea.Cmd {
	next, cmd := v.m.Update(msg)
	v.m = next.(Model)
	return cmd
}

func (v *visitor) press(k tea.KeyPressMsg) tea.Cmd { return v.send(k) }

var (
	keyAltR  = tea.KeyPressMsg{Code: 'r', Mod: tea.ModAlt}
	keyEnter = tea.KeyPressMsg{Code: tea.KeyEnter}
	keyUp    = tea.KeyPressMsg{Code: tea.KeyUp}
	keyEsc   = tea.KeyPressMsg{Code: tea.KeyEscape}
)

// exitWith is how the process that showed a machine ended.
func exitWith(t *testing.T, status string) error {
	t.Helper()
	return exec.Command("sh", "-c", "exit "+status).Run()
}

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
	v.send(backMsg{host: "buildbox", err: exitWith(t, "91")})
	if v.m.screen != v.m.link {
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
	v.send(backMsg{host: "farbox", err: exitWith(t, "91")})
	v.press(keyEsc)
	v.press(keyAltR)
	v.press(keyEnter)
	if got := strings.Join(v.reached, " "); got != "buildbox farbox farbox" {
		t.Errorf("reached %q, want the machine shown last again", got)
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
	if v.m.errands != before || v.m.screen != v.m.link || v.m.filter != "" || v.m.agents.shown {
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
	v.send(backMsg{host: "buildbox"})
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
	v.send(backMsg{host: "buildbox", err: exitWith(t, "1"), said: "revier: warning: x\nrevier: buildbox: no answer on port 22\n"})
	it, ok := v.m.link.other()
	if !ok || it.host != "buildbox" || it.check.err == nil || it.check.err.Error() != "buildbox: no answer on port 22" {
		t.Fatalf("row = %+v, want buildbox with the reason", it)
	}
	// The version ask sent as the list opened must not hide the reason.
	v.send(checkedMsg{host: "buildbox", ask: 1, version: "1"})
	if it, _ := v.m.link.other(); it.check.err == nil {
		t.Error("an answer to an earlier ask took the reason off the row")
	}
	v.send(tea.BlurMsg{})
	v.send(tea.FocusMsg{})
	if got := strings.Join(v.reached, " "); got != "buildbox buildbox" {
		t.Fatalf("reached %q, want buildbox tried again at the raise", got)
	}
	v.send(backMsg{host: "buildbox", err: exitWith(t, "1")})
	v.send(switchMsg{})
	if len(v.reached) != 3 {
		t.Fatalf("reached %q, want buildbox tried again at a press over the popup", v.reached)
	}
	v.send(backMsg{host: "buildbox", err: exitWith(t, "1")})
	v.press(keyUp)
	v.press(keyEnter)
	v.send(tea.BlurMsg{})
	v.send(tea.FocusMsg{})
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

// A machine that cannot be reached at all stays on the list, with the reason.
func TestAMachineThatCannotBeReachedSaysSo(t *testing.T) {
	v := newVisitor(t)
	v.m = v.m.WithMachines("here", true, func(context.Context, string) (*exec.Cmd, io.WriteCloser, error) {
		return nil, nil, errors.New("no pipe")
	})
	v.press(keyAltR)
	if v.press(keyEnter); v.m.err == nil || v.m.visit.is() {
		t.Errorf("err = %v, visiting %v; want the failure and no visit", v.m.err, v.m.visit.is())
	}
}
