// How Open builds a layout and which kitty it launches into, from a kitten
// each test plays.
package kitty_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/hk9890/revier/internal/testenv"
	"github.com/hk9890/revier/pkg/revier"
)

// A shell panel of a workspace Open builds is kitty's own shell too, as the
// first panel and as a later one: it is launched without --hold, so `exit`
// closes its window. A panel with a command keeps --hold, so its output stays
// readable after it ends.
func TestOpenHoldsOnlyAPanelWithACommand(t *testing.T) {
	for _, tc := range []struct {
		name   string
		panels []revier.PanelSpec
		want   []string
	}{
		{"shell first", []revier.PanelSpec{{Kind: revier.PanelShell}, {Kind: revier.PanelAgent, Command: []string{"claude"}}}, []string{
			"launch --type=os-window --os-window-name session:demo --os-window-title session:demo --var REVIER_KITTY_OPEN=M",
			"launch --type=window --match window_id:7 --hold --var revier_kind=agent --var REVIER_KITTY_OPEN=M claude",
		}},
		{"shell later", []revier.PanelSpec{{Kind: revier.PanelAgent, Command: []string{"claude"}}, {Kind: revier.PanelShell}}, []string{
			"launch --type=os-window --os-window-name session:demo --os-window-title session:demo --hold --var revier_kind=agent --var REVIER_KITTY_OPEN=M claude",
			"launch --type=window --match window_id:7 --var REVIER_KITTY_OPEN=M",
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHost()
			var launches []string
			h.SetSockets(func() []string { return []string{"unix:/run/user/1000/revier-kitty-4000"} })
			h.SetRunner(func(_ context.Context, _, _ string, args ...string) ([]byte, error) {
				if args[0] == "launch" {
					launches = append(launches, strings.Join(args, " "))
					if slices.Contains(args, "--type=os-window") {
						return []byte("7\n"), nil
					}
					return []byte("8\n"), nil
				}
				return json.Marshal([]map[string]any{{"id": 1, "wm_name": "session:demo",
					"tabs": []map[string]any{{"windows": []map[string]any{{"id": 7}, {"id": 8}}}}}})
			})
			if _, err := h.Open(context.Background(), revier.Realization{
				Name: "session:demo", Match: revier.Match{Title: "^session:demo$"}, Panels: tc.panels,
			}); err != nil {
				t.Fatalf("Open: %v", err)
			}
			if !slices.Equal(launches, tc.want) {
				t.Errorf("launches =\n%s\nwant\n%s", strings.Join(launches, "\n"), strings.Join(tc.want, "\n"))
			}
		})
	}
}

// Open is a launch sequence into the workspace kitty: the first panel opens the
// OS window and carries its identity, later panels split into it. Never a
// session file, which a running kitty answers with a second process.
func TestOpenBuildsTheLayoutWithLaunchSequences(t *testing.T) {
	h := newHost()
	var calls []call
	h.SetSockets(func() []string { return []string{"unix:/run/user/1000/revier-kitty-4000"} })
	h.SetRunner(func(_ context.Context, socket, _ string, args ...string) ([]byte, error) {
		calls = append(calls, call{socket, args})
		switch args[0] {
		case "launch":
			if strings.Contains(strings.Join(args, " "), "--type=os-window") {
				return []byte("7\n"), nil
			}
			return []byte("8\n"), nil
		case "set-window-title", "action":
			return nil, nil
		case "ls":
			return json.Marshal([]map[string]any{{
				"id": 3, "wm_name": "session:demo", "wm_class": "kitty",
				"tabs": []map[string]any{{"is_active": true, "windows": []map[string]any{{"id": 7, "is_active": true}, {"id": 8}}}},
			}})
		}
		t.Fatalf("unexpected call %v", args)
		return nil, nil
	})

	ref, err := h.Open(context.Background(), revier.Realization{
		Name: "session:demo", Dir: "/home/user/dev/demo",
		Match: revier.Match{Title: "^session:demo$"},
		Panels: []revier.PanelSpec{
			{Kind: revier.PanelAgent, Title: "agent", Command: []string{"claude"}, Dir: "/home/user/dev/demo"},
			{Kind: revier.PanelShell, Title: "shell", Dir: "/home/user/dev/demo"},
		},
	})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if ref.ID != "/run/user/1000/revier-kitty-4000/3" || ref.Title != "session:demo" {
		t.Errorf("ref = %+v, want the OS window around window 7", ref)
	}

	var seq []string
	for _, c := range calls {
		seq = append(seq, strings.Join(c.args, " "))
	}
	if len(seq) != 7 || seq[0] != "ls" {
		t.Fatalf("got %d calls, want ls, launch, title, launch, title, action, ls:\n%s", len(seq), strings.Join(seq, "\n"))
	}
	seq = seq[1:]
	for _, want := range []string{
		"launch --type=os-window",
		"--os-window-name session:demo", "--os-window-title session:demo",
		"--cwd /home/user/dev/demo", " claude",
	} {
		if !strings.Contains(seq[0], want) {
			t.Errorf("first launch %q lacks %q", seq[0], want)
		}
	}
	// Titles are set afterwards and temporarily: a title pinned at launch
	// would hide the agent's live title from the probe.
	if seq[1] != "set-window-title --temporary --match id:7 agent" {
		t.Errorf("first title call = %q", seq[1])
	}
	for _, want := range []string{"launch --type=window", "--match window_id:7", "--cwd /home/user/dev/demo"} {
		if !strings.Contains(seq[2], want) {
			t.Errorf("second launch %q lacks %q", seq[2], want)
		}
	}
	if seq[3] != "set-window-title --temporary --match id:8 shell" {
		t.Errorf("second title call = %q", seq[3])
	}
	// The shell's launch made it current in the tab; the agent is made
	// current again, so the tab is titled and lands as the agent's.
	if seq[4] != "action --match id:7 first_window" {
		t.Errorf("call after the titles = %q, want the first window made current in its tab", seq[4])
	}
	for _, c := range calls {
		if strings.Contains(strings.Join(c.args, " "), "--title ") || strings.Contains(strings.Join(c.args, " "), "--tab-title") {
			t.Errorf("a launch pinned a title: %v", c.args)
		}
	}
	for _, c := range calls {
		for _, a := range c.args {
			if strings.Contains(a, "--session") {
				t.Fatalf("Open used a session file: %v", c.args)
			}
		}
	}

	// Open produces what Match finds: the listing kitty gives back after the
	// launch decodes to an instance the realization's match selects.
	instances, err := h.Instances(context.Background())
	if err != nil {
		t.Fatalf("Instances: %v", err)
	}
	m, err := revier.Match{Title: "^session:demo$"}.Compile()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, inst := range instances {
		if m.Matches(inst) && inst.Ref == ref {
			found = true
		}
	}
	if !found {
		t.Errorf("Match does not find what Open produced: %+v", instances)
	}
}

func TestOpenWithoutPanelsLaunchesTheArgv(t *testing.T) {
	h := newHost()
	var calls []call
	h.SetSockets(func() []string { return []string{"unix:/run/user/1000/revier-kitty-4000"} })
	h.SetRunner(func(_ context.Context, socket, _ string, args ...string) ([]byte, error) {
		calls = append(calls, call{socket, args})
		if args[0] == "launch" {
			return []byte("7\n"), nil
		}
		return json.Marshal([]map[string]any{{"id": 1, "wm_name": "tickets:demo",
			"tabs": []map[string]any{{"windows": []map[string]any{{"id": 7}}}}}})
	})
	if _, err := h.Open(context.Background(), revier.Realization{
		Name: "tickets:demo", Launch: []string{"taskmgr-ui", "--all"}, Match: revier.Match{Title: "^tickets:demo$"},
	}); err != nil {
		t.Fatalf("Open: %v", err)
	}
	launched := false
	for _, c := range calls {
		if c.args[0] != "launch" {
			continue
		}
		launched = true
		if got := strings.Join(c.args, " "); !strings.HasSuffix(got, "taskmgr-ui --all") {
			t.Errorf("launch %q should end with the argv", got)
		}
	}
	if !launched {
		t.Error("nothing was launched")
	}
}

// The vars the core gives an Open become user vars of every window it opens,
// the first included, which is how the panel a return home lands in is found
// again. Each launch carries them as --var, so no window opens unmarked and
// no second call marks it.
func TestOpenMarksEveryWindowWithItsVars(t *testing.T) {
	h := newHost()
	var calls []string
	h.SetSockets(func() []string { return []string{"unix:/run/user/1000/revier-kitty-4000"} })
	h.SetRunner(func(_ context.Context, _, _ string, args ...string) ([]byte, error) {
		calls = append(calls, strings.Join(args, " "))
		if args[0] == "launch" {
			if slices.Contains(args, "--type=os-window") {
				return []byte("7\n"), nil
			}
			return []byte("8\n"), nil
		}
		return json.Marshal([]map[string]any{{"id": 1, "wm_name": "session:demo",
			"tabs": []map[string]any{{"windows": []map[string]any{{"id": 7}, {"id": 8}}}}}})
	})
	if _, err := h.Open(context.Background(), revier.Realization{
		Name: "session:demo", Match: revier.Match{Title: "^session:demo$"},
		Vars: map[string]string{"revier_home": "home"},
		Panels: []revier.PanelSpec{
			{Kind: revier.PanelAgent, Command: []string{"claude"}},
			{Kind: revier.PanelShell},
		},
	}); err != nil {
		t.Fatalf("Open: %v", err)
	}
	for _, want := range []string{
		"launch --type=os-window --os-window-name session:demo --os-window-title session:demo --hold --var revier_home=home --var revier_kind=agent --var REVIER_KITTY_OPEN=M claude",
		"launch --type=window --match window_id:7 --var revier_home=home --var REVIER_KITTY_OPEN=M",
	} {
		if !slices.Contains(calls, want) {
			t.Errorf("calls = %q, want %q among them", calls, want)
		}
	}
	for _, c := range calls {
		if strings.HasPrefix(c, "set-user-vars") {
			t.Errorf("calls = %q, want no second call to mark a window", calls)
		}
	}
}

// Open launches into a workspace kitty that answers, never into the kitty it
// runs in or another one listed first: that kitty's options, such as the
// popup's hidden decorations, would reach the workspace. A workspace kitty
// that is gone stays listed until the kernel drops its socket, and a launch
// into it would fail.
func TestOpenLaunchesOnlyIntoAWorkspaceKittyThatAnswers(t *testing.T) {
	h := newHost()
	var launches []call
	h.SetSockets(func() []string {
		return []string{"unix:/run/user/1000/kitty-4001", "unix:@kitty-4002", "unix:/run/user/1000/revier-kitty-4003", "unix:/run/user/1000/revier-kitty-4000"}
	})
	h.SetStarter(func(context.Context, ...string) error {
		t.Fatal("started a kitty while one answers")
		return nil
	})
	h.SetRunner(func(_ context.Context, socket, _ string, args ...string) ([]byte, error) {
		if socket == "unix:/run/user/1000/revier-kitty-4003" {
			return nil, os.ErrNotExist
		}
		if args[0] == "launch" {
			launches = append(launches, call{socket, args})
			return []byte("7\n"), nil
		}
		return json.Marshal([]map[string]any{{"id": 1, "wm_name": "tickets:demo",
			"tabs": []map[string]any{{"windows": []map[string]any{{"id": 7}}}}}})
	})
	ref, err := h.Open(context.Background(), revier.Realization{
		Name: "tickets:demo", Launch: []string{"taskmgr-ui"}, Match: revier.Match{Title: "^tickets:demo$"},
	})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if len(launches) != 1 || launches[0].socket != "unix:/run/user/1000/revier-kitty-4000" {
		t.Errorf("launches = %+v, want one, into the live workspace kitty", launches)
	}
	if ref.ID != "/run/user/1000/revier-kitty-4000/1" {
		t.Errorf("ref = %+v, want the OS window in the live workspace kitty", ref)
	}
}

// With no workspace kitty running, Open starts one on a socket discovery
// recognises, waits for it to answer, and opens the workspace in it as it
// opens every other: the kitty starts hidden, with no workspace of its own,
// also while the popup's kitty answers. The socket is a file in the runtime
// directory, which only the user can enter. The kitty's name is its own, never
// a workspace's: a window opened in it with no name takes that name, and must
// not be a second copy of the workspace. The window it hides is listed as no
// instance.
func TestOpenStartsTheWorkspaceKittyWhenNoneRuns(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", "/run/user/1000")
	h := newHost()
	var started []string
	running := false
	h.SetStarter(func(_ context.Context, args ...string) error {
		started = args
		running = true
		return nil
	})
	h.SetSockets(func() []string {
		if running {
			return []string{"unix:/run/user/1000/kitty-4001", "unix:/run/user/1000/revier-kitty-5000"}
		}
		return []string{"unix:/run/user/1000/kitty-4001"}
	})
	hidden := map[string]any{"id": 1, "wm_name": "revier-kitty",
		"tabs": []map[string]any{{"is_active": true, "windows": []map[string]any{{"id": 1, "is_active": true}}}}}
	rec := &recorder{}
	launched := 0
	h.SetRunner(func(_ context.Context, socket, _ string, args ...string) ([]byte, error) {
		rec.add(socket, args)
		if socket == "unix:/run/user/1000/kitty-4001" {
			if args[0] == "launch" {
				t.Errorf("launched %q into the popup's kitty", args)
			}
			return json.Marshal([]map[string]any{{"id": 1, "wm_name": "revier-popup"}})
		}
		switch args[0] {
		case "ls":
			windows := []map[string]any{hidden}
			if launched > 0 {
				windows = append(windows, map[string]any{"id": 2, "wm_name": "session:demo",
					"tabs": []map[string]any{{"is_active": true, "windows": []map[string]any{{"id": 2, "is_active": true}, {"id": 3}}}}})
			}
			return json.Marshal(windows)
		case "launch":
			launched++
			return []byte(strconv.Itoa(launched+1) + "\n"), nil
		}
		return nil, nil
	})

	ref, err := h.Open(context.Background(), revier.Realization{
		Name: "session:demo", Dir: "/d", Match: revier.Match{Title: "^session:demo$"},
		Panels: []revier.PanelSpec{{Title: "agent", Command: []string{"claude"}, Dir: "/d"}, {Title: "shell", Dir: "/d"}},
	})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if ref.ID != "/run/user/1000/revier-kitty-5000/2" {
		t.Errorf("ref = %+v, want the OS window launched into the workspace kitty", ref)
	}
	joined := strings.Join(started, " ")
	for _, want := range []string{"--listen-on unix:/run/user/1000/revier-kitty-{kitty_pid}", "--name revier-kitty", "--start-as=hidden"} {
		if !strings.Contains(joined, want) {
			t.Errorf("kitty started with %q, lacks %q", joined, want)
		}
	}
	for _, unwanted := range []string{"session:demo", "--title", "claude"} {
		if strings.Contains(joined, unwanted) {
			t.Errorf("kitty started with %q, holds %q: the kitty is no workspace's", joined, unwanted)
		}
	}
	var first, split bool
	for _, c := range rec.all() {
		args := strings.Join(c.args, " ")
		first = first || c.args[0] == "launch" && strings.Contains(args, "--type=os-window --os-window-name session:demo")
		split = split || c.args[0] == "launch" && strings.Contains(args, "--type=window")
	}
	if !first || !split {
		t.Errorf("calls = %+v, want the workspace and its second panel launched into the new kitty", rec.all())
	}

	instances, err := h.Instances(context.Background())
	if err != nil {
		t.Fatalf("Instances: %v", err)
	}
	for _, inst := range instances {
		if inst.Ref.ID == "/run/user/1000/revier-kitty-5000/1" {
			t.Errorf("instances = %+v, want the hidden window left out", instances)
		}
	}
}

// A kitty of the user's whose socket does not answer, as one that asks a
// password, fails no listing: it holds no workspace a survey would lose, and
// Open starts the workspace kitty past it. A workspace kitty that does not
// answer, with nothing else answering, fails the listing.
func TestAKittyOfTheUsersThatDoesNotAnswerFailsNoListing(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", "/run/user/1000")
	h := newHost()
	sockets := []string{"unix:/run/user/1000/kitty-4001"}
	h.SetSockets(func() []string { return sockets })
	h.SetRunner(func(context.Context, string, string, ...string) ([]byte, error) {
		return nil, errors.New("kitty: remote control needs a password")
	})
	started := false
	h.SetStarter(func(context.Context, ...string) error {
		started = true
		return errors.New("no kitty in this test")
	})

	if got, err := h.Instances(context.Background()); err != nil || len(got) != 0 {
		t.Errorf("Instances = %+v, %v, want none and no error", got, err)
	}
	if _, err := h.Open(context.Background(), revier.Realization{Name: "session:demo", Match: revier.Match{Title: "^session:demo$"}}); err == nil || !started {
		t.Errorf("Open = %v, started %v: want the workspace kitty started", err, started)
	}

	sockets = append(sockets, "unix:/run/user/1000/revier-kitty-4000")
	if _, err := h.Instances(context.Background()); err == nil {
		t.Error("Instances = no error while the workspace kitty does not answer, want its failure")
	}
}

// With no runtime directory, the only socket Open could ask for is one every
// user of the machine can connect to. It starts no kitty and says why. A
// relative path is no runtime directory: kitty resolves it under the
// temporary directory.
func TestOpenStartsNoKittyWithoutARuntimeDirectory(t *testing.T) {
	for _, dir := range []string{"", "run"} {
		t.Setenv("XDG_RUNTIME_DIR", dir)
		h := newHost()
		started := false
		h.SetStarter(func(context.Context, ...string) error {
			started = true
			return nil
		})
		h.SetSockets(func() []string { return nil })

		_, err := h.Open(context.Background(), revier.Realization{
			Name: "session:demo", Match: revier.Match{Title: "^session:demo$"},
			Panels: []revier.PanelSpec{{Title: "shell", Dir: "/d"}},
		})
		if err == nil || !strings.Contains(err.Error(), "XDG_RUNTIME_DIR") {
			t.Errorf("XDG_RUNTIME_DIR=%q: Open = %v, want an error that names XDG_RUNTIME_DIR", dir, err)
		}
		if started {
			t.Errorf("XDG_RUNTIME_DIR=%q: a kitty was started with no private directory for its socket", dir)
		}
	}
}

// A tab of several panels whose first window kitty will not make current
// again still opens: the action only decides which window the tab is titled
// after and lands on, so its failure is logged and every window that started
// stays, for Open and for OpenTab alike.
func TestAFailedFirstWindowActionFailsNoLaunch(t *testing.T) {
	logged := testenv.CaptureLog(t)
	h := newHost()
	h.SetSockets(func() []string { return []string{"unix:/run/user/1000/revier-kitty-4000"} })
	h.SetRunner(func(_ context.Context, _, _ string, args ...string) ([]byte, error) {
		switch args[0] {
		case "launch":
			if strings.Contains(strings.Join(args, " "), "--type=os-window") {
				return []byte("7\n"), nil
			}
			return []byte("8\n"), nil
		case "set-window-title":
			return nil, nil
		case "action":
			return nil, errors.New("no such action")
		case "ls":
			return json.Marshal([]map[string]any{{
				"id": 3, "wm_name": "session:demo", "wm_class": "kitty",
				"tabs": []map[string]any{{"is_active": true, "windows": []map[string]any{{"id": 7, "is_active": true}, {"id": 8}}}},
			}})
		}
		t.Errorf("unexpected call %v", args)
		return nil, nil
	})
	panels := []revier.PanelSpec{{Kind: revier.PanelAgent, Command: []string{"claude"}}, {Kind: revier.PanelShell}}
	if _, err := h.Open(t.Context(), revier.Realization{Name: "session:demo", Panels: panels}); err != nil {
		t.Errorf("Open: %v, want the launch to stand", err)
	}
	if _, err := h.OpenTab(t.Context(), revier.TargetRef{Host: "kitty", ID: "/run/user/1000/revier-kitty-4000/3"}, revier.Realization{Panels: panels}, nil); err != nil {
		t.Errorf("OpenTab: %v, want the tab to stand", err)
	}
	if n := strings.Count(logged.String(), `"msg":"kitty: first window current"`); n != 2 {
		t.Errorf("logged %d lines of the failed action, want 2:\n%s", n, logged)
	}
}
