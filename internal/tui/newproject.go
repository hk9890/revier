package tui

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/hk9890/revier/internal/app"
	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/theme"
	"github.com/hk9890/revier/pkg/revier"
)

// The new-project screen. The field takes one of three things:
//
//   - a full path, starting with / or ~, which Tab completes: Enter adds that
//     folder;
//   - a name: Enter asks which of the folders the projects live in it goes
//     in, and adds it there;
//   - a git clone URL: as a name, with the repository's name, and the
//     project is cloned into its folder.
//
// A folder that is not there is created after asking; a clone creates its
// own. The project name is the folder's base name, as `revier new` derives
// it. It writes the same file that command writes, and the project is a row
// the moment it lands.

type newStep int

const (
	newField newStep = iota // typing
	newRoot                 // choosing the folder a name goes in
	newMkdir                // asking to create the folder a full path names, which is not there
)

// createScreen is the new-project screen while it is up.
type createScreen struct {
	step newStep
	path textinput.Model // the directory field
	rows []string        // what the screen lists under the field
	row  int             // the chosen one of rows, -1 for none
	dir  string          // the folder the screen asks to create
	list choiceList      // where the rows are drawn, for a click
}

func newCreateScreen(th theme.Theme) createScreen {
	in := newPrompt(th, "~/dev/example, a name, or a git clone URL")
	in.CharLimit = 512
	return createScreen{path: in, row: -1}
}

// created is a project the screen wrote. It is a row of the surface the
// moment it lands, and is cloned when its folder is to come from a
// repository.
type created struct {
	project core.Project
	clone   bool // its directory is to be cloned from the project's URL
}

func (c created) apply(m *Model) tea.Cmd {
	m.addProject(c.project)
	if !c.clone {
		return nil
	}
	return m.becomes(m.clone(c.project))
}

// newBarKey opens the screen that adds a project.
const newBarKey = "alt+n"

// openCreate is the "new" button and alt+n. The cursor comes back to the
// list first, so the surface the screen stands over is the one it is left on.
func (m Model) openCreate() (tea.Model, tea.Cmd) {
	m.err = nil
	cmd := m.create.open()
	m.toList()
	m.screen = m.create
	m.body.SetYOffset(0)
	return m, cmd
}

// addProject puts a project just written in as the selected row, at once and not a
// refresh later, as its file alone gives it: no survey has looked for what of it
// runs (Model.looked). The screen that wrote it closes, and a query that hides it
// goes. A file of the built-in's name takes its place. It stands where the next start puts it: among the files by file name, before the
// built-in, and its row among the rows that need the user as much.
func (m *Model) addProject(p core.Project) {
	rest := without(m.projects, p.Name)
	at := slices.IndexFunc(rest, func(o core.Project) bool {
		return config.IsBuiltin(o) || filepath.Base(o.File) > filepath.Base(p.File)
	})
	if at < 0 {
		at = len(rest)
	}
	m.projects = slices.Insert(rest, at, p)
	m.writes++
	m.setKeys()
	m.report.Views = withoutView(m.report.Views, p.Name)
	views := append(withoutView(m.views, p.Name), m.core.Unsurveyed([]core.Project{p})...)
	place := func(v revier.ProjectView) int {
		if i := slices.IndexFunc(m.projects, func(o core.Project) bool { return o.Name == v.Project.Name }); i >= 0 {
			return i
		}
		return len(m.projects)
	}
	slices.SortStableFunc(views, func(a, b revier.ProjectView) int { return cmp.Compare(place(a), place(b)) })
	m.views = m.sorted(views)
	m.screen = nil
	m.agents.shown, m.agents.keep = false, nil
	m.start = p.Name // the cursor's place also when the first survey answers
	m.layout()
	m.keepListed(p.Name)
	m.reload()
	m.selectListed(p.Name)
}

// open clears the field for a new visit.
func (s *createScreen) open() tea.Cmd {
	s.path.SetValue("")
	s.step = newField
	s.syncRows()
	return s.path.Focus()
}

// key is every press on the screen: it closes, or writes a project. A step
// with no row to choose is text, which ↑ and ↓ scroll: on a short terminal
// it runs past the body. Each step is read from its top, and so is the text
// over the rows of what is typed.
func (s *createScreen) key(sf surface, msg keyPress) (outcome, tea.Cmd) {
	if !s.choosing() {
		switch {
		case key.Matches(msg, sf.keys.Up):
			return outcome{scroll: -1}, nil
		case key.Matches(msg, sf.keys.Down):
			return outcome{scroll: 1}, nil
		}
	}
	step, typed := s.step, s.path.Value()
	res, cmd := s.stepKey(sf, msg)
	if s.step != step || s.path.Value() != typed {
		res.scroll = -allRows
	}
	return res, cmd
}

// stepKey is a press on the step in view. Esc goes back a step, and from the
// field closes the screen.
func (s *createScreen) stepKey(sf surface, msg keyPress) (outcome, tea.Cmd) {
	var res outcome
	if key.Matches(msg, sf.keys.Quit) {
		return res, tea.Quit
	}
	switch s.step {
	case newRoot:
		return s.rootKey(sf, msg)
	case newMkdir:
		return s.mkdirKey(sf, msg)
	}
	switch {
	case key.Matches(msg, sf.keys.Back):
		res.then = goes{layout: true}
		s.path.Blur()
		return res, nil
	case key.Matches(msg, sf.keys.Enter):
		return s.submitField(sf), nil
	case key.Matches(msg, sf.keys.Next):
		s.completePath()
		return res, nil
	case key.Matches(msg, sf.keys.Down):
		return s.choose(+1), nil
	case key.Matches(msg, sf.keys.Up):
		return s.choose(-1), nil
	}
	if altRune(msg) {
		return res, nil
	}
	before := s.path.Value()
	in, cmd := typeIn(s.path, msg, sf)
	s.path = in
	if in.Value() != before {
		s.syncRows()
	}
	return res, cmd
}

// rootKey is the step that chooses the folder a name or a clone goes in.
func (s *createScreen) rootKey(sf surface, msg keyPress) (outcome, tea.Cmd) {
	var res outcome
	switch {
	case key.Matches(msg, sf.keys.Back):
		s.step = newField
		s.syncRows()
		return res, s.path.Focus()
	case key.Matches(msg, sf.keys.Enter):
		res = s.addOrMake(sf, s.fieldDir())
		if res.err != nil && s.saysRefusal(sf, res.err) {
			return outcome{}, nil
		}
		return res, nil
	case key.Matches(msg, sf.keys.Down):
		return s.choose(+1), nil
	case key.Matches(msg, sf.keys.Up):
		return s.choose(-1), nil
	}
	return res, nil
}

// choose moves the choice a row, where there is one. The first row is read
// with the text over it. Over it, the choice is the path typed, in the field's
// step.
func (s *createScreen) choose(step int) outcome {
	first := 0
	if s.step == newField {
		first = -1
	}
	s.row = min(max(s.row+step, first), len(s.rows)-1)
	if s.row > 0 {
		return outcome{}
	}
	return outcome{scroll: -allRows}
}

// addOrMake adds dir when it is a folder, and clones into it or creates it
// when it is not there, with no question: the step already said what Enter
// does, and a new name's folder is never there.
func (s *createScreen) addOrMake(sf surface, dir string) outcome {
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		return s.addOrAsk(sf, dir)
	}
	if err := config.CanCreate(sf.projects, config.NameFor(dir), dir); err != nil {
		return outcome{err: err}
	}
	return s.make(sf, dir)
}

// choosing reports a step with rows to choose from, which ↑ and ↓ move
// through.
func (s *createScreen) choosing() bool {
	return s.step != newMkdir && len(s.rows) > 0
}

// mkdirKey is the question whether to create the folder a full path names.
// Esc goes back to the field.
func (s *createScreen) mkdirKey(sf surface, msg keyPress) (outcome, tea.Cmd) {
	switch {
	case key.Matches(msg, sf.keys.Back):
		s.step = newField
		return outcome{}, s.path.Focus()
	case key.Matches(msg, sf.keys.Enter):
		// A folder that appeared since the question is added as one that was
		// there.
		if _, err := os.Stat(s.dir); !os.IsNotExist(err) {
			return s.addOrAsk(sf, s.dir), nil
		}
		return s.make(sf, s.dir), nil
	}
	return outcome{}, nil
}

// make writes the project for dir, which is not there: cloned from the URL
// in the field, else created.
func (s *createScreen) make(sf surface, dir string) outcome {
	if url := s.typed(); isCloneURL(url) {
		return s.cloneInto(sf, dir, url)
	}
	return s.mkdirProject(sf, dir)
}

// mkdirProject writes the project for dir, then creates dir. The file comes
// first, so a file that cannot be written leaves no folder behind.
func (s *createScreen) mkdirProject(sf surface, dir string) outcome {
	p, err := s.write(sf, dir, "")
	if err != nil {
		return outcome{err: err}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return outcome{then: created{project: p}, err: fmt.Errorf("project %q is written, but its folder is not: %w", p.Name, err)}
	}
	return outcome{then: created{project: p}}
}

// cloneInto writes the project for url at dir, which is not there yet, to be
// cloned; git creates the folder.
func (s *createScreen) cloneInto(sf surface, dir, url string) outcome {
	p, err := s.write(sf, dir, url)
	if err != nil {
		return outcome{err: err}
	}
	return outcome{then: created{project: p, clone: true}}
}

func (s *createScreen) typed() string { return strings.TrimSpace(s.path.Value()) }

// fieldPath is the full path Enter adds: where the name goes in the folder
// chosen for it, the row chosen under the field, or the field itself.
func (s *createScreen) fieldPath() string {
	switch {
	case s.step == newRoot:
		return s.rootTarget(s.row)
	case s.row >= 0:
		return s.rows[s.row]
	}
	return s.typed()
}

// fieldDir is fieldPath in full.
func (s *createScreen) fieldDir() string { return fullDir(s.fieldPath()) }

// fullDir is a path as typed in full, with the home directory for its ~.
func fullDir(path string) string { return filepath.Clean(config.ExpandHome(path)) }

// syncRows lists the subdirectories that complete a full path. A name lists
// nothing until Enter asks where it goes.
func (s *createScreen) syncRows() {
	s.row = -1
	s.rows = nil
	if typed := s.typed(); isFullPath(typed) {
		s.rows = subdirs(typed)
	}
}

// completePath is Tab on a full path: the chosen row, the only row, or the
// part every row shares. A row is a directory, so it goes in with the
// separator that lists what is inside it.
func (s *createScreen) completePath() {
	typed := s.typed()
	next := typed
	switch {
	case s.row >= 0:
		next = s.rows[s.row] + "/"
	case len(s.rows) == 1:
		next = s.rows[0] + "/"
	case len(s.rows) > 1:
		next = commonPrefix(s.rows)
	}
	if len(next) <= len(typed) {
		return
	}
	s.path.SetValue(next)
	s.path.CursorEnd()
	s.syncRows()
}

// submitField is Enter in the field: a full path is added, or asked about;
// a name or a clone URL goes on to choose its folder.
//
// config.toml is read again for it: another window can have mended it since the
// surface read it, or broken it. The surface then takes what it says now too.
func (s *createScreen) submitField(sf surface) outcome {
	if s.typed() == "" {
		return outcome{err: errors.New("give a full path, a name, or a clone URL")}
	}
	cfg, err := config.Read(sf.configRoot)
	if err != nil {
		return outcome{err: err}
	}
	res := s.submit(sf, cfg)
	if sameTables(cfg.Targets, sf.shared) && sameTables(cfg.Agents, sf.named) {
		return res
	}
	if res.then == nil {
		res.then = filesChanged{}
	} else {
		res.then = overChangedFiles{res.then}
	}
	return res
}

func sameTables(a, b []map[string]any) bool {
	return slices.EqualFunc(a, b, func(a, b map[string]any) bool { return reflect.DeepEqual(a, b) })
}

// overChangedFiles is an effect of a press that found config.toml changed too
// (filesChanged).
type overChangedFiles struct{ then effect }

func (o overChangedFiles) apply(m *Model) tea.Cmd {
	return tea.Batch(o.then.apply(m), filesChanged{}.apply(m))
}

// submit is Enter in a field that holds something, under cfg.
func (s *createScreen) submit(sf surface, cfg *config.Config) outcome {
	if _, err := s.refusal(sf.projects, newFaultsOf(cfg.Targets, cfg.Inherited())); err != nil {
		if s.saysRefusal(sf, err) {
			return outcome{}
		}
		return outcome{err: err}
	}
	if isFullPath(s.typed()) {
		return s.addOrAsk(sf, s.fieldDir())
	}
	s.step = newRoot
	s.rows = projectRoots(sf.projects)
	s.row = 0
	s.path.Blur()
	return outcome{}
}

// newFaults is why a config.toml makes no new project (config.SharedFault): any,
// with a git URL or none, and bare, with none. The check loads a project, so it
// runs when the file is read and not when the screen is drawn.
type newFaults struct{ any, bare error }

func newFaultsOf(shared []map[string]any, inh config.Inherited) newFaults {
	return newFaults{any: config.SharedFault(shared, inh, "https://example.com/new"), bare: config.SharedFault(shared, inh, "")}
}

// refusal is why Enter refuses what the field holds, or the folder chosen for
// it, nil when it takes it, and what has to change first: the field, the folder
// or the field, or config.toml, alone when no path, no name and no clone URL makes
// a project.
//
// A shared target can need the project's git URL. A clone has one, and a folder
// that is there can have one, which Enter reads: only a folder that is not there
// and is not cloned is known to have none. A name in the field has its folder
// still to be chosen.
func (s *createScreen) refusal(projects []core.Project, faults newFaults) (until string, err error) {
	until, fault := "the field", s.pathFault
	folderKnown := true
	switch {
	case s.step == newRoot:
		until = "the folder or the field"
	case !isFullPath(s.typed()):
		fault, folderKnown = s.nameFault, false
	}
	if err := fault(projects); err != nil {
		return until, err
	}
	if faults.any != nil {
		return "config.toml", faults.any
	}
	if folderKnown && !isCloneURL(s.typed()) {
		if there, _ := folderThere(s.fieldDir()); !there {
			return until + " or config.toml", faults.bare
		}
	}
	return "", nil
}

// saysRefusal reports that the text at the top of the body, whole in view, gives
// err already as the reason that Enter does nothing.
func (s *createScreen) saysRefusal(sf surface, err error) bool {
	_, said := s.refusal(sf.projects, sf.newFaults)
	inView := sf.offset == 0 && drawnLines([]string{sayIn(sf.theme.Attention, err.Error(), sf.list)}) < sf.room
	return inView && said != nil && said.Error() == err.Error()
}

// nameFault is why Enter refuses the name or the clone URL in the field, nil
// when it goes on to choose its folder.
func (s *createScreen) nameFault(projects []core.Project) error {
	name := s.newName()
	if typed := s.typed(); isCloneURL(typed) {
		if err := config.ValidateCloneURL(typed); err != nil {
			return fmt.Errorf("clone URL: %w", err)
		}
		if name == "" {
			return errors.New("the clone URL names no repository")
		}
	} else if strings.Contains(name, "/") {
		return fmt.Errorf("%s is no name, and a path starts with / or ~", name)
	}
	if err := config.ValidateName(revier.ProjectName(name)); err != nil {
		return err
	}
	return nameFree(projects, config.NameFor(name))
}

// addOrAsk adds dir when it is a folder, and asks to create it when it is
// not there.
func (s *createScreen) addOrAsk(sf surface, dir string) outcome {
	if err := config.CanCreate(sf.projects, config.NameFor(dir), dir); err != nil {
		return outcome{err: err}
	}
	there, err := folderThere(dir)
	switch {
	case err != nil:
		return outcome{err: err}
	case there:
		return s.addFolder(sf, dir)
	}
	s.dir = dir
	s.step = newMkdir
	s.path.Blur()
	return outcome{}
}

// folderThere reports whether dir is a folder, or nothing yet. Anything else
// there is an error.
func folderThere(dir string) (bool, error) {
	info, err := os.Stat(dir)
	switch {
	case os.IsNotExist(err):
		return false, nil
	case err != nil:
		return false, err
	case !info.IsDir():
		return false, fmt.Errorf("%s is not a folder", config.ContractHome(dir))
	}
	return true, nil
}

// addFolder writes the project for a folder that is there. Its origin is
// recorded, as `revier new` records it, so the project can be cloned on the
// next machine. A clone URL that is not that origin is not recorded, and the
// footer says so.
func (s *createScreen) addFolder(sf surface, dir string) outcome {
	p, err := s.write(sf, dir, "")
	if err != nil {
		return outcome{err: err}
	}
	res := outcome{then: created{project: p}}
	if url := s.typed(); isCloneURL(url) && sameRepo(url) != sameRepo(p.GitURL) {
		res.err = fmt.Errorf("%s was already there and its origin is not %s: the URL is ignored", config.ContractHome(dir), url)
	}
	return res
}

// sameRepo is url without what two spellings of one repository differ by:
// the scheme, the user, the colon of git's scp-like form, the case of the
// host, the slashes around the path and the .git suffix. What is left is the
// host and the path, so git@github.com:o/widget.git and
// https://github.com/o/widget are one. The scp-like form is git's: a colon
// with no slash before it, the user optional.
func sameRepo(url string) string {
	rest := url
	if _, after, scheme := strings.Cut(url, "://"); scheme {
		rest = after
	} else if colon := strings.Index(url, ":"); colon > 0 && !strings.Contains(url[:colon], "/") {
		rest = url[:colon] + "/" + url[colon+1:]
	}
	host, path, _ := strings.Cut(rest, "/")
	if _, after, user := strings.Cut(host, "@"); user {
		host = after
	}
	return strings.ToLower(host) + "/" + strings.TrimSuffix(strings.Trim(path, "/"), ".git")
}

// nameFree is why name is taken by a project here, or nil. The built-in
// gives its name to a file.
func nameFree(projects []core.Project, name revier.ProjectName) error {
	if p, ok := core.ProjectNamed(projects, name); ok && !config.IsBuiltin(p) {
		return fmt.Errorf("project %q already exists: %s", name, config.ContractHome(p.File))
	}
	return nil
}

// write writes the project file for dir, as app.CreateProject writes it.
// gitURL is the repository a folder that is not there is cloned from.
func (s *createScreen) write(sf surface, dir, gitURL string) (core.Project, error) {
	name := config.NameFor(dir)
	if err := nameFree(sf.projects, name); err != nil {
		return core.Project{}, err
	}
	p, err := app.CreateProject(sf.life, sf.configRoot, sf.core.Ledger, sf.projects, name, dir, gitURL, io.Discard)
	if err != nil {
		return core.Project{}, err
	}
	s.path.Blur()
	return p, nil
}

// newName is the folder name a name or a clone URL puts in the chosen folder.
func (s *createScreen) newName() string {
	if typed := s.typed(); isCloneURL(typed) {
		return core.RepoName(typed)
	}
	return s.typed()
}

// rootTarget is the folder the name goes to in the i-th listed folder.
func (s *createScreen) rootTarget(i int) string {
	return filepath.Join(config.ExpandHome(s.rows[i]), s.newName())
}

// rootRows is the listed folders as rows, w wide: the path the name goes to in
// each, and whether something is there already. A path too wide keeps its folder,
// the one part the rows differ in, and the name, which every row has, is cut
// first, to no less than a third of the row.
func (s *createScreen) rootRows(w int) []string {
	name := s.newName()
	folders := make([]string, len(s.rows))
	for i, folder := range s.rows {
		folders[i] = strings.TrimSuffix(folder, "/")
	}
	const alreadyThere = "  (already there)"
	cuts := map[string]map[string]string{}
	for _, note := range []string{"", alreadyThere} {
		room := w - lipgloss.Width(note)
		cuts[note] = cutApart(folders, room-1-min(lipgloss.Width(name), room/3))
	}
	rows := make([]string, len(s.rows))
	for i, folder := range folders {
		note := ""
		if _, err := os.Stat(s.rootTarget(i)); err == nil {
			note = alreadyThere
		}
		room := w - lipgloss.Width(note)
		rows[i] = folder + "/" + name
		if lipgloss.Width(rows[i]) > room {
			cut := cuts[note][folder]
			rows[i] = cut + "/" + ellipsis(name, room-1-lipgloss.Width(cut))
		}
		rows[i] += note
	}
	return rows
}

// projectRoots is the folders the projects live in, the one holding the most
// first, with the home directory always among them. The built-in assistant
// lives in revier's state folder, which is no place for a project. They are
// written as the field takes them, with the home directory as ~.
func projectRoots(projects []core.Project) []string {
	home, _ := os.UserHomeDir()
	count := map[string]int{"~": 0}
	for _, p := range projects {
		if p.Path == "" || config.IsBuiltin(p) {
			continue
		}
		parent := filepath.Dir(config.ExpandHome(p.Path))
		if !filepath.IsAbs(parent) {
			continue
		}
		if parent == home {
			parent = "~"
		}
		count[config.ContractHome(parent)]++
	}
	roots := make([]string, 0, len(count))
	for r := range count {
		roots = append(roots, r)
	}
	slices.SortFunc(roots, func(a, b string) int {
		return cmp.Or(cmp.Compare(count[b], count[a]), cmp.Compare(a, b))
	})
	return roots
}

// subdirs is the directories that complete typed: those in the directory it
// names up to its last separator, whose names start with the rest. A hidden
// directory is listed only once a dot is typed. They are written as typed,
// so ~ stays ~.
func subdirs(typed string) []string {
	if typed == "~" {
		return []string{"~"}
	}
	cut := strings.LastIndex(typed, "/") + 1
	dir, prefix := typed[:cut], typed[cut:]
	read := config.ExpandHome(dir)
	entries, err := os.ReadDir(read)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		name := e.Name()
		if !strings.HasPrefix(name, prefix) || (strings.HasPrefix(name, ".") && !strings.HasPrefix(prefix, ".")) {
			continue
		}
		// os.DirEntry does not follow a link; a linked directory is one to
		// complete into all the same.
		isDir := e.IsDir()
		if e.Type()&os.ModeSymlink != 0 {
			info, err := os.Stat(filepath.Join(read, name))
			isDir = err == nil && info.IsDir()
		}
		if !isDir {
			continue
		}
		out = append(out, dir+name)
	}
	return out
}

func commonPrefix(rows []string) string {
	prefix := rows[0]
	for _, r := range rows[1:] {
		for !strings.HasPrefix(r, prefix) {
			_, size := utf8.DecodeLastRuneInString(prefix)
			prefix = prefix[:len(prefix)-size]
		}
	}
	return prefix
}

func isFullPath(s string) bool { return strings.HasPrefix(s, "/") || strings.HasPrefix(s, "~") }

// scpURL is git's scp-like form, user@host:path, as in
// git@github.com:owner/repo.git.
var scpURL = regexp.MustCompile(`^[\w.-]+@[\w.-]+:\S`)

// isCloneURL reports whether the field holds a URL to clone rather than a
// name.
func isCloneURL(s string) bool {
	for _, scheme := range []string{"https://", "http://", "ssh://", "git://", "file://"} {
		if strings.HasPrefix(s, scheme) {
			return true
		}
	}
	return scpURL.MatchString(s)
}

// help is the footer of the step the screen is at. It offers enter only
// where Enter acts: a field or a chosen folder the screen refuses has no enter.
func (s *createScreen) help(sf surface) []key.Binding {
	k := sf.keys
	back := helpKey("esc", "back")
	typed := s.typed()
	refused := func() bool { _, err := s.refusal(sf.projects, sf.newFaults); return err != nil }
	switch {
	case s.step == newMkdir:
		// One word, so a 40-column footer keeps esc: the screen says what
		// is created.
		return []key.Binding{helpKey("enter", "create"), back, k.Quit}
	case s.step == newRoot:
		keys := []key.Binding{helpKey("↑↓", "choose"), back, k.Quit}
		if refused() {
			return keys
		}
		return append([]key.Binding{helpKey("enter", "add the project")}, keys...)
	case isFullPath(typed):
		keys := []key.Binding{helpKey("tab", "complete"), helpKey("↑↓", "choose"), back, k.Quit}
		if refused() {
			return keys
		}
		return append([]key.Binding{helpKey("enter", "add the project")}, keys...)
	case typed == "" || refused():
		return []key.Binding{back, k.Quit}
	}
	return []key.Binding{helpKey("enter", "choose its folder"), back, k.Quit}
}

// pathFault is why Enter refuses the full path it would add (fieldPath), nil
// when it adds it.
func (s *createScreen) pathFault(projects []core.Project) error {
	if err := takenFault(projects, s.fieldPath()); err != nil {
		return err
	}
	_, err := folderThere(s.fieldDir())
	return err
}

// takenFault is why path, as typed, can be no project whatever is there, or nil.
// It reads no disk: the screen asks it for every folder listed.
func takenFault(projects []core.Project, path string) error {
	dir := fullDir(path)
	if !filepath.IsAbs(dir) {
		return fmt.Errorf("%s is not a full path", path)
	}
	name := config.NameFor(dir)
	if err := config.CanCreate(projects, name, dir); err != nil {
		return err
	}
	return config.ValidateName(name)
}

// shape is text over the whole width: a new project's pane had nothing to
// show, and the split cut the screen's sentences.
func (s *createScreen) shape() shape { return shape{at: s.list.at} }

func (s *createScreen) header(sf surface) header {
	title := "Add a project"
	if sf.here == thisMachine {
		// Another one's name stands in front of the title.
		title += " on " + thisMachine
	}
	return header{title: title, subtitle: " " + inputView(s.path)}
}

// body keeps the chosen row in view, at the least scroll that does it, so a row
// clicked stays under the pointer. With no row chosen the offset is the
// reader's.
func (s *createScreen) body(sf surface) bodyText {
	text, at := s.screen(sf)
	if at < 0 {
		return bodyText{text: text, offset: sf.offset, more: true}
	}
	return bodyText{text: text, offset: inViewOverMore(text, sf.offset, at, at, sf.room), more: true}
}

// mouse is the wheel and a click on a row. The wheel moves the choice, and
// scrolls a step with no row to choose. A click chooses its row, and a second
// one runs it as Enter does.
func (s *createScreen) mouse(sf surface, p pointing) (outcome, tea.Cmd) {
	res := outcome{err: sf.err}
	switch {
	case p.wheel != 0 && s.choosing():
		return s.choose(p.wheel), nil
	case p.over.kind != hoverChoice:
		res.scroll = p.wheel
		return res, nil
	}
	s.row = p.over.index
	if !p.twice {
		return outcome{}, nil
	}
	sf.err = nil
	return s.key(sf, pressedKey(tea.KeyPressMsg{Code: tea.KeyEnter}))
}

// screen is what stands in the list's place while the screen is up: what the
// step is for, what Enter will write, and the rows to choose from. at is the
// line of the chosen row, for the body to keep in view, and -1 with no row
// chosen: the offset is then the reader's.
func (s *createScreen) screen(sf surface) (text string, at int) {
	th, w := sf.theme, sf.list
	say := func(st lipgloss.Style, text string) string {
		return sayIn(st, text, w)
	}
	fact := func(label, value string, st lipgloss.Style) string {
		if w < 2*configLabelWidth {
			return say(th.Label, label) + "\n" + say(st, value)
		}
		return hang(" "+th.Label.Render(pad(label, configLabelWidth)), value, w-1, st)
	}
	file := func(name revier.ProjectName) string {
		return fact("File", config.ContractHome(config.ProjectFile(sf.configRoot, name)), th.Path)
	}
	runs := func() string { return fact("Targets", newTargets(sf), th.Meta) }
	refused := func(until string, err error) []string {
		return []string{say(th.Attention, err.Error()), say(th.Meta, "Enter writes nothing until "+until+" changes")}
	}
	// unless is what Enter does with what the field holds, or with the folder
	// chosen for it, or why it does nothing.
	unless := func(does ...string) []string {
		if until, err := s.refusal(sf.projects, sf.newFaults); err != nil {
			return refused(until, err)
		}
		return does
	}
	typed := s.typed()
	rows := s.rows
	var lines []string
	switch {
	case s.step == newMkdir:
		rows = nil
		name := config.NameFor(s.dir)
		lines = []string{
			say(th.PathMissing, "This folder is not there:"),
			say(th.Path, config.ContractHome(s.dir)),
			say(th.Meta, "Enter creates it and adds the project "+string(name)),
			file(name),
		}
	case s.step == newRoot:
		verb := "Enter puts " + typed + " in the folder chosen below"
		if isCloneURL(typed) {
			verb = "Enter clones " + typed + " into the folder chosen below"
		}
		promise := []string{say(th.Meta, verb), file(config.NameFor(s.newName())), runs()}
		lines = unless(promise...)
		// The rows stand still while the choice moves, as those of a full path do.
		chosen, need := s.row, drawnLines(lines)
		for s.row = range s.rows {
			need = max(need, drawnLines(unless(promise...)))
		}
		s.row = chosen
		lines = append(lines, make([]string, need-drawnLines(lines))...)
		rows = s.rootRows(w - choiceChrome)
	case typed == "":
		lines = []string{
			say(th.NameDim, "A full path, starting with / or ~, adds that folder."),
			say(th.NameDim, "A name or a git clone URL: Enter then asks which folder it goes in."),
			say(th.Meta, "A full path that is not there is created after asking."),
		}
	case isFullPath(typed):
		writes := func(name revier.ProjectName) []string {
			return []string{say(th.Meta, "Enter adds the project "+string(name)), file(name), runs()}
		}
		lines = unless(writes(config.NameFor(s.fieldDir()))...)
		if len(s.rows) > 0 {
			// The rows stand still while the choice moves, so the second click
			// of a double click lands on the row of the first: the text over
			// them takes the lines of the longest that any choice gives.
			chosen := s.row
			s.row = -1
			need := max(drawnLines(lines), drawnLines(unless()))
			s.row = chosen
			if err := sf.newFaults.any; err != nil {
				need = max(need, drawnLines(refused("config.toml", err)))
			}
			longest := typed
			for _, path := range s.rows {
				if lipgloss.Width(filepath.Base(path)) > lipgloss.Width(filepath.Base(longest)) {
					longest = path
				}
				if err := takenFault(sf.projects, path); err != nil {
					need = max(need, drawnLines(refused("the field", err)))
				}
			}
			need = max(need, drawnLines(writes(config.NameFor(fullDir(longest)))))
			lines = append(lines, make([]string, need-drawnLines(lines))...)
		}
		// A row is a path: the end tells two of them apart.
		rows = make([]string, len(s.rows))
		for i, r := range s.rows {
			rows[i] = elide(r, w-choiceChrome)
		}
	default:
		verb := "Enter chooses the folder for " + s.newName()
		if isCloneURL(typed) {
			verb = "Enter chooses the folder to clone " + s.newName() + " into"
		}
		lines = unless(say(th.Meta, verb), file(config.NameFor(s.newName())), runs())
	}
	// A line said wraps, so the chosen row is found by the lines drawn.
	head := strings.Join(lines, "\n")
	if len(rows) > 0 {
		head += "\n\n"
	}
	text = s.list.draw(sf, head, rows, s.row, -1)
	if s.row < 0 || s.row >= len(rows) {
		return text, -1
	}
	return text, s.list.first + s.row
}

// drawnLines is how many lines of the body the blocks take, each on lines of its
// own.
func drawnLines(blocks []string) int { return lineCount(strings.Join(blocks, "\n")) + 1 }

// newTargets says what the written project will run. With shared targets in
// config.toml the project gets the shared ones, and the file declares only
// a home of its own, when no shared target is home.
func newTargets(sf surface) string {
	if len(sf.targets) == 0 {
		return "an agent, a shell and an editor"
	}
	names := make([]string, len(sf.targets))
	for i, t := range sf.targets {
		names[i] = string(t.Name)
	}
	shared := strings.Join(names, ", ")
	if !config.SharedHome(sf.usable.Targets) {
		return "its own home, and the shared " + shared
	}
	return shared
}

// choiceRows draws rows to choose from, with the chosen one marked as the
// list marks its selection, the row off drawn dim, as a choice that does
// nothing, and the row over lit, as the one under the pointer; -1 is none. A
// row too wide ends in an ellipsis; a caller whose rows are paths elides them
// first, since a path's end is what tells two apart. The band of the chosen
// row runs to the pane's border, as the list's does, and its text stops a cell
// short of it, so a cut row does not run into the border.
func choiceRows(th theme.Theme, rows []string, chosen, off, over, w int) string {
	var b strings.Builder
	for i, r := range rows {
		style := rowStyle(th, i == chosen, i == over)
		text := th.ProjectName
		if i == off {
			text = th.NameDim
		}
		b.WriteString(fill(rowCursor(th, i == chosen, i == over)+style(text).Render(ellipsis(r, w-choiceChrome)), w, style) + "\n")
	}
	return strings.TrimSuffix(b.String(), "\n")
}

// choiceList is where a screen drew its choices last, for the pointer: the
// line of the body the first one is on, how many there are, the columns they
// take, and the one that takes no click, -1 for none.
type choiceList struct{ first, count, width, off int }

// draw draws the choices under head, the lines of the body over them.
func (c *choiceList) draw(sf surface, head string, rows []string, chosen, off int) string {
	*c = choiceList{first: lineCount(head), count: len(rows), width: sf.list, off: off}
	return head + choiceRows(sf.theme, rows, chosen, off, sf.over.at(hoverChoice), sf.list)
}

// at is the choice under the pointer.
func (c choiceList) at(x, line int) hovered {
	i := line - c.first
	if x < 0 || x >= c.width || i < 0 || i >= c.count || i == c.off {
		return hovered{}
	}
	return hovered{kind: hoverChoice, index: i}
}

// choiceChrome is what a row of choiceRows takes besides its text: the
// cursor's two cells, and one of air before the pane's border.
const choiceChrome = 3
