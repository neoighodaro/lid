//go:build !windows

package backend

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/neoighodaro/lid/internal/config"
)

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
