package ssh_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/hk9890/revier/internal/adapter/ssh"
	"github.com/hk9890/revier/pkg/revier"
)

// record replaces ssh with a function that keeps the argv and answers with
// out, or fails with err.
func record(r *ssh.Remote, out string, err error) *[][]string {
	var calls [][]string
	r.SetRunner(func(_ context.Context, args ...string) ([]byte, []byte, error) {
		calls = append(calls, args)
		return []byte(out), nil, err
	})
	return &calls
}

func TestSurveyAsksForTheNamedProjectsInOneCall(t *testing.T) {
	r := ssh.New("buildbox")
	calls := record(r, `[{"project":{"name":"demo","path":"/x"},"running":true,"path_exists":true,"targets":[]}]`, nil)

	views, err := r.Survey(context.Background(), []revier.ProjectName{"demo", "other"})
	if err != nil {
		t.Fatalf("Survey: %v", err)
	}
	want := []string{"revier", "list", "--json", "demo", "other"}
	if len(*calls) != 1 || !slices.Equal((*calls)[0], want) {
		t.Errorf("ran %v, want one call %v", *calls, want)
	}
	if len(views) != 1 || views[0].Project.Name != "demo" || !views[0].Running {
		t.Errorf("views = %+v, want demo running", views)
	}
}

// A host whose revier is older than this one answers in the words revier
// wrote before: its agent waiting for the user is attention, and its agent in
// a turn running. They read as blocked and working.
func TestSurveyReadsTheFormerStateWordsOfAnOlderHost(t *testing.T) {
	r := ssh.New("buildbox")
	record(r, `[{"project":{"name":"demo","path":"/x"},"running":true,"path_exists":true,"targets":[],`+
		`"agents":[{"target":"home","panel":"1","state":{"harness":"claude","status":"attention"}},`+
		`{"target":"home","panel":"2","state":{"harness":"claude","status":"running"}}]}]`, nil)

	views, err := r.Survey(t.Context(), []revier.ProjectName{"demo"})
	if err != nil {
		t.Fatalf("Survey: %v", err)
	}
	if len(views) != 1 || len(views[0].Agents) != 2 {
		t.Fatalf("views = %+v, want demo with two agents", views)
	}
	if got := views[0].Agents[0].State.Status; got != revier.StatusBlocked {
		t.Errorf("attention read as %v, want blocked", got)
	}
	if got := views[0].Agents[1].State.Status; got != revier.StatusWorking {
		t.Errorf("running read as %v, want working", got)
	}
	if !views[0].WaitsForYou() {
		t.Error("the host's blocked agent does not wait for the user")
	}
}

// Version is the word after "revier" in what `revier version` prints.
func TestVersionReadsTheWordAfterRevier(t *testing.T) {
	r := ssh.New("buildbox")
	calls := record(r, "revier 0.21.0 (c7566fe, 2026-10-26T00:38:30Z)\n", nil)

	got, err := r.Version(context.Background())
	if err != nil {
		t.Fatalf("Version: %v", err)
	}
	if want := []string{"revier", "version"}; len(*calls) != 1 || !slices.Equal((*calls)[0], want) {
		t.Errorf("ran %v, want one call %v", *calls, want)
	}
	if got != "0.21.0" {
		t.Errorf("version = %q, want 0.21.0", got)
	}
}

// An answer that is not revier's is an error, not a version.
func TestVersionRefusesAnAnswerThatIsNotRevier(t *testing.T) {
	r := ssh.New("buildbox")
	record(r, "hello from the profile\n", nil)
	if v, err := r.Version(context.Background()); err == nil {
		t.Errorf("Version = %q, want an error", v)
	}
}

// A save asks the same question with each agent's conversation in the answer.
func TestConversationsAsksTheSurveyForTheConversations(t *testing.T) {
	r := ssh.New("buildbox")
	calls := record(r, `[{"project":{"name":"demo"},"targets":[],"agents":[{"panel":"box.7","state":{"harness":"claude","status":"idle"},"conversation":{"id":"abc-123","dir":"/x/wt"}}]}]`, nil)

	views, err := r.Conversations(context.Background(), []revier.ProjectName{"demo"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"revier", "list", "--json", "--conversations", "demo"}
	if len(*calls) != 1 || !slices.Equal((*calls)[0], want) {
		t.Errorf("ran %v, want one call %v", *calls, want)
	}
	if c := views[0].Agents[0].Conversation; c == nil || c.ID != "abc-123" || c.Dir != "/x/wt" {
		t.Errorf("conversation = %+v, want abc-123 in /x/wt", c)
	}
}

// The host is asked for its own events alone: with --local it asks no host of
// its own, so a chain of links is one hop.
func TestEventsAsksForTheHostsOwnAndReadsALinePerEvent(t *testing.T) {
	r := ssh.New("buildbox")
	calls := record(r, `{"time":"2026-10-05T09:00:00Z","event":"go","project":"demo","target":"home","launched":true}
{"time":"2026-10-05T09:01:00Z","event":"agent session","project":"demo","agent":"claude","session":"abc","dir":"/x"}
`, nil)

	got, err := r.Events(context.Background(), 3)
	if err != nil {
		t.Fatalf("Events: %v", err)
	}
	want := []string{"revier", "events", "--local", "--days", "3"}
	if len(*calls) != 1 || !slices.Equal((*calls)[0], want) {
		t.Errorf("ran %v, want one call %v", *calls, want)
	}
	if len(got) != 2 || got[0].Kind != revier.EventGo || !got[0].Launched || got[1].Session != "abc" || got[1].Dir != "/x" {
		t.Errorf("events = %+v, want the go and the session", got)
	}
}

func TestEventsOfAHostThatRecordedNothingIsNone(t *testing.T) {
	r := ssh.New("buildbox")
	record(r, "", nil)
	if got, err := r.Events(context.Background(), 3); err != nil || len(got) != 0 {
		t.Errorf("events = %+v, %v; want none", got, err)
	}
}

func TestEventsReportsTheHostOnALineThatIsNotAnEvent(t *testing.T) {
	r := ssh.New("buildbox")
	record(r, "welcome to buildbox\n", nil)
	if _, err := r.Events(context.Background(), 3); err == nil || !strings.Contains(err.Error(), "buildbox") {
		t.Errorf("err = %v, want the host named", err)
	}
}

func TestSurveyReportsTheHostOnBadJSON(t *testing.T) {
	r := ssh.New("buildbox")
	record(r, "not json", nil)
	_, err := r.Survey(context.Background(), []revier.ProjectName{"demo"})
	if err == nil || !strings.Contains(err.Error(), "buildbox") {
		t.Errorf("err = %v, want one naming the host", err)
	}
}

func TestSurveyPassesTheSSHFailureThrough(t *testing.T) {
	r := ssh.New("buildbox")
	record(r, "", errors.New("buildbox: connection refused"))
	_, err := r.Survey(context.Background(), []revier.ProjectName{"demo"})
	if err == nil || !strings.Contains(err.Error(), "connection refused") {
		t.Errorf("err = %v, want the ssh failure", err)
	}
}

// answer replaces ssh with a remote revier that failed: it wrote out and
// stderr, and its call failed with err.
func answer(r *ssh.Remote, out, stderr string, err error) {
	r.SetRunner(func(context.Context, ...string) ([]byte, []byte, error) {
		return []byte(out), []byte(stderr), err
	})
}

// errFailed is a call that failed in the remote revier, as classify passes it
// through when it does not know the reason.
var errFailed = errors.New("buildbox: revier list --json demo gone: exit status 1")

// failedThere is errFailed as the call returns it when the remote revier
// ended the call itself.
var failedThere = ssh.FailedThere(errFailed)

// A remote revier that does not know one of the names lists the others, says
// why for that one, and exits 1. The others are the answer, so a stale link
// costs no other link on its host (decisions/0085). A profile can write
// to stderr after revier did.
func TestSurveyListsTheKnownNamesWhenTheHostDoesNotKnowOne(t *testing.T) {
	r := ssh.New("buildbox")
	answer(r, `[{"project":{"name":"demo","path":"/x"},"targets":[]}]`,
		"welcome\nrevier: no project named \"gone\"; did you mean \"demo\"?\nrevier: no project named \"gone\"\nbye\n", failedThere)
	views, err := r.Survey(t.Context(), []revier.ProjectName{"demo", "gone"})
	if err != nil {
		t.Fatalf("Survey: %v", err)
	}
	if len(views) != 1 || views[0].Project.Name != "demo" {
		t.Errorf("views = %+v, want demo alone", views)
	}
}

// A remote revier whose own survey degraded warns after the refusal and
// before it prints the JSON. The warning is no failure of the list.
func TestSurveyListsTheKnownNamesWhenTheHostWarnsAfterTheRefusal(t *testing.T) {
	r := ssh.New("buildbox")
	answer(r, `[{"project":{"name":"demo","path":"/x"},"targets":[]}]`,
		"revier: no project named \"gone\"\nrevier: warning: farbox: connection timed out\n", failedThere)
	views, err := r.Survey(t.Context(), []revier.ProjectName{"demo", "gone"})
	if err != nil {
		t.Fatalf("Survey: %v", err)
	}
	if len(views) != 1 || views[0].Project.Name != "demo" {
		t.Errorf("views = %+v, want demo alone", views)
	}
}

// A remote revier older than 0.23 ended at the first name it did not know
// and listed nothing, also the names it knows. A name left out with no line
// of its own is not known to be unknown there, so the host failed.
func TestSurveyFailsTheHostWhenANameIsLeftOutWithNoRefusal(t *testing.T) {
	for _, tc := range []struct {
		name  string
		names []revier.ProjectName
	}{
		{"a known name before the unknown one", []revier.ProjectName{"demo", "gone"}},
		{"a name after the unknown one", []revier.ProjectName{"gone", "later"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := ssh.New("buildbox")
			answer(r, "", "revier: no project named \"gone\"\n", failedThere)
			if _, err := r.Survey(t.Context(), tc.names); !errors.Is(err, errFailed) {
				t.Errorf("err = %v, want the call's failure", err)
			}
		})
	}
}

func TestSurveyListsNothingWhenTheHostKnowsNoName(t *testing.T) {
	r := ssh.New("buildbox")
	answer(r, "", "revier: no project named \"gone\"\nrevier: no project named \"gone\"\n", failedThere)
	views, err := r.Survey(t.Context(), []revier.ProjectName{"gone"})
	if err != nil || len(views) != 0 {
		t.Errorf("Survey = %+v, %v; want nothing and no error", views, err)
	}
}

// Every failure that is not only a name the host does not know is the
// host's, also one after a name was refused.
func TestSurveyFailsTheHostForAnyOtherFailure(t *testing.T) {
	for _, tc := range []struct{ name, out, stderr string }{
		{"no JSON after the refusal", "[{", "revier: no project named \"gone\"\n"},
		{"no refusal", "", "revier: survey: wctl timed out\n"},
		{"the survey failed after the refusal", "", "revier: no project named \"gone\"\nrevier: survey: wctl timed out\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := ssh.New("buildbox")
			answer(r, tc.out, tc.stderr, failedThere)
			if _, err := r.Survey(t.Context(), []revier.ProjectName{"demo", "gone"}); !errors.Is(err, errFailed) {
				t.Errorf("err = %v, want the call's failure", err)
			}
		})
	}
}

// The remote revier writes the line for a name it does not know before its
// survey starts. A call that ended after that line and before the remote
// revier ended it has no answer, so the host failed: one that was killed at
// the end of its wait, and one whose connection dropped.
func TestSurveyFailsTheHostWhenTheCallEndedAfterTheRefusal(t *testing.T) {
	for _, tc := range []struct{ name, stderr string }{
		{"killed", "revier: no project named \"gone\"\n"},
		{"connection dropped", "revier: no project named \"gone\"\nConnection to buildbox closed by remote host.\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := ssh.New("buildbox")
			answer(r, "", tc.stderr, errFailed)
			if _, err := r.Survey(t.Context(), []revier.ProjectName{"demo", "gone"}); !errors.Is(err, errFailed) {
				t.Errorf("err = %v, want the call's failure", err)
			}
		})
	}
}

// sshd runs a command in a shell that read no profile, where a PATH set in
// one - the directory Claude Code installs into - is missing. The command
// line runs in the user's login shell instead, as one word. The shell is
// $SHELL, which sshd sets, and not ${SHELL:-sh}: the line is parsed by that
// login shell, and fish rejects the braces. The word is quoted as shell.Quote
// quotes, which fish and a POSIX shell read alike; fish_test.go and
// ssh_live_test.go read it through each.
func TestACommandRunsInTheLoginShell(t *testing.T) {
	got := ssh.Login("revier list --json '$HOME'")
	want := `exec "$SHELL" -lc 'revier list --json '\''$HOME'\'''`
	if got != want {
		t.Errorf("login = %s, want %s", got, want)
	}
}

// A profile that writes to stdout - a greeting, a version manager's notice -
// would precede the JSON. A read command's stdout is moved aside before the
// login shell runs, and the profile's goes to stderr; ssh_live_test.go runs
// the line in a real shell.
func TestAReadCommandKeepsTheProfileOutOfItsStdout(t *testing.T) {
	line := ssh.Quiet("revier list --json far")
	if want := ssh.Login("revier list --json far >&3") + " 3>&1 1>&2"; line != want {
		t.Fatalf("quiet = %s, want %s", line, want)
	}
}

// An action runs on the host with this terminal, so the argv asks ssh for a
// tty and carries the action and the project as one word each.
func TestRunCommandAsksForATTYAndQuotesItsWords(t *testing.T) {
	argv := ssh.New("buildbox").RunCommand("far", "pull all")
	want := append(append([]string{"ssh", "-t"}, ssh.Options()...), "--", "buildbox", ssh.Login("revier run 'pull all' -p far"))
	if !slices.Equal(argv, want) {
		t.Errorf("argv = %q, want %q", argv, want)
	}
}

func TestOptionsNeverAskForAPassword(t *testing.T) {
	opts := strings.Join(ssh.Options(), " ")
	if !strings.Contains(opts, "BatchMode=yes") || !strings.Contains(opts, "ConnectTimeout=") {
		t.Errorf("options = %q, want BatchMode and a connect timeout", opts)
	}
}

// Every call to a host goes over one connection: the survey runs each
// refresh, and a handshake per refresh is most of what it costs. Every call
// probes the connection too, since the keepalives are the master's and any
// call may be the one that opens it. The socket's directory exists before
// ssh is asked to write there, is the user's alone, and its path stays under
// the limit a unix socket path has.
func TestEveryCallSharesOneConnection(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	for _, argv := range [][]string{ssh.Options(), ssh.New("buildbox").RunCommand("far", "pull"), ssh.New("buildbox").PanelCommand("far", "agent", "")} {
		line := strings.Join(argv, " ")
		if !strings.Contains(line, "ControlMaster=auto") || !strings.Contains(line, "ControlPersist=") {
			t.Errorf("%q: want a shared connection", line)
		}
		if !strings.Contains(line, "ServerAliveInterval=") || !strings.Contains(line, "ServerAliveCountMax=") {
			t.Errorf("%q: want a probed connection", line)
		}
	}
	var path string
	for _, f := range ssh.Connection() {
		if p, ok := strings.CutPrefix(f, "ControlPath="); ok {
			path = p
		}
	}
	if path == "" {
		t.Fatalf("connection = %q, want a ControlPath", ssh.Connection())
	}
	info, err := os.Stat(filepath.Dir(path))
	if err != nil {
		t.Fatalf("%s: %v; want the directory made", filepath.Dir(path), err)
	}
	if info.Mode().Perm() != 0o700 {
		t.Errorf("%s: mode %v; want the directory the user's alone", filepath.Dir(path), info.Mode())
	}
	if !strings.HasSuffix(path, "%C") {
		t.Errorf("path = %s, want the destination's hash, not its name", path)
	}
}

// Without a runtime directory there is nowhere that is the user's alone for
// the socket, so every call connects on its own, still probed.
// A relative path names no such directory, and nothing is made below the
// current one.
func TestNoRuntimeDirectoryMeansNoSharedConnection(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, dir := range []string{"", "run"} {
		t.Setenv("XDG_RUNTIME_DIR", dir)
		line := strings.Join(ssh.Connection(), " ")
		if strings.Contains(line, "ControlPath=") || !strings.Contains(line, "ServerAliveInterval=") {
			t.Errorf("XDG_RUNTIME_DIR=%q: connection = %q, want keepalives and no socket", dir, line)
		}
	}
	if _, err := os.Stat("run"); !os.IsNotExist(err) {
		t.Errorf("the relative directory: err = %v, want none made", err)
	}
}

// The panel's command is a shell that becomes the ssh, so the pid it wrote
// into the tag is the pid the runtime reports for the panel. What it runs on
// the host is checked through real shells in ssh_live_test.go.
func TestAPanelCommandIsAShellThatBecomesTheSSH(t *testing.T) {
	argv := ssh.New("buildbox").PanelCommand("it's far", "agent", "")
	if len(argv) != 4 || argv[0] != "sh" || argv[1] != "-c" || !strings.HasPrefix(argv[2], "exec ssh -t ") {
		t.Fatalf("argv = %q, want sh -c 'exec ssh -t ...' sh", argv)
	}
}
