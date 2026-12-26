package tui

import (
	"slices"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/theme"
	"github.com/hk9890/revier/pkg/revier"
)

func TestIsCloneURL(t *testing.T) {
	for in, want := range map[string]bool{
		"https://github.com/owner/repo": true,
		"http://example.com/repo.git":   true,
		"ssh://git@host/owner/repo.git": true,
		"git@github.com:owner/repo.git": true,
		"file:///srv/git/repo.git":      true,
		"~/dev/github/repo":             false,
		"/home/me/dev/repo":             false,
		"dev/repo":                      false,
	} {
		if got := isCloneURL(in); got != want {
			t.Errorf("isCloneURL(%q) = %v, want %v", in, got, want)
		}
	}
}

// ä and ö share their first byte in UTF-8, so a byte-wise prefix of the two
// ends inside a character.
func TestCommonPrefixKeepsWholeCharacters(t *testing.T) {
	if got := commonPrefix([]string{"/p/äa", "/p/öb"}); got != "/p/" {
		t.Errorf("commonPrefix = %q, want /p/", got)
	}
}

func TestSameRepoIgnoresHowTheURLIsSpelled(t *testing.T) {
	want := sameRepo("https://github.com/o/widget")
	for _, u := range []string{
		"https://github.com/o/widget.git",
		"https://github.com/o/widget/",
		"git@github.com:o/widget.git",
		"ssh://git@github.com/o/widget.git",
		"https://GitHub.com/o/widget",
		"github.com:o/widget.git",
		"git@github.com:/o/widget.git",
	} {
		if got := sameRepo(u); got != want {
			t.Errorf("sameRepo(%q) = %q, want %q", u, got, want)
		}
	}
	for _, u := range []string{"https://github.com/o/other", "https://gitlab.com/o/widget", "git@github.com:p/widget.git"} {
		if got := sameRepo(u); got == want {
			t.Errorf("sameRepo(%q) = %q, want it apart from https://github.com/o/widget", u, got)
		}
	}
}

// The built-in assistant lives in revier's state folder, which is offered as
// no folder for a project.
func TestProjectRootsLeaveTheBuiltinsFolderOut(t *testing.T) {
	builtin := config.Builtin("/state/assist", []string{"claude"}, "")
	mine := core.PrepareProject(revier.Project{Name: "app", Path: "/p/app"})
	roots := projectRoots([]core.Project{builtin, mine})
	if !slices.Contains(roots, "/p") || slices.Contains(roots, "/state") {
		t.Errorf("roots = %q, want /p and not the built-in's /state", roots)
	}
}

// A choice too wide for the list ends in an ellipsis, so a sentence cut at
// the edge does not read as a whole one.
func TestAChoiceTooWideEndsInAnEllipsis(t *testing.T) {
	got := ansi.Strip(choiceRows(theme.Default(), []string{"Close and delete anyway: 1 agent working"}, 0, -1, -1, 30))
	if !strings.HasSuffix(strings.TrimRight(got, " "), "…") || lipgloss.Width(got) > 30 {
		t.Errorf("row = %q, want it cut to 30 columns with an ellipsis", got)
	}
}
