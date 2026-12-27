package tui

import (
	"cmp"
	"slices"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/hk9890/revier/internal/config"
)

// The help screen: every key the surface answers to, in one place. The footer
// names only the keys of the focus and the row under the cursor, and cuts the
// rest on a narrow terminal, so a key used once a week is on no screen when it
// is wanted. The screen lists them all, grouped by what they act on, and reads
// each from where it is declared - the key map, the bar, the query's editing
// keys, the target vocabulary - so the list cannot drift from what a press
// does.

// helpEntry is one line of the screen: the key as the footer spells it, and
// what it does.
type helpEntry struct {
	key  string
	desc string
}

type helpSection struct {
	title   string
	entries []helpEntry
}

// openHelp is the "help" button and alt+h. The cursor comes back to the list
// first, so the surface the screen stands over is the one it is left on.
func (m Model) openHelp() (tea.Model, tea.Cmd) {
	m.err = nil
	m.toList()
	m.screen = helpScreen{}
	m.body.SetYOffset(0)
	return m, nil
}

// helpScreen is the help screen. It holds nothing: what it says is read from
// the surface, and how far it is scrolled is the body's.
type helpScreen struct{}

// key is every press on the help screen. The screen only reads, so a press
// scrolls it or leaves it. The key that opened it closes it too.
func (helpScreen) key(sf surface, msg keyPress) (outcome, tea.Cmd) {
	res := outcome{err: sf.err}
	switch {
	case key.Matches(msg, sf.keys.Quit):
		return res, tea.Quit
	case key.Matches(msg, sf.keys.Back), msg.String() == helpBarKey:
		res.then = goes{layout: true}
	default:
		res.scroll, _ = sf.keys.move(msg, func(int) int { return sf.page })
	}
	return res, nil
}

// mouse is the wheel, which scrolls the body.
func (helpScreen) mouse(sf surface, p pointing) (outcome, tea.Cmd) {
	return outcome{err: sf.err, scroll: p.wheel}, nil
}

// shape is a text as wide as the screen: the keys are about no project.
func (helpScreen) shape() shape { return shape{} }

func (helpScreen) header(sf surface) header {
	return header{title: "Help", subtitle: " " + sf.theme.Meta.Render("every key revier answers to"), unruled: true}
}

// help is the footer. The scroll keys are offered only while the screen is
// longer than the body.
func (helpScreen) help(sf surface) []key.Binding {
	back := []key.Binding{helpKey("esc", "back"), sf.keys.Quit}
	if !sf.scrolls {
		return back
	}
	return append([]key.Binding{helpKey("↑↓", "scroll"), helpKey("pgup/pgdown", "page"), helpKey("home/end", "top/bottom")}, back...)
}

// helpBarKey is the help button's key, named so the screen can close on it.
const helpBarKey = "alt+h"

// helpSections is the screen's content, in the order a new user needs it:
// moving through the list, then what the row and the bar reach, then the keys
// the configuration adds.
func helpSections(sf surface) []helpSection {
	k := sf.keys
	sections := []helpSection{
		{title: "Projects", entries: []helpEntry{
			{key: "↑ / ctrl+p", desc: "up"},
			{key: "↓ / ctrl+n", desc: "down"},
			{key: "home / end", desc: "first / last row"},
			{key: "pgup / pgdown", desc: "a page up / down"},
			{key: "enter", desc: "open the project"},
			{key: "type", desc: "filter the projects"},
			{key: "esc", desc: barBack + "clear the filter, or " + k.leaveWord(sf.popup)},
			{key: k.Quit.Help().Key, desc: k.quitWord()},
		}},
		{title: "Sections", entries: []helpEntry{
			{key: k.Next.Help().Key, desc: "next: projects, agents; from the targets, back to the projects"},
			{key: k.Prev.Help().Key, desc: "previous"},
			{key: k.Targets.Help().Key, desc: "to the targets"},
		}},
		{title: "Targets", entries: []helpEntry{
			{key: "enter", desc: "go to the target"},
			{key: k.Close.Help().Key, desc: "close the target; asks first when it holds an agent"},
			{key: k.Delete.Help().Key, desc: "delete the target from the project file, closing it first; not a target of config.toml"},
			{key: "esc", desc: barBack + "back to the projects"},
		}},
		{title: "Agents", entries: []helpEntry{
			{key: "enter", desc: "go to the agent's tab"},
			{key: k.Close.Help().Key, desc: "close the agent, with its whole tab when \"revier agent new\" opened that tab, else its panel alone; asks first when it works or waits for an answer"},
			{key: k.Pause.Help().Key, desc: "pause the agent, after a confirm"},
			{key: k.Shutdown.Help().Key, desc: "close the agent, with its whole tab when \"revier agent new\" opened that tab, else its panel alone; always asks first"},
			{key: "type", desc: "filter the agents"},
			{key: "esc", desc: barBack + "clear the filter, or back to the projects"},
		}},
		{title: "Selected project", entries: []helpEntry{
			{key: k.Edit.Help().Key, desc: "open the project screen: its file's values, targets and tags; a tag typed there is offered from the tags in use and in tags.md, and tab takes it"},
			{key: k.Close.Help().Key, desc: "close what runs of it in the terminal, after a confirm; its windows stay"},
			{key: k.Pause.Help().Key, desc: "pause its agents, after a confirm"},
			{key: k.Shutdown.Help().Key, desc: "shut it down, all of it, only its agents or only its targets with no agent, after a confirm"},
			{key: k.Delete.Help().Key + " / alt+d", desc: "delete its project file, closing what runs of it in the terminal first; its windows stay"},
		}},
		{title: "Agent list", entries: []helpEntry{
			switchHelp(sf),
			{key: "enter", desc: "go to the agent's tab"},
			{key: k.Close.Help().Key, desc: "close the agent, with its whole tab when \"revier agent new\" opened that tab, else its panel alone; asks first when it works or waits for an answer"},
			{key: k.Pause.Help().Key, desc: "pause the agent, after a confirm; the pause button in the pane does the same"},
			{key: k.Shutdown.Help().Key, desc: "close the agent, with its whole tab when \"revier agent new\" opened that tab, else its panel alone; always asks first; the close button in the pane does the same"},
			{key: "type", desc: "filter the agents, by what each is on and by its project"},
			{key: "wheel", desc: "over the agent's screen, scroll back through it"},
			{key: "esc", desc: barBack + "clear the filter, or " + k.leaveWord(sf.popup)},
		}},
		{title: "Tag filter", entries: []helpEntry{
			{key: k.Filter.Help().Key, desc: "narrow both lists by tags, such as type=work and not lang=go; a click on filter at the end of the query line does the same. A project with an agent that waits for you is listed anyway, its name in italics"},
			{key: "↑↓", desc: "move through the values of the key, each with how many projects have it under the other choices and what tags.md says it means"},
			{key: "tab / shift+tab", desc: "the next or the previous key"},
			{key: "space", desc: "choose the value, or take it out; the values of one key are joined by or, the keys by and"},
			{key: flipKey, desc: "turn the key between is and is not"},
			{key: "type", desc: "find a tag among every key; enter chooses the one found"},
			{key: clearFilterKey, desc: "clear the search, or every choice"},
			{key: "alt+e", desc: "type the expression itself, for what no choice of one key says; alt+e goes back to the tags"},
			{key: "enter", desc: "apply the filter"},
			{key: saveFilterKey, desc: "apply the filter and save it as the filter revier starts with"},
			{key: "esc", desc: "end a search, or drop the expression typed; then back, with the filter as it was"},
		}},
		{title: "Top bar", entries: barHelpEntries(sf)},
		{title: "New project", entries: []helpEntry{
			{key: "enter", desc: "the next step: add the full path typed, or choose the folder for a name or a git URL; there, add the project"},
			{key: "tab", desc: "complete the path typed"},
			{key: "↑↓", desc: "choose a folder; with none to choose, scroll the text"},
			{key: "esc", desc: "back a step, then back to the projects"},
		}},
		{title: "Project screen", entries: []helpEntry{
			{key: "↑↓", desc: "move through the values, the targets and the tags; in a form, through its fields; while a tag is typed, through the tags offered; ↓ on the last row scrolls to the vars under it"},
			{key: "home / end", desc: "first / last row"},
			{key: "pgup / pgdown", desc: "a page up / down"},
			{key: "enter", desc: "type the value, edit the target, or add a target or a tag on its +; in a form, save it, edit the panel, or add one on its row"},
			{key: saveFormKey, desc: "in a target's form, save it from any row"},
			{key: k.Delete.Help().Key + " / alt+d", desc: "delete the target or the tag, after a question that y answers; in a form, delete the panel"},
			{key: "tab / shift+tab", desc: "in a form, the next or the previous field; tab takes the tag offered while one is typed"},
			{key: "←→ / space", desc: "in a form, change the home setting or a panel's kind"},
			{key: "esc", desc: "leave the value or the form as it was, or back to the projects, as " + k.Edit.Help().Key + " does"},
		}},
		{title: "Config", entries: []helpEntry{
			{key: "↑↓", desc: "move through the settings, the targets and the tags; in a form, through its fields"},
			{key: "home / end", desc: "first / last row"},
			{key: "pgup / pgdown", desc: "a page up / down"},
			{key: "←→", desc: "change the theme or the glyphs; in a form, the home setting or a panel's kind, as space does"},
			{key: "enter", desc: "change the theme or the glyphs, type any other value, edit the target, or add one on its +; in a form, save it, edit the panel, or add one on its row"},
			{key: saveFormKey, desc: "in a target's form, save it from any row"},
			{key: k.Delete.Help().Key + " / alt+d", desc: "delete the target from every project, after a question that y answers; in a form, delete the panel"},
			{key: "tab / shift+tab", desc: "in a form, the next or the previous field"},
			{key: "esc", desc: "leave the value or the form as it was, or back to the projects, as " + configKey + " does"},
			{key: k.Quit.Help().Key, desc: k.quitWord()},
		}},
		{title: "Machines", entries: []helpEntry{
			{key: "enter", desc: "show the machine in place of this one: its projects and agents, with their windows on this desktop. " + machinesKey + " there comes back to the machines"},
			{key: addMachineKey, desc: "add a machine from the ssh configuration"},
			{key: "alt+d", desc: "take the machine off the list"},
			{key: "esc", desc: "back to the machine you came from, or to the projects, as " + machinesKey + " does"},
		}},
		{title: "Sessions", entries: []helpEntry{
			{key: "enter", desc: "restore the session: open what it recorded and is not running, and close nothing. While a workspace is open, or hc does not answer, a confirm asks first"},
			{key: sessionsBarKey, desc: "save the projects open now, under an optional name"},
			{key: k.Pause.Help().Key, desc: "pause every agent of " + sf.here + ", after a confirm"},
			{key: k.Shutdown.Help().Key, desc: "shut down every project: save the session when it changed, then close them all, after a confirm"},
			{key: "esc", desc: "back to the projects, or to the start dialog you came from"},
		}},
		{title: "Pause", entries: []helpEntry{
			{key: k.Pause.Help().Key, desc: "pause what the cursor is on: the agent of an agent row, the project of a project row, every agent of " + sf.here + " on the sessions screen. A confirm shows which agents are asked, and nothing is typed before Enter. Enter types one message into each working agent that asks it to finish its step and stop; revier keeps nothing, and you restart an agent yourself"},
			{key: "↑↓", desc: "choose: the pause or Cancel"},
			{key: "enter", desc: "pause, or back on Cancel"},
			{key: "esc", desc: "back, with nothing typed"},
		}},
		{title: "Shutdown", entries: []helpEntry{
			{key: k.Shutdown.Help().Key, desc: "shut down what the cursor is on: close the agent of an agent row, shut down the project of a project row, every project on the sessions screen. A confirm shows the plan, and nothing closes before Enter"},
			{key: "↑↓", desc: "choose: of a project all of it, only its agents or only its targets with no agent, or Cancel; the plan follows the row"},
			{key: "enter", desc: "shut down, or back on Cancel"},
			{key: k.Pause.Help().Key, desc: "where the plan ends a working agent that a pause can ask, pause it first: the pause confirm of the same agent, project or every agent"},
			{key: "esc", desc: "back, with nothing closed"},
			{key: "any key", desc: "after a full shutdown, " + k.quitWord() + " at once rather than after its result"},
		}},
		{title: "Logs", entries: []helpEntry{
			{key: k.Logs.Help().Key, desc: "the warnings and errors of the log, from any screen, on the newest line this TUI wrote by the time of the footer's error; on the screen, close it"},
			{key: "click", desc: "on the footer's error or on logs in the top bar, the same"},
			{key: "↑↓", desc: "move; home, end, pgup and pgdown too"},
			{key: "enter", desc: "show every field of the line"},
			{key: "esc", desc: "back to the lines, and from them to the screen before"},
		}},
		{title: "Query editing", entries: []helpEntry{
			{key: "ctrl+a", desc: "start of the line"},
			{key: "ctrl+e", desc: "end of the line"},
			{key: "ctrl+w / alt+backspace", desc: "delete a word"},
			{key: "ctrl+u", desc: "delete the line"},
			{key: "del", desc: "delete the character right of the cursor; at the end of the line it closes the row"},
		}},
	}
	if targets := targetHelpEntries(sf); len(targets) > 0 {
		sections = append(sections, helpSection{title: "Target keys", entries: targets})
	}
	// The keys of the desktop the person sits at are in that one's configuration.
	if sf.here != thisMachine {
		return sections
	}
	return append(sections, helpSection{title: "Desktop", entries: desktopHelpEntries(sf)})
}

// switchHelp is the switch between the two lists, by its button where the key is
// not known (switchKey).
func switchHelp(sf surface) helpEntry {
	const switches = "switch between the projects and the agents of every project"
	if k := switchKey(sf.popup, sf.here, sf.ui); k != "" {
		return helpEntry{key: k, desc: switches}
	}
	return helpEntry{key: "click", desc: "on the first button of the top line, " + switches + "; the key that opens revier on your desktop does the same"}
}

// barBack is what Esc does first on the surface: a later page of a narrow
// top line reads as an open menu, so Esc closes it before it does anything
// else.
const barBack = "on a later page of the top line, back to its first page; then "

func barHelpEntries(sf surface) []helpEntry {
	machines := "this machine and the ones you added: show another one in place of this one"
	if sf.here != thisMachine {
		machines = "back to the machines of the desktop you sit at"
	}
	descs := map[string]string{
		"new":      "add a project on " + sf.here,
		"machines": machines,
		"sessions": "save, restore and shut down the set of open projects",
		"config":   "change the configuration, the filter revier starts with, and what each tag means",
		"assist":   "raise revier-config-assistant, the coding agent briefed to configure revier",
		"logs":     "the warnings and errors of the log",
		"help":     "show this screen",
	}
	out := make([]helpEntry, 0, len(barActions)+1)
	for _, a := range barActions {
		out = append(out, helpEntry{key: a.key, desc: descs[a.label]})
	}
	return append(out, helpEntry{key: burgerLabel, desc: "a click turns the top line to its next page of buttons, where a narrow terminal has no room for all of them"})
}

// targetHelpEntries is the target keys the surface binds, over every project.
// A desktop key the terminal delivers as another chord is shown as the chord
// that reaches the surface, because that is the key that does it here.
func targetHelpEntries(sf surface) []helpEntry {
	out := make([]helpEntry, 0, len(sf.tkeys))
	for c, name := range sf.tkeys {
		out = append(out, helpEntry{key: string(c), desc: "go to " + string(name) + " of the selected project"})
	}
	sortEntries(out)
	return out
}

// desktopHelpEntries is the keys the desktop carries rather than the surface:
// the one that opens revier, and every target's. `revier setup install` puts
// them on the desktop, so on a desktop where it has not run they do nothing.
func desktopHelpEntries(sf surface) []helpEntry {
	seen := map[helpEntry]bool{}
	var targets []helpEntry
	for _, p := range sf.projects {
		for i, t := range p.Targets {
			if p.TargetErr(i) != nil {
				continue
			}
			c, ok := chordName(t.Key)
			if !ok {
				continue
			}
			e := helpEntry{key: string(c), desc: "go to " + string(t.Name)}
			if !seen[e] {
				seen[e] = true
				targets = append(targets, e)
			}
		}
	}
	sortEntries(targets)
	// Read from [ui] as it is now: the config screen changes the trigger key
	// while the surface runs. A key that does not parse opens nothing, so it
	// is not listed; revier doctor names it.
	trigger, err := (&config.Config{UI: sf.ui}).TriggerKey()
	if err != nil {
		return targets
	}
	return append([]helpEntry{{key: string(trigger), desc: "open revier"}}, targets...)
}

// sortEntries orders by what a key does, so the target named first reads
// first, and by key where two keys do the same thing.
func sortEntries(es []helpEntry) {
	slices.SortFunc(es, func(a, b helpEntry) int {
		return cmp.Or(cmp.Compare(a.desc, b.desc), cmp.Compare(a.key, b.key))
	})
}

// body is what stands in the list's place while the screen is up. Each
// section is a table of its own: its key column is as wide as its widest key,
// since one column for the whole screen was as wide as its one long key, and
// set every short key far from what it does. A description too long for the
// line wraps under itself. A section's rule is what separates it from the one
// above, so no blank line does: the screen is read by scrolling, and a blank
// line is a row of keys less. The offset is the reader's: a survey arriving
// under the screen must not move it.
func (helpScreen) body(sf surface) bodyText {
	th, w := sf.theme, sf.list
	var lines []string
	for _, s := range helpSections(sf) {
		keyWidth := 0
		for _, e := range s.entries {
			keyWidth = max(keyWidth, lipgloss.Width(e.key))
		}
		lines = append(lines, strings.TrimSuffix(strings.TrimPrefix(screenHeading(th, s.title, w), "\n"), "\n"))
		for _, e := range s.entries {
			lines = append(lines, hang("  "+th.Help.Render(pad(e.key, keyWidth))+"  ", e.desc, w, th.ProjectName))
		}
	}
	return bodyText{text: strings.Join(lines, "\n"), offset: sf.offset, more: true}
}
