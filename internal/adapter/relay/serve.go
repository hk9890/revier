package relay

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/hk9890/revier/internal/plain"
	"github.com/hk9890/revier/pkg/revier"
)

// Desktop is the side the person sits at.
type Desktop struct {
	// Machine is what this side calls the other one. Every title begins with
	// it, and every ref View sees.
	Machine string
	// View is the desktop's own, which draws the windows.
	View revier.View
	// Window raises the OS windows; nil raises none.
	Window revier.WindowController
	// Popup is the popup the command's terminal is in, nil in any other, and
	// Presses each press of a desktop key over it.
	Popup   revier.PopupHost
	Presses <-chan string
	// Name is what this side is called, and Visit a command that stands in the
	// place of a surface here, which comes back once it ends.
	Name  string
	Visit bool
	// Run runs a target of this desktop's own configuration for a project of the
	// machine, and reports whether what it shows was in front already. It checks
	// the facts. Nil runs none.
	Run func(ctx context.Context, f Facts) (inFront bool, err error)
	// Failed takes why the command ended, just before it does; nil for none.
	Failed func(why string)
}

// atOnce is how many calls the desktop answers at a time.
const atOnce = 8

// Serve greets the machine on conn and answers its calls until the line ends
// or ctx does. greeted runs once, when the greeting was right, and before the
// machine hears so: what it does next finds this side ready. A line that
// ends is no error; a greeting that is wrong is.
func (d *Desktop) Serve(ctx context.Context, conn net.Conn, greeted func()) error {
	defer func() { _ = conn.Close() }()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	r := bufio.NewReader(conn)
	_ = conn.SetDeadline(time.Now().Add(callWait))
	var h hello
	if err := readLine(r, &h); err != nil {
		return fmt.Errorf("%s: no greeting: %w", d.Machine, err)
	}
	if h.Version != Version {
		err := fmt.Errorf("the reviers do not match: %s speaks version %d of the relay and this desktop %d; update the older one", d.Machine, h.Version, Version)
		_ = writeLine(conn, welcome{Version: Version, Err: err.Error()})
		return err
	}
	greeted()
	visit := ""
	if d.Visit {
		visit = d.Name
	}
	if err := writeLine(conn, welcome{Version: Version, Machine: d.Machine, Popup: d.Popup != nil, Visit: visit}); err != nil {
		return err
	}
	_ = conn.SetDeadline(time.Time{})

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var writing sync.Mutex
	say := func(a answer) {
		writing.Lock()
		defer writing.Unlock()
		_ = conn.SetWriteDeadline(time.Now().Add(callWait))
		if writeLine(conn, a) != nil {
			_ = conn.Close()
		}
	}
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case press, open := <-d.Presses:
				if !open {
					return
				}
				say(answer{Press: press})
			}
		}
	}()
	slots := make(chan struct{}, atOnce)
	for {
		var q request
		if err := readLine(r, &q); err != nil {
			return nil
		}
		slots <- struct{}{}
		go func() {
			defer func() { <-slots }()
			say(d.answer(ctx, q))
		}()
	}
}

// answer runs one call within its bound. A call that failed logs a WARN "relay
// call" with machine, call and err.
func (d *Desktop) answer(ctx context.Context, q request) answer {
	ctx, cancel := context.WithTimeout(ctx, waitOf(q.Call))
	defer cancel()
	a, err := d.run(ctx, q)
	if err != nil {
		slog.Warn("relay call", "machine", d.Machine, "call", q.Call, "err", err)
		a.Err = plain.Line(err.Error())
	}
	a.ID = q.ID
	return a
}

// The shapes hc gives an instance and a terminal: the core's id and the
// instance's key, or the address of a terminal started by hand.
var (
	instanceID = regexp.MustCompile("^[0-9A-Za-z]{1,64}/[0-9A-Za-z]{1,64}$")
	panelID    = regexp.MustCompile("^t[0-9a-z]{1,16}$")
	tabMark    = regexp.MustCompile("^[0-9A-Za-z_.:-]{0,128}$")
)

func (d *Desktop) run(ctx context.Context, q request) (answer, error) {
	var a answer
	switch q.Call {
	case callPing:
		return a, nil
	case callFailed:
		if d.Failed != nil {
			d.Failed(cut(plain.Line(q.Title)))
		}
		return a, nil
	case callRun:
		if d.Run == nil {
			return a, errors.New("this desktop runs no target for another machine")
		}
		var err error
		a.InFront, err = d.Run(ctx, Facts{Target: q.Target, Name: q.Project, Path: q.Path, GitURL: q.GitURL})
		return a, err
	case callHidePopup, callRaisePopup:
		if d.Popup == nil {
			return a, errors.New("the command is in no popup")
		}
		if q.Call == callRaisePopup {
			return a, d.Popup.RaisePopup(ctx)
		}
		return a, d.Popup.HidePopup(ctx)
	case callFocused:
		ref, err := d.View.Focused(ctx)
		a.Ref, _ = d.own(ref)
		return a, err
	case callLastInstance:
		ref, err := d.View.LastFocusedInstance(ctx)
		a.Ref, _ = d.own(ref)
		return a, err
	case callKept:
		all, err := d.View.KeptRecords(ctx)
		for _, k := range all {
			if id, ok := d.own(k.Ref); ok {
				a.Kept = append(a.Kept, kept{Ref: id, Panel: k.Panel, Records: k.Records})
			}
		}
		return a, err
	}
	if !instanceID.MatchString(q.Ref) {
		return a, fmt.Errorf("%q is no instance", q.Ref)
	}
	ref := revier.TargetRef{Host: d.View.Name(), ID: q.Ref}.OnMachine(d.Machine)
	switch q.Call {
	case callShow:
		inst, err := d.instance(ref, q)
		if err != nil {
			return a, err
		}
		a.Opened, err = d.View.Show(ctx, inst, q.Open)
		return a, err
	case callFocus:
		return a, d.View.Focus(ctx, ref)
	case callRaise:
		return a, d.raise(ctx, d.title(q.Title))
	case callLastFocused:
		a.Panels = d.View.LastFocused(ctx, ref)
		return a, nil
	case callFocusedPanel:
		var err error
		a.Panel, err = d.View.FocusedPanel(ctx, ref)
		return a, err
	case callHide:
		ids := make([]revier.PanelID, 0, len(q.Panels))
		for _, p := range q.Panels {
			if !panelID.MatchString(p.ID.String()) {
				return a, fmt.Errorf("%q is no terminal", p.ID)
			}
			ids = append(ids, p.ID)
		}
		return a, d.View.HidePanels(ctx, ref, ids)
	}
	if !panelID.MatchString(q.Panel.String()) {
		return a, fmt.Errorf("%q is no terminal", q.Panel)
	}
	switch q.Call {
	case callFocusPanel:
		return a, d.View.FocusPanel(ctx, ref, q.Panel)
	case callFocusTab:
		return a, d.View.FocusTab(ctx, ref, q.Panel)
	}
	return a, fmt.Errorf("no call %q", q.Call)
}

// own is the machine's id of a ref of the drawer's, and "" and false for a
// window that is not the machine's.
func (d *Desktop) own(ref revier.TargetRef) (string, bool) {
	machine, there := ref.Machine()
	if machine != d.Machine {
		return "", false
	}
	return there.ID, true
}

// instance is what the drawer draws of what the machine sent: the ids once
// they have the right shape, the tabs, and whether a panel is an agent's. The
// directory is the machine's and is not here, so a window starts in the
// drawer's own.
func (d *Desktop) instance(ref revier.TargetRef, q request) (revier.Instance, error) {
	if len(q.Panels) > maxPanels {
		return revier.Instance{}, fmt.Errorf("%d panels in one instance; the most is %d", len(q.Panels), maxPanels)
	}
	title := d.title(q.Title)
	if title == "" {
		return revier.Instance{}, errors.New("an instance with no title")
	}
	ref.Title = title
	inst := revier.Instance{Ref: ref, Title: title}
	for _, p := range q.Panels {
		if !panelID.MatchString(p.ID.String()) {
			return revier.Instance{}, fmt.Errorf("%q is no terminal", p.ID)
		}
		if !tabMark.MatchString(p.Tab) {
			return revier.Instance{}, fmt.Errorf("%q is no tab", p.Tab)
		}
		drawn := revier.Panel{ID: p.ID, Tab: p.Tab}
		if p.Kind == string(revier.PanelAgent) {
			drawn.Vars = map[string]string{revier.PanelKindVar: p.Kind}
		}
		inst.Panels = append(inst.Panels, drawn)
	}
	return inst, nil
}

// maxTitle is the most characters of a title a window shows.
const maxTitle = 200

// title is the title of the machine's window here: the machine, then the
// instance's own, cleaned. "session:" is what revier's own project files begin
// a workspace's title with, and says nothing beside the machine.
func (d *Desktop) title(s string) string {
	s = strings.TrimSpace(plain.Line(strings.TrimPrefix(s, "session:")))
	if s == "" {
		return ""
	}
	return d.Machine + ": " + cut(s)
}

func cut(s string) string {
	if r := []rune(s); len(r) > maxTitle {
		return string(r[:maxTitle])
	}
	return s
}

// raiseWait is how long a raise waits for a window the drawer just opened, and
// raisePoll how often it looks.
const (
	raiseWait = 2 * time.Second
	raisePoll = 100 * time.Millisecond
)

// raise brings the one OS window of that title to the front. The title begins
// with the machine's name, so no window of this machine's own answers to it.
func (d *Desktop) raise(ctx context.Context, title string) error {
	if d.Window == nil {
		return nil
	}
	if title == "" {
		return errors.New("a raise with no title")
	}
	for deadline := time.Now().Add(raiseWait); ; {
		windows, err := d.Window.Instances(ctx)
		if err != nil {
			return fmt.Errorf("%s: %w", d.Window.Name(), err)
		}
		var found []revier.TargetRef
		for _, w := range windows {
			if w.Title == title {
				found = append(found, w.Ref)
			}
		}
		switch {
		case len(found) == 1:
			return d.Window.Focus(ctx, found[0])
		case len(found) > 1:
			return fmt.Errorf("%d windows are titled %q", len(found), title)
		case time.Now().After(deadline):
			return fmt.Errorf("no window is titled %q", title)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(raisePoll):
		}
	}
}
