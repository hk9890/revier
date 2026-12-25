package core

import (
	"maps"
	"slices"

	"github.com/hk9890/revier/internal/record"
	"github.com/hk9890/revier/pkg/revier"
)

// SeenHere is what a survey saw of this machine, as the state record keeps
// it (decisions/0151): every project loaded, the hosts that listed and why
// each other one did not, every instance listed, each target open on one, and
// their agents.
func (c *Core) SeenHere(r Report) record.Seen {
	s := record.Seen{Hosts: slices.Clone(r.Hosts)}
	if r.before != nil {
		s.Current = r.before.Current
	}
	for _, host := range slices.Sorted(maps.Keys(r.Failed)) {
		if s.Unlisted == nil {
			s.Unlisted = map[string]string{}
		}
		s.Unlisted[host] = r.Failed[host].Error()
	}
	listed := make(map[string]revier.Instance, len(r.Instances))
	for _, inst := range r.Instances {
		listed[key(inst.Ref)] = inst
		s.Instances = append(s.Instances, record.Instance{Host: inst.Ref.Host, Ref: inst.Ref.ID, Title: inst.Title})
	}
	for _, v := range r.Views {
		s.Projects = append(s.Projects, v.Project.Name)
		for _, tv := range v.Targets {
			if tv.Ref.IsZero() || tv.Unknown != "" {
				continue
			}
			t, _ := v.Project.Target(tv.Name)
			s.Targets = append(s.Targets, record.Target{
				Project: v.Project.Name, Target: tv.Name, Host: tv.Ref.Host, Ref: tv.Ref.ID,
				Tab:    tabTarget(t) && (panelTab(v.Project, t) || listedTab(v.Project, t)),
				Window: !c.onRuntime(tv.Ref),
			})
		}
		s.Agents = append(s.Agents, seenAgents(v, listed)...)
	}
	return s
}

// seenAgents is the agents of a view, each with the named agent its panel's
// mark names. An agent's directory is the project's when the survey left it
// out for being the project's own.
func seenAgents(v revier.ProjectView, listed map[string]revier.Instance) []record.Agent {
	var out []record.Agent
	for _, a := range v.Agents {
		seen := record.Agent{
			Project: v.Project.Name, Host: a.Ref.Host, Ref: a.Ref.ID, Panel: a.Panel,
			Harness: a.State.Harness, Session: a.State.Session, Dir: a.State.Dir,
		}
		if seen.Dir == "" {
			seen.Dir = v.Project.Path
		}
		for _, p := range listed[key(a.Ref)].Panels {
			if p.ID == a.Panel {
				seen.Agent = p.Vars[revier.PanelAgentVar]
			}
		}
		out = append(out, seen)
	}
	return out
}
