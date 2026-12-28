package backend

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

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
