package template

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestRenderInstallsLidsPluginAndTheMemoryHelperForClaude(t *testing.T) {
	out := render(t, "name: lid\n")

	for _, want := range []string{
		"COPY lid-memory.sh " + MemoryScriptPath,
		"RUN chmod +x " + MemoryScriptPath,
		"COPY --chown=agent lid-plugin " + LidPluginRoot,
		"RUN claude plugin marketplace add " + LidPluginRoot + " && claude plugin install " + LidPlugin,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("Dockerfile is missing %q:\n%s", want, out)
		}
	}
}

func TestRenderLeavesLidsPluginOutForOtherAgents(t *testing.T) {
	out := render(t, "name: lid\nagent: codex\n")

	if strings.Contains(out, "lid-memory") || strings.Contains(out, LidPluginRoot) {
		t.Errorf("an agent that is not Claude got lid's Claude plugin:\n%s", out)
	}
}

func TestWriteDockerfilePutsTheWholePluginInTheKitDir(t *testing.T) {
	cfg := cfgFor(t, "name: lid\n")

	kit, err := WriteDockerfile(cfg)
	if err != nil {
		t.Fatalf("WriteDockerfile: %v", err)
	}

	for _, rel := range []string{
		"lid-plugin/.claude-plugin/marketplace.json",
		"lid-plugin/lid/.claude-plugin/plugin.json",
		"lid-plugin/lid/hooks/hooks.json",
		"lid-plugin/lid/skills/memory-retain/SKILL.md",
		"lid-plugin/lid/skills/memory-restore/SKILL.md",
	} {
		if _, err := os.Stat(filepath.Join(kit, rel)); err != nil {
			t.Errorf("%s is not in the build directory: %v", rel, err)
		}
	}
	info, err := os.Stat(filepath.Join(kit, "lid-memory.sh"))
	if err != nil {
		t.Fatalf("lid-memory.sh is not in the build directory: %v", err)
	}
	if info.Mode().Perm()&0o111 == 0 {
		t.Errorf("lid-memory.sh is not executable: %v", info.Mode())
	}
}

func TestLidsPluginIsTheOneTheDockerfileInstalls(t *testing.T) {
	var market struct {
		Name    string `json:"name"`
		Plugins []struct {
			Name   string `json:"name"`
			Source string `json:"source"`
		} `json:"plugins"`
	}
	readJSON(t, "lidplugin/.claude-plugin/marketplace.json", &market)
	var plugin struct {
		Name string `json:"name"`
	}
	readJSON(t, "lidplugin/lid/.claude-plugin/plugin.json", &plugin)
	var hooks struct {
		Hooks map[string]any `json:"hooks"`
	}
	readJSON(t, "lidplugin/lid/hooks/hooks.json", &hooks)

	if got := plugin.Name + "@" + market.Name; got != LidPlugin {
		t.Errorf("the plugin is %s, but the Dockerfile installs %s", got, LidPlugin)
	}
	if len(market.Plugins) != 1 || market.Plugins[0].Name != plugin.Name || market.Plugins[0].Source != "./lid" {
		t.Errorf("the marketplace does not point at the plugin: %+v", market.Plugins)
	}
	if _, ok := hooks.Hooks["SessionStart"]; !ok {
		t.Errorf("the plugin has no SessionStart hook: %+v", hooks)
	}
}

func readJSON(t *testing.T, path string, into any) {
	t.Helper()
	body, err := lidPluginFS.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(body, into); err != nil {
		t.Fatalf("%s is not valid JSON: %v", path, err)
	}
}

type memoryEnv struct {
	t       *testing.T
	script  string
	home    string
	project string
	memory  string
}

func newMemoryEnv(t *testing.T) *memoryEnv {
	t.Helper()
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash is not installed")
	}
	root := t.TempDir()
	e := &memoryEnv{
		t:       t,
		script:  filepath.Join(root, "lid-memory"),
		home:    filepath.Join(root, "home"),
		project: filepath.Join(root, "project"),
	}
	e.memory = filepath.Join(e.home, ".claude", "projects", strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			return r
		}
		return '-'
	}, e.project), "memory")
	if err := os.WriteFile(e.script, []byte(memoryScript), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{e.memory, e.project} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return e
}

func (e *memoryEnv) run(args ...string) (string, int) {
	e.t.Helper()
	cmd := exec.Command("bash", append([]string{e.script}, args...)...)
	cmd.Dir = e.project
	cmd.Env = []string{"HOME=" + e.home, "PATH=" + os.Getenv("PATH"), "LID_PROJECT_DIR=" + e.project}
	out, err := cmd.CombinedOutput()
	if exit, ok := err.(*exec.ExitError); ok {
		return string(out), exit.ExitCode()
	}
	if err != nil {
		e.t.Fatalf("lid-memory %v: %v", args, err)
	}
	return string(out), 0
}

func (e *memoryEnv) write(dir, name, body string) {
	e.t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
		e.t.Fatal(err)
	}
}

func (e *memoryEnv) saved() string {
	return filepath.Join(e.project, ".config", "lid", "memory")
}

func TestMemoryRetainedThenRestoredIsMovedBack(t *testing.T) {
	e := newMemoryEnv(t)
	e.write(e.memory, "MEMORY.md", "- [Role](role.md) — a Go developer\n")
	e.write(e.memory, "role.md", "The user writes Go.\n")

	if out, code := e.run("retain"); code != 0 {
		t.Fatalf("retain exited %d:\n%s", code, out)
	}
	if err := os.RemoveAll(filepath.Join(e.home, ".claude")); err != nil {
		t.Fatal(err)
	}
	out, _ := e.run("hook")
	if !strings.Contains(out, `"additionalContext"`) || !strings.Contains(out, "lid:memory-restore") {
		t.Errorf("the hook does not tell the agent about the retained memory:\n%s", out)
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(out), &parsed); err != nil {
		t.Errorf("the hook printed invalid JSON: %v\n%s", err, out)
	}

	if out, code := e.run("restore"); code != 0 {
		t.Fatalf("restore exited %d:\n%s", code, out)
	}
	body, err := os.ReadFile(filepath.Join(e.memory, "role.md"))
	if err != nil || string(body) != "The user writes Go.\n" {
		t.Errorf("role.md did not come back: %q, %v", body, err)
	}
	if _, err := os.Stat(e.saved()); !os.IsNotExist(err) {
		t.Errorf("restore copied instead of moving: %s is still there", e.saved())
	}
	if out, _ := e.run("hook"); out != "" {
		t.Errorf("the hook still speaks after a restore:\n%s", out)
	}
}

func TestMemoryRetainRefusesWhatLooksLikeASecret(t *testing.T) {
	e := newMemoryEnv(t)
	e.write(e.memory, "MEMORY.md", "- [Token](token.md)\n")
	e.write(e.memory, "token.md", "deploy with ghp_abcdefghijklmnopqrstuvwxyz0123456789\n")

	out, code := e.run("retain")

	if code != 4 {
		t.Errorf("retain exited %d, want 4:\n%s", code, out)
	}
	if strings.Contains(out, "ghp_") {
		t.Errorf("the refusal repeats the secret:\n%s", out)
	}
	if !strings.Contains(out, "token.md:1") {
		t.Errorf("the refusal does not say where the secret is:\n%s", out)
	}
	if _, err := os.Stat(e.saved()); !os.IsNotExist(err) {
		t.Errorf("a refused retain still wrote %s", e.saved())
	}
}

func TestMemoryRestoreMovesNothingWhenAFileConflicts(t *testing.T) {
	e := newMemoryEnv(t)
	e.write(e.memory, "MEMORY.md", "old index\n")
	e.write(e.memory, "role.md", "old\n")
	if out, code := e.run("retain"); code != 0 {
		t.Fatalf("retain exited %d:\n%s", code, out)
	}
	e.write(e.memory, "MEMORY.md", "new index\n")
	if err := os.Remove(filepath.Join(e.memory, "role.md")); err != nil {
		t.Fatal(err)
	}

	out, code := e.run("restore")

	if code != 3 || !strings.Contains(out, "MEMORY.md") {
		t.Errorf("restore exited %d, want 3 naming MEMORY.md:\n%s", code, out)
	}
	if _, err := os.Stat(filepath.Join(e.memory, "role.md")); !os.IsNotExist(err) {
		t.Errorf("a refused restore still moved role.md")
	}
}

func TestMemoryRetainWillNotOverwriteMemoryThatWasNeverRestored(t *testing.T) {
	e := newMemoryEnv(t)
	e.write(e.memory, "old.md", "from the last sandbox\n")
	if out, code := e.run("retain"); code != 0 {
		t.Fatalf("retain exited %d:\n%s", code, out)
	}
	if err := os.Remove(filepath.Join(e.memory, "old.md")); err != nil {
		t.Fatal(err)
	}
	e.write(e.memory, "new.md", "from this one\n")

	if out, code := e.run("retain"); code != 3 {
		t.Errorf("retain exited %d, want 3:\n%s", code, out)
	}
	if out, code := e.run("retain", "--replace"); code != 0 {
		t.Errorf("retain --replace exited %d:\n%s", code, out)
	}
	if _, err := os.Stat(filepath.Join(e.saved(), "old.md")); !os.IsNotExist(err) {
		t.Errorf("--replace kept the memory it was told to discard")
	}
}

func TestMemoryRetainIgnoresItsFolderInAGitRepo(t *testing.T) {
	e := newMemoryEnv(t)
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	if out, err := exec.Command("git", "-C", e.project, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	e.write(e.memory, "MEMORY.md", "index\n")

	if out, code := e.run("retain"); code != 0 {
		t.Fatalf("retain exited %d:\n%s", code, out)
	}

	check := exec.Command("git", "-C", e.project, "check-ignore", "-q", ".config/lid/memory/MEMORY.md")
	if err := check.Run(); err != nil {
		t.Errorf("retained memory is not gitignored: %v", err)
	}
}
