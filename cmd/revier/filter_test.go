package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/pkg/revier"
)

// filterApp is listApp with tm tagged type=work and language=go, and demo
// type=private, on the configuration cfgText writes.
func filterApp(t *testing.T, cfgText string) *app {
	t.Helper()
	a := listApp(t)
	a.cfgRoot = configRoot(t, cfgText, nil)
	cfg, _, err := config.Load(a.cfgRoot)
	if err != nil {
		t.Fatal(err)
	}
	a.cfg = cfg
	for i := range a.projects {
		switch a.projects[i].Name {
		case "tm":
			a.projects[i].Tags = map[string]string{"type": "work", "language": "go"}
		case "demo":
			a.projects[i].Tags = map[string]string{"type": "private"}
		}
	}
	return a
}

// listNames is the projects `revier list --json` prints with args, and what
// it wrote on stderr.
func listNames(t *testing.T, a *app, args ...string) ([]revier.ProjectName, string) {
	t.Helper()
	var out strings.Builder
	a.out = &out
	printed, err := stderrOf(t, func() error { return cmdList(t.Context(), a, append([]string{"--json"}, args...)) })
	if err != nil {
		t.Fatalf("list %q: %v", args, err)
	}
	var views []revier.ProjectView
	if err := json.Unmarshal([]byte(out.String()), &views); err != nil {
		t.Fatal(err)
	}
	var names []revier.ProjectName
	for _, v := range views {
		names = append(names, v.Project.Name)
	}
	return names, printed
}

func TestListFilterSelectsByTheExpression(t *testing.T) {
	a := filterApp(t, "")
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"--filter", "type=work and not language=rust"}, "[tm]"},
		{[]string{"--filter", "language!=go"}, "[demo]"},
		{[]string{"--filter", "language"}, "[tm]"},
		{[]string{"--filter", "type=private or (language=go and type=work)"}, "[demo tm]"},
		{[]string{"-t", "type=work", "--filter", "language=go"}, "[tm]"},
	} {
		names, _ := listNames(t, a, c.args...)
		if got := fmt.Sprint(names); got != c.want {
			t.Errorf("list %q = %s, want %s", c.args, got, c.want)
		}
	}
}

// A filtered list names its filter in one line on stderr, -t joined to
// --filter by and, so a reader knows the list is partial. An unfiltered one
// writes no such line.
func TestListFilterIsNamedOnStderr(t *testing.T) {
	a := filterApp(t, "")
	_, printed := listNames(t, a, "-t", "type=work", "--filter", "language=go or language=rust")
	if want := "revier: filter: (type=work) and (language=go or language=rust)\n"; printed != want {
		t.Errorf("stderr = %q, want %q", printed, want)
	}
	if _, printed := listNames(t, a); strings.Contains(printed, "filter") {
		t.Errorf("an unfiltered list wrote %q", printed)
	}
}

func TestListFilterRefusesABadExpressionNamesAndNoMatch(t *testing.T) {
	a := filterApp(t, "")
	if err := cmdList(t.Context(), a, []string{"--filter", "type=work and"}); err == nil || !strings.Contains(err.Error(), "filter") {
		t.Errorf("list --filter with a bad expression: err = %v, want the parse error", err)
	}
	if err := cmdList(t.Context(), a, []string{"--filter", "type=work", "tm"}); err == nil || !strings.HasPrefix(err.Error(), "usage:") {
		t.Errorf("list --filter with a name: err = %v, want a usage error", err)
	}
	_, err := stderrOf(t, func() error { return cmdList(t.Context(), a, []string{"--filter", "type=poc"}) })
	if err == nil || err.Error() != "no project matches the filter type=poc" {
		t.Errorf("list --filter type=poc: err = %v, want the filter named", err)
	}
}

// The default filter applies only when asked, and then with the others.
func TestListDefaultFilterAppliesOnlyWhenAsked(t *testing.T) {
	a := filterApp(t, "[filter]\ndefault = \"type=work\"\n")
	if names, printed := listNames(t, a); fmt.Sprint(names) != "[demo tm]" || printed != "" {
		t.Errorf("list with a default and no --default-filter = %s, stderr %q", names, printed)
	}
	names, printed := listNames(t, a, "--default-filter")
	if fmt.Sprint(names) != "[tm]" || printed != "revier: filter: type=work (default filter)\n" {
		t.Errorf("list --default-filter = %s, stderr %q", names, printed)
	}
	names, printed = listNames(t, a, "--default-filter", "--filter", "language=go")
	if fmt.Sprint(names) != "[tm]" || printed != "revier: filter: (language=go) and (type=work) (default filter)\n" {
		t.Errorf("list --default-filter --filter = %s, stderr %q", names, printed)
	}
}

func TestListDefaultFilterWithoutADefaultFails(t *testing.T) {
	for _, cfgText := range []string{"", "[filter]\ndefault = \"type=\"\n"} {
		a := filterApp(t, cfgText)
		err := cmdList(t.Context(), a, []string{"--default-filter"})
		if err == nil || !strings.Contains(err.Error(), "[filter] default") || !strings.Contains(err.Error(), "config.toml") || strings.Contains(err.Error(), "filter: at") {
			t.Errorf("config %q: list --default-filter: err = %v, want [filter] default of config.toml named", cfgText, err)
		}
	}
}

// each selects by the same filter as list, and names it on stderr.
func TestEachFilterAndDefaultFilterSelectTheRun(t *testing.T) {
	tagScratch(t)
	appendFile(t, "alpha", "[tags]\ntype = \"work\"\n")
	root, err := config.Root()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config.File(root), []byte("[filter]\ndefault = \"type!=work\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	var out strings.Builder
	printed, err := stderrOf(t, func() error { return cmdEach(&out, []string{"--filter", "type=work", "-n", "--", "true"}) })
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "alpha") || strings.Contains(out.String(), "beta") || printed != "revier: filter: type=work\n" {
		t.Errorf("each --filter type=work -n = %q, stderr %q", out.String(), printed)
	}

	out.Reset()
	printed, err = stderrOf(t, func() error { return cmdEach(&out, []string{"--default-filter", "-n", "--", "true"}) })
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "beta") || strings.Contains(out.String(), "alpha") || printed != "revier: filter: type!=work (default filter)\n" {
		t.Errorf("each --default-filter -n = %q, stderr %q", out.String(), printed)
	}

	_, err = stderrOf(t, func() error {
		return cmdEach(&out, []string{"--filter", "type=work", "--default-filter", "-n", "--", "true"})
	})
	if err == nil || err.Error() != "each: no project matches the filter (type=work) and (type!=work) (default filter)" {
		t.Errorf("each with no project selected: err = %v", err)
	}
}

func TestDoctorNamesABrokenTagsMdAndDefaultFilter(t *testing.T) {
	root := configRoot(t, "[filter]\ndefault = \"type=work and\"\n", map[string]string{"sound.toml": sound})
	if err := os.WriteFile(config.TagDocFile(root), []byte("---\ntype: [\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	err := doctor(t, &out)
	if err != (problemsFound{count: 2}) {
		t.Fatalf("err = %v, want problems in 2 files\n%s", err, out.String())
	}
	for _, want := range []string{config.File(root), "filter.default", config.TagDocFile(root) + "\n", "  tags.md "} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("doctor does not print %q:\n%s", want, out.String())
		}
	}
}
