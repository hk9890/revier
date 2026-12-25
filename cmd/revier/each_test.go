package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/runlog"
)

// A dry run with no filter starts no process at all, which is why it can sit
// in this layer: it reads the project list and stats directories.
func TestEachDryRunPrintsTheSelectionAndRunsNothing(t *testing.T) {
	work := t.TempDir()
	state := eachScratch(t, map[string]string{
		"alpha": filepath.Join(work, "alpha"),
		"gone":  filepath.Join(work, "gone"),
	}, "alpha")

	var out strings.Builder
	marker := filepath.Join(work, "ran")
	if err := cmdEach(&out, []string{"--dry-run", "--", "touch", marker}); err != nil {
		t.Fatalf("each --dry-run: %v\n%s", err, out.String())
	}
	for _, want := range []string{"alpha", "1 would run, 1 skipped", "missing:  gone"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("dry run does not print %q:\n%s", want, out.String())
		}
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("the dry run ran the command")
	}
	// Nothing ran, so there is nothing for `each log` to read back.
	if runs, _ := runlog.List(state); len(runs) != 0 {
		t.Errorf("the dry run left a run record: %+v", runs)
	}
}

// A file that was a link names a directory of another machine, and one that does
// not parse names none: no command runs for either, in that directory or in the
// one revier runs in.
func TestEachRunsNothingForARefusedFile(t *testing.T) {
	configRoot(t, "", map[string]string{
		"far.toml": "path = \"" + t.TempDir() + "\"\n[remote]\nhost = \"buildbox\"\n",
		"bad.toml": "path = \n",
	})
	t.Setenv("REVIER_STATE_HOME", t.TempDir())
	var out strings.Builder
	if err := cmdEach(&out, []string{"--dry-run", "--", "true"}); err != nil {
		t.Fatalf("each --dry-run: %v\n%s", err, out.String())
	}
	if !strings.Contains(out.String(), "0 would run, 2 skipped") {
		t.Errorf("dry run =\n%s\nwant neither file's project run", out.String())
	}
}

// The command goes after `--`. Without the rule, `revier each log` and a
// command named log would be the same words.
func TestEachWantsTheCommandAfterTheSeparator(t *testing.T) {
	for _, args := range [][]string{
		{"git", "pull"},
		{"--dry-run", "--"},
		{"--dry-run", "git", "--", "pull"},
	} {
		if err := cmdEach(&strings.Builder{}, args); err == nil {
			t.Errorf("each %v: want a usage error", args)
		}
	}
}

func TestEachLogWithNoRunsSaysSo(t *testing.T) {
	eachScratch(t, nil)
	var out strings.Builder
	if err := cmdEach(&out, []string{"log"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "no runs yet") {
		t.Errorf("each log = %q", out.String())
	}
}

// A failure is only useful with the file that says why beside it.
func TestAFailedProjectNamesItsOutput(t *testing.T) {
	word, detail := resultLine(runlog.Result{Project: "beta", Status: runlog.StatusFailed, Exit: 2, Output: "beta.log"}, "/runs/x")
	if word != "failed" || !strings.Contains(detail, "exit 2") || !strings.Contains(detail, "/runs/x/beta.log") {
		t.Errorf("failed line = %q %q", word, detail)
	}
}

func TestTheSummaryNamesWhatNeedsTheUser(t *testing.T) {
	var out strings.Builder
	printRunSummary(&out, []runlog.Result{
		{Project: "alpha", Status: runlog.StatusOK},
		{Project: "beta", Status: runlog.StatusFailed, Exit: 1},
		{Project: "gone", Status: runlog.StatusSkipped, Skip: core.SkipMissing},
		{Project: "plain", Status: runlog.StatusSkipped, Skip: core.SkipFiltered},
	}, "/runs/x")
	for _, want := range []string{"1 ok, 1 failed, 2 skipped", "failed:   beta", "missing:  gone", "output:   /runs/x"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("summary does not carry %q:\n%s", want, out.String())
		}
	}
	// A filtered project is what the user asked for, not something to fix.
	if strings.Contains(out.String(), "plain") {
		t.Errorf("summary names a filtered project:\n%s", out.String())
	}
}

// The COMMAND column is what a shell reads back as the same argv, tag filter
// and shell test, so a word with a space is one word and a quote in either
// survives.
func TestARunIsNamedAsAShellReadsItBack(t *testing.T) {
	done := time.Date(2026, 10, 16, 21, 57, 44, 0, time.UTC)
	for _, c := range []struct {
		run  runlog.Run
		want string
	}{
		{runlog.Run{Argv: []string{"sh", "-c", "echo a b; true"}, Finished: done}, `-- sh -c 'echo a b; true'`},
		{runlog.Run{Argv: []string{"git", "status"}, Filter: `grep -q "it's" TODO`, Finished: done}, `--test 'grep -q "it'\''s" TODO' -- git status`},
		{runlog.Run{Argv: []string{"git", "status"}, TagFilter: `type=work and not note="a b"`, Finished: done}, `--filter 'type=work and not note="a b"' -- git status`},
		{runlog.Run{Argv: []string{"echo", ""}, Finished: done}, `-- echo ''`},
	} {
		if got := runCommand(c.run); got != c.want {
			t.Errorf("runCommand(%+v) = %s, want %s", c.run, got, c.want)
		}
	}
}
