package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/testenv"
	"github.com/hk9890/revier/internal/tui"
)

// `revier help` names every command the dispatch accepts, and a family's own
// usage names each of its subcommands. A command added without its line fails
// here, so the list cannot fall behind again.
func TestUsageNamesEveryCommandTheDispatchAccepts(t *testing.T) {
	for _, cmd := range dispatched(t) {
		if !strings.Contains(usage, "  revier "+cmd) {
			t.Errorf("revier help does not name %q", cmd)
		}
		family, _, isSub := strings.Cut(cmd, " ")
		if isSub && !strings.Contains(familyUsage[family], "revier "+cmd) {
			t.Errorf("revier %s help does not name %q", family, cmd)
		}
	}
}

// Every command answers --help and -h with its usage on stdout and ends with
// status 0. Nothing reaches the flag parser, whose own answer is an error.
func TestEveryCommandAnswersHelpWithItsUsage(t *testing.T) {
	for _, cmd := range dispatched(t) {
		for _, flag := range []string{"--help", "-h"} {
			args := append(strings.Fields(cmd), flag)
			var out bytes.Buffer
			if err := run(&out, args); err != nil {
				t.Errorf("revier %s: err = %v, want the usage", strings.Join(args, " "), err)
				continue
			}
			word, _, _ := strings.Cut(cmd, " ")
			if !strings.Contains(out.String(), "usage:") || !strings.Contains(out.String(), "revier "+word) {
				t.Errorf("revier %s printed no usage:\n%s", strings.Join(args, " "), out.String())
			}
		}
	}
}

// `revier link help` is a request for the usage, not a host called help.
func TestLinkHelpPrintsTheUsage(t *testing.T) {
	t.Setenv("REVIER_SSH_CONFIG", filepath.Join(t.TempDir(), "none"))
	var out bytes.Buffer
	if err := run(&out, []string{"link", "help"}); err != nil {
		t.Fatalf("err = %v, want the usage", err)
	}
	if !strings.Contains(out.String(), "revier link [<host> [<project>]]") {
		t.Errorf("printed %q, want the link usage", out.String())
	}
}

// Every line of help fits 80 columns, as a terminal of that width shows it.
// A paragraph wrapped by hand ran to 121, and the top help to 142.
func TestEveryLineOfHelpFitsEightyColumns(t *testing.T) {
	texts := map[string]string{"revier help": usage, "the usage of a command": commandUsage, "revier guide": guide}
	for family, text := range familyUsage {
		texts["revier "+family+" help"] = text
	}
	for name, text := range texts {
		for _, line := range strings.Split(text, "\n") {
			if n := utf8.RuneCountInString(line); n > 80 {
				t.Errorf("%s: a line of %d columns: %q", name, n, line)
			}
		}
	}
}

// A family's help says what each flag of its usage does, not only that the
// flag is there: session help was three usage lines alone.
func TestEveryFamilyHelpExplainsItsFlags(t *testing.T) {
	flagWord := regexp.MustCompile(`--[a-z-]+`)
	for family, text := range familyUsage {
		head, body, _ := strings.Cut(text, "\n\n  ")
		_, synopsis, _ := strings.Cut(head, "usage:\n")
		for _, f := range slices.Compact(slices.Sorted(slices.Values(flagWord.FindAllString(synopsis, -1)))) {
			if !strings.Contains(body, f) {
				t.Errorf("revier %s help names %s in its usage and says nothing of it", family, f)
			}
		}
	}
}

// The flag column of a family's help starts in one place on every line.
func TestTheFlagColumnOfAFamilyHelpIsAligned(t *testing.T) {
	flagLine := regexp.MustCompile(`^  (-[a-z], )?--?[a-z-]+( ('[^']*'|<[^>]*>(=<[^>]*>)?))? +[^<' -]`)
	for family, text := range familyUsage {
		at := 0
		for _, line := range strings.Split(text, "\n") {
			m := flagLine.FindString(line)
			if m == "" {
				continue
			}
			if at == 0 {
				at = len(m)
			}
			if len(m) != at {
				t.Errorf("revier %s help: %q starts its text at %d, the first flag line at %d", family, line, len(m), at)
			}
		}
	}
}

// A family given no subcommand prints its usage and succeeds, each the same:
// each exited 1 where session, setup, agent and shell exited 0.
func TestABareFamilyPrintsItsUsage(t *testing.T) {
	configRoot(t, "", nil)
	for _, family := range []string{"agent", "shell", "tab", "panel", "session", "setup", "each"} {
		var out bytes.Buffer
		if err := run(&out, []string{family}); err != nil || !strings.Contains(out.String(), "revier "+family) {
			t.Errorf("revier %s: err = %v, printed %q; want its usage and no error", family, err, out.String())
		}
	}
}

// `revier help <command>` prints what `revier <command> --help` prints, and
// refuses a command that is not there.
func TestHelpOfACommandIsItsUsage(t *testing.T) {
	for _, cmd := range []string{"session", "list"} {
		var help, flag bytes.Buffer
		if err := run(&help, []string{"help", cmd}); err != nil {
			t.Fatalf("revier help %s: %v", cmd, err)
		}
		if err := run(&flag, []string{cmd, "--help"}); err != nil {
			t.Fatalf("revier %s --help: %v", cmd, err)
		}
		if help.String() != flag.String() || help.String() == usage {
			t.Errorf("revier help %s printed %q, want what --help prints, %q", cmd, help.String(), flag.String())
		}
	}
	if err := run(io.Discard, []string{"help", "frobnicate"}); err == nil || !strings.Contains(err.Error(), `unknown command "frobnicate"`) {
		t.Errorf("err = %v, want the unknown command refused", err)
	}
}

// The guide is all an agent reads before it uses revier, so each command and
// each flag it names is one that exists.
func TestTheGuideNamesOnlyCommandsAndFlagsThatExist(t *testing.T) {
	known := dispatched(t)
	for _, m := range regexp.MustCompile(`revier ([a-z]+)(?: ([a-z-]+))?`).FindAllStringSubmatch(guide, -1) {
		cmd := m[1]
		if cmd == "knows" || cmd == "from" || cmd == "guide" || cmd == "help" {
			continue
		}
		if _, family := familyUsage[cmd]; family && slices.Contains(known, cmd+" "+m[2]) {
			cmd += " " + m[2]
		}
		if !slices.Contains(known, cmd) {
			t.Errorf("revier guide names %q, which is no command", m[0])
		}
	}
	all := usage + commandUsage
	for _, text := range familyUsage {
		all += text
	}
	for _, f := range regexp.MustCompile(`--[a-z][a-z-]+`).FindAllString(guide, -1) {
		if !strings.Contains(all, f) {
			t.Errorf("revier guide names %s, which no command takes", f)
		}
	}
	var out bytes.Buffer
	if err := run(&out, []string{"guide"}); err != nil || out.String() != guide {
		t.Errorf("revier guide: err = %v, printed %q", err, out.String())
	}
}

// Each command of the index has its usage behind --help.
func TestEveryCommandOfTheIndexHasItsUsage(t *testing.T) {
	for _, m := range regexp.MustCompile(`(?m)^  revier ([a-z]+)`).FindAllStringSubmatch(usage, -1) {
		if commandHelp(m[1]) == "" {
			t.Errorf("revier help names %q, and revier %s --help says nothing", m[1], m[1])
		}
	}
}

// The help of an agent subcommand is its own part of the family's page: its
// usage, the flags that usage names, and its paragraph, and no other
// subcommand's.
func TestHelpOfAnAgentSubcommandIsItsPartOfThePage(t *testing.T) {
	for _, cmd := range dispatched(t) {
		sub, ok := strings.CutPrefix(cmd, "agent ")
		if !ok {
			continue
		}
		var out bytes.Buffer
		if err := run(&out, []string{"agent", sub, "--help"}); err != nil {
			t.Fatal(err)
		}
		help := out.String()
		if strings.Count(help, "  revier agent "+sub+" ") == 0 || !strings.Contains(help, "\n\n"+sub+" ") || len(help) >= len(agentUsage)/2 {
			t.Errorf("revier agent %s --help =\n%s\nwant its usage and its paragraph alone", sub, help)
		}
		synopsis, body, _ := strings.Cut(help, "\n\n")
		for _, f := range regexp.MustCompile(`--[a-z-]+`).FindAllString(synopsis, -1) {
			if !strings.Contains(body, f) {
				t.Errorf("revier agent %s --help names %s and says nothing of it", sub, f)
			}
		}
	}
	var out bytes.Buffer
	if err := run(&out, []string{"agent", "frobnicate", "--help"}); err != nil || out.String() != agentUsage {
		t.Errorf("revier agent frobnicate --help: err = %v, want the whole page", err)
	}
}

// An unknown command is refused in one line that says where the commands
// are, before anything is probed: the whole usage on stderr put the refusal
// at its bottom.
func TestAnUnknownCommandIsRefusedInOneLine(t *testing.T) {
	for _, cmd := range []string{"frobnicate", "-p"} {
		printed, err := stderrOf(t, func() error { return run(io.Discard, []string{cmd}) })
		if err == nil || !strings.Contains(err.Error(), "unknown command") || !strings.Contains(err.Error(), "revier help") {
			t.Errorf("revier %s: err = %v, want the refusal and where the commands are", cmd, err)
		}
		if len(printed) > 0 {
			t.Errorf("revier %s printed %q, want nothing before main prints the error", cmd, printed)
		}
	}
}

// An unknown subcommand is refused as an unknown command is: in one line that
// says where the family's commands are, with exit status 1. A revier on
// another machine reads the first words over ssh, to say that this one is
// older.
func TestAnUnknownSubcommandIsRefusedInOneLine(t *testing.T) {
	a, _ := termApp(t, "", "")
	for family, call := range map[string]func(sub string) error{
		"agent":   func(sub string) error { return run(io.Discard, []string{"agent", sub}) },
		"shell":   func(sub string) error { return run(io.Discard, []string{"shell", sub}) },
		"tab":     func(sub string) error { return run(io.Discard, []string{"tab", sub}) },
		"panel":   func(sub string) error { return run(io.Discard, []string{"panel", sub}) },
		"session": func(sub string) error { return cmdSession(t.Context(), a, []string{sub}) },
		"setup":   func(sub string) error { return cmdSetup(t.Context(), a, []string{sub}) },
	} {
		printed, err := stderrOf(t, func() error { return call("frobnicate") })
		want := "unknown " + family + ` command "frobnicate"; revier help ` + family + " lists the commands"
		if err == nil || err.Error() != want {
			t.Errorf("revier %s frobnicate: err = %v, want %s", family, err, want)
			continue
		}
		if status, say := outcome(err); status != 1 || !say {
			t.Errorf("revier %s frobnicate: outcome = %d, %v; want 1, printed", family, status, say)
		}
		if len(printed) > 0 {
			t.Errorf("revier %s frobnicate printed %q, want nothing before main prints the error", family, printed)
		}
	}
}

// `revier <family> help` prints what its --help prints.
func TestAFamilyAnswersHelpAsAWordAndAsAFlag(t *testing.T) {
	for family, want := range familyUsage {
		for _, ask := range []string{"help", "--help", "-h"} {
			var out bytes.Buffer
			if err := run(&out, []string{family, ask}); err != nil || out.String() != want {
				t.Errorf("revier %s %s: err = %v, printed %q; want its usage", family, ask, err, out.String())
			}
		}
	}
}

// version takes no argument.
func TestVersionRefusesAnArgument(t *testing.T) {
	if err := run(io.Discard, []string{"version", "extra"}); err == nil || !strings.Contains(err.Error(), "usage: revier version") {
		t.Errorf("err = %v, want the usage", err)
	}
}

// A help flag after `--` is text for the command, not a request for help.
func TestAHelpFlagAfterTheSeparatorIsAnArgument(t *testing.T) {
	if asksHelp("agent", []string{"prompt", "demo", "--", "-h"}) {
		t.Error("asksHelp read the prompt text -h as a help request")
	}
	fs := flag.NewFlagSet("agent send-keys", flag.ContinueOnError)
	pos, err := parseArgs(fs, []string{"demo", "--", "a", "-h"})
	if err != nil || !slices.Equal(pos, []string{"demo", "a", "-h"}) {
		t.Errorf("parseArgs = %q, %v; want every word after -- as positional", pos, err)
	}
}

// The flag parser prints nothing of its own: main prints the error once,
// with the flag as it was typed.
func TestAnUnknownFlagIsNotPrintedByTheParser(t *testing.T) {
	printed, err := stderrOf(t, func() error { return run(io.Discard, []string{"each", "--bogus", "--", "true"}) })

	if err == nil || !strings.Contains(err.Error(), " --bogus") {
		t.Errorf("err = %v, want the unknown flag as typed", err)
	}
	if len(printed) > 0 {
		t.Errorf("the parser printed %q, want nothing before main prints the error", printed)
	}
}

// A doctor that found problems exits 1 and says nothing more, and its
// command line in the log is its outcome: at Info, with how many files.
func TestADoctorThatFoundProblemsIsLoggedAsItsOutcome(t *testing.T) {
	found := problemsFound{files: 2}
	if status, say := outcome(found); status != 1 || say {
		t.Errorf("outcome = %d, %v; want 1, silent", status, say)
	}

	b := testenv.CaptureLog(t)
	logCommand(time.Now(), []string{"doctor"}, found, 1)

	var line map[string]any
	if err := json.Unmarshal(b.Bytes(), &line); err != nil {
		t.Fatalf("%v: %s", err, b.String())
	}
	if line["level"] != "INFO" || line["problems"] != float64(2) || line["exit"] != float64(1) {
		t.Errorf("logged %s, want INFO with problems 2 and exit 1", b.String())
	}
	if _, ok := line["err"]; ok {
		t.Errorf("logged %s, want no err", b.String())
	}
}

// A command between two machines ends with a status of its own when its
// terminal is over or the person went to the list of machines. That is no
// failure in the log. Any other status is one, and so is the same number from
// a command that `revier --on` ran.
func TestACommandBetweenMachinesThatEndedAsMeantIsNoFailureInTheLog(t *testing.T) {
	for _, c := range []struct {
		cmd    string
		status farEnd
		level  string
	}{
		{terminalCmd, terminalEnded, "INFO"},
		{thereCmd, tui.LeftForMachines, "INFO"},
		{visitCmd, tui.LeftForMachines, "INFO"},
		{visitCmd, 1, "ERROR"},
		{onFlag, terminalEnded, "ERROR"},
	} {
		b := testenv.CaptureLog(t)
		status, _ := outcome(c.status)
		logCommand(time.Now(), []string{c.cmd}, c.status, status)

		var line map[string]any
		if err := json.Unmarshal(b.Bytes(), &line); err != nil {
			t.Fatalf("%v: %s", err, b.String())
		}
		if _, failed := line["err"]; line["level"] != c.level || failed != (c.level == "ERROR") || line["exit"] != float64(c.status) {
			t.Errorf("%s with status %d logged %s, want %s with that exit, and err only at ERROR", c.cmd, c.status, b.String(), c.level)
		}
	}
}

// A help request is answered before any host is probed: `revier popup
// --help` opens no window, and no command asks hc anything. The probe of hc
// connects to its core's socket, which here is one the test listens on and
// closes each connection of; the status run at the end proves it would have
// seen a probe.
func TestAHelpRequestProbesNoHost(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(config.File(root), []byte("[hosts]\nruntime = [\"hc\"]\nview = [\"none\"]\nwindow = [\"none\"]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("REVIER_CONFIG_HOME", root)
	t.Setenv("REVIER_STATE_HOME", filepath.Join(root, "state"))
	testenv.Tool(t, "herdr-core", "exit 1")
	var probed atomic.Int32
	t.Setenv("HC_SOCKET", listen(t, func(conn net.Conn) {
		probed.Add(1)
		_ = conn.Close()
	}))

	for _, cmd := range dispatched(t) {
		args := append(strings.Fields(cmd), "--help")
		if err := run(io.Discard, args); err != nil {
			t.Errorf("revier %s: %v", strings.Join(args, " "), err)
		}
	}
	if probed.Load() != 0 {
		t.Fatal("a help request asked hc")
	}
	_ = run(io.Discard, []string{"status"})
	if probed.Load() == 0 {
		t.Error("revier status asked no hc, so this test proves nothing")
	}
}

// dispatchers are the functions that switch on a command word, by the family
// whose subcommands they accept; run accepts the top-level commands.
var dispatchers = map[string]string{
	"run":        "",
	"cmdAgent":   "agent",
	"cmdShell":   "shell",
	"cmdTab":     "tab",
	"cmdPanel":   "panel",
	"cmdSession": "session",
	"cmdSetup":   "setup",
	"cmdEach":    "each",
}

// dispatched is every command the dispatchers accept, as the words a user
// types: "list", "agent wait". It reads the case labels from the source, so a
// command added to a switch is in it without anyone listing it here.
func dispatched(t *testing.T) []string {
	t.Helper()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	var cmds []string
	fset := token.NewFileSet()
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range f.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok {
				continue
			}
			family, ok := dispatchers[fn.Name.Name]
			if !ok {
				continue
			}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				clause, ok := n.(*ast.CaseClause)
				if !ok {
					return true
				}
				for _, e := range clause.List {
					lit, ok := e.(*ast.BasicLit)
					if !ok || lit.Kind != token.STRING {
						continue
					}
					word, _ := strconv.Unquote(lit.Value)
					if slices.Contains([]string{"", "help", "--help", "-h", "--version"}, word) {
						continue
					}
					cmds = append(cmds, strings.TrimSpace(family+" "+word))
				}
				return true
			})
		}
	}
	slices.Sort(cmds)
	cmds = slices.Compact(cmds)
	if len(cmds) < 20 {
		t.Fatalf("found only %d commands, %v: the dispatchers moved", len(cmds), cmds)
	}
	return cmds
}
