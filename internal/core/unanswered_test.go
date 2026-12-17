package core_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/pkg/revier"
)

// gone is the link of linked with its host not answering.
func gone(t *testing.T) (*core.Core, *hosttest.FakeRuntime, *hosttest.FakeRemote, []core.Project) {
	t.Helper()
	c, rt, remote, _ := linked(t)
	remote.Err = errors.New("buildbox: hostname does not resolve")
	return c, rt, remote, []core.Project{linkProject(t)}
}

// The plan of a link whose host did not answer says so before anything
// closes: the close would otherwise leave it open with no word of why until
// after the confirm.
func TestThePlanOfALinkWhoseHostDidNotAnswerSaysSo(t *testing.T) {
	c, _, _, projects := gone(t)
	r := c.SurveyToClose(t.Context(), projects, "far")
	for name, plan := range map[string][]core.CloseStep{
		"project": c.ShutdownPlan(r, "far", core.ShutdownAll),
		"row":     c.ClosePlan(r, "far", core.CloseRow{Target: "home"}),
	} {
		if len(plan) != 1 || !strings.Contains(plan[0].Unread, "far did not answer: buildbox: hostname does not resolve") {
			t.Errorf("%s plan = %+v, want its step marked as one whose agents could not be read", name, plan)
		}
	}
}

// A close told to close what its plan could not read closes the link's
// window here, and asks the host that did not answer nothing more: the
// confirm named the link and why, and a second wait for the host buys
// nothing. Without it the step stays open, as before.
func TestAConfirmedCloseClosesALinkWhoseHostDidNotAnswer(t *testing.T) {
	for _, tc := range []struct {
		name   string
		unread bool
		closed int
	}{
		{"confirmed", true, 1},
		{"not confirmed", false, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, rt, remote, projects := gone(t)
			plan := c.ShutdownPlan(c.SurveyToClose(t.Context(), projects, "far"), "far", core.ShutdownAll)
			asked := len(remote.Asked)

			out, err := c.Shutdown(t.Context(), plan, 0, core.ShutdownOpts{Projects: projects, CloseUnread: tc.unread})
			if err != nil {
				t.Fatalf("shutdown: %v", err)
			}
			if closed, _, _ := out.Counts(); closed != tc.closed || len(rt.Closed) != tc.closed {
				t.Errorf("closed %d, runtime closed %v; want %d", closed, rt.Closed, tc.closed)
			}
			if tc.unread && len(remote.Asked) != asked {
				t.Errorf("the host was asked %d times more, want none: the close was told to close it unread", len(remote.Asked)-asked)
			}
		})
	}
}

// A host that gave no answer is not asked again at once: a save, a close's
// plan and its recheck each paid its whole ssh wait. A surface's own round
// asks it all the same, and an answer ends it.
func TestAHostThatGaveNoAnswerIsNotAskedAgainAtOnce(t *testing.T) {
	c, _, remote, projects := gone(t)
	c.AskRemotes(t.Context(), projects)
	failed := c.AskRemotes(t.Context(), projects)
	if len(remote.Asked) != 1 || !failed.Failed() {
		t.Fatalf("asked %d times, failed %v; want one ask and the failure standing", len(remote.Asked), failed.Failed())
	}

	remote.Err = nil
	if c.PollRemotes(t.Context(), projects).Failed() || len(remote.Asked) != 2 {
		t.Fatalf("asked %d times, want a surface's round to ask the host", len(remote.Asked))
	}
	if c.AskRemotes(t.Context(), projects).Failed() || len(remote.Asked) != 3 {
		t.Errorf("asked %d times, want the host asked again once it answered", len(remote.Asked))
	}
}

// A save does not ask a host that gave no answer a moment ago for its
// agents' conversations: it names the host it could not ask.
func TestASaveDoesNotAskAHostThatGaveNoAnswerForConversations(t *testing.T) {
	c, _, remote, projects := gone(t)
	c.AskRemotes(t.Context(), projects)
	remote.Err = nil
	remote.Named = []revier.ProjectView{{Project: revier.Project{Name: "far-there"}}}

	_, gaps := c.Session(t.Context(), c.SurveyToSave(t.Context(), projects))
	if len(gaps.Failed) != 1 || !strings.Contains(gaps.Failed[0].Error(), "hostname does not resolve") {
		t.Errorf("save gaps = %+v, want the host that gave no answer named", gaps.Failed)
	}
}

// refused is a host that answers a survey and fails the save's question, with
// an error that names it, as every Remote's error does.
type refused struct{ revier.Remote }

func (refused) Conversations(context.Context, []revier.ProjectName) ([]revier.ProjectView, error) {
	return nil, errors.New("buildbox: hostname does not resolve")
}

// A save names a host it could not ask once, whether the host gave no answer
// a moment ago or failed the save's own question: the host's error names it
// already, and "could not ask buildbox: buildbox: ..." said it twice.
func TestASaveNamesAHostItCouldNotAskOnce(t *testing.T) {
	const want = "could not ask buildbox: hostname does not resolve"
	c, _, _, projects := gone(t)
	c.AskRemotes(t.Context(), projects)
	if _, gaps := c.Session(t.Context(), c.SurveyToSave(t.Context(), projects)); !slices.Contains(gaps.Notes(), want) {
		t.Errorf("notes of a save after no answer = %q, want %q", gaps.Notes(), want)
	}

	c, _, remote, _ := linked(t, hostAgent("box.4242", revier.StatusIdle))
	c.Remotes["buildbox"] = refused{remote}
	r := survey(t, c, []core.Project{linkProject(t)}, nil)
	if _, gaps := c.Session(t.Context(), r); !slices.Contains(gaps.Notes(), want) {
		t.Errorf("notes of a save the host failed = %q, want %q", gaps.Notes(), want)
	}
}

// A host whose survey ran out the caller's deadline gave no answer, and is
// not asked again at once; a survey the caller cancelled says nothing of the
// host, which the next one asks.
func TestAHostThatRanOutTheDeadlineIsTakenAsDown(t *testing.T) {
	for name, tc := range map[string]struct {
		end   func(context.Context) (context.Context, context.CancelFunc)
		asked int
	}{
		"deadline": {func(ctx context.Context) (context.Context, context.CancelFunc) {
			return context.WithDeadline(ctx, time.Now())
		}, 1},
		"cancel": {func(ctx context.Context) (context.Context, context.CancelFunc) {
			ctx, cancel := context.WithCancel(ctx)
			cancel()
			return ctx, cancel
		}, 2},
	} {
		t.Run(name, func(t *testing.T) {
			c, _, remote, projects := gone(t)
			ended, cancel := tc.end(t.Context())
			defer cancel()
			remote.Err = ended.Err()
			c.AskRemotes(ended, projects)
			c.AskRemotes(t.Context(), projects)
			if len(remote.Asked) != tc.asked {
				t.Errorf("asked %d times, want %d", len(remote.Asked), tc.asked)
			}
		})
	}
}

// The failure stands for HostDownFor only.
func TestAHostThatGaveNoAnswerIsAskedAgainLater(t *testing.T) {
	defer func(d time.Duration) { core.HostDownFor = d }(core.HostDownFor)
	core.HostDownFor = time.Millisecond
	c, _, remote, projects := gone(t)
	c.AskRemotes(t.Context(), projects)
	time.Sleep(2 * time.Millisecond)
	c.AskRemotes(t.Context(), projects)
	if len(remote.Asked) != 2 {
		t.Errorf("asked %d times, want the host asked again after HostDownFor", len(remote.Asked))
	}
}

// A save records nothing of a link with nothing open here, so it does not
// wait for that link's host: a host that is gone cost every save its ssh wait.
func TestASaveAsksOnlyTheHostsOfTheLinksOpenHere(t *testing.T) {
	c, _, remote, _ := linked(t)
	shut := hosttest.NewRemote("elsewhere", revier.ProjectView{Project: revier.Project{Name: "near-there"}})
	c.Remotes["elsewhere"] = shut
	near := prepared(t, revier.Project{Name: "near", Remote: &revier.Link{Host: "elsewhere", Project: "near-there"}, Targets: []revier.Target{
		{Name: "home", Home: true, Runtime: &revier.Realization{Name: "near", Match: revier.Match{Title: "^near$"}}},
	}})

	c.SurveyToSave(t.Context(), []core.Project{linkProject(t), near})
	if len(remote.Asked) != 1 || len(shut.Asked) != 0 {
		t.Errorf("asked buildbox %d and elsewhere %d times, want only the host of the open link asked", len(remote.Asked), len(shut.Asked))
	}
}
