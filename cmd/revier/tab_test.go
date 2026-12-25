package main

import (
	"errors"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/testenv"
	"github.com/hk9890/revier/pkg/revier"
)

// The close key in the window of a working agent ends every terminal of its
// tab, the declared shell beside it too, asks nothing and prints nothing:
// a kitty key runs it, with no terminal to read it in.
func TestTabCloseEndsTheTabsTerminalsAndPrintsNothing(t *testing.T) {
	a, rt := viewedDesktop(t, revier.StatusWorking)
	var out strings.Builder
	a.out = &out
	project, err := a.closeTab(t.Context(), "7")
	if err != nil || project != "demo" {
		t.Fatalf("closeTab = %q, %v; want demo closed", project, err)
	}
	if out.Len() != 0 {
		t.Errorf("printed %q, want nothing", out.String())
	}
	if !slices.Equal(rt.ClosedPanels, []revier.PanelID{"1", "2"}) {
		t.Errorf("panels closed = %v, want the workspace's own tab whole", rt.ClosedPanels)
	}
}

// A split of kitty's own in the tab goes with it: the key closes the whole
// tab, also when a terminal of it does not end (decisions/0229).
func TestTabCloseClosesTheViewsOwnWindowsOfTheTab(t *testing.T) {
	for _, tc := range []struct {
		name     string
		closeErr error
	}{
		{"terminals ended", nil},
		{"a terminal still open", errors.New("terminal.close refused")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, rt := viewedDesktop(t, revier.StatusIdle)
			rt.CloseErr = tc.closeErr
			view := a.core.View.(*hosttest.FakeView)
			view.Rest = map[revier.PanelID]string{"7": "tab4"}
			if _, err := a.closeTab(t.Context(), "7"); (err != nil) != (tc.closeErr != nil) {
				t.Fatalf("closeTab: %v", err)
			}
			if !slices.Equal(view.RestClosed, []string{"tab4"}) {
				t.Errorf("rest closed = %v, want tab4", view.RestClosed)
			}
		})
	}
}

// The tab leaves the screen before its programs end: a terminal that does not
// end has its window closed all the same. A view that cannot close the windows
// does not keep the programs from ending.
func TestTabCloseHidesTheTabBeforeItsProgramsEnd(t *testing.T) {
	t.Run("a terminal still open", func(t *testing.T) {
		a, rt := viewedDesktop(t, revier.StatusIdle)
		rt.CloseErr = errors.New("terminal.kill refused")
		if _, err := a.closeTab(t.Context(), "7"); err == nil {
			t.Fatal("closeTab passed, want the runtime's refusal")
		}
		if hidden := a.core.View.(*hosttest.FakeView).Hidden; !slices.Equal(hidden, []revier.PanelID{"1", "2"}) {
			t.Errorf("hidden = %v, want the tab's panels", hidden)
		}
	})
	t.Run("the view fails", func(t *testing.T) {
		a, rt := viewedDesktop(t, revier.StatusIdle)
		a.core.View.(*hosttest.FakeView).HideErr = errors.New("kitty does not answer")
		logged := testenv.CaptureLog(t)
		if _, err := a.closeTab(t.Context(), "7"); err != nil {
			t.Fatalf("closeTab: %v", err)
		}
		if !slices.Equal(rt.ClosedPanels, []revier.PanelID{"1", "2"}) {
			t.Errorf("panels closed = %v, want the tab's", rt.ClosedPanels)
		}
		if !strings.Contains(logged.String(), `"msg":"tab hide"`) {
			t.Errorf("log = %s, want the view's failure", logged)
		}
	})
}

// The tab is hidden before the close surveys.
func TestTabCloseHidesTheTabBeforeItsSurvey(t *testing.T) {
	a, rt := viewedDesktop(t, revier.StatusIdle)
	view := a.core.View.(*hosttest.FakeView)
	lists, hidden := 0, 0
	rt.OnInstances = func() {
		// The first listing finds the tab; the second is the close's.
		if lists++; lists == 2 {
			hidden = len(view.Hidden)
		}
	}
	if _, err := a.closeTab(t.Context(), "7"); err != nil {
		t.Fatalf("closeTab: %v", err)
	}
	if hidden != 2 {
		t.Errorf("%d panels hidden at the survey, want the tab's 2", hidden)
	}
}

// A press while another tab of the project closes does nothing, as a repeat of
// a key held too long. It passes: the key's fallback would close kitty's tab.
func TestTabCloseWhileAnotherRunsDoesNothing(t *testing.T) {
	a, rt := viewedDesktop(t, revier.StatusWorking)
	release, ok := a.core.Ledger.TryTabClose("demo")
	if !ok {
		t.Fatal("the lock is held before the test took it")
	}
	if project, err := a.closeTab(t.Context(), "7"); err != nil || project != "demo" {
		t.Fatalf("closeTab = %q, %v; want demo and no error", project, err)
	}
	if hidden := a.core.View.(*hosttest.FakeView).Hidden; len(hidden) != 0 || len(rt.ClosedPanels) != 0 {
		t.Errorf("hidden %v, closed %v; want nothing", hidden, rt.ClosedPanels)
	}
	release()
	if _, err := a.closeTab(t.Context(), "7"); err != nil || len(rt.ClosedPanels) != 2 {
		t.Errorf("after the release: %v, closed %v; want the tab closed", err, rt.ClosedPanels)
	}
}

// A window no workspace holds closes nothing and fails, so the key's
// fallback closes kitty's tab.
func TestTabCloseOfAWindowNoWorkspaceHoldsFails(t *testing.T) {
	a, rt := viewedDesktop(t, revier.StatusIdle)
	_, err := a.closeTab(t.Context(), "8")
	if !errors.Is(err, core.ErrNoWorkspace) || !strings.Contains(err.Error(), "nothing closed") {
		t.Errorf("err = %v, want ErrNoWorkspace and nothing closed said", err)
	}
	if status, say := outcome(err); status == 0 || !say {
		t.Errorf("outcome = %d, %v; want a failure, printed", status, say)
	}
	if len(rt.ClosedPanels) != 0 {
		t.Errorf("panels closed = %v, want none", rt.ClosedPanels)
	}
}

// tab close takes --panel and nothing else, and refuses before it reads the
// configuration.
func TestTabCloseNeedsAPanel(t *testing.T) {
	for _, args := range [][]string{{"tab", "close"}, {"tab", "close", "--panel", "7", "extra"}} {
		if err := run(io.Discard, args); err == nil || !strings.Contains(err.Error(), "usage: revier tab close --panel <id>") {
			t.Errorf("%q: err = %v, want the usage", args, err)
		}
	}
}

// A tab the runtime does not close fails and names the panel.
func TestTabCloseThatLeavesAPanelOpenFails(t *testing.T) {
	a, rt := viewedDesktop(t, revier.StatusIdle)
	rt.CloseErr = errors.New("terminal.close refused")
	_, err := a.closeTab(t.Context(), "7")
	if err == nil || !strings.Contains(err.Error(), "panel 7") || !strings.Contains(err.Error(), "terminal.close refused") {
		t.Fatalf("err = %v, want the panel and the runtime's refusal named", err)
	}
	if status, say := outcome(err); status == 0 || !say {
		t.Errorf("outcome = %d, %v; want a failure, printed", status, say)
	}
}
