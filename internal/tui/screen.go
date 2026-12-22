package tui

import (
	"context"

	tea "charm.land/bubbletea/v2"

	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/theme"
	"github.com/hk9890/revier/pkg/revier"
)

// A screen standing over the surface is a struct of its own: its fields, its
// keys and what it draws. It reads the surface through a surface value and
// writes nothing of it: what a press came to goes back as an outcome, and the
// root model applies it (take). A screen is therefore built and driven with
// no root model, which is how its tests run it.

// outcome is what a press left for the surface. take applies the fields in
// this order.
type outcome struct {
	err    error  // the footer's from now on; sf.err leaves the one that stands
	scroll int    // the lines the body moves; -allRows is its top
	then   effect // what the surface does next, nil for nothing
	spins  bool   // a save of this screen runs: the spinner starts
}

// effect is one thing a screen asks of the surface: a plain value declared
// beside the screen that returns it, so a test reads what was asked with no
// root model. apply runs in the same Update as the press.
type effect interface{ apply(m *Model) tea.Cmd }

// goes shows another screen, dialogNone for the surface. layout sizes the
// surface again, for a screen that took the pane's width.
type goes struct {
	to     dialog
	layout bool
}

func (g goes) apply(m *Model) tea.Cmd {
	m.dialog = g.to
	if g.layout {
		m.layout()
	}
	return nil
}

// take applies what a press on a screen left.
func (m Model) take(o outcome, cmd tea.Cmd) (tea.Model, tea.Cmd) {
	m.err = o.err
	if o.scroll != 0 {
		m.body.SetYOffset(m.body.YOffset() + o.scroll)
	}
	if o.then != nil {
		cmd = tea.Batch(cmd, o.then.apply(&m))
	}
	if o.spins {
		cmd = tea.Batch(cmd, m.startSpin())
	}
	return m, cmd
}

// becomes takes what an opener of the surface returned into the model, for
// an effect that opens a screen.
func (m *Model) becomes(next tea.Model, cmd tea.Cmd) tea.Cmd {
	*m = next.(Model)
	return cmd
}

// surface is what a screen reads of the surface it stands over.
type surface struct {
	theme      theme.Theme
	spun       theme.Theme // theme with the working glyph at the spinner's frame
	keys       keyMap
	core       *core.Core
	stateRoot  string
	configRoot string               // Model.configRoot, where every screen reads and writes the configuration
	views      []revier.ProjectView // the last survey's
	settled    core.Settled         // whether a survey has answered, and what runs here beside the views
	projects   []core.Project
	actions    []config.Action
	shared     []map[string]any                 // every [[target]] of config.toml, as the config screen edits them
	tkeys      map[core.Chord]revier.TargetName // press to target name, over every project
	targets    []revier.Target                  // the shared targets, as config.toml holds them
	usable     config.Inherited                 // what config.toml gives a project file
	err        error                            // what the footer shows now, for a press that leaves it
	errands    int                              // Model.errands, which a go carries to its answer
	list       int                              // the columns the list has
	pane       int                              // the columns the pane's text has
	rows       int                              // the lines the pane shows at once, zero where it is not on screen
	page       int                              // the list rows on the screen at once
	curtain    curtainArgv                      // Model.curtain, which a restore runs under
	tagDoc     core.TagDoc                      // tags.md as it was read last
	tagDocErr  error                            // why tags.md did not read
	cloning    revier.ProjectName               // Model.cloning, whose folder and file a screen leaves alone (stillCloning)
	life       context.Context                  // Model.life, which a git or mise that a screen starts ends with
}

func (m Model) surface() surface {
	return surface{
		theme: *m.theme, spun: m.spun(), keys: m.keys, core: m.core, stateRoot: m.stateRoot, configRoot: m.configRoot,
		views: m.views, settled: m.settled(), projects: m.projects, targets: m.targets, usable: m.usable,
		actions: m.actions, shared: m.shared, tkeys: m.tkeys, err: m.err, errands: m.errands,
		list: m.listWidth(), pane: m.paneCols() - paneChrome, rows: m.detail.Height(), page: m.listPage(),
		curtain: m.curtain, tagDoc: m.tagDoc, tagDocErr: m.tagDocErr, cloning: m.cloning,
		life: m.life,
	}
}
