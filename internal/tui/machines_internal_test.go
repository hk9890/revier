package tui

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/theme"
)

// openedMachines is a machines screen opened over config.toml's machines
// buildbox and farbox, with an ssh configuration that names router too.
func openedMachines(t *testing.T) (*machinesScreen, surface) {
	t.Helper()
	root := t.TempDir()
	for _, host := range []string{"buildbox", "farbox"} {
		if err := config.AddMachine(root, host); err != nil {
			t.Fatal(err)
		}
	}
	sshConfig := filepath.Join(t.TempDir(), "config")
	if err := os.WriteFile(sshConfig, []byte("Host buildbox\nHost farbox\nHost router\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("REVIER_SSH_CONFIG", sshConfig)
	th := theme.Default()
	sf := surface{theme: th, spun: th, keys: newKeyMap(nil), core: &core.Core{}, list: 60, pane: 40, page: 5}
	s := newMachinesScreen(th, root)
	if _, err := s.open(sf.core); err != nil {
		t.Fatal(err)
	}
	return &s, sf
}

// A machine whose check has not answered says so, and holds no other row: the
// cursor moves past it, and Enter shows a machine whatever its check says.
func TestAMachineStillCheckedHoldsNoOtherRow(t *testing.T) {
	s, sf := openedMachines(t)
	th := sf.theme
	if len(s.checks) != 2 {
		t.Fatalf("checks = %v, want the machines asked", s.checks)
	}
	s.checked(checkedMsg{host: "farbox", ask: s.checks["farbox"].ask, version: "0.21.0"})

	states := map[string]string{}
	for _, item := range s.hosts.Items() {
		it := item.(hostItem)
		states[it.host], _ = it.check.state(th)
	}
	if states["buildbox"] != "checking…" || states["farbox"] != "revier 0.21.0" {
		t.Errorf("states = %v, want buildbox checking and farbox answered", states)
	}

	enter := pressedKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	if res, _ := s.key(sf, enter); res.then != (shows{host: "buildbox"}) {
		t.Errorf("result = %+v, want Enter to show buildbox while it is checked", res)
	}
	s.key(sf, pressedKey(tea.KeyPressMsg{Code: tea.KeyDown}))
	if res, _ := s.key(sf, enter); res.then != (shows{host: "farbox"}) {
		t.Errorf("result = %+v, want the cursor past buildbox, on farbox", res)
	}
}

// Each visit asks again, and an answer to an ask of an earlier visit is not
// the one a row waits for: a machine that was down then and is up now must
// not read as down.
func TestAnAnswerOfAnEarlierVisitIsNotTaken(t *testing.T) {
	s, sf := openedMachines(t)
	earlier := s.checks["buildbox"].ask
	if _, err := s.open(sf.core); err != nil {
		t.Fatal(err)
	}
	s.checked(checkedMsg{host: "buildbox", ask: earlier, err: errors.New("buildbox: no answer on port 22")})
	if got, _ := s.checks["buildbox"].state(sf.theme); got != "checking…" {
		t.Errorf("state = %q, want the ask of this visit still out", got)
	}
}

// The machines screen runs with no root model: the machines, the ssh hosts
// "new" offers, the machine Enter adds there, and Esc, which goes back from the
// ssh hosts to the machines and from them to the surface.
func TestTheMachinesScreenWalksItsStepsWithNoRootModel(t *testing.T) {
	s, sf := openedMachines(t)
	enter, esc := pressedKey(tea.KeyPressMsg{Code: tea.KeyEnter}), pressedKey(tea.KeyPressMsg{Code: tea.KeyEscape})
	add := pressedKey(tea.KeyPressMsg{Code: 'n', Mod: tea.ModAlt})
	if got := s.header(sf).count; got != "3 machines" {
		t.Errorf("count = %q, want this machine and the two others", got)
	}

	s.key(sf, add)
	if got := s.header(sf).count; !s.adds || got != "1 host" {
		t.Fatalf("adds = %v, count = %q, want the one ssh host that is not on the list", s.adds, got)
	}
	if res, _ := s.key(sf, esc); s.adds || res.then != nil {
		t.Fatalf("adds = %v, result = %+v, want Esc back at the machines", s.adds, res)
	}

	s.key(sf, add)
	if res, ask := s.key(sf, enter); res.err != nil || ask == nil || s.adds {
		t.Fatalf("adds = %v, err = %v, want router added and asked", s.adds, res.err)
	}
	if it, ok := s.other(); !ok || it.host != "router" {
		t.Errorf("cursor on %+v, want router", it)
	}

	if res, _ := s.key(sf, esc); res.then != (shows{here: true}) {
		t.Errorf("result = %+v, want Esc on the machines to close the screen", res)
	}
}
