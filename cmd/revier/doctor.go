package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"
	"unicode"

	"github.com/hk9890/revier/internal/adapter/gnome"
	"github.com/hk9890/revier/internal/adapter/hc"
	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/fsutil"
	"github.com/hk9890/revier/internal/shell"
	"github.com/hk9890/revier/internal/userunit"
	"github.com/hk9890/revier/pkg/revier"
)

// cmdDoctor reports each problem of config.toml, tags.md and the project files
// under its file, and what to do about it. It also warns about project files
// that name one checkout, which split its work across two names.
//
// Loading does not refuse a bad project file: it costs only itself, so doctor
// is the one place that answers "what is wrong with my configuration" in full
// (decisions/0085).
func cmdDoctor(out io.Writer, args []string) error {
	if len(args) != 0 {
		return errors.New("usage: revier doctor")
	}
	root, err := config.Root()
	if err != nil {
		return err
	}
	cfg, projects, err := config.Load(root)
	if err != nil {
		return err
	}

	sharedKeys, reasons := config.SharedKeyRefusals(projects, cfg.Inherited(), cfg.UI)
	// A tabwriter, as `revier list` uses, so the column is as wide as the
	// longest label under it. A fixed width fits `target "web"` and not
	// `target "worktree"`, and a target name has no length limit.
	w := tabwriter.NewWriter(out, 0, 0, 1, ' ', 0)
	bad := 0
	if problems := slices.Concat(hostProblems(cfg), cfg.Problems, sharedKeys, outsideProblems(cfg, projects)); len(problems) > 0 {
		bad++
		_, _ = fmt.Fprintf(out, "\n%s\n", config.File(root))
		for _, err := range problems {
			what := subject(err.Error())
			problemLine(w, what, what, err.Error())
		}
	}
	// A tags.md that does not parse costs its descriptions alone: every tag
	// still selects.
	if _, _, err := config.ReadTagDoc(root); err != nil {
		bad++
		_ = w.Flush()
		_, _ = fmt.Fprintf(out, "\n%s\n", config.TagDocFile(root))
		problemLine(w, "tags.md", config.TagDocFile(root), err.Error())
	}
	for n, p := range projects {
		refused := slices.Concat(p.StatusRefused, p.TagRefused, p.AgentRefused)
		if p.Invalid == nil && strings.Join(reasons[n], "") == "" && len(refused) == 0 {
			continue
		}
		bad++
		// Flushed per file, so one long target name does not widen the
		// column of every other file's report.
		_ = w.Flush()
		_, _ = fmt.Fprintf(out, "\n%s\n", p.File)
		if p.Invalid != nil {
			problemLine(w, "project", "", p.Invalid.Error())
		}
		for i, t := range p.Targets {
			// The column names the target, so the message need not
			// repeat it; every target refusal opens with its own name.
			what := fmt.Sprintf("target %q", t.Name)
			problemLine(w, what, what, reasons[n][i])
		}
		for _, err := range refused {
			what := subject(err.Error())
			problemLine(w, what, what, err.Error())
		}
	}
	_ = w.Flush()

	_, _ = fmt.Fprintf(out, "\n%s, %s with problems\n", core.Count(len(projects), "project"), core.Count(bad, "file"))
	ctx, cancel := context.WithTimeout(context.Background(), commandWait)
	defer cancel()
	rt := newRuntime()
	if err := rt.Probe(ctx); err != nil {
		bad++
		why, fix := err.Error(), ""
		if u, ok := errors.AsType[*hc.Unusable](err); ok {
			why, fix = u.Why, "\n  fix: "+u.Fix
		}
		_, _ = fmt.Fprintf(out, "no workspace opens: %s%s\n", why, fix)
	} else {
		// Not a problem: which view shows hc depends on the machine, and
		// nothing else says so. A selection that fails says nothing here:
		// every other command reports it.
		if view, err := selectHost(ctx, "view", cfg.Hosts.View, defaultViewOrder, viewAdapters(rt)); err == nil {
			_, _ = fmt.Fprintln(out, shownBy(view))
		}
		// Not a problem either: the core runs while the user is logged in,
		// and the logout that ends the last session ends it.
		if line := coreLifetime(ctx); line != "" {
			_, _ = fmt.Fprintln(out, line)
		}
	}
	// Not a problem: the button is no way to reach a project, and the
	// configuration loads without it.
	panelCtx, panelCancel := context.WithTimeout(ctx, keyBinderWait)
	for _, line := range panelNotes(panelCtx, doctorPanel(panelCtx)) {
		_, _ = fmt.Fprintln(out, line)
	}
	panelCancel()
	// Not a problem: a file of the assistant's name is the user's own
	// assistant, and alt+a raises it from then on.
	if i := slices.IndexFunc(projects, func(p core.Project) bool { return p.Name == config.Assistant }); i >= 0 {
		_, _ = fmt.Fprintf(out, "note: %s replaces the built-in config assistant; delete the file to bring it back\n", projects[i].File)
	}
	// Not a problem: a removed key changes nothing, and the file loads whole.
	for _, removed := range cfg.Removed {
		_, _ = fmt.Fprintf(out, "note: %s: %s\n", config.File(root), removed)
	}
	// A warning, not a problem: the exit status stays what the problems make
	// it.
	for _, d := range duplicates(projects) {
		_, _ = fmt.Fprintf(out, "warning: %s name one directory, %s; keep one file, delete the others:\n", core.Count(len(d.files), "project file"), d.dir)
		for _, file := range d.files {
			_, _ = fmt.Fprintf(out, "  %s\n", file)
		}
	}
	if bad > 0 {
		// Exit 1, so a script that checks the configuration can act on it.
		// Nothing is printed by the caller: the report above is the message.
		return problemsFound{count: bad}
	}
	return nil
}

// duplicate is two or more project files that name one directory, and the
// files.
type duplicate struct {
	dir   string
	files []string
}

// duplicates is each group of projects whose paths resolve to one directory. A
// relative path is left out: the directory it names depends on where doctor
// runs.
func duplicates(projects []core.Project) []duplicate {
	var dirs []string
	files := map[string][]string{}
	for _, p := range projects {
		if !filepath.IsAbs(p.Path) {
			continue
		}
		dir := fsutil.RealPath(p.Path)
		if files[dir] == nil {
			dirs = append(dirs, dir)
		}
		files[dir] = append(files[dir], p.File)
	}
	var out []duplicate
	for _, dir := range dirs {
		if len(files[dir]) > 1 {
			out = append(out, duplicate{dir: dir, files: files[dir]})
		}
	}
	return out
}

// outsideProblems is each agent key that fails at every press outside a
// workspace, because the agent it runs there cannot run in no project. kitty's
// own new tab hides the failure, so doctor says it; every other command does
// not, since the configuration loaded whole. A key `revier setup install` does
// not write is never pressed, so it is left out; with a trigger key that does
// not parse, install writes none.
func outsideProblems(cfg *config.Config, projects []core.Project) []error {
	trigger, err := cfg.TriggerKey()
	if err != nil {
		return nil
	}
	var errs []error
	for _, k := range core.InstalledTermKeys(cfg.TermKeys(), projects, trigger) {
		if k.Shell || k.Close {
			continue
		}
		if err := cfg.OutsideKey(k.Agent).Refusal(); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", k.Label, err))
		}
	}
	return errs
}

// subject is what a refusal of config.toml or of a status table is about,
// which is the column: the opening up to the name it quotes, as in `target
// "c"`, or else up to the first colon. Some refusals put a colon after the
// name and some do not, `target "c": key ...` and `target "c" command has no
// run argv`, so a cut at the colon alone would take the whole of the second as
// the column.
func subject(msg string) string {
	kind, rest, _ := strings.Cut(msg, " ")
	if name, err := strconv.QuotedPrefix(rest); err == nil {
		return kind + " " + name
	}
	what, _, _ := strings.Cut(msg, ":")
	return what
}

// problemLine prints one problem and its advice under a column naming what
// the problem is about. The file path is already the heading, so it is
// stripped from the message, and so is strip: the opening a target's
// refusals repeat, which the column has just printed.
func problemLine(out io.Writer, what, strip, msg string) {
	for _, line := range strings.Split(msg, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		_, _ = fmt.Fprintf(out, "  %s\t%s\n", what, trimName(strip, trimPath(line)))
		if fix := advise(line); fix != "" {
			_, _ = fmt.Fprintf(out, "  \tfix: %s\n", fix)
		}
		what = ""
	}
}

// trimName drops the opening a refusal repeats, with the colon that some of
// them carry and some do not: `target "web": launch[1]: ...` and `target
// "web" window realization has an empty match` are both the target's own
// name, and both would otherwise print it twice.
func trimName(strip, line string) string {
	if strip == "" {
		return line
	}
	if rest, ok := strings.CutPrefix(line, strip+": "); ok {
		return rest
	}
	if rest, ok := strings.CutPrefix(line, strip+" "); ok {
		return rest
	}
	return line
}

// trimPath drops the leading "<file>: " every loading error carries, because
// the report has already printed the file as its heading.
func trimPath(line string) string {
	if i := strings.Index(line, ".toml: "); i >= 0 {
		return line[i+len(".toml: "):]
	}
	return line
}

// advise is what to do about a problem. It matches on the message rather than
// on a typed error because these are the few refusals a user actually meets,
// and each one already says precisely what is wrong; the advice only says
// which edit answers it. A problem with no entry prints its message alone.
func advise(msg string) string {
	switch {
	case strings.Contains(msg, `contains ":", which separates`),
		strings.Contains(msg, "contains whitespace or a control character"):
		return renameFix(msg)
	case strings.Contains(msg, "renders to an empty argument"):
		return "give the project the field the template reads, or drop the argument from the target"
	case strings.Contains(msg, "no target is marked home"):
		return "mark the workspace target `home = true`"
	case strings.Contains(msg, "is marked home, and an earlier target already is"):
		return "leave `home = true` on one target only"
	case strings.Contains(msg, "has an empty match"):
		return "give the realization a `match` that names the instance it finds"
	case strings.Contains(msg, "two tables stand at this place"):
		return "delete one of the two tables"
	case strings.Contains(msg, "declared twice"):
		return "rename one of the two, or delete the duplicate table"
	case strings.Contains(msg, "is no key name"):
		return "correct the key, such as `ctrl-shift-o`: after the modifiers stands a letter from a to z, a digit, f1-f24 or a GNOME key name such as `space`"
	case strings.Contains(msg, "ui.trigger_key share key"):
		return "give the target another key, or set another `trigger_key` in [ui]"
	case strings.Contains(msg, "share key"):
		return "give one of the two another key, or leave it without one"
	case strings.Contains(msg, "runtime realization has no name"):
		return "give the runtime realization the `name` its match finds"
	case strings.Contains(msg, "project has no path"):
		return "add `path = \"...\"`"
	case strings.Contains(msg, "declares no realization"):
		return "give the target a `[target.window]` or `[target.runtime]` table"
	case strings.Contains(msg, "error parsing regexp"):
		return "fix the `match` pattern; the message names the part that does not parse"
	case strings.Contains(msg, "reads a project template, and no project holds"):
		return "drop the template from the agent's command, or set `outside` in [terminal] to \"tab\""
	case strings.Contains(msg, "template:"):
		return "fix the template; the message names what does not parse or evaluate"
	case strings.Contains(msg, "name is not read"):
		return "delete the `name = ...` line; the file name is the project's name"
	case strings.Contains(msg, "incompatible types"):
		// The decoder's line prefix is on this message too, and the file
		// is valid TOML: only the value is of the wrong type.
		return "give the key a value of the type the message names, for example a string in quotes"
	case strings.Contains(msg, "toml: line"):
		return "the file is not valid TOML; the message names the line"
	}
	return ""
}

// renameFix is the rename that answers a refused project name, with the name
// taken from the message and quoted so that it copies into a shell as one
// word. The new name is the user's to choose. A name with a control
// character gets no fix: printed, its bytes would act on the terminal, and
// the line would not be the name. A name that starts with a dash follows
// `--`, so that it is not read as a flag.
func renameFix(msg string) string {
	_, rest, _ := strings.Cut(msg, `project name "`)
	quoted, err := strconv.QuotedPrefix(`"` + rest)
	if err != nil {
		return ""
	}
	name, _ := strconv.Unquote(quoted)
	if strings.IndexFunc(name, func(r rune) bool { return !unicode.IsPrint(r) }) >= 0 {
		return ""
	}
	if strings.HasPrefix(name, "-") {
		name = "-- " + shell.Quote(name)
	} else {
		name = shell.Quote(name)
	}
	return "rename the project: revier rename " + name + " <new name>"
}

// problemsFound is a doctor run that found problems: count is the files with
// problems, and one more for an hc revier cannot use. It ends the
// command with status 1 and no further message, because the report is the
// message, and it is logged as the outcome it is and not as a failure.
type problemsFound struct{ count int }

func (e problemsFound) Error() string {
	return core.Count(e.count, "problem")
}

// shownBy says which view shows hc, as [hosts] selects it on this machine.
func shownBy(view revier.View) string {
	if view == nil {
		return "runtime hc is shown by no view: nothing is focused; revier open --attach puts a terminal on a workspace"
	}
	return fmt.Sprintf("runtime hc is shown by the %s view", view.Name())
}

// doctorPanel is the top-bar button doctor reads, nil where this machine
// has none. A variable, so a test reads a fake shell and no test reads the
// user's.
var doctorPanel = func(ctx context.Context) revier.ShellPanel {
	p := &gnome.ShellPanel{}
	if p.Probe(ctx) != nil {
		return nil
	}
	return p
}

// panelNotes is what doctor says of the top-bar button where it is
// installed and is not as `revier setup install` leaves it, or does not
// show: nothing where it is not installed, where the user switched it off,
// or where the read fails, which `revier setup status` reports. Where the
// shell loads no extension of the user's it does not advise an install,
// which refuses that shell.
func panelNotes(ctx context.Context, panel revier.ShellPanel) []string {
	if panel == nil {
		return nil
	}
	r, err := (&core.Core{ShellPanel: panel}).ShellPanelReport(ctx)
	if err != nil || r.Status == core.ShellPanelMissing || r.State.Disabled {
		return nil
	}
	var notes []string
	if r.Status == core.ShellPanelStale && !r.State.UserExtensionsOff {
		notes = append(notes, "top-bar button: not as this revier installs it; run revier setup install")
	}
	switch {
	case r.State.UserExtensionsOff:
		notes = append(notes, "top-bar button: the shell's settings switch off every extension of yours, so it does not show")
	case r.NextLogin() && r.State.LoadedOld:
		notes = append(notes, "top-bar button: the shell read an older copy; log out and in to run this one")
	case r.NextLogin():
		notes = append(notes, "top-bar button: shows from the next login")
	case r.State.Enabled && r.State.Loaded != revier.ShellPanelActive:
		notes = append(notes, fmt.Sprintf("top-bar button: the shell says the extension is %s", r.State.Loaded))
	}
	return notes
}

// coreLifetime says that the hc core ends with the user's last login
// session, and every agent in it, where the user's service manager, which
// runs the core, does not linger; "" otherwise.
func coreLifetime(ctx context.Context) string {
	if lingers, known := userunit.Outlives(ctx); !known || lingers {
		return ""
	}
	return "the hc core stops at your last logout, and every agent with it; run loginctl enable-linger to keep it running"
}
