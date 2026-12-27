package tui

import (
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/hk9890/revier/internal/checkout"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/testenv"
	"github.com/hk9890/revier/internal/theme"
	"github.com/hk9890/revier/pkg/revier"
)

// A restore whose targets all opened, and whose return to the project it was
// left on failed, names the return and the project: the restore did not fail.
func TestAFailedReturnHomeIsNotAFailedRestore(t *testing.T) {
	var sc sessionsScreen
	err := sc.restored(restoredMsg{id: "work", current: "alpha", back: errors.New("could not return to alpha: project \"alpha\": boom")})
	if text, key := short(err, true); text != "return home failed: alpha: boom" || key != logsKey {
		t.Errorf("footer = %q and key %q, want the return, the project and %q", text, key, logsKey)
	}
}

// A failed operation says what failed, on which project and why, in this order:
// the first line of the error with text on it, without the words that say again
// which project or which file it was. A host's own words stay, but for the call
// that a silent one did not answer.
func TestAFailureSaysWhyInTheFooter(t *testing.T) {
	const file = "/cfg/projects/shop.toml"
	unloaded := core.Project{Project: revier.Project{Name: "shop"}, File: file}
	silent := &core.ListError{Host: "hc", Err: errors.New("hc hello: no answer in 8s")}
	for _, tc := range []struct {
		err  error
		want string
	}{
		{fail("open", "shop", errors.New("hc: open home: exited as soon as it started\nlast words")), "open failed: shop: hc: open home: exited as soon as it started"},
		{fail("open", "shop", errors.New("\n \n\x1b[31mred\x1b[0m\ttext\n")), "open failed: shop: red    text"},
		{fail("open", "shop", errors.New(" \n")), "open failed: shop"},
		{fail("clone", "shop", fmt.Errorf("clone: %w", &checkout.CloneError{Project: "shop", URL: "/srv/a.git", Reason: "fatal: no"})), "clone failed: shop: fatal: no"},
		{fail("clone", "shop", errors.New(`project "shop": /srv/shop exists and is not a directory`)), "clone failed: shop: /srv/shop exists and is not a directory"},
		{fail("clone", "shop", errors.New(`project "shop-2": boom`)), `clone failed: shop: project "shop-2": boom`},
		{failOn("open", unloaded, errors.New(file+`: toml: line 2 (last key "tags"): expected value`)), `open failed: shop: line 2 (last key "tags"): expected value`},
		{failOn("open", unloaded, errors.New(file+": no target is marked home")), "open failed: shop: no target is marked home"},
		{failOn("open", unloaded, fmt.Errorf("%s: %w", file, &fs.PathError{Op: "open", Path: file, Err: fs.ErrPermission})), "open failed: shop: permission denied"},
		{failOn("open", unloaded, &fs.PathError{Op: "open", Path: "/run/hc.sock", Err: fs.ErrPermission}), "open failed: shop: open /run/hc.sock: permission denied"},
		{failOn("open", unloaded, silent), "open failed: shop: hc does not answer"},
		{failOn("open", unloaded, fmt.Errorf("hc does not answer: %w", silent)), "open failed: shop: hc does not answer"},
		{failOn("open", unloaded, errors.Join(errors.New("hc: focus home: gone"), silent)), "open failed: shop: hc: focus home: gone"},
		{failOn("open", unloaded, &core.ListError{Host: "hc", Err: revier.ErrRuntimeAway}), "open failed: shop: hc: instances: the runtime is away"},
		{failOn("open", unloaded, errors.New("toml: is what a host said")), "open failed: shop: toml: is what a host said"},
		{failOn("go to docs", unloaded, errors.New("docs: command exited 3: no page known")), "go to docs failed: shop: command exited 3: no page known"},
		{fail("session save", "", errors.New("disk full")), "session save failed: disk full"},
		{failSaid(errors.New("hc does not answer")), "hc does not answer"},
	} {
		text, key := short(tc.err, true)
		if text != tc.want || key != logsKey {
			t.Errorf("footer = %q and key %q, want %q and %q", text, key, tc.want, logsKey)
		}
	}
}

// The reason takes the room the line has and is cut there; the operation, the
// project and the whole hint of the logs key stay.
func TestTheReasonOfAFailureIsCutToTheFooter(t *testing.T) {
	for width, want := range map[int]string{
		140: `open failed: shop: hc: open home: the agent panel's command exited as soon as it started: "false" (alt+l for details)`,
		60:  "open failed: shop: hc: open home: the… (alt+l for details)",
		40:  "open failed: shop… (alt+l for details)",
	} {
		m := onTerminal(t, nil, t.TempDir(), width, 20)
		m.err = fail("open", "shop", errors.New("hc: open home: the agent panel's command exited as soon as it started: \"false\"\nmore"))
		if got := strings.TrimSpace(ansi.Strip(m.footer())); got != want {
			t.Errorf("at %d: footer = %q, want %q", width, got, want)
		}
	}
}

// Where the whole reason fits beside the key alone, the hint gives up its words and
// the reason stays whole.
func TestTheHintGivesWayToAReasonThatFitsWithoutItsWords(t *testing.T) {
	for width, want := range map[int]string{
		80: "open failed: docs-site: hc does not answer (alt+l for details)",
		60: "open failed: docs-site: hc does not answer (alt+l)",
		50: "open failed: docs-site: hc … (alt+l for details)",
	} {
		m := onTerminal(t, nil, t.TempDir(), width, 20)
		m.err = fail("open", "docs-site", &core.ListError{Host: "hc", Err: errors.New("hc hello: no answer in 8s")})
		if got := strings.TrimSpace(ansi.Strip(m.footer())); got != want {
			t.Errorf("at %d: footer = %q, want %q", width, got, want)
		}
	}
}

// The footer is one line also for an error with a line break.
func TestAnErrorInTheFooterIsOneLine(t *testing.T) {
	if got, _ := short(errors.New("no such file\nor directory"), false); got != "no such file; or directory" {
		t.Errorf("footer = %q, want %q", got, "no such file; or directory")
	}
}

// A refused write says its reason first in the footer, and the logs keep the
// file: the path goes where it stands in front of the reason, and stays where
// it is what the error is about.
func TestARefusedWriteLeavesTheFileToTheLogs(t *testing.T) {
	const file = "/cfg/projects/demo.toml"
	for text, want := range map[string]string{
		file + ": target \"web\" has no name":              "target \"web\" has no name",
		"not written: " + file + ": path \"rel\" is wrong": "not written: path \"rel\" is wrong",
		file + ": not written: no home":                    "not written: no home",
		file + " is a link to /dotfiles/demo.toml":         file + " is a link to /dotfiles/demo.toml",
	} {
		err := notWritten(errors.New(text), "/cfg/projects/other.toml", file)
		if got, _ := short(err, true); got != want {
			t.Errorf("footer = %q, want %q", got, want)
		}
		if err.Error() != text {
			t.Errorf("logged = %q, want %q", err.Error(), text)
		}
	}
}

// A file the system refuses is named by a path too, of the temporary file beside
// it for a write: the footer says the system's reason alone.
func TestAWriteTheSystemRefusesSaysItsReason(t *testing.T) {
	err := &fs.PathError{Op: "open", Path: "/cfg/projects/.demo.toml.144", Err: fs.ErrPermission}
	if got, _ := short(notWritten(err, "/cfg/projects/demo.toml"), true); got != "not written: permission denied" {
		t.Errorf("footer = %q, want the reason with no path", got)
	}
}

// A refused target's row says invalid at any width, and the reason that a
// template gives without the template package's own words.
func TestARefusedTargetsRowKeepsItsMark(t *testing.T) {
	th := theme.Default()
	target := revier.Target{Name: revier.TargetName(strings.Repeat("n", 60))}
	refused := errors.New(`target "` + string(target.Name) + `": command run[1]: template: realization:1:7: executing "realization" at <.Vars.port>: map has no entry for key "port"`)
	note, _ := targetNote(th, target, refused, "")
	if want := `invalid: command run[1]: <.Vars.port>: map has no entry for key "port"`; note != want {
		t.Errorf("note = %q, want %q", note, want)
	}
	names, marks, _ := targetNames(th, []revier.Target{target}, []string{note}, "", 60)
	if row := ansi.Strip(markedLine(th, false, false, "", names[0], marks[0], note, th.PathMissing, 60, true)); !strings.Contains(row, "invalid…") {
		t.Errorf("row = %q, want it to say invalid", row)
	}
	target.Name, target.Key = "web", "ctrl-shift-o"
	names, marks, _ = targetNames(th, []revier.Target{target}, []string{note}, "this project only", 30)
	if row := ansi.Strip(markedLine(th, false, false, keyCell(keyLabel(target.Key), keyColumn([]revier.Target{target}, 30)), names[0], marks[0], note, th.PathMissing, 30, true)); !strings.Contains(row, "invalid…") {
		t.Errorf("row of a short name = %q, want it to say invalid", row)
	}
}

// A go to an agent that is gone is a refusal: the footer keeps its own text,
// which says why.
func TestAnAgentThatIsGoneIsARefusal(t *testing.T) {
	for _, err := range []error{core.ErrAgentGone, core.ErrNoHome} {
		if !refused(core.Project{}, fmt.Errorf("alpha: %w", err)) {
			t.Errorf("%v is named a failure", err)
		}
	}
	if refused(core.Project{}, errors.New("kitty is not running")) {
		t.Error("a tool's failure is named a refusal")
	}
}

// A project its file refused is a failure, even for a rule that wraps a
// refusal's reason: its text starts with the file's whole path, which leaves
// the reason past the footer's end.
func TestAProjectItsFileRefusedIsAFailure(t *testing.T) {
	p := core.Project{Invalid: fmt.Errorf("/cfg/revier/projects/alpha.toml: %w", core.ErrNoHome)}
	if refused(p, p.Invalid) {
		t.Error("a project its file refused is named a refusal")
	}
}

// A shutdown that ends while the logs screen stands over its confirm leaves the
// logs screen up, and Esc goes back to the surface, not to a finished confirm.
func TestAShutdownThatEndsUnderTheLogsScreenClosesItsConfirm(t *testing.T) {
	m := bare(Model{})
	m.screen, m.logs.from = m.logs, m.shut
	next, _ := m.closed(shutdownMsg{}, false)
	got := next.(Model)
	if got.screen != m.logs || got.logs.from != nil {
		t.Errorf("screen %T over %T, want the logs screen over the surface", got.screen, got.logs.from)
	}
}

// A failed clone logged its own clone line, so the screen lists it once: the
// footer writes no tui line of its own.
func TestAFailedCloneIsLoggedOnce(t *testing.T) {
	if !loggedAlready(clonedMsg{err: errors.New("boom")}) {
		t.Error("a failed clone is logged by the footer too")
	}
}

// A clone failure is for the git_url and the path it was tried with: once
// the file says otherwise, the pane offers the clone afresh.
func TestAFailedCloneIsForgottenWhenTheFileChanges(t *testing.T) {
	p := revier.Project{Name: "alpha", Path: "/p/alpha", GitURL: "https://github.com/o/r/tree/main/x"}
	next, _ := bare(Model{}).cloned(clonedMsg{project: core.Project{Project: p}, err: errors.New("boom")})
	m := next.(Model)
	if last, ok := m.lastClone(p); !ok || last.why != "boom" || last.ran {
		t.Fatalf("lastClone = %+v, %v; want the failure, refused before git", last, ok)
	}
	p.GitURL = "https://github.com/o/r"
	if last, ok := m.lastClone(p); ok {
		t.Errorf("lastClone = %+v after git_url changed, want nothing", last)
	}
}

// A close that finds nothing to close is a normal outcome its handler logs
// at INFO, so the footer writes no ERROR line for it.
func TestACloseOfNothingIsNotLoggedAsAFailure(t *testing.T) {
	if !loggedAlready(closePlannedMsg{}) {
		t.Error("a close with nothing to close is logged as a tui ERROR")
	}
}

// listed is an error that == cannot compare.
type listed struct {
	files []string
	undo  func()
}

func filesErr(name string) error { return listed{files: []string{name}, undo: func() {}} }

func (l listed) Error() string { return strings.Join(l.files, ", ") }

// The surface compares the error it shows with the one before, whatever its type:
// a comparison that Go cannot make would end it.
func TestAnyErrorCanStandInTheFooter(t *testing.T) {
	plain := errors.New("a")
	for _, tc := range []struct {
		a, b error
		same bool
	}{
		{nil, nil, true}, {plain, nil, false}, {plain, plain, true}, {plain, errors.New("a"), false},
		{filesErr("a"), nil, false}, {filesErr("a"), plain, false},
		{filesErr("a"), filesErr("a"), true}, {filesErr("a"), filesErr("b"), false},
		{struct{ error }{filesErr("a")}, struct{ error }{filesErr("a")}, true},
	} {
		if got := sameError(tc.a, tc.b); got != tc.same {
			t.Errorf("sameError(%#v, %#v) = %v, want %v", tc.a, tc.b, got, tc.same)
		}
	}
	m := onTerminal(t, nil, t.TempDir(), 80, 20)
	for range 2 {
		next, _ := m.Update(actedMsg{err: filesErr("a")})
		m = next.(Model)
	}
	m.restoreErr = m.err
	m.showResume(resumeScreen{}, true)
	if m.err != nil {
		t.Errorf("err = %v on the start dialog, want the restore's gone", m.err)
	}
}

// The log line of a failure on no project, such as a config.toml that does not
// load, has no file field: the logs screen would take the path off its row, where
// no project stands for it.
func TestTheLogLineOfAFailureOnNoProjectKeepsItsFileInTheError(t *testing.T) {
	log := testenv.CaptureLog(t)
	logFailure(&failed{what: "config load", file: "/cfg/config.toml", err: errors.New("/cfg/config.toml: line 1: expected '='")})
	if strings.Contains(log.String(), `"file"`) || !strings.Contains(log.String(), "/cfg/config.toml: line 1") {
		t.Errorf("log = %q, want the path in the error alone", log.String())
	}
}

// A file that the system refused stands after the word open in the error: its row
// leaves that out too, and its log line has the file for it.
func TestTheRowOfAFileThatCannotBeReadHasNoPath(t *testing.T) {
	const file = "/cfg/projects/shop.toml"
	log := testenv.CaptureLog(t)
	logFailure(failOn("open", core.Project{Project: revier.Project{Name: "shop"}, File: file}, &fs.PathError{Op: "open", Path: file, Err: fs.ErrPermission}))
	if !strings.Contains(log.String(), `"file":"`+file+`"`) {
		t.Errorf("log = %q, want the file", log.String())
	}
	if got := withoutFile("open "+file+": permission denied", file); got != "permission denied" {
		t.Errorf("row = %q, want the system's reason alone", got)
	}
}
