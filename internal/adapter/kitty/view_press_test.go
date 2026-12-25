// The kitty view over a fake hc runtime, against a workspace kitty that a test
// plays from what the view asked of it: ls answers with the windows its
// launches made, in the shape of a recorded kitty 0.48 listing.
// A real view opens windows on a desktop, which no test may reach.
package kitty_test

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/hk9890/revier/internal/adapter/kitty"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/pkg/revier"
)

// panelOf is the hc panel the kitty window id attaches.
func (k *playedKitty) panelOf(id int) string {
	k.mu.Lock()
	defer k.mu.Unlock()
	o, t := k.find(id)
	for _, win := range k.windows[o].Tabs[t].Windows {
		if win.ID == id {
			return win.UserVars["REVIER_VIEW_PANEL"]
		}
	}
	return ""
}

// Two Shows at once, as two presses of two revier processes, open one OS
// window: the second lists the kitty after the first opened it, and adds
// nothing.
func TestTwoShowsAtOnceOpenOneWindow(t *testing.T) {
	k := played(t)
	k.slow = 50 * time.Millisecond
	views := []*kitty.View{k.viewOver(t, attaching{}), k.viewOver(t, attaching{})}
	opened := make([]bool, len(views))
	errs := make([]error, len(views))
	var wg sync.WaitGroup
	for i, v := range views {
		wg.Go(func() { opened[i], errs[i] = v.Show(t.Context(), demo, true) })
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		t.Fatalf("Show: %v", err)
	}
	if n := k.osWindows(demo.Title); n != 1 || opened[0] == opened[1] {
		t.Errorf("%d OS windows titled %s, opened %v; want one, opened by one Show", n, demo.Title, opened)
	}
}

// A workspace kitty whose ls fails may show the instance, so the Show fails
// and opens no window beside the one it may have, also when the kitty answers
// the next ls, as a busy one does.
func TestAShowWhoseKittyDoesNotAnswerOpensNothing(t *testing.T) {
	k := played(t)
	k.lsErr, k.lsFails = errors.New("kitten @ ls: timed out"), 1
	v := k.viewOver(t, attaching{})
	if opened, err := v.Show(t.Context(), demo, true); err == nil || opened {
		t.Errorf("Show = %v, %v; want it failed", opened, err)
	}
	if n := k.osWindows(demo.Title); n != 0 {
		t.Errorf("%d OS windows, want none", n)
	}
}

// attachingRuntime is the fake hc runtime as the view attaches it.
type attachingRuntime struct{ *hosttest.FakeRuntime }

func (attachingRuntime) AttachPanel(_ revier.TargetRef, panel revier.PanelID) ([]string, error) {
	return []string{"hc", "attach", panel.String()}, nil
}

// A press on a workspace whose kitty windows were closed opens them again,
// and with no focus recorded, as no watcher runs here, ends with the active
// tab current: each window the view draws takes the keyboard, so without the
// core's focus the last tab would be.
func TestAWindowOpenedAgainHasTheActiveTabCurrent(t *testing.T) {
	rt := attachingRuntime{hosttest.NewRuntime("hc")}
	k := played(t)
	c := &core.Core{Runtime: rt, View: k.viewOver(t, rt)}
	p := core.PrepareProject(revier.Project{Name: "demo", Path: "/p", Targets: []revier.Target{
		{Name: "home", Home: true, Runtime: &revier.Realization{
			Name: "demo", Match: revier.Match{Title: "^demo$"},
			Tabs: []revier.TargetName{"agent", "tickets"}, Active: "agent"}},
		{Name: "agent", Runtime: &revier.Realization{Inside: "home", Panels: []revier.PanelSpec{
			{Kind: revier.PanelAgent, Command: []string{"claude"}}, {Kind: revier.PanelShell},
		}}},
		{Name: "tickets", Runtime: &revier.Realization{Inside: "home", Launch: []string{"taskmgr-ui"}}},
	}})
	if _, _, err := c.ActivateWaiting(t.Context(), p, "home", nil); err != nil {
		t.Fatalf("press: %v", err)
	}
	active := k.panelOf(k.focused[len(k.focused)-1])

	k.closeAll()
	k.focused = nil
	if _, _, err := c.ActivateWaiting(t.Context(), p, "home", nil); err != nil {
		t.Fatalf("press again: %v", err)
	}
	if k.osWindows("demo") != 1 || len(k.focused) == 0 {
		t.Fatalf("OS windows %d, focuses %v; want the window again, focused", k.osWindows("demo"), k.focused)
	}
	if got := k.panelOf(k.focused[len(k.focused)-1]); got != active {
		t.Errorf("current panel %s, want the active agent tab's %s, as the launch left it", got, active)
	}
}

// A press on a workspace whose kitty windows were closed opens them again on
// the panel that had the focus last, as the focus watcher recorded it: here
// the shell beside the agent, though the active tab is the agent's.
func TestAWindowOpenedAgainLandsOnThePanelThatHadTheFocusLast(t *testing.T) {
	rt := attachingRuntime{hosttest.NewRuntime("hc")}
	k := played(t)
	c := &core.Core{Runtime: rt, View: k.viewOver(t, rt)}
	p := core.PrepareProject(revier.Project{Name: "demo", Path: "/p", Targets: []revier.Target{
		{Name: "home", Home: true, Runtime: &revier.Realization{
			Name: "demo", Match: revier.Match{Title: "^demo$"},
			Tabs: []revier.TargetName{"agent", "tickets"}, Active: "agent"}},
		{Name: "agent", Runtime: &revier.Realization{Inside: "home", Panels: []revier.PanelSpec{
			{Kind: revier.PanelAgent, Command: []string{"claude"}}, {Kind: revier.PanelShell},
		}}},
		{Name: "tickets", Runtime: &revier.Realization{Inside: "home", Launch: []string{"taskmgr-ui"}}},
	}})
	res, _, err := c.ActivateWaiting(t.Context(), p, "home", nil)
	if err != nil {
		t.Fatalf("press: %v", err)
	}
	instances, err := rt.Instances(t.Context())
	if err != nil || len(instances) != 1 || len(instances[0].Panels) != 3 {
		t.Fatalf("instances = %+v, %v; want one of three panels", instances, err)
	}
	agent, shell := instances[0].Panels[0], instances[0].Panels[1]
	if shell.Tab != agent.Tab {
		t.Fatalf("panels %+v, want the agent and its shell in one tab first", instances[0].Panels)
	}
	recordFocus(t, res.ID, shell.ID.String(), agent.ID.String())

	k.closeAll()
	if _, _, err := c.ActivateWaiting(t.Context(), p, "home", nil); err != nil {
		t.Fatalf("press again: %v", err)
	}
	if got := k.activePanel(); got != shell.ID.String() {
		t.Errorf("current panel %s, want the shell %s, which had the focus last", got, shell.ID)
	}
}

// activePanel is the hc panel of the current window in the active tab of the
// OS window with the keyboard.
func (k *playedKitty) activePanel() string {
	k.mu.Lock()
	defer k.mu.Unlock()
	for _, w := range k.windows {
		if !w.IsFocused {
			continue
		}
		for _, tab := range w.Tabs {
			if !tab.IsActive {
				continue
			}
			for _, win := range tab.Windows {
				if win.IsActive {
					return win.UserVars["REVIER_VIEW_PANEL"]
				}
			}
		}
	}
	return ""
}

// currentOf is the hc panel of the current window in the tab-th tab of the
// OS window titled title.
func (k *playedKitty) currentOf(title string, tab int) string {
	k.mu.Lock()
	defer k.mu.Unlock()
	for _, w := range k.windows {
		if w.WMName != title {
			continue
		}
		for _, win := range w.Tabs[tab].Windows {
			if win.IsActive {
				return win.UserVars["REVIER_VIEW_PANEL"]
			}
		}
	}
	return ""
}

// recordFocus writes the focus watcher's file as it is once the instance's
// panels had the focus, the most recent first.
func recordFocus(t *testing.T, instance string, panels ...string) {
	t.Helper()
	raw, err := json.Marshal(map[string][]string{instance: panels})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(os.Getenv("REVIER_STATE_HOME"), "kitty-view-focus.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

// Each window the view opens carries its panel's vars as user vars,
// before the view's own: a kitty watcher of
// the user's reads revier.PanelKindVar there to tell an agent's window.
func TestAViewWindowCarriesItsPanelsVars(t *testing.T) {
	k := played(t)
	inst := demo
	inst.Panels = slices.Clone(demo.Panels)
	inst.Panels[1].Vars = map[string]string{revier.PanelKindVar: "agent", "revier_target": "agent"}
	if opened, err := k.viewOver(t, attaching{}).Show(t.Context(), inst, true); err != nil || !opened {
		t.Fatalf("Show = %v, %v; want a window opened", opened, err)
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	for _, w := range k.windows {
		for _, tab := range w.Tabs {
			for _, win := range tab.Windows {
				panel := win.UserVars["REVIER_VIEW_PANEL"]
				want := map[string]string{"REVIER_VIEW_PANEL": panel, "REVIER_VIEW_INSTANCE": demo.Ref.ID}
				if panel == "t2" {
					want[revier.PanelKindVar], want["revier_target"] = "agent", "agent"
				}
				if !maps.Equal(win.UserVars, want) {
					t.Errorf("window of %s has %v, want %v", panel, win.UserVars, want)
				}
			}
		}
	}
}

// Each tab of a new window has its first panel current, the agent of an
// agent tab and not its shell, which kitty launched last: the tab shows the
// title of its current panel.
func TestEachTabOfANewWindowHasItsFirstPanelCurrent(t *testing.T) {
	k := played(t)
	if opened, err := k.viewOver(t, attaching{}).Show(t.Context(), demo, true); err != nil || !opened {
		t.Fatalf("Show = %v, %v; want a window opened", opened, err)
	}
	if got := k.currentOf(demo.Title, 1); got != "t2" {
		t.Errorf("current panel of the second tab %s, want its first, t2", got)
	}
}

// Each tab of a window opened again has current the panel that had the focus
// last in it, as the focus watcher recorded it, and the window ends on its
// first tab, as a new one does: the core makes current the tab it lands on.
func TestEachTabOfAWindowOpenedAgainHasThePanelThatHadTheFocusLast(t *testing.T) {
	k := played(t)
	recordFocus(t, demo.Ref.ID, "t3", "t1")
	v := k.viewOver(t, attaching{})
	if opened, err := v.Show(t.Context(), demo, true); err != nil || !opened {
		t.Fatalf("Show = %v, %v; want a window opened", opened, err)
	}
	if got := k.currentOf(demo.Title, 1); got != "t3" {
		t.Errorf("current panel of the second tab %s, want t3, which had the focus last there", got)
	}
	if got := k.activePanel(); got != "t1" {
		t.Errorf("current panel %s, want t1, of the first tab", got)
	}
	if got := v.LastFocused(t.Context(), demo.Ref); !slices.Equal(got, []revier.PanelID{"t3", "t1"}) {
		t.Errorf("LastFocused = %v, want the recorded t3, t1", got)
	}
}

// A new window over several tabs ends on its first: each tab it launches takes the keyboard, so without a
// focus the last would be current.
func TestANewWindowEndsOnItsFirstTab(t *testing.T) {
	k := played(t)
	v := k.viewOver(t, attaching{})
	if opened, err := v.Show(t.Context(), demo, true); err != nil || !opened {
		t.Fatalf("Show = %v, %v; want a window opened", opened, err)
	}
	if got := k.activePanel(); got != "t1" {
		t.Errorf("current panel %s, want t1, of the first tab", got)
	}
}

// A key from a kitty that does not answer is hc's to look up: the address
// alone may name the workspace.
func TestFindPanelInAKittyThatDoesNotAnswerIsTheRuntimes(t *testing.T) {
	k := played(t)
	k.lsErr, k.lsFails = errors.New("kitten @ ls: timed out"), 1
	v := k.viewOver(t, attaching{})
	if _, _, err := v.FindPanel(t.Context(), []revier.Instance{demo}, "t1"); !errors.Is(err, revier.ErrNoViewPanel) {
		t.Errorf("FindPanel = %v, want it hc's to look up", err)
	}
}

// A Show waits for the lock another process's Show holds only as long as its
// context runs, and then fails, opening nothing.
func TestAShowWaitsForTheLockOnlyWhileItsContextRuns(t *testing.T) {
	k := played(t)
	f, err := os.OpenFile(filepath.Join(os.Getenv("REVIER_STATE_HOME"), "kitty-view.lock"), os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	if opened, err := k.viewOver(t, attaching{}).Show(ctx, demo, true); !errors.Is(err, context.DeadlineExceeded) || opened {
		t.Errorf("Show = %v, %v; want it failed at its deadline", opened, err)
	}
	if n := k.osWindows(demo.Title); n != 0 {
		t.Errorf("%d OS windows, want none", n)
	}
}
