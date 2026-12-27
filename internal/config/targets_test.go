package config_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/pkg/revier"
)

// A changed value is written in place; everything else, comments included,
// stays as it was.
func TestReplaceTargetWritesOnlyWhatChanged(t *testing.T) {
	root, shared := targetsRoot(t, targetsConfig)
	editor := sharedTyped(t, shared)[1]
	editor.Window.Launch = []string{"code", "{{.Path}}"}
	editor.Window.Match.Title = "^{{.Name}}$"

	if _, err := config.ReplaceTarget(root, 1, shared, config.TargetEdit{Target: editor}); err != nil {
		t.Fatal(err)
	}
	want := strings.NewReplacer(
		`launch = ["idea", "{{.Path}}"] # IntelliJ`, `launch = ["code", "{{.Path}}"] # IntelliJ`,
		`title = "^{{.Name}}( |$)" }`, `title = "^{{.Name}}$" }`,
	).Replace(targetsConfig)
	if got := readConfig(t, root); got != want {
		t.Errorf("config.toml =\n%s\nwant\n%s", got, want)
	}
}

// Panels: a deleted one loses its entry and keeps its comments, a kept one is
// changed value by value, and a new one comes after the last.
func TestReplaceTargetEditsPanels(t *testing.T) {
	root, shared := targetsRoot(t, targetsConfig)
	tab := sharedTyped(t, shared)[2]
	tab.Runtime.Panels = []revier.PanelSpec{
		{Kind: revier.PanelShell, Title: "zsh"},
		{Kind: revier.PanelTool, Title: "tests", Command: []string{"mise", "watch"}},
	}
	edit := config.TargetEdit{Target: tab, PanelFrom: []int{1, -1}}
	if _, err := config.ReplaceTarget(root, 2, shared, edit); err != nil {
		t.Fatal(err)
	}
	want := strings.Replace(targetsConfig, `    # the agent
    [[target.runtime.panels]]
    kind = "agent"
    title = "Claude Code"
    command = ["claude"] # plain claude
    [[target.runtime.panels]]
    kind = "shell"
    title = "shell"
`, `    # the agent
    # plain claude
    [[target.runtime.panels]]
    kind = "shell"
    title = "zsh"
    [[target.runtime.panels]]
    kind = "tool"
    title = "tests"
    command = ["mise", "watch"]
`, 1)
	if got := readConfig(t, root); got != want {
		t.Errorf("config.toml =\n%s\nwant\n%s", got, want)
	}
}

// A realization can be taken away and another given: the window table goes,
// comments kept, and a runtime table is added at the end of the entry.
func TestReplaceTargetSwapsARealization(t *testing.T) {
	root, shared := targetsRoot(t, targetsConfig)
	editor := sharedTyped(t, shared)[1]
	editor.Window = nil
	editor.Runtime = &revier.Realization{
		Name:   "editor:{{.Name}}",
		Launch: []string{"nvim"},
		Match:  revier.Match{Title: "^editor:{{.Name}}$"},
	}
	if _, err := config.ReplaceTarget(root, 1, shared, config.TargetEdit{Target: editor}); err != nil {
		t.Fatal(err)
	}
	want := strings.Replace(targetsConfig, `  [target.window]
  launch = ["idea", "{{.Path}}"] # IntelliJ
  match = { class = "^jetbrains-idea", title = "^{{.Name}}( |$)" }
`, `  # IntelliJ
  [target.runtime]
  name = "editor:{{.Name}}"
  launch = ["nvim"]
  match = { title = "^editor:{{.Name}}$" }
`, 1)
	if got := readConfig(t, root); got != want {
		t.Errorf("config.toml =\n%s\nwant\n%s", got, want)
	}
}

// A new target is a new entry at the end, indented as the others are, and
// every project has it at once.
func TestAddTargetWritesAnEntry(t *testing.T) {
	root, shared := targetsRoot(t, targetsConfig)
	tickets := revier.Target{
		Name: "tickets",
		Runtime: &revier.Realization{
			Inside: "home",
			Panels: []revier.PanelSpec{{Kind: revier.PanelTool, Command: []string{"tt"}}},
		},
	}
	written, err := config.AddTarget(root, shared, tickets)
	if err != nil {
		t.Fatal(err)
	}
	want := targetsConfig + `
[[target]]
name = "tickets"
  [target.runtime]
  inside = "home"
    [[target.runtime.panels]]
    kind = "tool"
    command = ["tt"]
`
	if got := readConfig(t, root); got != want {
		t.Errorf("config.toml =\n%s\nwant\n%s", got, want)
	}
	if len(written.Shared) != 4 || len(written.Projects) != 1 || len(written.Projects[0].Targets) != 4 {
		t.Errorf("written = %d shared, projects %+v; want 4 shared and demo with 4 targets", len(written.Shared), written.Projects)
	}
	if probs := config.Problems(written.Projects[0]); len(probs) > 0 {
		t.Errorf("Problems = %v, want the unlisted tab whole", probs)
	}
}

// A removed target loses its tables and values; its comments stay.
func TestRemoveTargetKeepsItsComments(t *testing.T) {
	root, shared := targetsRoot(t, targetsConfig)
	if _, err := config.RemoveTarget(root, 1, shared); err != nil {
		t.Fatal(err)
	}
	want := strings.Replace(targetsConfig, `
[[target]]
name = "editor"
key = "ctrl-shift-o"
  [target.window]
  launch = ["idea", "{{.Path}}"] # IntelliJ
  match = { class = "^jetbrains-idea", title = "^{{.Name}}( |$)" }
`, `
  # IntelliJ
`, 1)
	if got := readConfig(t, root); got != want {
		t.Errorf("config.toml =\n%s\nwant\n%s", got, want)
	}
}

// A change a project would not load with is not written, and the project
// file is named: without the shared home, demo has no home.
func TestATargetChangeThatBreaksAProjectIsRefused(t *testing.T) {
	root, shared := targetsRoot(t, targetsConfig)
	_, err := config.RemoveTarget(root, 0, shared)
	if err == nil || !strings.Contains(err.Error(), "demo.toml") || !strings.Contains(err.Error(), "home") {
		t.Errorf("RemoveTarget = %v, want demo.toml named without a home", err)
	}
	if got := readConfig(t, root); got != targetsConfig {
		t.Errorf("config.toml changed:\n%s", got)
	}
}

// Shared targets that are not what the caller read are not touched.
func TestATargetEditOverAChangedFileIsRefused(t *testing.T) {
	root, shared := targetsRoot(t, targetsConfig)
	stale := shared[:1]
	if _, err := config.RemoveTarget(root, 0, stale); !errors.Is(err, config.ErrTargetsChanged) {
		t.Errorf("RemoveTarget = %v, want ErrTargetsChanged", err)
	}
	if got := readConfig(t, root); got != targetsConfig {
		t.Errorf("config.toml changed:\n%s", got)
	}
}

// refusedConfig is targetsConfig with a fourth shared target that Load
// refuses for a value of the wrong type: launch is a list.
const refusedConfig = targetsConfig + `
[[target]]
name = "web"
  [target.window]
  launch = "firefox"
  match = { class = "^firefox$" }
`

// A shared target Load refuses is listed by its name, so the config screen
// shows it and can delete it (decisions/0085).
func TestARefusedSharedTargetCanBeRemoved(t *testing.T) {
	root, shared := targetsRoot(t, refusedConfig)
	listed := config.ListTargets(shared)
	if len(listed) != 4 || listed[3].Name != "web" {
		t.Fatalf("ListTargets = %+v, want the refused web last, by name", listed)
	}
	if _, err := config.RemoveTarget(root, 3, shared); err != nil {
		t.Fatalf("RemoveTarget(web) = %v, want the refused target deleted", err)
	}
	if got := readConfig(t, root); strings.Contains(got, `name = "web"`) {
		t.Errorf("config.toml still holds web:\n%s", got)
	}
}

// A refused shared target costs the edit of another nothing.
func TestARefusedSharedTargetDoesNotBlockAnotherEdit(t *testing.T) {
	root, shared := targetsRoot(t, refusedConfig)
	edit := sharedTyped(t, shared[:1])[0]
	edit.Key = "ctrl-shift-h"
	if _, err := config.ReplaceTarget(root, 0, shared, config.TargetEdit{Target: edit}); err != nil {
		t.Errorf("ReplaceTarget(home) = %v, want it written", err)
	}
}

// A project is read with the shared targets it gets, and a refused one is
// not among them.
func TestAProjectReadsWithTheUsableSharedTargets(t *testing.T) {
	root, shared := targetsRoot(t, refusedConfig)
	if _, err := config.ReadProject(config.ProjectFile(root, "demo"), config.Inherited{Targets: config.Usable(shared)}); err != nil {
		t.Errorf("ReadProject = %v, want demo read without the refused web", err)
	}
}

// The tabs a target lists and its active tab are values like any other: a
// change is written in place, and reads back as written.
func TestReplaceTargetWritesTabsAndActive(t *testing.T) {
	root, shared := targetsRoot(t, tabsConfig)
	home := sharedTyped(t, shared)[0]
	home.Runtime.Tabs, home.Runtime.Active = []revier.TargetName{"tickets", "agent"}, "agent"

	written, err := config.ReplaceTarget(root, 0, shared, config.TargetEdit{Target: home})
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Replace(tabsConfig,
		"  tabs = [\"tickets\"] # in this order\n",
		"  tabs = [\"tickets\", \"agent\"] # in this order\n  active = \"agent\"\n", 1)
	if got := readConfig(t, root); got != want {
		t.Errorf("config.toml =\n%s\nwant\n%s", got, want)
	}
	got := sharedTyped(t, written.Shared)[0].Runtime
	if !slices.Equal(got.Tabs, home.Runtime.Tabs) || got.Active != "agent" {
		t.Errorf("home tabs = %v, active = %q; want them as written", got.Tabs, got.Active)
	}

	home.Runtime = new(*home.Runtime)
	home.Runtime.Tabs, home.Runtime.Active = []revier.TargetName{"tickets"}, ""
	if _, err := config.ReplaceTarget(root, 0, written.Shared, config.TargetEdit{Target: home}); err != nil {
		t.Fatal(err)
	}
	if got := readConfig(t, root); got != tabsConfig {
		t.Errorf("config.toml =\n%s\nwant it as it was\n%s", got, tabsConfig)
	}
}

// Two stray keys under [target.remote] are one problem, reported the same
// way on every parse, so an unrelated write is not refused for it.
func TestAnUnrelatedWriteIsNotRefusedForStrayRemoteKeys(t *testing.T) {
	root, _ := targetsRoot(t, targetsConfig+`
[[target]]
name = "web"
  [target.window]
  launch = ["firefox"]
  match = { class = "^firefox$" }
  [target.remote]
  name = "x"
  key = "y"
  prefer = "window"
`)
	for i := range 20 {
		shared := sharedOf(t, root)
		edit := sharedTyped(t, shared[:1])[0]
		edit.Key = []string{"ctrl-shift-h", "ctrl-shift-u"}[i%2]
		if _, err := config.ReplaceTarget(root, 0, shared, config.TargetEdit{Target: edit, PanelFrom: []int{0, 1}}); err != nil {
			t.Fatalf("ReplaceTarget(home) = %v, want it written", err)
		}
	}
}

// A shared target is refused for what config.toml itself makes wrong: its own
// rules, or that no project can use it as it is there. What one project's file
// breaks, mends or leaves out is that project's.
func TestSharedRefusalsNamesOnlyWhatConfigTomlBreaks(t *testing.T) {
	const plain = "path = \"/tmp/demo\"\n"
	web := func(key string) string {
		return "\n[[target]]\nname = \"web\"\nkey = \"" + key + "\"\n  [target.command]\n  run = [\"true\"]\n"
	}
	keyed := func(name string) string {
		return plain + "\n[[target]]\nname = \"" + name + "\"\nkey = \"ctrl-w\"\n"
	}
	notes := func(realization string) string {
		return plain + "\n[[target]]\nname = \"notes\"\n" + realization
	}
	const (
		tab   = "  [target.runtime]\n  inside = \"home\"\n  launch = [\"nvim\"]\n"
		repo  = "\n[[target]]\nname = \"repo\"\n  [target.command]\n  run = [\"open\", \"{{.GitURL}}\"]\n"
		named = "\n[[agent]]\nname = \"rex\"\ncommand = [\"rex\"]\n\n[[target]]\nname = \"rex\"\n  [target.runtime]\n  inside = \"home\"\n    [[target.runtime.panels]]\n    kind = \"agent\"\n    agent = \"rex\"\n"
	)
	clash, listed := sharedConfig+web("ctrl-shift-o"), strings.Replace(tabsConfig, `["tickets"]`, `["tickets", "notes"]`, 1)
	for name, tc := range map[string]struct {
		config   string
		projects []string
		want     []string
	}{
		"two shared targets on one key":              {clash, []string{plain}, []string{"web"}},
		"a value of the wrong type":                  {sharedConfig + "\n[[target]]\nname = \"web\"\nhome = \"yes\"\n", []string{plain}, []string{"web"}},
		"a project that overrides another target":    {clash, []string{keyed("agent")}, []string{"web"}},
		"a project that mends it for itself":         {clash, []string{keyed("web")}, nil},
		"one that mends it beside one that does not": {clash, []string{keyed("web"), plain}, []string{"web"}},
		"one that mends the other target of the key": {clash, []string{keyed("editor"), plain}, []string{"web"}},
		"a project whose override takes its key":     {sharedConfig + web("ctrl-w"), []string{keyed("editor")}, nil},
		"a project that breaks an agent it runs":     {sharedConfig + named, []string{plain + "\n[[agent]]\nname = \"rex\"\ncommand = [\"{{.Vars.nope}}\"]\n"}, nil},
		"a value one project has and one has not":    {sharedConfig + repo, []string{plain, plain + "git_url = \"https://example.com/a/b\"\n"}, nil},
		"a value one has that breaks it itself":      {sharedConfig + strings.Replace(repo, "\n  [", "\nkey = \"ctrl-w\"\n  [", 1), []string{plain, strings.Replace(keyed("editor"), plain, plain+"git_url = \"https://example.com/a/b\"\n", 1)}, nil},
		"a value no project has":                     {sharedConfig + repo, []string{plain}, []string{"repo"}},
		"a tab each project declares":                {listed, []string{notes(tab)}, nil},
		"a tab one project declares wrong":           {listed, []string{notes("  [target.command]\n  run = [\"true\"]\n"), notes(tab)}, nil},
	} {
		files := map[string]string{}
		for i, body := range tc.projects {
			files[fmt.Sprintf("p%d.toml", i)] = body
		}
		cfg, projects, err := config.Load(projectsRoot(t, tc.config, files))
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for i, err := range config.SharedRefusals(projects, cfg.Targets, cfg.Inherited()) {
			if err != nil {
				got = append(got, cfg.Targets[i]["name"].(string))
			}
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: refused = %v, want %v", name, got, tc.want)
		}
	}
}

// A block that goes from the end of a file leaves one newline there, whatever
// stood in front of it: a table that a shell appends still loads.
func TestABlockDeletedAtTheEndLeavesANewline(t *testing.T) {
	const (
		project = "path = \"/tmp/demo\"\n"
		home    = "[[target]]\nname = \"home\"\nhome = true\n  [target.runtime]\n  name = \"home\"\n  launch = [\"sh\"]\n  match = { title = \"^home$\" }\n"
		web     = "[[target]]\nname = \"web\"\n  [target.command]\n  run = [\"true\"]\n"
	)
	appended := strings.ReplaceAll(web, "web", "docs")
	for between, blank := range map[string]string{"no blank line": "", "one": "\n", "two": "\n\n"} {
		root := projectsRoot(t, home+blank+web, map[string]string{"demo.toml": project})
		if _, err := config.RemoveTarget(root, 1, sharedOf(t, root)); err != nil {
			t.Fatal(err)
		}
		if got := readConfig(t, root); got != home {
			t.Errorf("%s between: config.toml = %q, want %q", between, got, home)
		}
		write(t, root, "config.toml", readConfig(t, root)+appended)
		if shared := sharedOf(t, root); len(shared) != 2 {
			t.Errorf("%s between: %d shared targets after the append, want 2", between, len(shared))
		}

		root = projectsRoot(t, "", map[string]string{"demo.toml": project + home + blank + web})
		file := config.ProjectFile(root, "demo")
		if _, err := config.RemoveProjectTarget(file, "web", config.Inherited{}); err != nil {
			t.Fatal(err)
		}
		if got := read(t, file); got != project+home {
			t.Errorf("%s between: demo.toml = %q, want %q", between, got, project+home)
		}
		write(t, config.ProjectsDir(root), "demo.toml", read(t, file)+appended)
		if p := config.LoadProject(file, config.Inherited{}); len(config.Problems(p)) > 0 || len(p.Targets) != 2 {
			t.Errorf("%s between: %d targets, problems %v; want the appended one loaded", between, len(p.Targets), config.Problems(p))
		}
	}
}
