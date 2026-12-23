package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/hk9890/revier/internal/adapter/kitty"
	"github.com/hk9890/revier/internal/adapter/relay"
	"github.com/hk9890/revier/internal/adapter/ssh"
	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/ledger"
	"github.com/hk9890/revier/internal/plain"
	"github.com/hk9890/revier/internal/state"
	"github.com/hk9890/revier/pkg/revier"
)

// followable are the commands a key runs on the window it is pressed in: in a
// window of another machine they run there.
var followable = [][]string{{"go"}, {"shell", "new"}, {"agent", "new"}, {"tab", "close"}, {"panel", "close"}}

// follow runs the command that args name on the machine whose window it means.
//
// A key has no terminal to read a failure in, so the window says it. The command
// then ends as if it had worked: the fallback of a key's map would open a tab
// of this machine in the window of the other one.
func follow(out io.Writer, args []string, e core.Elsewhere) error {
	if !slices.ContainsFunc(followable, func(c []string) bool { return len(args) >= len(c) && slices.Equal(args[:len(c)], c) }) {
		return e
	}
	start := time.Now()
	var said bytes.Buffer
	err := followOnto(out, &said, args, e)
	var end farEnd
	if errors.As(err, &end) {
		err = errors.Join(ssh.Said(said.String()), err)
	}
	if err == nil {
		return nil
	}
	// Logs "elsewhere" at Error with machine, args, err and duration_ms: a key
	// pressed in a window of another machine did nothing there.
	slog.Error("elsewhere", "machine", e.Machine, "args", args, "err", err, "duration_ms", time.Since(start).Milliseconds())
	// The farEnd in err keeps its text from the terminal: that machine has not
	// written there.
	why, _, _ := strings.Cut(err.Error(), "\n")
	// It can be text of that machine, for a terminal of this one.
	why = plain.Line(why)
	err = errors.New(why)
	if e.Ref.IsZero() {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	told := (&kitty.Away{}).Tell(ctx, e.Ref, e.Panel, "revier "+strings.Join(args[:min(2, len(args))], " ")+": "+why)
	if told != nil || e.Panel == "" {
		return errors.Join(err, told)
	}
	return nil
}

func followOnto(out io.Writer, said *bytes.Buffer, args []string, e core.Elsewhere) error {
	root, err := config.Root()
	if err != nil {
		return err
	}
	cfg, _, err := config.Load(root)
	if err != nil {
		return err
	}
	// A program in a terminal can write what its window says of itself, so the
	// window alone sends no key to a machine the person did not add.
	if !slices.Contains(cfg.MachineHosts(), e.Machine) {
		return fmt.Errorf("%s is not on the list of machines", e.Machine)
	}
	args = onPanel(args, e.Panel)
	if e.Project != "" {
		args = append(args, "-p", string(e.Project))
	}
	_, front := e.Ref.Machine()
	return awayRun{host: e.Machine, command: args, front: front.ID, out: out, errOut: said}.on(context.Background())
}

// onPanel is args with the panel of the key's window as the machine knows it, in
// place of the id this desktop's terminal passed.
func onPanel(args []string, panel revier.PanelID) []string {
	out := slices.Clone(args)
	for i, a := range out {
		if flag, _, ok := strings.Cut(a, "="); ok && (flag == "--panel" || flag == "-panel") {
			out[i] = "--panel=" + panel.String()
		} else if (a == "--panel" || a == "-panel") && i+1 < len(out) {
			out[i+1] = panel.String()
		}
	}
	return out
}

// runOnDesktop is the runner of a command target (core.Core.Run) for another
// machine's desktop: the target is that desktop's to show.
func runOnDesktop(view *relay.View) func(context.Context, []string, string) error {
	return func(ctx context.Context, argv []string, dir string) error {
		target, p, ok := config.DesktopFacts(argv)
		if !ok {
			return runTargetCommand(ctx, argv, dir)
		}
		inFront, err := view.Run(ctx, relay.Facts{Target: target, Name: p.Name, Path: dir, GitURL: p.GitURL})
		if err == nil && inFront {
			return core.ErrInFront
		}
		return err
	}
}

// desktopRunner runs a target of this desktop's config.toml for a project of
// machine: the press the core makes of any target, on a project that is here for
// that press alone.
func desktopRunner(machine string, cfg *config.Config, win revier.WindowController) func(context.Context, relay.Facts) (bool, error) {
	return func(ctx context.Context, f relay.Facts) (bool, error) {
		p, err := cfg.DesktopTarget(machine, f.Target, revier.Project{Name: f.Name, Path: f.Path, GitURL: f.GitURL})
		if err != nil {
			return false, err
		}
		root, err := state.Root()
		if err != nil {
			return false, err
		}
		records := ledger.File{Root: root, Cmd: invoked}
		c := &core.Core{Window: win, Run: runTargetCommand, Ledger: records}
		if c.InFront(ctx, p, f.Target) {
			return true, nil
		}
		// The press is for a project there. The one this machine used last
		// stays that, unless the person went to another one meanwhile.
		current := records.State().Current
		defer records.Update(func(st *state.State) bool {
			if st.Current != p.Name {
				return false
			}
			st.Current = current
			return true
		})
		_, _, err = c.ActivateWaiting(ctx, p, f.Target, nil)
		return false, err
	}
}
