package main

import (
	"cmp"
	"fmt"
	"io"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/hk9890/revier/internal/core"
)

// acts reports whether the step changes the desktop on this run. A dry run has
// no Done to read, so it is worked out the same way the run itself works it
// out: everything that writes, less what --force was not given for.
func acts(s core.KeyStep, force bool) bool {
	if s.Action.Blocked() && !force {
		return false
	}
	return s.Action.Writes()
}

// mark is the glyph in front of a key's line. It says at a glance whether the
// key is revier's, which is the question the whole command answers.
func mark(s core.KeyStep, dryRun, force bool) string {
	switch {
	case s.Action == core.KeyOK:
		return "+"
	case s.Action == core.KeyAbsent:
		return "-"
	case s.Err != "":
		return "!"
	case s.Done || (dryRun && acts(s, force)):
		return ">"
	default:
		return "-" // something else holds it, or it is kept
	}
}

// note is what the line says happened to the key. Every key gets one, changed
// or not: a run that printed only the keys it touched would leave the reader
// counting to find out whether the others were already right.
func note(s core.KeyStep, dryRun, force bool) string {
	if s.Err != "" {
		return "failed: " + s.Err
	}
	switch s.Action {
	case core.KeyOK:
		return "ok"
	case core.KeyAbsent:
		return "not installed"
	case core.KeyKeep:
		return "kept: " + s.Kept + ", so a target can still want it"
	}
	if !acts(s, force) {
		return "skipped: " + heldBy(s) + " holds it" + oldKeys(s, "kept")
	}

	switch s.Action {
	case core.KeyTakeOver:
		return displaced(s, "switched off", dryRun) + oldKeys(s, wouldBe("removed", dryRun))
	case core.KeyClear:
		return displaced(s, "cleared", dryRun) + oldKeys(s, wouldBe("removed", dryRun))
	}
	return wouldBe(verbs[s.Action], dryRun) + oldKeys(s, wouldBe("removed", dryRun))
}

// oldKeys says what becomes of the keys the target had, for a key that changed.
func oldKeys(s core.KeyStep, what string) string {
	if len(s.Old) == 0 {
		return ""
	}
	return ", " + names(s.Old) + " " + what
}

var verbs = map[core.KeyAction]string{
	core.KeyCreate: "created",
	core.KeyUpdate: "command rewritten",
	core.KeyEnable: "switched on",
	core.KeyRename: "renamed",
	core.KeyRemove: "removed",
}

// displaced is the note for a key taken from something else. It says what
// happens to revier's own shortcut as well, and says nothing about it when it
// is already right: "created" for a shortcut that exists would be a lie.
func displaced(s core.KeyStep, what string, dryRun bool) string {
	own, ok := verbs[s.Own]
	if !ok {
		return heldBy(s) + " " + wouldBe(what, dryRun)
	}
	return wouldBe(own, dryRun) + ", " + heldBy(s) + " " + wouldBe(what, dryRun)
}

func wouldBe(verb string, dryRun bool) string {
	if !dryRun {
		return verb
	}
	if done, ok := strings.CutPrefix(verb, "command "); ok {
		return "command would be " + done
	}
	return "would be " + verb
}

func heldBy(s core.KeyStep) string {
	if s.HeldBy != "" {
		return s.HeldBy
	}
	return "something else"
}

func printPlan(w io.Writer, plan core.KeyPlan, sub string, dryRun, force bool) {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	for _, s := range plan.Steps {
		_, _ = fmt.Fprintf(tw, "  %s %s\t%s\t%s\n",
			mark(s, dryRun, force), s.Chord, bindingName(s), note(s, dryRun, force))
		// The undo goes with the attempt, not with the success: a step that
		// failed after clearing the setting is exactly the one whose reader
		// needs the line back.
		if s.Undo != "" && acts(s, force) {
			_, _ = fmt.Fprintf(tw, "  \t\tundo: %s\n", s.Undo)
		}
	}
	_ = tw.Flush() // stdout; a write failure has nowhere left to be reported

	printSummary(w, plan, sub, dryRun, force)
}

func printSummary(w io.Writer, plan core.KeyPlan, sub string, dryRun, force bool) {
	// A dry run has nothing done, so it counts what it said it would do.
	// Counting only Done would report every dry run as nothing installed. A
	// shortcut that no target wants is no key to install.
	total, settled := 0, 0
	for _, s := range plan.Steps {
		if s.Action == core.KeyRemove || s.Action == core.KeyKeep {
			continue
		}
		total++
		switch {
		case s.Action == core.KeyOK, s.Done:
			settled++
		case dryRun && acts(s, force):
			settled++
		}
	}

	if sub == "uninstall" {
		// Only the keys revier holds count. "4 of 4 released" on a desktop
		// where revier holds nothing would read as work that happened.
		held, released := 0, 0
		for _, s := range plan.Steps {
			if s.Action != core.KeyRemove {
				continue
			}
			held++
			if s.Done || dryRun {
				released++
			}
		}
		switch {
		case held == 0:
			_, _ = fmt.Fprintln(w, "\n  keys: revier holds none of them")
		case dryRun:
			_, _ = fmt.Fprintf(w, "\n  keys: %d of %d would be released\n", released, held)
		default:
			_, _ = fmt.Fprintf(w, "\n  keys: %d of %d released\n", released, held)
		}
		return
	}

	if dryRun {
		_, _ = fmt.Fprintf(w, "\n  keys: %d of %d would be installed\n", settled, total)
	} else {
		_, _ = fmt.Fprintf(w, "\n  keys: %d of %d installed\n", settled, total)
	}

	if blocked := plan.Blocked(); blocked > 0 && !force {
		_, _ = fmt.Fprintf(w,
			"  %d %s held by something else. --force takes %s.\n",
			blocked, plural(blocked, "key is", "keys are"), plural(blocked, "it", "them"))
	}
	if settled == total && !dryRun {
		printWayBack(w, plan)
	}
}

// printWayBack is how to get each key back after an install: an uninstall
// removes revier's shortcuts alone. What --force took comes back another way: a
// desktop default by its undo line, and a shortcut where the user made it, as
// revier keeps no backup.
func printWayBack(w io.Writer, plan core.KeyPlan) {
	if plan.Blocked() == 0 {
		_, _ = fmt.Fprintln(w, "  `revier setup uninstall` removes them.")
		return
	}
	_, _ = fmt.Fprintln(w, "  `revier setup uninstall` removes revier's shortcuts, and does not give back what --force took.")
	if slices.ContainsFunc(plan.Steps, func(s core.KeyStep) bool { return s.Undo != "" }) {
		_, _ = fmt.Fprintln(w, "  An undo line above gives a key of the desktop back.")
	}
	if slices.ContainsFunc(plan.Steps, func(s core.KeyStep) bool { return s.Action == core.KeyTakeOver }) {
		_, _ = fmt.Fprintln(w, "  Add a shortcut that was switched off again where you made it.")
	}
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// bindingName is what the desktop's settings window shows for the key: for one
// that no target wants, the name it was given.
func bindingName(s core.KeyStep) string {
	if s.Target == "" {
		return cmp.Or(s.HeldBy, "revier")
	}
	return "revier: " + s.Target
}
