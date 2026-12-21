package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/pkg/revier"
)

// A message of several lines carries its label on the first line only: the
// column says what the problem is about, and the lines under it continue it.
func TestAContinuationLineHasNoLabel(t *testing.T) {
	var out strings.Builder
	problemLine(&out, `target "editor"`, "", "the first line\nthe second line")
	if want := "  target \"editor\"\tthe first line\n  \tthe second line\n"; out.String() != want {
		t.Errorf("problemLine wrote %q, want %q", out.String(), want)
	}
}

// soundAt is the sound project at path, so two fixtures that are not meant to
// name one directory do not draw the warning for it.
func soundAt(path string) string {
	return strings.Replace(sound, `path = "/tmp/sound"`, `path = "`+path+`"`, 1)
}

// doctor reports each problem under the file that holds it, and ends non-zero
// so a script can act on it. It is the one place the reasons are read in full:
// no other command refuses to run over them (decisions/0085).
func TestDoctorReportsEachProblemUnderItsFile(t *testing.T) {
	// Each project has a directory of its own, so no warning is mixed in
	// with the problems.
	configRoot(t, "", map[string]string{
		"sound.toml":    sound,
		"nohome.toml":   strings.Replace(soundAt("/tmp/nohome"), "home = true\n", "", 1),
		"bad.toml":      "path = \"/p\"\nthis is not toml\n",
		"template.toml": strings.Replace(soundAt("/tmp/template"), `launch = ["sh"]`, `launch = ["sh", "{{.Path)}}"]`, 1),
	})

	var out strings.Builder
	err := cmdDoctor(&out, nil)
	if err != (problemsFound{files: 3}) {
		t.Fatalf("err = %v, want the silent non-zero end for 3 files", err)
	}
	got := out.String()

	for _, want := range []string{
		"nohome.toml",
		"no target is marked home",
		"fix: mark the workspace target `home = true`",
		"bad.toml",
		"line 2",
		"fix: the file is not valid TOML",
		"template.toml",
		"fix: fix the template",
		"4 projects, 3 files with problems",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("report should contain %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "sound.toml") {
		t.Errorf("a project that loaded whole should not be reported:\n%s", got)
	}
	// A template that does not parse says "unexpected", which is not the
	// decoder's "expected": the advice names the template, not the TOML.
	if strings.Count(got, "not valid TOML") != 1 {
		t.Errorf("the TOML advice should be given once, for bad.toml alone:\n%s", got)
	}
}

// With nothing wrong, doctor ends clean, so it can gate a script.
func TestDoctorEndsCleanWhenEverythingLoads(t *testing.T) {
	configRoot(t, "", map[string]string{"sound.toml": sound})

	var out strings.Builder
	if err := cmdDoctor(&out, nil); err != nil {
		t.Fatalf("cmdDoctor: %v", err)
	}
	if !strings.Contains(out.String(), "1 project, 0 files with problems") {
		t.Errorf("report = %q", out.String())
	}
}

// A link to this machine is left out of every load, and doctor says how many
// it left and which files: a missing project is otherwise hard to explain. It
// is no problem, since the link is right on the other machine.
func TestDoctorNamesTheLinksToThisMachineItSkipped(t *testing.T) {
	machine, err := os.Hostname()
	if err != nil {
		t.Skip("no hostname:", err)
	}
	t.Setenv("REVIER_SSH_CONFIG", filepath.Join(t.TempDir(), "none"))
	root := configRoot(t, "", map[string]string{"sound.toml": sound, "self.toml": "[remote]\nhost = \"" + machine + "\"\n"})

	var out strings.Builder
	if err := cmdDoctor(&out, nil); err != nil {
		t.Fatalf("cmdDoctor: %v", err)
	}
	self := filepath.Join(root, "projects", "self.toml")
	for _, want := range []string{"1 project, 0 files with problems", "skipped 1 link to this machine:\n  " + self + "\n"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("report should contain %q:\n%s", want, out.String())
		}
	}
}

// A link to a machine the remote screen does not list still works, so it is
// no problem; doctor names it, and not a link to a machine on the list.
func TestDoctorNamesTheLinksToAMachineNotOnTheList(t *testing.T) {
	t.Setenv("REVIER_SSH_CONFIG", filepath.Join(t.TempDir(), "none"))
	root := configRoot(t, "", map[string]string{
		"far.toml":  "[remote]\nhost = \"farbox\"\nproject = \"far\"\n",
		"near.toml": "[remote]\nhost = \"buildbox\"\nproject = \"near\"\n",
	})
	if err := config.AddMachine(root, "buildbox"); err != nil {
		t.Fatal(err)
	}

	var out strings.Builder
	if err := cmdDoctor(&out, nil); err != nil {
		t.Fatalf("cmdDoctor: %v", err)
	}
	far := filepath.Join(root, "projects", "far.toml")
	if want := "1 link to a machine not on the remote screen (a link works without it):\n  " + far + " (farbox)\n"; !strings.Contains(out.String(), want) {
		t.Errorf("report should contain %q:\n%s", want, out.String())
	}
	if strings.Contains(out.String(), "near.toml") {
		t.Errorf("a link to a machine on the list should not be named:\n%s", out.String())
	}
}

// A mistake in config.toml is reported under that file, as a project's is
// under its own, and costs only what it names: the projects still load.
func TestDoctorReportsConfigProblemsUnderTheirFile(t *testing.T) {
	root := configRoot(t, "", map[string]string{"sound.toml": sound})
	if err := os.WriteFile(config.File(root), []byte("[[action]]\nkey = \"y\"\nname = \"sync\"\nrun = [\"true\"]\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	var out strings.Builder
	if err := cmdDoctor(&out, nil); err != (problemsFound{files: 1}) {
		t.Fatalf("err = %v, want the silent non-zero end for 1 file", err)
	}
	for _, want := range []string{"config.toml", `action "sync"`, "typed text", "1 project, 1 file with problems"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("report should contain %q:\n%s", want, out.String())
		}
	}
}

// A config.toml that still sets [agent_state] source or apps, or a [[probe]]
// table, which releases removed, gets a note that names each key, and no
// problem: whatever the keys say, the file loads whole.
func TestDoctorNotesTheRemovedKeys(t *testing.T) {
	root := configRoot(t, "", map[string]string{"sound.toml": sound})
	removed := "[agent_state]\nsource = \"probe\"\napps = [\"terraform\"]\n\n[[probe]]\nname = \"aider\"\n\n[[probe]]\nname = \"goose\"\nexec = \"goose-probe\"\n"
	if err := os.WriteFile(config.File(root), []byte(removed), 0o644); err != nil {
		t.Fatal(err)
	}

	var out strings.Builder
	if err := cmdDoctor(&out, nil); err != nil {
		t.Fatalf("err = %v, want none: a removed key is no problem", err)
	}
	for _, want := range []string{
		"note: ", "config.toml: agent_state.source was removed", "config.toml: agent_state.apps was removed",
		"config.toml: probe was removed", "0 files with problems",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("report should contain %q:\n%s", want, out.String())
		}
	}
	if n := strings.Count(out.String(), "probe was removed"); n != 1 {
		t.Errorf("report notes probe %d times, want once:\n%s", n, out.String())
	}
}

// A refused [[status]] table is reported under the file that writes it, and
// so is a pane status a project changes that still runs nothing: doctor is
// where both are read (decisions/0085).
func TestDoctorReportsStatusProblemsUnderTheirFile(t *testing.T) {
	root := configRoot(t, "", map[string]string{
		"sound.toml": sound,
		"tables.toml": soundAt("/tmp/tables") + `
[[status]]
at = "rule-left"
run = ["true"]

[[status]]
at = "project-line"
every = "10s"
`,
	})
	twoTables := "[[status]]\nat = \"rule-right\"\nrun = [\"date\"]\n\n[[status]]\nat = \"rule-right\"\nrun = [\"uptime\"]\n"
	if err := os.WriteFile(config.File(root), []byte(twoTables), 0o644); err != nil {
		t.Fatal(err)
	}

	var out strings.Builder
	if err := cmdDoctor(&out, nil); err != (problemsFound{files: 2}) {
		t.Fatalf("err = %v, want the silent non-zero end for 2 files", err)
	}
	got := out.String()

	// config.toml is reported first, so the report splits at the project's
	// heading into what each file holds.
	ofConfig, ofProject, ok := strings.Cut(got, filepath.Join(root, "projects", "tables.toml"))
	if !ok {
		t.Fatalf("report should name tables.toml:\n%s", got)
	}
	for _, want := range []string{
		"config.toml",
		`status "rule-right"`,
		"two tables stand at this place",
		"fix: delete one of the two tables",
	} {
		if !strings.Contains(ofConfig, want) {
			t.Errorf("config.toml's report should contain %q:\n%s", want, got)
		}
	}
	for _, want := range []string{
		`status "rule-left"`,
		"only config.toml declares it",
		`status "project-line"`,
		"runs nothing",
	} {
		if !strings.Contains(ofProject, want) {
			t.Errorf("tables.toml's report should contain %q:\n%s", want, got)
		}
	}
	if !strings.Contains(got, "2 projects, 2 files with problems") {
		t.Errorf("report should count config.toml and tables.toml alone:\n%s", got)
	}
}

// A refused [[agent]] table, or a key in a project file, is reported under
// the file that writes it.
func TestDoctorReportsAgentProblemsUnderTheirFile(t *testing.T) {
	configRoot(t, "", map[string]string{"agents.toml": sound + `
[[agent]]
name = "dtop"
command = ["dtop"]
key = "ctrl+shift+d"
`})
	var out strings.Builder
	if err := cmdDoctor(&out, nil); err != (problemsFound{files: 1}) {
		t.Fatalf("err = %v, want the silent non-zero end for 1 file", err)
	}
	for _, want := range []string{"agents.toml", `agent "dtop"`, "config.toml alone"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("report should contain %q:\n%s", want, out.String())
		}
	}
}

// With outside "agent", a key whose agent reads a project template fails at
// every press outside a workspace, and kitty's own new tab hides it, so
// doctor names the key; with outside "tab" no key runs an agent there.
func TestDoctorReportsAKeyWhoseAgentCannotRunOutsideAWorkspace(t *testing.T) {
	agents := `
[[agent]]
name = "claude"
command = ["claude", "{{.Path}}"]
[[agent]]
name = "dtop"
command = ["dtop"]
key = "ctrl+shift+d"
[[agent]]
name = "review"
command = ["review", "{{.Name}}"]
key = "ctrl+shift+y"
`
	root := configRoot(t, "", map[string]string{"sound.toml": sound})
	write := func(outside string) {
		t.Helper()
		if err := os.WriteFile(config.File(root), []byte("[terminal]\noutside = \""+outside+"\"\n"+agents), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	write("agent")
	var out strings.Builder
	if err := cmdDoctor(&out, nil); err != (problemsFound{files: 1}) {
		t.Fatalf("err = %v, want the silent non-zero end for 1 file", err)
	}
	report := out.String()
	for _, want := range []string{"config.toml", "terminal.agent_key", `agent "claude": command`, `agent "review"`, "reads a project template", "fix: drop the template"} {
		if !strings.Contains(report, want) {
			t.Errorf("report should contain %q:\n%s", want, report)
		}
	}
	if strings.Contains(report, `agent "dtop"`) {
		t.Errorf("report names dtop, whose command reads no template:\n%s", report)
	}

	write("tab")
	out.Reset()
	if err := cmdDoctor(&out, nil); err != nil {
		t.Errorf("outside tab: err = %v, want a clean report:\n%s", err, out.String())
	}
}

// A key `revier setup install` refuses, because the desktop holds its chord, is
// never pressed in the terminal, so doctor does not report its agent.
func TestDoctorLeavesOutAKeyTermInstallRefuses(t *testing.T) {
	configRoot(t, `
[ui]
trigger_key = "ctrl+alt+r"
[terminal]
agent_key = ""
outside = "agent"
[[agent]]
name = "review"
command = ["review", "{{.Name}}"]
key = "ctrl+alt+r"
`, map[string]string{"sound.toml": sound})
	var out strings.Builder
	if err := cmdDoctor(&out, nil); err != nil {
		t.Errorf("err = %v, want a clean report:\n%s", err, out.String())
	}
}

// A link declares its realization under [target.remote], so a link target
// with none is never told to add the local table a line above told it to
// move, and a local target keeps the local advice.
func TestDoctorAdvisesALinkTargetTheRemoteTable(t *testing.T) {
	t.Setenv("REVIER_SSH_CONFIG", filepath.Join(t.TempDir(), "none"))
	root := configRoot(t, "", map[string]string{
		"far.toml":  "path = \"/x\"\n[remote]\nhost = \"buildbox\"\n\n[[target]]\nname = \"ed\"\n  [target.window]\n  launch = [\"code\"]\n  match = { class = \"^code$\" }\n",
		"near.toml": sound + "\n[[target]]\nname = \"ed\"\n",
	})

	var out strings.Builder
	if err := cmdDoctor(&out, nil); err != (problemsFound{files: 2}) {
		t.Fatalf("err = %v, want two files with problems", err)
	}
	ofFar, ofNear, ok := strings.Cut(out.String(), filepath.Join(root, "projects", "near.toml"))
	if !ok {
		t.Fatalf("report should name near.toml:\n%s", out.String())
	}
	if !strings.Contains(ofFar, "fix: give the target a `[target.remote.window]` or `[target.remote.runtime]` table") {
		t.Errorf("far.toml should be advised on the remote tables:\n%s", out.String())
	}
	if strings.Contains(ofFar, "`[target.window]`") {
		t.Errorf("far.toml should never be advised a local table:\n%s", out.String())
	}
	if !strings.Contains(ofNear, "fix: give the target a `[target.window]` or `[target.runtime]` table") {
		t.Errorf("near.toml should keep the local advice:\n%s", out.String())
	}
}

// An unknown name in [hosts] stops every command that lists or opens, so
// doctor reports it, in any position: after a host that works and after
// none too, where host selection never reaches it.
func TestDoctorReportsAnUnknownHostName(t *testing.T) {
	configRoot(t, "[hosts]\nruntime = [\"none\", \"ghostty\", \"herdr\", \"tmux\"]\nview = [\"none\", \"ghostty\"]\nwindow = [\"sway\"]\n", map[string]string{"sound.toml": sound})

	var out strings.Builder
	if err := cmdDoctor(&out, nil); !errors.As(err, new(problemsFound)) {
		t.Fatalf("err = %v, want the silent non-zero end", err)
	}
	for _, want := range []string{
		`hosts.runtime unknown host "ghostty"; known: hc, kitty, none`,
		`hosts.runtime the herdr runtime was removed; use hc or kitty`,
		`hosts.runtime the tmux runtime was removed; use hc or kitty`,
		`hosts.view    unknown host "ghostty"; known: kitty, none`,
		`hosts.window  unknown host "sway"; known: gnome, none`,
		"1 project, 1 file with problems",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("report should contain %q:\n%s", want, out.String())
		}
	}
}

// A value of the wrong type is valid TOML, so its advice is about the type,
// and only a syntax error is told the file is not valid TOML.
func TestDoctorTellsATypeMismatchFromASyntaxError(t *testing.T) {
	root := configRoot(t, "", map[string]string{"typed.toml": "path = 5\n", "syntax.toml": "path = \n"})

	var out strings.Builder
	if err := cmdDoctor(&out, nil); !errors.As(err, new(problemsFound)) {
		t.Fatalf("err = %v, want the silent non-zero end", err)
	}
	ofSyntax, ofTyped, ok := strings.Cut(out.String(), filepath.Join(root, "projects", "typed.toml"))
	if !ok {
		t.Fatalf("report should name typed.toml:\n%s", out.String())
	}
	if !strings.Contains(ofTyped, "fix: give the key a value of the type the message names") || strings.Contains(ofTyped, "not valid TOML") {
		t.Errorf("typed.toml should be advised on the type alone:\n%s", out.String())
	}
	if !strings.Contains(ofSyntax, "fix: the file is not valid TOML") {
		t.Errorf("syntax.toml should keep the TOML advice:\n%s", out.String())
	}
}

// A project name that is refused is fixed by a rename, and the fix names the
// project so that it copies into a shell as one word.
func TestDoctorAdvisesARenameForARefusedName(t *testing.T) {
	configRoot(t, "", map[string]string{
		"a:b.toml":        soundAt("/tmp/ab"),
		"with space.toml": soundAt("/tmp/withspace"),
		"-x y.toml":       soundAt("/tmp/xy"),
		"a\x1bb.toml":     soundAt("/tmp/escape"),
	})

	var out strings.Builder
	if err := cmdDoctor(&out, nil); err != (problemsFound{files: 4}) {
		t.Fatalf("err = %v, want four files with problems", err)
	}
	if n := strings.Count(out.String(), "fix: rename"); n != 3 {
		t.Errorf("%d rename fixes, want 3: a name with a control character gets none:\n%s", n, out.String())
	}
	lines := strings.Split(out.String(), "\n")
	for problem, fix := range map[string]string{
		`project name "a:b" contains ":"`:                                      "fix: rename the project: revier rename a:b <new name>",
		`project name "with space" contains whitespace or a control character`: "fix: rename the project: revier rename 'with space' <new name>",
		`project name "-x y" contains whitespace or a control character`:       "fix: rename the project: revier rename -- '-x y' <new name>",
	} {
		i := slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, problem) })
		if i < 0 || i+1 == len(lines) || strings.TrimSpace(lines[i+1]) != fix {
			t.Errorf("report should carry %q under %q:\n%s", fix, problem, out.String())
		}
	}
}

// A refusal names what it is about with a colon after the name or without
// one. Either way the column is the name, and the message prints once.
func TestDoctorColumnsARefusalWithNoColonByItsName(t *testing.T) {
	configRoot(t, "[[action]]\nkey = \"ctrl-y\"\nname = \"c\"\n", map[string]string{"sound.toml": sound})

	var out strings.Builder
	if err := cmdDoctor(&out, nil); !errors.As(err, new(problemsFound)) {
		t.Fatalf("err = %v, want the silent non-zero end", err)
	}
	if want := "  action \"c\" runs nothing\n"; !strings.Contains(out.String(), want) {
		t.Errorf("report should contain %q:\n%s", want, out.String())
	}
	if n := strings.Count(out.String(), "runs nothing"); n != 1 {
		t.Errorf("the refusal is printed %d times, want once:\n%s", n, out.String())
	}
}

// Two local project files whose paths resolve to one directory, through a
// tilde, a trailing slash or a symbolic link, split one checkout's work across
// two project names. Each file loads whole, so doctor warns and ends clean.
func TestDoctorWarnsWhenLocalProjectsShareADirectory(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := filepath.Join(home, "dev", "app")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(home, "app")
	if err := os.Symlink(dir, alias); err != nil {
		t.Fatal(err)
	}
	lib := filepath.Join(home, "dev", "lib")
	if err := os.Mkdir(lib, 0o755); err != nil {
		t.Fatal(err)
	}
	root := configRoot(t, "", map[string]string{
		"app.toml":     soundAt(dir),
		"tilde.toml":   soundAt("~/dev/app/"),
		"alias.toml":   soundAt(alias),
		"missing.toml": soundAt(home + "/gone/../missing"),
		"again.toml":   soundAt(home + "/missing/"),
		"other.toml":   soundAt(filepath.Join(home, "other")),
		"lib.toml":     soundAt(lib),
		// The kernel reads the .. after the link: this is dev/lib.
		"up.toml": soundAt(alias + "/../lib"),
	})
	// doctor prints the directory with every link resolved, and the
	// temporary directory can sit under one.
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	projects := filepath.Join(root, "projects")

	var out strings.Builder
	if err := cmdDoctor(&out, nil); err != nil {
		t.Fatalf("cmdDoctor: %v, want a clean end: a warning is not a problem", err)
	}
	want := "warning: 3 project files name one directory, " + real + "; keep one file, delete the others:\n" +
		"  " + filepath.Join(projects, "alias.toml") + "\n" +
		"  " + filepath.Join(projects, "app.toml") + "\n" +
		"  " + filepath.Join(projects, "tilde.toml") + "\n"
	if !strings.Contains(out.String(), want) {
		t.Errorf("report should contain %q:\n%s", want, out.String())
	}
	missing := "warning: 2 project files name one directory, " + filepath.Join(home, "missing") + "; keep one file, delete the others:\n" +
		"  " + filepath.Join(projects, "again.toml") + "\n" +
		"  " + filepath.Join(projects, "missing.toml") + "\n"
	if !strings.Contains(out.String(), missing) {
		t.Errorf("paths that do not exist are compared cleaned; report should contain %q:\n%s", missing, out.String())
	}
	up := "warning: 2 project files name one directory, " + filepath.Join(filepath.Dir(real), "lib") + "; keep one file, delete the others:\n" +
		"  " + filepath.Join(projects, "lib.toml") + "\n" +
		"  " + filepath.Join(projects, "up.toml") + "\n"
	if !strings.Contains(out.String(), up) {
		t.Errorf("a .. after a link is read as the kernel reads it; report should contain %q:\n%s", up, out.String())
	}
	if !strings.Contains(out.String(), "8 projects, 0 files with problems") {
		t.Errorf("every file should load whole:\n%s", out.String())
	}
	if n := strings.Count(out.String(), "warning:"); n != 3 {
		t.Errorf("%d warnings, want 3: other.toml matches no other file:\n%s", n, out.String())
	}
}

// Two links that name one project on one host are one remote checkout under
// two names. A local project with the same path text as a link is normal: the
// link's path is the one on its host.
func TestDoctorWarnsWhenLinksShareARemoteProject(t *testing.T) {
	t.Setenv("REVIER_SSH_CONFIG", filepath.Join(t.TempDir(), "none"))
	root := configRoot(t, "", map[string]string{
		"far.toml":       "path = \"/tmp/sound\"\n[remote]\nhost = \"farbox\"\nproject = \"far\"\n",
		"alias.toml":     "[remote]\nhost = \"farbox\"\nproject = \"far\"\n",
		"elsewhere.toml": "[remote]\nhost = \"nearbox\"\nproject = \"far\"\n",
		"sound.toml":     sound,
	})
	projects := filepath.Join(root, "projects")

	var out strings.Builder
	if err := cmdDoctor(&out, nil); err != nil {
		t.Fatalf("cmdDoctor: %v, want a clean end: a warning is not a problem", err)
	}
	want := "warning: 2 project files name one project, far on farbox; keep one file, delete the others:\n" +
		"  " + filepath.Join(projects, "alias.toml") + "\n" +
		"  " + filepath.Join(projects, "far.toml") + "\n"
	if !strings.Contains(out.String(), want) {
		t.Errorf("report should contain %q:\n%s", want, out.String())
	}
	if n := strings.Count(out.String(), "warning:"); n != 1 {
		t.Errorf("%d warnings, want 1: only the two links to far on farbox:\n%s", n, out.String())
	}
}

// Under hc, which draws nothing, doctor says which view shows it on this
// machine: kitty where kitty and a display are, none where they are not, as
// over ssh. The kitty and hc on PATH are never run.
func TestDoctorSaysWhichViewShowsHc(t *testing.T) {
	t.Setenv("HC_SOCKET", filepath.Join(t.TempDir(), "s.sock"))
	for _, c := range []struct {
		display bool
		want    string
	}{
		{true, "runtime hc is shown by the kitty view"},
		{false, "runtime hc is shown by no view"},
	} {
		kittyOnPath(t, c.display)
		if err := os.WriteFile(filepath.Join(os.Getenv("PATH"), "herdr-core"), []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		configRoot(t, "[hosts]\nruntime = [\"hc\"]\nwindow = [\"none\"]\n", map[string]string{"sound.toml": sound})
		var out strings.Builder
		if err := cmdDoctor(&out, nil); err != nil {
			t.Fatalf("cmdDoctor: %v", err)
		}
		if !strings.Contains(out.String(), c.want) {
			t.Errorf("display %v: report should contain %q:\n%s", c.display, c.want, out.String())
		}
	}
}

// A kitty user's runtime is its own view, and doctor says nothing of it.
func TestDoctorSaysNothingOfARuntimeThatIsItsOwnView(t *testing.T) {
	kittyOnPath(t, true)
	configRoot(t, "[hosts]\nruntime = [\"kitty\"]\nwindow = [\"none\"]\n", map[string]string{"sound.toml": sound})
	var out strings.Builder
	if err := cmdDoctor(&out, nil); err != nil {
		t.Fatalf("cmdDoctor: %v", err)
	}
	if strings.Contains(out.String(), "shown by") {
		t.Errorf("report names a view:\n%s", out.String())
	}
}

// A runtime shown by no view gets the hint of `revier open --attach` only
// where it can put a terminal on a workspace: kitty cannot.
func TestDoctorNamesTheAttachOnlyForARuntimeThatAttaches(t *testing.T) {
	const attach = "revier open --attach"
	if line := shownBy(attachingRuntime{FakeRuntime: hosttest.NewRuntime("hc")}, nil); !strings.Contains(line, attach) {
		t.Errorf("hc: %q, want the hint %q", line, attach)
	}
	if line := shownBy(hosttest.NewRuntime("kitty"), nil); line == "" || strings.Contains(line, attach) {
		t.Errorf("kitty: %q, want no view named and no hint %q", line, attach)
	}
}

// A file of the assistant's name replaces the built-in, which alt+a then no
// longer raises. Doctor names it, and the exit status stays what it was.
func TestDoctorNotesAFileThatReplacesTheAssistant(t *testing.T) {
	file := string(config.Assistant) + ".toml"
	configRoot(t, "", map[string]string{"sound.toml": sound, file: soundAt("/tmp/own-assistant")})

	var out strings.Builder
	if err := cmdDoctor(&out, nil); err != nil {
		t.Fatalf("err = %v, want no problem", err)
	}
	if !strings.Contains(out.String(), file+" replaces the built-in config assistant") {
		t.Errorf("report should name the file:\n%s", out.String())
	}

	configRoot(t, "", map[string]string{"sound.toml": sound})
	out.Reset()
	if err := cmdDoctor(&out, nil); err != nil {
		t.Fatalf("err = %v, want no problem", err)
	}
	if strings.Contains(out.String(), "built-in") {
		t.Errorf("no such file, so no note:\n%s", out.String())
	}
}

// withPanel makes doctor read panel as this machine's top-bar button.
func withPanel(t *testing.T, panel revier.ShellPanel) {
	t.Helper()
	previous := doctorPanel
	doctorPanel = func(context.Context) revier.ShellPanel { return panel }
	t.Cleanup(func() { doctorPanel = previous })
}

// doctor names a top-bar button that is installed and does not show as
// written, and says nothing of one that is not installed, runs as written or
// that the user switched off. It advises no install that would refuse the
// shell. None of it is a problem: the exit status stays clean.
func TestDoctorNotesTheTopBarButton(t *testing.T) {
	for _, tc := range []struct {
		name  string
		panel hosttest.FakeShellPanel
		want  []string
	}{
		{"not installed", hosttest.FakeShellPanel{}, nil},
		{"running", hosttest.FakeShellPanel{Files: hosttest.PanelFilesCurrent, Enabled: true, Loaded: revier.ShellPanelActive}, nil},
		{"stale files", hosttest.FakeShellPanel{Files: hosttest.PanelFilesOld, Enabled: true, Loaded: revier.ShellPanelActive},
			[]string{"top-bar button: not as this revier installs it; run revier setup install"}},
		{"not read yet", hosttest.FakeShellPanel{Files: hosttest.PanelFilesCurrent, Enabled: true},
			[]string{"top-bar button: shows from the next login"}},
		{"an older copy running", hosttest.FakeShellPanel{Files: hosttest.PanelFilesCurrent, Enabled: true, Loaded: revier.ShellPanelActive, LoadedOld: true},
			[]string{"top-bar button: the shell read an older copy; log out and in to run this one"}},
		{"an error", hosttest.FakeShellPanel{Files: hosttest.PanelFilesCurrent, Enabled: true, Loaded: "error"},
			[]string{"top-bar button: the shell says the extension is error"}},
		{"user extensions off", hosttest.FakeShellPanel{Files: hosttest.PanelFilesCurrent, Enabled: true, Loaded: revier.ShellPanelActive, UserExtensionsOff: true},
			[]string{"top-bar button: the shell's settings switch off every extension of yours, so it does not show"}},
		{"stale under user extensions off", hosttest.FakeShellPanel{Files: hosttest.PanelFilesOld, Enabled: true, UserExtensionsOff: true},
			[]string{"top-bar button: the shell's settings switch off every extension of yours, so it does not show"}},
		{"switched off by the user", hosttest.FakeShellPanel{Files: hosttest.PanelFilesCurrent, Enabled: true, Disabled: true, Loaded: "inactive"}, nil},
		{"unreadable", hosttest.FakeShellPanel{Files: hosttest.PanelFilesOld, ReadErr: errors.New("no bus")}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			configRoot(t, "", map[string]string{"sound.toml": sound})
			panel := tc.panel
			withPanel(t, &panel)
			var out strings.Builder
			if err := cmdDoctor(&out, nil); err != nil {
				t.Fatalf("cmdDoctor = %v, want a clean exit:\n%s", err, out.String())
			}
			var got []string
			for line := range strings.Lines(out.String()) {
				if strings.HasPrefix(line, "top-bar button:") {
					got = append(got, strings.TrimSuffix(line, "\n"))
				}
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("notes = %q, want %q", got, tc.want)
			}
		})
	}
}
