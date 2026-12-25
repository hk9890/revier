// Which kitty a Show opens its windows in, from a kitty each test plays.
package kitty_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
)

// A Show opens in a workspace kitty that answers. One that is gone stays
// listed until the kernel drops its socket, and shows nothing.
func TestShowOpensInTheWorkspaceKittyThatAnswers(t *testing.T) {
	const gone = "unix:/run/user/1000/revier-kitty-4003"
	k := played(t)
	v := k.viewOver(t, attaching{})
	// The Show that finds no window fails while a kitty that may show it does
	// not answer, so the gone one is dropped once it has been asked.
	asked := false
	v.Kitty().SetSockets(func() []string {
		if asked {
			return []string{workspace}
		}
		asked = true
		return []string{gone, workspace}
	})
	v.Kitty().SetStarter(func(context.Context, ...string) error {
		t.Error("started a kitty while one answers")
		return nil
	})
	v.Kitty().SetRunner(func(_ context.Context, socket string, args ...string) ([]byte, error) {
		if socket == gone {
			return nil, errors.New("connection refused")
		}
		return k.run(args)
	})
	if opened, err := v.Show(t.Context(), demo, true); err == nil || opened {
		t.Errorf("Show beside a kitty that does not answer = %v, %v; want it refused", opened, err)
	}
	if opened, err := v.Show(t.Context(), demo, true); err != nil || !opened || k.osWindows(demo.Title) != 1 {
		t.Errorf("Show = %v, %v, with %d windows; want one opened", opened, err, k.osWindows(demo.Title))
	}
}

// With no workspace kitty running, a Show starts one on a socket discovery
// recognises, waits for it to answer, and opens the workspace in it: the kitty
// starts hidden, with no workspace of its own. The socket is a file in the
// runtime directory, which only the user can enter. The kitty's name is its own,
// never a workspace's: a window opened in it with no name takes that name, and
// must not be a second copy of the workspace.
func TestShowStartsTheWorkspaceKittyWhenNoneRuns(t *testing.T) {
	k := played(t)
	v := k.viewOver(t, attaching{})
	var started []string
	v.Kitty().SetStarter(func(_ context.Context, args ...string) error {
		started = args
		return nil
	})
	v.Kitty().SetSockets(func() []string {
		if started == nil {
			return nil
		}
		return []string{workspace}
	})
	if opened, err := v.Show(t.Context(), demo, true); err != nil || !opened || k.osWindows(demo.Title) != 1 {
		t.Fatalf("Show = %v, %v, with %d windows; want one opened", opened, err, k.osWindows(demo.Title))
	}
	joined := strings.Join(started, " ")
	for _, want := range []string{"--listen-on unix:/run/user/1000/revier-kitty-{kitty_pid}", "--name revier-kitty", "--start-as=hidden", "allow_remote_control=socket-only"} {
		if !strings.Contains(joined, want) {
			t.Errorf("kitty started with %q, lacks %q", joined, want)
		}
	}
	if strings.Contains(joined, demo.Title) || slices.Contains(started, "attach") {
		t.Errorf("kitty started with %q: the kitty is no workspace's", joined)
	}
}

// With no runtime directory, the only socket a Show could ask for is one every
// user of the machine can connect to. It starts no kitty and says why. A
// relative path is no runtime directory: kitty resolves it under the
// temporary directory.
func TestShowStartsNoKittyWithoutARuntimeDirectory(t *testing.T) {
	for _, dir := range []string{"", "run"} {
		k := played(t)
		t.Setenv("XDG_RUNTIME_DIR", dir)
		v := k.viewOver(t, attaching{})
		v.Kitty().SetSockets(func() []string { return nil })
		v.Kitty().SetStarter(func(context.Context, ...string) error {
			t.Errorf("XDG_RUNTIME_DIR=%q: a kitty was started with no private directory for its socket", dir)
			return nil
		})
		if _, err := v.Show(t.Context(), demo, true); err == nil || !strings.Contains(err.Error(), "XDG_RUNTIME_DIR") {
			t.Errorf("XDG_RUNTIME_DIR=%q: Show = %v, want an error that names XDG_RUNTIME_DIR", dir, err)
		}
	}
}
