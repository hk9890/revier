package tui_test

import (
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/theme"
	"github.com/hk9890/revier/pkg/revier"
)

// A link with nothing open here sorts with the closed projects, however
// much its host's agent wants the user: that agent is on no row, so it lifts
// nothing above the projects that are open here.
func TestALinkNothingHereHoldsSortsBelowTheOpenProjects(t *testing.T) {
	rt, _, _, local := world(t, 3) // project-02 is open
	remote := hosttest.NewRemote("buildbox", hostSays("alpha", revier.StatusAttention))
	c := &core.Core{Runtime: rt, View: rt, Machine: "box", Remotes: map[string]revier.Remote{"buildbox": remote},
		Probes: []revier.AgentProbe{&hosttest.FakeProbe{
			Harness: "claude", Marker: "claude",
			State: revier.AgentState{Harness: "claude", Status: revier.StatusRunning},
		}}}
	projects := append(remoteOnDisk(t, "alpha"), local...)
	m := resize(refreshed(t, c, projects, stateWith(t, nil), nil), 80, 20)

	// Rows are two lines: the name, then the path under it.
	for i, name := range []string{"project-02", "alpha@buildbox", "project-00", "project-01"} {
		if row := rows(m)[i*2]; !strings.Contains(row, name) {
			t.Errorf("row %d = %q, want %s", i, row, name)
		}
	}
}

// A remote project's row shows what its host's agent is doing, read from
// the host, and the pane names the host. The agent is in a panel here, so
// the row is one the user can act on.
func TestARemoteProjectShowsItsHostsAgent(t *testing.T) {
	remote := hosttest.NewRemote("buildbox", hostSays("alpha", revier.StatusAttention))
	c := &core.Core{Runtime: openHere("alpha"), Machine: "box", Remotes: map[string]revier.Remote{"buildbox": remote}}
	m := resize(refreshed(t, c, remoteOnDisk(t, "alpha"), stateWith(t, nil), nil), 80, 20)

	if row := rows(m)[0]; !strings.Contains(row, theme.Default().Glyphs.NeedsYou+" 1") {
		t.Errorf("row = %q, want the host's attention", row)
	}
	if body := pane(resize(m, 140, 30)); !strings.Contains(body, "buildbox") {
		t.Errorf("pane = %q, want the host named", body)
	}
}

// A link with nothing open here counts no agents, whatever its host reports.
// The host lists every agent in its project, including ones opened on that
// machine, and no panel here shows those: the row would otherwise count an
// agent that Enter cannot reach, in a project the same row calls closed.
func TestALinkNothingHereHoldsCountsNoAgent(t *testing.T) {
	remote := hosttest.NewRemote("buildbox", hostSays("alpha", revier.StatusAttention))
	c := &core.Core{Runtime: hosttest.NewRuntime("rt"), Machine: "box", Remotes: map[string]revier.Remote{"buildbox": remote}}
	m := resize(refreshed(t, c, remoteOnDisk(t, "alpha"), stateWith(t, nil), nil), 80, 20)

	if row := rows(m)[0]; strings.Contains(row, theme.Default().Glyphs.NeedsYou) {
		t.Errorf("row = %q, want no agent: the project is closed here", row)
	}
	if body := pane(resize(m, 140, 30)); strings.Contains(body, "Agents") {
		t.Errorf("pane = %q, want no agents section", body)
	}
}

// The row names the host after the project, so two projects of one name
// on two machines read apart, and the icon column marks it as a link.
func TestARemoteProjectsRowNamesItsHost(t *testing.T) {
	remote := hosttest.NewRemote("buildbox", hostSays("alpha", revier.StatusIdle))
	c := &core.Core{Runtime: hosttest.NewRuntime("rt"), Remotes: map[string]revier.Remote{"buildbox": remote}}
	m := resize(refreshed(t, c, remoteOnDisk(t, "alpha"), stateWith(t, nil), nil), 80, 20)

	row := rows(m)[0]
	if !strings.Contains(row, "alpha@buildbox") {
		t.Errorf("row = %q, want alpha@buildbox", row)
	}
	if !strings.Contains(row, theme.Default().Glyphs.Linked+" alpha@buildbox") {
		t.Errorf("row = %q, want the link glyph in the icon column", row)
	}
}

// A link's path line shows where the project is on its host, as the host
// said it, with the host's home as ~: the link's own file names no path.
func TestALinksPathLineIsItsPathOnTheHost(t *testing.T) {
	remote := hosttest.NewRemote("buildbox", hostSays("alpha", revier.StatusIdle))
	c := &core.Core{Runtime: hosttest.NewRuntime("rt"), Remotes: map[string]revier.Remote{"buildbox": remote}}
	m := resize(refreshed(t, c, remoteOnDisk(t, "alpha"), stateWith(t, nil), nil), 80, 20)

	if path := rows(m)[1]; !strings.HasSuffix(path, "  ~/dev/alpha") {
		t.Errorf("path line = %q, want ~/dev/alpha", path)
	}
}

// A link whose host has not answered names the host on its path line, so
// the row is not a name over a blank line.
func TestALinkWhoseHostDidNotAnswerNamesTheHostUnderIt(t *testing.T) {
	remote := hosttest.NewRemote("buildbox")
	remote.Err = errors.New("buildbox: connection refused")
	c := &core.Core{Runtime: hosttest.NewRuntime("rt"), Remotes: map[string]revier.Remote{"buildbox": remote}}
	m := resize(refreshed(t, c, remoteOnDisk(t, "alpha"), stateWith(t, nil), nil), 80, 20)

	if path := rows(m)[1]; !strings.HasSuffix(path, "  on buildbox") {
		t.Errorf("path line = %q, want on buildbox", path)
	}
}

// An action on a remote project runs on the host: the remote is asked for
// the command, and the action need not exist in the configuration here.
func TestAnActionOnARemoteProjectRunsOnTheHost(t *testing.T) {
	remote := hosttest.NewRemote("buildbox", hostSays("alpha", revier.StatusIdle))
	remote.RunArgv = []string{"true"}
	c := &core.Core{Runtime: hosttest.NewRuntime("rt"), Remotes: map[string]revier.Remote{"buildbox": remote}}
	m := refreshed(t, c, remoteOnDisk(t, "alpha"), stateWith(t, nil), []config.Action{{Key: "ctrl-y", Name: "sync"}})

	_, cmd := send(m, tea.KeyPressMsg{Code: 'y', Mod: tea.ModCtrl})
	if cmd == nil {
		t.Fatal("ctrl+y ran no action")
	}
	if len(remote.Runs) != 1 || remote.Runs[0] != (hosttest.Run{Project: "alpha", Action: "sync"}) {
		t.Errorf("runs = %+v, want sync on alpha", remote.Runs)
	}
}

// A host that did not answer is said in the pane, in full.
func TestAnUnreachableHostIsSaidInThePane(t *testing.T) {
	remote := hosttest.NewRemote("buildbox")
	remote.Err = errors.New("buildbox: connection refused")
	c := &core.Core{Runtime: hosttest.NewRuntime("rt"), Remotes: map[string]revier.Remote{"buildbox": remote}}
	m := resize(refreshed(t, c, remoteOnDisk(t, "alpha"), stateWith(t, nil), nil), 80, 20)

	body := pane(resize(m, 140, 30))
	if !strings.Contains(body, "unreachable") || !strings.Contains(body, "connection refused") {
		t.Errorf("pane = %q, want the status and the failure", body)
	}
}

// A checkout missing on the host is said in the pane, naming the host.
func TestAMissingCheckoutOnTheHostNamesTheHost(t *testing.T) {
	said := hostSays("alpha", revier.StatusIdle)
	said.PathExists, said.Agents = false, nil
	remote := hosttest.NewRemote("buildbox", said)
	c := &core.Core{Runtime: hosttest.NewRuntime("rt"), Remotes: map[string]revier.Remote{"buildbox": remote}}
	m := resize(refreshed(t, c, remoteOnDisk(t, "alpha"), stateWith(t, nil), nil), 80, 20)

	if body := pane(resize(m, 140, 30)); !strings.Contains(body, "not on buildbox") {
		t.Errorf("pane = %q, want the host named", body)
	}
}

// Enter on a remote project opens its workspace here whatever the host said
// about its checkout: cloning is the host's, done by the revier the agent
// panel runs there.
func TestEnterOnARemoteProjectOpensThePaneWithoutCloning(t *testing.T) {
	said := hostSays("alpha", revier.StatusIdle)
	said.PathExists, said.Agents = false, nil
	rt := hosttest.NewRuntime("rt")
	remote := hosttest.NewRemote("buildbox", said)
	c := &core.Core{Runtime: rt, View: rt, Remotes: map[string]revier.Remote{"buildbox": remote}}
	m := refreshed(t, c, remoteOnDisk(t, "alpha"), stateWith(t, nil), nil)

	_, cmd := press(m, "enter")
	if cmd == nil {
		t.Fatal("want the launch command")
	}
	cmd()
	if len(rt.Opened) != 1 || len(rt.Opened[0].Panels) != 2 {
		t.Errorf("runtime Opened = %v, want the agent and the shell over ssh", rt.Opened)
	}
}
