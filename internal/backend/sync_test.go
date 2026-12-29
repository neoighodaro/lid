package backend

import (
	"errors"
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
		cfg := &config.Config{Name: "api", ProjectDir: "/p", Clone: true}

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
	cfg := &config.Config{Name: "api", ProjectDir: "/p", Clone: true}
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

	cfg := &config.Config{Name: "api", ProjectDir: dir, Clone: true}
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
