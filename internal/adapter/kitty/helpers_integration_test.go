//go:build integration

package kitty_test

import (
	"sync"

	"github.com/hk9890/revier/pkg/revier"
)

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

// workspace is the socket of the workspace kitty the fixture lists.
const workspace = "unix:/run/user/1000/revier-kitty-6000"

// demo is the hc instance the fixture shows: a tickets tab of t1, and an
// agent tab of t2 and t3.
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

func (attaching) AttachPanel(panel revier.PanelID) ([]string, error) {
	return []string{"env", "HC_SOCKET=/s.sock", "/bin/hc", "attach", panel.String()}, nil
}
