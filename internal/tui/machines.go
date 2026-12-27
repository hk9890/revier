package tui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/hk9890/revier/internal/build"
	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/sshconfig"
	"github.com/hk9890/revier/internal/theme"
	"github.com/hk9890/revier/pkg/revier"
)

// The machines screen: alt+r lists this machine and the machines config.toml
// declares, each with what its revier answered when the screen opened. Enter
// on one shows that machine in this surface's place (visit.go). The bar's
// "new" adds a machine from the ssh configuration, a step of its own, and
// "remove" takes the one under the cursor off the list.

// askWait bounds one ask of a host. Long enough for a cold ssh; short
// enough that a host that is down is a message, not a wait.
const askWait = 15 * time.Second

// machinesKey opens the machines, and goes back from them as Esc does.
const machinesKey = "alt+r"

// addMachineKey is the machines screen's "new".
const addMachineKey = "alt+n"

// machineActions are the machines screen's own buttons.
var machineActions = []paneButton{
	{label: "new", press: pressOf('n', tea.ModAlt)},
	{label: "remove", press: pressOf('d', tea.ModAlt)},
}

// hostItem is one row of the machines, or of the ssh hosts "new" offers.
// check is what the machine answered, nil on a row of the ssh hosts, which
// is not asked.
type hostItem struct {
	host  string
	check *machineCheck
}

func (i hostItem) FilterValue() string { return i.host }

// machineCheck is a machine's answer to the screen's ask for its revier's
// version, or why it gave none. Unanswered, it is an ask still out. ask
// numbers the ask, so an answer to an earlier one is not taken for it.
type machineCheck struct {
	self     bool // this machine, which is not asked
	ask      int
	answered bool
	version  string
	err      error
	failed   bool // the machine answers, and err is why its revier could not be shown
}

// state is what the machine's row says of it. A version other than this
// machine's is a warning: the two reviers may not read each other's answers.
func (c machineCheck) state(th theme.Theme) (string, lipgloss.Style) {
	switch {
	case c.self:
		return thisMachine, th.NameDim
	case !c.answered:
		return "checking…", th.NameDim
	case errors.Is(c.err, revier.ErrNoRevier):
		return "no revier", th.Attention
	case c.failed:
		return "revier failed", th.Attention
	case c.err != nil:
		return "does not answer", th.Attention
	case c.differs():
		return "revier " + c.version, th.Warning
	}
	return "revier " + c.version, th.Running
}

// differs reports a machine that answered with a version other than this
// machine's.
func (c machineCheck) differs() bool {
	return c.answered && c.err == nil && c.version != build.Version
}

// checkedMsg is a machine's answer to the screen's ask for its version.
type checkedMsg struct {
	host    string
	ask     int
	version string
	err     error
}

func newHostList(th theme.Theme) list.Model { return plainList(hostDelegate{theme: th}) }

// plainList is a list with nothing of its own on screen and no filter: its
// rows are few and each of them is a choice.
func plainList(d list.ItemDelegate) list.Model {
	l := list.New(nil, d, 0, 0)
	l.SetShowTitle(false)
	l.SetShowStatusBar(false)
	l.SetShowHelp(false)
	l.SetShowFilter(false)
	l.SetShowPagination(false)
	l.SetFilteringEnabled(false)
	l.DisableQuitKeybindings()
	return l
}

// hostDelegate draws a machine. hover is the row the pointer is on, or -1.
type hostDelegate struct {
	theme theme.Theme
	hover int
}

func (d hostDelegate) Height() int                         { return 1 }
func (d hostDelegate) Spacing() int                        { return 0 }
func (d hostDelegate) Update(tea.Msg, *list.Model) tea.Cmd { return nil }

func (d hostDelegate) Render(w io.Writer, m list.Model, index int, item list.Item) {
	it, ok := item.(hostItem)
	if !ok {
		return
	}
	th := d.theme
	sel := index == m.Index()
	style := rowStyle(th, sel, index == d.hover)
	head := rowCursor(th, sel, index == d.hover) + style(th.Remote).Render(th.Glyphs.Remote+" ")
	// One blank cell before the divider; a name longer than its room ends in
	// an ellipsis.
	room := m.Width() - lipgloss.Width(head) - 1
	if it.check == nil {
		_, _ = fmt.Fprint(w, fill(head+style(th.ProjectName).Render(ellipsis(it.host, room)), m.Width(), style))
		return
	}
	// The states stand in one column, after the widest host, and stay whole:
	// a long host name is cut so that every machine's state still shows. The
	// name keeps half the room at least, and a state wider than the rest
	// ends in an ellipsis: a row with no name says nothing.
	hosts, states := 0, 0
	for _, other := range m.Items() {
		if o, ok := other.(hostItem); ok && o.check != nil {
			text, _ := o.check.state(th)
			hosts, states = max(hosts, lipgloss.Width(o.host)), max(states, lipgloss.Width(text))
		}
	}
	col := max(min(hosts, max(room-2-states, room/2)), 1)
	host := ellipsis(it.host, col)
	text, st := it.check.state(th)
	row := head + style(th.ProjectName).Render(host) + style(th.Path).Render(strings.Repeat(" ", col-lipgloss.Width(host)+2)) + style(st).Render(text)
	_, _ = fmt.Fprint(w, fill(ellipsis(row, m.Width()-1), m.Width(), style))
}

// cursor is the bar down the left of a row, lit on the selected one.
func cursor(th theme.Theme, sel bool) string { return rowCursor(th, sel, false) }

// rowCursor is cursor on a row the pointer can be on (over): the light under
// the pointer starts at the row's first cell, as the selection does.
func rowCursor(th theme.Theme, sel, over bool) string {
	if sel {
		return th.Cursor.Render(th.Glyphs.Cursor) + th.OnSelection(th.Path).Render(" ")
	}
	return rowStyle(th, false, over)(th.Path).Render("  ")
}

// machinesScreen is the machines screen while it is up.
type machinesScreen struct {
	self    string  // what this machine is called on the list
	last    string  // the machine shown last in this surface's place
	from    string  // the machine whose surface was left for the list, empty for none, or once leave went back to it
	version Version // asks a machine for its revier's version
	root    string  // the configuration root, whose config.toml is read again at each change, so a machine added by hand is listed
	hosts   list.Model
	checks  map[string]machineCheck // what each machine answered this visit
	asks    int                     // the version asks made so far, which numbers each one
	adds    bool                    // "new" is up: which ssh host to add as a machine
	adding  list.Model              // the ssh hosts "new" offers
	noAdd   error                   // why "new" had no ssh host to offer, said in place of an empty list of machines
}

func newMachinesScreen(th theme.Theme, root string) machinesScreen {
	return machinesScreen{root: root, hosts: newHostList(th), adding: newHostList(th)}
}

// openMachines is alt+r. On another machine's desktop the list is that
// desktop's, and this surface ends for it. The cursor comes back to the list
// first, so the surface the dialog stands over is the one it is left on.
func (m Model) openMachines() (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	if m.leaves != nil {
		// The end of this surface ends what it runs.
		switch {
		case m.cloning != "":
			m.err = fmt.Errorf("%s is still cloned; the machines come once it is done", m.cloning)
			return m, nil
		case m.sessions.saving:
			m.err = errors.New("a save is still running; the machines come once it is done")
			return m, nil
		case m.walking():
			return m, nil
		}
		m.leaves()
		return m, tea.Quit
	}
	if cmd, m.err = m.machines.open(); m.err != nil {
		return m, nil
	}
	m.others = len(m.machines.hosts.Items()) > 0
	m.toList()
	m.screen = m.machines
	m.body.SetYOffset(0)
	return m, cmd
}

// checked takes a machine's answer to the screen's ask for its version.
func (m Model) checked(msg checkedMsg) (tea.Model, tea.Cmd) {
	m.machines.checked(msg)
	return m, nil
}

// open lists the machines config.toml declares, and asks each one for its
// revier's version. Each visit asks again, and every ask is its own command, so
// no machine holds the screen or another machine's row. With no machines, the
// screen says how to add one.
func (s *machinesScreen) open() (tea.Cmd, error) {
	cfg, err := config.Read(s.root)
	if err != nil {
		return nil, err
	}
	s.checks = map[string]machineCheck{}
	hosts := cfg.MachineHosts()
	s.self = cfg.OwnName()
	// The cursor is on the machine shown last, else on the first other one:
	// this one is on the screen already.
	s.hosts.Select(min(1, len(hosts)))
	cmd := s.load(hosts, s.last)
	s.adds, s.noAdd, s.from = false, nil, ""
	return cmd, nil
}

// load lists hosts as the machines, each with what it answered this visit,
// with the cursor on at where at is one of them. A machine not asked this
// visit, one added by hand among them, is asked now.
//
// This machine leads the list, once there is another one: it is how the person
// comes back from one.
func (s *machinesScreen) load(hosts []string, at string) tea.Cmd {
	var cmds []tea.Cmd
	items := make([]list.Item, 0, len(hosts)+1)
	if len(hosts) > 0 {
		items = append(items, hostItem{host: s.self, check: &machineCheck{self: true}})
	}
	for _, h := range hosts {
		if _, ok := s.checks[h]; !ok {
			cmds = append(cmds, s.check(h))
		}
		answer := s.checks[h]
		items = append(items, hostItem{host: h, check: &answer})
	}
	_ = s.hosts.SetItems(items)
	if i := slices.Index(hosts, at); i >= 0 {
		s.hosts.Select(i + 1)
	}
	return tea.Batch(cmds...)
}

// check asks a machine for its revier's version, off the terminal.
func (s *machinesScreen) check(host string) tea.Cmd {
	s.asks++
	ask := s.asks
	s.checks[host] = machineCheck{ask: ask}
	version := s.version
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), askWait)
		defer cancel()
		v, err := version(ctx, host)
		return checkedMsg{host: host, ask: ask, version: v, err: err}
	}
}

// checked takes a machine's answer into its row. A machine removed since
// the ask has no row to take it, and the answer to an ask of an earlier
// visit, or of before a remove, is not the one the row waits for.
func (s *machinesScreen) checked(msg checkedMsg) {
	if was, ok := s.checks[msg.host]; !ok || was.ask != msg.ask {
		return
	}
	c := machineCheck{ask: msg.ask, answered: true, version: msg.version, err: msg.err}
	s.checks[msg.host] = c
	for i, item := range s.hosts.Items() {
		if it, ok := item.(hostItem); ok && it.host == msg.host {
			s.hosts.SetItem(i, hostItem{host: it.host, check: &c})
		}
	}
}

// openAdd is "new": the step that offers the hosts the ssh configuration
// names, without the machines on the list and without this machine. With
// none to offer it says why, and the step does not open.
func (s *machinesScreen) openAdd() error {
	cfg, err := config.Read(s.root)
	if err != nil {
		return err
	}
	path, err := sshconfig.Path()
	if err != nil {
		return err
	}
	all, err := sshconfig.Hosts(path)
	if err != nil {
		return err
	}
	here := config.ThisMachine()
	hosts := slices.DeleteFunc(slices.Clone(all), func(h string) bool { return cfg.Declares(h) || here.Is(h) })
	switch {
	case len(all) == 0:
		return fmt.Errorf("no hosts in %s; add a Host entry there first", config.ContractHome(path))
	case len(hosts) == 0:
		return fmt.Errorf("every host in %s is on the list or is this machine", config.ContractHome(path))
	}
	items := make([]list.Item, 0, len(hosts))
	for _, h := range hosts {
		items = append(items, hostItem{host: h})
	}
	_ = s.adding.SetItems(items)
	s.adding.Select(0)
	s.adds = true
	return nil
}

// add is Enter on an ssh host: a [[machine]] table for it in config.toml,
// at once, and the machines again, with the cursor on it and an ask out to
// it.
func (s *machinesScreen) add() (tea.Cmd, error) {
	it, ok := s.adding.SelectedItem().(hostItem)
	if !ok {
		return nil, nil
	}
	if err := config.AddMachine(s.root, it.host); err != nil {
		return nil, err
	}
	cfg, err := config.Read(s.root)
	if err != nil {
		return nil, err
	}
	s.adds = false
	return s.load(cfg.MachineHosts(), it.host), nil
}

// remove is "remove": the machine under the cursor goes off the list, its
// [[machine]] table out of config.toml, at once. The cursor keeps its place, or
// goes to the new last row where it was on the last.
func (s *machinesScreen) remove() (tea.Cmd, error) {
	it, ok := s.other()
	if !ok {
		return nil, nil
	}
	if err := config.RemoveMachine(s.root, it.host); err != nil {
		return nil, err
	}
	cfg, err := config.Read(s.root)
	if err != nil {
		return nil, err
	}
	delete(s.checks, it.host)
	at := s.hosts.Index()
	hosts := cfg.MachineHosts()
	cmd := s.load(hosts, "")
	s.hosts.Select(min(at, len(hosts)))
	return cmd, nil
}

// other is the machine under the cursor, and false on this one.
func (s *machinesScreen) other() (hostItem, bool) {
	it, ok := s.hosts.SelectedItem().(hostItem)
	return it, ok && !it.check.self
}

// addMachine is "new". With no machine on the list, why it opened nothing
// stands in the list's place, where it has the room to say the file to fix;
// the footer keeps its keys.
func (s *machinesScreen) addMachine() outcome {
	err := s.openAdd()
	s.noAdd = nil
	if err != nil && len(s.hosts.Items()) == 0 {
		s.noAdd, err = err, nil
	}
	return outcome{err: err}
}

// key is every press while the screen is up. The bar's keys act where the bar is
// drawn. With no machine on the list, the keys that move a cursor scroll the
// text in the rows' place, and each step is read from its top.
func (s *machinesScreen) key(sf surface, msg keyPress) (outcome, tea.Cmd) {
	if !s.adds {
		switch {
		case msg.String() == addMachineKey:
			return s.addMachine(), nil
		case key.Matches(msg, sf.keys.Delete):
			cmd, err := s.remove()
			return outcome{err: err}, cmd
		}
	}
	if s.noMachines() {
		if by, ok := sf.keys.move(msg, func(int) int { return sf.page }); ok {
			return outcome{err: sf.err, scroll: by}, nil
		}
	}
	adds := s.adds
	res, cmd := s.stepKey(sf, msg)
	if s.adds != adds {
		res.scroll = -allRows
	}
	return res, cmd
}

// stepKey is a press on the rows in view: the movement keys walk them, Enter
// takes one, Esc goes back, from the ssh hosts to the machines and from them to
// where they were opened from (leave), and none of the surface's own keys act
// under it.
func (s *machinesScreen) stepKey(sf surface, msg keyPress) (outcome, tea.Cmd) {
	var res outcome
	if by, ok := sf.keys.move(msg, func(int) int { return sf.page }); ok {
		moveRow(s.list(), by)
		return res, nil
	}
	switch {
	case key.Matches(msg, sf.keys.Quit):
		return res, tea.Quit
	case key.Matches(msg, sf.keys.Back) && s.adds:
		s.adds = false
	case key.Matches(msg, sf.keys.Back), msg.String() == machinesKey && !s.adds:
		res.then = s.leave()
	case key.Matches(msg, sf.keys.Enter):
		if s.adds {
			var cmd tea.Cmd
			cmd, res.err = s.add()
			return res, cmd
		}
		if it, ok := s.hosts.SelectedItem().(hostItem); ok {
			res.then = shows{host: it.host, here: it.check.self}
		}
	}
	return res, nil
}

// leave is the way out of the list: back to the machine it was opened from,
// else to this one. It goes back once, so the list that stands again after a
// machine that did not come up leads here.
func (s *machinesScreen) leave() shows {
	from := s.from
	s.from = ""
	if from != "" && s.has(from) {
		return shows{host: from}
	}
	return shows{here: true}
}

// list is the rows in view. It is a pointer because the cursor moves on it.
func (s *machinesScreen) list() *list.Model {
	if s.adds {
		return &s.adding
	}
	return &s.hosts
}

// noMachines reports the machines in view with none on the list: text stands in
// the rows' place, and ↑ and ↓ scroll it, since a short terminal's body ends
// inside it.
func (s *machinesScreen) noMachines() bool { return !s.adds && len(s.hosts.Items()) == 0 }

// shape is the rows in view, with the pane beside them, or what a row has no
// room for under them.
func (s *machinesScreen) shape() shape {
	return shape{pane: s.detail, list: s.list(), height: 1, under: s.under}
}

// header is the bar on the machines, and the title over the ssh hosts. The
// line over the rule stays empty: the bar or the title says what the rows are,
// and the rule counts them.
func (s *machinesScreen) header(surface) header {
	if s.adds {
		return header{title: "Add a machine from the ssh configuration", count: core.Count(len(s.adding.Items()), "host")}
	}
	h := header{title: "Machines", buttons: machineActions, count: core.Count(len(s.hosts.Items()), "machine")}
	if _, ok := s.other(); !ok {
		// No machine to remove under the cursor: "new" alone.
		h.buttons = machineActions[:1]
	}
	return h
}

// body is the text in the rows' place where there is no machine. Over the rows,
// it lights the one under the pointer.
func (s *machinesScreen) body(sf surface) bodyText {
	s.list().SetDelegate(hostDelegate{theme: sf.theme, hover: sf.over.at(hoverRow)})
	if !s.noMachines() {
		return bodyText{}
	}
	return bodyText{text: s.empty(sf.theme, sf.list), offset: sf.offset, more: true}
}

// mouse is the wheel on the machines with none: it scrolls the text in the
// rows' place.
func (s *machinesScreen) mouse(sf surface, p pointing) (outcome, tea.Cmd) {
	res := outcome{err: sf.err}
	if s.noMachines() {
		res.scroll = p.wheel
	}
	return res, nil
}

// empty is what stands in place of the machines, w wide: what a machine is and
// how to add one, or why "new" could not. The reason names a file, and breaks
// after its slashes.
func (s *machinesScreen) empty(th theme.Theme, w int) string {
	out := sayIn(th.NameDim, "No machines on the list.", w)
	if s.noAdd != nil {
		for _, line := range wrap(s.noAdd.Error(), w-2) {
			out += "\n" + sayIn(th.Attention, line, w)
		}
		return out
	}
	return out + "\n" +
		sayIn(th.Meta, "A machine is another computer you reach over ssh that runs revier. This surface can show it in this machine's place, with its windows on this desktop.", w) + "\n" +
		sayIn(th.NameDim, addMachineKey+" adds one from the ssh configuration.", w)
}

// help is the footer. It offers a key only where it acts: an empty list has no
// row for enter or alt+d, and this machine cannot be removed.
func (s *machinesScreen) help(sf surface) []key.Binding {
	k := sf.keys
	if s.adds {
		return []key.Binding{helpKey("enter", "add it"), helpKey("esc", "back"), k.Quit}
	}
	var keys []key.Binding
	if len(s.hosts.Items()) > 0 {
		keys = append(keys, helpKey("enter", "show it"))
	}
	keys = append(keys, helpKey(addMachineKey, "new"))
	if _, ok := s.other(); ok {
		keys = append(keys, helpKey("alt+d", "remove"))
	}
	return append(keys, helpKey("esc", "back"), k.Quit)
}

// restyle redraws the rows in a theme.
func (s *machinesScreen) restyle(th theme.Theme) {
	s.hosts.SetDelegate(hostDelegate{theme: th})
	s.adding.SetDelegate(hostDelegate{theme: th})
}

// detail is the pane on the machines: what the machine under the cursor
// answered, why where it gave no version, and what Enter does. It is empty on
// the ssh hosts, which are not asked.
func (s *machinesScreen) detail(sf surface) string {
	it, ok := s.list().SelectedItem().(hostItem)
	if !ok || it.check == nil {
		return ""
	}
	th, w := sf.theme, sf.pane
	line := func(label, value string, style lipgloss.Style) string {
		return hang(th.Label.Render(pad(label, detailLabelWidth)), value, w, style) + "\n"
	}
	out := th.Header.Render(ellipsis(it.host, w)) + "\n"
	state, style := it.check.state(th)
	out += line("Status", state, style)
	if it.check.self {
		return out + "\n" + th.Meta.Render(ellipsis("Enter: back to its projects", w)) + "\n"
	}
	if it.check.differs() {
		out += line("", differs(), th.Warning)
	}
	if it.check.err != nil {
		out += line("Reason", it.check.err.Error(), th.Meta)
	}
	return out + "\n" + th.Meta.Render(ellipsis("Enter: show it here", w)) + "\n"
}

// under is why the machine under the cursor gave no version, or that it runs
// another one than this machine: what its row does not say. It is empty and not
// nil for any other row, whose machine can still answer or be asked again.
func (s *machinesScreen) under(sf surface) []string {
	if s.adds {
		return nil
	}
	lines := []string{}
	it, ok := s.other()
	if !ok {
		return lines
	}
	text, style := "", sf.theme.Meta
	switch {
	case it.check.err != nil:
		text = it.check.err.Error()
	case it.check.differs():
		text, style = it.host+": "+differs(), sf.theme.Warning
	default:
		return lines
	}
	for _, line := range wrap(text, sf.list-1) {
		lines = append(lines, style.Render(line))
	}
	return lines
}

// differs is what a machine with another version is told apart by.
func differs() string { return "differs from " + thisMachine + " (" + build.Version + ")" }
