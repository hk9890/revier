package tui

import (
	"context"

	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/theme"
	"github.com/hk9890/revier/pkg/revier"
)

// A screen standing over the surface is a struct of its own: its fields, its
// keys and what it draws. It reads the surface through a surface value and
// writes nothing of it: what a press came to goes back as the screen's result,
// and the root model applies it. A screen is therefore built and driven with
// no root model, which is how its tests run it.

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
