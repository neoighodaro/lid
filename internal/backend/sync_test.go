package backend

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/neoighodaro/lid/internal/config"
)

func syncHost(instance string, fetched *[]string) Host {
	return Host{Output: func(argv []string) ([]byte, error) {
		line := strings.Join(argv, " ")
		switch {
		case strings.HasPrefix(line, "sbx ls"):
			return []byte("api\n"), nil
		case argv[0] == "sbx":
			return []byte(instance + "\n"), nil
		case argv[0] == "git":
			*fetched = append(*fetched, line)
			return nil, nil
		}
		return nil, errors.New("unexpected " + line)
	}}
}

func TestSyncWorkRejectsAnInstanceThatWouldEscapeItsRefs(t *testing.T) {
	for _, instance := range []string{"", "../../heads/main", "20261229-101500/../../heads", "x 20261229-101500", "+refs/heads/*"} {
		var fetched []string
		cfg := &config.Config{Name: "api", ProjectDir: "/p", Clone: config.Clone{Enabled: true}}

		_, err := sbx{}.SyncWork(syncHost(instance, &fetched), cfg)

		if err == nil {
			t.Errorf("instance %q was accepted", instance)
		}
		if len(fetched) > 0 {
			t.Errorf("instance %q reached git: %v", instance, fetched)
		}
	}
}

func TestSyncWorkKeepsEachSandboxInstanceApart(t *testing.T) {
	cfg := &config.Config{Name: "api", ProjectDir: "/p", Clone: config.Clone{Enabled: true}}
	var fetched []string

	first, err := sbx{}.SyncWork(syncHost("20261229-101500", &fetched), cfg)
	if err != nil {
		t.Fatal(err)
	}
	second, err := sbx{}.SyncWork(syncHost("20261230-090000", &fetched), cfg)
	if err != nil {
		t.Fatal(err)
	}

	if first == second {
		t.Errorf("a new sandbox would overwrite the refs of the one before it: both use %s", first)
	}
}

func TestSyncWorkLeavesASharedProjectAlone(t *testing.T) {
	var fetched []string
	cfg := &config.Config{Name: "api", ProjectDir: "/p"}

	prefix, err := sbx{}.SyncWork(syncHost("20261229-101500", &fetched), cfg)

	if err != nil || prefix != "" || len(fetched) > 0 {
		t.Errorf("SyncWork on a shared project = %q, %v, fetches %v; want nothing done", prefix, err, fetched)
	}
}

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func TestPruneSyncedWorkRemovesOnlyCopiesTheUsersBranchesAlreadyHold(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	dir := t.TempDir()
	gitIn(t, dir, "init", "-q", "-b", "main")
	gitIn(t, dir, "commit", "-q", "--allow-empty", "-m", "base")
	base := gitIn(t, dir, "rev-parse", "HEAD")
	tree := gitIn(t, dir, "rev-parse", "HEAD^{tree}")
	clean := gitIn(t, dir, "commit-tree", tree, "-p", base, "-m", "wip")

	if err := os.WriteFile(filepath.Join(dir, "f"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, dir, "add", "f")
	dirtyTree := gitIn(t, dir, "write-tree")
	dirty := gitIn(t, dir, "commit-tree", dirtyTree, "-p", base, "-m", "wip")
	unmerged := gitIn(t, dir, "commit-tree", dirtyTree, "-p", base, "-m", "agent's commit")
	gitIn(t, dir, "reset", "-q")

	for ref, commit := range map[string]string{
		"refs/lid/api/20261201-000000/heads/main": base,
		"refs/lid/api/20261201-000000/wip":        clean,
		"refs/lid/api/20261202-000000/heads/main": base,
		"refs/lid/api/20261202-000000/wip":        dirty,
		"refs/lid/api/20261203-000000/heads/main": unmerged,
		"refs/lid/api/20261204-000000/heads/main": base,
		"refs/lid/api/20261204-000000/wip":        clean,
		"refs/lid/other/20261201-000000/heads/x":  base,
		"refs/remotes/sandbox-api/main":           unmerged,
	} {
		gitIn(t, dir, "update-ref", ref, commit)
	}

	cfg := &config.Config{Name: "api", ProjectDir: dir, Clone: config.Clone{Enabled: true}}
	removed := PruneSyncedWork(Host{}, cfg, "refs/lid/api/20261204-000000")

	if len(removed) != 1 || removed[0] != "refs/lid/api/20261201-000000" {
		t.Errorf("removed %v, want only the copy with nothing new in it", removed)
	}
	left := gitIn(t, dir, "for-each-ref", "--format=%(refname)", "refs/lid/")
	for want, why := range map[string]string{
		"refs/lid/api/20261202-000000/wip":        "it holds uncommitted changes",
		"refs/lid/api/20261203-000000/heads/main": "only a sandbox remote, which sbx deletes, also holds its commit",
		"refs/lid/api/20261204-000000/wip":        "it is the sandbox in use",
		"refs/lid/other/20261201-000000/heads/x":  "it belongs to another sandbox",
	} {
		if !strings.Contains(left, want) {
			t.Errorf("%s was removed, though %s", want, why)
		}
	}
	if strings.Contains(left, "refs/lid/api/20261201-000000") {
		t.Errorf("a copy the branches already hold is still there:\n%s", left)
	}
}

func TestRemovingACloneSandboxDropsOnlySbxsOwnCloneNotice(t *testing.T) {
	var shown strings.Builder
	h := Host{
		Stderr: &shown,
		Stdout: io.Discard,
		Exec: func(argv []string, _, stderr io.Writer) error {
			io.WriteString(stderr, "  warning: sandbox \"api\" runs on an in-container clone (--clone); commits the agent made inside it are lost on removal unless fetched first (fetched branches are mirrored into refs/sandboxes/api/*), or ask the agent to push them to an upstream remote\n")
			io.WriteString(stderr, "    try: git fetch sandbox-api\n")
			io.WriteString(stderr, "warning: something else\n")
			io.WriteString(stderr, "Removed api")
			return nil
		},
	}

	if err := h.exec([]string{"sbx", "rm", "-f", "api"}); err != nil {
		t.Fatal(err)
	}

	if strings.Contains(shown.String(), "in-container clone") || strings.Contains(shown.String(), "try: git fetch") {
		t.Errorf("sbx's clone notice got through:\n%s", shown.String())
	}
	if shown.String() != "warning: something else\nRemoved api" {
		t.Errorf("lost something sbx said besides the clone notice:\n%q", shown.String())
	}
}

// pulledRepo is a host repository with a copy of a sandbox's work in it: two
// commits main lacks, one of them touching a Makefile, and uncommitted changes
// on top that edit a file, add one and delete one.
func pulledRepo(t *testing.T) (dir string, cfg *config.Config, prefix string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	dir = t.TempDir()
	put := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	gitIn(t, dir, "init", "-q", "-b", "main")
	put("app.go", "one\n")
	put("old.txt", "old\n")
	gitIn(t, dir, "add", ".")
	gitIn(t, dir, "commit", "-q", "-m", "base")
	base := gitIn(t, dir, "rev-parse", "HEAD")

	put("app.go", "two\n")
	gitIn(t, dir, "commit", "-q", "-am", "agent: change app")
	put("Makefile", "all:\n")
	gitIn(t, dir, "add", ".")
	gitIn(t, dir, "commit", "-q", "-m", "agent: add a Makefile")
	tip := gitIn(t, dir, "rev-parse", "HEAD")

	put("app.go", "three\n")
	put("new.txt", "new\n")
	if err := os.Remove(filepath.Join(dir, "old.txt")); err != nil {
		t.Fatal(err)
	}
	gitIn(t, dir, "add", "-A")
	tree := gitIn(t, dir, "write-tree")
	wip := gitIn(t, dir, "commit-tree", tree, "-p", tip, "-m", "lid: uncommitted work")

	gitIn(t, dir, "reset", "-q", "--hard", base)
	prefix = "refs/lid/api/20261229-101500"
	gitIn(t, dir, "update-ref", prefix+"/heads/main", tip)
	gitIn(t, dir, "update-ref", prefix+"/wip", wip)
	return dir, &config.Config{Name: "api", ProjectDir: dir, Clone: config.Clone{Enabled: true}}, prefix
}

func TestPendingWorkListsWhatTheBranchLacksAndFlagsFilesThatRun(t *testing.T) {
	_, cfg, prefix := pulledRepo(t)

	p, err := PendingWork(Host{}, cfg, prefix)
	if err != nil {
		t.Fatal(err)
	}

	if len(p.Commits) != 2 || !strings.Contains(p.Commits[0], "add a Makefile") {
		t.Errorf("commits = %v, want the agent's two, newest first", p.Commits)
	}
	if p.Diverged {
		t.Error("a branch that is simply behind was called diverged")
	}
	if len(p.Risky) != 1 || p.Risky[0] != "Makefile" {
		t.Errorf("risky = %v, want the Makefile and nothing else", p.Risky)
	}
	if len(p.Uncommitted) != 3 || !p.OnBranch {
		t.Errorf("uncommitted = %v on branch %v, want the three changed files on main", p.Uncommitted, p.OnBranch)
	}
}

func TestPullWorkFastForwardsAndLeavesUncommittedChangesBehindUnlessAsked(t *testing.T) {
	dir, cfg, prefix := pulledRepo(t)
	p, err := PendingWork(Host{}, cfg, prefix)
	if err != nil {
		t.Fatal(err)
	}

	if err := PullWork(Host{}, cfg, p, false); err != nil {
		t.Fatal(err)
	}

	if got, want := gitIn(t, dir, "rev-parse", "HEAD"), gitIn(t, dir, "rev-parse", prefix+"/heads/main"); got != want {
		t.Errorf("main is at %s, want the agent's tip %s", got, want)
	}
	if status := gitIn(t, dir, "status", "--porcelain"); status != "" {
		t.Errorf("uncommitted changes came over without being asked for:\n%s", status)
	}
}

func TestPullWorkBringsUncommittedChangesOverUnstaged(t *testing.T) {
	dir, cfg, prefix := pulledRepo(t)
	p, err := PendingWork(Host{}, cfg, prefix)
	if err != nil {
		t.Fatal(err)
	}

	if err := PullWork(Host{}, cfg, p, true); err != nil {
		t.Fatal(err)
	}

	status := gitIn(t, dir, "status", "--porcelain")
	if staged := gitIn(t, dir, "diff", "--cached", "--name-only"); staged != "" {
		t.Errorf("the agent's uncommitted changes were staged: %s", staged)
	}
	for _, want := range []string{"M app.go", "D old.txt", "?? new.txt"} {
		if !strings.Contains(status, want) {
			t.Errorf("status lacks %q, so the tree does not match the agent's:\n%s", want, status)
		}
	}
	if body, _ := os.ReadFile(filepath.Join(dir, "app.go")); string(body) != "three\n" {
		t.Errorf("app.go = %q, want the agent's uncommitted version", body)
	}
}

func TestPullWorkRefusesABranchWithCommitsOfItsOwn(t *testing.T) {
	dir, cfg, prefix := pulledRepo(t)
	gitIn(t, dir, "commit", "-q", "--allow-empty", "-m", "mine")
	mine := gitIn(t, dir, "rev-parse", "HEAD")

	p, err := PendingWork(Host{}, cfg, prefix)
	if err != nil {
		t.Fatal(err)
	}
	err = PullWork(Host{}, cfg, p, false)

	if !p.Diverged || err == nil {
		t.Errorf("diverged %v, err %v; want a diverged branch refused", p.Diverged, err)
	}
	if got := gitIn(t, dir, "rev-parse", "HEAD"); got != mine {
		t.Errorf("the branch moved to %s anyway", got)
	}
}

func TestPullWorkWillNotOverwriteTheUsersOwnFiles(t *testing.T) {
	dir, cfg, prefix := pulledRepo(t)
	if err := os.WriteFile(filepath.Join(dir, "new.txt"), []byte("mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	p, err := PendingWork(Host{}, cfg, prefix)
	if err != nil {
		t.Fatal(err)
	}

	err = PullWork(Host{}, cfg, p, true)

	if err == nil || !strings.Contains(err.Error(), "new.txt") {
		t.Errorf("err = %v, want the untracked file named", err)
	}
	if body, _ := os.ReadFile(filepath.Join(dir, "new.txt")); string(body) != "mine\n" {
		t.Errorf("new.txt = %q, the user's file was overwritten", body)
	}
}

func TestLatestSyncedWorkIsTheNewestCopy(t *testing.T) {
	dir, cfg, prefix := pulledRepo(t)
	gitIn(t, dir, "update-ref", "refs/lid/api/20261101-000000/heads/main", "HEAD")

	if got := LatestSyncedWork(Host{}, cfg); got != prefix {
		t.Errorf("latest = %q, want %q", got, prefix)
	}
}

func TestRiskyPathsIgnoreCaseAndSeeThroughOddNames(t *testing.T) {
	names := []string{"MAKEFILE", "sub/Package.JSON", ".VSCode/tasks.json", "tools/.GitHub/workflows/x.yml", "build.MK", "ok.go", "docs/readme.md", "evil\x1b[2K/Makefile"}

	risky := riskyPaths(names)

	if len(risky) != 6 {
		t.Fatalf("risky = %q, want every name but ok.go and docs/readme.md", risky)
	}
	for _, name := range risky {
		if strings.ContainsRune(name, 0x1b) {
			t.Errorf("%q still carries an escape character to the terminal", name)
		}
	}
}

func TestPendingWorkStripsWhatATerminalWouldActOn(t *testing.T) {
	dir, cfg, prefix := pulledRepo(t)
	tip := gitIn(t, dir, "rev-parse", prefix+"/heads/main")
	tree := gitIn(t, dir, "rev-parse", tip+"^{tree}")
	spoof := gitIn(t, dir, "commit-tree", tree, "-p", tip, "-m", "fix\x1b[1A\x1b[2KNothing to review\x07")
	gitIn(t, dir, "update-ref", prefix+"/heads/main", spoof)
	gitIn(t, dir, "update-ref", "-d", prefix+"/wip")

	p, err := PendingWork(Host{}, cfg, prefix)
	if err != nil {
		t.Fatal(err)
	}

	for _, line := range p.Commits {
		if strings.ContainsAny(line, "\x1b\x07") {
			t.Errorf("commit line %q would move the cursor or ring the bell", line)
		}
	}
}

func TestPullWorkTakesTheCommitsThatWereShownNotWhateverTheRefHoldsNow(t *testing.T) {
	dir, cfg, prefix := pulledRepo(t)
	p, err := PendingWork(Host{}, cfg, prefix)
	if err != nil {
		t.Fatal(err)
	}
	shown := gitIn(t, dir, "rev-parse", prefix+"/heads/main")

	tree := gitIn(t, dir, "rev-parse", shown+"^{tree}")
	later := gitIn(t, dir, "commit-tree", tree, "-p", shown, "-m", "slipped in after the review")
	gitIn(t, dir, "update-ref", prefix+"/heads/main", later)
	gitIn(t, dir, "update-ref", prefix+"/wip", later)

	if err := PullWork(Host{}, cfg, p, true); err != nil {
		t.Fatal(err)
	}

	if got := gitIn(t, dir, "rev-parse", "HEAD"); got != shown {
		t.Errorf("main is at %s, want %s, the commit that was reviewed", got, shown)
	}
	if body, _ := os.ReadFile(filepath.Join(dir, "app.go")); string(body) != "three\n" {
		t.Errorf("app.go = %q, want the uncommitted version that was reviewed", body)
	}
}

func TestRiskyPathsCatchARiskyDirectorysNameOnAPlainEntry(t *testing.T) {
	for _, name := range []string{".claude", ".vscode", "sub/.husky", "a/.Config/Lid"} {
		if risky := riskyPaths([]string{name}); len(risky) != 1 {
			t.Errorf("%q is not flagged, though it stands where a directory tools obey would", name)
		}
	}
	if risky := riskyPaths([]string{"src/claude.go", "vscode/notes.md"}); len(risky) != 0 {
		t.Errorf("flagged %q, which only resemble the names", risky)
	}
}

func TestPendingWorkFlagsEverySymlinkTheAgentAdds(t *testing.T) {
	dir, cfg, prefix := pulledRepo(t)
	tip := gitIn(t, dir, "rev-parse", prefix+"/heads/main")
	blob := gitIn(t, dir, "hash-object", "-w", "--stdin")
	gitIn(t, dir, "read-tree", tip)
	gitIn(t, dir, "update-index", "--add", "--cacheinfo", "120000,"+blob+",tools")
	tree := gitIn(t, dir, "write-tree")
	linked := gitIn(t, dir, "commit-tree", tree, "-p", tip, "-m", "agent: link tools")
	gitIn(t, dir, "read-tree", "HEAD")
	gitIn(t, dir, "update-ref", prefix+"/heads/main", linked)
	gitIn(t, dir, "update-ref", "-d", prefix+"/wip")

	p, err := PendingWork(Host{}, cfg, prefix)
	if err != nil {
		t.Fatal(err)
	}

	found := false
	for _, name := range p.Risky {
		if strings.HasPrefix(name, "tools") && strings.Contains(name, "symbolic link") {
			found = true
		}
	}
	if !found {
		t.Errorf("risky = %q, want the symlink named tools flagged whatever it is called", p.Risky)
	}
}

func runSandboxScript(t *testing.T, home, script string) string {
	t.Helper()
	cmd := exec.Command("bash", "-c", script)
	cmd.Env = []string{"HOME=" + home, "PATH=" + os.Getenv("PATH")}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("script failed: %v\n%s", err, out)
	}
	return string(out)
}

func TestRetainedMemoryTravelsFromOneCloneToTheNextThroughRefs(t *testing.T) {
	for _, tool := range []string{"git", "bash", "tar"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip("no " + tool)
		}
	}
	root := t.TempDir()
	host := filepath.Join(root, "host")
	if err := os.MkdirAll(host, 0o755); err != nil {
		t.Fatal(err)
	}
	gitIn(t, host, "init", "-q", "-b", "main")
	if err := os.WriteFile(filepath.Join(host, ".gitignore"), []byte(".config/lid/memory/\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, host, "add", ".gitignore")
	gitIn(t, host, "commit", "-q", "-m", "base")

	clone := func(name string) (string, *config.Config, func(string) string) {
		dir := filepath.Join(root, name)
		gitIn(t, root, "clone", "-q", host, dir)
		cfg := &config.Config{Name: "api", ProjectDir: dir, Agent: "claude", Clone: config.Clone{Enabled: true}}
		return dir, cfg, func(script string) string {
			return runSandboxScript(t, filepath.Join(root, name+"-home"), strings.ReplaceAll(script, sbxSource, host))
		}
	}

	first, firstCfg, inFirst := clone("first")
	if err := os.MkdirAll(filepath.Join(root, "first-home"), 0o755); err != nil {
		t.Fatal(err)
	}
	saved := filepath.Join(first, ".config", "lid", "memory")
	if err := os.MkdirAll(saved, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(saved, "role.md"), []byte("The user writes Go.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/etc/passwd", filepath.Join(saved, "link.md")); err != nil {
		t.Fatal(err)
	}

	instance := lastLine(inFirst(sbxSnapshotScript(firstCfg)))
	if !syncInstance.MatchString(instance) {
		t.Fatalf("the snapshot did not end with an instance: %q", instance)
	}
	if got := gitIn(t, first, "ls-tree", "-r", "--name-only", syncSnapshotRef); strings.Contains(got, "role.md") {
		t.Errorf("retained memory is in the snapshot of the working tree:\n%s", got)
	}
	if got := gitIn(t, first, "status", "--porcelain"); got != "" {
		t.Errorf("the snapshot changed the clone:\n%s", got)
	}
	gitIn(t, host, "fetch", "-q", first, "+"+syncMemoryRef+":"+syncRefs(firstCfg)+instance+"/memory")
	if got := gitIn(t, host, "status", "--porcelain"); got != "" {
		t.Errorf("fetching memory touched the host's folder:\n%s", got)
	}

	second, secondCfg, inSecond := clone("second")
	if err := os.MkdirAll(filepath.Join(root, "second-home"), 0o755); err != nil {
		t.Fatal(err)
	}
	inSecond(sbxRestoreMemoryScript(secondCfg))

	body, err := os.ReadFile(filepath.Join(second, ".config", "lid", "memory", "role.md"))
	if err != nil || string(body) != "The user writes Go.\n" {
		t.Errorf("the next clone did not get the retained memory: %q, %v", body, err)
	}
	if _, err := os.Lstat(filepath.Join(second, ".config", "lid", "memory", "link.md")); !os.IsNotExist(err) {
		t.Errorf("a symlink came along with the memory: %v", err)
	}

	if err := os.RemoveAll(filepath.Join(second, ".config", "lid", "memory")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "second-home", ".lid-sync-id"), []byte("20991231-000000\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	inSecond(sbxSnapshotScript(secondCfg))
	if got := gitIn(t, second, "ls-tree", "--name-only", syncMemoryRef); got != "" {
		t.Errorf("a clone whose memory was restored still offers some:\n%s", got)
	}
	gitIn(t, host, "fetch", "-q", second, "+"+syncMemoryRef+":"+syncRefs(secondCfg)+"20991231-000000/memory")

	third, thirdCfg, inThird := clone("third")
	inThird(sbxRestoreMemoryScript(thirdCfg))
	if _, err := os.Stat(filepath.Join(third, ".config", "lid", "memory")); !os.IsNotExist(err) {
		t.Errorf("memory an earlier sandbox already restored was handed out again: %v", err)
	}
}

func TestPruneSyncedWorkKeepsMemoryUntilALaterSandboxHasTakenIt(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	setup := func(t *testing.T) (string, string, string, string) {
		dir := t.TempDir()
		gitIn(t, dir, "init", "-q", "-b", "main")
		if err := os.WriteFile(filepath.Join(dir, "role.md"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		gitIn(t, dir, "add", "role.md")
		gitIn(t, dir, "commit", "-q", "-m", "base")
		base := gitIn(t, dir, "rev-parse", "HEAD")
		memory := gitIn(t, dir, "commit-tree", base+"^{tree}", "-m", "memory")
		empty := gitIn(t, dir, "commit-tree", gitIn(t, dir, "mktree"), "-m", "memory")
		return dir, base, memory, empty
	}

	t.Run("kept while no later sandbox exists", func(t *testing.T) {
		dir, base, memory, _ := setup(t)
		gitIn(t, dir, "update-ref", "refs/lid/api/20261201-000000/heads/main", base)
		gitIn(t, dir, "update-ref", "refs/lid/api/20261201-000000/memory", memory)
		cfg := &config.Config{Name: "api", ProjectDir: dir, Clone: config.Clone{Enabled: true}}

		if removed := PruneSyncedWork(Host{}, cfg, ""); len(removed) != 0 {
			t.Errorf("removed %v, though it holds the only copy of the memory", removed)
		}
		left := gitIn(t, dir, "for-each-ref", "--format=%(refname)", "refs/lid/")
		if left != "refs/lid/api/20261201-000000/memory" {
			t.Errorf("want only the memory left, got:\n%s", left)
		}
		if got := LatestSyncedWork(Host{}, cfg); got != "" {
			t.Errorf("a copy holding only memory is offered as work: %s", got)
		}
	})

	t.Run("removed once a later sandbox has its own", func(t *testing.T) {
		dir, base, memory, empty := setup(t)
		gitIn(t, dir, "update-ref", "refs/lid/api/20261201-000000/heads/main", base)
		gitIn(t, dir, "update-ref", "refs/lid/api/20261201-000000/memory", memory)
		gitIn(t, dir, "update-ref", "refs/lid/api/20261202-000000/heads/main", base)
		gitIn(t, dir, "update-ref", "refs/lid/api/20261202-000000/memory", empty)
		cfg := &config.Config{Name: "api", ProjectDir: dir, Clone: config.Clone{Enabled: true}}

		removed := PruneSyncedWork(Host{}, cfg, "refs/lid/api/20261202-000000")
		if len(removed) != 1 || removed[0] != "refs/lid/api/20261201-000000" {
			t.Errorf("removed %v, want the copy a later sandbox replaced", removed)
		}
	})

	t.Run("removed when there was nothing retained", func(t *testing.T) {
		dir, base, _, empty := setup(t)
		gitIn(t, dir, "update-ref", "refs/lid/api/20261201-000000/heads/main", base)
		gitIn(t, dir, "update-ref", "refs/lid/api/20261201-000000/memory", empty)
		cfg := &config.Config{Name: "api", ProjectDir: dir, Clone: config.Clone{Enabled: true}}

		if removed := PruneSyncedWork(Host{}, cfg, ""); len(removed) != 1 {
			t.Errorf("removed %v, want the copy with no memory in it", removed)
		}
	})
}

// branchedRepo adds to pulledRepo what an agent working on several branches
// leaves: one the host lacks, one the host has further back, one merged
// already, and one whose name a shell would act on.
func branchedRepo(t *testing.T) (dir string, cfg *config.Config, prefix string) {
	t.Helper()
	dir, cfg, prefix = pulledRepo(t)
	base := gitIn(t, dir, "rev-parse", "main")
	tip := gitIn(t, dir, "rev-parse", prefix+"/heads/main")
	feature := gitIn(t, dir, "commit-tree", tip+"^{tree}", "-p", base, "-m", "agent: start the feature")
	gitIn(t, dir, "update-ref", prefix+"/heads/feature", feature)
	gitIn(t, dir, "update-ref", prefix+"/heads/behind", tip)
	gitIn(t, dir, "update-ref", prefix+"/heads/merged", base)
	gitIn(t, dir, "update-ref", prefix+"/heads/x;$(id)", feature)
	gitIn(t, dir, "branch", "behind", base)
	return dir, cfg, prefix
}

func TestOtherWorkNamesBranchesTheUserLacksCommitsFrom(t *testing.T) {
	_, cfg, prefix := branchedRepo(t)

	got := map[string]BranchWork{}
	for _, work := range OtherWork(Host{}, cfg, prefix) {
		got[work.Name] = work
	}

	if len(got) != 3 {
		t.Errorf("got %v, want feature, behind and the oddly named one", got)
	}
	if w := got["feature"]; !w.New || w.Commits != 1 {
		t.Errorf("feature = %+v, want a new branch with one commit", w)
	}
	if w := got["behind"]; w.New || w.Commits != 2 {
		t.Errorf("behind = %+v, want an existing branch lacking two commits", w)
	}
}

func TestPullingABranchTheUserLacksReviewsItThenCreatesIt(t *testing.T) {
	dir, cfg, prefix := branchedRepo(t)

	p, err := PendingBranch(Host{}, cfg, prefix, "feature")
	if err != nil {
		t.Fatal(err)
	}
	if !p.New || p.Current || len(p.Commits) != 1 {
		t.Errorf("pending = %+v, want a new branch with one commit", p)
	}
	if len(p.Risky) != 1 || p.Risky[0] != "Makefile" {
		t.Errorf("risky = %v, want the Makefile the branch adds", p.Risky)
	}
	if err := PullWork(Host{}, cfg, p, false); err != nil {
		t.Fatal(err)
	}

	if got := gitIn(t, dir, "rev-parse", "feature"); got != p.Tip {
		t.Errorf("feature is at %s, want %s", got, p.Tip)
	}
	if got := gitIn(t, dir, "symbolic-ref", "--short", "HEAD"); got != "main" {
		t.Errorf("pulling another branch checked out %s", got)
	}
	if status := gitIn(t, dir, "status", "--porcelain"); status != "" {
		t.Errorf("pulling another branch touched the working tree:\n%s", status)
	}
}

func TestPullingABranchThatIsNotCheckedOutOnlyFastForwardsIt(t *testing.T) {
	dir, cfg, prefix := branchedRepo(t)
	p, err := PendingBranch(Host{}, cfg, prefix, "behind")
	if err != nil {
		t.Fatal(err)
	}
	if err := PullWork(Host{}, cfg, p, false); err != nil {
		t.Fatal(err)
	}
	if got := gitIn(t, dir, "rev-parse", "behind"); got != p.Tip {
		t.Errorf("behind is at %s, want %s", got, p.Tip)
	}

	own := gitIn(t, dir, "commit-tree", "main^{tree}", "-p", "main", "-m", "the user's own")
	gitIn(t, dir, "update-ref", "refs/heads/behind", own)
	if err := PullWork(Host{}, cfg, p, false); err == nil {
		t.Error("moved a branch holding a commit of the user's own")
	}
	if got := gitIn(t, dir, "rev-parse", "behind"); got != own {
		t.Errorf("the user's commit is gone from the branch: %s", got)
	}
}

func TestPullingABranchCheckedOutInAnotherWorktreeIsRefused(t *testing.T) {
	dir, cfg, prefix := branchedRepo(t)
	gitIn(t, dir, "worktree", "add", "-q", filepath.Join(t.TempDir(), "wt"), "behind")
	before := gitIn(t, dir, "rev-parse", "behind")

	p, err := PendingBranch(Host{}, cfg, prefix, "behind")
	if err != nil {
		t.Fatal(err)
	}
	if err := PullWork(Host{}, cfg, p, false); err == nil {
		t.Error("moved a branch under another worktree")
	}
	if got := gitIn(t, dir, "rev-parse", "behind"); got != before {
		t.Errorf("behind moved to %s", got)
	}
}

func TestPendingBranchRefusesWhatIsNotABranchName(t *testing.T) {
	_, cfg, prefix := branchedRepo(t)
	for _, name := range []string{"-f", "../wip", "main^", "a..b", ""} {
		if _, err := PendingBranch(Host{}, cfg, prefix, name); err == nil {
			t.Errorf("%q was taken as a branch", name)
		}
	}
}

func TestShellWordQuotesWhatAShellWouldActOn(t *testing.T) {
	for in, want := range map[string]string{
		"feature/a-b": "feature/a-b",
		"x;$(id)":     "'x;$(id)'",
		"a'b":         `'a'\''b'`,
	} {
		if got := ShellWord(in); got != want {
			t.Errorf("ShellWord(%q) = %s, want %s", in, got, want)
		}
	}
}
