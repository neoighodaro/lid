package backend

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestTheMemoryCheckListsOnlyWhatNoRetainedCopyMatches(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash is not installed")
	}
	cfg := sbxCfg(t, "name: api\n")
	home := t.TempDir()
	live := filepath.Join(home, strings.TrimPrefix(claudeMemoryDir(cfg.ProjectDir), "$HOME/"))
	saved := filepath.Join(cfg.ProjectDir, ".config", "lid", "memory")
	for name, dir := range map[string]string{"kept.md": live, "changed.md": live, "new.md": live} {
		writeTestFile(t, filepath.Join(dir, name), name+"\n")
	}
	writeTestFile(t, filepath.Join(saved, "kept.md"), "kept.md\n")
	writeTestFile(t, filepath.Join(saved, "changed.md"), "older\n")

	cmd := exec.Command("bash", "-c", sbxUnretainedMemoryScript(cfg))
	cmd.Env = []string{"HOME=" + home, "PATH=" + os.Getenv("PATH")}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("the check failed: %v\n%s", err, out)
	}

	if got := strings.Fields(string(out)); strings.Join(got, " ") != "changed.md new.md" {
		t.Errorf("unretained = %v, want [changed.md new.md]", got)
	}
}

func TestTheMemoryCheckAlsoLooksWhereTheWorkspaceIs(t *testing.T) {
	cfg := sbxCfg(t, "name: api\nworkspace: /work/api\n")

	script := sbxUnretainedMemoryScript(cfg)

	for _, want := range []string{claudeMemoryDir(cfg.ProjectDir), "-work-api/memory"} {
		if !strings.Contains(script, want) {
			t.Errorf("the check never looks in %s:\n%s", want, script)
		}
	}
}

func TestTheMemoryCheckSkipsASandboxThatIsNotThere(t *testing.T) {
	cfg := sbxCfg(t, "name: api\n")
	h := &fakeHost{}

	files, err := sbx{}.UnretainedMemory(h.host(), cfg)

	if err != nil || files != nil {
		t.Errorf("got %v, %v for a sandbox that does not exist", files, err)
	}
	if h.ran("bash", ".claude/projects") {
		t.Errorf("looked inside a sandbox that is not there: %v", h.calls)
	}
}

func writeTestFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}
