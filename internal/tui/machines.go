package tui

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"strings"
	"sync"

	tea "charm.land/bubbletea/v2"
	"golang.org/x/sys/unix"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/popupswitch"
)

// Another machine in this surface's place: its own revier draws on this
// terminal, and this surface waits until it ends (decisions/0231). A press of
// a desktop key over the popup is then that machine's, and nothing the person
// presses there is kept for a project here.

// LeftForMachines is the status that machine's surface ends with when the
// person asks for the list of machines there: this one opens it.
const LeftForMachines = 91

// Reach is the command that shows the machine called host on this terminal,
// and where each press of a desktop key over it is written, one line each.
// The end of ctx ends it.
type Reach func(ctx context.Context, host string) (*exec.Cmd, io.WriteCloser, error)

// WithMachines lets the surface show another machine in its place. name is
// what this one is called, which the bar says where the list has others.
func (m Model) WithMachines(name string, others bool, reach Reach) Model {
	m.machine, m.others, m.reach = name, others, reach
	return m
}

// WithDesktop makes the surface that of a machine called name on another
// one's desktop. Its key for the machines ends it, with leave called: the list
// is the desktop's.
func (m Model) WithDesktop(name string, leave func()) Model {
	m.machine, m.leaves = name, leave
	return m
}

// visit is the other machine this surface shows, if any. The surface and the
// wait for the next desktop key share it.
type visit struct {
	mu      sync.Mutex
	on      bool
	presses io.WriteCloser
	end     func()
}

func (v *visit) start(presses io.WriteCloser, end func()) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.on, v.presses, v.end = true, presses, end
}

func (v *visit) stop() {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.presses != nil {
		_ = v.presses.Close()
	}
	v.on, v.presses, v.end = false, nil, nil
}

func (v *visit) is() bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.on
}

// takes hands a press to the machine shown, and reports false with none. A
// press that picks an agent or a project names one of this machine: it ends
// the visit, and this surface takes it. The project of the window a raise was
// pressed over is this machine's too, and says nothing there.
func (v *visit) takes(msg core.PopupMessage) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	if !v.on {
		return false
	}
	switch msg.(type) {
	case core.PopupPick:
		v.end()
		return false
	case core.PopupFocused:
		return true
	}
	line, err := popupswitch.Line(msg)
	if err == nil {
		_, err = io.WriteString(v.presses, line+"\n")
	}
	if err != nil {
		// Logs "machine: press" at Warn with err: a desktop key pressed over
		// the machine shown did not reach it, and does nothing.
		slog.Warn("machine: press", "err", err)
	}
	return true
}

// shows is Enter on a machine of the list: the surface as it is for this one,
// another in its place.
type shows struct {
	host string
	here bool
}

func (s shows) apply(m *Model) tea.Cmd {
	if s.here {
		m.screen, m.redial = nil, ""
		return nil
	}
	return m.goTo(s.host)
}

// goTo gives the terminal to the machine's own surface until it ends.
func (m *Model) goTo(host string) tea.Cmd {
	m.redial = ""
	if m.reach == nil {
		return nil
	}
	ctx, end := context.WithCancel(context.Background())
	c, presses, err := m.reach(ctx, host)
	if err != nil {
		end()
		m.err = fail("machine", "", err)
		return nil
	}
	m.link.last = host
	var said bytes.Buffer
	c.Stderr = &said
	m.visit.start(presses, end)
	return Exec(visited{process{c}}, func(err error) tea.Msg {
		end()
		return backMsg{host: host, err: err, said: said.String()}
	})
}

// visited is the process that shows another machine. Once it ended, what was
// typed for that machine and nobody read is dropped: it must not act here.
type visited struct{ process }

func (v visited) Run() error {
	err := v.process.Run()
	if in, ok := v.Stdin.(*os.File); ok {
		_ = unix.IoctlSetInt(int(in.Fd()), unix.TCFLSH, unix.TCIFLUSH)
	}
	return err
}

// backMsg is the end of another machine's surface: err as its process ended,
// and what it wrote to stderr.
type backMsg struct {
	host string
	err  error
	said string
}

// back is this machine again. The person asked for the list of machines there,
// or left it, or the line was lost: then the list says why on its row, and the
// next raise tries the machine again first, since the popup stays on a machine
// until the person leaves it.
func (m Model) back(msg backMsg) (tea.Model, tea.Cmd) {
	m.visit.stop()
	// The marks of the raises over that machine are none for this surface.
	m.core.TakePopupHidden()
	m.errands++
	m.raisedOver = ""
	files := m.reloadAssisted()
	m.sched.askAgain()
	var exit *exec.ExitError
	if msg.err == nil {
		m.screen = nil
		return m, files
	}
	next, list := m.openLink()
	m = next.(Model)
	if errors.As(msg.err, &exit) && exit.ExitCode() == LeftForMachines {
		m.link.hosts.Select(0)
		return m, tea.Batch(files, list)
	}
	why := lastSaid(msg.said)
	if why == nil {
		why = msg.err
	}
	// Logs "machine: lost" at Warn with machine and err: the surface of
	// another machine ended by itself, or never came up.
	slog.Warn("machine: lost", "machine", msg.host, "err", why)
	m.link.lost(msg.host, why)
	m.redial = msg.host
	// Whether the popup is on the screen now, only a survey says.
	m.sched.blur()
	return m, tea.Batch(files, list)
}

// lastSaid is the last line revier wrote about a failure, nil for none.
func lastSaid(stderr string) error {
	var why error
	for l := range strings.Lines(stderr) {
		if said, ok := strings.CutPrefix(strings.TrimSpace(l), "revier: "); ok && !strings.HasPrefix(said, "warning: ") {
			why = errors.New(said)
		}
	}
	return why
}

// lost puts on the machine's row why it could not be shown, in place of the
// ask the screen just sent.
func (s *linkScreen) lost(host string, why error) {
	for i, item := range s.hosts.Items() {
		if it, ok := item.(hostItem); ok && it.host == host && !it.check.self {
			s.asks++
			c := machineCheck{ask: s.asks, answered: true, err: why}
			s.checks[host] = c
			s.hosts.SetItem(i, hostItem{host: host, check: &c})
			s.hosts.Select(i)
		}
	}
}

// machineLead names the machine on the bar, once there is another one to take
// it for.
func (m Model) machineLead() string {
	switch {
	case m.machine == "" || m.screen != nil:
		return ""
	case m.leaves != nil:
		return " " + m.theme.Remote.Render(m.theme.Glyphs.Remote+" "+m.machine) + "  "
	case !m.others:
		return ""
	}
	return " " + m.theme.NameDim.Render(m.machine) + "  "
}
