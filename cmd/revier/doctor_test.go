package main

import (
	"bufio"
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/hk9890/revier/internal/adapter/hc"
	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/testenv"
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
	err := doctor(t, &out)
	if err != (problemsFound{count: 3}) {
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
	if err := doctor(t, &out); err != nil {
		t.Fatalf("cmdDoctor: %v", err)
	}
	if !strings.Contains(out.String(), "1 project, 0 files with problems") {
		t.Errorf("report = %q", out.String())
	}
}

// A file that was a link is a problem of its own, with what to do about it.
func TestDoctorSaysThatALinkIsGone(t *testing.T) {
	root := configRoot(t, "", map[string]string{
		"sound.toml": sound,
		"far.toml":   "path = \"/srv/far\"\n[remote]\nhost = \"farbox\"\nproject = \"far\"\n",
	})

	var out strings.Builder
	if err := doctor(t, &out); err != (problemsFound{count: 1}) {
		t.Fatalf("err = %v, want one file with problems", err)
	}
	for _, want := range []string{
		filepath.Join(root, "projects", "far.toml") + "\n",
		"links are gone; delete the file, and reach the project on its machine with alt+r or `revier --on farbox`",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("report should contain %q:\n%s", want, out.String())
		}
	}
}

// A mistake in config.toml is reported under that file, as a project's is
// under its own, and costs only what it names: the projects still load.
func TestDoctorReportsConfigProblemsUnderTheirFile(t *testing.T) {
	root := configRoot(t, "", map[string]string{"sound.toml": sound})
	if err := os.WriteFile(config.File(root), []byte("[[machine]]\nhost = \"-x\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	var out strings.Builder
	if err := doctor(t, &out); err != (problemsFound{count: 1}) {
		t.Fatalf("err = %v, want the silent non-zero end for 1 file", err)
	}
	for _, want := range []string{"config.toml", `machine "-x"`, "starts with a dash", "1 project, 1 file with problems"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("report should contain %q:\n%s", want, out.String())
		}
	}
}

// A config.toml that still sets [agent_state] source or apps, or has a [[probe]]
// or an [[action]] table, which releases removed, gets a note that names each
// key, and no problem: whatever the keys say, the file loads whole.
func TestDoctorNotesTheRemovedKeys(t *testing.T) {
	root := configRoot(t, "", map[string]string{"sound.toml": sound})
	removed := "[agent_state]\nsource = \"probe\"\napps = [\"terraform\"]\n\n[[probe]]\nname = \"aider\"\n\n[[probe]]\nname = \"goose\"\nexec = \"goose-probe\"\n\n[[action]]\nkey = \"y\"\nname = \"sync\"\nrun = [\"true\"]\n"
	if err := os.WriteFile(config.File(root), []byte(removed), 0o644); err != nil {
		t.Fatal(err)
	}

	var out strings.Builder
	if err := doctor(t, &out); err != nil {
		t.Fatalf("err = %v, want none: a removed key is no problem", err)
	}
	for _, want := range []string{
		"note: ", "config.toml: agent_state.source was removed", "config.toml: agent_state.apps was removed",
		"config.toml: probe was removed", "config.toml: action was removed", "0 files with problems",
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
	if err := doctor(t, &out); err != (problemsFound{count: 2}) {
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
	if err := doctor(t, &out); err != (problemsFound{count: 1}) {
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
	if err := doctor(t, &out); err != (problemsFound{count: 1}) {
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
	if err := doctor(t, &out); err != nil {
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
	if err := doctor(t, &out); err != nil {
		t.Errorf("err = %v, want a clean report:\n%s", err, out.String())
	}
}

// A named agent's key that config.toml's rules refuse is one problem: the key
// is never written, so what it would do outside a workspace is none.
func TestDoctorReportsARefusedTerminalKeyOnce(t *testing.T) {
	configRoot(t, `
[terminal]
agent_key = ""
outside = "agent"
[[agent]]
name = "review"
command = ["review", "{{.Name}}"]
key = "ctrl+quotedbl"
`, map[string]string{"sound.toml": sound})
	var out strings.Builder
	if err := doctor(t, &out); !errors.As(err, new(problemsFound)) {
		t.Fatalf("err = %v, want the silent non-zero end", err)
	}
	if n := strings.Count(out.String(), `agent "review"`); n != 1 {
		t.Errorf("%d lines name the agent, want one:\n%s", n, out.String())
	}
}

// An unknown name in [hosts] stops every command that lists or opens, so
// doctor reports it, in any position: after a host that works and after
// none too, where host selection never reaches it.
func TestDoctorReportsAnUnknownHostName(t *testing.T) {
	configRoot(t, "[hosts]\nview = [\"none\", \"ghostty\"]\nwindow = [\"sway\"]\n", map[string]string{"sound.toml": sound})

	var out strings.Builder
	if err := doctor(t, &out); !errors.As(err, new(problemsFound)) {
		t.Fatalf("err = %v, want the silent non-zero end", err)
	}
	for _, want := range []string{
		`hosts.view   unknown host "ghostty"; known: kitty, none`,
		`hosts.window unknown host "sway"; known: gnome, none`,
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
	if err := doctor(t, &out); !errors.As(err, new(problemsFound)) {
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
	if err := doctor(t, &out); err != (problemsFound{count: 4}) {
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
	configRoot(t, "[[target]]\nname = \"c\"\n\n[[target]]\nname = \"c\"\n", map[string]string{"sound.toml": sound})

	var out strings.Builder
	if err := doctor(t, &out); !errors.As(err, new(problemsFound)) {
		t.Fatalf("err = %v, want the silent non-zero end", err)
	}
	if want := "  target \"c\" declared twice\n"; !strings.Contains(out.String(), want) {
		t.Errorf("report should contain %q:\n%s", want, out.String())
	}
	if n := strings.Count(out.String(), "declared twice"); n != 1 {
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
	if err := doctor(t, &out); err != nil {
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

// hc draws nothing, so doctor says which view shows it on this machine: kitty where kitty and a display are, none where they are not, as
// over ssh. The kitty and hc on PATH are never run.
func TestDoctorSaysWhichViewShowsHc(t *testing.T) {
	for _, c := range []struct {
		display bool
		want    string
	}{
		{true, "runtime hc is shown by the kitty view"},
		{false, "runtime hc is shown by no view: nothing is focused; revier open --attach puts a terminal on a workspace"},
	} {
		kittyOnPath(t, c.display)
		configRoot(t, "[hosts]\nwindow = [\"none\"]\n", map[string]string{"sound.toml": sound})
		var out strings.Builder
		if err := doctor(t, &out); err != nil {
			t.Fatalf("cmdDoctor: %v", err)
		}
		if !strings.Contains(out.String(), c.want) {
			t.Errorf("display %v: report should contain %q:\n%s", c.display, c.want, out.String())
		}
	}
}

// Without an hc that revier can use no workspace opens, so doctor says what is
// wrong with it and the fix, and exits as for any problem, also where every file
// is sound.
func TestDoctorReportsAnHcItCannotUseWithItsFix(t *testing.T) {
	configRoot(t, "[hosts]\nview = [\"none\"]\nwindow = [\"none\"]\n", map[string]string{"sound.toml": sound})
	const get = "\n  fix: install hc " + hc.Version + " from https://github.com/herdrdev/herdr-core"

	testenv.NoTools(t)
	var out strings.Builder
	if err := cmdDoctor(&out, nil); err != (problemsFound{count: 1}) {
		t.Errorf("err = %v, want the silent non-zero end", err)
	}
	want := "no workspace opens: hc is not installed: herdr-core not found on PATH" + get + "\n"
	if !strings.Contains(out.String(), want) || strings.Contains(out.String(), "shown by") {
		t.Errorf("report should contain %q and name no view:\n%s", want, out.String())
	}

	t.Setenv("HC_SOCKET", listen(t, func(conn net.Conn) {
		defer func() { _ = conn.Close() }()
		_, _ = bufio.NewReader(conn).ReadBytes('\n')
		_, _ = conn.Write([]byte(`{"result":{"generation":2,"version":"9.0.0"}}` + "\n"))
	}))
	out.Reset()
	if err := doctor(t, &out); err != (problemsFound{count: 1}) {
		t.Errorf("err = %v, want the silent non-zero end", err)
	}
	want = "no workspace opens: hc 9.0.0 speaks protocol generation 2, and revier speaks 1" + get + ", then run hc server restart\n"
	if !strings.Contains(out.String(), want) {
		t.Errorf("report should contain %q:\n%s", want, out.String())
	}
}

// A line of config.toml that names a runtime changes nothing, so doctor notes
// that it can go and the exit status stays clean.
func TestDoctorNotesTheRuntimeLineThatCanGo(t *testing.T) {
	root := configRoot(t, "[hosts]\nruntime = [\"kitty\"]\nview = [\"none\"]\nwindow = [\"none\"]\n", map[string]string{"sound.toml": sound})
	var out strings.Builder
	if err := doctor(t, &out); err != nil {
		t.Errorf("err = %v, want no problem", err)
	}
	if want := "note: " + config.File(root) + ": hosts.runtime was removed: hc runs every workspace"; !strings.Contains(out.String(), want) {
		t.Errorf("report should contain %q:\n%s", want, out.String())
	}
}

// A file of the assistant's name replaces the built-in, which alt+a then no
// longer raises. Doctor names it, and the exit status stays what it was.
func TestDoctorNotesAFileThatReplacesTheAssistant(t *testing.T) {
	file := string(config.Assistant) + ".toml"
	configRoot(t, "", map[string]string{"sound.toml": sound, file: soundAt("/tmp/own-assistant")})

	var out strings.Builder
	if err := doctor(t, &out); err != nil {
		t.Fatalf("err = %v, want no problem", err)
	}
	if !strings.Contains(out.String(), file+" replaces the built-in config assistant") {
		t.Errorf("report should name the file:\n%s", out.String())
	}

	configRoot(t, "", map[string]string{"sound.toml": sound})
	out.Reset()
	if err := doctor(t, &out); err != nil {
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
			if err := doctor(t, &out); err != nil {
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

// A misspelled key costs its target alone, and the report names the file, the
// target, the key and what to write in its place.
func TestDoctorSaysHowToMendAMisspelledKey(t *testing.T) {
	configRoot(t, "", map[string]string{"web.toml": sound + `
[[target]]
name = "diff"
key = "ctrl-shift-nope"
  [target.command]
  run = ["true"]
`})
	var out strings.Builder
	if err := doctor(t, &out); err != (problemsFound{count: 1}) {
		t.Fatalf("err = %v, want the silent non-zero end for 1 file", err)
	}
	for _, want := range []string{"web.toml", `target "diff" key "ctrl-shift-nope": "nope" is no key name`, "fix: correct the key, such as `ctrl-shift-o`"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("report should contain %q:\n%s", want, out.String())
		}
	}
}

// A key of config.toml that is no key is reported there, once, and not under
// the project files that take it. A key a project file writes, and every other
// reason of the same target, stays under the project file.
func TestDoctorReportsASharedKeyThatIsNoKeyUnderConfigToml(t *testing.T) {
	const (
		run    = "  [target.command]\n  run = [\"true\"]\n"
		web    = "[[target]]\nname = \"web\"\nkey = \"ctrl-shift-entr\"\n"
		good   = "[[target]]\nname = \"web\"\nkey = \"ctrl-shift-i\"\n"
		field  = "[[target]]\nname = \"web\"\n  [target.command]\n  timeout = \"5s\"\n"
		launch = "  [target.window]\n  launch = [\"sh\"]\n"
		docs   = "[[target]]\nname = \"docs\"\nkey = \"ctrl-shift-i\"\n" + run
		vars   = "  [target.command]\n  run = [\"open\", \"{{.Vars.url}}\"]\n"

		typo  = `"entr" is no key name`
		empty = "window realization has an empty match"
		clash = "share key"
		novar = "map has no entry"

		trigger = "[ui]\ntrigger_key = \"ctrl+shift+i\"\n"
		free    = "[[target]]\nname = \"web\"\nkey = \"ctrl-shift-y\"\n"
		taken   = `target "web" and ui.trigger_key share key "ctrl+shift+i"`
	)
	type texts map[string]int // how often a file's report has each text
	for name, tc := range map[string]struct {
		config, alpha, beta string
		want                map[string]texts
	}{
		"no project names the target":     {web + run, "", "", map[string]texts{"config.toml": {typo: 1}}},
		"a project changes another field": {web + run, field, "", map[string]texts{"config.toml": {typo: 1}}},
		"every project changes another field": {web + run, field, field,
			map[string]texts{"config.toml": {typo: 1}}},
		"a project mends the key":     {web + run, good, "", map[string]texts{"config.toml": {typo: 1}}},
		"every project mends the key": {web + run, good, good, nil},
		"a project takes the key off": {web + run, "[[target]]\nname = \"web\"\nkey = \"\"\n", "", map[string]texts{"config.toml": {typo: 1}}},
		"a project writes the same key": {web + run, web, "",
			map[string]texts{"config.toml": {typo: 1}, "alpha.toml": {typo: 1}}},
		"every project writes the same key": {web + run, web, web,
			map[string]texts{"alpha.toml": {typo: 1}, "beta.toml": {typo: 1}}},
		"a project breaks a sound key":   {good + run, web, "", map[string]texts{"alpha.toml": {typo: 1}}},
		"a project's own target":         {"", web + run, "", map[string]texts{"alpha.toml": {typo: 1}}},
		"another problem of config.toml": {"[ui]\ntheme = \"nope\"\n" + web + run, "", "", map[string]texts{"config.toml": {typo: 1, "ui.theme": 1}}},
		"another problem of a project":   {web + run, "[tags]\nn = 1\n", "", map[string]texts{"config.toml": {typo: 1}, "alpha.toml": {typo: 0, `tag "n"`: 1}}},
		"a project that does not parse":  {web + run, "not toml\n", "", map[string]texts{"config.toml": {typo: 1}, "alpha.toml": {typo: 0, "the file is not valid TOML": 1}}},
		"a second reason in every project": {web + launch, "", "",
			map[string]texts{"config.toml": {typo: 1, empty: 0}, "alpha.toml": {typo: 0, empty: 1}, "beta.toml": {typo: 0, empty: 1}}},
		"a second reason in one project": {web, "[[target]]\nname = \"web\"\n" + launch, field + "  run = [\"true\"]\n",
			map[string]texts{"config.toml": {typo: 1}, "alpha.toml": {typo: 0, empty: 1}}},
		"two shared targets on one key": {good + run + docs, "", "",
			map[string]texts{"alpha.toml": {clash: 1}, "beta.toml": {clash: 1}}},
		"a shared key that is the trigger key": {trigger + good + run, "", "",
			map[string]texts{"config.toml": {taken: 1, "another `trigger_key`": 1}}},
		"a project changes another field of it": {trigger + good + run, field, "",
			map[string]texts{"config.toml": {taken: 1}}},
		"every project has another key for it": {trigger + good + run, free, free, nil},
		"a project's key that is the trigger key": {trigger, good + run, "",
			map[string]texts{"alpha.toml": {taken: 1}}},
		"a project writes the trigger key again": {trigger + good + run, good, "",
			map[string]texts{"config.toml": {taken: 1}, "alpha.toml": {taken: 1}}},
		"a refused target on the trigger key": {trigger, good + launch, "",
			map[string]texts{"alpha.toml": {empty: 1, "ui.trigger_key share key": 1}}},
		"a shared template no project can fill": {good + vars, "", "",
			map[string]texts{"alpha.toml": {novar: 1}, "beta.toml": {novar: 1}}},
	} {
		t.Run(name, func(t *testing.T) {
			own := func(name, tables string) string {
				path, home, _ := strings.Cut(soundAt("/tmp/"+name), "\n\n")
				if strings.HasPrefix(tables, "[tags]") {
					return path + "\n" + tables + home
				}
				return path + "\n" + home + tables
			}
			root := configRoot(t, tc.config, map[string]string{"alpha.toml": own("alpha", tc.alpha), "beta.toml": own("beta", tc.beta)})
			var out strings.Builder
			err := doctor(t, &out)
			t.Logf("report:\n%s", out.String())
			if bad := len(tc.want); bad > 0 && err != (problemsFound{count: bad}) || bad == 0 && err != nil {
				t.Errorf("err = %v, want %d files with problems", err, bad)
			}
			if end := "2 projects, " + core.Count(len(tc.want), "file") + " with problems\n"; !strings.Contains(out.String(), end) {
				t.Errorf("report should end %q", end)
			}
			for _, file := range []string{config.File(root), config.ProjectFile(root, "alpha"), config.ProjectFile(root, "beta")} {
				_, report, reported := strings.Cut(out.String(), "\n"+file+"\n")
				report, _, _ = strings.Cut(report, "\n\n")
				want, listed := tc.want[filepath.Base(file)]
				if reported != listed {
					t.Errorf("%s is reported = %v, want %v", filepath.Base(file), reported, listed)
				}
				for text, n := range want {
					if got := strings.Count(report, text); got != n {
						t.Errorf("%s says %q %d times, want %d", filepath.Base(file), text, got, n)
					}
				}
			}
		})
	}
}
