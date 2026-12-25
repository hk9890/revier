package core_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/pkg/revier"
)

// A project runs its action rendered against it, in its checkout.
func TestActionCommandRendersTheActionInTheCheckout(t *testing.T) {
	p := core.Project{Project: revier.Project{Name: "demo", Path: "/src/demo"}}
	argv, dir, err := (&core.Core{}).ActionCommand(p, "sync", []string{"git", "-C", "{{.Path}}", "pull"})
	if err != nil {
		t.Fatalf("ActionCommand: %v", err)
	}
	if want := []string{"git", "-C", "/src/demo", "pull"}; !slices.Equal(argv, want) {
		t.Errorf("argv = %q, want %q", argv, want)
	}
	if dir != "/src/demo" {
		t.Errorf("dir = %q, want the checkout", dir)
	}
}

// An action that renders to nothing is refused by name, not run as argv[0].
func TestActionCommandRefusesAnActionThatRunsNothing(t *testing.T) {
	p := core.Project{Project: revier.Project{Name: "demo", Path: "/src/demo"}}
	_, _, err := (&core.Core{}).ActionCommand(p, "sync", nil)
	if err == nil || !strings.Contains(err.Error(), `action "sync" runs nothing`) {
		t.Errorf("err = %v, want the action named", err)
	}
}
