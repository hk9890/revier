// Package popupswitch is the socket the popup's surface listens on, and the
// press that tells it to switch its list there. The
// desktop takes the trigger key before the popup's terminal sees it, so the
// second press reaches the surface here, whatever runtime runs the popup.
//
// The socket is a file in the runtime directory, which only the user can
// enter. One line is the whole of what a press says: "switch"; a pick of
// what the popup opens on, "agent <session-or-address>" or
// "project <name>"; the project of the window a raise was pressed over,
// "focused <name>"; or a target key pressed over the popup,
// "go <target>".
package popupswitch

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/hk9890/revier/internal/fsutil"
)

// message is what a press writes, and what the surface switches on.
const message = "switch"

// The words that start a line with a value, before the value.
const (
	agentWord   = "agent"
	projectWord = "project"
	focusedWord = "focused"
	goWord      = "go"
)

// Press is what one press said: the switch when it is zero, else the one
// field it set. Agent or Project is a pick; Focused is the project of the
// window the key that raises the hidden popup was pressed over; Go is a
// target key pressed over the popup, for the row under its cursor.
type Press struct {
	Agent   string
	Project string
	Focused string
	Go      string
}

// readWait bounds how long the surface waits for the line of a press that
// connected: a client that connects and says nothing must not keep the next
// press out.
const readWait = time.Second

// ErrNoRuntimeDir means the environment names no directory that is the
// user's alone, so there is no socket: the surface listens on none, and a
// press switches nothing.
var ErrNoRuntimeDir = errors.New("popup switch: XDG_RUNTIME_DIR is not set to an absolute path")

// Path is the socket's file: revier-popup.sock in the runtime directory. A
// relative XDG_RUNTIME_DIR names none, as it would resolve where every user
// can enter.
func Path() (string, error) {
	dir := os.Getenv("XDG_RUNTIME_DIR")
	if !filepath.IsAbs(dir) {
		return "", ErrNoRuntimeDir
	}
	return filepath.Join(dir, "revier-popup.sock"), nil
}

// Listen binds the socket at path, readable and writable by the user alone.
// Closing the listener removes the file. A file left by a surface that was
// killed is taken over; one a surface still answers on is not, and Listen
// fails, so two popups never take each other's presses.
func Listen(path string) (*net.UnixListener, error) {
	ln, err := fsutil.ListenPrivate(path)
	if err != nil {
		return nil, fmt.Errorf("popup switch: %w", err)
	}
	return ln, nil
}

// Await waits for the next press on ln, and returns what it said once one
// said switch or a pick. A connection that says anything else, or nothing,
// is dropped and the wait goes on. It returns the listener's error once ln is
// closed.
func Await(ln net.Listener) (Press, error) {
	for {
		conn, err := ln.Accept()
		if err != nil {
			return Press{}, err
		}
		_ = conn.SetReadDeadline(time.Now().Add(readWait))
		line, _ := bufio.NewReader(conn).ReadString('\n')
		_ = conn.Close()
		if press, ok := parse(strings.TrimSpace(line)); ok {
			return press, nil
		}
	}
}

// parse reads one press's line, and reports whether it said anything the
// surface takes.
func parse(line string) (Press, bool) {
	if line == message {
		return Press{}, true
	}
	word, value, _ := strings.Cut(line, " ")
	switch {
	case value == "":
		return Press{}, false
	case word == agentWord:
		return Press{Agent: value}, true
	case word == projectWord:
		return Press{Project: value}, true
	case word == focusedWord:
		return Press{Focused: value}, true
	case word == goWord:
		return Press{Go: value}, true
	}
	return Press{}, false
}

// Switch tells the surface that listens at path to switch its list. It fails
// when none listens there: a popup that an older revier started, or one that
// found no runtime directory.
func Switch(ctx context.Context, path string) error {
	return say(ctx, path, message)
}

// Pick tells the surface that listens at path what to open on: the agent or
// the project press names, one of the two. It fails as Switch does, and
// refuses a press that names neither or both, or whose value holds a line
// break. A popup an older revier started drops the line it does not know.
func Pick(ctx context.Context, path string, press Press) error {
	var line string
	switch {
	case (press.Agent == "") == (press.Project == ""):
		return errors.New("popup switch: a pick names an agent or a project")
	case press.Agent != "":
		line = agentWord + " " + press.Agent
	default:
		line = projectWord + " " + press.Project
	}
	return sayLine(ctx, path, line)
}

// Focused tells the surface that listens at path the project of the window
// the key that raises it was pressed over, before the raise. It fails as
// Switch does, and refuses a project that is empty or holds a line break. A
// popup an older revier started drops the line.
func Focused(ctx context.Context, path, project string) error {
	if project == "" {
		return errors.New("popup switch: no project to open on")
	}
	return sayLine(ctx, path, focusedWord+" "+project)
}

// Go tells the surface that listens at path to run target for the row
// under its cursor. It fails as Switch does, and refuses a target that is
// empty or holds a line break. A popup an older revier started drops the
// line.
func Go(ctx context.Context, path, target string) error {
	if target == "" {
		return errors.New("popup switch: no target to go to")
	}
	return sayLine(ctx, path, goWord+" "+target)
}

// sayLine is say for a line that carries a value, which must not break it.
func sayLine(ctx context.Context, path, line string) error {
	if strings.ContainsAny(line, "\r\n") {
		return fmt.Errorf("popup switch: %q holds a line break", line)
	}
	return say(ctx, path, line)
}

// say writes one line to the surface that listens at path.
func say(ctx context.Context, path, line string) error {
	var d net.Dialer
	conn, err := d.DialContext(ctx, "unix", path)
	if err != nil {
		return fmt.Errorf("popup switch: %w", err)
	}
	defer func() { _ = conn.Close() }()
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetWriteDeadline(deadline)
	}
	if _, err := conn.Write([]byte(line + "\n")); err != nil {
		return fmt.Errorf("popup switch: %w", err)
	}
	return nil
}
