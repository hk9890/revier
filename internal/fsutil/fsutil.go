// Package fsutil holds the file-system idioms revier shares: the atomic write,
// the write through a link, the append and the read of JSON lines, the listen on a
// private socket file, the runtime directory such a file lies in, the lock
// between processes, and RealPath, the path behind every link.
package fsutil

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// flush is the flush to disk of a file WriteFile wrote.
var flush = (*os.File).Sync

// SkipFlush leaves the flush to disk out of every later write of this process.
// It is for a test binary (testenv.Run): a test reads its files back through
// the kernel that wrote them, so no test sees the flush, and each one waits
// for the disk. Any other program that calls it panics.
func SkipFlush() {
	if !testing.Testing() {
		panic("fsutil.SkipFlush outside a test")
	}
	flush = func(*os.File) error { return nil }
}

// WriteFile writes data to path whole or not at all: it goes to a temporary
// file beside path, is flushed to disk, and is renamed over it, so a crash or
// a power loss mid-write leaves the old file, not half of the new one. mode
// is the file's permission bits, which the temporary file does not otherwise
// carry.
func WriteFile(path string, data []byte, mode os.FileMode) error {
	return WriteFileChecked(path, data, mode, nil)
}

// WriteFileChecked is WriteFile with check run on the temporary file's path,
// once the file is whole on disk and before the rename. A check that fails
// leaves path as it was and no temporary file, and its error is returned as
// it is. A nil check checks nothing.
func WriteFileChecked(path string, data []byte, mode os.FileMode, check func(tmp string) error) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := flush(tmp); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if check != nil {
		if err := check(tmp.Name()); err != nil {
			return err
		}
	}
	return os.Rename(tmp.Name(), path)
}

// WriteThrough writes data to the file path names, whole or not at all, as
// WriteFile does, and returns the path it wrote. A link is written through
// and never replaced: path, or a directory on the way to it, may be a link
// into a dotfiles repository, and the write lands in the file the link points
// at, so the link stays. The file keeps its permission bits; a new one gets
// 0644, and its directory is made.
func WriteThrough(path string, data []byte) (string, error) {
	real, err := Resolve(path)
	if err != nil {
		return "", err
	}
	mode := os.FileMode(0o644)
	if info, err := os.Stat(real); err == nil {
		mode = info.Mode().Perm()
	}
	return real, WriteFile(real, data, mode)
}

// AppendJSONLine appends v to path as one JSON line, in one write: O_APPEND
// keeps the lines of concurrent processes whole on a local file system. It
// makes the directory and the file when they are missing.
func AppendJSONLine(path string, v any) error {
	line, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	_, err = f.Write(append(line, '\n'))
	return errors.Join(err, f.Close())
}

// ReadJSONLines reads the lines AppendJSONLine writes. It calls each, in file
// order, with every line of path that decodes as a T, and with the line
// itself, its surrounding space trimmed. A blank line is skipped. A line that
// does not decode is skipped and given to bad, with its number from 1 and the
// error: one bad line must not cost the rest. A missing file is the error
// os.ReadFile returns, so the caller decides what no file means.
func ReadJSONLines[T any](path string, each func(v T, line []byte), bad func(n int, err error)) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	n := 0
	// No bufio.Scanner: a line with a tool's whole output in its err is
	// longer than its buffer.
	for line := range bytes.Lines(data) {
		n++
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}
		var v T
		if err := json.Unmarshal(line, &v); err != nil {
			bad(n, err)
			continue
		}
		each(v, line)
	}
	return nil
}

// lockPoll is how often Lock tries a lock that is held.
const lockPoll = 20 * time.Millisecond

// Lock takes the lock on path, a flock, so a crash releases it, and returns
// the locked file for Unlock. It makes the directory and the file, with mode,
// when they are missing. It waits for another holder to release the lock, and
// reports whether it had to; the wait ends with ctx, whose error the returned
// one then wraps.
func Lock(ctx context.Context, path string, mode os.FileMode) (f *os.File, waited bool, err error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, false, err
	}
	f, err = os.OpenFile(path, os.O_RDWR|os.O_CREATE, mode)
	if err != nil {
		return nil, false, err
	}
	for {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return f, waited, nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) {
			_ = f.Close()
			return nil, waited, err
		}
		waited = true
		select {
		case <-ctx.Done():
			_ = f.Close()
			return nil, waited, fmt.Errorf("%s is locked: %w", filepath.Base(path), ctx.Err())
		case <-time.After(lockPoll):
		}
	}
}

// Locked reports, without a wait, whether a holder of Lock has the lock on
// path. It makes no file, and does not stand in the way of another call.
func Locked(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()
	return errors.Is(syscall.Flock(int(f.Fd()), syscall.LOCK_SH|syscall.LOCK_NB), syscall.EWOULDBLOCK)
}

// Unlock releases the lock Lock took on f and closes f. The close alone does
// not release it while a program that was given f keeps it open.
func Unlock(f *os.File) {
	_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
	_ = f.Close()
}

// RuntimeDir is XDG_RUNTIME_DIR, the directory that is the user's alone, and ""
// when the environment names none. A relative path names none, as it would
// resolve where every user can enter.
func RuntimeDir() string {
	dir := os.Getenv("XDG_RUNTIME_DIR")
	if !filepath.IsAbs(dir) {
		return ""
	}
	return filepath.Clean(dir)
}

// staleDialWait bounds the dial that tells a live socket from a stale file.
const staleDialWait = time.Second

// ListenPrivate binds a Unix socket at path, readable and writable by the user
// alone. Closing the listener removes the file. A file that a killed process
// left is taken over; a socket that a process still answers on is not, and
// ListenPrivate fails.
func ListenPrivate(path string) (*net.UnixListener, error) {
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil && errors.Is(err, syscall.EADDRINUSE) {
		if live, dialErr := net.DialTimeout("unix", path, staleDialWait); dialErr == nil {
			_ = live.Close()
			return nil, fmt.Errorf("%s: a surface listens on it already", path)
		}
		if rmErr := os.Remove(path); rmErr != nil {
			return nil, fmt.Errorf("remove the stale %s: %w", path, rmErr)
		}
		ln, err = net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	}
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(path, 0o600); err != nil {
		_ = ln.Close()
		return nil, err
	}
	return ln, nil
}

// Resolve is the file path names, every link on the way followed: the file
// itself when it is there, else the file of that name in its directory,
// which is made when it is missing. A link that points at nothing, path or a
// directory above it, is an error, because writing beside it would replace
// the link with a file.
func Resolve(path string) (string, error) {
	if err := RefuseDangling(path); err != nil {
		return "", err
	}
	if _, err := os.Lstat(path); err == nil {
		return filepath.EvalSymlinks(path)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", err
	}
	return filepath.Join(real, filepath.Base(path)), nil
}

// RefuseDangling is an error naming the link on the way to path that points
// at nothing, nil when there is none.
func RefuseDangling(path string) error {
	link, err := DanglingLink(path)
	if err == nil && link != "" {
		err = fmt.Errorf("%s is a link to nothing", link)
	}
	return err
}

// DanglingLink is the link on the way to path that points at nothing: path
// itself, or the nearest directory above it that is there. It is empty when
// there is none, a path that is not there yet included.
func DanglingLink(path string) (string, error) {
	for p := path; ; p = filepath.Dir(p) {
		_, err := os.Lstat(p)
		if errors.Is(err, fs.ErrNotExist) {
			if filepath.Dir(p) == p {
				return "", nil
			}
			continue
		}
		if err != nil {
			return "", err
		}
		if _, err := filepath.EvalSymlinks(p); errors.Is(err, fs.ErrNotExist) {
			return p, nil
		} else if err != nil {
			return "", err
		}
		return "", nil
	}
}

// RealPath is path with every symlink resolved, or path cleaned when it
// cannot be resolved.
func RealPath(path string) string {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved
	}
	return filepath.Clean(path)
}
