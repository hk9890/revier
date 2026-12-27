package tui

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"math"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/plain"
	"github.com/hk9890/revier/pkg/revier"
)

// del closes the row under the cursor: a project, a target or an agent. The
// plan is made from a survey on the press,
// by the core's ShutdownPlan for a project and ClosePlan for a row, and runs
// as a shutdown runs. A close that ends a conversation, or ends more than one
// thing, is confirmed on the shutdown screen first: a project, a target that
// holds an agent, and an agent in a turn. The rest closes at once. alt+del
// (files.go) closes the same way before it deletes, and alt+q on an agent row
// (shutdown.go) closes its agent the same way, always after the confirm.

// closePlannedMsg is the survey and the plan a del asked for.
type closePlannedMsg struct {
	project  revier.ProjectName
	row      core.CloseRow
	label    string
	named    string // an agent's label with all of what it is on, for the question; empty for no agent
	drop     bool
	projects []core.Project // what the survey covered, for the recheck inside the close
	plan     []core.CloseStep
	shared   []revier.ProjectName // what holds the open targets a project's close leaves open
	windows  int                  // the open windows a project's close leaves to their applications
	raises   int                  // Model.raises at the press
	acts     int                  // Model.acts at the press
	hosts    string               // the hosts its survey waits for, as the footer names them
	agent    bool                 // alt+q on an agent row: always asks
	silent   string               // why the host of what was to close did not answer the survey, so an empty plan is not nothing open
	why      error                // that host's own error, for the logs
	pauses   *core.PauseScope     // what alt+p on the confirm pauses, nil for none
}

// atEnd reports a query field with nothing right of its cursor, where del has
// nothing to delete in the query, or no field at all, as in the targets.
func atEnd(in *textinput.Model) bool {
	return in == nil || in.Position() >= len([]rune(in.Value()))
}

// askClose is del on the row under the cursor.
func (m Model) askClose() (tea.Model, tea.Cmd) {
	v, ok := m.selected()
	if !ok {
		return m, nil
	}
	name := v.Project.Name
	switch m.focus {
	case focusTargets:
		rows := m.targetRows()
		if m.tcursor >= len(rows) {
			return m, nil
		}
		r := rows[m.tcursor]
		// Whether it is open is not known: the host says,
		// not a plan made without it.
		if m.err = m.unanswered(string(r.target.Name), false, r.target); m.err != nil {
			return m, nil
		}
		return m.closeRow(name, core.CloseRow{Target: r.target.Name}, string(r.target.Name), false)
	case focusAgents:
		rows := m.agentRows()
		if m.acursor >= len(rows) {
			return m, nil
		}
		return m.planClose(agentClose(rows[m.acursor].agentItem, false))
	}
	return m.closeRow(name, core.CloseRow{}, string(name), false)
}

// closesTarget reports that del on the target under the cursor closes something,
// by the plan of the last survey. askClose plans the same close on a new one.
func (m Model) closesTarget(project revier.ProjectName) bool {
	rows := m.targetRows()
	return m.tcursor < len(rows) &&
		len(m.core.ClosePlan(m.report, project, core.CloseRow{Target: rows[m.tcursor].target.Name})) > 0
}

// agentClose is the close of an agent row's agent. asks is alt+q's, which
// always asks. The confirm offers to pause the agent first.
func agentClose(it agentItem, asks bool) closePlannedMsg {
	a, scope, named := it.agent, agentPause(it), agentLabel(it)
	return closePlannedMsg{project: it.project.Name, row: core.CloseRow{Agent: a.Ref, Panel: a.Panel}, label: cutLabel(named, 0), named: named, agent: asks, pauses: &scope}
}

// agentLabel names an agent in the question a close or a pause asks: its
// harness, and what it is on when the item says it, since the agents of one
// project mostly share their harness. A pause gives it an item with nothing that
// the agent said last (planPause).
func agentLabel(it agentItem) string {
	if !it.says {
		return harnessOf(it.agent)
	}
	return harnessOf(it.agent) + ` "` + plain.Line(it.text) + `"`
}

// cutLabel is an agent's label in width cells: what the agent is on gives way, to
// agentLabelWidth cells at least.
func cutLabel(label string, width int) string {
	lead, on, quotes := strings.Cut(label, `"`)
	if !quotes || lipgloss.Width(label) <= width {
		return label
	}
	return lead + `"` + ellipsis(strings.TrimSuffix(on, `"`), max(width-lipgloss.Width(lead)-2, agentLabelWidth)) + `"`
}

// agentLabelWidth is the cells of what an agent is on that a line keeps, so the
// project the line ends in stays on it.
const agentLabelWidth = 24

// closeRow surveys and plans the close of the project, or of one row of it
// when row is set. drop deletes what the configuration holds of it once it
// is closed.
func (m Model) closeRow(project revier.ProjectName, row core.CloseRow, label string, drop bool) (tea.Model, tea.Cmd) {
	asked := closePlannedMsg{project: project, row: row, label: label, drop: drop}
	if row == (core.CloseRow{}) {
		asked.pauses = &core.PauseScope{Project: project}
	}
	return m.planClose(asked)
}

// planClose surveys and plans the close asked.
func (m Model) planClose(asked closePlannedMsg) (tea.Model, tea.Cmd) {
	m.err = nil
	project, row, drop := asked.project, asked.row, asked.drop
	whole := row == core.CloseRow{}
	if whole && !drop {
		if m.err = m.refuseSave(); m.err != nil {
			return m, nil
		}
	}
	// A project's close keeps what another project holds open, so every
	// project is surveyed; a row's close is about its project alone.
	projects := m.projects
	if !whole {
		p, ok := m.project(project)
		if !ok {
			return m, nil
		}
		projects = []core.Project{p}
	}
	c := m.core
	asked.projects, asked.raises, asked.acts, asked.hosts = projects, m.raises, m.acts, m.closeHosts()
	m.closeAsks = append(slices.Clone(m.closeAsks), closeAsk{label: asked.label, hosts: asked.hosts, acts: m.acts, runs: !whole && !drop && !asked.agent})
	return m, func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), hostWait)
		defer cancel()
		r := c.Survey(ctx, projects)
		if host := closeSilent(c, r, asked); host != "" {
			asked.silent, asked.why = core.HostSilent(host, r.Failed[host]), r.Failed[host]
		}
		if whole {
			asked.windows = c.WindowsLeft(r, project)
			asked.shared = c.SharedWith(r, project)
			asked.plan = c.ShutdownPlan(r, project, core.ShutdownAll)
			return asked
		}
		asked.plan = c.ClosePlan(r, project, row)
		return asked
	}
}

// closeAsk is a close whose survey is out: what it closes, as its question
// names it, the hosts it waits for, and Model.acts at its press. Any act since
// drops its question.
type closeAsk struct {
	label string
	hosts string
	acts  int
	runs  bool // it can ask nothing, and then runs whatever the person did since
}

// closeWaits is the footer's line for the last close that waits for its survey,
// and empty with none. later leaves out one that asks, which a later act dropped.
func (m Model) closeWaits(later bool) string {
	for _, asked := range slices.Backward(m.closeAsks) {
		if later && !asked.runs {
			continue
		}
		rest := ": waiting for " + asked.hosts
		return m.theme.NameDim.Render(" " + ellipsis(m.nameBeside(asked.label, rest)+rest, m.help.Width()-1))
	}
	return ""
}

// closeSince is how many acts came since the press of the last close that waits,
// and false with none that does.
func (m Model) closeSince() (acts int, waits bool) {
	if len(m.closeAsks) == 0 {
		return 0, false
	}
	return m.acts - m.closeAsks[len(m.closeAsks)-1].acts, true
}

// closeHosts names the hosts a close waits for: its survey lists every host.
func (m Model) closeHosts() string {
	var hosts []string
	if m.core.Runtime != nil {
		hosts = append(hosts, m.core.Runtime.Name())
	}
	if m.core.Window != nil {
		hosts = append(hosts, m.core.Window.Name())
	}
	return strings.Join(hosts, " and ")
}

// nameBeside is a name in the footer beside rest, cut in its middle where the
// line is too narrow for both.
func (m Model) nameBeside(name, rest string) string {
	return elide(name, max(m.help.Width()-1-lipgloss.Width(rest), minTitleName))
}

// closeSilent is the host that leaves unknown in the survey r whether what a close
// asked for is open: the host of the target did not answer it, or, for a project and for an
// agent, the runtime did not (silentOver). It is empty where the host answered.
func closeSilent(c *core.Core, r core.Report, asked closePlannedMsg) string {
	if asked.row.Target != "" {
		if tv, _ := targetView(r.Views, asked.project, asked.row.Target); tv.Unknown != "" {
			return tv.Host
		}
		return ""
	}
	if silentOver(c, r, asked.project) == "" {
		return ""
	}
	return c.Runtime.Name()
}

// silentOver is runtimeSilent for a close of the project, or of every project
// with none named: empty too where the runtime holds no target of it, as then
// its silence hides nothing the close would reach.
func silentOver(c *core.Core, r core.Report, project revier.ProjectName) string {
	if !slices.ContainsFunc(r.Views, func(v revier.ProjectView) bool {
		return (project == "" || v.Project.Name == project) && c.RuntimeUnsaid(v)
	}) {
		return ""
	}
	return runtimeSilent(c, r)
}

// saysNotClosed says in the footer that a close was dropped, unless a later press
// has the footer, or the shutdown screen answers for it (closing).
func (m *Model) saysNotClosed(msg closePlannedMsg) {
	since, waits := m.closeSince()
	if m.said != "" || waits && since == 0 || m.closing(msg) {
		return
	}
	rest := ": not " + msg.kept() + ", as you went on before " + msg.hosts + " answered"
	if len(msg.plan) == 0 && msg.silent != "" {
		rest = msg.silence()
	}
	m.said = m.nameBeside(msg.label, rest) + rest
}

// kept is what a close that did not run left undone.
func (msg closePlannedMsg) kept() string {
	if msg.drop {
		return "deleted"
	}
	return "closed"
}

// silence says after the row's name that its host did not answer.
func (msg closePlannedMsg) silence() string {
	return ": " + msg.silent + "; nothing was " + msg.kept()
}

// closing reports that the shutdown screen answers for msg: it asks the same, or its
// close runs or is done on the screen, holds the row of msg, and deletes it where
// msg does.
func (m Model) closing(msg closePlannedMsg) bool {
	s, up := m.shut, m.under() == m.shut
	if up && s.one && s.project == msg.project && s.pick == msg.row && s.drop == msg.drop {
		return true
	}
	return (s.running || up && s.step == shutDone) && (s.drop || !msg.drop) &&
		(s.whole || s.project == msg.project && (s.pick == core.CloseRow{} || s.pick == msg.row))
}

// waitShown reports the wait of a close in the footer: the person did nothing since
// its press, and no error or note came since.
func (m Model) waitShown() bool {
	since, waits := m.closeSince()
	return waits && since == 0 && m.screen == nil && m.err == nil && m.said == ""
}

// closePlanned takes the plan a del asked for. A screen opened since, a close
// started since, a delete question open, a quit that waits, or a raise of the
// popup since drops it, and nothing is asked: the press it answers is no longer
// the last. So does any act since, where the plan has a question: the Enter
// of what the person does now would answer it. The footer then says so, unless
// a later press has it. A dropped plan writes the INFO line "close: plan
// dropped", with project and target.
func (m Model) closePlanned(msg closePlannedMsg) (tea.Model, tea.Cmd) {
	m.closeAsks = slices.DeleteFunc(slices.Clone(m.closeAsks), func(a closeAsk) bool { return a.acts == msg.acts })
	silent := len(msg.plan) == 0 && msg.silent != ""
	if silent {
		// Logs "close: host did not answer" at Warn, also for a plan dropped below,
		// with project, target, empty for a project and for an agent, and err, the
		// host's own error.
		slog.Warn("close: host did not answer", "project", msg.project, "target", msg.row.Target, "err", msg.why)
	}
	if msg.raises != m.raises || m.screen != nil || m.shut.running || m.confirm != "" || m.quits {
		slog.Info("close: plan dropped", "project", msg.project, "target", msg.row.Target)
		if msg.raises == m.raises {
			m.saysNotClosed(msg)
		}
		return m, nil
	}
	if silent {
		// Nothing is known to be open, and nothing is known to be closed
		// (decisions/0206): nothing closes and nothing is deleted.
		m.err = m.nothingDone(msg)
		return m, nil
	}
	if msg.acts != m.acts && (msg.drop || len(msg.plan) > 0 && confirms(msg)) {
		slog.Info("close: plan dropped", "project", msg.project, "target", msg.row.Target)
		m.saysNotClosed(msg)
		return m, nil
	}
	if len(msg.plan) == 0 && msg.drop {
		// Nothing of it closes here: it closed since the last survey,
		// another project holds what is open of it too, or only windows of
		// it are open, which the delete leaves (decisions/0214). The delete is asked
		// as for what is not open, and checked again on the answer.
		m.confirm, m.ctarget = msg.project, msg.row.Target
		return m, nil
	}
	if len(msg.plan) == 0 && len(msg.shared) > 0 {
		holders := make([]string, len(msg.shared))
		for i, p := range msg.shared {
			holders[i] = string(p)
		}
		// Another project holds what is open of it. A normal outcome: a note
		// in the footer says so, and the INFO line "close: held open" names the
		// holders in by.
		slog.Info("close: held open", "project", msg.project, "by", holders)
		rest := ": what is open of it stays open for " + strings.Join(holders, ", ")
		m.said = elide(msg.label, max(m.help.Width()-1-lipgloss.Width(rest), minTitleName)) + rest
		return m, nil
	}
	if len(msg.plan) == 0 && msg.windows > 0 {
		// What is open of the project is windows, which its close leaves to
		// their applications (decisions/0214): a normal outcome, with the INFO
		// line "close: windows left" and project and windows.
		slog.Info("close: windows left", "project", msg.project, "windows", msg.windows)
		m.said = msg.label + ": only windows are open, and a project's close leaves them; del on a window's row closes it"
		return m, nil
	}
	if len(msg.plan) == 0 {
		// Nothing of it is open here: the same normal outcome, with the INFO
		// line "close: nothing open" and project. It is a note, not an
		// error, as what a close came to is.
		slog.Info("close: nothing open", "project", msg.project)
		m.said = msg.label + ": nothing of it is open here"
		if msg.row == (core.CloseRow{}) && m.deletable(msg.project) {
			m.said += "; alt+del deletes its project file"
		}
		return m, nil
	}
	*m.shut = shutdown{
		step: shutConfirm, planned: true, planAt: time.Now(), projects: msg.projects, plan: msg.plan, pauses: msg.pauses,
		one: true, project: msg.project, pick: msg.row, label: msg.label, named: msg.named, drop: msg.drop, agent: msg.agent,
		window: m.core.ClosesWindow(msg.plan),
	}
	m.shut.row = m.shut.startRow()
	if confirms(msg) {
		m.screen = m.shut
		m.body.SetYOffset(0)
		return m, nil
	}
	return m.take(outcome{err: m.err, then: m.shut.run(m.surface(), false)}, nil)
}

// nothingDone refuses a close, or the delete after it, whose host did not answer.
func (m Model) nothingDone(msg closePlannedMsg) error {
	return errors.New(m.nameBeside(msg.label, msg.silence()) + msg.silence())
}

// unanswered is nothingDone where the host of one of the targets did not answer
// the last survey, and nil where each did. drop is a delete of what label names.
// The host's own error is in the log from that survey.
func (m Model) unanswered(label string, drop bool, targets ...revier.TargetView) error {
	for _, t := range targets {
		if t.Unknown != "" {
			return m.nothingDone(closePlannedMsg{label: label, drop: drop, silent: core.HostSilent(t.Host, m.report.Failed[t.Host])})
		}
	}
	return nil
}

// deletable reports a project alt+del would delete at once: one in a file,
// with nothing of it unsettled or possibly running.
func (m Model) deletable(project revier.ProjectName) bool {
	p, ok := m.project(project)
	if !ok || p.File == "" {
		return false
	}
	i := slices.IndexFunc(m.views, func(v revier.ProjectView) bool { return v.Project.Name == project })
	return i >= 0 && m.refuseDelete(m.views[i]) == nil
}

// confirms reports a close to ask about first: alt+q's, a delete, a project,
// a target that holds an agent, or an agent in a turn.
func confirms(msg closePlannedMsg) bool {
	if msg.agent || msg.drop || msg.row == (core.CloseRow{}) || len(core.Busy(msg.plan)) > 0 {
		return true
	}
	if msg.row.Panel != "" {
		return false
	}
	for _, s := range msg.plan {
		if len(s.Agents) > 0 {
			return true
		}
	}
	return false
}

// closed takes the answer of a close del or alt+del asked for, and whether
// its error is the cancel (shutDown). The surface comes back as it was, and
// the next survey shows what went. A delete runs only when everything closed.
func (m Model) closed(msg shutdownMsg, cancelled bool) (tea.Model, tea.Cmd) {
	one := *m.shut
	*m.shut = shutdown{}
	if m.under() == m.shut {
		m.setUnder(nil)
	}
	if msg.err != nil {
		// A cancel is the user's word, and says itself; a failure that came
		// with a cancel is still a failure.
		m.err = msg.err
		if !cancelled {
			m.err = fail("close", one.project, msg.err)
		}
		return m, nil
	}
	one.closed = msg.closed
	_, open, failed := msg.closed.Counts()
	stays := one.window && (!one.walk.cancelled || one.walk.mayAsk()) && slices.ContainsFunc(msg.closed, func(r core.CloseResult) bool { return r.Err == nil && r.Open })
	var rest string
	logged := false // the log has the reason as a warning, so the footer names its key
	switch {
	case stays:
		rest = "it may ask to save; enter shows it"
	case one.walk.cancelled && len(one.unreached()) > 0:
		rest = one.notReached()
	case failed > 0:
		rest = core.Count(failed, "step") + " did not close"
		logged = true
	// A cancel that came after the last step was walked left no step
	// unreached: it ended only the wait, so what was still listed open may
	// yet close, and the next survey says.
	case one.walk.cancelled && open > 0:
		rest = "close cancelled while waiting; the next survey shows what closed"
	case open > 0:
		rest = core.Count(open, "step") + " still open" + firstOpen(msg.closed)
	case one.drop:
		var err error
		p, _ := m.project(one.project)
		what := "delete"
		if one.pick.Target != "" {
			what += " " + string(one.pick.Target)
			err = m.removeTarget(one.project, one.pick.Target)
		} else {
			err = m.removeProject(one.project)
		}
		// Update logs no error a shutdownMsg brings, because the close logs
		// its own steps; the delete after it is not one of them. A delete
		// that fails after every step closed logs "delete after the close"
		// at ERROR with project, target (empty for a project) and err.
		if err != nil {
			slog.Error("delete after the close", "project", one.project, "target", one.pick.Target, "err", err)
		}
		m.err = failOn(what, p, err)
		return m, nil
	default:
		// A clone that ended during the close said so: it stays said, after
		// the close's own word. The word waits for a survey that started
		// after the close, which is asked at once: said sooner, it stood
		// under a row that still showed the project open.
		said := m.closeSays(one, ": the close is complete", "")
		if m.said != "" {
			said += "; " + m.said
		}
		m.said, m.closeNote = "", heldNote{text: said, since: time.Now()}
		return m, m.surveyNow()
	}
	if one.drop {
		rest += "; nothing deleted"
	}
	link := ": "
	if stays {
		link = " is still open: "
	}
	if logged {
		m.err = failSaid(errors.New(m.closeSays(one, link+rest, logsHint)))
		return m, nil
	}
	m.err = errors.New(m.closeSays(one, link+rest, ""))
	return m, nil
}

// closeSays is what a close came to, after what it closed, for the footer.
// The project's name gives way from its middle so that the sentence stays
// whole: cut from its end, the line lost what the close came to. after is what the
// footer puts behind the sentence.
func (m Model) closeSays(one shutdown, rest, after string) string {
	return one.titleIn(m.help.Width()-1-lipgloss.Width(rest+after)) + rest
}

// firstOpen is the first step a close left open and why it stayed, as ": home
// left open: ..." after the count, so the footer says which one and not only how
// many. The count says "still open" already.
func firstOpen(closed core.Closed) string {
	for _, r := range closed {
		if r.Err == nil && (r.Open || r.Action.Leaves()) {
			if why, still := strings.CutPrefix(r.Note(), "still open"); still {
				return ": " + r.Name() + why
			}
			return ": " + r.Name() + " " + r.Note()
		}
	}
	return ""
}

// closeTitle is the question the confirm step asks for a close del, alt+del
// or alt+q on an agent row asked for, in width cells. del and alt+q on one agent
// ask the same.
func (s *shutdown) closeTitle(width int) string {
	label := ""
	if s.pick != (core.CloseRow{}) {
		label = cmp.Or(s.named, s.label)
	}
	return asksAbout(s.verb(), label, s.project, width)
}

// asksAbout is the question whether to do verb to a project, or to the target or
// the agent of it that label names. With no room for all of it, what the agent is
// on is cut first (cutLabel), then the project's name in its middle, so the
// question keeps its end. With under minTitleName cells for the name, the line's
// end is cut instead.
func asksAbout(verb, label string, project revier.ProjectName, width int) string {
	head, name := verb+" ", string(project)
	if label != "" {
		head += cutLabel(label, width-lipgloss.Width(head+" of "+name+"?")) + " of "
	}
	if room := width - lipgloss.Width(head+"?"); room >= minTitleName {
		name = elide(name, room)
	}
	return head + name + "?"
}

// title names what a close del or alt+del asked for closes.
func (s *shutdown) title() string {
	return s.titleIn(math.MaxInt)
}

// minTitleName is the cells a name keeps in the footer's line and in a question.
// With less it names nothing, and the line's end is cut instead, with an ellipsis.
const minTitleName = 12

// titleIn is the title in width cells, the project's name cut in its middle
// where the whole does not fit, to minTitleName cells at least.
func (s *shutdown) titleIn(width int) string {
	label := ""
	if s.pick != (core.CloseRow{}) {
		label = s.label + " of "
	}
	return label + elide(string(s.project), max(width-lipgloss.Width(label), minTitleName))
}

// verb is what the confirm step's first row does for a close.
func (s *shutdown) verb() string {
	if s.drop {
		return "Close and delete"
	}
	return "Close"
}
