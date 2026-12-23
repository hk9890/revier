// What SplitPanel asks of hc, against a core the test serves itself.
package hc_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/hk9890/revier/internal/adapter/hc"
	"github.com/hk9890/revier/internal/panelstart"
	"github.com/hk9890/revier/pkg/revier"
)

// twoTabs is a workspace of a tickets tab, t1, and an agent tab of an agent
// and a shell, t2 and t3.
func twoTabs(t *testing.T, h *hc.Host) revier.TargetRef {
	t.Helper()
	ref, err := h.Open(t.Context(), revier.Realization{Name: "home", Launch: []string{"sh"}})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if _, err := h.OpenTab(t.Context(), ref, revier.Realization{Panels: []revier.PanelSpec{
		{Kind: revier.PanelAgent, Command: []string{"sh"}}, {Kind: revier.PanelShell},
	}}, nil); err != nil {
		t.Fatalf("OpenTab: %v", err)
	}
	return ref
}

// A split is one more terminal under the labels of the tab that holds the
// panel, last in that tab and before the next, in its directory. Two splits
// of one tab are named apart: hc refuses a name twice.
func TestSplitPanelAddsATerminalToTheTabOfThePanel(t *testing.T) {
	c, sock := newCore(t)
	h := &hc.Host{Socket: sock}
	ref := twoTabs(t, h)
	dir := t.TempDir()
	spec := revier.PanelSpec{Kind: revier.PanelShell, Title: "shell", Dir: dir}

	first, err := h.SplitPanel(t.Context(), ref, "t1", spec, map[string]string{"revier_target": "tickets"})
	if err != nil {
		t.Fatalf("SplitPanel: %v", err)
	}
	if _, err := h.SplitPanel(t.Context(), ref, first, spec, nil); err != nil {
		t.Fatalf("second SplitPanel: %v", err)
	}
	panels := listing(t, h, ref)
	var got []string
	for _, p := range panels {
		got = append(got, p.ID.String())
	}
	if first != "t4" || !slices.Equal(got, []string{"t1", "t4", "t5", "t2", "t3"}) {
		t.Fatalf("split %s, panels %v; want t4 and t5 after t1, before the agent tab", first, got)
	}
	if panels[1].Tab != panels[0].Tab || panels[2].Tab != panels[0].Tab || panels[1].Vars["revier_target"] != "tickets" {
		t.Errorf("panels = %+v, want the splits in the tab of t1, the first with its var", panels[:3])
	}
	runs := c.paramsOf("terminal.run")
	if runs[3]["cwd"] != dir || runs[3]["rm"] != true || runs[3]["name"] == runs[4]["name"] {
		t.Errorf("runs = %v and %v, want a shell in %s that goes with its exit, each of a name of its own", runs[3], runs[4], dir)
	}
}

// A split that does not start, or ends at once, closes nothing else: the
// agent beside it works on.
func TestAFailedSplitLeavesTheTab(t *testing.T) {
	c, sock := newCore(t)
	h := &hc.Host{Socket: sock}
	ref := twoTabs(t, h)
	c.exitRun = 4
	_, err := h.SplitPanel(t.Context(), ref, "t2", revier.PanelSpec{Command: []string{"true"}}, nil)
	if want := panelstart.ExitedAtOnce(revier.PanelSpec{Command: []string{"true"}}).Error(); err == nil || err.Error() != want {
		t.Errorf("SplitPanel = %v, want %q", err, want)
	}
	if got := c.records(); !slices.Equal(got, []string{"t1", "t2", "t3"}) {
		t.Errorf("terminals = %v, want the three from before", got)
	}
}

// Two splits that start at once read the same last place, so one that fails
// finds its own terminal by its name, not by its place in the tab: here t4
// holds the place the failed split t5 has too.
func TestAFailedSplitLeavesASplitOfTheSamePlace(t *testing.T) {
	c, sock := newCore(t)
	h := &hc.Host{Socket: sock}
	ref := twoTabs(t, h)
	c.panelOf = map[int]string{4: "2", 5: "2"}
	if _, err := h.SplitPanel(t.Context(), ref, "t2", revier.PanelSpec{Command: []string{"sh"}}, nil); err != nil {
		t.Fatalf("SplitPanel: %v", err)
	}
	c.exitRun = 5
	if _, err := h.SplitPanel(t.Context(), ref, "t2", revier.PanelSpec{Command: []string{"true"}}, nil); err == nil {
		t.Error("a split whose program ended at once passed")
	}
	if got := c.records(); !slices.Equal(got, []string{"t1", "t2", "t3", "t4"}) {
		t.Errorf("terminals = %v, want the other split t4 left", got)
	}
}

func TestSplitPanelRefusesWhatIsNoPanelOfTheInstance(t *testing.T) {
	c, sock := newCore(t)
	h := &hc.Host{Socket: sock}
	ref := twoTabs(t, h)
	c.add(&fakeTerminal{Address: "t9", State: "live"})
	if _, err := h.SplitPanel(t.Context(), ref, "t9", revier.PanelSpec{}, nil); !errors.Is(err, revier.ErrPanelGone) {
		t.Errorf("a terminal of another instance: err = %v, want ErrPanelGone", err)
	}
	if _, err := h.SplitPanel(t.Context(), revier.TargetRef{Host: "hc", ID: "core1/t9"}, "t9", revier.PanelSpec{}, nil); err == nil {
		t.Error("a terminal started by hand took a split")
	}
	if runs := c.paramsOf("terminal.run"); len(runs) != 3 {
		t.Errorf("ran %d terminals, want the workspace's three alone", len(runs))
	}
}
