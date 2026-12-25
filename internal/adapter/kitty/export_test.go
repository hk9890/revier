package kitty

import "context"

// The injection points the tests use to drive the view against recorded
// output and a recording runner, with no kitty installed.

// Remote is the kitty plumbing of a view.
type Remote = remote

func (r *remote) SetRunner(f func(ctx context.Context, socket string, args ...string) ([]byte, error)) {
	r.run = f
}

func (r *remote) SetSockets(f func() []string) { r.sockets = f }

func (r *remote) SetStarter(f func(ctx context.Context, args ...string) error) { r.start = f }

// StartProcess runs the real start of the workspace kitty, for the L4 test
// that puts scripts named kitty and systemd-run first on PATH.
func (r *remote) StartProcess(ctx context.Context, args ...string) error {
	return r.startProcess(ctx, args...)
}

func (r *remote) SetOwnSocket(f func() string)           { r.ownSocket = f }
func (r *remote) SetParents(f func(pid int) (int, bool)) { r.parent = f }

// WriteWatcher puts the focus watcher in revier's state directory, as a Show
// does, and returns its path.
func WriteWatcher() (string, error) { return writeWatcher() }

// Kitty is the kitty plumbing of the view, for the tests to inject recorders
// into.
func (v *View) Kitty() *Remote { return &v.kitty }

// AwayOver is an Away over the kitties a view is.
func AwayOver(v *View) *Away { return &Away{kitty: v.kitty} }
