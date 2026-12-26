package relay_test

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/hk9890/revier/internal/adapter/relay"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/testenv"
	"github.com/hk9890/revier/pkg/revier"
)

// The instance of the machine's hc, and the one a window here shows it as.
const (
	farID  = "c0re/0123456789abcdef"
	hereID = "@box/" + farID
)

func demo() revier.Instance {
	return revier.Instance{
		Ref: revier.TargetRef{Host: "hc", ID: farID, Title: "session:demo"}, Title: "session:demo",
		Panels: []revier.Panel{
			{ID: "t1", Tab: "0a", Dir: "/home/user/dev/demo", Command: []string{"claude"}, Vars: map[string]string{revier.PanelKindVar: "agent", "revier_target": "agent"}},
			{ID: "t12p", Tab: "0a"},
		},
	}
}

// desktop serves the machine box on a socket, and returns the socket.
func desktop(t *testing.T, view revier.View, win revier.WindowController) (socket string, served <-chan error) {
	t.Helper()
	socket = filepath.Join(testenv.SocketDir(t), "s")
	ln, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	done := make(chan error, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		done <- (&relay.Desktop{Machine: "box", View: view, Window: win}).Serve(t.Context(), conn, func() {})
	}()
	return socket, done
}

// dialled is the machine's view of a desktop that draws in view.
func dialled(t *testing.T, view revier.View, win revier.WindowController) *relay.View {
	t.Helper()
	socket, _ := desktop(t, view, win)
	v, err := relay.Dial(t.Context(), socket, "hc", "v1")
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	return v
}

// raw is a machine that says what it likes: each line is sent as it stands,
// and the answer to it returned.
type raw struct {
	t    *testing.T
	conn net.Conn
	r    *bufio.Reader
}

func rawDial(t *testing.T, view *hosttest.FakeView, win revier.WindowController) *raw {
	t.Helper()
	socket, _ := desktop(t, view, win)
	conn, err := net.Dial("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	r := &raw{t: t, conn: conn, r: bufio.NewReader(conn)}
	if got := r.say(`{"version": 1}`); got["err"] != nil {
		t.Fatalf("greeting refused: %v", got)
	}
	return r
}

func (r *raw) say(line string) map[string]any {
	r.t.Helper()
	if _, err := r.conn.Write([]byte(line + "\n")); err != nil {
		r.t.Fatal(err)
	}
	back, err := r.r.ReadBytes('\n')
	if err != nil {
		r.t.Fatalf("no answer to %.80q: %v", line, err)
	}
	var got map[string]any
	if err := json.Unmarshal(back, &got); err != nil {
		r.t.Fatal(err)
	}
	return got
}

// What the machine shows is drawn on the desktop: under the machine's name, in
// a ref of the machine's own, and with nothing of the machine but the ids, the
// tabs and which panel is an agent's.
func TestAnInstanceIsDrawnOnTheDesktopUnderItsMachinesName(t *testing.T) {
	view := &drawn{FakeView: hosttest.NewView("kitty")}
	v := dialled(t, view, nil)
	opened, err := v.Show(t.Context(), demo(), true)
	if err != nil || !opened {
		t.Fatalf("Show = %v, %v; want a window opened", opened, err)
	}
	if len(view.Opened) != 1 || view.Opened[0].ID != hereID || view.Opened[0].Title != "box: demo" {
		t.Fatalf("opened %+v, want %s titled box: demo", view.Opened, hereID)
	}
	want := []revier.Panel{{ID: "t1", Tab: "0a", Vars: map[string]string{revier.PanelKindVar: "agent"}}, {ID: "t12p", Tab: "0a"}}
	if got := view.last.Panels; !reflect.DeepEqual(got, want) {
		t.Errorf("drawn = %+v, want %+v", got, want)
	}
	if opened, err := v.Show(t.Context(), demo(), true); err != nil || opened {
		t.Errorf("a second Show = %v, %v; want no window opened", opened, err)
	}
}

// drawn is a view that keeps the instance it drew last.
type drawn struct {
	*hosttest.FakeView
	last revier.Instance
}

func (d *drawn) Show(ctx context.Context, inst revier.Instance, open bool) (bool, error) {
	d.last = inst
	return d.FakeView.Show(ctx, inst, open)
}

// Every other call of the view reaches the machine's own windows, and answers
// in the machine's refs.
func TestTheViewFocusesAndRecallsItsOwnWindows(t *testing.T) {
	view, c := hosttest.NewView("kitty"), t.Context()
	v := dialled(t, view, nil)
	ref := demo().Ref
	if _, err := v.Show(c, demo(), true); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(v.Focus(c, ref), v.FocusPanel(c, ref, "t1"), v.FocusTab(c, ref, "t12p"), v.FocusPanel(c, ref, "t12p")); err != nil {
		t.Fatalf("focus: %v", err)
	}
	if got, err := v.FocusedPanel(c, ref); err != nil || got != "t12p" {
		t.Errorf("FocusedPanel = %q, %v; want t12p", got, err)
	}
	if got := v.LastFocused(c, ref); !slices.Equal(got, []revier.PanelID{"t12p", "t1"}) {
		t.Errorf("LastFocused = %q, want t12p before t1", got)
	}
	want := revier.TargetRef{Host: "hc", ID: farID}
	if got, err := v.Focused(c); err != nil || got != want {
		t.Errorf("Focused = %+v, %v; want %+v", got, err, want)
	}
	if got, err := v.LastFocusedInstance(c); err != nil || got != want {
		t.Errorf("LastFocusedInstance = %+v, %v; want %+v", got, err, want)
	}
	if err := v.HidePanels(c, ref, []revier.PanelID{"t1"}); err != nil || !slices.Equal(view.Hidden, []revier.PanelID{"t1"}) {
		t.Errorf("HidePanels = %v, hid %q; want t1", err, view.Hidden)
	}
}

// A window of the desktop's own, or of a third machine, is not the machine's
// to know of.
func TestTheMachineHearsNothingOfOtherWindows(t *testing.T) {
	view, c := hosttest.NewView("kitty"), t.Context()
	v := dialled(t, view, nil)
	own := revier.Instance{Ref: revier.TargetRef{Host: "hc", ID: farID}, Title: "own", Panels: []revier.Panel{{ID: "t1"}}}
	if _, err := view.Show(c, own, true); err != nil {
		t.Fatal(err)
	}
	if err := view.Focus(c, own.Ref); err != nil {
		t.Fatal(err)
	}
	view.Kept = []revier.KeptRecords{
		{Ref: own.Ref, Panel: "t1"},
		{Ref: revier.TargetRef{Host: "hc", ID: "@third/" + farID}, Panel: "t1"},
		{Ref: revier.TargetRef{Host: "hc", ID: hereID}, Panel: "t2", Records: []revier.ProgramStatus{{ID: "a", State: "done"}}},
	}
	if got, err := v.Focused(c); err != nil || !got.IsZero() {
		t.Errorf("Focused = %+v, %v; want none", got, err)
	}
	if got, err := v.LastFocusedInstance(c); err != nil || !got.IsZero() {
		t.Errorf("LastFocusedInstance = %+v, %v; want none", got, err)
	}
	want := []revier.KeptRecords{{Ref: revier.TargetRef{Host: "hc", ID: farID}, Panel: "t2", Records: []revier.ProgramStatus{{ID: "a", State: "done"}}}}
	if got, err := v.KeptRecords(c); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("KeptRecords = %+v, %v; want %+v", got, err, want)
	}
	if err := v.Focus(c, own.Ref); err == nil {
		t.Error("the machine focused a window of the desktop's own")
	}
}

// A raise waits for the window Show just opened, and never takes one of two.
func TestARaiseTakesTheOneWindowOfTheTitle(t *testing.T) {
	win, c := hosttest.New("gnome"), t.Context()
	v := dialled(t, hosttest.NewView("kitty"), win)
	win.Add("session:demo", "kitty")
	go func() {
		time.Sleep(200 * time.Millisecond)
		win.Add("box: demo", "kitty")
	}()
	if err := v.Raise(c, demo().Ref); err != nil {
		t.Fatalf("Raise: %v", err)
	}
	if ref, _ := win.Focused(c); ref.Title != "box: demo" {
		t.Errorf("raised %+v, want box: demo", ref)
	}
	win.Add("box: demo", "browser")
	if err := v.Raise(c, demo().Ref); err == nil {
		t.Error("a raise took one of two windows of the title")
	}
}

// The popup is the desktop's: the machine hides and raises it where its command
// runs there, hears the keys pressed over it, and says why its surface failed.
func TestAMachineInThePopup(t *testing.T) {
	here, there := net.Pipe()
	popup, presses, failed := &fakePopup{}, make(chan string, 1), make(chan string, 1)
	d := &relay.Desktop{Machine: "box", View: hosttest.NewView("kitty"), Popup: popup, Presses: presses, Name: "laptop", Visit: true, Failed: func(why string) { failed <- why }}
	go func() { _ = d.Serve(t.Context(), here, func() {}) }()
	v, err := relay.Greet(t.Context(), there, "hc", "v1")
	if err != nil {
		t.Fatal(err)
	}
	if v.Machine() != "box" || !v.InPopup() || v.Visit() != "laptop" {
		t.Errorf("machine %q, in the popup %v, from %q; want box in the popup of laptop", v.Machine(), v.InPopup(), v.Visit())
	}
	if err := errors.Join(v.HidePopup(t.Context()), v.RaisePopup(t.Context())); err != nil || popup.said != "hide raise " {
		t.Errorf("popup did %q, %v; want hide and raise", popup.said, err)
	}
	presses <- "go editor"
	if got := <-v.Presses(); got != "go editor" {
		t.Errorf("heard %q, want the target key", got)
	}
	if err := v.Fail(t.Context(), errors.New("no\x1b[2J theme")); err != nil {
		t.Fatal(err)
	}
	if got := <-failed; got != "no theme" {
		t.Errorf("failed with %q, want the reason clean", got)
	}

	other := dialled(t, hosttest.NewView("kitty"), nil)
	if err := other.HidePopup(t.Context()); err == nil || other.InPopup() || other.Visit() != "" {
		t.Error("a command from a shell hid a popup, or stands in the place of a surface")
	}
}

type fakePopup struct{ said string }

func (p *fakePopup) HidePopup(context.Context) error  { p.said += "hide "; return nil }
func (p *fakePopup) RaisePopup(context.Context) error { p.said += "raise "; return nil }

// A target the desktop shows is the desktop's to run: the machine sends its name
// and the facts of the project, and hears whether it was in front.
func TestTheDesktopRunsATargetOfItsOwn(t *testing.T) {
	here, there := net.Pipe()
	var ran relay.Facts
	d := &relay.Desktop{Machine: "box", View: hosttest.NewView("kitty"), Run: func(_ context.Context, f relay.Facts) (bool, error) {
		ran = f
		return f.Target == "web", nil
	}}
	go func() { _ = d.Serve(t.Context(), here, func() {}) }()
	v, err := relay.Greet(t.Context(), there, "hc", "v1")
	if err != nil {
		t.Fatal(err)
	}
	web := relay.Facts{Target: "web", Name: "demo", Path: "/p", GitURL: "https://example.com/demo.git"}
	if inFront, err := v.Run(t.Context(), web); err != nil || !inFront || ran != web {
		t.Errorf("Run = %v, %v, ran %+v; want %+v in front", inFront, err, ran, web)
	}
	if inFront, err := v.Run(t.Context(), relay.Facts{Target: "docs", Name: "demo"}); err != nil || inFront {
		t.Errorf("Run = %v, %v; want docs run", inFront, err)
	}
	if _, err := dialled(t, hosttest.NewView("kitty"), nil).Run(t.Context(), web); err == nil {
		t.Error("a desktop with no runner ran a target")
	}
}

// The desktop takes data alone, and checks all of it: nothing that is no id,
// no title and no tab gets to the view.
func TestTheDesktopRefusesWhatIsNoId(t *testing.T) {
	view := hosttest.NewView("kitty")
	box := rawDial(t, view, nil)
	show := func(ref, title, panels string) string {
		q, _ := json.Marshal(map[string]any{"id": 1, "call": "show", "ref": ref, "title": title, "open": true, "panels": json.RawMessage(panels)})
		return string(q)
	}
	many := "[" + strings.Repeat(`{"id": "t1"},`, 64) + `{"id": "t2"}]`
	for name, line := range map[string]string{
		"a ref that climbs out":          show("../"+farID, "demo", `[{"id": "t1"}]`),
		"a ref of another machine":       show("other/"+farID, "demo", `[{"id": "t1"}]`),
		"an option in place of a panel":  show(farID, "demo", `[{"id": "--config=x"}]`),
		"a command in place of a panel":  show(farID, "demo", `[{"id": "t1;reboot"}]`),
		"a terminal of a third machine":  show(farID, "demo", `[{"id": "third/t1"}]`),
		"a tab with an escape":           show(farID, "demo", `[{"id": "t1", "tab": "\u001b[2J"}]`),
		"no title":                       show(farID, " \x1b[2J ", `[{"id": "t1"}]`),
		"too many panels":                show(farID, "demo", many),
		"a call there is none of":        `{"id": 1, "call": "run", "ref": "` + farID + `", "panel": "t1"}`,
		"a focus of what is no terminal": `{"id": 1, "call": "focus-panel", "ref": "` + farID + `", "panel": "id:1 or id:2"}`,
		"a hide of what is no terminal":  `{"id": 1, "call": "hide-panels", "ref": "` + farID + `", "panels": [{"id": "1 or all"}]}`,
	} {
		if got := box.say(line); got["err"] == nil {
			t.Errorf("%s was taken: %v", name, got)
		}
	}
	if len(view.Opened) != 0 {
		t.Errorf("opened %+v, want nothing", view.Opened)
	}
	box.say(show(farID, "session:a\x1b]0;x\x07b\nc"+strings.Repeat("é", 500), `[{"id": "t1"}]`))
	if len(view.Opened) != 1 || !strings.HasPrefix(view.Opened[0].Title, "box: abc") || len([]rune(view.Opened[0].Title)) != 205 {
		t.Errorf("opened %+v, want the title clean and cut", view.Opened)
	}
}

// A line without an end takes no more memory than a call can need: the desktop
// hangs up.
func TestALineTooLongEndsTheConnection(t *testing.T) {
	box := rawDial(t, hosttest.NewView("kitty"), nil)
	_ = box.conn.SetDeadline(time.Now().Add(5 * time.Second))
	chunk := []byte(strings.Repeat("x", 1<<16))
	for range 64 {
		if _, err := box.conn.Write(chunk); err != nil {
			if errors.Is(err, os.ErrDeadlineExceeded) {
				t.Fatal("the desktop neither reads on nor hangs up")
			}
			return
		}
	}
	t.Error("the desktop read 4 MB of one line")
}

// Two reviers that do not speak the same version refuse each other, whichever
// is the older one.
func TestAnotherVersionIsRefused(t *testing.T) {
	socket, served := desktop(t, hosttest.NewView("kitty"), nil)
	conn, err := net.Dial("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Write([]byte(`{"version": 99}` + "\n")); err != nil {
		t.Fatal(err)
	}
	var w map[string]any
	if err := json.NewDecoder(conn).Decode(&w); err != nil || w["err"] == nil {
		t.Errorf("the machine was told %v, %v; want why it is refused", w, err)
	}
	if err := <-served; err == nil || !strings.Contains(err.Error(), "update revier on the desktop") {
		t.Errorf("Serve = %v, want a mismatch", err)
	}
}

// The desktop is ready for what the machine does next before the machine hears
// that it is greeted: nobody has read the welcome here.
func TestTheDesktopKnowsTheGreetingFirst(t *testing.T) {
	here, there := net.Pipe()
	defer func() { _ = there.Close() }()
	greeted := make(chan struct{})
	go func() {
		_ = (&relay.Desktop{Machine: "box", View: hosttest.NewView("kitty")}).Serve(t.Context(), here, func() { close(greeted) })
	}()
	if _, err := there.Write([]byte(`{"version": 1}` + "\n")); err != nil {
		t.Fatal(err)
	}
	select {
	case <-greeted:
	case <-time.After(10 * time.Second):
		t.Error("the desktop waits for the machine to hear the welcome")
	}
}

// The socket is gone once the machine has connected, so nobody connects after.
func TestTheSocketGoesAsTheMachineConnects(t *testing.T) {
	socket, _ := desktop(t, hosttest.NewView("kitty"), nil)
	if _, err := relay.Dial(t.Context(), socket, "hc", "v1"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(socket); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the socket is still there: %v", err)
	}
}

// silent is a desktop that greets and then answers nothing, and reads on.
func silent(t *testing.T, conn net.Conn) {
	d := json.NewDecoder(conn)
	var v any
	if err := d.Decode(&v); err != nil {
		t.Error(err)
	}
	if _, err := conn.Write([]byte(`{"version": 1}` + "\n")); err != nil {
		t.Error(err)
	}
	for d.Decode(&v) == nil {
	}
}

// A desktop that went silent costs one call its wait. Once the silence is long
// enough for a lost line, every other call fails at once, and the command is
// told.
func TestASilentDesktopIsLost(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		there, here := net.Pipe()
		go silent(t, here)
		v, err := relay.Greet(t.Context(), there, "hc", "v1")
		if err != nil {
			t.Fatal(err)
		}
		began := time.Now()
		if _, err := v.Focused(t.Context()); err == nil || time.Since(began) != 5*time.Second {
			t.Errorf("Focused on a silent line = %v after %v, want an error after 5 s", err, time.Since(began))
		}
		select {
		case <-v.Lost():
		case <-time.After(time.Minute):
			t.Fatal("the line is never lost")
		}
		if took := time.Since(began); took > 25*time.Second {
			t.Errorf("lost after %v, want within 25 s", took)
		}
		began = time.Now()
		if _, err := v.Show(t.Context(), demo(), true); !errors.Is(err, relay.ErrLost) || time.Since(began) != 0 {
			t.Errorf("Show on a lost line = %v after %v, want ErrLost at once", err, time.Since(began))
		}
		if err := v.Probe(t.Context()); !errors.Is(err, relay.ErrLost) {
			t.Errorf("Probe = %v, want ErrLost", err)
		}
	})
}

// A desktop that hangs up is lost at once.
func TestADesktopThatHangsUpIsLost(t *testing.T) {
	socket := filepath.Join(testenv.SocketDir(t), "s")
	ln, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	ctx, hangUp := context.WithCancel(t.Context())
	go func() {
		conn, err := ln.Accept()
		if err == nil {
			_ = (&relay.Desktop{Machine: "box", View: hosttest.NewView("kitty")}).Serve(ctx, conn, func() {})
		}
	}()
	v, err := relay.Dial(t.Context(), socket, "hc", "v1")
	if err != nil {
		t.Fatal(err)
	}
	hangUp()
	select {
	case <-v.Lost():
	case <-time.After(5 * time.Second):
		t.Fatal("the line is not lost")
	}
}
