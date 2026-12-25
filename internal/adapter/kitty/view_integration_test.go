//go:build integration

// Layer L3: the kitty view against a `kitten @ ls` of the workspace
// kitty that shows an hc instance, and a recording runner. The listing is
// built from a recorded kitty 0.48 one, with the windows that attach hc
// terminals and the vars the view gives them: a real view opens windows on a
// desktop, which no test may reach.
package kitty_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hk9890/revier/internal/adapter/kitty"
	"github.com/hk9890/revier/internal/fsutil"
	"github.com/hk9890/revier/internal/testenv"
	"github.com/hk9890/revier/pkg/revier"
)

// viewOn is a view whose workspace kitty answers ls with the file and every
// launch with the next window id from 10, recording each call.
func viewOn(t *testing.T, file string) (*kitty.View, *recorder) {
	t.Helper()
	t.Setenv("XDG_RUNTIME_DIR", "/run/user/1000")
	t.Setenv("REVIER_STATE_HOME", t.TempDir())
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	v := &kitty.View{Runtime: attaching{}}
	k := v.Kitty()
	*k = *newRemote()
	rec := &recorder{}
	var mu sync.Mutex
	next := 10
	k.SetSockets(func() []string { return []string{workspace} })
	k.SetOwnSocket(func() string { return workspace })
	k.SetRunner(func(_ context.Context, socket string, args ...string) ([]byte, error) {
		rec.add(socket, args)
		switch args[0] {
		case "ls":
			return raw, nil
		case "launch":
			mu.Lock()
			defer mu.Unlock()
			next++
			return []byte(strconv.Itoa(next-1) + "\n"), nil
		}
		return nil, nil
	})
	return v, rec
}

// hiddenOnly is a workspace kitty that shows nothing yet: its hidden window
// alone.
func hiddenOnly(t *testing.T) string {
	t.Helper()
	return editedListing(t, func(raw string) string {
		return raw[:strings.Index(raw, "\n  },\n  {")] + "\n  }\n]\n"
	})
}

// editedListing writes the recorded listing, changed by edit, to a file of
// the test's own, and returns its path.
func editedListing(t *testing.T, edit func(string) string) string {
	t.Helper()
	path := t.TempDir() + "/ls.json"
	if err := os.WriteFile(path, []byte(edit(recorded(t))), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// recorded is the recorded listing.
func recorded(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile("testdata/ls-hc-view.json")
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// launches is the arguments of every launch, in order.
func launches(rec *recorder) [][]string {
	var out [][]string
	for _, c := range rec.all() {
		if c.args[0] == "launch" {
			out = append(out, c.args[1:])
		}
	}
	return out
}

// An instance no window shows gets one OS window titled as the instance, a
// kitty tab per tab and a kitty window per panel, each attaching its
// terminal under the vars that map it back, and none held: the attach ends
// with its terminal.
func TestShowOpensAnOSWindowWithATabPerTabAndAWindowPerPanel(t *testing.T) {
	v, rec := viewOn(t, hiddenOnly(t))
	opened, err := v.Show(t.Context(), demo, true)
	if err != nil || !opened {
		t.Fatalf("Show = %v, %v; want a window opened", opened, err)
	}
	watcher := filepath.Join(os.Getenv("REVIER_STATE_HOME"), "kitty-view-watcher.py")
	if _, err := os.Stat(watcher); err != nil {
		t.Errorf("the focus watcher the windows load: %v", err)
	}
	vars := func(panel string) []string {
		return []string{"--watcher", watcher, "--var", "REVIER_VIEW_PANEL=" + panel, "--var", "REVIER_VIEW_INSTANCE=core1/0a1b2c3d4e5f6a7b", "env", "HC_SOCKET=/s.sock", "/bin/hc", "attach", panel}
	}
	want := [][]string{
		slices.Concat([]string{"--type=os-window", "--os-window-name", "session:demo", "--os-window-title", "session:demo"}, vars("t1")),
		slices.Concat([]string{"--type=tab", "--location=last", "--match", "window_id:10"}, vars("t2")),
		slices.Concat([]string{"--type=window", "--match", "window_id:11"}, vars("t3")),
	}
	got := launches(rec)
	if len(got) != len(want) {
		t.Fatalf("launches = %q, want %q", got, want)
	}
	for i := range want {
		if !slices.Equal(got[i], want[i]) {
			t.Errorf("launch %d = %q, want %q", i, got[i], want[i])
		}
		if slices.Contains(got[i], "--hold") {
			t.Errorf("launch %d holds its window: %q", i, got[i])
		}
	}
}

// A title of the user's survives the round trip: it goes to kitty as one
// argument, and comes back from the listing as it went, with the colon of a
// title template, a newline and a non-ASCII letter in it.
func TestAViewWindowsTitleSurvivesTheRoundTrip(t *testing.T) {
	const title = "session:shop: ü\nnext"
	inst := demo
	inst.Title, inst.Ref.Title = title, title

	v, rec := viewOn(t, hiddenOnly(t))
	if opened, err := v.Show(t.Context(), inst, true); err != nil || !opened {
		t.Fatalf("Show = %v, %v; want a window opened", opened, err)
	}
	got := launches(rec)
	if len(got) == 0 || !slices.Equal(got[0][:5], []string{"--type=os-window", "--os-window-name", title, "--os-window-title", title}) {
		t.Fatalf("first launch = %q, want the title %q as one argument", got, title)
	}

	quoted, err := json.Marshal(title)
	if err != nil {
		t.Fatal(err)
	}
	v, _ = viewOn(t, editedListing(t, func(raw string) string {
		return strings.Replace(raw, `"wm_name": "session:demo"`, `"wm_name": `+string(quoted), 1)
	}))
	if ref, err := v.Focused(t.Context()); err != nil || ref.Title != title {
		t.Errorf("Focused = %+v, %v; want the title %q", ref, err, title)
	}
}

// The view names the hc instance that the workspace window kitty marks as
// focused last shows. A mark on the hidden window names none: it shows no
// instance.
func TestTheViewNamesTheInstanceOfTheWindowFocusedLast(t *testing.T) {
	v, _ := viewOn(t, editedListing(t, func(raw string) string {
		return strings.Replace(raw, "\n    \"is_focused\": true,", "\n    \"is_focused\": false,\n    \"last_focused\": true,", 1)
	}))
	if ref, err := v.LastFocusedInstance(t.Context()); err != nil || ref != demo.Ref {
		t.Errorf("LastFocusedInstance = %+v, %v; want %+v", ref, err, demo.Ref)
	}

	v, _ = viewOn(t, editedListing(t, func(raw string) string {
		return strings.Replace(raw, "\n    \"is_focused\": false,", "\n    \"is_focused\": false,\n    \"last_focused\": true,", 1)
	}))
	if ref, err := v.LastFocusedInstance(t.Context()); err != nil || !ref.IsZero() {
		t.Errorf("LastFocusedInstance with the hidden window marked = %+v, %v; want none", ref, err)
	}
}

// Two workspace kitties that each mark a window leave no order between them,
// so none is reported. One that does not answer may hold the mark, and fails
// the search.
func TestTheInstanceFocusedLastNeedsTheOneMark(t *testing.T) {
	const second = "unix:/run/user/1000/revier-kitty-7000"
	raw := strings.Replace(recorded(t), "\n    \"is_focused\": true,", "\n    \"is_focused\": false,\n    \"last_focused\": true,", 1)
	v, _ := viewOn(t, "testdata/ls-hc-view.json")
	v.Kitty().SetSockets(func() []string { return []string{workspace, second} })
	answers := true
	v.Kitty().SetRunner(func(_ context.Context, socket string, _ ...string) ([]byte, error) {
		if socket == second && !answers {
			return nil, os.ErrNotExist
		}
		return []byte(raw), nil
	})
	if ref, err := v.LastFocusedInstance(t.Context()); err != nil || !ref.IsZero() {
		t.Errorf("LastFocusedInstance over two marks = %+v, %v; want none", ref, err)
	}
	answers = false
	if ref, err := v.LastFocusedInstance(t.Context()); err == nil {
		t.Errorf("LastFocusedInstance with a workspace kitty that does not answer = %+v; want an error", ref)
	}
}

// leftOver is the fixture with every window that attached a terminal gone and
// the tab of kitty's own keeping the OS window open.
func leftOver(raw string) string {
	start := strings.Index(raw, "      {\n        \"id\": 2,\n        \"title\": \"taskmgr-ui\"")
	end := strings.Index(raw, "      {\n        \"id\": 4,\n        \"title\": \"zsh\"")
	return raw[:start] + raw[end:]
}

// An OS window of the workspace's title that a tab of kitty's own keeps open
// takes the workspace back: a second window of the title would make every
// later raise fail. A script's Show without open leaves it alone.
func TestShowDrawsInTheWindowATabOfKittysOwnKeptOpen(t *testing.T) {
	v, rec := viewOn(t, editedListing(t, leftOver))
	if opened, err := v.Show(t.Context(), demo, false); err != nil || opened || len(launches(rec)) != 0 {
		t.Fatalf("Show without open = %v, %v, launches %q; want nothing", opened, err, launches(rec))
	}
	opened, err := v.Show(t.Context(), demo, true)
	if err != nil || !opened {
		t.Fatalf("Show = %v, %v; want the instance shown now", opened, err)
	}
	got := launches(rec)
	heads := [][]string{
		{"--type=tab", "--location=last", "--match", "window_id:6"},
		{"--type=tab", "--location=last", "--match", "window_id:6"},
		{"--type=window", "--match", "window_id:11"},
	}
	if len(got) != len(heads) {
		t.Fatalf("launches = %q, want the tabs in the window that is there", got)
	}
	for i, head := range heads {
		if !slices.Equal(got[i][:len(head)], head) {
			t.Errorf("launch %d = %q, want it to open with %q", i, got[i], head)
		}
	}

	other := demo
	other.Title, other.Ref.Title = "session:other", "session:other"
	v, rec = viewOn(t, editedListing(t, leftOver))
	if _, err := v.Show(t.Context(), other, true); err != nil {
		t.Fatalf("Show of another workspace: %v", err)
	}
	if got := launches(rec); len(got) == 0 || got[0][0] != "--type=os-window" {
		t.Errorf("launches = %q, want a window of its own for another title", got)
	}
}

// awayOn is awayWindows over a recorded listing whose workspace shows an
// instance of box.
func awayOn(t *testing.T, edit func(string) string) (*kitty.Away, *recorder, revier.TargetRef) {
	t.Helper()
	ref := revier.TargetRef{Host: "hc", ID: "c0re/0123"}.OnMachine("box")
	v, rec := viewOn(t, editedListing(t, func(raw string) string {
		return edit(strings.ReplaceAll(raw, demo.Ref.ID, ref.ID))
	}))
	return kitty.AwayOver(v), rec, ref
}

// The windows of another machine are found by their vars, and a key's window names its panel there.
func TestAwayFindsTheWindowsOfAnotherMachine(t *testing.T) {
	away, _, ref := awayOn(t, func(raw string) string { return raw })
	if got, panel, err := away.AwayPanel(t.Context(), "2"); err != nil || got.ID != ref.ID || panel != "t1" {
		t.Errorf("AwayPanel = %+v, %q, %v; want t1 of %s", got, panel, err, ref.ID)
	}
	if got, panel, err := away.AwayPanel(t.Context(), "6"); err != nil || !got.IsZero() || panel != "" {
		t.Errorf("AwayPanel of kitty's own window = %+v, %q, %v; want none", got, panel, err)
	}
	if now, _, err := away.AwayFocused(t.Context()); err != nil || now.ID != ref.ID {
		t.Errorf("AwayFocused = %+v, %v; want %s", now, err, ref.ID)
	}
	away, _, ref = awayOn(t, func(raw string) string {
		return strings.Replace(raw, "\n    \"is_focused\": true,", "\n    \"is_focused\": false,\n    \"last_focused\": true,", 1)
	})
	if now, last, err := away.AwayFocused(t.Context()); err != nil || !now.IsZero() || last.ID != ref.ID {
		t.Errorf("AwayFocused with another program in front = %+v, %+v, %v; want %s last", now, last, err, ref.ID)
	}

	v, _ := viewOn(t, "testdata/ls-hc-view.json")
	own := kitty.AwayOver(v)
	if now, last, err := own.AwayFocused(t.Context()); err != nil || !now.IsZero() || !last.IsZero() {
		t.Errorf("AwayFocused with a window of this machine = %+v, %+v, %v; want none", now, last, err)
	}
	if got, _, err := own.AwayPanel(t.Context(), "2"); err != nil || !got.IsZero() {
		t.Errorf("AwayPanel in a window of this machine = %+v, %v; want none", got, err)
	}
}

// What a key could not do on the other machine is said over its window, as an
// argument and no script. The next key is pressed in what says so, and still
// means the window under it; it says nothing twice.
func TestTellStandsOverItsWindow(t *testing.T) {
	away, rec, ref := awayOn(t, func(raw string) string { return raw })
	const text = "box: no answer; $(reboot)"
	if err := away.Tell(t.Context(), ref, "t1", text); err != nil {
		t.Fatal(err)
	}
	got := launches(rec)
	if len(got) != 1 || !slices.Equal(got[0][:5], []string{"--type=overlay", "--match", "window_id:2", "--next-to", "id:2"}) || got[0][len(got[0])-1] != text {
		t.Fatalf("launches = %q, want the text over window 2", got)
	}
	note := got[0][slices.Index(got[0], "--var")+1]
	name, value, _ := strings.Cut(note, "=")

	away, rec, ref = awayOn(t, func(raw string) string {
		return strings.ReplaceAll(raw, `"user_vars": {}`, `"user_vars": {"`+name+`": "`+value+`"}`)
	})
	if got, panel, err := away.AwayPanel(t.Context(), "6"); err != nil || got.ID != ref.ID || panel != "t1" {
		t.Errorf("AwayPanel in the note = %+v, %q, %v; want t1 of %s", got, panel, err, ref.ID)
	}
	if err := away.Tell(t.Context(), ref, "t1", text); err != nil || len(launches(rec)) != 0 {
		t.Errorf("a second Tell = %v, launches %q; want none", err, launches(rec))
	}
	// Over another panel it is said again, and a key that named no panel means
	// the active one.
	if err := away.Tell(t.Context(), ref, "t3", text); err != nil || len(launches(rec)) != 1 {
		t.Errorf("Tell over t3 = %v, launches %q; want one", err, launches(rec))
	}
	away, rec, ref = awayOn(t, func(raw string) string { return raw })
	if err := away.Tell(t.Context(), ref, "", text); err != nil {
		t.Fatal(err)
	}
	active := launches(rec)[0]
	if note := active[slices.Index(active, "--var")+1]; !strings.HasPrefix(note, name+"=t") {
		t.Errorf("a note over the active window is %q, want its panel named", note)
	}
	if err := away.Tell(t.Context(), revier.TargetRef{Host: "hc", ID: "gone"}, "", text); err == nil {
		t.Error("Tell with no window said nothing of it")
	}
}

// After its runtime stopped, a workspace's windows wait for the next one under
// the title the workspace opens with again. The new window takes their place:
// the raise finds a window by its title. One that shows a live terminal of
// another instance stays.
func TestShowClosesTheWindowsThatWaitUnderItsTitle(t *testing.T) {
	again := demo
	again.Ref.ID = "core1/fedcba9876543210"
	for name, tc := range map[string]struct {
		attached string
		want     []string
	}{
		"no attach":         {"0", []string{"close-window", "--match", "id:2"}},
		"an attach runs on": {"1", nil},
	} {
		t.Run(name, func(t *testing.T) {
			v, rec := viewOn(t, editedListing(t, func(raw string) string {
				return strings.Replace(raw, `"user_vars": {"REVIER_VIEW_PANEL": "t1"`, `"user_vars": {"revier_attached": "`+tc.attached+`", "REVIER_VIEW_PANEL": "t1"`, 1)
			}))
			if _, err := v.Show(t.Context(), again, true); err != nil {
				t.Fatalf("Show: %v", err)
			}
			var closed []string
			for _, c := range rec.all() {
				if i := slices.Index(c.args, "close-window"); i >= 0 {
					closed = c.args[i:]
				}
			}
			if !slices.Equal(closed, tc.want) {
				t.Errorf("closed %q, want %q", closed, tc.want)
			}
		})
	}
}

// A window starts in its panel's directory, where kitty opens what a key of
// the user's opens beside it; a panel with none leaves it to kitty.
func TestShowStartsEachWindowInItsPanelsDirectory(t *testing.T) {
	v, rec := viewOn(t, hiddenOnly(t))
	inst := demo
	inst.Panels = slices.Clone(demo.Panels)
	inst.Panels[1].Dir = "/home/user/dev/demo"
	if _, err := v.Show(t.Context(), inst, true); err != nil {
		t.Fatalf("Show: %v", err)
	}
	for i, args := range launches(rec) {
		at := slices.Index(args, "--cwd")
		if i != 1 && at >= 0 {
			t.Errorf("launch %d = %q, want no directory", i, args)
		}
		if i == 1 && (at < 0 || args[at+1] != "/home/user/dev/demo") {
			t.Errorf("launch %d = %q, want its panel's directory", i, args)
		}
	}
}

// Without open, an instance no window shows opens none: a script's tab opens
// no window.
func TestShowWithoutOpenOpensNoWindow(t *testing.T) {
	v, rec := viewOn(t, hiddenOnly(t))
	if opened, err := v.Show(t.Context(), demo, false); err != nil || opened {
		t.Fatalf("Show = %v, %v; want nothing opened", opened, err)
	}
	if got := launches(rec); len(got) != 0 {
		t.Errorf("launches = %q, want none", got)
	}
}

// A window that shows the instance gets only what it lacks: a tab of no
// shown panel opens last, beside the OS window's current window, on its first
// panel, and a panel of a shown tab splits into that tab. The kitty has the
// keyboard, so it is kept where it is.
func TestShowAddsOnlyWhatTheWindowLacks(t *testing.T) {
	v, rec := viewOn(t, "testdata/ls-hc-view.json")
	more := demo
	more.Panels = append(slices.Clone(demo.Panels), revier.Panel{ID: "t9", Tab: "b"}, revier.Panel{ID: "t4", Tab: "c"}, revier.Panel{ID: "t5", Tab: "c"})
	opened, err := v.Show(t.Context(), more, true)
	if err != nil || opened {
		t.Fatalf("Show = %v, %v; want the window it has", opened, err)
	}
	got := launches(rec)
	heads := [][]string{
		{"--type=window", "--match", "window_id:3", "--keep-focus"},
		{"--type=tab", "--location=last", "--match", "window_id:3", "--keep-focus"},
		{"--type=window", "--match", "window_id:11", "--keep-focus"},
	}
	if len(got) != len(heads) {
		t.Fatalf("launches = %q, want t9 split into the agent tab, then a tab of t4 and t5", got)
	}
	for i, head := range heads {
		if !slices.Equal(got[i][:len(head)], head) {
			t.Errorf("launch %d = %q, want it to open with %q", i, got[i], head)
		}
	}
	if !slices.Contains(got[0], "REVIER_VIEW_PANEL=t9") || !slices.Contains(got[2], "REVIER_VIEW_PANEL=t5") {
		t.Errorf("launches = %q, want t9, t4 and t5", got)
	}
	// t5's launch made it current in the new tab; t4, its first, is made
	// current again in that tab alone. The tab t9 joined keeps its own.
	var actions []string
	for _, c := range rec.all() {
		if c.args[0] == "action" {
			actions = append(actions, strings.Join(c.args, " "))
		}
	}
	if want := []string{"action --match id:11 first_window"}; !slices.Equal(actions, want) {
		t.Errorf("actions = %q, want %q", actions, want)
	}
}

// Every call takes and returns hc's refs and addresses, read from the vars
// of the kitty windows: the focused OS window is the hc instance, the
// current window its terminal, and a terminal its window.
func TestTheViewMapsHcRefsAndKittyWindowsBothWays(t *testing.T) {
	v, rec := viewOn(t, "testdata/ls-hc-view.json")
	ctx := t.Context()

	if got, err := v.Focused(ctx); err != nil || got != demo.Ref {
		t.Errorf("Focused = %+v, %v; want %+v", got, err, demo.Ref)
	}
	if got, err := v.FocusedPanel(ctx, demo.Ref); err != nil || got != "t2" {
		t.Errorf("FocusedPanel = %s, %v; want t2, the agent tab's current window", got, err)
	}
	focuses := func() []string {
		var out []string
		for _, c := range rec.all() {
			if c.args[0] == "focus-window" {
				out = append(out, c.socket+" "+strings.Join(c.args[1:], " "))
			}
		}
		return out
	}
	if err := v.FocusPanel(ctx, demo.Ref, "t3"); err != nil {
		t.Fatalf("FocusPanel: %v", err)
	}
	if err := v.Focus(ctx, demo.Ref); err != nil {
		t.Fatalf("Focus: %v", err)
	}
	if got, want := focuses(), []string{workspace + " --match id:4", workspace + " --match id:3"}; !slices.Equal(got, want) {
		t.Errorf("focuses = %q, want %q", got, want)
	}

	other := revier.TargetRef{Host: "hc", ID: "core1/ffffffffffffffff"}
	if err := v.Focus(ctx, other); err == nil {
		t.Error("Focus of an instance no window shows passed")
	}
	if err := v.FocusPanel(ctx, demo.Ref, "t9"); err == nil {
		t.Error("FocusPanel of a terminal no window shows passed")
	}
	if err := v.FocusTab(ctx, demo.Ref, "t3"); err != nil {
		t.Fatalf("FocusTab: %v", err)
	}
	if last := rec.all()[len(rec.all())-1]; strings.Join(last.args, " ") != "focus-tab --match window_id:4" {
		t.Errorf("last call = %q, want the tab of window 4, which shows t3", last.args)
	}
}

// A key passes the kitty window id; the view maps it to the hc terminal that
// window attaches, in the instance that holds it. kitty's own window beside
// them attaches nothing, and is outside every workspace.
// An id that is no window of that kitty, as an hc address, and any id from
// a command outside kitty, is hc's to look up.
func TestFindPanelMapsAKittyWindowToTheTerminalItAttaches(t *testing.T) {
	v, _ := viewOn(t, "testdata/ls-hc-view.json")
	ctx := t.Context()
	instances := []revier.Instance{{Ref: revier.TargetRef{Host: "hc", ID: "core1/1111111111111111"}}, demo}

	ref, panel, err := v.FindPanel(ctx, instances, "4")
	if err != nil || ref != demo.Ref || panel != "t3" {
		t.Errorf("FindPanel(4) = %+v, %s, %v; want %+v, t3", ref, panel, err, demo.Ref)
	}
	if ref, _, err := v.FindPanel(ctx, instances, "6"); err != nil || !ref.IsZero() {
		t.Errorf("FindPanel(6) = %+v, %v; want none: kitty's own tab", ref, err)
	}
	if ref, _, err := v.FindPanel(ctx, instances[:1], "4"); err != nil || !ref.IsZero() {
		t.Errorf("FindPanel of a terminal hc no longer lists = %+v, %v; want none", ref, err)
	}
	if _, _, err := v.FindPanel(ctx, instances, "t3"); !errors.Is(err, revier.ErrNoViewPanel) {
		t.Errorf("FindPanel of an hc address = %v, want it hc's to look up", err)
	}
	v.Kitty().SetOwnSocket(func() string { return "" })
	if _, _, err := v.FindPanel(ctx, instances, "4"); !errors.Is(err, revier.ErrNoViewPanel) {
		t.Errorf("FindPanel from no kitty = %v, want it hc's to look up", err)
	}
}

// A tab outside a workspace is kitty's own, beside the key's window, in the
// kitty the key was pressed in: a shell unheld, an agent held once it
// ends. With no directory asked for, it starts in
// the key's window's, which kitty alone lists.
func TestOpenBesideIsAKittyTabBesideTheKeysWindow(t *testing.T) {
	dir := t.TempDir()
	v, rec := viewOn(t, withDir(t, dir))
	ctx := t.Context()
	if err := v.OpenBeside(ctx, "6", revier.PanelSpec{Kind: revier.PanelShell, Dir: "/elsewhere"}); err != nil {
		t.Fatalf("OpenBeside: %v", err)
	}
	if err := v.OpenBeside(ctx, "6", revier.PanelSpec{Kind: revier.PanelAgent, Command: []string{"claude"}}); err != nil {
		t.Fatalf("OpenBeside agent: %v", err)
	}
	got := launches(rec)
	want := [][]string{
		{"--type=tab", "--match", "window_id:6", "--cwd", "/elsewhere"},
		{"--type=tab", "--match", "window_id:6", "--hold", "--var", "revier_kind=agent", "--cwd", dir, "claude"},
	}
	if len(got) != 2 || !slices.Equal(got[0], want[0]) || !slices.Equal(got[1], want[1]) {
		t.Errorf("launches = %q, want %q", got, want)
	}
}

// Hiding panels closes the windows that attach them in one command, and
// nothing when no window shows them. It lists the key's own kitty alone, and
// closes nothing beside a Show that holds on to the lock.
func TestHidePanelsClosesTheWindowsOfThePanelsAlone(t *testing.T) {
	ref := revier.TargetRef{Host: "hc", ID: "core1/0a1b2c3d4e5f6a7b"}
	for _, tc := range []struct {
		name   string
		panels []revier.PanelID
		want   []string
	}{
		{"a tab of two", []revier.PanelID{"t2", "t3"}, []string{"ls", "close-window --match id:3 or id:4"}},
		{"shown by no window", []revier.PanelID{"t99"}, []string{"ls"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v, ran := restOn(t, recorded(t))
			if err := v.HidePanels(t.Context(), ref, tc.panels); err != nil {
				t.Fatalf("HidePanels: %v", err)
			}
			if !slices.Equal(*ran, tc.want) {
				t.Errorf("ran %q, want %q", *ran, tc.want)
			}
		})
	}
	t.Run("while a Show runs", func(t *testing.T) {
		v, ran := restOn(t, recorded(t))
		lock, _, err := fsutil.Lock(t.Context(), filepath.Join(os.Getenv("REVIER_STATE_HOME"), "kitty-view.lock"), 0o600)
		if err != nil {
			t.Fatal(err)
		}
		defer fsutil.Unlock(lock)
		if err := v.HidePanels(t.Context(), ref, []revier.PanelID{"t2"}); !errors.Is(err, context.DeadlineExceeded) || len(*ran) != 0 {
			t.Errorf("HidePanels = %v, ran %q; want it to give up the wait for the lock", err, *ran)
		}
	})
}

// ownSplit is the fixture with window 4 a split of kitty's own beside window
// 3, which shows t2.
func ownSplit(raw string) string {
	return strings.Replace(raw, `{"REVIER_VIEW_PANEL": "t3", "REVIER_VIEW_INSTANCE": "core1/0a1b2c3d4e5f6a7b"}`, "{}", 1)
}

// A tab has a rest when a window of it attaches no terminal: a split of
// kitty's own. A tab of terminals alone, an hc address and a command outside
// kitty have none.
func TestTabRestIsTheTabThatHoldsAWindowOfKittysOwn(t *testing.T) {
	v, _ := viewOn(t, editedListing(t, ownSplit))
	for panel, want := range map[revier.PanelID]string{"3": "3", "2": "", "t2": ""} {
		if got, err := v.TabRest(t.Context(), panel); err != nil || got != want {
			t.Errorf("TabRest(%s) = %q, %v; want %q", panel, got, err, want)
		}
	}
	v.Kitty().SetOwnSocket(func() string { return "" })
	if got, err := v.TabRest(t.Context(), "3"); err != nil || got != "" {
		t.Errorf("TabRest from no kitty = %q, %v; want none", got, err)
	}
}

// restOn is a view whose kitty answers each listing with the next of
// listings, the last one again after that, and the commands it ran.
func restOn(t *testing.T, listings ...string) (*kitty.View, *[]string) {
	t.Helper()
	v, _ := viewOn(t, "testdata/ls-hc-view.json")
	ran, lists := &[]string{}, 0
	v.Kitty().SetRunner(func(_ context.Context, _ string, args ...string) ([]byte, error) {
		if args[0] != "ls" {
			*ran = append(*ran, strings.Join(args, " "))
			return nil, nil
		}
		*ran = append(*ran, "ls")
		lists++
		return []byte(listings[min(lists, len(listings))-1]), nil
	})
	return v, ran
}

// The rest of a tab closes by the action kitty's own key runs, which asks
// where the person set kitty to, once the windows of the ended terminals are
// gone. A kitty before 0.50, which lists no program status, runs an action on
// its active window alone, so the window is focused first there.
func TestCloseTabRestRunsKittysOwnCloseOnceTheTerminalsAreGone(t *testing.T) {
	split := ownSplit(recorded(t))
	ended := strings.Replace(split, `{"REVIER_VIEW_PANEL": "t2", "REVIER_VIEW_INSTANCE": "core1/0a1b2c3d4e5f6a7b"}`, "{}", 1)
	status := func(raw string) string {
		return strings.ReplaceAll(raw, `"user_vars": {}`, `"program_status": [], "user_vars": {}`)
	}
	for _, tc := range []struct {
		name     string
		listings []string
		want     []string
	}{
		{"kitty 0.50", []string{status(split), status(ended)}, []string{"ls", "ls", "action --match id:3 close_tab"}},
		{"kitty before 0.50", []string{split, ended}, []string{"ls", "ls", "focus-window --match id:3", "action --match id:3 close_tab"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v, ran := restOn(t, tc.listings...)
			if err := v.CloseTabRest(t.Context(), "3"); err != nil {
				t.Fatalf("CloseTabRest: %v", err)
			}
			if !slices.Equal(*ran, tc.want) {
				t.Errorf("ran %q, want %q", *ran, tc.want)
			}
		})
	}
}

// A tab gone since closes nothing, also where a window it held is in another
// tab now: kitty moves a window docked to the OS window into the next tab
// when its tab ends.
func TestCloseTabRestLeavesTheTabADockMovedTo(t *testing.T) {
	split := ownSplit(recorded(t))
	moved := strings.Replace(split, `"id": 3,
        "title"`, `"id": 33,
        "title"`, 1)
	if moved == split {
		t.Fatal("tab 3 is not in the listing")
	}
	v, ran := restOn(t, moved)
	if err := v.CloseTabRest(t.Context(), "3"); err != nil || !slices.Equal(*ran, []string{"ls"}) {
		t.Errorf("CloseTabRest = %v, ran %q; want one listing and no close", err, *ran)
	}
}

// A key's window in a directory removed since gets kitty's own default
// directory: kitty starts no process in a removed one.
func TestOpenBesideDropsARemovedDirectory(t *testing.T) {
	v, rec := viewOn(t, withDir(t, t.TempDir()+"/removed"))
	if err := v.OpenBeside(t.Context(), "6", revier.PanelSpec{Kind: revier.PanelShell}); err != nil {
		t.Fatalf("OpenBeside: %v", err)
	}
	got := launches(rec)
	if want := []string{"--type=tab", "--match", "window_id:6"}; len(got) != 1 || !slices.Equal(got[0], want) {
		t.Errorf("launches = %q, want %q", got, want)
	}
}

// withDir is the fixture with the directory of window 6, kitty's own tab
// beside the workspace, moved to dir.
func withDir(t *testing.T, dir string) string {
	t.Helper()
	return editedListing(t, func(raw string) string {
		return strings.ReplaceAll(raw, "/home/user/dev/demo", dir)
	})
}

// A tab added to a window that was there stays when kitty will not make its
// first window current again: the failure is logged, and Show succeeds.
func TestShowKeepsATabWhoseFirstWindowActionFailed(t *testing.T) {
	logged := testenv.CaptureLog(t)
	v, _ := viewOn(t, "testdata/ls-hc-view.json")
	raw, err := os.ReadFile("testdata/ls-hc-view.json")
	if err != nil {
		t.Fatal(err)
	}
	next := 10
	v.Kitty().SetRunner(func(_ context.Context, _ string, args ...string) ([]byte, error) {
		switch args[0] {
		case "ls":
			return raw, nil
		case "launch":
			next++
			return []byte(strconv.Itoa(next-1) + "\n"), nil
		case "action":
			return nil, errors.New("no such action")
		}
		return nil, nil
	})
	more := demo
	more.Panels = append(slices.Clone(demo.Panels), revier.Panel{ID: "t4", Tab: "c"}, revier.Panel{ID: "t5", Tab: "c"})
	if opened, err := v.Show(t.Context(), more, true); err != nil || opened {
		t.Fatalf("Show = %v, %v; want the window it has, with the tab added", opened, err)
	}
	if !strings.Contains(logged.String(), `"msg":"kitty: first window current"`) {
		t.Errorf("the failed action was not logged:\n%s", logged)
	}
}

// The view says which records each of its windows still keeps of the panel it
// attaches: an empty list for one that dropped them, and no entry for a window
// opened so late that its attach may not have passed the records on, nor for a
// window of the user's. It is one listing per kitty, whatever the panels.
func TestKeptRecordsAreTheWindowsOwn(t *testing.T) {
	window := func(raw, panel, status string) string {
		at := `"user_vars": {"REVIER_VIEW_PANEL": "` + panel + `"`
		if !strings.Contains(raw, at) {
			t.Fatalf("no window of %s in the listing", panel)
		}
		return strings.Replace(raw, at, `"program_status": `+status+", "+at, 1)
	}
	v, rec := viewOn(t, editedListing(t, func(raw string) string {
		raw = window(raw, "t1", `[]`)
		raw = window(raw, "t3", `[], "created_at": `+strconv.FormatInt(time.Now().Add(time.Hour).UnixNano(), 10))
		raw = window(raw, "t2", `[{"id": "", "state": "done", "kind": null, "progress": null, "app": "claude-code", "title": "", "msg": ""}]`)
		return strings.ReplaceAll(raw, `"user_vars": {},`, `"program_status": [], "user_vars": {},`)
	}))
	got, err := v.KeptRecords(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	ref := revier.TargetRef{Host: "hc", ID: demo.Ref.ID}
	want := []revier.KeptRecords{
		{Ref: ref, Panel: "t1"},
		{Ref: ref, Panel: "t2", Records: []revier.ProgramStatus{{State: "done", App: "claude-code"}}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("kept = %+v, want %+v", got, want)
	}
	if n := len(rec.all()); n != 1 {
		t.Errorf("%d calls, want one listing of the one workspace kitty", n)
	}
}

// A window whose attach the core's restart ended hears nothing of its panel, so
// it says nothing of what was seen: not while it has no attach, and not until
// the next one had the time to pass the records on.
func TestAWindowWithoutItsAttachKeepsNoRecords(t *testing.T) {
	for _, tc := range []struct {
		name, attached string
		kept           int
	}{
		{"no attach", "0", 0},
		{"an attach just started", strconv.FormatInt(time.Now().Add(time.Hour).UnixNano(), 10), 0},
		{"an attach that runs a while", "1", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v, _ := viewOn(t, editedListing(t, func(raw string) string {
				at := `"user_vars": {"REVIER_VIEW_PANEL": "t1"`
				if !strings.Contains(raw, at) {
					t.Fatal("no window of t1 in the listing")
				}
				return strings.Replace(raw, at, `"program_status": [], "user_vars": {"revier_attached": "`+tc.attached+`", "REVIER_VIEW_PANEL": "t1"`, 1)
			}))
			if got, err := v.KeptRecords(t.Context()); err != nil || len(got) != tc.kept {
				t.Errorf("kept = %+v, %v; want %d entries", got, err, tc.kept)
			}
		})
	}
}

// A kitty before 0.50 lists no records, so nothing says what was seen there.
func TestAKittyThatKeepsNoRecordsGivesNoEntry(t *testing.T) {
	v, _ := viewOn(t, "testdata/ls-hc-view.json")
	if got, err := v.KeptRecords(t.Context()); err != nil || len(got) != 0 {
		t.Errorf("kept = %+v, %v; want none", got, err)
	}
}
