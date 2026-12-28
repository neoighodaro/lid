package template

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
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
	if runtime.GOOS != "windows" && info.Mode().Perm()&0o111 == 0 {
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
