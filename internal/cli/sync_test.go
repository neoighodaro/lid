package cli

import (
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/neoighodaro/lid/internal/backend"
	"github.com/neoighodaro/lid/internal/config"
)

const syncedPrefix = "refs/lid/api/20261229-101500"

func cloneProject(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	write(t, dir, "lid.yaml", "name: api\nclone: true\n")
	return dir
}

func (h *sbxStartHost) fetches() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	var fetches []string
	for _, probe := range h.probes {
		if probe[0] == "git" && strings.Contains(strings.Join(probe, " "), " fetch ") {
			fetches = append(fetches, strings.Join(probe, " "))
		}
	}
	return fetches
}

func TestSyncFetchesTheSandboxesBranchesAndItsUncommittedWork(t *testing.T) {
	dir := cloneProject(t)
	h := &sbxStartHost{sandbox: "api", settings: "{}"}

	res := runSbxStart(t, dir, h, "git", "sync")

	fetches := strings.Join(h.fetches(), "\n")
	for _, want := range []string{
		"git -C " + dir + " -c fetch.fsckObjects=true fetch",
		"sandbox-api +refs/heads/*:" + syncedPrefix + "/heads/*",
		"sandbox-api +refs/lid/wip:" + syncedPrefix + "/wip",
	} {
		if !strings.Contains(fetches, want) {
			t.Errorf("no fetch with %q:\n%s", want, fetches)
		}
	}
	if !strings.Contains(res.err, syncedPrefix) {
		t.Errorf("nothing says where the work went:\n%s", res.err)
	}
}

func TestSyncNeverMovesTheUsersOwnRefs(t *testing.T) {
	dir := cloneProject(t)
	h := &sbxStartHost{sandbox: "api", settings: "{}"}

	runSbxStart(t, dir, h, "git", "sync")

	for _, fetch := range h.fetches() {
		refspec := fetch[strings.LastIndex(fetch, " ")+1:]
		_, dst, _ := strings.Cut(refspec, ":")
		if !strings.HasPrefix(dst, "refs/lid/api/") {
			t.Errorf("fetched into %q, outside lid's own refs: %s", dst, fetch)
		}
		for _, flag := range []string{"fetch.fsckObjects=true", "--no-tags", "--no-write-fetch-head", "--no-recurse-submodules"} {
			if !strings.Contains(fetch, flag) {
				t.Errorf("fetch without %s: %s", flag, fetch)
			}
		}
	}
}

func TestSyncRefusesAProjectThatIsNotAClone(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "lid.yaml", "name: api\n")
	h := &sbxStartHost{sandbox: "api", settings: "{}"}

	_, err := runSbxStartErr(t, dir, h, "git", "sync")

	if err == nil || !strings.Contains(err.Error(), "nothing to bring over") {
		t.Errorf("sync of a shared project = %v, want it to say there is nothing to copy", err)
	}
	if len(h.fetches()) > 0 {
		t.Errorf("fetched anyway: %v", h.fetches())
	}
}

func TestStartSyncsAClonesWorkWhenTheSessionEnds(t *testing.T) {
	dir := cloneProject(t)
	h := &sbxStartHost{sandbox: "api", settings: "{}"}

	res := runSbxStart(t, dir, h, "start")

	if len(h.fetches()) == 0 {
		t.Fatalf("the session ended with the work still only in the sandbox: %v", h.probes)
	}
	if !strings.Contains(res.err, syncedPrefix) {
		t.Errorf("nothing says where the work went:\n%s", res.err)
	}
}

func TestStartSyncsAClonesWorkWhileTheSessionRuns(t *testing.T) {
	old := syncEvery
	syncEvery = func(*config.Config) time.Duration { return 5 * time.Millisecond }
	t.Cleanup(func() { syncEvery = old })

	dir := cloneProject(t)
	h := &sbxStartHost{sandbox: "api", settings: "{}"}
	during := 0
	h.onAttach = func([]string) error {
		deadline := time.Now().Add(2 * time.Second)
		for len(h.fetches()) == 0 && time.Now().Before(deadline) {
			time.Sleep(time.Millisecond)
		}
		during = len(h.fetches())
		return nil
	}

	runSbxStart(t, dir, h, "start")

	if during == 0 {
		t.Error("nothing was copied out while the session was running")
	}
}

func TestStartDoesNotSyncASharedProject(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "lid.yaml", "name: api\n")
	h := &sbxStartHost{sandbox: "api", settings: "{}"}

	runSbxStart(t, dir, h, "start")

	if len(h.fetches()) > 0 {
		t.Errorf("fetched from a sandbox that works in the project itself: %v", h.fetches())
	}
}

func TestStartSaysSoWhenTheWorkCouldNotBeCopiedOut(t *testing.T) {
	dir := cloneProject(t)
	h := &sbxStartHost{sandbox: "api", settings: "{}", noRemote: true}

	res := runSbxStart(t, dir, h, "start")

	if !strings.Contains(unboxed(res.err), "cannot fetch the agent's commits") {
		t.Errorf("a failed sync went unreported:\n%s", res.err)
	}
}

func TestRebuildCopiesTheWorkOutBeforeReplacingAClone(t *testing.T) {
	dir := cloneProject(t)
	h := &sbxStartHost{sandbox: "api", settings: "{}"}
	fetchedBeforeRemoval := false
	h.onExec = func(argv []string) {
		if strings.HasPrefix(strings.Join(argv, " "), "sbx rm") {
			fetchedBeforeRemoval = len(h.fetches()) > 0
		}
	}

	runSbxStart(t, dir, h, "start", "--rebuild")

	if !h.ran("sbx rm") {
		t.Fatalf("--rebuild left the old sandbox standing: %v", h.probes)
	}
	if !fetchedBeforeRemoval {
		t.Error("the sandbox was removed before its work was copied out")
	}
}

func TestRebuildKeepsACloneWhoseWorkCouldNotBeCopiedOut(t *testing.T) {
	dir := cloneProject(t)
	h := &sbxStartHost{sandbox: "api", settings: "{}", noRemote: true}

	res := runSbxStart(t, dir, h, "start", "--rebuild")

	if h.ran("sbx rm") {
		t.Errorf("removed a sandbox holding work nobody has a copy of: %v", h.probes)
	}
	if !strings.Contains(res.err, "Replace it anyway? [y/N]") {
		t.Errorf("did not ask before giving up the work:\n%s", res.err)
	}
}

func TestRebuildGoesAheadOnAYesWhenTheWorkCouldNotBeCopiedOut(t *testing.T) {
	dir := cloneProject(t)
	h := &sbxStartHost{sandbox: "api", settings: "{}", noRemote: true, stdin: strings.NewReader("y\n")}

	runSbxStart(t, dir, h, "start", "--rebuild")

	if !h.ran("sbx rm") {
		t.Errorf("a yes did not replace the sandbox: %v", h.probes)
	}
}

func TestAHungSandboxCannotHangTheSync(t *testing.T) {
	old := backend.SyncTimeout
	backend.SyncTimeout = 50 * time.Millisecond
	t.Cleanup(func() { backend.SyncTimeout = old })

	dir := cloneProject(t)
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	h := &sbxStartHost{sandbox: "api", settings: "{}"}
	h.hang = release

	done := make(chan error, 1)
	go func() {
		_, err := runSbxStartErr(t, dir, h, "git", "sync")
		done <- err
	}()

	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "did not answer in time") {
			t.Errorf("sync against a hung sandbox = %v, want it to say the sandbox did not answer", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("lid git sync hung along with the sandbox")
	}
}

func TestTheSyncIntervalComesFromTheConfig(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "lid.yaml", "name: api\nclone:\n  enabled: true\n  sync_interval: 2m\n")
	cfg, err := config.Load(dir, "")
	if err != nil {
		t.Fatal(err)
	}

	if got := syncEvery(cfg); got != 2*time.Minute {
		t.Errorf("syncing every %s, want the configured 2m", got)
	}
}

func TestRebuildingASharedSandboxIntoACloneAsksNothingAboutItsWork(t *testing.T) {
	dir := cloneProject(t)
	h := &sbxStartHost{sandbox: "api", settings: "{}", notAClone: true, noRemote: true}

	res := runSbxStart(t, dir, h, "start", "--rebuild")

	if strings.Contains(res.err, "Replace it anyway?") || strings.Contains(unboxed(res.err), "cannot fetch") {
		t.Errorf("asked about work that is already in the shared folder:\n%s", res.err)
	}
	if !h.ran("sbx rm") {
		t.Errorf("did not replace the shared sandbox: %v", h.probes)
	}
	if len(h.fetches()) > 0 {
		t.Errorf("fetched from a sandbox that has no clone: %v", h.fetches())
	}
}

func TestStartWarnsLoudlyThatACloneHoldsTheOnlyCopyOfTheWork(t *testing.T) {
	dir := cloneProject(t)
	write(t, dir, "lid.yaml", "name: api\nclone:\n  enabled: true\n  sync_interval: 2m\n")
	h := &sbxStartHost{sandbox: "api", settings: "{}"}

	res := runSbxStart(t, dir, h, "start")

	said := unboxed(res.err)
	for _, want := range []string{"lives only in the api sandbox", "sbx rm", "refs/lid/api/", "every 2m0s", "lid git sync"} {
		if !strings.Contains(said, want) {
			t.Errorf("the warning does not say %q:\n%s", want, res.err)
		}
	}
	if !strings.Contains(res.err, "╭") {
		t.Errorf("the warning is not boxed:\n%s", res.err)
	}
}

func TestShellWarnsThatACloneHoldsTheOnlyCopyOfTheWork(t *testing.T) {
	dir := cloneProject(t)
	h := &sbxStartHost{sandbox: "api", settings: "{}"}

	res := runSbxStart(t, dir, h, "shell")

	if !strings.Contains(unboxed(res.err), "lives only in the api sandbox") {
		t.Errorf("lid shell entered a clone without a word:\n%s", res.err)
	}
}

func TestASharedSandboxGetsNoWarningAboutACloneItDoesNotHave(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "lid.yaml", "name: api\n")
	h := &sbxStartHost{sandbox: "api", settings: "{}"}

	res := runSbxStart(t, dir, h, "start")

	if strings.Contains(unboxed(res.err), "lives only in") {
		t.Errorf("warned about a clone on a shared project:\n%s", res.err)
	}
}

func TestAFailedCopyBeforeARebuildIsBoxed(t *testing.T) {
	dir := cloneProject(t)
	h := &sbxStartHost{sandbox: "api", settings: "{}", noRemote: true}

	res := runSbxStart(t, dir, h, "start", "--rebuild")

	said := unboxed(res.err)
	if !strings.Contains(said, "the work in the api sandbox could not be copied out") || !strings.Contains(said, "cannot fetch the agent's commits") {
		t.Errorf("the failure is not in the warning:\n%s", res.err)
	}
}

func TestSeveralWarningsShareOneBox(t *testing.T) {
	extra := t.TempDir()
	dir := t.TempDir()
	write(t, dir, "lid.yaml", "name: api\nclone: true\nextra_workspaces:\n  - "+extra+":rw\n")
	h := &sbxStartHost{sandbox: "api", settings: "{}"}

	res := runSbxStart(t, dir, h, "start")

	said := unboxed(res.err)
	if !strings.Contains(said, "can write to this folder") || !strings.Contains(said, "lives only in the api sandbox") {
		t.Fatalf("a warning is missing:\n%s", res.err)
	}
	if boxes := strings.Count(res.err, "╭"); boxes != 1 {
		t.Errorf("%d boxes, want every warning in one:\n%s", boxes, res.err)
	}
}

func TestGitPullRefusesAProjectThatIsNotAClone(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "lid.yaml", "name: api\n")
	h := &sbxStartHost{sandbox: "api", settings: "{}"}

	_, err := runSbxStartErr(t, dir, h, "git", "pull")

	if err == nil || !strings.Contains(err.Error(), "nothing to bring over") {
		t.Errorf("pull on a shared project = %v, want it to say there is nothing to bring over", err)
	}
}

func agentPrompt(argv []string) string {
	for i, arg := range argv {
		if arg == "--append-system-prompt" && i+1 < len(argv) {
			return argv[i+1]
		}
	}
	return ""
}

func TestStartTellsTheAgentItWorksInAClone(t *testing.T) {
	dir := cloneProject(t)
	h := &sbxStartHost{sandbox: "api", settings: "{}"}

	runSbxStart(t, dir, h, "start")

	prompt := agentPrompt(h.argv)
	for _, want := range []string{"private git clone", "lid git pull", "lid git pull <branch>", "safe to delete", "/run/sandbox/source", ".env", "Do not push"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("the agent is not told %q:\n%s", want, prompt)
		}
	}
	if n := strings.Count(strings.Join(h.argv, "\x00"), "--append-system-prompt"); n != 1 {
		t.Errorf("%d --append-system-prompt flags, want one: %v", n, h.argv)
	}
}

func TestStartTellsAnAgentInASharedFolderNothingAboutClones(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "lid.yaml", "name: api\n")
	h := &sbxStartHost{sandbox: "api", settings: "{}"}

	runSbxStart(t, dir, h, "start")

	if prompt := agentPrompt(h.argv); strings.Contains(prompt, "clone") {
		t.Errorf("told an agent in a shared folder about a clone:\n%s", prompt)
	}
}

func TestTheReviewCommandComparesAgainstTheSnapshotWhenUncommittedWorkIsComing(t *testing.T) {
	p := backend.Pending{
		Prefix:      "refs/lid/api/20261229-101500",
		Branch:      "main",
		Base:        "main",
		Ref:         "refs/lid/api/20261229-101500/heads/main",
		Uncommitted: []string{"M lid.yaml"},
	}

	if got, want := reviewCommand(p, true), "git diff main refs/lid/api/20261229-101500/wip"; got != want {
		t.Errorf("with uncommitted work the command is %q, which would not show it; want %q", got, want)
	}
	if got, want := reviewCommand(p, false), "git diff main refs/lid/api/20261229-101500/heads/main"; got != want {
		t.Errorf("for commits alone the command is %q, want %q", got, want)
	}
}

func TestTheAgentAsksForAnIdentityOnlyWhenThereIsNone(t *testing.T) {
	for _, identified := range []bool{true, false} {
		dir := t.TempDir()
		write(t, dir, "lid.yaml", "name: api\n")
		h := &sbxStartHost{sandbox: "api", settings: "{}", noIdentity: !identified}

		runSbxStart(t, dir, h, "start")

		if asks := strings.Contains(agentPrompt(h.argv), "ask the user which name and email"); asks == identified {
			t.Errorf("identified %v, but the agent told to ask = %v", identified, asks)
		}
	}
}

// pullProject is a real repository whose sandbox is gone, so 'lid git pull'
// works from the copy lid kept: a feature branch the user does not have.
func pullProject(t *testing.T) (string, func(...string) string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	dir := cloneProject(t)
	git := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "-q", "-b", "main")
	git("add", ".")
	git("commit", "-q", "-m", "base")
	git("update-ref", syncedPrefix+"/heads/main", "main")
	git("update-ref", syncedPrefix+"/heads/feature", git("commit-tree", "main^{tree}", "-p", "main", "-m", "agent: a feature"))
	return dir, git
}

func TestGitPullNamesTheAgentsOtherBranchesAndBringsOneOverByName(t *testing.T) {
	dir, git := pullProject(t)
	h := &sbxStartHost{sandbox: "other", settings: "{}", realGit: true}

	res := runSbxStart(t, dir, h, "git", "pull")
	if !strings.Contains(res.err, "lid git pull feature  (1 commit, a new branch)") {
		t.Errorf("nothing says the agent has another branch:\n%s", res.err)
	}

	h.stdin = strings.NewReader("n\n")
	runSbxStart(t, dir, h, "git", "pull", "feature")
	if got := git("for-each-ref", "refs/heads/feature"); got != "" {
		t.Fatalf("created the branch on a no: %s", got)
	}

	h.stdin = strings.NewReader("y\n")
	res = runSbxStart(t, dir, h, "git", "pull", "feature")
	if git("rev-parse", "feature") != git("rev-parse", syncedPrefix+"/heads/feature") {
		t.Errorf("feature is not at the agent's commit")
	}
	if !strings.Contains(res.err, "agent: a feature") || !strings.Contains(res.err, "Created feature") {
		t.Errorf("the commits were not shown, or the branch not announced:\n%s", res.err)
	}

	if res = runSbxStart(t, dir, h, "git", "pull"); strings.Contains(res.err, "lid git pull feature") {
		t.Errorf("still offers a branch the user has:\n%s", res.err)
	}
}

func TestGitPullWillNotBringUncommittedChangesOntoABranchThatIsNotOpen(t *testing.T) {
	dir, _ := pullProject(t)
	h := &sbxStartHost{sandbox: "other", settings: "{}", realGit: true}

	_, err := runSbxStartErr(t, dir, h, "git", "pull", "feature", "--uncommitted")

	if err == nil || !strings.Contains(err.Error(), "checked out") {
		t.Errorf("err = %v, want it to say the branch must be checked out", err)
	}
}

func TestStartTellsTheUserAndTheAgentWhenTheCloneIsBehind(t *testing.T) {
	for drift, want := range map[string]struct{ said, prompt []string }{
		"0\t3": {
			said:   []string{"The clone's main is 3 commits behind yours", "lid told the agent"},
			prompt: []string{"main branch had 3 commits", "git pull --ff-only /run/sandbox/source main"},
		},
		"2\t1": {
			said:   []string{"1 commit behind yours", "2 commits you do not", "will refuse", "lid told the agent"},
			prompt: []string{"main branch had 1 commit ", "2 commits the user does not", "ask the user", "git pull --no-rebase /run/sandbox/source main"},
		},
		"2\t0": {},
		"":     {},
	} {
		dir, _ := pullProject(t)
		h := &sbxStartHost{sandbox: "api", settings: "{}", realGit: true, drift: drift}

		res := runSbxStart(t, dir, h, "start")

		prompt := agentPrompt(h.argv)
		if len(want.said) == 0 && (strings.Contains(res.err, "behind yours") || strings.Contains(prompt, cloneBehindTitle)) {
			t.Errorf("drift %q: warned about a clone that is not behind:\n%s\n%s", drift, res.err, prompt)
		}
		for _, line := range want.said {
			if !strings.Contains(res.err, line) {
				t.Errorf("drift %q: does not say %q:\n%s", drift, line, res.err)
			}
		}
		for _, line := range want.prompt {
			if !strings.Contains(prompt, line) {
				t.Errorf("drift %q: the agent is not told %q:\n%s", drift, line, prompt)
			}
		}
	}
}

func TestTheUserIsAskedToPassOnThatTheCloneIsBehindWhenLidCannot(t *testing.T) {
	for name, tc := range map[string]struct{ config, command string }{
		"a shell":       {"", "shell"},
		"another agent": {"agent: codex\n", "start"},
	} {
		dir, _ := pullProject(t)
		write(t, dir, "lid.yaml", "name: api\nclone: true\n"+tc.config)
		h := &sbxStartHost{sandbox: "api", settings: "{}", realGit: true, drift: "0\t3"}

		res := runSbxStart(t, dir, h, tc.command)

		if !strings.Contains(res.err, `tell the agent: "update your main branch from /run/sandbox/source"`) {
			t.Errorf("%s: does not say what to tell the agent:\n%s", name, res.err)
		}
		if strings.Contains(res.err, "lid told the agent") || agentPrompt(h.argv) != "" {
			t.Errorf("%s: claims to have told an agent it cannot reach:\n%s", name, res.err)
		}
	}
}
