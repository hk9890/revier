package main

import (
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/hk9890/revier/internal/core"
)

func printKeys(w io.Writer, report core.KeyReport) {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "KEY\tTARGET\tSTATUS\tHELD BY")
	for _, r := range report.Rows {
		target := r.Target
		if r.Conflict {
			// The rows disagree with each other. Unmarked, one target on two
			// chords reads as two targets, and two targets on one chord reads
			// as a stale binding worth repairing.
			target += " (conflict)"
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", r.Chord, target, r.Status, dash(r.HeldBy))
	}
	_ = tw.Flush() // stdout; a write failure has nowhere left to be reported

	printOrphans(w, report.Orphaned)
	printConflicts(w, report.Rows)
}

// printOrphans is a table of its own. Its columns are not the ones above - an
// orphan has no target, and what a user needs is the shortcut's name, to find
// it in the desktop's settings, and the command, to see what it still does.
func printOrphans(w io.Writer, orphans []core.KeyRow) {
	if len(orphans) == 0 {
		return
	}
	_, _ = fmt.Fprintln(w, "\nORPHANED  no target wants these; revier setup install removes those it wrote")
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "KEY\tSTATUS\tNAME\tCOMMAND")
	for _, r := range orphans {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", r.Chord, r.Status, dash(r.HeldBy), r.Command)
	}
	_ = tw.Flush()
}

// printConflicts explains each disagreement once, in the direction it runs.
// The marks in the table say a row is in one; only this says which.
func printConflicts(w io.Writer, rows []core.KeyRow) {
	byTarget := map[string][]core.KeyRow{}
	byChord := map[core.Chord][]core.KeyRow{}
	for _, r := range rows {
		if !r.Conflict {
			continue
		}
		byTarget[r.Target] = append(byTarget[r.Target], r)
		byChord[r.Chord] = append(byChord[r.Chord], r)
	}

	for _, target := range slices.Sorted(maps.Keys(byTarget)) {
		group := byTarget[target]
		if len(group) < 2 {
			continue
		}
		_, _ = fmt.Fprintf(w, "\nconflict: target %q is on more than one key\n", target)
		for _, r := range group {
			_, _ = fmt.Fprintf(w, "  %s asked for by: %s\n", r.Chord, names(r.Projects))
		}
	}
	for _, chord := range slices.Sorted(maps.Keys(byChord)) {
		group := byChord[chord]
		if len(group) < 2 {
			continue
		}
		_, _ = fmt.Fprintf(w, "\nconflict: %s is asked for by more than one target\n", chord)
		for _, r := range group {
			_, _ = fmt.Fprintf(w, "  %s asked for by: %s\n", r.Target, askers(r))
		}
	}
}

// askers is the projects that ask for a row's key, or the setting that does for
// the popup's row, which no project declares.
func askers(r core.KeyRow) string {
	if r.Target == core.PopupTarget {
		return "config.toml (trigger_key)"
	}
	return names(r.Projects)
}

func dash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func names[T ~string](in []T) string {
	out := make([]string, len(in))
	for i, v := range in {
		out[i] = string(v)
	}
	return strings.Join(out, ", ")
}
