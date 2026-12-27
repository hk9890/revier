// Package theme holds every colour and glyph the TUI draws with.
//
// Styles are named by role, not by colour: a path and a key legend are both
// grey today, but they are separate roles, so one can change without the
// other. The TUI names roles and never a colour.
//
// Glyphs are a separate choice from the palette because a terminal program
// cannot ask which font is loaded. The Nerd Font set is the default, because
// the popup this replaces drew its icons from one and the surface is meant to
// look like it; a terminal without the font draws boxes, and picks the unicode
// set in [ui].
package theme

import (
	"image/color"
	"maps"
	"slices"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	catppuccin "github.com/catppuccin/go"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"
	"github.com/lucasb-eyer/go-colorful"
)

// Theme is a resolved palette and glyph set. Every field is ready to render
// with; there is no lookup at draw time.
type Theme struct {
	Name   string
	Glyphs Glyphs
	// Spinner is the frames a working agent's glyph cycles through in the
	// rows and the pane, and the mark of what revier is at work on: a
	// project it clones or opens a target of, and that target. The header's
	// count keeps Glyphs.Working, because a count that moves draws the eye to a
	// number that needs nothing.
	Spinner []string

	// Ground and Text are the terminal's own background and text colour while
	// the TUI has it, and nil to leave them: a light flavour cannot be read on
	// the dark ground most terminals have. In gives them to latte, for a
	// terminal that shows its colours; a theme no terminal was asked for has
	// none.
	Ground, Text color.Color

	Header      lipgloss.Style // the name a dialog gives itself, the session the start dialog's pane offers, and the label of the setting the cursor is on
	Heading     lipgloss.Style // a section title in the detail pane and on a screen, and the name over the fields of a target form's runtime, window or command
	Count       lipgloss.Style // a count that says nothing is wrong (a zero, an agent count's digits beside its state's glyph), and the quiet marks: a target's kind and its tree, the target a tab opens inside after its name on the project and config screens, a checkout's folder, how long ago an agent spoke, what a session holds on its row, and beside a tag value on the filter screen its box while not chosen and the number of projects that have it
	Match       lipgloss.Style // the letters of a name the filter matched
	Accent      lipgloss.Style // the filter mark, the text cursor, the tag expression on the filter button and on the filter screen, the icon of the project revier builds in, the done part of the curtain's progress bar, and what the filter screen chooses: a chosen value's box and a key's choice
	Cursor      lipgloss.Style // the selected row, and the curtain's button
	Hover       lipgloss.Style // the row, the button or the query field without the focus under the pointer: a band, or an underline in 16 colours and in none
	ProjectName lipgloss.Style // a project or target name, an agent's harness in a close plan, an agent's name in a pause plan, a program that reports its state, a session's name, a log line's message, what a key does in a hint, the filter button's label, the agent pane's copy buttons' glyph, a tag value on the filter screen, and the tag a search there finds, and a tag expression that does not parse
	NameDim     lipgloss.Style // the same name, for something not running, a state nothing is known of, a target that opens, the status of a project whose clone runs or whose workspace opens, a step that changes nothing or is only planned, a step a walk runs, waits for or skipped, the line that counts the projects a cut plan leaves out and what they hold, a text field's placeholder and suggestion, the word none in place of a value that is not set on a settings row and in a form, the words in place of a description a tag has none of on the config screen, the hint where a list is empty, why a session was saved, a note the footer shows in place of its keys, the note of a clone that runs in front of them, why a pause plan skips an agent, the word of the pause button of an agent it cannot ask, the pause choice of a confirm that asks no agent, a tag value on the filter screen that no project has under the other choices, the name of this machine on the bar, and the state of its own row among the machines
	Path        lipgloss.Style // a project path, the note of a settings row, what a program reports it does, an agent's harness in a pause plan, a closed project's hollow mark, the spinner in the place of a project's mark while revier is at work on it, a session's ID, what the session the start dialog offers holds, an agent's address, model, mention, conversation id and Cache line in the agent pane while its cache has more than 20 minutes left or is cold, the steps of a plan under a confirm too narrow for the pane, and the dot between two key hints, or a hint and a count or a note
	PathMissing lipgloss.Style // a path whose directory does not exist, a project file that does not load (its row note and its reason in the pane), a target the configuration refuses (its state in the pane, its reason on the project and config screens), a step that left something as it was, why a close step's agents could not be read, and the line that says a folder is not there
	Meta        lipgloss.Style // what a screen or a line says about itself: a subtitle, a note, what Enter does, the targets a new project gets, what tags.md says a tag means, the message a pause types, the line of the pane, the body or the curtain that says more is below, and a step's name and the count of steps on the curtain
	Label       lipgloss.Style // the label column in front of a value (Status, Path, a setting's name), a tag key on the filter screen, its also label, and the open key over its values, and the mark of the row a section keeps
	Remote      lipgloss.Style // anything living on another machine, and the name of the machine this surface runs on, on the desktop of another
	Open        lipgloss.Style // a project or target that is up: plain, so colour is left to the agents
	Running     lipgloss.Style // a step or a check that went well
	Working     lipgloss.Style // an agent or a program in a turn
	Done        lipgloss.Style // an agent or a program done with a result the user has not seen
	Idle        lipgloss.Style // an agent or a program at rest
	Attention   lipgloss.Style // an agent or a program blocked on the user or stopped on an error, errors, a step of a walk that failed, a status its command says is critical, why a default filter being typed does not parse, the count of agents a close would end, a question that deletes something, a quit held back as it would cancel a clone, and a close that left projects open
	Expiring    lipgloss.Style // a cache in its last 5 minutes: red as an agent that needs you, but not bold, so it does not read as one
	Warning     lipgloss.Style // a status its command says is near a limit, a cache in its last 20 minutes, the mark of a warning line in the logs, what a save could not record, and a remote machine's revier version that differs from this machine's
	Border      lipgloss.Style // pane separators, the part of the curtain's progress bar still to do, and the line at the popup's edge
	Help        lipgloss.Style // every key hint: the legend, a button's key, a target key; also a status segment its command gives no level, the separator between two segments of a status that is not stale, the build version, and the curtain's button once the walk is cancelled
	Stale       lipgloss.Style // a status whose command failed since it last answered: a step under a key hint, and faint where the terminal does not show that step
	Frame       lipgloss.Style // the block the whole surface is rendered in
	Outside     lipgloss.Style // the name of a project the tag filter hides, on a row that shows because an agent there waits for the user, or because the surface wrote it, starts on it or ended a restore on it

	// lifts are the dim greys as the selected row and the band under the
	// pointer draw them, a step or two up their ladder: on a band they would be
	// the hardest text on the screen to read, and the row with the band is the
	// one being read. The dim name's lift stays under the text colour, except
	// in latte, so a stopped project's name still differs from an open one's
	// there.
	lifts []lift
}

// lift is one dim grey and the one a band draws it in.
type lift struct{ from, to color.Color }

// Glyphs is the marker set. Every glyph is one cell wide, whatever the set.
//
// Each column of a row means one thing. The mark says whether the project is
// open, or spins while revier is at work on it; the agent glyphs, each with its count, say what its agents are doing.
// A "!" in the mark column for an agent that wanted the user read as
// punctuation, and said again what the right-hand side said.
type Glyphs struct {
	Running string // the project is open; the logs mark a WARN line with it too
	Stopped string // it is not
	Cursor  string // the bar down the left of the selected row
	// Kept stands in the cursor's column on the row a section keeps while
	// the focus is in another section: thinner than the cursor, so the two
	// differ where a terminal draws no colour.
	Kept string

	// What an agent is doing. The agent list's pane puts each beside the
	// state in words; a project's row puts it in front of a count, and an
	// agent's row in front of what the agent does, so there a glyph is read
	// on its own.
	NeedsYou string // it is blocked: it asked for the user and waits
	Error    string // it failed and stopped; the logs mark an ERROR line with it too
	Done     string // it finished a piece of work the user has not seen
	Working  string // it is in a turn
	Idle     string // it is at rest, waiting for the next prompt
	Unknown  string // its probe could not tell

	// What a session restore does with a target or an agent: start it, keep
	// the one already open, or skip it. Each stands beside the operation in
	// words. A close marks a step it made with Keep: done, nothing left to do.
	// Close marks a close a plan holds, a step that will happen: with Skip's
	// mark it read as one that will not.
	Start string
	Keep  string
	Skip  string
	Close string

	// Folder and NoFolder are an icon column in front of the name: whether
	// the project's directory is on this machine. A set draws both or
	// neither. A set without them does not mark a missing directory on the
	// row, and gives the name the room; the pane says it.
	Folder   string
	NoFolder string
	// Remote stands in front of a machine on the machines screen, on the top line
	// of every screen of another machine, and on the page that connects to one. A
	// set that draws the folder draws this too.
	Remote string
	// Builtin takes the folder column for the project revier builds in and
	// no file declares. A set that draws the folder draws this too.
	Builtin string

	// Window and Container are a kind column in front of a target's name in
	// the pane: a target that is a window of its own, and one whose instance
	// holds tabs. A set draws both or neither. Branch and LastBranch take the
	// column for a tab, under its container, so the tree says what is inside
	// what; every set draws them.
	Window     string
	Container  string
	Branch     string
	LastBranch string

	// Cache stands in front of the minutes an agent's prompt cache stays
	// warm.
	Cache string

	// Copy is the button after a value of the agent pane that a click puts
	// on the clipboard. Every set draws it.
	Copy string

	// More stands in front of "more" on the last line of the pane, of the
	// body's scrolled text, or of an agent's terminal scrolled up, while it
	// holds more below than it shows.
	// Every set draws it.
	More string
}

// The three glyph sets. Nerd is the default: it says things with icons - a
// bell for an agent that wants you, which reads as a call rather than as
// punctuation - and needs a patched font. Unicode says the same with the
// characters any font a terminal ships with has. ASCII is for a terminal whose
// font is not yours.
//
// The cursor is a half block in every set but ASCII: a bar the height of the
// row reads as "this one" from across the screen, where a chevron in front of
// the first line reads as punctuation (fzf draws its selection the same way).
//
// The unicode agent glyphs are one family: a diamond for an agent waiting on
// the user, solid when it is blocked on an answer, dotted when it is done
// with a result not seen yet, and hollow when it is at rest; a cross for
// one that failed. A working agent's glyph is a spinner's first frame in
// every set: the rows animate it, and the header shows it still.
var glyphSets = map[string]Glyphs{
	"unicode": {
		Running: "\u25cf", Stopped: "\u25cb", Cursor: "\u258c", Kept: "\u258f",
		NeedsYou: "\u25c6", Error: "\u2716", Done: "\u25c8", Working: "\u280b", Idle: "\u25c7", Unknown: "?",
		Start: "\u25b6", Keep: "\u2713", Skip: "\u2715", Close: "\u25a0",
		Window: "\u25a1", Container: "\u25a3", Branch: "\u251c", LastBranch: "\u2514",
		Cache: "\u26c1", More: "\u2193", Copy: "\u29c9",
	},
	"nerd": {
		Running:    "\u25cf", // a circle, as in the unicode set: the icon font's is larger than the text
		Stopped:    "\u25cb", // the same circle, hollow
		Cursor:     "\u258c", // a half block, as in the unicode set
		Kept:       "\u258f", // a one-eighth block, as in the unicode set
		NeedsYou:   "\uf0f3", // nf-fa-bell
		Error:      "\uf00d", // nf-fa-times: a triangle drew the same red point as the bell
		Done:       "\uf058", // nf-fa-check_circle
		Working:    "\u280b", // braille, the first spinner frame
		Idle:       "\uf04c", // nf-fa-pause
		Unknown:    "\uf128", // nf-fa-question
		Start:      "\uf04b", // nf-fa-play
		Keep:       "\uf00c", // nf-fa-check
		Skip:       "\uf05e", // nf-fa-ban
		Close:      "\uf04d", // nf-fa-stop
		Folder:     "\uf07b", // nf-fa-folder
		NoFolder:   "\uf114", // nf-fa-folder_o
		Remote:     "\uf233", // nf-fa-server
		Builtin:    "\uf013", // nf-fa-cog
		Window:     "\uf2d0", // nf-fa-window_maximize
		Container:  "\uf2d2", // nf-fa-window_restore
		Branch:     "\u251c", // a box-drawing tee, as in the unicode set
		LastBranch: "\u2514", // a box-drawing corner
		Cache:      "\uf472", // nf-oct-database
		More:       "\u2193", // an arrow, as in the unicode set
		Copy:       "\uf0c5", // nf-fa-copy
	},
	"ascii": {
		Running: "*", Stopped: "-", Cursor: ">", Kept: ":",
		NeedsYou: "!", Error: "X", Done: "#", Working: "|", Idle: ".", Unknown: "?",
		Start: "+", Keep: "=", Skip: "x", Close: "-",
		Branch: "|", LastBranch: "`", Cache: "c", More: "v", Copy: "C",
	},
}

// spinners are the frames per glyph set. Nerd takes the braille frames too:
// the font's spinner icons are rotations of one picture, not a sequence. The
// frames are a few dots that travel round the cell: frames that filled it
// with one dot missing moved too little to read as turning.
var spinners = map[string][]string{
	"unicode": brailleFrames,
	"nerd":    brailleFrames,
	"ascii":   {"|", "/", "-", "\\"},
}

var brailleFrames = []string{"\u280b", "\u2819", "\u2839", "\u2838", "\u283c", "\u2834", "\u2826", "\u2827", "\u2807", "\u280f"}

var flavors = map[string]catppuccin.Flavor{
	"catppuccin-mocha":     catppuccin.Mocha,
	"catppuccin-macchiato": catppuccin.Macchiato,
	"catppuccin-frappe":    catppuccin.Frappe,
	"catppuccin-latte":     catppuccin.Latte,
}

// DefaultTheme and DefaultGlyphs are what an empty configuration gets.
const (
	DefaultTheme  = "catppuccin-mocha"
	DefaultGlyphs = "nerd"
)

// Themes and GlyphSets report the valid names, sorted, for an error message.
func Themes() []string    { return slices.Sorted(maps.Keys(flavors)) }
func GlyphSets() []string { return slices.Sorted(maps.Keys(glyphSets)) }

// Default is the theme with no configuration.
func Default() Theme {
	t, err := Lookup(DefaultTheme, DefaultGlyphs)
	if err != nil {
		// Unreachable: both defaults are keys of the maps above, and a test
		// pins that. Returning a zero Theme would render an invisible TUI.
		panic("theme: defaults do not resolve: " + err.Error())
	}
	return t
}

// Lookup resolves a theme name and a glyph set name. An empty name means the
// default, so a configuration that sets one and not the other works.
func Lookup(name, glyphs string) (Theme, error) {
	if name == "" {
		name = DefaultTheme
	}
	if glyphs == "" {
		glyphs = DefaultGlyphs
	}
	f, ok := flavors[name]
	if !ok {
		return Theme{}, &UnknownError{Kind: "theme", Name: name, Valid: Themes()}
	}
	g, ok := glyphSets[glyphs]
	if !ok {
		return Theme{}, &UnknownError{Kind: "glyph set", Name: glyphs, Valid: GlyphSets()}
	}
	t := fromFlavor(name, f, g, colorprofile.TrueColor)
	t.Spinner = spinners[glyphs]
	return t, nil
}

// fromFlavor maps a Catppuccin flavour onto the roles. Each colour is the one a
// terminal with profile p shows.
//
// Colour says what an agent does and little else: red for one that needs
// you or failed, green for one done, blue for one in a turn, sky for one at
// rest. A project that is open and a target that is up are plain text, so
// those colours are what the eye finds on a screen of ninety rows. Done is
// green and not yellow because Catppuccin gives green to success and yellow to
// warnings, and revier has warnings of its own in yellow: a done agent drawn
// in them read as one more warning. Mocha's yellow is also brighter than its
// text, so a done agent outshone the red one that needs you. Blue is a
// section's heading too; mauve is the cursor and anything remote.
//
// Everything else is a step on one ladder of greys: a path and a key hint,
// then a dim name, a note, a label and an open mark, then a name. The first
// step is the one nearest a WCAG AA contrast on the flavour's base. The dim
// step is two above it: one step up, a dim name and the path under it were
// too close to read as two greys. Frappe's first step is one further up, in true
// colour alone: in 256 and in 16 colours it falls on a teal, the hue of an agent
// at rest. Its dim step stays, one step above the path: a stopped project's name
// must differ from an open one's more than from the path under it. A light
// flavour's greys are paler than its text, so its ladder starts two steps
// further up, and its accents are taken towards its text: a pale green on a pale
// ground does not read.
//
// A terminal of 16 or 256 colours can show two of these as one. An accent
// that falls on a grey is taken less far towards the text, and keeps the
// flavour's own colour where it still falls on one, except an agent in a
// turn, whose blue falls on the greys in 16 colours and so takes the
// terminal's own blue; a grey that falls on an accent is not lifted, and a
// stale status that falls on a key hint, as it does where the terminal shows
// no colour, is drawn faint, so each still reads as what it is.
//
// A missing path is yellow, not red: on a machine that has a third of the
// checkouts, red on every third row drowned out the red that means an agent
// wants you. And the counts on the rule are quiet, so the one red count among
// them is the one that needs reading.
func fromFlavor(name string, f catppuccin.Flavor, g Glyphs, p colorprofile.Profile) Theme {
	c := func(col catppuccin.Color) color.Color { return inProfile(col.Hex, p) }
	fg := func(col catppuccin.Color) lipgloss.Style {
		return lipgloss.NewStyle().Foreground(c(col))
	}
	accent := fg
	ladder := []catppuccin.Color{f.Overlay0(), f.Overlay1(), f.Overlay2(), f.Subtext0(), f.Subtext1(), f.Text()}
	grey := func(col color.Color) bool {
		for _, g := range ladder {
			if sameColor(col, c(g)) {
				return true
			}
		}
		return false
	}
	first := 1
	if f.Name() == "frappe" && p == colorprofile.TrueColor {
		first = 2
	}
	dim := 3
	if f.Name() == "latte" {
		first, dim = 3, 4
		text, _ := colorful.Hex(f.Text().Hex)
		accent = func(col catppuccin.Color) lipgloss.Style {
			a, _ := colorful.Hex(col.Hex)
			for _, share := range []float64{0.6, 0.5, 0.4} {
				if deep := inProfile(a.BlendLab(text, share).Hex(), p); !grey(deep) {
					return lipgloss.NewStyle().Foreground(deep)
				}
			}
			return fg(col)
		}
	}
	step := func(i int) catppuccin.Color { return ladder[min(i, len(ladder)-1)] }
	stale := fg(step(first - 1))
	if p == colorprofile.ASCII || sameColor(c(step(first-1)), c(step(first))) {
		stale = fg(step(first)).Faint(true)
	}
	// In 16 colours every Catppuccin blue falls on bright blue, the slot the
	// greys fall on too: an agent in a turn takes the terminal's own blue
	// there, so it does not read as a path.
	working := accent(f.Blue())
	if grey(working.GetForeground()) {
		working = lipgloss.NewStyle().Foreground(ansi.Blue)
	}
	red := lipgloss.NewStyle().Foreground(attentionRed(f.Red().Hex, p))
	// In 16 colours latte's yellow falls on bright red: a warning takes the
	// terminal's own yellow there, so it does not read as an error.
	yellow := accent(f.Yellow())
	if sameColor(yellow.GetForeground(), red.GetForeground()) {
		yellow = lipgloss.NewStyle().Foreground(ansi.Yellow)
	}
	// In 16 colours every Catppuccin peach falls on bright red: a match is
	// underlined there, so its letters do not read as an alarm.
	match := accent(f.Peach()).Bold(true)
	if sameColor(match.GetForeground(), red.GetForeground()) {
		match = fg(f.Text()).Bold(true).Underline(true)
	}
	lifts := []lift{
		{from: c(step(first)), to: c(step(first + 2))},
		{from: c(step(dim)), to: c(step(dim + 1))},
	}
	t := Theme{
		Name:        name,
		Glyphs:      g,
		Header:      fg(f.Text()).Bold(true),
		Heading:     fg(f.Blue()).Bold(true),
		Count:       fg(step(first)),
		Match:       match,
		Accent:      fg(f.Mauve()),
		Cursor:      cursorBand(f, p),
		Hover:       hoverBand(f, p),
		ProjectName: fg(f.Text()),
		NameDim:     fg(step(dim)),
		Path:        fg(step(first)),
		PathMissing: yellow,
		Meta:        fg(step(dim)),
		Label:       fg(step(dim)),
		Remote:      fg(f.Mauve()),
		Open:        fg(step(dim)),
		Running:     accent(f.Green()),
		Working:     working,
		Done:        accent(f.Green()),
		Idle:        accent(f.Sky()),
		Attention:   red.Bold(true),
		Expiring:    red,
		Warning:     yellow,
		Border:      fg(f.Surface1()),
		Help:        fg(step(first)),
		Stale:       stale,
		Frame:       fg(f.Text()),
		Outside:     fg(step(dim)).Italic(true),
	}
	for _, l := range lifts {
		if !t.coloured(l.from) && !t.coloured(l.to) {
			t.lifts = append(t.lifts, l)
		}
	}
	return t
}

// cursorBand is the selected row's band, with the cursor's colour on it. It is
// half way from the flavour's first surface to its second: on the second the
// text had less contrast than on the rows not selected, and the first is too
// near the band under the pointer. In 256 colours a dark band is the nearest
// grey, as the cube has none so dark. In 16 colours latte's band falls on a blue
// as light as every text on it, so the row is in reverse video, the terminal's
// own two colours.
func cursorBand(f catppuccin.Flavor, p colorprofile.Profile) lipgloss.Style {
	light := f.Name() == "latte"
	if light && p == colorprofile.ANSI {
		return lipgloss.NewStyle().Reverse(true).Bold(true)
	}
	half := between(f.Surface0(), f.Surface1(), 0.5)
	band := inProfile(half.Hex(), p)
	if p == colorprofile.ANSI256 && !light {
		band = nearestGrey(half)
	}
	return lipgloss.NewStyle().Foreground(inProfile(f.Mauve().Hex, p)).Background(band).Bold(true)
}

// hoverBand is the band under the pointer, about as far from the base as from
// the selected row's band. In 256 colours it is the nearest grey, and latte's a
// paler one, as the selection's is paler there. 16 colours have no second band
// to give, and a terminal that shows no colour has none, so the row is
// underlined.
func hoverBand(f catppuccin.Flavor, p colorprofile.Profile) lipgloss.Style {
	switch {
	case p == colorprofile.ANSI, p == colorprofile.ASCII:
		return lipgloss.NewStyle().Underline(true)
	case p == colorprofile.ANSI256 && f.Name() == "latte":
		return lipgloss.NewStyle().Background(nearestGrey(between(f.Base(), f.Surface0(), 0.5)))
	case p == colorprofile.ANSI256:
		return lipgloss.NewStyle().Background(nearestGrey(between(f.Base(), f.Surface0(), 0.8)))
	}
	return lipgloss.NewStyle().Background(lipgloss.Color(between(f.Base(), f.Surface0(), 0.8).Hex()))
}

// between is the colour that far of the way from one to another.
func between(from, to catppuccin.Color, share float64) colorful.Color {
	a, _ := colorful.Hex(from.Hex)
	b, _ := colorful.Hex(to.Hex)
	return a.BlendLab(b, share)
}

// coloured reports a colour one of the accent roles draws in.
func (t Theme) coloured(col color.Color) bool {
	for _, s := range []lipgloss.Style{t.Heading, t.Match, t.Accent, t.PathMissing, t.Remote, t.Running, t.Working, t.Done, t.Idle, t.Attention, t.Expiring, t.Warning} {
		if sameColor(s.GetForeground(), col) {
			return true
		}
	}
	return false
}

// UnknownError is a configuration error that names what is valid, because a
// theme name is a guess until the user sees the list.
type UnknownError struct {
	Kind  string
	Name  string
	Valid []string
}

func (e *UnknownError) Error() string {
	return "unknown " + e.Kind + " " + strconv.Quote(e.Name) + "; valid: " + strings.Join(e.Valid, ", ")
}

// OnSelection is a style as it renders inside the selected row: the row's
// background, applied to every segment, so the highlight is continuous rather
// than one band per styled run. A dim grey is drawn lifted there (lifts). A
// row in reverse video has no other colour: one would be the band's there.
func (t Theme) OnSelection(s lipgloss.Style) lipgloss.Style {
	if t.Cursor.GetReverse() {
		return s.UnsetForeground().Reverse(true)
	}
	return t.lifted(s).Background(t.Cursor.GetBackground())
}

// lifted is a style with its dim grey as a band draws it (lifts).
func (t Theme) lifted(s lipgloss.Style) lipgloss.Style {
	for _, l := range t.lifts {
		if sameColor(s.GetForeground(), l.from) {
			return s.Foreground(l.to)
		}
	}
	return s
}

// sameColor compares two colours by value: the same palette colour can come
// as two types.
func sameColor(a, b color.Color) bool {
	ar, ag, ab, aa := a.RGBA()
	br, bg, bb, ba := b.RGBA()
	return ar == br && ag == bg && ab == bb && aa == ba
}

// OnHover is a style as it renders inside the row, button or query field the
// pointer is on. It is a step below the selection: while the pointer moves, two
// rows can be lit at once - the one the keys act on and the one the pointer is
// over - and which of them Enter means has to be readable at a glance. A key
// press puts the pointer out until it moves again. A dim grey is drawn lifted on
// the band (lifts); an underline is no band, and the text on it keeps its colour.
func (t Theme) OnHover(s lipgloss.Style) lipgloss.Style {
	if _, none := t.Hover.GetBackground().(lipgloss.NoColor); !none {
		s = t.lifted(s)
	}
	return s.Inherit(t.Hover)
}
