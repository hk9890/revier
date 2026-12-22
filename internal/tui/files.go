package tui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"slices"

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
// the name, and the cursor stays on the project.
func (m *Model) replaceProject(name revier.ProjectName, p core.Project) {
	// New lists, not writes into the old ones: a survey still running reads
	// the old list on another goroutine.
	projects := slices.Clone(m.projects)
	views, local := m.views, m.local.Views
	// A rename onto the built-in's name takes its place.
	if name != p.Name && slices.ContainsFunc(projects, func(q core.Project) bool { return q.Name == p.Name && config.IsBuiltin(q) }) {
		projects = without(projects, p.Name)
		views, local = withoutView(views, p.Name), withoutView(local, p.Name)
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
	// The last survey of this machine takes the change as the rows do: the
	// next answer of the linked hosts is laid over it, and would otherwise
	// put the project back as it was before its file was written.
	m.projects, m.views, m.local.Views = projects, rewritten(views, name, p), rewritten(local, name, p)
	m.setKeys()
	m.keepListed(p.Name)
	m.reloadViews()
	m.selectName(p.Name)
}

// withoutView is views without the one of the project called name.
func withoutView(views []revier.ProjectView, name revier.ProjectName) []revier.ProjectView {
	return slices.DeleteFunc(slices.Clone(views), func(v revier.ProjectView) bool { return v.Project.Name == name })
}

// rewritten is the views with the one of the project called name as its file
// was just written.
func rewritten(views []revier.ProjectView, name revier.ProjectName, p core.Project) []revier.ProjectView {
	out := slices.Clone(views)
	for i := range out {
		if out[i].Project.Name == name {
			out[i] = provisional(out[i], p)
		}
	}
	return out
}

// provisional is the view of a project as its file was just written, until
// the next survey answers: the row the survey found for a target the file
// still declares, a bare row for one it now declares, the attached windows,
// and the file's own reason. A target the file no longer declares has no row
// to run.
func provisional(v revier.ProjectView, p core.Project) revier.ProjectView {
	found := map[revier.TargetName]revier.TargetView{}
	var attached []revier.TargetView
	for _, tv := range v.Targets {
		if tv.Attached {
			attached = append(attached, tv)
			continue
		}
		found[tv.Name] = tv
	}
	targets := make([]revier.TargetView, 0, len(p.Targets)+len(attached))
	for _, t := range p.Targets {
		tv, ok := found[t.Name]
		if !ok {
			tv = revier.TargetView{Name: t.Name}
		}
		tv.Key = t.Key
		targets = append(targets, tv)
	}
	v.Project, v.Targets, v.Invalid = p.Project, append(targets, attached...), ""
	if p.Invalid != nil {
		v.Invalid = p.Invalid.Error()
	}
	return v
}

// askDelete is alt+del: it deletes what the configuration holds of the row
// under the cursor. On the list that is the project's file, which for a link
// is the link alone: the project on its host is not touched. In the pane it
// is a target's entry in the project file; a target of config.toml is every
// project's, and an agent or an attached window is in no file. What is open
// of it closes first, as del closes it, so no window outlives the only entry
// that can reach it; what is not open is deleted after a y.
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
		m.err = fmt.Errorf("%s is in no file; del closes it", v.Project.Name)
		if m.isAssistant(p.Name) {
			m.err = fmt.Errorf("%s is built in and in no file; del closes it", p.Name)
		}
		return m, nil
	}
	// Before the first survey the view is the files' alone, and says nothing
	// about what is open.
	if m.surveyed && m.openHere(v) {
		// A close cannot reach what of the project runs unknown, so a delete
		// that closes first is refused for it too.
		if err := core.RefuseUnsettled(v, m.settled(), "deleting"); err != nil {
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

// askDropTarget is alt+del on a target row: its entry in the project file
// goes, once the target is closed.
func (m Model) askDropTarget(v revier.ProjectView) (tea.Model, tea.Cmd) {
	rows := m.targetRows()
	if m.tcursor >= len(rows) {
		return m, nil
	}
	row := rows[m.tcursor]
	if !row.attached.IsZero() {
		m.err = errors.New("an attached window is in no file; del closes it")
		return m, nil
	}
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
	case text.Targets[i].Source == config.Derived:
		err = fmt.Errorf("target %q comes with the link and is in no file", name)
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
// state says it landed. It refuses while that is not known: before the first
// survey, while its host cannot list, or while its window is still to
// appear.
func (m Model) targetOpen(project revier.ProjectName, tv revier.TargetView) (bool, error) {
	switch {
	case !m.surveyed:
		return false, fmt.Errorf("no survey has answered yet; wait for it before deleting %s", tv.Name)
	case tv.Unknown != "":
		return false, fmt.Errorf("%s: %s; wait for the host before deleting it", tv.Name, tv.Unknown)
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
	verb := deleteVerb(m.projects, name)
	if err := app.DeleteProject(m.core.Ledger, p); err != nil {
		return err
	}
	// The file's directories give way from their middle, so the name of the
	// file deleted stays in the footer.
	said := fmt.Sprintf("%s: %s ", name, pastTense(verb))
	m.said = said + elide(config.ContractHome(p.File), m.help.Width()-1-lipgloss.Width(said))
	// A file of the built-in's name gives its place back.
	m.projects = without(m.projects, name)
	if m.assistant.Name != "" {
		m.projects = config.WithBuiltin(m.projects, m.assistant)
	}
	m.views, m.local.Views = withoutView(m.views, name), withoutView(m.local.Views, name)
	m.setKeys()
	m.reloadViews()
	return nil
}

// pastTense is what deleteVerb did.
func pastTense(verb string) string {
	if verb == "delete" {
		return "deleted"
	}
	return verb + "ed"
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
	m.replaceProject(name, written)
	m.tcursor = clampRow(m.tcursor, len(m.targetRows()))
	return nil
}

// refuseDelete refuses deleting a project while its clone runs, or while
// anything of it runs here in the terminal, as core.RefuseDelete says.
func (m Model) refuseDelete(v revier.ProjectView) error {
	if err := stillCloning(m.cloning, v.Project.Name); err != nil {
		return err
	}
	return m.core.RefuseDelete(v, m.settled())
}

// settled is what the surface knows of what runs here beside its views.
func (m Model) settled() core.Settled {
	return core.Settled{Surveyed: m.surveyed, Bound: m.bound, Attached: m.attached, Launch: m.pending, Late: m.late}
}

// refuseStartedTarget refuses deleting the entry of a target that runs, or
// may, by the survey that answered since the question.
func (m Model) refuseStartedTarget(project revier.ProjectName, target revier.TargetName) error {
	for _, v := range m.views {
		if v.Project.Name != project {
			continue
		}
		for _, tv := range v.Targets {
			if tv.Attached || tv.Name != target {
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
	return m.core.RunsHere(v, m.bound[v.Project.Name]) || m.core.AttachedHere(m.attached[v.Project.Name])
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
// started before a link was written answers after it, from the list it began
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
	verb := deleteVerb(m.projects, m.confirm)
	question := verb + " " + string(m.confirm)
	if m.ctarget != "" {
		verb, question = "delete", fmt.Sprintf("delete target %q of %s", m.ctarget, m.confirm)
	}
	head := " " + question + "? "
	hints := keyHints(th, keyHint{"y", verb}, keyHint{"any other key", "keep"})
	does, file, tail := dropNote(m.projects, m.confirm, m.ctarget)
	if tail != "" {
		tail = "; " + tail
	}
	room := width - lipgloss.Width(head+does+" "+tail+"  "+hints)
	// elide needs four cells, and a path cut to fewer says nothing.
	if file != "" && room >= min(lipgloss.Width(file), 8) {
		return th.Attention.Render(head+does+" "+elide(file, room)+tail+"  ") + hints
	}
	if lipgloss.Width(head+hints) > width {
		hints = keyHints(th, keyHint{"y", verb}, keyHint{"", "else keep"})
	}
	if over := lipgloss.Width(head+hints) - width; over > 0 {
		head = " " + ellipsis(question+"?", lipgloss.Width(question)+1-over) + " "
	}
	return th.Attention.Render(head) + hints
}

// deleteVerb is what deleting the project is: for a link, unlinking.
func deleteVerb(projects []core.Project, name revier.ProjectName) string {
	if p, ok := core.ProjectNamed(projects, name); ok && p.Remote != nil {
		return "unlink"
	}
	return "delete"
}

// dropNote says what deleting the project, or its target when one is named,
// changes on disk: what it does to the file, the file, and for a link what
// it leaves, since the project on the host is not touched. The parts are
// apart, so a line too narrow cuts the path and keeps the words.
func dropNote(projects []core.Project, name revier.ProjectName, target revier.TargetName) (does, file, tail string) {
	p, ok := core.ProjectNamed(projects, name)
	if !ok {
		return "", "", ""
	}
	file = config.ContractHome(p.File)
	switch {
	case target != "":
		return "removes it from", file, ""
	case p.Remote != nil:
		return "removes", file, "nothing on " + p.Remote.Host + " changes"
	}
	return "removes", file, ""
}

// clone runs the clone of a project whose directory is missing, and opens
// the home target once it is done. The surface stays up while it runs and the
// footer names it: what git and revier say goes nowhere near the screen the
// surface draws on. A failure carries git's reason in its error, and the log
// has every clone (checkout.Ensure). One clone runs at a time: a second Enter
// on the same project would clone into the folder the first is filling.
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
	return m, func() tea.Msg {
		_, err := app.Clone(ctx, ledger, p.Project, io.Discard)
		return clonedMsg{project: p, err: err, cancelled: ctx.Err() != nil || checkout.Cancelled(ctx, err)}
	}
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

// cancelClone ends the clone that runs. git is sent SIGTERM and removes what
// it cloned (checkout.Ensure); the footer says so until it has.
func (m Model) cancelClone() Model {
	m.stopClone()
	m.stopClone = nil
	return m
}

// stillCloning refuses what would touch the folder or the file of project
// while its clone runs, and is nil for every other project. git fills the
// folder from the clone's start: a target, an action or a restore would start
// in a checkout that is half there, and a delete, a rename or a new path
// would leave git filling a folder that no project file names.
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
// it wrong, nor when the project is gone or no longer opens here, nor when
// del cancelled it after git was done; the footer says the clone is done,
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
	if m.walking() {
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
	// errand, as after any go.
	return m, m.goTargetPressed(p, home.Name, m.cloneErrands)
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
