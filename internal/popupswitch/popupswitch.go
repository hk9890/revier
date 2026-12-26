// Package popupswitch is the socket the popup's surface listens on, and the
// core.PopupSurface that tells the surface a message there. The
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
	"path/filepath"
	"strings"
	"time"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/fsutil"
	"github.com/hk9890/revier/pkg/revier"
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

// readWait bounds how long the surface waits for the line of a press that
// connected: a client that connects and says nothing must not keep the next
// press out.
const readWait = time.Second

// ErrNoRuntimeDir means the environment names no directory that is the
// user's alone, so there is no socket: the surface listens on none, and a
// press switches nothing.
var ErrNoRuntimeDir = errors.New("popup switch: XDG_RUNTIME_DIR is not set to an absolute path")

// Path is the socket's file: revier-popup.sock in the runtime directory.
func Path() (string, error) {
	dir := fsutil.RuntimeDir()
	if dir == "" {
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

// Await waits for the next press on ln, and returns the message it said. A
// connection that says anything else, or nothing, is dropped and the wait goes
// on. It returns the listener's error once ln is closed.
func Await(ln net.Listener) (core.PopupMessage, error) {
	for {
		conn, err := ln.Accept()
		if err != nil {
			return nil, err
		}
		_ = conn.SetReadDeadline(time.Now().Add(readWait))
		line, _ := bufio.NewReader(conn).ReadString('\n')
		_ = conn.Close()
		if msg, ok := Parse(strings.TrimSpace(line)); ok {
			return msg, nil
		}
	}
}

// Parse reads one press's line, and reports whether it said anything the
// surface takes.
func Parse(line string) (core.PopupMessage, bool) {
	if line == message {
		return core.PopupSwitch{}, true
	}
	word, value, _ := strings.Cut(line, " ")
	switch {
	case value == "":
		return nil, false
	case word == agentWord:
		return core.PopupPick{Agent: value}, true
	case word == projectWord:
		return core.PopupPick{Project: revier.ProjectName(value)}, true
	case word == focusedWord:
		return core.PopupFocused{Project: revier.ProjectName(value)}, true
	case word == goWord:
		return core.PopupGo{Target: revier.TargetName(value)}, true
	}
	return nil, false
}

// Surface is the popup's surface, reached over the socket at Path.
type Surface struct{}

// Tell writes msg to the surface that listens. It fails when none listens: a
// popup that an older revier started, or one that found no runtime directory.
// It refuses a pick that names neither an agent nor a project or both, and a
// value that is empty or holds a line break. A popup an older revier started
// drops a line it does not know.
func (Surface) Tell(ctx context.Context, msg core.PopupMessage) error {
	path, err := Path()
	if err != nil {
		return err
	}
	line, err := Line(msg)
	if err != nil {
		return err
	}
	return say(ctx, path, line)
}

// Listening connects to the surface and says nothing, which its wait skips.
func (Surface) Listening(ctx context.Context) error {
	path, err := Path()
	if err != nil {
		return err
	}
	conn, err := dial(ctx, path)
	if err != nil {
		return err
	}
	return conn.Close()
}

// Line is the line that says msg, without its end.
func Line(msg core.PopupMessage) (string, error) {
	var line string
	switch msg := msg.(type) {
	case core.PopupSwitch:
		return message, nil
	case core.PopupPick:
		switch {
		case (msg.Agent == "") == (msg.Project == ""):
			return "", errors.New("popup switch: a pick names an agent or a project")
		case msg.Agent != "":
			line = agentWord + " " + msg.Agent
		default:
			line = projectWord + " " + string(msg.Project)
		}
	case core.PopupFocused:
		if msg.Project == "" {
			return "", errors.New("popup switch: no project to open on")
		}
		line = focusedWord + " " + string(msg.Project)
	case core.PopupGo:
		if msg.Target == "" {
			return "", errors.New("popup switch: no target to go to")
		}
		line = goWord + " " + string(msg.Target)
	}
	if strings.ContainsAny(line, "\r\n") {
		return "", fmt.Errorf("popup switch: %q holds a line break", line)
	}
	return line, nil
}

// dial connects to the surface that listens at path.
func dial(ctx context.Context, path string) (net.Conn, error) {
	var d net.Dialer
	conn, err := d.DialContext(ctx, "unix", path)
	if err != nil {
		return nil, fmt.Errorf("popup switch: %w", err)
	}
	return conn, nil
}

// say writes one line to the surface that listens at path.
func say(ctx context.Context, path, line string) error {
	conn, err := dial(ctx, path)
	if err != nil {
		return err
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
