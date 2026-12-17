package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"slices"
	"text/tabwriter"
	"time"

	usecase "github.com/hk9890/revier/internal/app"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/session"
)

const sessionUsage = `revier session - save the set of open projects, and open it again

usage:
  revier session save [--name <label>]
  revier session restore [<id>|<name>] [--dry-run]
  revier session list [--json]

  --name     give the session a name, which restore takes in place of its id
  --dry-run  print what the restore would open, and open nothing
  --json     print the sessions as JSON

A session is the set of open projects and their open terminal targets: each
workspace, its tabs and its agents, with the conversation each agent holds.
save records it in $STATE/sessions. A shutdown, and the close of a whole
project in the TUI, save one too. A window, such as an editor, is not
recorded: its application keeps it.

restore opens what the session recorded, leaves open what is open, and steps
over a project or a target that is gone. An agent with a conversation is
resumed on it. Without an argument it opens the newest session that holds
every open project: one saved by hand, by a full shutdown, or as last seen. A
project closed session holds only what was open before that one close, so a
plain restore skips it: restore it by its id.

last seen is what the TUI saw open last, saved when revier ended with no
shutdown and something it saw is not open now. A plain restore saves it
first; with --dry-run it shows it and saves nothing.

list prints each session, newest first, with why it was saved, its name and
what it holds, and last the session a plain restore opens.
`

func cmdSession(ctx context.Context, a *app, args []string) error {
	sub := ""
	if len(args) > 0 {
		sub, args = args[0], args[1:]
	}
	switch sub {
	case "save":
		return cmdSessionSave(ctx, a, args)
	case "restore":
		return cmdSessionRestore(ctx, a, args)
	case "list":
		return cmdSessionList(ctx, a, args)
	default:
		fmt.Fprint(os.Stderr, sessionUsage)
		return fmt.Errorf("unknown session command %q", sub)
	}
}

// cmdSessionSave records the projects that are open now. It surveys every
// project rather than the ones a flag names: the point of the file is that it
// is the whole desktop, and a partial one restored after a reboot would look
// like the rest was lost.
func cmdSessionSave(ctx context.Context, a *app, args []string) error {
	fs := flag.NewFlagSet("session save", flag.ContinueOnError)
	name := fs.String("name", "", "label this session")
	pos, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	if len(pos) > 0 {
		return errors.New("usage: revier session save [--name <label>]")
	}
	report := a.core.SurveyToSave(ctx, a.projects)
	stored, path, gaps, err := usecase.SaveSession(ctx, a.core, a.stateRoot, report, *name, time.Now())
	if errors.Is(err, usecase.ErrNothingOpen) {
		_, _ = fmt.Fprintln(a.out, err)
		return nil
	}
	if err != nil {
		return err
	}
	targets, conversations := stored.Targets(), stored.Conversations()
	_, _ = fmt.Fprintf(a.out, "session %s saved: %s, %s\n", sessionLabel(stored),
		core.Count(len(stored.Projects), "project"), core.Count(targets, "target"))
	if namedBefore(a.stateRoot, stored) {
		_, _ = fmt.Fprintf(a.out, "  an older session is named %s too; revier session restore %s opens this one, the newest\n", stored.Name, stored.Name)
	}
	if conversations > 0 {
		_, _ = fmt.Fprintf(a.out, "  %s recorded\n", core.Count(conversations, "agent conversation"))
	}
	for _, note := range gaps.Notes() {
		_, _ = fmt.Fprintf(a.out, "  %s\n", note)
	}
	_, _ = fmt.Fprintf(a.out, "  %s\n", path)
	return nil
}

// namedBefore reports whether a session saved before s carries its name. A
// name may be given twice, and a restore by it opens the newest, so a save
// says so rather than leave the older one out of reach by its name.
func namedBefore(stateRoot string, s session.Session) bool {
	if s.Name == "" {
		return false
	}
	all, err := session.List(stateRoot)
	return err == nil && slices.ContainsFunc(all, func(o session.Session) bool { return o.ID != s.ID && o.Name == s.Name })
}

// cmdSessionRestore opens what a saved session recorded, as core.Restore
// walks it, and prints a line per recorded target as it is walked. ctrl+c
// stops it between two targets.
func cmdSessionRestore(ctx context.Context, a *app, args []string) error {
	fs := flag.NewFlagSet("session restore", flag.ContinueOnError)
	dry := fs.Bool("dry-run", false, "print what it would open, and open nothing")
	pos, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	if len(pos) > 1 {
		return errors.New("usage: revier session restore [<id>|<name>] [--dry-run]")
	}
	ref := ""
	if len(pos) > 0 {
		ref = pos[0]
	}
	// A session asked for by id or name is found without a survey, so one
	// that names nothing fails before any host is asked, and the survey asks
	// only the hosts of its links. Without a ref, the survey saves what a
	// surface last saw and picks the newest session, so it asks every host.
	var s session.Session
	var report core.Report
	if ref != "" {
		if s, err = session.Load(a.stateRoot, ref); err != nil {
			return err
		}
		report = a.core.SurveyToRestore(ctx, a.projects, s)
	} else {
		report = a.core.Survey(ctx, a.projects)
	}
	// After an end with no shutdown, what a surface last saw is saved first,
	// so a plain restore opens it when it is the newest save. A dry run saves
	// nothing and previews what the restore would open.
	lastSeen := false
	switch {
	case ref == "" && *dry:
		s, lastSeen, err = usecase.Opens(a.core, a.stateRoot, report)
	case ref == "":
		if _, _, _, err = usecase.Recover(a.core, a.stateRoot, report); err == nil {
			s, err = session.Load(a.stateRoot, "")
		}
	}
	if lastSeen {
		_, _ = fmt.Fprintln(a.out, savesLastSeen(s))
	}
	if ref == "" && errors.Is(err, session.ErrNoWholeSession) {
		_, _ = fmt.Fprintln(a.out, "no saved session holds every open project; each was saved as a project closed. revier session list shows them, and revier session restore <id> opens one")
		return nil
	}
	if ref == "" && errors.Is(err, session.ErrNoSession) {
		_, _ = fmt.Fprintln(a.out, "no saved session. write one with revier session save")
		return nil
	}
	if err != nil {
		return err
	}

	if *dry {
		// A dry run logs "session restore" with dry_run true, and each step and
		// its agents through core.LogRestore, as core.Restore's comments
		// describe. It writes no "session restored" line.
		slog.Info("session restore", "id", s.ID, "name", s.Name, "saved_at", s.At, "dry_run", true)
		if !lastSeen {
			_, _ = fmt.Fprintf(a.out, "revier session restore opens %s\n", sessionLabel(s))
		}
		preview := a.core.RestorePreview(s, report, a.projects)
		for _, r := range preview {
			core.LogRestore(r)
		}
		return printRestored(a.out, preview)
	}
	// Each step bounds its own launch and wait. The command's deadline is
	// one keypress's, and a walk of several cold starts outlasts it; ctrl+c
	// stops the walk between two steps.
	walk, stop := interruptible(ctx, nil)
	defer stop()
	// A restore is an open, so the shutdown on record ends as it starts, as
	// in the surface: a restore that opens nothing does not leave the start
	// dialog to offer it again.
	usecase.ClearShutDown(a.core)
	// Each target is named before it opens, so a launch that hangs is the
	// line left on the screen, and what came of it follows on that line.
	plan := a.core.RestorePlan(s, report)
	pw, tw := 0, 0
	for _, step := range plan {
		pw, tw = max(pw, len(step.Project)), max(tw, len(step.Target))
	}
	restored, back := a.core.Restore(walk, s, report, a.projects, core.RestoreOpts{Progress: func(p core.Progress) {
		switch {
		case p.Phase != core.PhaseLaunch:
		case !p.Done:
			_, _ = fmt.Fprintf(a.out, "%-*s  %-*s  ", pw, p.Restored.Project, tw, p.Label)
		default:
			_, _ = fmt.Fprintln(a.out, p.Restored.Note())
		}
	}})
	if back != nil {
		_, _ = fmt.Fprintln(a.out, back)
	}
	opened, pending, failed := restored.Counts()
	if pending > 0 {
		_, _ = fmt.Fprintf(a.out, "%s: opened %d, %d not up yet\n", s.ID, opened, pending)
	} else {
		_, _ = fmt.Fprintf(a.out, "%s: opened %d\n", s.ID, opened)
	}
	if left := len(plan) - len(restored); left > 0 {
		_, _ = fmt.Fprintf(a.out, "cancelled: %s not reached\n", core.Count(left, "target"))
	}
	if failed > 0 {
		return fmt.Errorf("%d targets did not open", failed)
	}
	return nil
}

func printRestored(out io.Writer, rs core.Restored) error {
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	for _, r := range rs {
		_, _ = fmt.Fprintf(w, "%s\t%s\t%s\n", r.Project, r.Target, r.Note())
	}
	return w.Flush()
}

// sessionLabel names a session by its id, and by its name when it has one.
func sessionLabel(s session.Session) string {
	if s.Name == "" {
		return s.ID
	}
	return fmt.Sprintf("%s (%s)", s.ID, s.Name)
}

// savesLastSeen says that a plain restore saves what a surface last saw
// before it opens it. A dead terminal ends no surface, so it names no end.
func savesLastSeen(s session.Session) string {
	return fmt.Sprintf("revier session restore saves what revier last saw at %s, and opens it", s.At.Local().Format("2006-01-02 15:04"))
}

// cmdSessionList lists the saved sessions, and names the one a plain restore
// opens. It surveys only when a surface left what it last saw, since only
// then can a plain restore open something no row holds.
func cmdSessionList(ctx context.Context, a *app, args []string) error {
	fs := flag.NewFlagSet("session list", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "emit the sessions as JSON")
	pos, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	if len(pos) > 0 {
		return errors.New("usage: revier session list [--json]")
	}
	all, err := session.List(a.stateRoot)
	if err != nil {
		return err
	}
	if *asJSON {
		return a.printJSON(all)
	}
	opens, pending, err := plainRestore(ctx, a)
	if err != nil {
		return err
	}
	if len(all) == 0 && !pending {
		_, _ = fmt.Fprintf(a.out, "no saved sessions. write one with revier session save\n")
		return nil
	}
	w := tabwriter.NewWriter(a.out, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(w, "ID\tREASON\tNAME\tPROJECTS\tTARGETS\tAGENTS")
	for _, s := range all {
		_, _ = fmt.Fprintf(w, "%s\t%s\t%s\t%d\t%d\t%d\n", s.ID, s.Reason.Text(), s.Name, len(s.Projects), s.Targets(), s.Agents())
	}
	if err := w.Flush(); err != nil {
		return err
	}
	// The newest row is not always what a plain restore opens: a project
	// closed saves too, and what a surface last saw is no row yet.
	switch {
	case pending:
		_, _ = fmt.Fprintln(a.out, savesLastSeen(opens))
	case opens.ID != "":
		_, _ = fmt.Fprintf(a.out, "revier session restore opens %s\n", opens.ID)
	}
	return nil
}

// plainRestore is the session a plain restore opens, as usecase.Opens finds
// it, and whether it is what a surface last saw. With no such snapshot it
// is the newest whole save, found with no survey.
func plainRestore(ctx context.Context, a *app) (session.Session, bool, error) {
	seen, err := session.LoadSeen(a.stateRoot)
	if errors.Is(err, session.ErrNoSession) {
		s, err := session.Load(a.stateRoot, "")
		if errors.Is(err, session.ErrNoSession) {
			return session.Session{}, false, nil
		}
		return s, false, err
	}
	if err != nil {
		return session.Session{}, false, err
	}
	s, pending, err := usecase.Opens(a.core, a.stateRoot, a.core.SurveyToRestore(ctx, a.projects, seen))
	if errors.Is(err, session.ErrNoSession) {
		return session.Session{}, false, nil
	}
	return s, pending, err
}
