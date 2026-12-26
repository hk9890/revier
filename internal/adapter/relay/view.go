package relay

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"sync"
	"time"

	"github.com/hk9890/revier/internal/plain"
	"github.com/hk9890/revier/pkg/revier"
)

// pingEvery is how often the view asks whether the line still carries an
// answer, and silence how long it takes none for a line that is lost.
const (
	pingEvery = 5 * time.Second
	silence   = 15 * time.Second
)

// ErrLost is a call on a line that is gone.
var ErrLost = errors.New("relay: the connection to the desktop is lost")

// View is the view of a revier whose windows are on another machine's desktop.
// It says nothing of an OS window a window host lists, as that host is the
// desktop's: it offers Raise in its place. It finds no panel of a key, opens
// nothing beside a window and closes no rest of a tab: those read the terminal
// the command runs in, which is not here.
type View struct {
	host string
	conn net.Conn
	lost chan struct{}

	machine string
	popup   bool
	visit   string
	presses chan string

	mu      sync.Mutex
	next    int
	pending map[int]chan answer
	heard   time.Time
	gone    bool
}

// Dial connects to the desktop over the socket ssh forwards, greets it, and
// removes the socket's file: the connection is the only one. host is the name
// of the runtime whose refs the view takes.
func Dial(ctx context.Context, socket, host, build string) (*View, error) {
	var d net.Dialer
	conn, err := d.DialContext(ctx, "unix", socket)
	_ = os.Remove(socket)
	if err != nil {
		return nil, fmt.Errorf("the connection did not carry the desktop's socket; sshd here must allow it (AllowStreamLocalForwarding): %w", err)
	}
	return Greet(ctx, conn, host, build)
}

// Greet is Dial on a connection that is made already.
func Greet(ctx context.Context, conn net.Conn, host, build string) (*View, error) {
	stop := context.AfterFunc(ctx, func() { _ = conn.SetDeadline(time.Now()) })
	r := bufio.NewReader(conn)
	var w welcome
	var err error
	if err = writeLine(conn, hello{Version: Version, Revier: build}); err == nil {
		err = readLine(r, &w)
	}
	if err == nil && w.Err != "" {
		err = errors.New(w.Err)
	}
	if err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("relay: the desktop refused: %w", err)
	}
	stop()
	v := &View{host: host, conn: conn, lost: make(chan struct{}), pending: map[int]chan answer{}, heard: time.Now(),
		machine: w.Machine, popup: w.Popup, visit: plain.Line(w.Visit), presses: make(chan string, 8)}
	go v.read(r)
	go v.beat()
	return v, nil
}

// Machine is what the desktop calls this machine.
func (v *View) Machine() string { return v.machine }

// InPopup reports whether the terminal of this command is the desktop's popup.
func (v *View) InPopup() bool { return v.popup }

// Visit is the desktop's name where a surface there comes back once this command
// ends, and "" where none does.
func (v *View) Visit() string { return v.visit }

// Presses is each press of a desktop key over the popup.
func (v *View) Presses() <-chan string { return v.presses }

// HidePopup takes the desktop's popup off the screen, and RaisePopup brings it
// back.
func (v *View) HidePopup(ctx context.Context) error {
	_, err := v.call(ctx, request{Call: callHidePopup})
	return err
}

func (v *View) RaisePopup(ctx context.Context) error {
	_, err := v.call(ctx, request{Call: callRaisePopup})
	return err
}

// Run runs a target of the desktop's own configuration there, for a project of
// this machine, and reports whether what it shows was in front already.
func (v *View) Run(ctx context.Context, f Facts) (inFront bool, err error) {
	a, err := v.call(ctx, request{Call: callRun, Target: f.Target, Project: f.Name, Path: f.Path, GitURL: f.GitURL})
	return a.InFront, err
}

// Fail tells the desktop why the command ends: what it writes to a terminal
// that a surface had is gone with the surface.
func (v *View) Fail(ctx context.Context, why error) error {
	_, err := v.call(ctx, request{Call: callFailed, Title: why.Error()})
	return err
}

// Lost is closed once the line is gone.
func (v *View) Lost() <-chan struct{} { return v.lost }

func (v *View) read(r *bufio.Reader) {
	for {
		var a answer
		if err := readLine(r, &a); err != nil {
			v.lose(err)
			return
		}
		v.mu.Lock()
		v.heard = time.Now()
		c := v.pending[a.ID]
		delete(v.pending, a.ID)
		v.mu.Unlock()
		if a.Press != "" {
			// A surface that takes no press lets the key go.
			select {
			case v.presses <- a.Press:
			default:
			}
		}
		if c != nil {
			c <- a
		}
	}
}

func (v *View) beat() {
	tick := time.NewTicker(pingEvery)
	defer tick.Stop()
	for {
		select {
		case <-v.lost:
			return
		case <-tick.C:
		}
		v.mu.Lock()
		quiet := time.Since(v.heard)
		v.mu.Unlock()
		if quiet > silence {
			v.lose(errors.New("no answer"))
			return
		}
		go func() { _, _ = v.call(context.Background(), request{Call: callPing}) }()
	}
}

// lose ends the line. It logs a WARN "relay lost" with err, once.
func (v *View) lose(err error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.gone {
		return
	}
	v.gone = true
	slog.Warn("relay lost", "err", err)
	close(v.lost)
	_ = v.conn.Close()
}

// call sends q and waits for its answer: as long as its call takes at most,
// and not at all once the line is lost.
func (v *View) call(ctx context.Context, q request) (answer, error) {
	ctx, cancel := context.WithTimeout(ctx, waitOf(q.Call))
	defer cancel()
	c := make(chan answer, 1)
	v.mu.Lock()
	if v.gone {
		v.mu.Unlock()
		return answer{}, ErrLost
	}
	v.next++
	q.ID = v.next
	v.pending[q.ID] = c
	// A line that takes no bytes is as lost as one that gives none.
	_ = v.conn.SetWriteDeadline(time.Now().Add(callWait))
	err := writeLine(v.conn, q)
	v.mu.Unlock()
	if err != nil {
		v.lose(err)
		return answer{}, ErrLost
	}
	select {
	case a := <-c:
		if a.Err != "" {
			return a, errors.New(a.Err)
		}
		return a, nil
	case <-v.lost:
		return answer{}, ErrLost
	case <-ctx.Done():
		v.mu.Lock()
		delete(v.pending, q.ID)
		v.mu.Unlock()
		return answer{}, fmt.Errorf("relay: %s: the desktop did not answer: %w", q.Call, ctx.Err())
	}
}

func (v *View) Name() string { return "relay" }

func (v *View) Probe(context.Context) error {
	select {
	case <-v.lost:
		return ErrLost
	default:
		return nil
	}
}

func (v *View) Capabilities() revier.Capabilities { return revier.Capabilities{} }

func (v *View) ref(id string) revier.TargetRef {
	if id == "" {
		return revier.TargetRef{}
	}
	return revier.TargetRef{Host: v.host, ID: id}
}

func (v *View) Show(ctx context.Context, inst revier.Instance, open bool) (bool, error) {
	q := request{Call: callShow, Ref: inst.Ref.ID, Title: inst.Title, Open: open}
	for _, p := range inst.Panels {
		q.Panels = append(q.Panels, panel{ID: p.ID, Tab: p.Tab, Kind: p.Vars[revier.PanelKindVar]})
	}
	a, err := v.call(ctx, q)
	return a.Opened, err
}

func (v *View) Focus(ctx context.Context, ref revier.TargetRef) error {
	_, err := v.call(ctx, request{Call: callFocus, Ref: ref.ID})
	return err
}

// Raise brings the OS window that shows the instance to the front. The window
// is found by the title Show gave it, which ref carries.
func (v *View) Raise(ctx context.Context, ref revier.TargetRef) error {
	_, err := v.call(ctx, request{Call: callRaise, Ref: ref.ID, Title: ref.Title})
	return err
}

func (v *View) Focused(ctx context.Context) (revier.TargetRef, error) {
	a, err := v.call(ctx, request{Call: callFocused})
	return v.ref(a.Ref), err
}

func (v *View) FocusPanel(ctx context.Context, ref revier.TargetRef, id revier.PanelID) error {
	_, err := v.call(ctx, request{Call: callFocusPanel, Ref: ref.ID, Panel: id})
	return err
}

func (v *View) FocusTab(ctx context.Context, ref revier.TargetRef, id revier.PanelID) error {
	_, err := v.call(ctx, request{Call: callFocusTab, Ref: ref.ID, Panel: id})
	return err
}

func (v *View) FocusedPanel(ctx context.Context, ref revier.TargetRef) (revier.PanelID, error) {
	a, err := v.call(ctx, request{Call: callFocusedPanel, Ref: ref.ID})
	return a.Panel, err
}

func (v *View) LastFocused(ctx context.Context, ref revier.TargetRef) []revier.PanelID {
	a, _ := v.call(ctx, request{Call: callLastFocused, Ref: ref.ID})
	return a.Panels
}

func (v *View) LastFocusedInstance(ctx context.Context) (revier.TargetRef, error) {
	a, err := v.call(ctx, request{Call: callLastInstance})
	return v.ref(a.Ref), err
}

func (v *View) KeptRecords(ctx context.Context) ([]revier.KeptRecords, error) {
	a, err := v.call(ctx, request{Call: callKept})
	if err != nil {
		return nil, err
	}
	var out []revier.KeptRecords
	for _, k := range a.Kept {
		out = append(out, revier.KeptRecords{Ref: v.ref(k.Ref), Panel: k.Panel, Records: k.Records})
	}
	return out, nil
}

func (v *View) HidePanels(ctx context.Context, ref revier.TargetRef, ids []revier.PanelID) error {
	q := request{Call: callHide, Ref: ref.ID}
	for _, id := range ids {
		q.Panels = append(q.Panels, panel{ID: id})
	}
	_, err := v.call(ctx, q)
	return err
}
