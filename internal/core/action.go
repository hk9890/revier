package core

import "fmt"

// ActionCommand is what runs for the named action on a project, and the
// directory it runs in: run, rendered against the project, in its checkout.
func (c *Core) ActionCommand(p Project, name string, run []string) (argv []string, dir string, err error) {
	// A project its file refused as a whole has no directory an action could
	// run in, and says so (decisions/0085).
	if p.Invalid != nil {
		return nil, "", fmt.Errorf("action %q: %w", name, p.Invalid)
	}
	argv, err = RenderArgv(p.Project, run)
	if err != nil {
		return nil, "", fmt.Errorf("action %q: %w", name, err)
	}
	if len(argv) == 0 {
		return nil, "", fmt.Errorf("action %q runs nothing", name)
	}
	return argv, p.Path, nil
}
