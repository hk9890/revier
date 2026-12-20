package config_test

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/theme"
	"github.com/hk9890/revier/pkg/revier"
)

func TestLoadProject(t *testing.T) {
	dir := t.TempDir()
	p := config.LoadProject(write(t, dir, "revier.toml", valid), config.Inherited{})
	if p.Name != "revier" || p.Path == "" {
		t.Fatalf("project = %+v", p)
	}
	if len(p.Targets) != 3 {
		t.Fatalf("got %d targets, want 3", len(p.Targets))
	}
	home, ok := p.Home()
	if !ok || home.Name != "home" {
		t.Fatal("home target not found")
	}
	if home.Runtime == nil || !slices.Equal(home.Runtime.Tabs, []revier.TargetName{"agent"}) {
		t.Fatalf("home runtime = %+v, want it to list the agent tab", home.Runtime)
	}
	tab := target(t, p, "agent").Runtime
	if tab.Inside != "home" || len(tab.Panels) != 1 {
		t.Fatalf("agent runtime = %+v, want a tab of home with one panel", tab)
	}
	if tab.Panels[0].Kind != revier.PanelAgent {
		t.Errorf("panel kind = %q", tab.Panels[0].Kind)
	}
	if p.Vars["url"] == "" {
		t.Error("vars not decoded")
	}
}

// A file that still names itself is refused, with and without shared targets:
// a name that disagreed with the file name would otherwise be dropped unseen.
func TestLoadProjectRefusesNameKey(t *testing.T) {
	dir := t.TempDir()
	path := write(t, dir, "other.toml", `name = "revier"`+valid)
	shared := []map[string]any{{"name": "web", "window": map[string]any{
		"launch": []any{"x"}, "match": map[string]any{"class": "^x$"},
	}}}
	for _, s := range [][]map[string]any{nil, shared} {
		err := config.LoadProject(path, config.Inherited{Targets: s}).Invalid
		if err == nil || !strings.Contains(err.Error(), "file name is the project's name") {
			t.Errorf("shared %v: err = %v, want the name key refused", s, err)
		}
	}
}

// Every rule here names a failure that is otherwise invisible until a key is
// pressed.
func TestValidateRejects(t *testing.T) {
	base := revier.Realization{Launch: []string{"x"}, Match: revier.Match{Class: "^x$"}}
	cases := []struct {
		name    string
		project revier.Project
		want    string
	}{
		{
			"no home target",
			revier.Project{Path: "/p", Targets: []revier.Target{{Name: "a", Window: &base}}},
			"no target is marked home",
		},
		{
			"two home targets",
			revier.Project{Path: "/p", Targets: []revier.Target{
				{Name: "a", Home: true, Window: &base}, {Name: "b", Home: true, Window: &base},
			}},
			"is marked home, and an earlier target already is",
		},
		{
			"empty match",
			revier.Project{Path: "/p", Targets: []revier.Target{
				{Name: "a", Home: true, Window: &revier.Realization{Launch: []string{"x"}}},
			}},
			"empty match",
		},
		{
			"no launch argv",
			revier.Project{Path: "/p", Targets: []revier.Target{
				{Name: "a", Home: true, Window: &revier.Realization{Match: revier.Match{Class: "^x$"}}},
			}},
			"no launch argv",
		},
		{
			"duplicate key",
			revier.Project{Path: "/p", Targets: []revier.Target{
				{Name: "a", Home: true, Key: "ctrl-o", Window: &base},
				{Name: "b", Key: "ctrl-o", Window: &base},
			}},
			`share key "ctrl+o"`,
		},
		{
			"no realization",
			revier.Project{Path: "/p", Targets: []revier.Target{{Name: "a", Home: true}}},
			"declares no realization",
		},
		{
			"no path",
			revier.Project{Targets: []revier.Target{{Name: "a", Home: true, Window: &base}}},
			"no path",
		},
		{
			"bad prefer",
			revier.Project{Path: "/p", Targets: []revier.Target{
				{Name: "a", Home: true, Prefer: "sideways", Window: &base},
			}},
			"prefer must be",
		},
		{
			// A runtime host names what it opens after the realization, and
			// refuses to open without a name: the key would fail when pressed.
			"runtime realization with no name",
			revier.Project{Path: "/p", Targets: []revier.Target{
				{Name: "a", Home: true, Runtime: &revier.Realization{Launch: []string{"x"}, Match: revier.Match{Title: "^x$"}}},
			}},
			`target "a" runtime realization has no name`,
		},
		{
			// The name is written unquoted into the command a desktop key runs.
			"target name with a space",
			revier.Project{Path: "/p", Targets: []revier.Target{{Name: "my editor", Home: true, Window: &base}}},
			`target name "my editor"`,
		},
		{
			"target name with a quote",
			revier.Project{Path: "/p", Targets: []revier.Target{{Name: `ed"it`, Home: true, Window: &base}}},
			"target name",
		},
		{
			// The rule is ASCII because the name is read back out of a
			// shortcut's command to tell it from somebody else's.
			"target name with a non-ASCII letter",
			revier.Project{Path: "/p", Targets: []revier.Target{{Name: "édit", Home: true, Window: &base}}},
			`target name "édit"`,
		},
		{
			"target name that reads as a flag",
			revier.Project{Path: "/p", Targets: []revier.Target{{Name: "-p", Home: true, Window: &base}}},
			`target name "-p"`,
		},
		{
			// An agent address is <project>:<target>:<panel>, split at its first colon.
			"project name with a colon",
			revier.Project{Name: "a:b", Path: "/p", Targets: []revier.Target{{Name: "a", Home: true, Window: &base}}},
			`project name "a:b"`,
		},
		{
			"tab inside an undeclared target",
			tabProject(func(tab *revier.Target) { tab.Runtime.Inside = "nowhere" }),
			`target "tickets" is inside "nowhere", which the project does not declare`,
		},
		{
			"tab inside itself",
			tabProject(func(tab *revier.Target) { tab.Runtime.Inside = "tickets" }),
			`target "tickets" is inside itself`,
		},
		{
			"tab with nothing to run",
			tabProject(func(tab *revier.Target) { tab.Runtime.Launch = nil }),
			"has no launch argv and no panels to run in the tab",
		},
		{
			"tab with a launch beside its panels",
			tabProject(func(tab *revier.Target) { tab.Runtime.Panels = []revier.PanelSpec{{Kind: revier.PanelShell}} }),
			`target "tickets" is inside "home" and has both launch and panels`,
		},
		{
			// A typo would otherwise cost the panel its agent role silently.
			"panel with an unknown kind",
			tabProject(func(tab *revier.Target) {
				tab.Runtime.Launch = nil
				tab.Runtime.Panels = []revier.PanelSpec{{Kind: revier.PanelShell}, {Kind: "agnet", Command: []string{"sh"}}}
			}),
			`target "tickets": panel 2 has kind "agnet"; use agent, shell or tool`,
		},
		{
			"tab with a window realization",
			tabProject(func(tab *revier.Target) { tab.Window = &base }),
			"a tab has only the runtime",
		},
		{
			"tab inside a tab",
			tabProject(func(tab *revier.Target) { tab.Runtime.Inside = "notes" }),
			`inside "notes", which is itself a tab`,
		},
		{
			"tab inside a window-only target",
			tabProject(func(tab *revier.Target) { tab.Runtime.Inside = "editor" }),
			`inside "editor", which has no runtime realization`,
		},
		{
			"tabs entry the project does not declare",
			containerProject(func(p *revier.Project) { p.Targets[0].Runtime.Tabs = []revier.TargetName{"tickets", "nowhere"} }),
			`target "home" lists tab "nowhere", which the project does not declare`,
		},
		{
			"tabs entry that is not inside the target",
			containerProject(func(p *revier.Project) { p.Targets[0].Runtime.Tabs = []revier.TargetName{"tickets", "editor"} }),
			`target "home" lists tab "editor", which is not inside it`,
		},
		{
			"tabs entry that is inside another target",
			containerProject(func(p *revier.Project) {
				p.Targets = append(p.Targets,
					revier.Target{Name: "side", Runtime: &revier.Realization{Name: "side:p", Launch: []string{"x"}, Match: revier.Match{Title: "^side:p$"}}},
					revier.Target{Name: "notes", Runtime: &revier.Realization{Inside: "side", Launch: []string{"notes"}}})
				p.Targets[0].Runtime.Tabs = []revier.TargetName{"tickets", "notes"}
			}),
			`target "home" lists tab "notes", which is not inside it`,
		},
		{
			"tabs entry twice",
			containerProject(func(p *revier.Project) {
				p.Targets[0].Runtime.Tabs = []revier.TargetName{"tickets", "agent", "tickets"}
			}),
			`target "home" lists tab "tickets" twice`,
		},
		{
			"active that is no entry of tabs",
			containerProject(func(p *revier.Project) { p.Targets[0].Runtime.Tabs = []revier.TargetName{"tickets"} }),
			`target "home" has active "agent", which is not an entry of its tabs`,
		},
		{
			"active with no tabs",
			containerProject(func(p *revier.Project) {
				p.Targets[0].Runtime.Tabs, p.Targets[0].Runtime.Launch = nil, []string{"x"}
			}),
			`target "home" runtime realization has active "agent" and no tabs`,
		},
		{
			"panels on a target that lists tabs",
			containerProject(func(p *revier.Project) { p.Targets[0].Runtime.Panels = []revier.PanelSpec{{Kind: revier.PanelShell}} }),
			`target "home" runtime realization declares panels; only a tab has them`,
		},
		{
			"tabs beside a launch",
			containerProject(func(p *revier.Project) { p.Targets[0].Runtime.Launch = []string{"x"} }),
			`target "home" runtime realization has tabs beside launch; the tabs are what is launched`,
		},
		{
			"tabs on a tab target",
			containerProject(func(p *revier.Project) { p.Targets[1].Runtime.Tabs = []revier.TargetName{"agent"} }),
			`target "tickets" is inside "home" and declares tabs`,
		},
		{
			"tabs on a window realization",
			containerProject(func(p *revier.Project) { p.Targets[3].Window.Tabs = []revier.TargetName{"tickets"} }),
			`target "editor" window realization declares tabs`,
		},
		{
			"window realization inside a target",
			func() revier.Project {
				p := tabProject(func(*revier.Target) {})
				p.Targets[1].Window.Inside = "home"
				return p
			}(),
			`target "editor" window realization is inside "home"`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := config.Validate(tc.project)
			if err == nil {
				t.Fatal("want an error")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error = %q, want it to mention %q", err, tc.want)
			}
		})
	}
}

// tabProject is a valid project with a tab target, tickets, changed by edit.
// notes is a second tab, so a tab inside a tab has one to name.
func tabProject(edit func(tab *revier.Target)) revier.Project {
	p := revier.Project{Name: "p", Path: "/p", Targets: []revier.Target{
		{Name: "home", Home: true, Runtime: &revier.Realization{Name: "session:p", Launch: []string{"x"}, Match: revier.Match{Title: "^session:p$"}}},
		{Name: "editor", Window: &revier.Realization{Launch: []string{"x"}, Match: revier.Match{Class: "^x$"}}},
		{Name: "notes", Runtime: &revier.Realization{Inside: "home", Launch: []string{"notes"}}},
		{Name: "tickets", Runtime: &revier.Realization{Inside: "home", Launch: []string{"taskmgr-ui"}}},
	}}
	edit(&p.Targets[3])
	return p
}

// A tab is found by its target's name, so it needs neither a match nor a name.
func TestValidateAcceptsATabWithNoMatchAndNoName(t *testing.T) {
	if err := config.Validate(tabProject(func(*revier.Target) {})); err != nil {
		t.Fatalf("Validate: %v", err)
	}
}

// containerProject is a valid project whose home lists its tabs: tickets,
// then agent, which has the focus. edit changes it.
func containerProject(edit func(p *revier.Project)) revier.Project {
	p := revier.Project{Name: "p", Path: "/p", Targets: []revier.Target{
		{Name: "home", Home: true, Runtime: &revier.Realization{
			Name: "session:p", Match: revier.Match{Title: "^session:p$"},
			Tabs: []revier.TargetName{"tickets", "agent"}, Active: "agent"}},
		{Name: "tickets", Runtime: &revier.Realization{Inside: "home", Launch: []string{"taskmgr-ui"}}},
		{Name: "agent", Runtime: &revier.Realization{Inside: "home", Panels: []revier.PanelSpec{{Kind: revier.PanelAgent}, {Kind: revier.PanelShell}}}},
		{Name: "editor", Window: &revier.Realization{Launch: []string{"x"}, Match: revier.Match{Class: "^x$"}}},
	}}
	edit(&p)
	return p
}

// A target that lists tabs is launched by them, so it needs no launch, and a
// tab holds panels or a launch.
func TestValidateAcceptsATargetThatListsItsTabs(t *testing.T) {
	if err := config.Validate(containerProject(func(*revier.Project) {})); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	firstIsActive := containerProject(func(p *revier.Project) { p.Targets[0].Runtime.Active = "" })
	if err := config.Validate(firstIsActive); err != nil {
		t.Fatalf("Validate with no active: %v", err)
	}
}

const container = `
path = "/p"

[[target]]
name = "home"
home = true
  [target.runtime]
  name   = "session:{{.Name}}"
  match  = { title = "^session:{{.Name}}$" }
  tabs   = ["tickets", "agent"]
  active = "agent"

[[target]]
name = "agent"
  [target.runtime]
  inside = "home"
    [[target.runtime.panels]]
    kind = "agent"
    [[target.runtime.panels]]
    kind = "shell"

[[target]]
name = "tickets"
  [target.runtime]
  inside = "home"
  launch = ["taskmgr-ui"]
`

func TestLoadProjectReadsTheTabsOfATarget(t *testing.T) {
	p := config.LoadProject(write(t, t.TempDir(), "demo.toml", container), config.Inherited{})
	if probs := config.Problems(p); len(probs) > 0 {
		t.Fatalf("Problems = %v, want none", probs)
	}
	home := target(t, p, "home").Runtime
	if want := []revier.TargetName{"tickets", "agent"}; !slices.Equal(home.Tabs, want) || home.Active != "agent" {
		t.Errorf("home tabs = %v, active = %q; want %v and agent", home.Tabs, home.Active, want)
	}
	if agent := target(t, p, "agent").Runtime; agent.Inside != "home" || len(agent.Panels) != 2 {
		t.Errorf("agent runtime = %+v, want two panels inside home", agent)
	}
}

// A list that cannot be followed costs the target that declares it, and the
// tabs it names stay usable at their own keys (decisions/0085).
func TestLoadProjectRefusesOnlyTheTargetThatListsTheTabs(t *testing.T) {
	body := strings.Replace(container, `active = "agent"`, `active = "editor"`, 1)
	p := config.LoadProject(write(t, t.TempDir(), "demo.toml", body), config.Inherited{})
	if p.Invalid != nil {
		t.Fatalf("Invalid = %v, want the project to load", p.Invalid)
	}
	for i, tg := range p.Targets {
		if err := p.TargetErr(i); (err != nil) != (tg.Name == "home") {
			t.Errorf("target %s: refusal = %v, want only home refused", tg.Name, err)
		}
	}
}

// Panels on a target that is no tab are refused with the fix. The refusal costs
// that target alone: the project stays listed, and its other targets open.
func TestLoadProjectRefusesPanelsOnATargetThatIsNoTab(t *testing.T) {
	const body = `
path = "/p"

[[target]]
name = "home"
home = true
  [target.runtime]
  name = "session:{{.Name}}"
  match = { title = "^session:{{.Name}}$" }
    [[target.runtime.panels]]
    kind = "agent"
    command = ["claude"]
    [[target.runtime.panels]]
    kind = "shell"

[[target]]
name = "editor"
  [target.window]
  launch = ["idea"]
  match = { class = "^jetbrains-idea" }
`
	p := config.LoadProject(write(t, t.TempDir(), "demo.toml", body), config.Inherited{})
	if p.Invalid != nil {
		t.Fatalf("Invalid = %v, want the project to load", p.Invalid)
	}
	want := `target "home" runtime realization declares panels; only a tab has them, so move them into a target with inside = "home" and list it in tabs`
	if err := refusalOf(p, "home"); err == nil || err.Error() != want {
		t.Errorf("home refused = %v\nwant %s", err, want)
	}
	if err := refusalOf(p, "editor"); err != nil {
		t.Errorf("editor refused = %v, want only home refused", err)
	}
}

// A window realization needs no name: its launch argv carries the identity its
// match finds. A target name may be any word, dots and dashes included.
func TestValidateAcceptsANamelessWindowAndAWordTargetName(t *testing.T) {
	p := revier.Project{Name: "p", Path: "/p", Targets: []revier.Target{
		{Name: "home", Home: true, Window: &revier.Realization{Launch: []string{"x"}, Match: revier.Match{Class: "^x$"}}},
		{Name: "diff-2.old_x", Window: &revier.Realization{Launch: []string{"x"}, Match: revier.Match{Class: "^y$"}}},
	}}
	if err := config.Validate(p); err != nil {
		t.Fatalf("Validate: %v", err)
	}
}

// A pattern that does not compile and a template that does not render cost
// their own target and nothing else: the project loads, its other targets
// work, and the refused one carries the reason (decisions/0085).
func TestLoadProjectRefusesOnlyTheBrokenTarget(t *testing.T) {
	cases := map[string]string{
		"bad regex":   strings.Replace(valid, `class = "^code$"`, `class = "("`, 1),
		"missing key": strings.Replace(valid, `"{{.Path}}"`, `"{{.Vars.absent}}"`, 1),
		"empty match": strings.Replace(valid, `match = { class = "^code$" }`, `match = { }`, 1),
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			path := write(t, dir, "broken.toml", body)
			p := config.LoadProject(path, config.Inherited{})
			if p.Invalid != nil {
				t.Fatalf("Invalid = %v, want the project to load", p.Invalid)
			}
			if p.File != path {
				t.Errorf("File = %q, want %q", p.File, path)
			}
			broken := 0
			for i := range p.Targets {
				if p.TargetErr(i) != nil {
					broken++
				}
			}
			if broken != 1 {
				t.Fatalf("%d refused targets, want exactly the one that is broken", broken)
			}
			if len(config.Problems(p)) != 1 {
				t.Errorf("Problems = %v, want the one refusal", config.Problems(p))
			}
		})
	}
}

// A file that is not TOML at all still becomes a project: it is listed, it
// declares no target, and it says why.
func TestLoadProjectKeepsAnUnparseableFile(t *testing.T) {
	dir := t.TempDir()
	path := write(t, dir, "broken.toml", "path = \"/p\"\nthis is not toml\n")
	p := config.LoadProject(path, config.Inherited{})
	if p.Invalid == nil {
		t.Fatal("Invalid = nil, want the parse failure")
	}
	if !strings.Contains(p.Invalid.Error(), path) {
		t.Errorf("Invalid should name the file: %v", p.Invalid)
	}
	if p.Name != "broken" {
		t.Errorf("Name = %q, want the file name", p.Name)
	}
	if len(p.Targets) != 0 {
		t.Errorf("Targets = %v, want none", p.Targets)
	}
}

// Projects leave Load prepared: templates rendered, so a host never sees one.
func TestLoadProjectRendersTemplates(t *testing.T) {
	dir := t.TempDir()
	p := config.LoadProject(write(t, dir, "revier.toml", valid), config.Inherited{})
	home, _ := p.Home()
	if home.Runtime.Match.Title != "^session:revier$" {
		t.Errorf("match title = %q, want it rendered", home.Runtime.Match.Title)
	}
	editor, _ := p.Target("editor")
	if editor.Window.Launch[1] != "/home/user/dev/github/revier" {
		t.Errorf("launch = %v, want it rendered", editor.Window.Launch)
	}
}

func TestLoadMissingRootIsEmptyNotAnError(t *testing.T) {
	cfg, projects, err := config.Load(filepath.Join(t.TempDir(), "absent"))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg == nil || len(projects) != 0 {
		t.Errorf("cfg=%v projects=%d, want an empty config and no projects", cfg, len(projects))
	}
}

func TestLoadReadsConfigAndProjects(t *testing.T) {
	root := projectsRoot(t, `
[hosts]
runtime = ["hc"]
window = ["gnome"]

[[action]]
key = "ctrl-y"
name = "copy path"
run = ["wl-copy", "{{.Path}}"]
`, map[string]string{"revier.toml": valid})

	cfg, projects, err := config.Load(root)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(cfg.Hosts.Runtime) != 1 || cfg.Hosts.Runtime[0] != "hc" {
		t.Errorf("hosts.runtime = %v", cfg.Hosts.Runtime)
	}
	if len(cfg.Actions) != 1 || cfg.Actions[0].Key != "ctrl-y" {
		t.Errorf("actions = %+v", cfg.Actions)
	}
	if len(projects) != 1 {
		t.Fatalf("got %d projects, want 1", len(projects))
	}
}

func TestRootHonoursOverride(t *testing.T) {
	t.Setenv("REVIER_CONFIG_HOME", "/tmp/scratch-revier")
	got, err := config.Root()
	if err != nil {
		t.Fatal(err)
	}
	if got != "/tmp/scratch-revier" {
		t.Errorf("Root = %q", got)
	}
}

// A tilde is expanded once at load so no consumer hands a literal "~" to a
// program that does not expand it.
func TestLoadProjectExpandsHome(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("no home directory")
	}
	dir := t.TempDir()
	body := strings.Replace(valid, `path = "/home/user/dev/github/revier"`, `path = "~/dev/github/revier"`, 1)
	p := config.LoadProject(write(t, dir, "revier.toml", body), config.Inherited{})
	if want := filepath.Join(home, "dev/github/revier"); p.Path != want {
		t.Errorf("path = %q, want %q", p.Path, want)
	}
	editor, _ := p.Target("editor")
	if editor.Window.Launch[1] != p.Path {
		t.Errorf("{{.Path}} rendered %q, want the expanded path", editor.Window.Launch[1])
	}
	if editor.Window.Dir != p.Path {
		t.Errorf("dir = %q, want the expanded path", editor.Window.Dir)
	}
}

// A tab is its panels; it needs no launch of its own, and it need not be
// listed. A window realization cannot have panels, because a window host
// cannot see inside, and a runtime realization that is no tab has none
// either, home or not.
func TestValidatePanelsStandInForLaunchOnATabAlone(t *testing.T) {
	panels := []revier.PanelSpec{{Kind: revier.PanelAgent, Command: []string{"claude"}}, {Kind: revier.PanelShell}}
	unlisted := tabProject(func(tab *revier.Target) { tab.Runtime.Launch, tab.Runtime.Panels = nil, panels })
	if err := config.Validate(unlisted); err != nil {
		t.Errorf("a tab with panels and no launch should validate: %v", err)
	}
	bad := revier.Project{Path: "/p", Targets: []revier.Target{
		{Name: "home", Home: true, Window: &revier.Realization{Launch: []string{"x"}, Match: revier.Match{Class: "^x$"}, Panels: panels}},
	}}
	if err := config.Validate(bad); err == nil || !strings.Contains(err.Error(), "window realization declares panels") {
		t.Errorf("a window realization with panels should be rejected, got %v", err)
	}
	const refusal = `target "logs" runtime realization declares panels; only a tab has them, so move them into a target with inside = "logs" and list it in tabs`
	for name, launch := range map[string][]string{"with no launch": nil, "beside a launch": {"tail"}} {
		standalone := tabProject(func(*revier.Target) {})
		standalone.Targets = append(standalone.Targets, revier.Target{Name: "logs", Runtime: &revier.Realization{
			Name: "logs", Launch: launch, Match: revier.Match{Title: "^logs$"}, Panels: panels,
		}})
		// One reason, the one that says where the panels go: not a second
		// one about the launch the target lacks or has beside them.
		if err := config.Validate(standalone); err == nil || err.Error() != refusal {
			t.Errorf("panels %s on a target that is no tab: got %v\nwant %s", name, err, refusal)
		}
	}
	// A launch beside panels would be dropped silently by every host, and
	// the agent it named never started; it is refused instead.
	both := tabProject(func(tab *revier.Target) { tab.Runtime.Panels = panels })
	if err := config.Validate(both); err == nil || !strings.Contains(err.Error(), "both launch and panels") {
		t.Errorf("launch beside panels in a tab should be rejected, got %v", err)
	}
}

// A [[probe]] entry is loaded with its binary path expanded; a half-declared
// one is left out and named in Problems, and the rest loads (decisions/0085).
func TestLoadProbes(t *testing.T) {
	root := t.TempDir()
	write(t, root, "config.toml", "[[probe]]\nname = \"aider\"\nexec = \"~/bin/aider-probe\"\n")
	cfg, _, err := config.Load(root)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	home, _ := os.UserHomeDir()
	if len(cfg.Probes) != 1 || cfg.Probes[0].Name != "aider" || cfg.Probes[0].Exec != filepath.Join(home, "bin/aider-probe") {
		t.Errorf("probes = %+v", cfg.Probes)
	}

	// A relative path is read against the home directory, as in the TUI,
	// whichever directory the command runs in; a bare name stays for PATH.
	write(t, root, "config.toml", "[[probe]]\nname = \"aider\"\nexec = \"bin/aider-probe\"\n\n[[probe]]\nname = \"goose\"\nexec = \"goose-probe\"\n")
	cfg, _, err = config.Load(root)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(cfg.Probes) != 2 || cfg.Probes[0].Exec != filepath.Join(home, "bin/aider-probe") || cfg.Probes[1].Exec != "goose-probe" {
		t.Errorf("probes = %+v", cfg.Probes)
	}

	root = projectsRoot(t, "[[probe]]\nname = \"aider\"\n\n[[probe]]\nname = \"goose\"\nexec = \"goose-probe\"\n", map[string]string{"demo.toml": valid})
	cfg, projects, err := config.Load(root)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(cfg.Probes) != 1 || cfg.Probes[0].Name != "goose" {
		t.Errorf("probes = %+v, want goose alone", cfg.Probes)
	}
	if len(cfg.Problems) != 1 || !strings.Contains(cfg.Problems[0].Error(), `probe "aider"`) {
		t.Errorf("problems = %v, want the probe named", cfg.Problems)
	}
	if len(projects) != 1 {
		t.Errorf("loaded %d projects, want the project set untouched", len(projects))
	}
}

func TestLoadReadsTheUITable(t *testing.T) {
	root := t.TempDir()
	write(t, root, "config.toml", `
[ui]
theme = "catppuccin-latte"
glyphs = "nerd"
`)
	cfg, _, err := config.Load(root)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	th, err := cfg.Theme()
	if err != nil {
		t.Fatalf("Theme: %v", err)
	}
	if th.Name != "catppuccin-latte" || th.Glyphs.Cursor == "" {
		t.Errorf("theme = %q, glyphs = %+v", th.Name, th.Glyphs)
	}
}

// A typo in a theme or glyph name draws the default and is named in
// Problems with the valid names, so `revier doctor` says what to write. It
// costs the look alone, never the project set (decisions/0085).
func TestLoadDrawsTheDefaultForAnUnknownThemeAndNamesTheValidOnes(t *testing.T) {
	root := projectsRoot(t, "[ui]\ntheme = \"dracula\"\nglyphs = \"runes\"\n", map[string]string{"demo.toml": valid})

	cfg, projects, err := config.Load(root)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(projects) != 1 {
		t.Errorf("loaded %d projects, want the project set untouched", len(projects))
	}
	th, err := cfg.Theme()
	if err != nil {
		t.Fatalf("Theme: %v", err)
	}
	if th.Name != theme.DefaultTheme || th.Glyphs != theme.Default().Glyphs {
		t.Errorf("theme = %q with glyphs %+v, want the default", th.Name, th.Glyphs)
	}
	got := errors.Join(cfg.Problems...)
	for _, want := range []string{"ui.theme", "catppuccin-mocha", "ui.glyphs", "runes"} {
		if got == nil || !strings.Contains(got.Error(), want) {
			t.Errorf("problems = %v, want them to name %q", got, want)
		}
	}
}

// [ui] panel_position names where the top-bar button sits. A place that is
// none of the four is named in Problems with the valid ones, and the button
// stays at the default (decisions/0085).
func TestLoadReadsThePanelPositionAndRefusesAnUnknownOne(t *testing.T) {
	for _, c := range []struct {
		name, toml, want string
		problem          bool
	}{
		{"not set", "", core.PanelRight, false},
		{"set", "[ui]\npanel_position = \"center-after-clock\"\n", core.PanelCenterAfterClock, false},
		{"unknown", "[ui]\npanel_position = \"top\"\n", core.PanelRight, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			cfg, projects, err := config.Load(projectsRoot(t, c.toml, map[string]string{"demo.toml": valid}))
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if got := cfg.PanelPosition(); got != c.want || len(projects) != 1 {
				t.Errorf("PanelPosition() = %q with %d projects, want %q with the project set untouched", got, len(projects), c.want)
			}
			got := errors.Join(cfg.Problems...)
			if !c.problem {
				if got != nil {
					t.Errorf("problems = %v, want none", got)
				}
				return
			}
			for _, want := range []string{"ui.panel_position", "top", core.PanelCenterBeforeClock} {
				if got == nil || !strings.Contains(got.Error(), want) {
					t.Errorf("problems = %v, want them to name %q", got, want)
				}
			}
		})
	}
}

// [agent_state] apps is read beside [[agent]], the named agents. A source,
// which a release removed, loads with any value, is no problem, and is named
// in Removed; a file without it names nothing there.
func TestLoadReadsTheAgentStateAppsAndNamesTheRemovedSource(t *testing.T) {
	root := projectsRoot(t, `
[agent_state]
apps = ["terraform"]

[[agent]]
name = "dtop"
command = ["dtop"]
`, map[string]string{"demo.toml": valid})
	cfg, _, err := config.Load(root)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !slices.Equal(cfg.AgentState.Apps, []string{"terraform"}) || len(cfg.Agents) != 1 || len(cfg.Problems) != 0 || len(cfg.Removed) != 0 {
		t.Errorf("agent_state = %+v, agents %d, problems %v, removed %v; want terraform beside one named agent", cfg.AgentState, len(cfg.Agents), cfg.Problems, cfg.Removed)
	}

	for _, source := range []string{"program-status", "probe", "records"} {
		root = projectsRoot(t, "[agent_state]\nsource = \""+source+"\"\n", map[string]string{"demo.toml": valid})
		cfg, projects, err := config.Load(root)
		if err != nil {
			t.Fatalf("source %q: Load: %v", source, err)
		}
		if len(projects) != 1 || len(cfg.Problems) != 0 {
			t.Errorf("source %q: %d projects, problems %v; want the project set untouched and no problem", source, len(projects), cfg.Problems)
		}
		if len(cfg.Removed) != 1 || !strings.HasPrefix(cfg.Removed[0], "agent_state.source was removed") {
			t.Errorf("source %q: removed = %v, want agent_state.source named", source, cfg.Removed)
		}
	}
}

func TestLoadWithNoUITableGetsTheDefault(t *testing.T) {
	cfg, _, err := config.Load(t.TempDir())
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	th, err := cfg.Theme()
	if err != nil {
		t.Fatalf("Theme: %v", err)
	}
	if th.Name != theme.DefaultTheme || th.Glyphs != theme.Default().Glyphs {
		t.Errorf("default theme = %q with glyphs %+v", th.Name, th.Glyphs)
	}
}

// A geometry short of its four tokens would reach the window host and be
// refused there, after the window had already opened.
func TestValidateRejectsAShortPlacement(t *testing.T) {
	p := revier.Project{Name: "p", Path: "/p", Targets: []revier.Target{
		{Name: "home", Home: true, Runtime: &revier.Realization{
			Name: "x", Launch: []string{"x"}, Match: revier.Match{Title: "^x$"},
			Place: "right top",
		}},
	}}
	err := config.Validate(p)
	if err == nil {
		t.Fatal("Validate accepted a two-token placement")
	}
	if !strings.Contains(err.Error(), "four tokens") {
		t.Errorf("error = %v, want it to say what a placement needs", err)
	}
}

// A match that does not compile is a second mistake in the same target, not
// a reason to skip the placement rule: the placement rendered, so its tokens
// are counted, and the refusal still names the key to look for.
func TestValidateRejectsAShortPlacementBesideABadMatch(t *testing.T) {
	p := revier.Project{Name: "p", Path: "/p", Targets: []revier.Target{
		{Name: "home", Home: true, Window: &revier.Realization{
			Launch: []string{"x"}, Match: revier.Match{Title: "("},
			Place: "10 20",
		}},
	}}
	err := config.Validate(p)
	if err == nil || !strings.Contains(err.Error(), "four tokens") {
		t.Errorf("Validate = %v, want the placement refused", err)
	}
}

func TestLoadProjectRefusesAShortPlacementBesideABadMatch(t *testing.T) {
	body := strings.Replace(valid, `match = { class = "^code$" }`, `match = { class = "^code$", title = "(" }`+"\n  place = \"10 20\"", 1)
	p := config.LoadProject(write(t, t.TempDir(), "revier.toml", body), config.Inherited{})
	if err := refusalOf(p, "editor"); err == nil || !strings.Contains(err.Error(), "four tokens") {
		t.Errorf("target editor: err = %v, want the placement refused", err)
	}
}

func TestValidateAcceptsAFullPlacement(t *testing.T) {
	p := revier.Project{Name: "p", Path: "/p", Targets: []revier.Target{
		{Name: "home", Home: true, Runtime: &revier.Realization{
			Name: "x", Launch: []string{"x"}, Match: revier.Match{Title: "^x$"},
			Place: "right top 75% 100%",
		}},
	}}
	if err := config.Validate(p); err != nil {
		t.Fatalf("Validate: %v", err)
	}
}

// The chord that opens revier has a default, so `revier setup status` reports
// the key on a machine with no config.toml at all.
func TestTriggerKeyDefaults(t *testing.T) {
	cfg, _, err := config.Load(t.TempDir())
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	got, err := cfg.TriggerKey()
	if err != nil {
		t.Fatalf("TriggerKey: %v", err)
	}
	if got != "alt+space" {
		t.Errorf("trigger key = %q, want alt+space", got)
	}
}

// Whatever spelling the file uses, the resolved chord is the canonical one:
// comparing it with what GNOME reports is the whole point of resolving it.
func TestTriggerKeyIsCanonical(t *testing.T) {
	for _, in := range []string{"ctrl-shift-space", "<Shift><Control>space", "ctrl+shift+space"} {
		root := t.TempDir()
		write(t, root, "config.toml", "[ui]\ntrigger_key = \""+in+"\"\n")
		cfg, _, err := config.Load(root)
		if err != nil {
			t.Fatalf("Load(%q): %v", in, err)
		}
		got, err := cfg.TriggerKey()
		if err != nil {
			t.Fatalf("TriggerKey(%q): %v", in, err)
		}
		if got != "ctrl+shift+space" {
			t.Errorf("trigger_key %q resolved to %q", in, got)
		}
	}
}

// A target key that cannot be read must be refused, not dropped. Dropped, the
// target loses its desktop chord and its row in `revier setup status`, which is
// the one place a user would look to find out what happened to it.
func TestValidateRejectsATargetKeyItCannotRead(t *testing.T) {
	p := revier.Project{Name: "p", Path: "/p", Targets: []revier.Target{
		{Name: "home", Home: true, Key: "<Nonsense>u", Runtime: &revier.Realization{
			Name: "x", Launch: []string{"x"}, Match: revier.Match{Title: "^x$"},
		}},
	}}
	err := config.Validate(p)
	if err == nil {
		t.Fatal("Validate accepted a key it cannot read")
	}
	for _, want := range []string{"home", "Nonsense"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error = %q, want it to name %q", err, want)
		}
	}
}

// A keyed target may not be named popup: that row is the trigger key's
// (core.ValidateKeyTarget).
func TestValidateRejectsAKeyedTargetNamedPopup(t *testing.T) {
	p := revier.Project{Name: "p", Path: "/p", Targets: []revier.Target{
		{Name: "home", Home: true, Runtime: &revier.Realization{
			Launch: []string{"x"}, Match: revier.Match{Title: "^x$"},
		}},
		{Name: "popup", Key: "ctrl-shift-p", Window: &revier.Realization{
			Launch: []string{"y"}, Match: revier.Match{Class: "^y$"},
		}},
	}}
	err := config.Validate(p)
	if err == nil || !strings.Contains(err.Error(), `"popup"`) {
		t.Errorf("err = %v, want the keyed target popup refused by name", err)
	}
}

// Without a key the name reaches no desktop, so it is not restricted.
func TestATargetWithNoKeyMayBeCalledPopup(t *testing.T) {
	p := revier.Project{Name: "p", Path: "/p", Targets: []revier.Target{
		{Name: "popup", Home: true, Runtime: &revier.Realization{
			Name: "x", Launch: []string{"x"}, Match: revier.Match{Title: "^x$"},
		}},
	}}
	if err := config.Validate(p); err != nil {
		t.Errorf("Validate: %v", err)
	}
}

// Two spellings of one key are one key. Compared as text they are two, and the
// second silently takes the chord from the first at the desktop.
func TestTwoSpellingsOfOneKeyAreADuplicate(t *testing.T) {
	p := revier.Project{Name: "p", Path: "/p", Targets: []revier.Target{
		{Name: "home", Home: true, Key: "ctrl-o", Runtime: &revier.Realization{
			Name: "x", Launch: []string{"x"}, Match: revier.Match{Title: "^x$"},
		}},
		{Name: "editor", Key: "<Control>O", Window: &revier.Realization{
			Launch: []string{"code"}, Match: revier.Match{Class: "^code$"},
		}},
	}}
	err := config.Validate(p)
	if err == nil {
		t.Fatal("Validate accepted two spellings of one key")
	}
	// Both spellings are named, because that is what the reader has to find
	// in the file.
	for _, want := range []string{"ctrl-o", "<Control>O", "ctrl+o"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error = %q, want it to name %q", err, want)
		}
	}
}

// A key that does not parse is named in Problems at load, with the value, and
// stays as written: the keys commands refuse it rather than bind the default
// in place of the key the user chose, and nothing else is refused for it
// (decisions/0085). Reported at a keypress instead, it would look like a
// broken keyboard.
func TestLoadNamesAnUnreadableTriggerKeyAndKeepsIt(t *testing.T) {
	root := projectsRoot(t, "[ui]\ntrigger_key = \"<Nonsense>space\"\n", map[string]string{"demo.toml": valid})

	cfg, projects, err := config.Load(root)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(projects) != 1 {
		t.Errorf("loaded %d projects, want the project set untouched", len(projects))
	}
	if key, err := cfg.TriggerKey(); err == nil {
		t.Errorf("TriggerKey = %q, want the error, not a default", key)
	}
	got := errors.Join(cfg.Problems...)
	for _, want := range []string{"trigger_key", "Nonsense"} {
		if got == nil || !strings.Contains(got.Error(), want) {
			t.Errorf("problems = %v, want them to name %q", got, want)
		}
	}
}

// An action's key is the TUI's alone, so a key the TUI cannot receive, or
// reads as filter text, is refused at load and named, rather than bound to a
// key that does nothing. The action costs itself alone (decisions/0085):
// it stays listed, carrying the reason, and the file is otherwise read.
func TestLoadRefusesAnActionKeyTheTUICannotRun(t *testing.T) {
	for key, want := range map[string]string{
		"y":            "typed text",
		"shift-y":      "typed text",
		"ctrl-shift-y": "reaches a terminal as ctrl+y",
		"super-y":      "never reaches a terminal",
		"<Nonsense>y":  "Nonsense",
		"alt-c":        "one of revier's own keys",
		"ctrl-n":       "one of revier's own keys",
		"End":          "one of revier's own keys",
		"page_down":    "one of revier's own keys",
		"alt-l":        "one of revier's own keys",
	} {
		root := t.TempDir()
		write(t, root, "config.toml", "[[action]]\nkey = \""+key+"\"\nname = \"sync\"\nrun = [\"true\"]\n")
		cfg, _, err := config.Load(root)
		if err != nil {
			t.Errorf("key %q: Load = %v, want the action refused alone", key, err)
			continue
		}
		if len(cfg.Actions) != 1 || cfg.Actions[0].Refused == nil || len(cfg.Problems) != 1 {
			t.Errorf("key %q: actions = %+v, problems = %v, want the one action listed and refused", key, cfg.Actions, cfg.Problems)
			continue
		}
		for _, w := range []string{`action "sync"`, want} {
			if err := cfg.Actions[0].Refused; !strings.Contains(err.Error(), w) {
				t.Errorf("key %q: refused = %q, want it to say %q", key, err, w)
			}
		}
	}
}

// A key the TUI cannot read costs the action that key alone: it is named, and
// `revier run` still runs the action. A key the TUI reads costs nothing.
func TestLoadNamesAnActionKeyTheTUICannotRead(t *testing.T) {
	for key, read := range map[string]bool{"XF86Tools": false, "pause": true, "f21": true, "mediaplay": true} {
		root := t.TempDir()
		write(t, root, "config.toml", "[[action]]\nkey = \""+key+"\"\nname = \"sync\"\nrun = [\"true\"]\n")
		cfg, _, err := config.Load(root)
		if err != nil || len(cfg.Actions) != 1 || cfg.Actions[0].Refused != nil {
			t.Errorf("key %q: Load = %+v, %v; want the action, not refused", key, cfg.Actions, err)
			continue
		}
		if cfg.Actions[0].Bound() != read || (len(cfg.Problems) == 0) != read {
			t.Errorf("key %q: bound = %v, problems = %v; want it read: %v", key, cfg.Actions[0].Bound(), cfg.Problems, read)
		}
	}
}

// An action with nothing to run is refused at load, not at the keypress.
func TestLoadRefusesAnActionThatRunsNothing(t *testing.T) {
	root := t.TempDir()
	write(t, root, "config.toml", "[[action]]\nkey = \"ctrl-y\"\nname = \"sync\"\n")
	cfg, _, err := config.Load(root)
	if err != nil {
		t.Fatalf("Load = %v, want the action refused alone", err)
	}
	if err := cfg.Actions[0].Refused; err == nil || !strings.Contains(err.Error(), `action "sync" runs nothing`) {
		t.Errorf("refused = %v, want the empty action named", err)
	}
}

// A mistake in one action costs that action and nothing else: the sound
// action beside it is not refused, and every project still loads.
func TestABrokenActionCostsOnlyItself(t *testing.T) {
	root := projectsRoot(t, "[[action]]\nkey = \"y\"\nname = \"bad\"\nrun = [\"true\"]\n\n[[action]]\nkey = \"ctrl-y\"\nname = \"sync\"\nrun = [\"true\"]\n", map[string]string{"revier.toml": valid})
	cfg, projects, err := config.Load(root)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(projects) != 1 || projects[0].Invalid != nil {
		t.Errorf("projects = %+v, want the one project loaded whole", projects)
	}
	if cfg.Actions[0].Refused == nil || cfg.Actions[1].Refused != nil {
		t.Errorf("actions = %+v, want only the first refused", cfg.Actions)
	}
}

// A relative path names a different directory for every working directory
// revier runs in: the clone, `mise trust` and the lookup from the working
// directory would each act on another one. A link's path is the host's, kept
// as written, and is not refused here.
func TestLoadProjectRefusesARelativePath(t *testing.T) {
	dir := t.TempDir()
	body := strings.Replace(valid, `path = "/home/user/dev/github/revier"`, `path = "src/rel"`, 1)
	p := config.LoadProject(write(t, dir, "revier.toml", body), config.Inherited{})
	if p.Invalid == nil || !strings.Contains(p.Invalid.Error(), `path "src/rel" is not absolute`) {
		t.Errorf("Invalid = %v, want the relative path refused", p.Invalid)
	}

	far := config.LoadProject(write(t, dir, "far.toml", "path = \"dev/far\"\n"+link), config.Inherited{})
	if far.Invalid != nil {
		t.Errorf("link Invalid = %v, want a link's path kept as written", far.Invalid)
	}
}

// A file named by hand is held to the naming rule `revier new` and a rename
// apply: the project loads, listed with the reason, and nothing opens it.
func TestLoadProjectRefusesANameWithWhitespace(t *testing.T) {
	p := config.LoadProject(write(t, t.TempDir(), "my proj.toml", valid), config.Inherited{})
	if p.Invalid == nil || !strings.Contains(p.Invalid.Error(), "contains whitespace") {
		t.Errorf("Invalid = %v, want the name refused", p.Invalid)
	}
}

// place takes templates, so its four tokens are counted in what it renders
// to: a var that holds the whole geometry loads, and a var that adds a token
// costs its target before the window host refuses it after the window opened.
func TestLoadProjectCountsPlaceTokensAsRendered(t *testing.T) {
	withPlace := func(vars, place string) string {
		body := strings.Replace(valid, `url = "https://example.invalid/pulls"`, vars, 1)
		return strings.Replace(body, `match = { class = "^code$" }`, `match = { class = "^code$" }`+"\n  place = \""+place+"\"", 1)
	}
	cases := []struct {
		name, vars, place string
		refused           bool
	}{
		{"var holds four tokens", `geom = "right top 50% 100%"`, "{{.Vars.geom}}", false},
		{"name renders to one token", `url = "u"`, "{{ .Name }} top 50% 100%", false},
		{"var adds a token", `x = "left top"`, "{{.Vars.x}} top 50% 100%", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := config.LoadProject(write(t, t.TempDir(), "revier.toml", withPlace(tc.vars, tc.place)), config.Inherited{})
			if p.Invalid != nil {
				t.Fatalf("Invalid = %v, want the project to load", p.Invalid)
			}
			for i, target := range p.Targets {
				err := p.TargetErr(i)
				want := tc.refused && target.Name == "editor"
				if want && (err == nil || !strings.Contains(err.Error(), "four tokens")) {
					t.Errorf("target %q: err = %v, want the placement refused", target.Name, err)
				}
				if !want && err != nil {
					t.Errorf("target %q: err = %v, want it loaded", target.Name, err)
				}
			}
		})
	}
}
