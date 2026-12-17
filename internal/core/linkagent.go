package core

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/hk9890/revier/internal/session"
	"github.com/hk9890/revier/pkg/revier"
)

// A link's agent is a process on its host, shown by a panel here that runs an
// ssh (decisions/0084). The host's revier says what the agent does; every
// act on it - going to it, typing into it, closing it - is an act on the panel
// here. The two are one agent by the tag the panel gave the process: this
// machine's name and the panel's pid (decisions/0207).

// ErrAgentElsewhere means an agent no panel of this machine's runtime shows:
// one a host reports that was started from another machine, or whose terminal
// is gone while its ssh on the host has not yet ended; or one this machine
// serves to a terminal elsewhere.
var ErrAgentElsewhere = errors.New("no panel here shows the agent")

var machine = sync.OnceValue(func() string {
	name, _ := os.Hostname()
	return name
})

// tagOf is the tag the panel gave what it started on a host.
func (c *Core) tagOf(panel revier.Panel) revier.PanelID {
	name := c.Machine
	if name == "" {
		name = machine()
	}
	return revier.PanelID(name + "." + strconv.Itoa(panel.PID))
}

// machineOf is the machine whose panel gave a tag: tagOf read backwards. A
// machine's name may hold a dot, its pid holds none.
func machineOf(tag revier.PanelID) string {
	if i := strings.LastIndex(string(tag), "."); i >= 0 {
		return string(tag)[:i]
	}
	return string(tag)
}

// shown is where a tag is shown here.
type shown struct {
	ref   revier.TargetRef
	panel revier.Panel
}

// tags indexes the runtime's panels by the tag each would have given. A panel
// that started nothing on a host has a tag no host reports.
func (c *Core) tags(snap snapshot) map[revier.PanelID]shown {
	out := map[revier.PanelID]shown{}
	if c.Runtime == nil {
		return out
	}
	for _, inst := range snap[c.Runtime.Name()] {
		for _, panel := range inst.Panels {
			if panel.PID != 0 {
				out[c.tagOf(panel)] = shown{ref: inst.Ref, panel: panel}
			}
		}
	}
	return out
}

// localise names each agent the host reported by the panel here that shows
// it, so the surface reaches it as it reaches any agent. The activity is read
// from that panel's title, which crosses the ssh, by the probe of the agent's
// harness when it reads titles; the host's process has no title. An agent no
// panel here shows keeps the host's name for it, its tag,
// and loses its ref: the ref is an instance of a host on that machine, which
// nothing here can act on, and a runtime there named as the one here would
// otherwise pass for it (here). Every agent loses the host's target, which
// names a target there; places labels the agent with a target here.
func (c *Core) localise(tags map[revier.PanelID]shown, agents []revier.AgentView) {
	for i, a := range agents {
		agents[i].Target = ""
		at, ok := tags[a.Panel]
		if !ok {
			agents[i].Ref = revier.TargetRef{}
			continue
		}
		agents[i].Panel, agents[i].Ref = at.panel.ID, at.ref
		for _, probe := range c.Probes {
			if titled, ok := probe.(revier.Titled); ok && probe.Name() == a.State.Harness {
				agents[i].State.Activity = titled.Activity(at.panel.Title)
			}
		}
	}
}

// here reports whether an agent is in a panel of this machine's runtime. A
// link's agent that localise placed nowhere has no ref; a served one has the
// served-processes host's.
func (c *Core) here(a revier.AgentView) bool {
	return c.Runtime != nil && !a.Ref.IsZero() && a.Ref.Host == c.Runtime.Name()
}

// agentsHere is the agents a shutdown can close: the ones a panel of this
// machine's runtime shows. A link's agent no panel here shows is its host's,
// and an agent this machine serves to a terminal elsewhere ends with that
// terminal; neither is a step of a shutdown here.
func (c *Core) agentsHere(v revier.ProjectView) []revier.AgentView {
	var out []revier.AgentView
	for _, a := range v.Agents {
		if c.here(a) {
			out = append(out, a)
		}
	}
	return out
}

// Shown is the views a surface draws: every agent a panel of this machine's
// runtime shows, and no other. A survey reports more than
// that, and has to - the host's answer about a link is the only word this
// machine has on it, and `revier list --json` is what the revier on the other
// machine reads to learn about the agents its own links started here. What is
// dropped is what nobody at this screen can reach: an agent of a link that was
// started on its host or from a third machine, and an agent this machine
// serves to a terminal elsewhere. Neither can be gone to, typed into or
// closed from here, and counting them put an agent in a project the same row
// called closed.
//
// The views and their agents are the survey's, so a view that keeps every
// agent keeps its slice and a filtered one takes a new slice of its own.
func (c *Core) Shown(views []revier.ProjectView) []revier.ProjectView {
	out := make([]revier.ProjectView, len(views))
	copy(out, views)
	elsewhere := func(a revier.AgentView) bool { return !c.here(a) }
	for i := range out {
		if !slices.ContainsFunc(out[i].Agents, elsewhere) {
			continue
		}
		out[i].Agents = c.agentsHere(out[i])
	}
	return out
}

// hostAgents asks a link's host for its agents, as the host names them.
func (c *Core) hostAgents(ctx context.Context, p Project) ([]revier.AgentView, error) {
	a := c.askRemote(ctx, p.Remote.Host, []Project{p}, false)[p.Name]
	var v revier.ProjectView
	merge(&v, a)
	if v.Unreachable != "" {
		return nil, fmt.Errorf("%s: %s", p.Remote.Host, v.Unreachable)
	}
	return v.Agents, nil
}

// linkAgent finds the agent addr names in a link, among those a panel here
// shows, as Agent does: with a target, among the panels scope lists for it,
// which are its instance's or, for a tab, the tab's alone; with a panel, that
// panel here among them.
func (c *Core) linkAgent(ctx context.Context, p Project, addr address, scope []held, snap snapshot, bound Bindings) (Agent, error) {
	agents, err := c.hostAgents(ctx, p)
	if err != nil {
		return Agent{}, err
	}
	c.localise(c.tags(snap), agents)
	in := map[string]revier.TargetName{}
	for _, h := range scope {
		for _, panel := range h.inst.Panels {
			if k := panelKey(h.inst.Ref, panel.ID); in[k] == "" {
				in[k] = h.target
			}
		}
	}
	var found []Agent
	elsewhere := 0
	for _, a := range agents {
		if !c.here(a) {
			elsewhere++
			continue
		}
		target, held := in[panelKey(a.Ref, a.Panel)]
		if (addr.target != "" && !held) || (addr.byPanel && a.Panel != addr.panel) {
			continue
		}
		inst, _ := byRef(snap, a.Ref)
		for _, panel := range inst.Panels {
			if panel.ID == a.Panel {
				found = append(found, Agent{Ref: a.Ref, Panel: panel, State: a.State, target: target, link: &p})
			}
		}
	}
	switch {
	case len(found) == 1:
		return found[0], nil
	case len(found) > 1:
		if def, ok := defaultAgent(found); ok && !addr.byPanel {
			return def, nil
		}
		return Agent{}, c.ambiguous(snap, p, bound, addr.where, found)
	case addr.byPanel && holds(scope, addr.panel):
		return Agent{}, fmt.Errorf("%s is %w: the host lists no agent in it", addr.where, ErrNotAgent)
	case addr.byPanel:
		return Agent{}, addr.noPanel()
	case elsewhere > 0:
		return Agent{}, fmt.Errorf("%s: %w", addr.where, ErrAgentElsewhere)
	}
	return Agent{}, fmt.Errorf("%s: %w", addr.where, ErrNoAgent)
}

// holds reports whether an instance of scope holds the panel.
func holds(scope []held, panel revier.PanelID) bool {
	for _, h := range scope {
		for _, p := range h.inst.Panels {
			if p.ID == panel {
				return true
			}
		}
	}
	return false
}

// rereadLink asks the host for the agent's state again, by the tag the panel
// here gave it. The panel is the one the agent was found in, so no listing
// here is taken: a wait polls this, and a listing per poll would cost a
// runtime call for nothing.
func (c *Core) rereadLink(ctx context.Context, a Agent) (revier.AgentState, error) {
	agents, err := c.hostAgents(ctx, *a.link)
	if err != nil {
		return revier.AgentState{}, err
	}
	tag := c.tagOf(a.Panel)
	for _, next := range agents {
		if next.Panel == tag {
			return next.State, nil
		}
	}
	return revier.AgentState{}, fmt.Errorf("%w: %s lists it no more", ErrAgentGone, a.link.Remote.Host)
}

// plainWord is an argument that crosses the shells between a link's panel and
// `revier agent exec` on the host as itself, with no quoting
// (ssh.Remote.PanelCommand).
var plainWord = regexp.MustCompile(`^[A-Za-z0-9._/:=@+~-]+$`)

// startLinkAgent points a link's agent panel at a recorded conversation. The
// panel's command is the ssh that runs `revier agent exec` on the host, and
// the conversation and its directory go to it as arguments: whether the
// directory is still there and which harness resumes are the host's to say,
// and it starts the agent empty when it cannot. A directory that cannot be
// sent starts the agent empty in the project, as a local one starts when the
// directory is gone: the conversation without its directory would carry on
// in the wrong checkout. A conversation that cannot be sent starts the agent
// empty in its directory, as a local one starts when no probe resumes it.
func startLinkAgent(spec *revier.PanelSpec, r Resume) AgentOutcome {
	if r.Dir != "" && !plainWord.MatchString(r.Dir) {
		if r.Session == "" {
			return AgentEmpty
		}
		return AgentUnresumable
	}
	command := append([]string(nil), spec.Command...)
	outcome := AgentEmpty
	if r.Session != "" {
		if !plainWord.MatchString(string(r.Session)) {
			outcome = AgentUnresumable
		} else {
			command = append(command, "--resume", string(r.Session))
			outcome = AgentResumed
		}
	}
	spec.Command = append(command, linkDir(r)...)
	return outcome
}

// linkDir is the directory a link's panel carries to the host, as the
// arguments of `revier agent exec` and `revier shell exec`, when it can cross
// the shells between them.
func linkDir(r Resume) []string {
	if r.Dir == "" || !plainWord.MatchString(r.Dir) {
		return nil
	}
	return []string{"--dir", r.Dir}
}

// conversationsThere asks each link's host which conversation each of its
// agents holds, one call per host, and answers by link and by the tag the
// host names the agent with. A host that does not answer is returned as a
// failure of the save, and its agents are recorded by nothing; so is a link
// its host answered for and did not list, and so is a host that gave no
// answer to a survey less than HostDownFor ago, which is not asked.
//
// A link is asked about while anything here holds it, not while its home
// target alone runs: a save records every target with a live instance, so a
// link open on another of its targets would otherwise be recorded with the
// target and without the agent in it, and the restore would reopen it empty.
func (c *Core) conversationsThere(ctx context.Context, views []revier.ProjectView) (map[revier.ProjectName]map[revier.PanelID]session.Agent, []error) {
	byHost := map[string][]revier.ProjectView{}
	for _, v := range views {
		if v.Project.Remote != nil && v.Held() {
			byHost[v.Project.Remote.Host] = append(byHost[v.Project.Remote.Host], v)
		}
	}
	out := map[revier.ProjectName]map[revier.PanelID]session.Agent{}
	var failed []error
	var mu sync.Mutex
	var wg sync.WaitGroup
	for host, links := range byHost {
		wg.Add(1)
		go func() {
			defer wg.Done()
			named, errs := c.conversationsOn(ctx, host, links)
			mu.Lock()
			defer mu.Unlock()
			failed = append(failed, errs...)
			maps.Copy(out, named)
		}()
	}
	wg.Wait()
	return out, failed
}

// conversationsOn is one host's answer, by link, and what it could not
// answer: the host, when it failed, or each link it did not list, which is
// recorded by nothing as the links of a host that failed are.
func (c *Core) conversationsOn(ctx context.Context, host string, links []revier.ProjectView) (map[revier.ProjectName]map[revier.PanelID]session.Agent, []error) {
	names := make([]revier.ProjectName, len(links))
	for i, v := range links {
		names[i] = v.Project.Remote.Project
	}
	// A host that gave no answer to a survey a moment ago is not asked: the
	// save would wait for its ssh to time out once more (HostDownFor).
	// Each failure names the host already, as a Remote's error does.
	if err := c.downErr(host); err != nil {
		return nil, []error{err}
	}
	r, err := c.remote(host)
	if err != nil {
		return nil, []error{err}
	}
	named, err := r.Conversations(ctx, names)
	if err != nil {
		return nil, []error{err}
	}
	out := map[revier.ProjectName]map[revier.PanelID]session.Agent{}
	var unlisted []error
	for _, v := range links {
		at := slices.IndexFunc(named, func(there revier.ProjectView) bool { return there.Project.Name == v.Project.Remote.Project })
		if at < 0 {
			unlisted = append(unlisted, fmt.Errorf("%s did not list project %q", host, v.Project.Remote.Project))
			continue
		}
		agents := map[revier.PanelID]session.Agent{}
		for _, a := range named[at].Agents {
			agent := session.Agent{Harness: a.State.Harness}
			if a.Conversation != nil {
				agent.Session, agent.Dir = a.Conversation.ID, a.Conversation.Dir
			}
			agents[a.Panel] = agent
		}
		out[v.Project.Name] = agents
	}
	return out, unlisted
}

// NameConversations fills in the conversation each surveyed agent holds: the
// answer to Remote.Conversations, which a save on another machine records. An
// agent whose probe cannot say keeps none.
//
// An agent whose probe named both its conversation and its directory in the
// survey keeps that read: the survey is of this moment too, and asking the
// probe again can cost the process the survey just paid for. The directory is
// the one the probe gave, not the view's, which leaves out the project's own.
// The probe is asked about every other agent: its read may have failed, and
// one that holds no conversation yet still has a directory to name.
func (c *Core) NameConversations(ctx context.Context, r Report) {
	var agents []agentPanel
	var at []*revier.AgentView
	for i := range r.Views {
		for j := range r.Views[i].Agents {
			a := &r.Views[i].Agents[j]
			for _, inst := range r.Instances {
				if key(inst.Ref) != key(a.Ref) {
					continue
				}
				for _, panel := range inst.Panels {
					if probe, ok := c.probeFor(panel); ok && panel.ID == a.Panel {
						if _, resumable := probe.(revier.Resumable); resumable {
							if held, ok := r.surveyed(*a); ok {
								a.Conversation = &held
								continue
							}
						}
						agents = append(agents, agentPanel{panel: panel, probe: probe})
						at = append(at, a)
					}
				}
			}
		}
	}
	named, _ := c.conversations(ctx, agents)
	for i, conv := range named {
		if conv != (revier.Conversation{}) {
			at[i].Conversation = &conv
		}
	}
}

// surveyed is the conversation the survey's read of the agent named, with the
// directory the probe gave, where it named both.
func (r Report) surveyed(a revier.AgentView) (revier.Conversation, bool) {
	for _, read := range r.read.agents[key(a.Ref)] {
		if read.Panel == a.Panel && read.State.Session != "" && read.State.Dir != "" {
			return revier.Conversation{ID: read.State.Session, Dir: read.State.Dir}, true
		}
	}
	return revier.Conversation{}, false
}
