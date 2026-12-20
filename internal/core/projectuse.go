package core

import (
	"cmp"
	"slices"
	"time"

	"github.com/hk9890/revier/pkg/revier"
)

// ProjectUse is how one project was used in a run of events: what `revier
// events --by-project` prints.
type ProjectUse struct {
	Project revier.ProjectName `json:"project"`
	// Host is the linked host that recorded the use, and HostProject the
	// project's name there, which is empty for a project of the host that no
	// project here links to: Project is then the host's own name. Such a
	// project can be a link itself, which its host's events do not say.
	Host        string             `json:"host,omitempty"`
	HostProject revier.ProjectName `json:"host_project,omitempty"`
	// Days are the days, on this machine's clock, on which revier did
	// something there. An open agent alone makes no day: an idle one is
	// recorded on each day too.
	Days []string  `json:"days"`
	Last time.Time `json:"last"`
	// Events counts the events by kind, without the agent sessions, which
	// Sessions holds.
	Events   map[string]int `json:"events"`
	Sessions []UsedSession  `json:"sessions"`
}

// UsedSession is one conversation an agent held in a project.
type UsedSession struct {
	Session revier.SessionID `json:"session"`
	Agent   string           `json:"agent,omitempty"`
	Dir     string           `json:"dir,omitempty"`
}

// UseByProject is one ProjectUse for each project the events name, the most
// used first: by days, then by go presses, then by the newest event. Presses
// do not come first, since a project toggled often is not one worked in all
// day. The events are given oldest first.
//
// A link and the project it points to are one project, under the link's name,
// and so are two links to one project: the host records the same agent under
// its own name.
func UseByProject(events []revier.Event, projects []Project) []ProjectUse {
	links := linkNames(projects)
	remote := map[revier.ProjectName]revier.Link{}
	for _, p := range projects {
		if p.Remote != nil {
			remote[p.Name] = *p.Remote
		}
	}

	type key struct {
		project     revier.ProjectName
		host        string
		hostProject revier.ProjectName
	}
	var uses []*ProjectUse
	byKey := map[key]*ProjectUse{}
	for _, e := range events {
		k := key{project: e.Project, host: e.Host}
		if link, ok := remote[e.Project]; ok && e.Host == "" {
			k = key{links[link], link.Host, link.Project}
		} else if e.Link != "" {
			k = key{e.Link, e.Host, e.Project}
		}
		use := byKey[k]
		if use == nil {
			use = &ProjectUse{
				Project: k.project, Host: k.host, HostProject: k.hostProject,
				Days: []string{}, Events: map[string]int{}, Sessions: []UsedSession{},
			}
			byKey[k] = use
			uses = append(uses, use)
		}
		use.add(e)
	}

	slices.SortStableFunc(uses, func(a, b *ProjectUse) int {
		return cmp.Or(
			cmp.Compare(len(b.Days), len(a.Days)),
			cmp.Compare(b.Events[revier.EventGo], a.Events[revier.EventGo]),
			b.Last.Compare(a.Last),
		)
	})
	out := make([]ProjectUse, len(uses))
	for i, use := range uses {
		out[i] = *use
	}
	return out
}

func (u *ProjectUse) add(e revier.Event) {
	u.Last = e.Time
	if e.Kind != revier.EventAgentSession {
		u.Events[e.Kind]++
		if day := e.Time.Local().Format(time.DateOnly); !slices.Contains(u.Days, day) {
			u.Days = append(u.Days, day)
		}
	}
	if e.Session == "" {
		return
	}
	i := slices.IndexFunc(u.Sessions, func(s UsedSession) bool { return s.Session == e.Session })
	if i < 0 {
		i = len(u.Sessions)
		u.Sessions = append(u.Sessions, UsedSession{Session: e.Session})
	}
	s := &u.Sessions[i]
	s.Agent, s.Dir = cmp.Or(e.Agent, s.Agent), cmp.Or(e.Dir, s.Dir)
}
