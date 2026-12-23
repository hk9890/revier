// The recorded calls, the process tree, the host, the workspace, the hc
// instance and the readers of a written map the tests of this package share,
// and the scratch kitty directory every one of them runs in.
package kitty_test

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"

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

// parents is the process tree behind every recorded listing of these tests,
// child to parent. The pids are made up, so the host must not read them from
// this machine's /proc, where they belong to other processes.
var parents = map[int]int{
	4002: 4001, 4003: 4002,
	5002: 5001, 5003: 5002, 5021: 5020,
	6002: 6001, 6003: 6002, 6004: 6003,
	7002: 7001, 7003: 1,
}

// newHost is a Host that reads the process tree from parents.
func newHost() *kitty.Host {
	h := &kitty.Host{}
	// A test that reaches a start without a starter of its own must not start
	// a real kitty, which would open on the desktop of whoever runs the tests.
	h.SetStarter(func(context.Context, ...string) error { return errors.New("kitty: no kitty starts in a test") })
	h.SetMark(func() string { return "M" })
	h.SetParents(func(pid int) (int, bool) {
		ppid, ok := parents[pid]
		return ppid, ok
	})
	return h
}

// recorder collects calls; the host queries sockets concurrently.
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
