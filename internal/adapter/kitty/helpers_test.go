// The recorded calls, the kitty with no tool behind it, the workspace, the hc
// instance and the readers of a written map the tests of this package share,
// and the scratch kitty directory every one of them runs in.
package kitty_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hk9890/revier/internal/adapter/kitty"
	"github.com/hk9890/revier/internal/testenv"
	"github.com/hk9890/revier/pkg/revier"
)

// TestMain keeps every test off the user's own kitty configuration
// (testenv.Run sets KITTY_CONFIG_DIRECTORY).
func TestMain(m *testing.M) {
	os.Exit(testenv.Run(m))
}

// call is one recorded kitten invocation.
type call struct {
	socket string
	args   []string
}

// newRemote is a kitty that starts nothing and reads no process of this
// machine's: the pids of a listing are made up, and belong to other processes
// in its /proc.
func newRemote() *kitty.Remote {
	r := &kitty.Remote{}
	// A test that reaches a start without a starter of its own must not start
	// a real kitty, which would open on the desktop of whoever runs the tests.
	r.SetStarter(func(context.Context, ...string) error { return errors.New("kitty: no kitty starts in a test") })
	r.SetParents(func(int) (int, bool) { return 0, false })
	return r
}

// recorder collects calls; two Shows can run at once.
type recorder struct {
	mu    sync.Mutex
	calls []call
}

func (r *recorder) add(socket string, args []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, call{socket, args})
}

func (r *recorder) all() []call {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]call(nil), r.calls...)
}

// workspace is the socket of the workspace kitty of the view tests.
const workspace = "unix:/run/user/1000/revier-kitty-6000"

// demo is the hc instance the view tests show, and testdata/ls-hc-view.json
// lists: a tickets tab of t1, and an agent tab of t2 and t3.
var demo = revier.Instance{
	Ref:   revier.TargetRef{Host: "hc", ID: "core1/0a1b2c3d4e5f6a7b", Title: "session:demo"},
	Title: "session:demo",
	Panels: []revier.Panel{
		{ID: "t1", Tab: "a"}, {ID: "t2", Tab: "b"}, {ID: "t3", Tab: "b"},
	},
}

// attaching is the hc runtime as the view sees it: its name, and the attach
// of a terminal by its address.
type attaching struct{}

func (attaching) Name() string { return "hc" }

func (attaching) AttachPanel(_ revier.TargetRef, panel revier.PanelID) ([]string, error) {
	return []string{"env", "HC_SOCKET=/s.sock", "/bin/hc", "attach", panel.String()}, nil
}

// kittyDir points KITTY_CONFIG_DIRECTORY at dir, a fresh directory.
func kittyDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("KITTY_CONFIG_DIRECTORY", dir)
	return dir
}

// posixWords splits a line as sh does, with its quotes: what kitty does to a
// map's arguments, and sh to the script. "$1" keeps its dollar sign: sh
// expands it when the script runs, which this does not.
func posixWords(t *testing.T, s string) []string {
	t.Helper()
	var out []string
	var w strings.Builder
	started := false
	for i := 0; i < len(s); i++ {
		switch c := s[i]; c {
		case ' ':
			if started {
				out, started = append(out, w.String()), false
				w.Reset()
			}
			continue
		case '\'':
			j := strings.IndexByte(s[i+1:], '\'')
			if j < 0 {
				t.Fatalf("unclosed ' in %s", s)
			}
			w.WriteString(s[i+1 : i+1+j])
			i += j + 1
		case '"':
			for i++; i < len(s) && s[i] != '"'; i++ {
				if s[i] == '$' && i+1 < len(s) && s[i+1] != '1' {
					t.Fatalf("a $ sh would expand inside double quotes: %s", s)
				}
				if s[i] == '\\' {
					i++
				}
				w.WriteByte(s[i])
			}
			if i >= len(s) {
				t.Fatalf(`unclosed " in %s`, s)
			}
		case '\\':
			i++
			w.WriteByte(s[i])
		case '$', '`', ';', '&', '(', ')', '<', '>':
			t.Fatalf("unquoted %c in %s", c, s)
		default:
			w.WriteByte(c)
		}
		started = true
	}
	if started {
		out = append(out, w.String())
	}
	return out
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// The subset of a `kitten @ ls` listing the view reads.
type (
	playedOS struct {
		ID        int         `json:"id"`
		WMName    string      `json:"wm_name"`
		IsFocused bool        `json:"is_focused"`
		Tabs      []playedTab `json:"tabs"`
	}
	playedTab struct {
		ID       int            `json:"id"`
		IsActive bool           `json:"is_active"`
		Windows  []playedWindow `json:"windows"`
	}
	playedWindow struct {
		ID       int               `json:"id"`
		IsActive bool              `json:"is_active"`
		UserVars map[string]string `json:"user_vars"`
	}
)

// playedKitty is the workspace kitty: a launch adds an OS window, a tab or a
// window, which takes the keyboard unless --keep-focus says not to, and
// focus-window makes a window current. lsErr fails the next lsFails ls, as a
// busy kitty times out and then answers, and slow makes an ls of no window
// wait, so two Shows at once both list before either launches.
type playedKitty struct {
	mu      sync.Mutex
	next    int
	windows []playedOS
	lsErr   error
	lsFails int
	slow    time.Duration
	focused []int
}

// played is a workspace kitty with no window, and the state directory every
// view of it shares, which holds the lock its Shows take.
func played(t *testing.T) *playedKitty {
	t.Helper()
	t.Setenv("XDG_RUNTIME_DIR", "/run/user/1000")
	t.Setenv("REVIER_STATE_HOME", t.TempDir())
	return &playedKitty{}
}

// viewOver is a view of the played kitty, as one revier process has.
func (k *playedKitty) viewOver(t *testing.T, rt kitty.Attachable) *kitty.View {
	t.Helper()
	v := &kitty.View{Runtime: rt}
	r := v.Kitty()
	*r = *newRemote()
	r.SetSockets(func() []string { return []string{workspace} })
	r.SetOwnSocket(func() string { return workspace })
	r.SetRunner(func(_ context.Context, _ string, args ...string) ([]byte, error) {
		return k.run(args)
	})
	return v
}

func (k *playedKitty) run(args []string) ([]byte, error) {
	k.mu.Lock()
	switch args[0] {
	case "ls":
		if k.lsFails > 0 {
			k.lsFails--
			k.mu.Unlock()
			return nil, k.lsErr
		}
		raw, err := json.Marshal(k.windows)
		empty := len(k.windows) == 0
		k.mu.Unlock()
		if empty {
			time.Sleep(k.slow)
		}
		return raw, err
	case "launch":
		defer k.mu.Unlock()
		return []byte(strconv.Itoa(k.launch(args[1:]))), nil
	case "focus-window":
		defer k.mu.Unlock()
		id, _ := strconv.Atoi(strings.TrimPrefix(args[2], "id:"))
		k.focused = append(k.focused, id)
		k.current(id)
		return nil, nil
	}
	k.mu.Unlock()
	return nil, nil
}

func (k *playedKitty) launch(args []string) int {
	k.next++
	win := playedWindow{ID: k.next, UserVars: map[string]string{}}
	kind, at, keep, name := "", 0, false, ""
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case strings.HasPrefix(a, "--type="):
			kind = strings.TrimPrefix(a, "--type=")
		case a == "--match":
			i++
			at, _ = strconv.Atoi(strings.TrimPrefix(args[i], "window_id:"))
		case a == "--var":
			i++
			key, value, _ := strings.Cut(args[i], "=")
			win.UserVars[key] = value
		case a == "--os-window-name":
			i++
			name = args[i]
		case a == "--keep-focus":
			keep = true
		}
	}
	switch kind {
	case "os-window":
		k.windows = append(k.windows, playedOS{ID: k.next, WMName: name, Tabs: []playedTab{{ID: k.next, Windows: []playedWindow{win}}}})
	case "tab":
		o, _ := k.find(at)
		k.windows[o].Tabs = append(k.windows[o].Tabs, playedTab{ID: k.next, Windows: []playedWindow{win}})
	case "window":
		o, t := k.find(at)
		k.windows[o].Tabs[t].Windows = append(k.windows[o].Tabs[t].Windows, win)
	}
	if !keep {
		k.current(win.ID)
	}
	return win.ID
}

// find is the OS window and the tab of the window id.
func (k *playedKitty) find(id int) (int, int) {
	for o, w := range k.windows {
		for t, tab := range w.Tabs {
			if slices.ContainsFunc(tab.Windows, func(win playedWindow) bool { return win.ID == id }) {
				return o, t
			}
		}
	}
	panic("no window " + strconv.Itoa(id))
}

// current makes the window current in its tab, its tab active, and its OS
// window the one with the keyboard.
func (k *playedKitty) current(id int) {
	o, t := k.find(id)
	for i := range k.windows {
		k.windows[i].IsFocused = i == o
	}
	for i := range k.windows[o].Tabs {
		k.windows[o].Tabs[i].IsActive = i == t
		for j := range k.windows[o].Tabs[i].Windows {
			win := &k.windows[o].Tabs[i].Windows[j]
			win.IsActive = i == t && win.ID == id || i != t && win.IsActive
		}
	}
}

// closeAll closes every OS window, as a user quits the workspace's windows.
func (k *playedKitty) closeAll() {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.windows = nil
}

// osWindows is how many OS windows carry the title.
func (k *playedKitty) osWindows(title string) int {
	k.mu.Lock()
	defer k.mu.Unlock()
	n := 0
	for _, w := range k.windows {
		if w.WMName == title {
			n++
		}
	}
	return n
}
