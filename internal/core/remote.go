package core

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/hk9890/revier/internal/logging"
	"github.com/hk9890/revier/pkg/revier"
)

// A remote project - one whose file names a host - is surveyed by the revier
// on that host (decisions/0040). Its agents and its checkout are on that
// machine, where the local hosts and probes cannot see them, so this side asks
// the revier there and takes its answer. What stays local is the workspace
// that shows it: the home target here lists one tab, whose panels each run an
// ssh onto the host, matched, raised and closed like any other
// (decisions/0084).

// RemoteOf returns the remote a project lives on: nil for a project on this
// machine, and an error for a host nothing is wired for.
func (c *Core) RemoteOf(p Project) (revier.Remote, error) {
	if p.Remote == nil {
		return nil, nil
	}
	return c.remote(p.Remote.Host)
}

func (c *Core) remote(host string) (revier.Remote, error) {
	c.remotesMu.Lock()
	defer c.remotesMu.Unlock()
	if r, ok := c.Remotes[host]; ok {
		return r, nil
	}
	if c.NewRemote == nil {
		return nil, fmt.Errorf("no remote is wired for host %q", host)
	}
	if c.Remotes == nil {
		c.Remotes = map[string]revier.Remote{}
	}
	r := c.NewRemote(host)
	c.Remotes[host] = r
	return r, nil
}

// ProjectsOn lists every project the revier on a host has, as it sees them:
// what the machines screen offers to link.
func (c *Core) ProjectsOn(ctx context.Context, host string) ([]revier.ProjectView, error) {
	return c.survey(ctx, host, nil)
}

// VersionOn is the version of the revier on a host: whether a machine on the
// machines screen answers and runs one. It is no survey,
// so it is no round of the host's.
func (c *Core) VersionOn(ctx context.Context, host string) (string, error) {
	r, err := c.remote(host)
	if err != nil {
		return "", err
	}
	return r.Version(ctx)
}

// ThisMachine reports a link's host that names the machine revier runs on.
// machine is this machine's hostname; names are what the link calls the
// host, its own name and the HostName ssh connects to for it. A name is the
// machine by its first label, so dt and dt.local are one machine. A loopback
// name is not: ssh reaches a VM or a tunnel through one, by its port. A link
// to this machine asks itself over ssh for what it lists already, so revier
// knows no such link.
func ThisMachine(machine string, names ...string) bool {
	short := func(name string) string {
		label, _, _ := strings.Cut(strings.ToLower(strings.TrimSuffix(name, ".")), ".")
		return label
	}
	for _, name := range names {
		if machine != "" && short(name) == short(machine) {
			return true
		}
	}
	return false
}

// LinkedAs is the name of the link here to project on host: the first by
// name where several link to it, and "" when nothing here does.
func LinkedAs(projects []Project, host string, project revier.ProjectName) revier.ProjectName {
	return linkNames(projects)[revier.Link{Host: host, Project: project}]
}

// linkNames is the name of the link here to each project of a host. The
// first by name stands for a project that several link to, whatever the order
// of the projects: the files are listed with their extension, which puts
// `far-2` before `far`.
func linkNames(projects []Project) map[revier.Link]revier.ProjectName {
	names := map[revier.Link]revier.ProjectName{}
	for _, p := range projects {
		if p.Remote == nil {
			continue
		}
		if first, ok := names[*p.Remote]; !ok || p.Name < first {
			names[*p.Remote] = p.Name
		}
	}
	return names
}

// HostWait is how long a save waits for the linked hosts to say what the
// agents of the links open here are working on. A host that takes a
// connection and then says nothing would otherwise hold the save for its
// whole bound, and the agents on this machine, asked after it, would be asked
// on a bound already spent. A variable so a test can
// shorten it.
var HostWait = 10 * time.Second

// HostDownFor is how long a linked host that gave no answer to a survey is
// taken to give none: a survey, a save or a close in that time gets the
// failure at once, and does not wait for the host's ssh to time out again. A
// close asks a link's host for its plan, again to read the agents before the
// close, and again for the conversations its save records, and a host that
// is gone cost each of them the whole wait. Any survey the host answers ends
// it, the machines screen's included. It is longer than the longest gap
// between two rounds of a surface (PollRemotes), so a surface that keeps
// asking a host keeps it current. A variable so a test can shorten it.
var HostDownFor = 2 * time.Minute

// hostDown is why a host gave no answer, and when.
type hostDown struct {
	err error
	at  time.Time
}

// downErr is why host gave no answer less than HostDownFor ago, and nil when
// it answered since, or was not asked in that time.
func (c *Core) downErr(host string) error {
	c.remotesMu.Lock()
	defer c.remotesMu.Unlock()
	d, ok := c.down[host]
	if !ok || time.Since(d.at) >= HostDownFor {
		return nil
	}
	return d.err
}

// noteAnswer records whether host answered a survey. A failure whose
// context the caller cancelled is no word about the host, and is not kept;
// one whose context reached its deadline is a host that gave no answer in
// that time, as a hung ssh is.
func (c *Core) noteAnswer(ctx context.Context, host string, err error) {
	c.remotesMu.Lock()
	defer c.remotesMu.Unlock()
	switch {
	case err == nil:
		delete(c.down, host)
	case !errors.Is(ctx.Err(), context.Canceled):
		if c.down == nil {
			c.down = map[string]hostDown{}
		}
		c.down[host] = hostDown{err: err, at: time.Now()}
	}
}

// remoteAnswer is what a host said about one of its projects, or why it
// said nothing. link is the host and the project the question named.
// unreached is a host that gave no answer at all, as against one that
// answered and did not list the project.
type remoteAnswer struct {
	link      revier.Link
	view      revier.ProjectView
	err       error
	unreached bool
}

// RemoteAnswers is what the linked hosts said, by the name each link has
// here. The zero value holds no answer.
type RemoteAnswers struct {
	by map[revier.ProjectName]remoteAnswer
}

// Has reports an answer for the project: a local one has none, and a link
// has none until its host was asked about it as the file names it now.
func (a RemoteAnswers) Has(p revier.Project) bool {
	_, ok := a.of(p)
	return ok
}

// With returns the answers with what the hosts named said replaced by got:
// one host answers by itself, and what the others said last stands.
func (a RemoteAnswers) With(hosts []string, got RemoteAnswers) RemoteAnswers {
	by := make(map[revier.ProjectName]remoteAnswer, len(a.by)+len(got.by))
	for name, answer := range a.by {
		if !slices.Contains(hosts, answer.link.Host) {
			by[name] = answer
		}
	}
	maps.Copy(by, got.by)
	return RemoteAnswers{by: by}
}

// Failed reports answers in which the host gave no answer at all. A host
// that answered and did not list a project is reachable, and has not failed.
func (a RemoteAnswers) Failed() bool {
	for _, answer := range a.by {
		if !answer.unreached {
			return false
		}
	}
	return len(a.by) > 0
}

// Renamed returns the answers with the one for the link called from under to:
// the file moved, and what its host said of the project stands.
func (a RemoteAnswers) Renamed(from, to revier.ProjectName) RemoteAnswers {
	by := maps.Clone(a.by)
	if answer, ok := by[from]; ok {
		delete(by, from)
		by[to] = answer
	}
	return RemoteAnswers{by: by}
}

// hosts are the hosts that were asked, sorted, for the log line of the
// survey that asked them.
func (a RemoteAnswers) hosts() []string {
	var out []string
	for _, answer := range a.by {
		if !slices.Contains(out, answer.link.Host) {
			out = append(out, answer.link.Host)
		}
	}
	slices.Sort(out)
	return out
}

// failures is why a host gave no answer for a link, each reason once and
// sorted. The reason names its host.
func (a RemoteAnswers) failures() []string {
	var out []string
	for _, answer := range a.by {
		if answer.err != nil && !slices.Contains(out, answer.err.Error()) {
			out = append(out, answer.err.Error())
		}
	}
	slices.Sort(out)
	return out
}

// of is the answer for a link. One asked for before the file was pointed at
// another host or project is no answer for it.
func (a RemoteAnswers) of(p revier.Project) (remoteAnswer, bool) {
	if p.Remote == nil {
		return remoteAnswer{}, false
	}
	got, ok := a.by[p.Name]
	return got, ok && got.link == *p.Remote
}

// AskRemotes asks every host named by the projects for its projects, one
// call per host and every host at once, so it costs one round trip however
// many hosts and projects there are. It returns an answer for every remote
// project, and nothing for a local one. A host that gave no answer less
// than HostDownFor ago is not asked again: its failure stands.
func (c *Core) AskRemotes(ctx context.Context, projects []Project) RemoteAnswers {
	return c.askRemotes(ctx, projects, false)
}

// PollRemotes is AskRemotes that asks every host, also one that gave no
// answer a moment ago: the rounds a surface runs at its own pace, which are
// how it learns that a host is back, and which keep what the others are
// told current.
func (c *Core) PollRemotes(ctx context.Context, projects []Project) RemoteAnswers {
	return c.askRemotes(ctx, projects, true)
}

func (c *Core) askRemotes(ctx context.Context, projects []Project, fresh bool) RemoteAnswers {
	byHost := map[string][]Project{}
	for _, p := range projects {
		if p.Remote != nil {
			byHost[p.Remote.Host] = append(byHost[p.Remote.Host], p)
		}
	}
	out := make(map[revier.ProjectName]remoteAnswer)
	var mu sync.Mutex
	var wg sync.WaitGroup
	for host, links := range byHost {
		wg.Add(1)
		go func() {
			defer wg.Done()
			answers := c.askRemote(ctx, host, links, fresh)
			mu.Lock()
			maps.Copy(out, answers)
			mu.Unlock()
		}()
	}
	wg.Wait()
	return RemoteAnswers{by: out}
}

// askRemote surveys one host's projects, by the names they have there, and
// answers by the names the links have here. A host that fails answers for all
// of them with the failure; one that answers but leaves a project out answers
// for that project with that.
//
// It logs "remote survey" through logging.PollAt, keyed by host, with host,
// projects, the count asked for, and duration_ms. A fast success writes
// nothing; one that took logging.SlowRemotePoll or more writes an INFO line
// with slow true, at most once a minute per host. A failure is one WARN per
// distinct err of a run of failures, and the first success after it writes
// "remote survey: recovered". A host not asked, as its failure stands
// (HostDownFor), adds one failure to the run with the err its WARN carried
// already, so it writes no line of its own.
func (c *Core) askRemote(ctx context.Context, host string, links []Project, fresh bool) map[revier.ProjectName]remoteAnswer {
	out := make(map[revier.ProjectName]remoteAnswer, len(links))
	names := make([]revier.ProjectName, len(links))
	for i, p := range links {
		names[i] = p.Remote.Project
	}
	start := time.Now()
	// A host that gave no answer a moment ago is not asked again, unless
	// fresh: its failure stands for HostDownFor.
	var err error
	if !fresh {
		err = c.downErr(host)
	}
	var views []revier.ProjectView
	if err == nil {
		views, err = c.survey(ctx, host, names)
	}
	logging.PollAt("remote survey "+host, "remote survey", logging.SlowRemotePoll, start, err, "host", host, "projects", len(names))
	if err != nil {
		for _, p := range links {
			out[p.Name] = remoteAnswer{link: *p.Remote, err: err, unreached: true}
		}
		return out
	}
	listed := make(map[revier.ProjectName]revier.ProjectView, len(views))
	for _, v := range views {
		listed[v.Project.Name] = v
	}
	for _, p := range links {
		if v, ok := listed[p.Remote.Project]; ok {
			out[p.Name] = remoteAnswer{link: *p.Remote, view: v}
		} else {
			out[p.Name] = remoteAnswer{link: *p.Remote, err: fmt.Errorf("%s did not list project %q", host, p.Remote.Project)}
		}
	}
	return out
}

// survey asks host's revier for its projects, or for the ones named, and
// records whether it answered (HostDownFor).
func (c *Core) survey(ctx context.Context, host string, names []revier.ProjectName) ([]revier.ProjectView, error) {
	r, err := c.remote(host)
	if err != nil {
		return nil, err
	}
	views, err := r.Survey(ctx, names)
	c.noteAnswer(ctx, host, err)
	return views, err
}

// merge lays the host's answer over the local view of a remote project. The
// agents and the checkout are the host's: nothing here can see either, and
// the local view carries neither until the host says. Running and Home stay
// local, because they are about the window that reaches the project, which
// is the one thing about it that is here: a remote agent working with no
// window onto it here reads as an agent in a stopped project, and Enter
// opens the window.
//
// A host that answered but could not reach the project itself - its file
// there names a further host - has said why, and that word is this side's
// too. So is a file there that did not load whole: the host lists the project
// and says what is wrong with it, and this side is the only place the user
// reading the surface would ever see it (decisions/0085). It is added to
// what this side's own file was refused for, since the two are separate
// mistakes in separate files.
//
// The agents add to the ones read here rather than replacing them: a
// terminal attached to the link by hand can hold an agent this side read for
// itself. merge returns the ones it added, which are
// the only ones the host named and so the only ones localise has a tag for;
// dropDoubles then settles the ones both sides reported.
//
// The append copies the agents: two links to one project on one host are
// handed one answer, and the survey renames each link's agents in place.
//
// The programs are the host's as the agents are, and nothing here reaches
// one: each loses its ref, an instance of a host on that machine that a
// runtime here of the same name would otherwise pass for.
func merge(v *revier.ProjectView, a remoteAnswer) []revier.AgentView {
	if a.err == nil && a.view.Unreachable != "" {
		a.err = errors.New(a.view.Unreachable)
	}
	if a.err != nil {
		v.Unreachable = a.err.Error()
		return nil
	}
	v.PathExists = a.view.PathExists
	v.HostPath = a.view.Project.Path
	at := len(v.Agents)
	v.Agents = append(v.Agents, a.view.Agents...)
	added := v.Agents[at:]
	for _, p := range a.view.Programs {
		p.Ref = revier.TargetRef{}
		v.Programs = append(v.Programs, p)
	}
	if a.view.Invalid != "" {
		if v.Invalid != "" {
			v.Invalid += "\n"
		}
		v.Invalid += a.view.Invalid
	}
	return added
}

// dropDoubles removes an agent the host reported that localise placed on a
// panel this side already read: one agent seen twice, which would double the
// row's count and name it twice on a close. Whether the
// probe here claims a panel running an ssh is the probe's business, so the
// two are told apart by the panel they landed on and not by assuming they
// cannot meet. The local one stands: it read the panel itself, while the
// host's word about it crossed a machine. at is where the host's agents
// begin in v.Agents. The one that stands takes the host's target, which
// the address its host lists it under resolves through.
func dropDoubles(v *revier.ProjectView, at int) {
	if at == 0 {
		// Nothing was read here, so nothing the host named can be a second
		// reading of it. The survey is the hot path and this is the ordinary
		// link, so it keeps the slice it already has.
		return
	}
	held := make(map[string]int, at)
	for i, a := range v.Agents[:at] {
		held[panelKey(a.Ref, a.Panel)] = i
	}
	// A copy: the agents read here are the listing's, which Lay leaves as
	// they were.
	kept := slices.Clone(v.Agents[:at])
	for _, a := range v.Agents[at:] {
		i, double := held[panelKey(a.Ref, a.Panel)]
		if !double {
			kept = append(kept, a)
		} else if kept[i].Target == "" {
			kept[i].Target = a.Target
		}
	}
	v.Agents = kept
}

// RemoteEvents asks the revier on every host the projects name for what it
// recorded in the last days, every host at once, and marks each event with
// its host and with the project here that links to its project there.
// A host that fails costs its own events and is returned
// by name with why; the others answer.
func (c *Core) RemoteEvents(ctx context.Context, projects []Project, days int) ([]revier.Event, map[string]error) {
	hosts := map[string]bool{}
	for _, p := range projects {
		if p.Remote != nil {
			hosts[p.Remote.Host] = true
		}
	}
	links := linkNames(projects)
	var out []revier.Event
	failed := map[string]error{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for host := range hosts {
		wg.Go(func() {
			recorded, err := c.eventsOn(ctx, host, days)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				failed[host] = err
				return
			}
			for _, e := range recorded {
				e.Host = host
				e.Link = links[revier.Link{Host: host, Project: e.Project}]
				out = append(out, e)
			}
		})
	}
	wg.Wait()
	return out, failed
}

func (c *Core) eventsOn(ctx context.Context, host string, days int) ([]revier.Event, error) {
	start := time.Now()
	r, err := c.remote(host)
	if err != nil {
		return nil, err
	}
	recorded, err := r.Events(ctx, days)
	// One line per linked host that RemoteEvents asks, which only
	// `revier events` does: at Info with host, days, events and duration_ms, or
	// at Error with err as well. A host that no remote is wired for fails at
	// c.remote and writes no line.
	logging.Op("remote events", start, err, "host", host, "days", days, "events", len(recorded))
	return recorded, err
}
