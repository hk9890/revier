package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/hk9890/revier/internal/adapter/claude"
	"github.com/hk9890/revier/internal/adapter/kitty"
	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/ledger"
	"github.com/hk9890/revier/internal/state"
	"github.com/hk9890/revier/pkg/revier"
)

// app is everything a command needs: configuration, the state root, and a
// core wired to the hosts this machine actually has and to the ledger of its
// state.
type app struct {
	cfg       *config.Config
	cfgRoot   string
	projects  []core.Project
	assistant core.Project // the built-in, listed or not: a file of its name may take its place
	stateRoot string
	core      *core.Core
	// out is where a command's own output goes: stdout, or a buffer under
	// test, so a test reads what was printed without swapping the process's
	// stdout. Warnings go to stderr.
	out io.Writer
	// stores picks the stores `revier setup` reads and writes. Nil probes
	// this machine; a test sets fakes, so no run of it reaches the user's
	// desktop.
	stores func(ctx context.Context, write bool) setupStores
}

// awayFinder finds the windows of other machines on this desktop. A variable, so
// no test asks the user's own.
var awayFinder = func() revier.AwayFinder { return &kitty.Away{} }

func newApp(ctx context.Context, out io.Writer) (*app, error) {
	cfgRoot, err := config.Root()
	if err != nil {
		return nil, err
	}
	cfg, projects, err := config.Load(cfgRoot)
	if err != nil {
		return nil, err
	}
	warnProblems(cfg, projects)
	stateRoot, err := state.Root()
	if err != nil {
		return nil, err
	}
	assistant := withAssistant(&projects, cfgRoot, stateRoot)
	rt := newRuntime()
	view, win, err := selectHosts(ctx, cfg, rt)
	if err != nil {
		return nil, err
	}
	// No keybinder: probing the desktop costs a process, and only
	// `revier setup` reads one. cmdSetup selects it when it is needed.
	c := newCore(rt, view, win)
	c.Front = windowInFront
	// Where no other machine is on the list and none was reached since the
	// login, no window here is one's, and no key pays for the look.
	if relayed == nil && (len(cfg.MachineHosts()) > 0 || reachedAny()) {
		c.Away = awayFinder()
	}
	c.Ledger = ledger.File{Root: stateRoot, Cmd: invoked, Failed: warnState}
	return &app{
		cfg: cfg, cfgRoot: cfgRoot, projects: projects, assistant: assistant,
		stateRoot: stateRoot, out: out, core: c,
	}, nil
}

// withAssistant adds the built-in assistant to projects, unless a file of its
// name is there, and returns it either way: the surface takes it back into the
// list when that file goes. The assistant lives under the state root, which is
// a convenience: a root it cannot be made in costs the built-in, not the
// command, and the zero project comes back. alt+a then hands the terminal over,
// and `revier assist` says why.
//
// An assistant that cannot be made logs one WARN "built-in assistant left out"
// with err for each command that builds its app.
func withAssistant(projects *[]core.Project, cfgRoot, stateRoot string) core.Project {
	builtin, err := assistProject(cfgRoot, stateRoot)
	if err != nil {
		slog.Warn("built-in assistant left out", "err", err)
		return core.Project{}
	}
	*projects = config.WithBuiltin(*projects, builtin)
	return builtin
}

// assistProject is the built-in assistant, with the directory it starts in
// made: core.Open refuses a project whose directory is not there.
//
// Its panel runs with both roots this command resolved. A runtime starts a
// panel in its own environment, not in the surface's, so a root the surface
// was given would otherwise be lost to the agent.
func assistProject(cfgRoot, stateRoot string) (core.Project, error) {
	self, err := os.Executable()
	if err != nil {
		return core.Project{}, err
	}
	// env reads a word with "=" in it as one more variable to set.
	if strings.Contains(self, "=") {
		return core.Project{}, fmt.Errorf("the revier binary's path %s has a \"=\" in it, which env cannot run", self)
	}
	// The panel starts in the directory, so a relative root would name
	// another place there.
	if cfgRoot, err = filepath.Abs(cfgRoot); err != nil {
		return core.Project{}, err
	}
	if stateRoot, err = filepath.Abs(stateRoot); err != nil {
		return core.Project{}, err
	}
	dir := filepath.Join(stateRoot, "assist")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return core.Project{}, err
	}
	// The agent is Claude Code: its panel carries the title Claude gives
	// itself before it has a summary, which reads as no summary.
	return config.Builtin(dir, []string{
		"env", "REVIER_CONFIG_HOME=" + cfgRoot, "REVIER_STATE_HOME=" + stateRoot,
		self, "assist", "--exec",
	}, claude.DefaultTitle), nil
}

// warnState says that a change did not reach the state file. State is a
// convenience: losing it costs the next keybinding a fallback, not
// correctness, so it does not fail the command.
func warnState(err error) {
	fmt.Fprintf(os.Stderr, "revier: warning: could not save state: %v\n", err)
}

// warnProblems says on stderr that some of the configuration did not load,
// and writes each reason to the log. One line, naming the count and where to
// read the rest: the reasons themselves ran to twenty lines on this user's
// machine, and a command that prints them before every keypress is a command
// nobody reads.
//
// Each reason is one WARN "config problem" with err: with project and file
// for a project file, and with file "config.toml" and no project for the
// main configuration.
//
// `list` and `summary` are left out, for the reason openLog keeps their
// successes out of the log: a script can run `list` every few seconds, as the
// top bar runs `summary`, and a configuration problem is the same on every one
// of those runs. The output of `list`
// already marks the projects concerned.
func warnProblems(cfg *config.Config, projects []core.Project) {
	if invoked == "list" || invoked == "summary" {
		return
	}
	files := 0
	if len(cfg.Problems) > 0 {
		files++
		for _, err := range cfg.Problems {
			slog.Warn("config problem", "file", "config.toml", "err", err)
		}
	}
	for _, p := range projects {
		probs := config.Problems(p)
		if len(probs) == 0 {
			continue
		}
		files++
		for _, err := range probs {
			slog.Warn("config problem", "project", p.Name, "file", p.File, "err", err)
		}
	}
	if files > 0 {
		fmt.Fprintf(os.Stderr, "revier: warning: %s with problems; run `revier doctor`\n", core.Count(files, "configuration file"))
	}
}

// project is the project the user named.
func (a *app) project(name revier.ProjectName) (core.Project, bool) {
	return core.ProjectNamed(a.projects, name)
}

// resolveProject is the project a command acts on: the one -p names, else
// the one of the working directory, else the one of the focused window, else
// the one of the workspace focused last, else the last one
// (core.Core.ProjectFor).
func (a *app) resolveProject(ctx context.Context, explicit string) (core.Project, error) {
	return a.core.ProjectFor(ctx, a.projects, a.ask(explicit))
}

// ask is what resolveProject asks the core: the project named, else the
// working directory's, else Away's.
func (a *app) ask(explicit string) core.Ask {
	ask := core.Ask{Name: revier.ProjectName(explicit), Away: true}
	if explicit == "" {
		ask.Dir = workingDir()
	}
	return ask
}

// workingDir is the directory the command runs in, or "" when it cannot be
// read, which logs a WARN "resolve: working directory" with err: the step
// that needs it is skipped.
func workingDir() string {
	cwd, err := os.Getwd()
	if err != nil {
		slog.Warn("resolve: working directory", "err", err)
		return ""
	}
	return cwd
}

// commit records the project a command acted on, so the next keybinding
// pressed away from a terminal still knows where it is, plus whatever else
// the command learned. The TUI writes claims to the state while a command
// runs, and a launch can take seconds waiting for a socket, so the change
// goes through the core's ledger to what is on disk now.
func (a *app) commit(p revier.ProjectName, apply func(s *state.State)) {
	a.core.Ledger.Update(func(s *state.State) bool {
		s.Current = p
		apply(s)
		return true
	})
}

// surveyRuntime is the survey of a command that acts on what hc runs. It fails
// where hc could not list: nothing listed is not nothing open (decisions/0206).
func (a *app) surveyRuntime(ctx context.Context, projects []core.Project) (core.Report, error) {
	report := a.core.Survey(ctx, projects)
	return report, report.Failed[a.core.Runtime.Name()]
}

// goTarget is the whole press of one target, as core.ActivateWaiting walks
// it: the ref it landed on, and what the press did.
func (a *app) goTarget(ctx context.Context, p core.Project, name revier.TargetName) (revier.TargetRef, core.Result, error) {
	return a.core.ActivateWaiting(ctx, p, name, nil)
}
