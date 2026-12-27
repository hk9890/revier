package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/hk9890/revier/internal/core"
)

// A dry run says what install would do and writes nothing; the run writes
// it, and status then reports every key written and the user's own map that
// wins over one.
func TestTermInstallDryRunThenRunThenStatus(t *testing.T) {
	a, dir := termApp(t, "[[agent]]\nname = \"dtop\"\ncommand = [\"dtop\"]\nkey = \"ctrl+shift+d\"\n",
		"map ctrl+shift+t new_tab\n")

	out, err := runSetup(t, a, "install", "-n")
	if err != nil {
		t.Fatalf("dry run: %v", err)
	}
	for _, want := range []string{"dry run", "revier.conf: would be created", "include would be added at the top", "shadowed by kitty.conf:1"} {
		if !strings.Contains(out, want) {
			t.Errorf("dry run does not say %q:\n%s", want, out)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "revier.conf")); !os.IsNotExist(err) {
		t.Fatalf("the dry run wrote revier.conf: %v", err)
	}

	out, err = runSetup(t, a, "install")
	if err != nil {
		t.Fatalf("install: %v\n%s", err, out)
	}
	if !strings.Contains(out, "kitty reads the change by itself") || !strings.Contains(out, "shadowed by kitty.conf:3") {
		t.Errorf("install output:\n%s", out)
	}

	out, err = runSetup(t, a, "status")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"revier.conf: current", "includes revier.conf at line 2", "ctrl+shift+d", "agent dtop", "written", "shadowed by kitty.conf:3"} {
		if !strings.Contains(out, want) {
			t.Errorf("status does not say %q:\n%s", want, out)
		}
	}

	out, err = runSetup(t, a, "uninstall", "--json")
	if err != nil {
		t.Fatal(err)
	}
	var setup struct {
		Term struct{ File, Include core.TermKeyAction }
	}
	err = json.Unmarshal([]byte(out), &setup)
	if plan := setup.Term; err != nil || plan.File != core.TermKeyRemove || plan.Include != core.TermKeyRemove {
		t.Errorf("uninstall plan = %+v, %v:\n%s", plan, err, out)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "kitty.conf")); string(b) != "map ctrl+shift+t new_tab\n" {
		t.Errorf("kitty.conf after uninstall = %q", b)
	}
}

// A terminal key on the desktop's trigger key is refused, the rest are
// written, and the run says it is incomplete.
func TestTermInstallOfAKeyTheDesktopHoldsIsIncomplete(t *testing.T) {
	a, dir := termApp(t, "[terminal]\nshell_key = \"alt+space\"\n", "")
	out, err := runSetup(t, a, "install")
	if !errors.Is(err, errSetupIncomplete) {
		t.Errorf("err = %v, want errSetupIncomplete", err)
	}
	status, _ := runSetup(t, a, "status")
	for run, said := range map[string]string{"install": out, "status": status} {
		_, line, _ := strings.Cut(terminalPart(said), "alt+space")
		line, _, _ = strings.Cut(line, "\n")
		if strings.Count(line, "refused") != 1 || !strings.Contains(line, "the desktop key that opens revier") {
			t.Errorf("%s says %q of the key, want it refused once, with the reason:\n%s", run, line, said)
		}
	}
	b, _ := os.ReadFile(filepath.Join(dir, "revier.conf"))
	if strings.Contains(string(b), "alt+space") || !strings.Contains(string(b), "map ctrl+shift+z") {
		t.Errorf("revier.conf =\n%s", b)
	}
}

// A key config.toml's own rules refuse has its row, with the reason, in status
// and in install, which leaves the map out of revier.conf and says that it is
// incomplete. The key loses its map there, so the user must see why.
func TestTermInstallShowsAKeyConfigRefuses(t *testing.T) {
	a, dir := termApp(t, `
[terminal]
agent_key = "Ctrl-Shift-T"
close_key = "ctrl+quotedbl"
`, "")
	out, err := runSetup(t, a, "install")
	if !errors.Is(err, errSetupIncomplete) {
		t.Errorf("err = %v, want errSetupIncomplete", err)
	}
	status, err := runSetup(t, a, "status")
	if err != nil {
		t.Errorf("status: %v", err)
	}
	fields := func(said, chord string) string {
		_, line, _ := strings.Cut(terminalPart(said), chord)
		line, _, _ = strings.Cut(line, "\n")
		return strings.Join(strings.Fields(line), " ")
	}
	for chord, want := range map[string][2]string{
		"ctrl+quotedbl": {"close tab refused: a terminal key cannot be on the double quote", "close tab refused a terminal key cannot be on the double quote"},
		"Ctrl-Shift-T":  {"agent refused: it is held by terminal.shell_key already", "agent refused it is held by terminal.shell_key already"},
	} {
		if got := fields(out, "! "+chord); got != want[0] {
			t.Errorf("install says %q of %s, want %q:\n%s", got, chord, want[0], out)
		}
		if got := fields(status, chord); got != want[1] {
			t.Errorf("status says %q of %s, want %q:\n%s", got, chord, want[1], status)
		}
	}
	b, _ := os.ReadFile(filepath.Join(dir, "revier.conf"))
	if strings.Count(string(b), "\nmap ") != 1 || !strings.Contains(string(b), "map ctrl+shift+t") {
		t.Errorf("revier.conf =\n%s\nwant the shell's key alone", b)
	}
}

// A kitty.conf, or a kitty directory, that is a link to nothing is named by
// status and by the dry run, and refuses the install whole: revier.conf is
// not written either.
func TestTermInstallOnALinkToNothingWritesNothing(t *testing.T) {
	for _, tc := range []struct {
		name string
		link func(dir string) string
		// status is what status says of kitty.conf, after the link.
		status func(link string) string
	}{
		{"kitty.conf", func(dir string) string { return filepath.Join(dir, "kitty.conf") },
			func(string) string { return "is a link to nothing" }},
		{"directory", func(dir string) string { return dir },
			func(link string) string { return "in " + link + ", a link to nothing" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, dir := termApp(t, "", "")
			path := tc.link(dir)
			if err := os.RemoveAll(path); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(filepath.Join(t.TempDir(), "gone"), path); err != nil {
				t.Fatal(err)
			}
			want := path + " is a link to nothing"

			out, err := runSetup(t, a, "status")
			if err != nil || !strings.Contains(out, "kitty.conf: "+tc.status(path)) {
				t.Errorf("status: %v\n%s", err, out)
			}
			out, err = runSetup(t, a, "install", "-n")
			if !errors.Is(err, errSetupIncomplete) || !strings.Contains(out, "install would be refused: "+want) || strings.Contains(terminalPart(out), "would be created") {
				t.Errorf("dry run: %v\n%s", err, out)
			}
			out, err = runSetup(t, a, "install")
			if !errors.Is(err, errSetupIncomplete) || !strings.Contains(out, "refused: "+want) {
				t.Errorf("install: %v\n%s", err, out)
			}
			for _, claim := range []string{": created", "  written"} {
				if strings.Contains(terminalPart(out), claim) {
					t.Errorf("install claims %q:\n%s", claim, out)
				}
			}
			if _, err := os.Lstat(filepath.Join(dir, "revier.conf")); !os.IsNotExist(err) {
				t.Errorf("a refused install wrote revier.conf: %v", err)
			}
		})
	}
}

// terminalPart is what a setup run printed of the terminal keys.
func terminalPart(out string) string {
	_, after, _ := strings.Cut(out, "terminal keys:")
	part, _, _ := strings.Cut(after, "popup rules:")
	return part
}

// A run that failed half way says the step that ran did what it did, and
// the step that did not run is not done.
func TestTermPlanOfAHalfRunSaysWhatDidNotRun(t *testing.T) {
	report := core.TermKeyReport{File: "k/revier.conf", Config: "k/kitty.conf", Rows: []core.TermKeyRow{{Chord: "ctrl+shift+t", Opens: "shell", Status: core.TermKeyWritten}}}
	before := core.TermKeyPlan{Report: core.TermKeyReport{Rows: []core.TermKeyRow{{Status: core.TermKeyMissing}}}}
	plan := core.TermKeyPlan{Report: report, File: core.TermKeyCreate, Include: core.TermKeyCreate, FileDone: true, Err: "permission denied"}
	var b bytes.Buffer
	printTermPlan(&b, before, plan, "install", false)
	out := b.String()
	for _, want := range []string{"> k/revier.conf: created", "! k/kitty.conf: not created", "! failed: permission denied", "> ctrl+shift+t  shell  written"} {
		if !strings.Contains(out, want) {
			t.Errorf("output does not say %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "with the include") {
		t.Errorf("output claims the include:\n%s", out)
	}
}

// An include of the user's after a map of a key revier writes is reported
// by install as status reports it.
func TestTermInstallWarnsOfALateInclude(t *testing.T) {
	a, _ := termApp(t, "", "map ctrl+shift+t new_tab\ninclude revier.conf\n")
	out, err := runSetup(t, a, "install")
	if err != nil || !strings.Contains(out, "! ") || !strings.Contains(out, "Move the include to the top") {
		t.Errorf("install: %v\n%s", err, out)
	}
}

// A second install writes nothing and marks every key as already right, as it
// marks the desktop keys.
func TestASecondTermInstallMarksTheKeysOK(t *testing.T) {
	a, _ := termApp(t, "", "")
	if out, err := runSetup(t, a, "install"); err != nil || !strings.Contains(out, "> ctrl+shift+t") {
		t.Fatalf("install: %v\n%s", err, out)
	}
	out, err := runSetup(t, a, "install")
	if err != nil || strings.Contains(out, ">") || !regexp.MustCompile(`\+ ctrl\+shift\+t +shell +ok`).MatchString(out) {
		t.Errorf("second install: %v\n%s", err, out)
	}
	if !regexp.MustCompile(`\+ ctrl\+shift\+q +close tab +ok; only in a kitty window that shows an hc terminal`).MatchString(out) {
		t.Errorf("second install does not read the close key back as written:\n%s", out)
	}
}
