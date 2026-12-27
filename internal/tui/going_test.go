package tui_test

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/testenv"
	"github.com/hk9890/revier/internal/theme"
	"github.com/hk9890/revier/internal/tui"
	"github.com/hk9890/revier/pkg/revier"
)

// goingWorld is the surface over two projects, work and play, each with a home
// and two command targets, docs and web, on a clock the test moves. Every run
// of a command ends with the error err holds then.
func goingWorld(t *testing.T) (m tui.Model, now *time.Time, err *error) {
	t.Helper()
	err = new(error)
	rt := hosttest.NewRuntime("rt")
	c := &core.Core{Runtime: rt, View: rt, Run: func(context.Context, []string, string) error { return *err }}
	var declared []revier.Project
	for _, name := range []revier.ProjectName{"work", "play"} {
		declared = append(declared, revier.Project{Name: name, Path: t.TempDir(), Targets: []revier.Target{
			{Name: "home", Home: true, Runtime: &revier.Realization{Name: string(name), Launch: []string{"x"}, Match: revier.Match{Title: "^" + string(name) + "$"}}},
			{Name: "docs", Command: &revier.Command{Run: []string{"docs"}}},
			{Name: "web", Key: "ctrl-shift-o", Command: &revier.Command{Run: []string{"web"}}},
		}})
	}
	m, now = clocked(resize(refreshed(t, c, hosttest.Prepare(declared), emptyState(t)), 150, 30))
	return m, now, err
}

// spunAfter is the surface once wait has passed and the spinner turned.
func spunAfter(m tui.Model, now *time.Time, wait time.Duration) tui.Model {
	*now = now.Add(wait)
	m, _ = update(m, tui.Spin())
	return m
}

// opening is the target rows of the pane that say so.
func opening(m tui.Model) []string {
	var out []string
	for line := range strings.Lines(pane(m)) {
		for _, name := range []string{"home", "docs", "web"} {
			if strings.Contains(line, " "+name+" ") && strings.Contains(line, " opening") {
				out = append(out, name)
			}
		}
	}
	return out
}

// atRest is the names of the projects whose row has the stopped mark.
func atRest(m tui.Model) []string {
	var out []string
	for _, name := range []string{"work", "play"} {
		for _, line := range rows(m) {
			left, _, _ := strings.Cut(line, "│")
			if strings.Contains(left, " "+name) && strings.Contains(left, theme.Default().Glyphs.Stopped) {
				out = append(out, name)
			}
		}
	}
	return out
}

// A press that opens something shows that it is at work once it takes time: the
// target's row says opening, and the spinner stands on it and in place of the
// project's mark. The sign goes with the answer of a command and of a failure,
// which no survey shows more of, and the footer keeps its keys.
func TestAPressThatTakesTimeShowsOnItsRows(t *testing.T) {
	for how, fails := range map[string]error{"opened": nil, "failed": errors.New("exit status 3")} {
		m, now, err := goingWorld(t)
		*err = fails
		m, _ = press(m, "alt+t")
		m, _ = press(m, "down")
		keys := footer(m)
		m, answer := press(m, "enter")
		if soon := spunAfter(m, now, 299*time.Millisecond); len(opening(soon)) != 0 || !slices.Equal(atRest(soon), []string{"work", "play"}) {
			t.Errorf("a press shows before it takes time:\n%s", screen(soon))
		}
		m = spunAfter(m, now, time.Millisecond)
		if got := opening(m); !slices.Equal(got, []string{"docs"}) || !slices.Equal(atRest(m), []string{"play"}) {
			t.Errorf("opening %v, stopped %v; want docs opening and work busy:\n%s", got, atRest(m), screen(m))
		}
		if footer(m) != keys {
			t.Errorf("footer = %q, want it as before the press: %q", footer(m), keys)
		}
		if turned := spunAfter(m, now, 0); rows(turned)[0] == rows(m)[0] || pane(turned) == pane(m) {
			t.Errorf("the spinner stands still:\n%s", screen(turned))
		}
		for what, m := range map[string]tui.Model{"a survey": survey(m), "a survey that failed": silence(m, m.Core().Runtime.(*hosttest.FakeRuntime)), "a resize": resize(m, 120, 24)} {
			if got := opening(m); !slices.Equal(got, []string{"docs"}) || slices.Contains(atRest(m), "work") {
				t.Errorf("opening %v after %s, want docs still:\n%s", got, what, screen(m))
			}
		}
		m = run(m, answer)
		if len(opening(m)) != 0 || len(atRest(m)) != 2 {
			t.Errorf("the sign stays once the press %s:\n%s", how, screen(m))
		}
		if _, next := update(m, tui.Spin()); next != nil {
			t.Errorf("the spinner goes on once the press %s", how)
		}
	}
}

// A press that answers at once draws no sign, whenever the next frame comes.
func TestAPressThatAnswersAtOnceDrawsNoSign(t *testing.T) {
	m, now, _ := goingWorld(t)
	m, answer := press(m, "enter")
	m = spunAfter(m, now, 100*time.Millisecond)
	m = spunAfter(run(m, answer), now, time.Second)
	if len(opening(m)) != 0 || len(atRest(m)) != 2 {
		t.Errorf("a sign of a press that answered:\n%s", screen(m))
	}
}

// A survey starts with the answer that opened a workspace, and the sign stands
// until it has looked: the row goes from opening to running, and does not read as
// stopped in between, as if the press had failed. A survey that began before the
// answer does not end the sign, and where none comes it ends by itself.
func TestAnOpenedTargetGoesFromOpeningToRunning(t *testing.T) {
	m, now, _ := goingWorld(t)
	m, answer := press(m, "enter")
	m = spunAfter(m, now, time.Second)
	if !strings.Contains(oneLine(m), "Status opening") {
		t.Errorf("pane:\n%s\nwant the project's status to say what its home's row says", pane(m))
	}
	early := m.Survey()()
	m, asked := deliver(m, answer)
	var after []tea.Msg
	each(asked, func(msg tea.Msg) { after = append(after, msg) })
	// The first is the spinner's next frame.
	if len(after) != 3 {
		t.Fatalf("the answer is followed by %d messages, want a frame, the survey and the end of the sign", len(after))
	}
	seen, gone := after[1], after[2]
	for when, m := range map[string]tui.Model{"with the answer": m, "after a survey from before it": first(update(m, early))} {
		if got := opening(m); !slices.Equal(got, []string{"home"}) || !slices.Equal(atRest(m), []string{"play"}) {
			t.Errorf("opening %v, stopped %v %s; want the sign kept", got, atRest(m), when)
		}
	}
	if late := first(update(m, gone)); len(opening(late)) != 0 {
		t.Errorf("opening %v with no survey, want the sign gone by itself", opening(late))
	}
	m, _ = update(m, seen)
	if len(opening(m)) != 0 || !slices.Equal(atRest(m), []string{"play"}) || strings.Count(pane(m), theme.Default().Glyphs.Running+" running") != 2 {
		t.Errorf("the pane:\n%s\nwant the project and its home running", pane(m))
	}
}

// A target that the last survey found running is not said to open, whether it
// ran at the press or came up during it, before its sign or after: its state
// would go back from running to opening.
func TestATargetThatRunsIsNotOpening(t *testing.T) {
	const early = 100 * time.Millisecond
	for name, wait := range map[string]struct{ beforeThePress, beforeTheSurvey time.Duration }{
		"running at the press":      {beforeThePress: early},
		"seen before the sign":      {beforeTheSurvey: early},
		"seen while the sign is on": {beforeTheSurvey: time.Second},
	} {
		t.Run(name, func(t *testing.T) {
			m, now, _ := goingWorld(t)
			rt := m.Core().Runtime.(*hosttest.FakeRuntime)
			if wait.beforeThePress > 0 {
				rt.Add("work", "kitty")
				m = survey(m)
			}
			m, answer := press(m, "enter")
			if wait.beforeTheSurvey > 0 {
				m = spunAfter(m, now, wait.beforeTheSurvey)
				rt.Add("work", "kitty")
				m = survey(m)
			}
			runs := func(when string) {
				t.Helper()
				if len(opening(m)) != 0 || !strings.Contains(oneLine(m), "Status "+theme.Default().Glyphs.Running+" running") || !strings.Contains(rows(m)[0], theme.Default().Glyphs.Running) {
					t.Errorf("%s: opening %v, want work and its home running:\n%s", when, opening(m), screen(m))
				}
			}
			runs("at the survey")
			m = spunAfter(m, now, time.Second)
			runs("a second later")
			m = resize(m, 120, 24)
			runs("after a resize")
			m = spunAfter(silence(m, rt), now, time.Second)
			if len(opening(m)) != 0 {
				t.Errorf("a survey that failed: opening %v, want no sign:\n%s", opening(m), screen(m))
			}
			m = survey(m)
			runs("after the next survey")
			again, second := press(m, "enter")
			m = spunAfter(again, now, time.Second)
			runs("after a second press")
			m = run(run(m, answer), second)
			runs("after the answers")
		})
	}
}

// What the surface knows as it is raised can be old: a workspace that closed since
// opens, and says so once a survey found it stopped.
func TestATargetThatClosedSinceTheLastSurveyOpens(t *testing.T) {
	m, now, _ := goingWorld(t)
	rt := m.Core().Runtime.(*hosttest.FakeRuntime)
	rt.Add("work", "kitty")
	m = survey(m)
	closeAll(t, rt)
	m, answer := press(m, "enter")
	early := m.Survey()()
	for name, m := range map[string]tui.Model{
		"while it opens":                  first(update(m, early)),
		"as it answers before the survey": first(update(first(deliver(spunAfter(m, now, time.Second), answer)), early)),
	} {
		m = spunAfter(m, now, time.Second)
		if got := opening(m); !slices.Equal(got, []string{"home"}) || !slices.Equal(atRest(m), []string{"play"}) {
			t.Errorf("%s: opening %v, stopped %v; want the home of work opening:\n%s", name, got, atRest(m), screen(m))
		}
	}
}

// A survey that was out as the target opened may have looked before it did. The one
// after it follows at once, and not a refresh later, which without the focus is
// ten seconds.
func TestASurveyThatWasOutIsFollowedAtOnce(t *testing.T) {
	m, now, _ := goingWorld(t)
	m, answer := press(m, "enter")
	m, _ = update(m, m.Ticked()) // a survey is out
	m, _ = update(spunAfter(m, now, time.Second), tea.BlurMsg{})
	m = run(m, answer)
	if wait := m.Interval(); wait != 0 {
		t.Errorf("the next survey comes %s after the one that is out, want it at once", wait)
	}
}

// A hidden popup makes no survey: a raise after it does not show what opened from
// it as opening still.
func TestAnOpenedTargetIsNotOpeningAtTheNextRaise(t *testing.T) {
	m, now, _ := goingWorld(t)
	m, answer := press(m.WithPopup(), "enter")
	m = run(spunAfter(m, now, time.Second).HiddenByEsc(), answer)
	if m = m.Raised(); len(opening(m)) != 0 {
		t.Errorf("opening %v at the raise, want none", opening(m))
	}
}

// Presses that run at one time each show their own sign, on one project and on
// two, and one that ends takes its own alone. A second press of one target
// keeps the sign until both have ended.
func TestEachPressShowsItsOwnSign(t *testing.T) {
	m, now, _ := goingWorld(t)
	m, docs := press(downs(first(press(m, "alt+t")), 1), "enter")
	m, web := press(downs(m, 1), "enter")
	m, again := press(m, "enter")
	m, _ = press(m, "tab")
	m, _ = send(downs(m, 1), tea.KeyPressMsg{Code: 'o', Mod: tea.ModCtrl | tea.ModShift})
	m = spunAfter(m, now, time.Second)
	if got := opening(m); !slices.Equal(got, []string{"web"}) || len(atRest(m)) != 0 {
		t.Errorf("opening %v of play, stopped %v; want web, and both projects busy:\n%s", got, atRest(m), screen(m))
	}
	m, _ = press(m, "up")
	if got := opening(m); !slices.Equal(got, []string{"docs", "web"}) {
		t.Errorf("opening %v of work, want docs and web", got)
	}
	m = run(m, docs)
	if got := opening(m); !slices.Equal(got, []string{"web"}) {
		t.Errorf("opening %v once docs ended, want web", got)
	}
	if m = run(m, web); !slices.Equal(opening(m), []string{"web"}) {
		t.Errorf("opening %v with the second press of web out, want web", opening(m))
	}
	if m = run(m, again); len(opening(m)) != 0 || !slices.Equal(atRest(m), []string{"work"}) {
		t.Errorf("opening %v, stopped %v; want work stopped again and play busy", opening(m), atRest(m))
	}
}

func first(m tui.Model, _ tea.Cmd) tui.Model { return m }

// Where no pane is on the screen the project's row alone shows the press, by
// Enter and by a target key the desktop took over the popup.
func TestANarrowTerminalShowsThePressOnTheProjectsRow(t *testing.T) {
	for how, asks := range map[string]tea.Msg{"enter": tea.KeyPressMsg{Code: tea.KeyEnter}, "a key over the popup": tui.GoPressed("web")} {
		m, now, _ := goingWorld(t)
		m, _ = update(resize(m, 60, 20), asks)
		if m = spunAfter(m, now, time.Second); !slices.Equal(atRest(m), []string{"play"}) {
			t.Errorf("after %s: stopped %v, want play alone:\n%s", how, atRest(m), screen(m))
		}
	}
}

// The go that follows a clone goes on with the spinner of the clone: the row was
// busy all along, and does not blink back to its mark.
func TestTheGoAfterACloneKeepsTheSpinner(t *testing.T) {
	testenv.NoTools(t)
	path := filepath.Join(t.TempDir(), "gone")
	projects, _ := onDisk(t, []string{"cloneable"}, map[string]string{"cloneable": path}, map[string]string{"cloneable": "/srv/git/a.git"})
	rt := hosttest.NewRuntime("rt")
	m, _ := clocked(resize(refreshed(t, &core.Core{Runtime: rt, View: rt}, projects, emptyState(t)), 150, 30))
	m, _ = press(m, "enter")
	p := projects[0]
	checkedOut(t, projects)
	m, _ = m.Cloned(p, nil)
	if row := rows(m)[0]; strings.Contains(row, theme.Default().Glyphs.Stopped) {
		t.Errorf("row = %q as the go after the clone starts, want the spinner kept", row)
	}
}

// A press that a silent runtime did not answer says that, whole at 60 columns, and
// the log has the runtime's own error.
func TestAPressThatASilentRuntimeFailedSaysSo(t *testing.T) {
	m, _, _ := goingWorld(t)
	m.Core().Runtime.(*hosttest.FakeRuntime).SetInstancesErr(errors.New("hc hello: no answer in 8s"))
	log := testenv.CaptureLog(t)
	m = resize(run(press(m, "enter")), 60, 20)
	if f := strings.TrimSpace(footer(m)); f != "open failed: work: rt does not answer (alt+l for details)" {
		t.Errorf("footer = %q, want the runtime named as silent", f)
	}
	if !strings.Contains(log.String(), "no answer in 8s") {
		t.Errorf("log = %q, want the whole error", log.String())
	}
}
