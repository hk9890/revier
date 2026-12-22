package fsutil_test

import (
	"errors"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/hk9890/revier/internal/fsutil"
	"github.com/hk9890/revier/internal/testenv"
)

// A write replaces the file's content and mode, and leaves nothing beside it:
// the temporary file is renamed over the path, not left for a listing to find.
func TestWriteFileReplacesTheFileAndLeavesNoTemporary(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")
	if err := os.WriteFile(path, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := fsutil.WriteFile(path, []byte("new"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != "new" {
		t.Errorf("content = %q, %v; want the new content", got, err)
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o644 {
		t.Errorf("mode = %v, want 0644", info.Mode().Perm())
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Errorf("directory holds %d entries, want the file alone", len(entries))
	}
}

// A check that refuses the temporary file leaves the old file as it was and
// nothing beside it, and its error is what the write returns. The check sees
// the new content, whole.
func TestWriteFileCheckedKeepsTheFileWhenTheCheckFails(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "rules.json")
	if err := os.WriteFile(path, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	refused := errors.New("refused")
	var checked []byte
	err := fsutil.WriteFileChecked(path, []byte("new"), 0o644, func(tmp string) error {
		checked, _ = os.ReadFile(tmp)
		return refused
	})
	if !errors.Is(err, refused) {
		t.Errorf("WriteFileChecked = %v, want the check's error", err)
	}
	if string(checked) != "new" {
		t.Errorf("the check read %q, want the new content", checked)
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != "old" {
		t.Errorf("content = %q, %v; want the old content", got, err)
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v, want 0600", info.Mode().Perm())
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Errorf("directory holds %d entries, want the file alone", len(entries))
	}
}

// A link is written through, keeps the mode of the file it points at, and
// stays a link; a link to nothing is refused and stays as it was.
func TestWriteThroughKeepsTheLinkAndRefusesADanglingOne(t *testing.T) {
	dir := t.TempDir()
	real := filepath.Join(dir, "real.toml")
	if err := os.WriteFile(real, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "config.toml")
	if err := os.Symlink(real, path); err != nil {
		t.Fatal(err)
	}
	got, err := fsutil.WriteThrough(path, []byte("new"))
	if err != nil || got != real {
		t.Fatalf("WriteThrough = %q, %v; want %q", got, err, real)
	}
	if info, _ := os.Lstat(path); info.Mode()&os.ModeSymlink == 0 {
		t.Error("the link was replaced")
	}
	if info, _ := os.Stat(real); info.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v, want 0600 kept", info.Mode().Perm())
	}
	if b, _ := os.ReadFile(real); string(b) != "new" {
		t.Errorf("content = %q", b)
	}

	dangling := filepath.Join(dir, "dangling.toml")
	if err := os.Symlink(filepath.Join(dir, "gone"), dangling); err != nil {
		t.Fatal(err)
	}
	if _, err := fsutil.WriteThrough(dangling, []byte("x")); err == nil {
		t.Error("WriteThrough wrote beside a dangling link")
	}
	if info, _ := os.Lstat(dangling); info.Mode()&os.ModeSymlink == 0 {
		t.Error("the dangling link was replaced")
	}
}

// A new file gets 0644, in a directory made for it.
func TestWriteThroughMakesANewFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a", "b.conf")
	if _, err := fsutil.WriteThrough(path, []byte("x")); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o644 {
		t.Errorf("stat = %v, %v; want a 0644 file", info, err)
	}
}

// A directory on the way that is a link to nothing is named, as a file that
// is one is; no directory is made in its place.
func TestWriteThroughRefusesADanglingDirectory(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "kitty")
	if err := os.Symlink(filepath.Join(root, "gone"), dir); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "revier.conf")
	if link, err := fsutil.DanglingLink(path); err != nil || link != dir {
		t.Errorf("DanglingLink = %q, %v; want %q", link, err, dir)
	}
	_, err := fsutil.WriteThrough(path, []byte("x"))
	if err == nil || err.Error() != dir+" is a link to nothing" {
		t.Errorf("err = %v, want %s is a link to nothing", err, dir)
	}
	if link, err := fsutil.DanglingLink(filepath.Join(root, "new", "file")); err != nil || link != "" {
		t.Errorf("DanglingLink of a new path = %q, %v; want none", link, err)
	}
}

// A socket file that a killed process left is taken over; a socket that a
// process still answers on is not, and its listener goes on accepting.
func TestListenPrivateTakesOverAStaleSocketAndNoLiveOne(t *testing.T) {
	path := filepath.Join(testenv.SocketDir(t), "s.sock")
	stale, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	stale.SetUnlinkOnClose(false)
	_ = stale.Close()
	ln, err := fsutil.ListenPrivate(path)
	if err != nil {
		t.Fatalf("ListenPrivate over a stale socket: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })

	if second, err := fsutil.ListenPrivate(path); err == nil {
		_ = second.Close()
		t.Fatal("a second ListenPrivate took over a live socket")
	}
	conn, err := net.Dial("unix", path)
	if err != nil {
		t.Fatalf("Dial after the refused ListenPrivate: %v", err)
	}
	_ = conn.Close()
	accepted, err := ln.Accept()
	if err != nil {
		t.Fatalf("Accept: %v", err)
	}
	_ = accepted.Close()
}

type jsonLine struct {
	N int `json:"n"`
}

// Each line that decodes reaches each, trimmed, in file order; a blank line
// reaches neither function; a bad line reaches bad with its number from 1,
// blank lines counted, and costs no other line.
func TestReadJSONLinesSkipsBlankAndBadLines(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lines.jsonl")
	if err := os.WriteFile(path, []byte("{\"n\":1}\n\n  \nnot json\n {\"n\":2} \n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var got []int
	var raws []string
	var badLines []int
	err := fsutil.ReadJSONLines(path, func(v jsonLine, line []byte) {
		got = append(got, v.N)
		raws = append(raws, string(line))
	}, func(n int, err error) {
		if err == nil {
			t.Errorf("bad line %d came with no error", n)
		}
		badLines = append(badLines, n)
	})
	if err != nil {
		t.Fatalf("ReadJSONLines: %v", err)
	}
	if !slices.Equal(got, []int{1, 2}) {
		t.Errorf("values = %v, want [1 2]", got)
	}
	if !slices.Equal(raws, []string{`{"n":1}`, `{"n":2}`}) {
		t.Errorf("lines = %q, want them trimmed", raws)
	}
	if !slices.Equal(badLines, []int{4}) {
		t.Errorf("bad lines = %v, want [4]", badLines)
	}
}

// A missing file is the error os.ReadFile returns, and calls neither function.
func TestReadJSONLinesReturnsAMissingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing.jsonl")
	err := fsutil.ReadJSONLines(path,
		func(jsonLine, []byte) { t.Error("each called for a missing file") },
		func(int, error) { t.Error("bad called for a missing file") })
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("err = %v, want fs.ErrNotExist", err)
	}
}
