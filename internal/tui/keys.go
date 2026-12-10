package tui

import (
	"slices"
	"strings"

	"charm.land/bubbles/v2/help"
	"charm.land/bubbles/v2/key"

	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/theme"
)

// keyMap is every key the surface owns, declared once with the label the
// footer shows. A key and its help text cannot drift apart.
//
// There is no "q to quit": on the list every printable rune is a
// filter character, and a project called `queue` has to be reachable.
type keyMap struct {
	Up       key.Binding
	Down     key.Binding
	Home     key.Binding
	End      key.Binding
	PageUp   key.Binding
	PageDown key.Binding
	Enter    key.Binding
	Next     key.Binding
	Prev     key.Binding
	Back     key.Binding
	Quit     key.Binding
	Edit     key.Binding
	Close    key.Binding
	Delete   key.Binding
	Targets  key.Binding
	Switch   key.Binding
	Shutdown key.Binding
	Pause    key.Binding
	Logs     key.Binding
	Filter   key.Binding

	// actions are the configured action keys, in configuration order.
	actions []key.Binding
}

func newKeyMap(actions []config.Action) keyMap {
	k := keyMap{
		Up:   key.NewBinding(key.WithKeys("up", "ctrl+p"), key.WithHelp("↑", "up")),
		Down: key.NewBinding(key.WithKeys("down", "ctrl+n"), key.WithHelp("↓", "down")),
		// Home and end move the cursor to the first and last row, not in the
		// query: ctrl+a and ctrl+e do that there.
		Home:     key.NewBinding(key.WithKeys("home"), key.WithHelp("home", "first")),
		End:      key.NewBinding(key.WithKeys("end"), key.WithHelp("end", "last")),
		PageUp:   key.NewBinding(key.WithKeys("pgup"), key.WithHelp("pgup", "page up")),
		PageDown: key.NewBinding(key.WithKeys("pgdown"), key.WithHelp("pgdown", "page down")),
		Enter:    key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "open")),
		// Tab and not right: left and right move the cursor in the query.
		Next: key.NewBinding(key.WithKeys("tab"), key.WithHelp("tab", "next section")),
		Prev: key.NewBinding(key.WithKeys("shift+tab"), key.WithHelp("shift+tab", "previous section")),
		Back: key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "back")),
		Quit: key.NewBinding(key.WithKeys("ctrl+c"), key.WithHelp("ctrl+c", "quit")),
		// Alt and a letter, because every other free key is spoken for: a
		// bare letter filters, ctrl+e edits the query, and the ctrl chords are
		// where target keys and configured actions live. The surface matches
		// both before the query is offered the key, so the letter never
		// reaches the filter.
		Edit: key.NewBinding(key.WithKeys("alt+e"), key.WithHelp("alt+e", "edit")),
		// del closes what is open, and alt+del deletes what the configuration
		// holds. del is the query's forward delete as well, and closes only
		// with nothing right of the query's cursor, where a forward delete has
		// nothing to delete. ctrl+del is not the key: not every terminal
		// sends it apart from del, and legacyKey drops it.
		Close:  key.NewBinding(key.WithKeys("delete"), key.WithHelp("del", "close")),
		Delete: key.NewBinding(key.WithKeys("alt+delete", "alt+d"), key.WithHelp("alt+del", "delete")),
		// Tab walks the list and the agents only; the targets are one chord
		// away instead, so the walk stays two stops long.
		Targets: key.NewBinding(key.WithKeys("alt+t"), key.WithHelp("alt+t", "targets")),
		// The key that opens the surface, pressed on it: the other list. It
		// is declared as a chord and matched as one (switches), because a
		// press of space has no name a binding can spell.
		Switch: key.NewBinding(key.WithKeys(string(switchChord)), key.WithHelp(string(switchChord), "agents/projects")),
		// The shutdown's button is on the sessions screen; its key reaches
		// the wizard from the surface as well, so it is the surface's own.
		Shutdown: key.NewBinding(key.WithKeys(shutdownBarKey), key.WithHelp(shutdownBarKey, "shutdown")),
		// The pause's button is on the sessions screen too, and its key
		// reaches the screen from the surface, as the shutdown's does.
		Pause: key.NewBinding(key.WithKeys(pauseKey), key.WithHelp(pauseKey, "pause")),
		// The log is read from every screen, so its key is on no bar.
		Logs: key.NewBinding(key.WithKeys(logsKey), key.WithHelp(logsKey, "logs")),
		// The filter narrows both lists, so its key is the surface's, beside
		// the button at the end of the query line.
		Filter: key.NewBinding(key.WithKeys(filterKey), key.WithHelp(filterKey, "filter")),
	}
	for _, act := range actions {
		if act.Refused != nil {
			continue
		}
		c := actionChord(act)
		k.actions = append(k.actions, key.NewBinding(
			key.WithKeys(string(c)),
			key.WithHelp(string(c), act.Name),
		))
	}
	return k
}

// actionChord is an action's key in canonical form. A key that does not parse
// is empty, which no press is; config.Load has refused the action already.
func actionChord(act config.Action) core.Chord {
	c, _ := core.ParseChord(act.Key)
	return c
}

// claims reports whether a press on the surface is its own or an action's,
// which the surface matches before any target key. The action bar's keys are
// the surface's too: they are not on any binding, because a button carries
// its own key. A key of the pause screen's buttons alone is not: off that
// screen it reaches a target.
func (k keyMap) claims(c core.Chord) bool {
	var names []string
	for _, b := range slices.Concat(k.own(), k.actions) {
		names = append(names, b.Keys()...)
	}
	for _, a := range barActions {
		names = append(names, a.key)
	}
	return holds(names, c)
}

// reserved reports whether an action may not take the key: one the surface
// claims, or a button's of the pause screen, which an action would shadow
// there. config.SurfaceKeys refuses each of them for an action.
func (k keyMap) reserved(c core.Chord) bool {
	return holds(k.surfaceKeys(), c)
}

// surfaceKeys is every key of the surface's own: its bindings', and those of
// the action bar's and the pause screen's buttons.
func (k keyMap) surfaceKeys() []string {
	var names []string
	for _, b := range k.own() {
		names = append(names, b.Keys()...)
	}
	for _, a := range slices.Concat(barActions, pauseActions) {
		names = append(names, a.key)
	}
	return names
}

// holds reports whether one of the key names is the chord.
func holds(names []string, c core.Chord) bool {
	return slices.ContainsFunc(names, func(name string) bool {
		own, err := core.ParseChord(name)
		return err == nil && own == c
	})
}

// own is every binding of the surface's own, the action bar's aside.
func (k keyMap) own() []key.Binding {
	return []key.Binding{k.Up, k.Down, k.Home, k.End, k.PageUp, k.PageDown, k.Enter, k.Next, k.Prev, k.Back, k.Quit, k.Edit, k.Close, k.Delete, k.Targets, k.Switch, k.Shutdown, k.Pause, k.Filter}
}

// helpFor is the footer for a focus. Enter means something different in each
// section - a project opens, a target runs, an agent comes to the front - so
// the label comes from the focus and not from the binding. Enter is left out
// with no row under the cursor, and tab with no section to step to: each
// would answer nothing.
//
// Typing filters, which the query line says by its placeholder, so the footer
// does not. The actions and quit are the caller's to add: quit last, since
// every terminal program quits on ctrl+c, and a narrow footer cuts its end.
// The words are short for the same reason: "next section" and "clear/quit"
// cut the delete key off a footer of 140 columns. So the project list's Esc
// says the one thing it does now: leave is what it does where nothing is
// left to clear, as the caller knows, and clear otherwise.
func (k keyMap) helpFor(f focus, row, step bool, leave string) []key.Binding {
	enter, esc, tab := "open", "clear", "section"
	if leave != "" {
		esc = leave
	}
	switch f {
	case focusTargets:
		// Tab is not a step through the sections here: the targets are
		// reached by alt+t and left by Tab.
		enter, esc, tab = "go", "back", "back to projects"
	case focusAgents:
		enter, esc = "go to agent", "clear/back"
	}
	var out []key.Binding
	if row {
		out = append(out, helpKey("enter", enter))
	}
	if step {
		out = append(out, helpKey("tab", tab))
	}
	return append(out, helpKey("esc", esc))
}

// helpForDialog is the footer while a screen with no footer of its own is
// up. None of the surface's own keys act under it. step is the shutdown
// wizard's: on its confirm Enter runs the close, and on its result nothing is
// left to choose. scrolls is the help and pause screens': their scroll keys
// are offered only while the screen is longer than the body.
func (k keyMap) helpForDialog(d dialog, step shutStep, scrolls bool) []key.Binding {
	switch d {
	case dialogHelp:
		back := []key.Binding{helpKey("esc", "back"), k.Quit}
		if !scrolls {
			return back
		}
		return append([]key.Binding{helpKey("↑↓", "scroll"), helpKey("pgup/pgdown", "page"), helpKey("home/end", "top/bottom")}, back...)
	case dialogShutdown:
		switch step {
		case shutConfirm:
			return []key.Binding{helpKey("↑↓", "choose"), helpKey("enter", "confirm"), helpKey("esc", "back"), k.Quit}
		case shutDone:
			return []key.Binding{helpKey("esc", "back"), k.Quit}
		}
		return []key.Binding{helpKey("↑↓", "choose"), helpKey("enter", "next"), helpKey("esc", "back"), k.Quit}
	case dialogResume:
		return []key.Binding{helpKey("↑↓", "move"), helpKey("enter", "choose"), helpKey("esc", "start fresh"), k.Quit}
	case dialogPause:
		back := []key.Binding{helpKey("esc", "back"), k.Quit}
		if !scrolls {
			return back
		}
		return append([]key.Binding{helpKey("↑↓", "scroll"), helpKey("pgup/pgdown", "page")}, back...)
	}
	return nil
}

// configHelp is what the config screen's cursor is on, which decides its
// footer.
type configHelp int

const (
	configOnSetting configHelp = iota // a row whose value left, right and Enter step
	configTyping                      // the trigger key is typed
	configInForm                      // an action's form is up
	configOnAction
	configOnAdd
	configInPanelForm // a panel of a target's form is up
	configOnFormPanel // the target form's cursor is on a panel
	configOnFormHome  // the target form's cursor is on the home flag
	configOnFormAdd   // the target form's cursor is on the row that adds a panel
	configInTargetForm
	configOnText // a row whose value Enter types in place
)

// helpForConfig is the footer on the config screen. Every form says the
// same keys in the same order: tab and the arrows both step to the next
// field, Enter saves the form, Esc leaves it as it was.
func (k keyMap) helpForConfig(h configHelp) []key.Binding {
	field := helpKey("tab/↑↓", "move")
	cancel := helpKey("esc", "cancel")
	switch h {
	case configTyping:
		return []key.Binding{helpKey("enter", "save"), cancel, k.Quit}
	case configInForm, configInTargetForm:
		return []key.Binding{field, helpKey("enter", "save"), cancel, k.Quit}
	case configOnFormHome:
		return []key.Binding{field, helpKey("←→", "change"), helpKey("enter", "save"), cancel, k.Quit}
	case configOnFormPanel:
		return []key.Binding{field, helpKey("enter", "edit"), helpKey(k.Delete.Help().Key, "delete"), cancel, k.Quit}
	case configOnFormAdd:
		return []key.Binding{field, helpKey("enter", "add"), cancel, k.Quit}
	case configInPanelForm:
		return []key.Binding{field, helpKey("←→", "kind"), helpKey("enter", "keep"), cancel, k.Quit}
	case configOnAction:
		return []key.Binding{
			helpKey("↑↓", "move"), helpKey("enter", "edit"), helpKey(k.Delete.Help().Key, "delete"),
			helpKey("esc", "back"), k.Quit,
		}
	case configOnAdd:
		return []key.Binding{helpKey("↑↓", "move"), helpKey("enter", "add"), helpKey("esc", "back"), k.Quit}
	case configOnText:
		return []key.Binding{helpKey("↑↓", "move"), helpKey("enter", "edit"), helpKey("esc", "back"), k.Quit}
	}
	return []key.Binding{helpKey("↑↓", "move"), helpKey("←→/enter", "change"), helpKey("esc", "back"), k.Quit}
}

// targetHelp is the highlighted project's own target keys. They come from the
// row rather than from configuration, because which keys do anything depends
// on which project the cursor is on.
func (k keyMap) targetHelp(keys []targetKeyHelp) []key.Binding {
	out := make([]key.Binding, 0, len(keys))
	for _, t := range keys {
		out = append(out, helpKey(t.key, t.name))
	}
	return out
}

// helpKey is a help entry. The keys it declares are never matched against -
// key routing uses the fields of keyMap - so a label like "type" is allowed.
func helpKey(k, desc string) key.Binding {
	return key.NewBinding(key.WithKeys(k), key.WithHelp(k, desc))
}

// keyHint is a key and what it does, for a line the footer's help does not
// draw: a question's answers, the curtain's keys. A hint with no key is a
// note between them.
type keyHint struct{ key, does string }

// keyHints draws hints as the footer draws its keys: the key in the key
// colour, what it does in the text colour, a dot between two. A key is one
// colour wherever it stands.
func keyHints(th theme.Theme, hints ...keyHint) string {
	var b strings.Builder
	for i, h := range hints {
		if i > 0 {
			b.WriteString(th.Path.Render(" " + barSeparator + " "))
		}
		if h.key != "" {
			b.WriteString(th.Help.Render(h.key))
			if h.does != "" {
				b.WriteString(" ")
			}
		}
		b.WriteString(th.ProjectName.Render(h.does))
	}
	return b.String()
}

func newHelp(th theme.Theme) help.Model {
	h := help.New()
	h.Styles.ShortKey = th.Help
	h.Styles.ShortDesc = th.ProjectName
	h.ShortSeparator = " " + barSeparator + " "
	h.Styles.ShortSeparator = th.Path
	h.Styles.Ellipsis = th.Help
	return h
}
