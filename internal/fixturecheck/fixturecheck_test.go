package fixturecheck_test

import (
	"bytes"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// standIns are the home directory names tests and docs use in place of a
// real one.
var standIns = []string{"user", "u", "you", "me", "someone"}

// homePath leaves out a dot that ends a sentence, as in "/home/user."
var homePath = regexp.MustCompile(`/home/([A-Za-z0-9_-]+(?:\.[A-Za-z0-9_-]+)*)`)

func TestNoRealHomePathOrUserName(t *testing.T) {
	root := gitOutput(t, "", "rev-parse", "--show-toplevel")
	atName := ownerAtHost(t, root)
	names := strings.Split(strings.TrimSuffix(gitOutput(t, root, "ls-files", "-z", "--cached", "--others", "--exclude-standard"), "\x00"), "\x00")
	keyCacheOnFileList(root, names)
	for _, name := range names {
		data, err := os.ReadFile(filepath.Join(root, name))
		if err != nil || bytes.IndexByte(data, 0) >= 0 {
			continue
		}
		for i, line := range strings.Split(string(data), "\n") {
			for _, m := range homePath.FindAllStringSubmatch(line, -1) {
				if !slices.Contains(standIns, m[1]) {
					t.Errorf("%s:%d: %s is a real home directory: use /home/user", name, i+1, m[0])
				}
			}
			if atName != nil && atName.MatchString(line) {
				t.Errorf("%s:%d: the owner's user name is in a user@host string: use user@", name, i+1)
			}
		}
	}
}

// keyCacheOnFileList makes the file list part of the go test cache key: the
// cache sees only what the test opens or stats, not what git lists. A
// directory's mtime changes with each file created in it. The git index would
// not do: in a linked worktree it is outside the module, and the cache ignores
// such a file.
func keyCacheOnFileList(root string, names []string) {
	seen := map[string]bool{}
	for _, name := range names {
		for dir := filepath.Dir(name); !seen[dir]; dir = filepath.Dir(dir) {
			seen[dir] = true
			_, _ = os.Stat(filepath.Join(root, dir))
		}
	}
}

// ownerAtHost matches <name>@ for the names that identify whoever runs the
// test, or is nil when it can learn none.
func ownerAtHost(t *testing.T, root string) *regexp.Regexp {
	var names []string
	if u, err := user.Current(); err == nil {
		names = append(names, u.Username)
	}
	if email, err := exec.CommandContext(t.Context(), "git", "-C", root, "config", "user.email").Output(); err == nil {
		local, _, _ := strings.Cut(strings.TrimSpace(string(email)), "@")
		names = append(names, local)
	}
	var quoted []string
	for _, n := range names {
		if n != "" && !slices.Contains(standIns, n) {
			quoted = append(quoted, regexp.QuoteMeta(n))
		}
	}
	if len(quoted) == 0 {
		t.Log("no user name or git user.email known: the user@host check is skipped")
		return nil
	}
	return regexp.MustCompile(`(^|[^A-Za-z0-9_.+-])(` + strings.Join(quoted, "|") + `)@`)
}

func gitOutput(t *testing.T, dir string, args ...string) string {
	t.Helper()
	if dir != "" {
		args = append([]string{"-C", dir}, args...)
	}
	out, err := exec.CommandContext(t.Context(), "git", args...).Output()
	if err != nil {
		t.Skipf("git %s: %v: the gate needs a git checkout", strings.Join(args, " "), err)
	}
	return strings.TrimSpace(string(out))
}
