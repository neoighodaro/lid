//go:build !windows

package backend

import (
	"encoding/json"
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

// TestSettingsAreWrittenByAScriptARealShellAccepts runs the generated script
// against a real bash so the heredoc quoting is proven rather than assumed:
// settings are data, and a $ in one of them must reach the file intact.
func TestSettingsAreWrittenByAScriptARealShellAccepts(t *testing.T) {
	cfg := sbxCfg(t, "name: api\nclaude:\n  settings:\n    model: claude-opus-5\n    env:\n      TOKEN: \"$KEEP_ME\"\n")
	body, changed, err := applySettings(`{"statusLine": {"command": "node dashboard"}}`, claudeSettings(cfg))
	if err != nil || !changed {
		t.Fatalf("applySettings: err=%v changed=%v", err, changed)
	}

	argv := sbxWriteHomeFileArgv(cfg, claudeSettingsFile, body)
	home := t.TempDir()
	cmd := exec.Command("bash", "-c", argv[len(argv)-1])
	cmd.Env = append(os.Environ(), "HOME="+home)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("the write script failed: %v\n%s", err, out)
	}

	written := map[string]any{}
	data, err := os.ReadFile(filepath.Join(home, ".claude", "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &written); err != nil {
		t.Fatalf("the shell wrote something that is not JSON: %v\n%s", err, data)
	}
	env, _ := written["env"].(map[string]any)
	if env["TOKEN"] != "$KEEP_ME" {
		t.Errorf("env = %v, want the shell to leave the value alone", env)
	}
	if _, ok := written["statusLine"]; !ok {
		t.Errorf("the sandbox's own settings did not survive the write:\n%s", data)
	}
	if _, err := os.Stat(filepath.Join(home, ".claude", "settings.json.lid")); err == nil {
		t.Error("the half-written file was left behind in ~/.claude")
	}
}

// Memory is prose the user wrote, so backticks, $ and quotes in it must reach
// the file as typed rather than being run by the shell that writes it.
func TestMemoryIsWrittenByAScriptARealShellAccepts(t *testing.T) {
	cfg := sbxCfg(t, "name: api\n")
	memory := "Run `date` never. Keep $HOME alone. \"Quote\" freely."

	argv := sbxWriteHomeFileArgv(cfg, claudeMemoryFile, memory)
	home := t.TempDir()
	cmd := exec.Command("bash", "-c", argv[len(argv)-1])
	cmd.Env = append(os.Environ(), "HOME="+home)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("the write script failed: %v\n%s", err, out)
	}

	data, err := os.ReadFile(filepath.Join(home, ".claude", "CLAUDE.md"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(data)) != memory {
		t.Errorf("memory = %q, want %q", data, memory)
	}
}

func TestTheDashboardShimScriptIsWhatARealShellAccepts(t *testing.T) {
	cfg := sbxCfg(t, "name: api\n")
	home := t.TempDir()

	cache := filepath.Join(home, ".claude", "plugins", "cache", "claude-dashboard", "claude-dashboard")
	for _, version := range []string{"1.9.0", "1.32.0"} {
		hooks := filepath.Join(cache, version, "hooks")
		if err := os.MkdirAll(hooks, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(hooks, "ensure-statusline.mjs"), []byte("//"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// Stub node so the script's plumbing is what is under test, not the plugin.
	bin := t.TempDir()
	stub := "#!/bin/sh\nprintf '%s\\n%s\\n%s\\n' \"$CLAUDE_PLUGIN_ROOT\" \"$CLAUDE_PLUGIN_DATA\" \"$1\" > " + filepath.Join(bin, "ran") + "\n"
	if err := os.WriteFile(filepath.Join(bin, "node"), []byte(stub), 0o755); err != nil {
		t.Fatal(err)
	}

	argv := sbxDashboardShimArgv(cfg, "claude-dashboard")
	cmd := exec.Command("bash", "-c", argv[len(argv)-1])
	cmd.Env = append(os.Environ(), "HOME="+home, "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("the shim script failed: %v\n%s", err, out)
	}

	data, err := os.ReadFile(filepath.Join(bin, "ran"))
	if err != nil {
		t.Fatalf("the hook never ran: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	// sort -V, not sort: 1.32.0 is newer than 1.9.0 but sorts before it.
	if want := filepath.Join(cache, "1.32.0"); lines[0] != want {
		t.Errorf("CLAUDE_PLUGIN_ROOT = %q, want %q", lines[0], want)
	}
	if want := filepath.Join(home, ".claude", "plugins", "data", "claude-dashboard-claude-dashboard"); lines[1] != want {
		t.Errorf("CLAUDE_PLUGIN_DATA = %q, want %q", lines[1], want)
	}
	if !strings.HasSuffix(lines[2], filepath.Join("1.32.0", "hooks", "ensure-statusline.mjs")) {
		t.Errorf("hook = %q, want the newest version's hook", lines[2])
	}
}

func TestTheDashboardShimScriptIsQuietWhenThePluginIsMissing(t *testing.T) {
	cfg := sbxCfg(t, "name: api\n")

	argv := sbxDashboardShimArgv(cfg, "claude-dashboard")
	cmd := exec.Command("bash", "-c", argv[len(argv)-1])
	cmd.Env = append(os.Environ(), "HOME="+t.TempDir())
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("an empty sandbox aborted provisioning: %v\n%s", err, out)
	}
	if len(out) > 0 {
		t.Errorf("output = %q, want nothing; provisioning noise reads as a failure", out)
	}
}

// TestWritingAHomeFileLeavesAnIdenticalReadOnlyOneAlone is the handoff skill sbx
// shares from the host: ~/.claude/skills/handoff points into a read-only mount,
// and when it already holds lid's skill, starting the sandbox must not fail on it.
func TestWritingAHomeFileLeavesAnIdenticalReadOnlyOneAlone(t *testing.T) {
	cfg := sbxCfg(t, "name: api\n")
	home := t.TempDir()
	dir := filepath.Join(home, ".claude", "skills", "handoff")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(handoffSkill), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0o755) })

	run := func(body string) ([]byte, error) {
		argv := sbxWriteHomeFileArgv(cfg, handoffSkillFile, body)
		cmd := exec.Command("bash", "-c", argv[len(argv)-1])
		cmd.Env = append(os.Environ(), "HOME="+home)
		return cmd.CombinedOutput()
	}

	if out, err := run(handoffSkill); err != nil {
		t.Errorf("writing the same skill over a read-only copy failed: %v\n%s", err, out)
	}
	if _, err := run("a different skill"); err == nil {
		t.Error("a different skill reported success without being able to write it")
	}

	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := run("a different skill"); err != nil {
		t.Fatalf("writing a changed skill failed: %v\n%s", err, out)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "SKILL.md")); string(got) != "a different skill\n" {
		t.Errorf("SKILL.md = %q, want the changed skill", got)
	}
}

// sbx now mounts the whole of ~/.claude/skills read-only from the host, so a
// host with no handoff skill leaves nothing there to be a symlink: the probe
// has to recognise the read-only parent as the share.
func TestTheSharedSkillProbeSeesAReadOnlySkillsDirectory(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes through a read-only directory")
	}
	probe := func(home string) string {
		cmd := exec.Command("bash", "-c", sbxHandoffSkillSharedScript())
		cmd.Env = []string{"HOME=" + home, "PATH=" + os.Getenv("PATH")}
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("the probe failed: %v\n%s", err, out)
		}
		return strings.TrimSpace(string(out))
	}

	readOnly := t.TempDir()
	skills := filepath.Join(readOnly, ".claude", "skills")
	if err := os.MkdirAll(skills, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(skills, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(skills, 0o755) })
	if got := probe(readOnly); got != "shared" {
		t.Errorf("a read-only skills directory probed as %q, want shared", got)
	}

	writable := t.TempDir()
	if err := os.MkdirAll(filepath.Join(writable, ".claude", "skills"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := probe(writable); got != "" {
		t.Errorf("a writable skills directory probed as %q, want nothing", got)
	}
	if got := probe(t.TempDir()); got != "" {
		t.Errorf("a home with no skills directory probed as %q, want nothing", got)
	}
}
