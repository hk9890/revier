package tui

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"slices"
	"time"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/hk9890/revier/internal/app"
	"github.com/hk9890/revier/internal/checkout"
	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/pkg/revier"
)

// The surface holds prepared projects until a raise reads the files again. A
// project the surface itself changed - written on the project screen, or
// removed - is the exception: that change is the one it knows about, so it
// applies it at once.

// clonedMsg follows the clone Enter started for a project whose directory is
// missing; the home target opens once it succeeds. project is the project as
// the clone started.
type clonedMsg struct {
	project   core.Project
	err       error
	cancelled bool // the clone was ended before git was done: by del, or by the surface's end
}

// highlighted is the prepared project under the cursor.
func (m Model) highlighted() (core.Project, bool) {
	v, ok := m.selected()
	if !ok {
		return core.Project{}, false
	}
	return m.project(v.Project.Name)
}

// replaceProject puts p where the project called name was. A rename changes
// the name, and the cursor stays on the project: a query the new name does not
// match goes, as it would hide the project.
func (m *Model) replaceProject(name revier.ProjectName, p core.Project) {
	// New lists, not writes into the old ones: a survey still running reads
	// the old list on another goroutine.
	projects := slices.Clone(m.projects)
	views := m.views
	// A rename onto the built-in's name takes its place.
	if name != p.Name && slices.ContainsFunc(projects, func(q core.Project) bool { return q.Name == p.Name && config.IsBuiltin(q) }) {
		projects = without(projects, p.Name)
		views, m.report.Views = withoutView(views, p.Name), withoutView(m.report.Views, p.Name)
	}
	for i := range projects {
		if projects[i].Name == name {
			projects[i] = p
		}
	}
	// A rename away from it gives the place back.
	if m.assistant.Name != "" {
		projects = config.WithBuiltin(projects, m.assistant)
	}
	m.projects, m.views = projects, m.rewritten(views, name, p)
	m.report.Views = slices.Clone(m.report.Views)
	for i, v := range m.report.Views {
		if v.Project.Name == name {
			m.report.Views[i] = surveyedAs(v, p)
		}
	}
	m.writes++
	m.setKeys()
	m.keepListed(p.Name)
	m.reloadViews()
	if m.before == name {
		m.before = p.Name
	}
	m.selectListed(p.Name)
}

// selectListed puts the cursor on the project. A query that hides it goes.
func (m *Model) selectListed(name revier.ProjectName) {
	if !m.selectName(name) && m.filter != "" {
		m.setFilter("")
		m.selectName(name)
	}
}

// withoutView is views without the one of the project called name.
func withoutView(views []revier.ProjectView, name revier.ProjectName) []revier.ProjectView {
	return slices.DeleteFunc(slices.Clone(views), func(v revier.ProjectView) bool { return v.Project.Name == name })
}

// rewritten is the views with the one of the project called name as its file
// was just written.
func (m Model) rewritten(views []revier.ProjectView, name revier.ProjectName, p core.Project) []revier.ProjectView {
	out := slices.Clone(views)
	for i := range out {
		if out[i].Project.Name == name {
			out[i] = m.provisional(out[i], p)
		}
	}
	return out
}

// surveyedAs is v, what the last survey said of a project, with its file as p:
// under its new name, and without what the survey said of a target that is gone,
// so that one added later under its name is not taken for it.
func surveyedAs(v revier.ProjectView, p core.Project) revier.ProjectView {
	v.Project = p.Project
	v.Targets = slices.DeleteFunc(slices.Clone(v.Targets), func(tv revier.TargetView) bool {
		return !slices.ContainsFunc(p.Targets, func(t revier.Target) bool { return t.Name == tv.Name })
	})
	return v
}

// provisional is the view of a project as its file was just written, until
// the next survey answers: the row the survey found for a target the file
// still declares, the row the file alone gives for one it now declares, and the
// file's own reason. A target the file no longer declares has no row to run.
func (m Model) provisional(v revier.ProjectView, p core.Project) revier.ProjectView {
	found := map[revier.TargetName]revier.TargetView{}
	for _, tv := range v.Targets {
		found[tv.Name] = tv
	}
	file := m.core.Unsurveyed([]core.Project{p})[0]
	for i, t := range file.Targets {
		if tv, ok := found[t.Name]; ok {
			tv.Key = t.Key
			file.Targets[i] = tv
		}
	}
	v.Project, v.Targets, v.Invalid = file.Project, file.Targets, file.Invalid
	return v
}

// askDelete is alt+del: it deletes what the configuration holds of the row
// under the cursor. On the list that is the project's file. In the pane it
// is a target's entry in the project file; a target of config.toml is every
// project's, and an agent is in no file. What is open of it closes first, as
// del closes it, so no window outlives the only entry that can reach it; what
// is not open is deleted after a y.
func (m Model) askDelete() (tea.Model, tea.Cmd) {
	v, ok := m.selected()
	if !ok {
		return m, nil
	}
	m.err = nil
	switch m.focus {
	case focusTargets:
		return m.askDropTarget(v)
	case focusAgents:
		m.err = errors.New("an agent is in no file; del closes it")
		return m, nil
	}
	// A project in no file has nothing to delete, and a close first would
	// end in nothing.
	if p, ok := m.project(v.Project.Name); ok && p.File == "" {
		m.err = fmt.Errorf("%w; del closes it", m.inNoFile(p.Name))
		return m, nil
	}
	// Before a survey looked for the project, its view is the file's alone, and
	// says nothing about what is open.
	if m.looked(v.Project.Name) && m.openHere(v) {
		// A close cannot reach what of the project runs unknown, so a delete
		// that closes first is refused for it too.
		if err := cmp.Or(m.unanswered(string(v.Project.Name), true, v.Targets...), core.RefuseUnsettled(v, m.settled(), "deleting")); err != nil {
			m.err = err
			return m, nil
		}
		return m.closeRow(v.Project.Name, core.CloseRow{}, string(v.Project.Name), true)
	}
	if err := m.refuseDelete(v); err != nil {
		m.err = err
		return m, nil
	}
	m.confirm = v.Project.Name
	return m, nil
}

// looked reports a project that a survey looked for. One written or found in the
// files since then can run, and nothing says so yet.
func (m Model) looked(name revier.ProjectName) bool {
	return covers(m.report.Views, name)
}

// lookedFor is looked for one target of a project.
func (m Model) lookedFor(project revier.ProjectName, target revier.TargetName) bool {
	return slices.ContainsFunc(m.report.Views, func(v revier.ProjectView) bool {
		return v.Project.Name == project && hasTarget(v, target)
	})
}

func covers(views []revier.ProjectView, name revier.ProjectName) bool {
	return slices.ContainsFunc(views, func(v revier.ProjectView) bool { return v.Project.Name == name })
}

func hasTarget(v revier.ProjectView, name revier.TargetName) bool {
	return slices.ContainsFunc(v.Targets, func(t revier.TargetView) bool { return t.Name == name })
}

// settledFor is s for a change to the project of v: not surveyed while the last
// survey r holds not all of it.
func settledFor(s core.Settled, r core.Report, v revier.ProjectView) core.Settled {
	i := slices.IndexFunc(r.Views, func(o revier.ProjectView) bool { return o.Project.Name == v.Project.Name })
	s.Surveyed = i >= 0 && !slices.ContainsFunc(v.Targets, func(tv revier.TargetView) bool {
		return holdable(tv) && !hasTarget(r.Views[i], tv.Name)
	})
	return s
}

// holdable reports a target that a host here can hold open, so that a survey has
// something to look for.
func holdable(tv revier.TargetView) bool { return tv.Available && !tv.Command }

// inNoFile refuses an edit or a delete of a project that no file declares.
func (m Model) inNoFile(name revier.ProjectName) error {
	if m.isAssistant(name) {
		return fmt.Errorf("%s is built in and in no file", name)
	}
	return fmt.Errorf("%s is in no file", name)
}

// askDropTarget is alt+del on a target row: its entry in the project file
// goes, once the target is closed.
func (m Model) askDropTarget(v revier.ProjectView) (tea.Model, tea.Cmd) {
	rows := m.targetRows()
	if m.tcursor >= len(rows) {
		return m, nil
	}
	row := rows[m.tcursor]
	name := row.target.Name
	p, ok := m.project(v.Project.Name)
	if !ok || p.File == "" {
		return m, nil
	}
	text, err := config.ReadProject(p.File, m.usable)
	if err != nil {
		m.err = err
		return m, nil
	}
	i := slices.IndexFunc(text.Targets, func(pt config.ProjectTarget) bool { return pt.Target.Name == name })
	switch {
	case i < 0:
		err = fmt.Errorf("target %q is in no file", name)
	case text.Targets[i].Source == config.FromShared:
		err = fmt.Errorf("target %q is config.toml's, shared by every project; the config screen changes it", name)
	case text.Targets[i].Source == config.Overridden:
		err = fmt.Errorf("target %q is config.toml's, shared by every project; the project screen drops this project's changes to it", name)
	default:
		// Asked before anything closes: a delete the file refuses must not
		// cost the windows and agents the close ends first.
		err = config.CanRemoveProjectTarget(p.File, name, m.usable)
	}
	if err != nil {
		m.err = err
		return m, nil
	}
	open, err := m.targetOpen(v.Project.Name, row.target)
	switch {
	case err != nil:
		m.err = err
	case open:
		return m.closeRow(v.Project.Name, core.CloseRow{Target: name}, string(name), true)
	default:
		m.confirm, m.ctarget = v.Project.Name, name
	}
	return m, nil
}

// targetOpen reports a target running here, by the last survey or by where
// state says it landed. It refuses while that is not known: before a survey
// looked for the target, while its host cannot list, or while its window is still to
// appear.
func (m Model) targetOpen(project revier.ProjectName, tv revier.TargetView) (bool, error) {
	switch {
	case holdable(tv) && !m.lookedFor(project, tv.Name):
		return false, fmt.Errorf("no survey has looked for %s yet; wait for it before deleting it", tv.Name)
	case tv.Unknown != "":
		return false, m.unanswered(string(tv.Name), true, tv)
	case m.pending.Pending(m.now()) && m.pending.Project == project && m.pending.Target == tv.Name:
		return false, fmt.Errorf("%s is coming up; wait for its window before deleting it", tv.Name)
	}
	ref, bound := m.bound[project][tv.Name]
	return !tv.Ref.IsZero() || (bound && m.core.HostHere(ref.Host)), nil
}

// confirmDelete takes the key that answers the question. Only "y" deletes,
// and ctrl+c quits, as on every screen; every other key keeps the project and
// is not acted on, so a stray Enter cannot fall through and open what the
// user just declined to delete.
func (m Model) confirmDelete(msg keyPress) (tea.Model, tea.Cmd) {
	name, target := m.confirm, m.ctarget
	m.confirm, m.ctarget = "", ""
	if key.Matches(msg, m.keys.Quit) {
		return m, tea.Quit
	}
	if msg.String() != "y" {
		return m, nil
	}
	// Asked again: a survey may have arrived between the question and the
	// answer, and the target or the project may have started since.
	if target != "" {
		if err := m.refuseStartedTarget(name, target); err != nil {
			m.err = err
			return m, nil
		}
		m.err = m.removeTarget(name, target)
		return m, nil
	}
	for _, v := range m.views {
		if v.Project.Name == name {
			if err := m.refuseDelete(v); err != nil {
				m.err = err
				return m, nil
			}
		}
	}
	m.err = m.removeProject(name)
	return m, nil
}

// removeProject deletes the project's file, and the project from the surface.
func (m *Model) removeProject(name revier.ProjectName) error {
	p, ok := m.project(name)
	if !ok || p.File == "" {
		return nil
	}
	if err := app.DeleteProject(m.core.Ledger, p); err != nil {
		return err
	}
	was := m.projects
	// A file of the built-in's name gives its place back.
	m.projects = without(m.projects, name)
	m.writes++
	if m.assistant.Name != "" {
		m.projects = config.WithBuiltin(m.projects, m.assistant)
	}
	m.views, m.report.Views = withoutView(m.views, name), withoutView(m.report.Views, name)
	m.setKeys()
	m.reloadViews()
	// The file's directories give way from their middle, so the name of the
	// file deleted stays in the footer. A note after it takes the file's place.
	if after := joined(rekeyedBy(m.surface(), was, m.projects), m.said); after != "" {
		rest := joined(": deleted", after)
		m.said = m.nameBeside(string(name), rest) + rest
		return nil
	}
	said := string(name) + ": deleted "
	m.said = said + elide(config.ContractHome(p.File), m.help.Width()-1-lipgloss.Width(said))
	return nil
}

// removeTarget deletes the target's entry in the project's file.
func (m *Model) removeTarget(name revier.ProjectName, target revier.TargetName) error {
	p, ok := m.project(name)
	if !ok {
		return nil
	}
	written, err := config.RemoveProjectTarget(p.File, target, m.usable)
	if err != nil {
		return err
	}
	// Logs "target deleted" with project, target and path, the project's
	// file.
	slog.Info("target deleted", "project", name, "target", target, "path", p.File)
	was := m.projects
	m.replaceProject(name, written)
	m.said = joined(rekeyedBy(m.surface(), was, m.projects), m.said)
	m.tcursor = clampRow(m.tcursor, len(m.targetRows()))
	return nil
}

// refuseDelete refuses deleting a project while its clone runs, or while
// anything of it runs here in the terminal, as core.RefuseDelete says.
func (m Model) refuseDelete(v revier.ProjectView) error {
	if err := stillCloning(m.cloning, v.Project.Name); err != nil {
		return err
	}
	return cmp.Or(m.unanswered(string(v.Project.Name), true, v.Targets...), m.core.RefuseDelete(v, settledFor(m.settled(), m.report, v)))
}

// settled is what the surface knows of what runs here beside its views.
func (m Model) settled() core.Settled {
	return core.Settled{Surveyed: m.surveyed, Bound: m.bound, Launch: m.pending, Late: m.late}
}

// refuseStartedTarget refuses deleting the entry of a target that runs, or
// may, by the survey that answered since the question.
func (m Model) refuseStartedTarget(project revier.ProjectName, target revier.TargetName) error {
	for _, v := range m.views {
		if v.Project.Name != project {
			continue
		}
		for _, tv := range v.Targets {
			if tv.Name != target {
				continue
			}
			open, err := m.targetOpen(project, tv)
			if err == nil && open {
				err = fmt.Errorf("%s is running; alt+del closes it before deleting it", target)
			}
			return err
		}
	}
	return nil
}

// openHere reports a project with anything open that a close here reaches.
func (m Model) openHere(v revier.ProjectView) bool {
	return m.core.RunsHere(v, m.bound[v.Project.Name])
}

func without(projects []core.Project, name revier.ProjectName) []core.Project {
	out := make([]core.Project, 0, len(projects))
	for _, p := range projects {
		if p.Name != name {
			out = append(out, p)
		}
	}
	return out
}

// uncovered carries the rows of projects the survey did not cover. A survey
// started before a project was written answers after it, from the list it began
// with, and would otherwise take the new row off the screen - and the cursor
// with it - until the next refresh answered.
func (m Model) uncovered(views []revier.ProjectView) []revier.ProjectView {
	covered := make(map[revier.ProjectName]bool, len(views))
	for _, v := range views {
		covered[v.Project.Name] = true
	}
	out := views
	for _, v := range m.views {
		if !covered[v.Project.Name] {
			out = append(out, v)
		}
	}
	return out
}

// known drops the views of projects the surface no longer holds. A survey
// started before a delete answers after it, and would otherwise put the
// deleted row back for a refresh.
func (m *Model) known(views []revier.ProjectView) []revier.ProjectView {
	names := make(map[revier.ProjectName]bool, len(m.projects))
	for _, p := range m.projects {
		names[p.Name] = true
	}
	out := make([]revier.ProjectView, 0, len(views))
	for _, v := range views {
		if names[v.Project.Name] {
			out = append(out, v)
		}
	}
	return out
}

// deletePrompt is the footer while a delete waits for its answer. It names
// the file, because the file is what goes or changes. The keys it asks for
// stay on the line: where the note does not fit, its path gives way in the
// middle, and its words stay whole. Where even they do not fit the note goes,
// and then the hints take their short form, and last the question is cut.
func (m Model) deletePrompt() string {
	th, width := *m.theme, m.help.Width()
	question := "delete " + string(m.confirm)
	if m.ctarget != "" {
		question = fmt.Sprintf("delete target %q of %s", m.ctarget, m.confirm)
	}
	head := " " + question + "? "
	hints := keyHints(th, keyHint{"y", "delete"}, keyHint{"any other key", "keep"})
	does, file := dropNote(m.projects, m.confirm, m.ctarget)
	room := width - lipgloss.Width(head+does+"   "+hints)
	// elide needs four cells, and a path cut to fewer says nothing.
	if file != "" && room >= min(lipgloss.Width(file), 8) {
		return th.Attention.Render(head+does+" "+elide(file, room)+"  ") + hints
	}
	if lipgloss.Width(head+hints) > width {
		hints = keyHints(th, keyHint{"y", "delete"}, keyHint{"", "else keep"})
	}
	if over := lipgloss.Width(head+hints) - width; over > 0 {
		head = " " + ellipsis(question+"?", lipgloss.Width(question)+1-over) + " "
	}
	return th.Attention.Render(head) + hints
}

// dropNote says what deleting the project, or its target when one is named,
// changes on disk: what it does to the file, and the file. The parts are
// apart, so a line too narrow cuts the path and keeps the words.
func dropNote(projects []core.Project, name revier.ProjectName, target revier.TargetName) (does, file string) {
	p, ok := core.ProjectNamed(projects, name)
	if !ok {
		return "", ""
	}
	if target != "" {
		does = "removes it from"
	} else {
		does = "removes"
	}
	return does, config.ContractHome(p.File)
}

// clone runs the clone of a project whose directory is missing, and opens
// the home target once it is done. The surface stays up while it runs and the
// footer names it: what git and revier say goes nowhere near the screen the
// surface draws on. A failure carries git's reason in its error, and the log
// has every clone (checkout.Ensure). One clone runs at a time: a second Enter
// on the same project would only wait for the first. A clone of another revier
// is waited for (app.Clone).
//
// git ends when the surface does (WithLife), or when del on the project's row
// cancels the clone (cancelClone).
func (m Model) clone(p core.Project) (Model, tea.Cmd) {
	if m.cloning != "" {
		m.err = stillCloning(m.cloning, m.cloning)
		return m, nil
	}
	m.cloning, m.cloneErrands = p.Name, m.errands
	ctx, stop := context.WithCancel(m.life)
	m.stopClone = stop
	ledger := m.core.Ledger
	spin := m.startSpin()
	return m, tea.Batch(func() tea.Msg {
		_, err := app.Clone(ctx, ledger, p.Project, io.Discard)
		return clonedMsg{project: p, err: err, cancelled: ctx.Err() != nil || checkout.Cancelled(ctx, err)}
	}, spin)
}

// onClone reports the cursor on the row of the project whose clone runs, and
// the clone not yet asked to end: del there cancels it.
func (m Model) onClone() bool {
	if m.stopClone == nil || m.agents.shown || m.focus != focusList {
		return false
	}
	v, ok := m.selected()
	return ok && v.Project.Name == m.cloning
}

// cancelClone ends the clone that runs, or its wait for the clone of another
// revier. git is sent SIGTERM and ends as checkout.Ensure says; the footer says
// so until it has.
func (m Model) cancelClone() Model {
	m.stopClone()
	m.stopClone = nil
	return m
}

// stillCloning refuses what would touch the folder or the file of project
// while its clone runs, and is nil for every other project. git fills the
// folder from the clone's start: a target or a restore would start
// in a checkout that is half there, and a delete, a rename or a new path
// would leave git filling a folder that no project file names. A start in a
// folder that another revier's clone fills is the core's to refuse
// (core.MissingCheckout).
func stillCloning(cloning, project revier.ProjectName) error {
	if cloning == "" || project != cloning {
		return nil
	}
	return fmt.Errorf("%s is still cloning; wait for it, or del on its row cancels it", project)
}

// cloneRefused is stillCloning of the project under the cursor, put in the
// footer: a press that would start something in its folder ends there.
func (m Model) cloneRefused() (Model, bool) {
	v, ok := m.selected()
	if !ok {
		return m, false
	}
	if err := stillCloning(m.cloning, v.Project.Name); err != nil {
		m.err = err
		return m, true
	}
	return m, false
}

// cloneFail is a clone that failed: the URL and the path it was for, why,
// and whether git ran, so that Enter may give another answer.
type cloneFail struct {
	url, path, why string
	ran            bool
}

// cloned is the end of a clone. A failure is named in the footer. Its reason is
// kept for the detail pane, which otherwise keeps offering the same Enter.
//
// A clone that succeeds opens the home target of the project as it is now:
// the file may have changed or gone while git ran. It opens nothing while a
// shutdown, a close or a restore runs, which would close it again or count
// it wrong, nor while a quit waits, nor when the project is gone or no longer
// opens here, nor when del cancelled it after git was done; the footer says the clone is done,
// and Enter opens it.
func (m Model) cloned(msg clonedMsg) (tea.Model, tea.Cmd) {
	m.cloning = ""
	if m.stopClone != nil {
		m.stopClone()
		m.stopClone = nil
	}
	m.cloneFailed = maps.Clone(m.cloneFailed)
	// A clone del cancelled is no failure: the pane offers Enter to clone
	// as it did before it started. git may have been done before the cancel
	// came; the clone stands, and opens nothing the user cancelled.
	if msg.cancelled && msg.err != nil {
		m.said = "the clone of " + string(msg.project.Name) + " is cancelled; Enter clones it again"
		return m, nil
	}
	if msg.cancelled {
		delete(m.cloneFailed, msg.project.Name)
		m.said = string(msg.project.Name) + " is cloned; Enter opens it"
		return m, nil
	}
	if msg.err != nil {
		if m.cloneFailed == nil {
			m.cloneFailed = map[revier.ProjectName]cloneFail{}
		}
		f := cloneFail{url: msg.project.GitURL, path: msg.project.Path, why: msg.err.Error()}
		var ce *checkout.CloneError
		if errors.As(msg.err, &ce) {
			f.why, f.ran = ce.Reason, true
		}
		m.cloneFailed[msg.project.Name] = f
		m.err = fail("clone", msg.project.Name, msg.err)
		return m, nil
	}
	delete(m.cloneFailed, msg.project.Name)
	p, ok := m.project(msg.project.Name)
	if !ok {
		m.said = string(msg.project.Name) + " is cloned; its project file is gone, so nothing opens"
		return m, nil
	}
	if m.walking() || m.quits {
		m.said = string(p.Name) + " is cloned; Enter opens it"
		return m, nil
	}
	home, _ := p.Home()
	// The clone made the directory, so only a file that changed since can
	// make this anything but a go: a path that moved, a home that went.
	if open, err := core.Open(p, func() (bool, error) { return false, nil }); err != nil || open != core.OpenGo {
		m.said = string(p.Name) + " is cloned; Enter opens it"
		return m, nil
	}
	// The go is the Enter's: a press or a raise since it is the user's next
	// errand, as after any go. Its sign goes on from the clone's.
	cmd := m.goTargetPressed(p, home.Name, m.cloneErrands, time.Time{})
	return m, cmd
}

// lastClone is the last clone of p that failed, when it was for the git_url
// and the path p has now: a corrected file is cloned afresh.
func (m Model) lastClone(p revier.Project) (cloneFail, bool) {
	f, ok := m.cloneFailed[p.Name]
	if !ok || f.url != p.GitURL || f.path != p.Path {
		return cloneFail{}, false
	}
	return f, true
}
