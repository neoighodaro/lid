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
	"github.com/neoighodaro/lid/internal/failure"
	"github.com/neoighodaro/lid/internal/template"
)

// sbxFake stands in for a machine with sbx and docker installed, recording
// every command lid would run so the tests never need either binary.
type sbxFake struct {
	missing   bool
	version   string
	sandboxes []string
	hash      string
	mcp       []string
	// secretScopes are the 'sbx secret ls' scope flags that hold a github secret.
	secretScopes []string
	// remoteControl is what 'sbx settings get claude.remoteControl' prints;
	// empty stands for a sbx too old to have the setting.
	remoteControl string
	calls         [][]string
	// script, when set, answers the scripts lid runs in the sandbox; returning
	// handled=false falls through to the default answers.
	script func(script string) (out []byte, err error, handled bool)
}

func (f *sbxFake) host() Host {
	return Host{
		LookPath: func(name string) (string, error) {
			if f.missing {
				return "", errors.New("executable file not found in $PATH")
			}
			return "/usr/local/bin/" + name, nil
		},
		Output: func(argv []string) ([]byte, error) {
			f.calls = append(f.calls, argv)
			if f.script != nil && len(argv) > 1 && argv[1] == "exec" {
				if out, err, handled := f.script(argv[len(argv)-1]); handled {
					return out, err
				}
			}
			if len(argv) > 1 && argv[1] == "exec" && strings.HasPrefix(argv[len(argv)-1], "cat \"$HOME/"+claudeSettingsFile+"\"") {
				return []byte("{}\n"), nil
			}
			if len(argv) == 2 && argv[1] == "version" {
				version := f.version
				if version == "" {
					version = "sbx version v" + sbxMinVersion + " 4bec4a5ce093466e54b034146965b143d065dc09"
				}
				return []byte(version + "\n"), nil
			}
			if len(argv) > 2 && argv[1] == "settings" && argv[2] == "get" {
				if f.remoteControl == "" {
					return []byte("unknown command \"settings\" for \"sbx\"\n"), errors.New("exit status 1")
				}
				return []byte(f.remoteControl + "\n"), nil
			}
			if len(argv) > 2 && argv[1] == "mcp" && (argv[2] == "add" || argv[2] == "rm") {
				return nil, nil
			}
			if len(argv) > 2 && argv[1] == "secret" && argv[2] == "ls" {
				for _, scope := range f.secretScopes {
					if strings.Contains(strings.Join(argv, " "), scope) {
						return []byte("github\n"), nil
					}
				}
				return nil, nil
			}
			if len(argv) > 2 && argv[1] == "mcp" && argv[2] == "ls" {
				return []byte(strings.Join(f.mcp, "\n") + "\n"), nil
			}
			if len(argv) > 2 && argv[1] == "ls" {
				return []byte(strings.Join(f.sandboxes, "\n") + "\n"), nil
			}
			if f.hash == "" {
				return nil, errors.New("exit status 1")
			}
			return []byte(f.hash + "\n"), nil
		},
		Exec: func(argv []string, stdout, stderr io.Writer) error {
			f.calls = append(f.calls, argv)
			return nil
		},
		Stdout: io.Discard,
		Stderr: io.Discard,
	}
}

func (f *sbxFake) lines() string {
	var out []string
	for _, call := range f.calls {
		out = append(out, strings.Join(call, " "))
	}
	return strings.Join(out, "\n")
}

func (f *sbxFake) ran(fragments ...string) bool {
	for _, call := range f.calls {
		line := strings.Join(call, " ")
		matched := true
		for _, fragment := range fragments {
			if !strings.Contains(line, fragment) {
				matched = false
				break
			}
		}
		if matched {
			return true
		}
	}
	return false
}

func sbxCfg(t *testing.T, body string) *config.Config {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "lid.yaml"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(dir, "")
	if err != nil {
		t.Fatalf("Load: %v\nconfig:\n%s", err, body)
	}
	return cfg
}

func TestSbxIsARegisteredBackend(t *testing.T) {
	b := Get(config.BackendSbx)
	if b == nil {
		t.Fatal("no sbx backend is registered, so 'lid start' cannot run the default backend")
	}
	if b.Name() != config.BackendSbx {
		t.Errorf("Name = %q, want %q", b.Name(), config.BackendSbx)
	}
}

func TestSbxNeedsTheSbxCli(t *testing.T) {
	f := &sbxFake{missing: true}

	err := Get(config.BackendSbx).EnsureAvailable(f.host())
	if err == nil {
		t.Fatal("a machine without sbx was accepted")
	}
	if !strings.Contains(err.Error(), "sbx") {
		t.Errorf("error = %q, want it to name sbx", err.Error())
	}
}

func TestSbxRejectsAVersionThatCannotPinAnEmptyMCPSet(t *testing.T) {
	f := &sbxFake{version: "sbx version v0.50.1 ddb0268d7124b9cf98955d0b08ffd71a0dfcebe4"}

	err := Get(config.BackendSbx).EnsureAvailable(f.host())
	if err == nil {
		t.Fatal("sbx 0.50.1 was accepted, but it rejects --static-mcp none")
	}
	if !strings.Contains(err.Error(), "0.50.1") || !strings.Contains(err.Error(), sbxMinVersion) {
		t.Errorf("error = %q, want it to name the found and required versions", err.Error())
	}
}

func TestSbxAcceptsASupportedVersion(t *testing.T) {
	for _, version := range []string{
		"sbx version v" + sbxMinVersion + " 4bec4a5ce093466e54b034146965b143d065dc09",
		"sbx version v0.60.2 1234567",
		"sbx version v1.0.0 abcdef0",
	} {
		f := &sbxFake{version: version}
		if err := Get(config.BackendSbx).EnsureAvailable(f.host()); err != nil {
			t.Errorf("%q rejected: %v", version, err)
		}
	}
}

func TestSbxVersionCheckExplainsUnreadableOutput(t *testing.T) {
	f := &sbxFake{version: "something else entirely"}

	if err := Get(config.BackendSbx).EnsureAvailable(f.host()); err == nil {
		t.Error("unparseable version output accepted")
	}
}

func TestSbxStartAttachesToTheNamedSandbox(t *testing.T) {
	argv, err := Get(config.BackendSbx).StartArgv(sbxCfg(t, "name: api\n"), "", nil)
	if err != nil {
		t.Fatalf("StartArgv: %v", err)
	}
	if strings.Join(argv, " ") != "sbx run --name api" {
		t.Errorf("argv = %v, want sbx run --name api", argv)
	}
}

func TestSbxBuildsTheImageAndCreatesTheSandbox(t *testing.T) {
	f := &sbxFake{}
	cfg := sbxCfg(t, "name: api\n")

	provisioned, err := Get(config.BackendSbx).Provision(f.host(), cfg, Options{})
	if err != nil {
		t.Fatalf("Provision: %v", err)
	}
	if !provisioned.Changed {
		t.Error("Changed = false, want true: the sandbox was created")
	}
	for _, want := range [][]string{
		{"docker build", "api-sandbox"},
		{"docker image save", "api-sandbox"},
		{"sbx template load"},
		{"sbx create", "--template api-sandbox", "--name api", "claude"},
	} {
		if !f.ran(want...) {
			t.Errorf("never ran %v\ncalls: %v", want, f.calls)
		}
	}
}

func TestSbxCreatePassesTheResolvedEnvironment(t *testing.T) {
	f := &sbxFake{}

	if _, err := Get(config.BackendSbx).Provision(f.host(), sbxCfg(t, "name: api\nenv:\n  B: 2\n  A: 1\n"), Options{}); err != nil {
		t.Fatalf("Provision: %v", err)
	}
	if !f.ran("sbx create", "-e A=1 -e B=2") {
		t.Errorf("environment was not passed in sorted order\ncalls: %v", f.calls)
	}
}

func TestSbxCreateMarksTheSandbox(t *testing.T) {
	f := &sbxFake{}

	if _, err := Get(config.BackendSbx).Provision(f.host(), sbxCfg(t, "name: api\n"), Options{}); err != nil {
		t.Fatalf("Provision: %v", err)
	}
	if !f.ran("sbx create", "-e IS_SANDBOX=1") || !f.ran("sbx create", "-e LID_BACKEND=sbx") {
		t.Errorf("the sandbox markers were not passed\ncalls: %v", f.calls)
	}
}

func TestSbxCreateTellsTheSandboxWhereTheProjectIs(t *testing.T) {
	f := &sbxFake{}
	cfg := sbxCfg(t, "name: api\n")

	if _, err := Get(config.BackendSbx).Provision(f.host(), cfg, Options{}); err != nil {
		t.Fatalf("Provision: %v", err)
	}
	if !f.ran("sbx create", "-e LID_PROJECT_DIR="+cfg.ProjectDir) {
		t.Errorf("lid-memory would not know where to retain memory\ncalls: %v", f.calls)
	}
}

func TestSbxCreatePublishesTheConfiguredPorts(t *testing.T) {
	f := &sbxFake{}

	if _, err := Get(config.BackendSbx).Provision(f.host(), sbxCfg(t, "name: api\nports:\n  - 8080:3000\n"), Options{}); err != nil {
		t.Fatalf("Provision: %v", err)
	}
	if !f.ran("sbx create", "-p 8080:3000") {
		t.Errorf("the port was not published\ncalls: %v", f.calls)
	}
}

func TestSbxAllowsTheConfiguredDomains(t *testing.T) {
	f := &sbxFake{}

	if _, err := Get(config.BackendSbx).Provision(f.host(), sbxCfg(t, "name: api\nnetwork:\n  - a.example.com\n  - b.example.com\n"), Options{}); err != nil {
		t.Fatalf("Provision: %v", err)
	}
	if !f.ran("sbx policy allow network", "--sandbox api", "a.example.com,b.example.com") {
		t.Errorf("the network allowlist was never applied\ncalls: %v", f.calls)
	}
}

func TestSbxLeavesASandboxThatMatchesTheConfigAlone(t *testing.T) {
	cfg := sbxCfg(t, "name: api\n")
	hash, err := cfg.FileHash()
	if err != nil {
		t.Fatalf("FileHash: %v", err)
	}
	f := &sbxFake{sandboxes: []string{"api"}, hash: hash}

	provisioned, err := Get(config.BackendSbx).Provision(f.host(), cfg, Options{})
	if err != nil {
		t.Fatalf("Provision: %v", err)
	}
	if provisioned.Changed {
		t.Error("Changed = true, want false: the sandbox already matches the config")
	}
	if f.ran("docker build") || f.ran("sbx create") {
		t.Errorf("an up-to-date sandbox was rebuilt\ncalls: %v", f.calls)
	}
}

func TestSbxKeepsASandboxTheConfigHasMovedOnAndSaysSo(t *testing.T) {
	f := &sbxFake{sandboxes: []string{"api"}, hash: "stale"}

	provisioned, err := Get(config.BackendSbx).Provision(f.host(), sbxCfg(t, "name: api\n"), Options{})
	if err != nil {
		t.Fatalf("Provision: %v", err)
	}
	if f.ran("sbx rm") {
		t.Errorf("a config edit destroyed a sandbox somebody could be working in\ncalls: %v", f.calls)
	}
	if !provisioned.Stale {
		t.Error("Stale = false, so nothing tells the user their edit has not been applied")
	}
}

func TestSbxRebuildReplacesTheSandbox(t *testing.T) {
	f := &sbxFake{sandboxes: []string{"api"}, hash: "stale"}

	if _, err := Get(config.BackendSbx).Provision(f.host(), sbxCfg(t, "name: api\n"), Options{Rebuild: true}); err != nil {
		t.Fatalf("Provision: %v", err)
	}
	if !f.ran("sbx rm", "api") {
		t.Errorf("--rebuild left the old sandbox in place\ncalls: %v", f.calls)
	}
	if !f.ran("sbx create") {
		t.Errorf("no sandbox was created to replace the old one\ncalls: %v", f.calls)
	}
}

func TestSbxRebuildReplacesASandboxThatStillMatchesTheConfig(t *testing.T) {
	cfg := sbxCfg(t, "name: api\n")
	hash, err := cfg.FileHash()
	if err != nil {
		t.Fatalf("FileHash: %v", err)
	}
	f := &sbxFake{sandboxes: []string{"api"}, hash: hash}

	if _, err := Get(config.BackendSbx).Provision(f.host(), cfg, Options{Rebuild: true}); err != nil {
		t.Fatalf("Provision: %v", err)
	}
	if !f.ran("sbx rm", "api") {
		t.Errorf("--rebuild is how a user rebuilds a sandbox the config still matches\ncalls: %v", f.calls)
	}
}

func TestSbxSaysNothingIsStaleWhenTheSandboxMatches(t *testing.T) {
	cfg := sbxCfg(t, "name: api\n")
	hash, err := cfg.FileHash()
	if err != nil {
		t.Fatalf("FileHash: %v", err)
	}
	f := &sbxFake{sandboxes: []string{"api"}, hash: hash}

	provisioned, err := Get(config.BackendSbx).Provision(f.host(), cfg, Options{})
	if err != nil {
		t.Fatalf("Provision: %v", err)
	}
	if provisioned.Stale {
		t.Error("Stale = true for a sandbox built from this very config")
	}
}

func TestSbxSaysNothingIsStaleWhenTheSandboxHasNoRecordedHash(t *testing.T) {
	f := &sbxFake{sandboxes: []string{"api"}}

	provisioned, err := Get(config.BackendSbx).Provision(f.host(), sbxCfg(t, "name: api\n"), Options{})
	if err != nil {
		t.Fatalf("Provision: %v", err)
	}
	if provisioned.Stale {
		t.Error("a sandbox lid cannot ask about was reported as drifted")
	}
}

func TestSbxUsesAConfiguredTemplateWithoutBuilding(t *testing.T) {
	f := &sbxFake{}

	if _, err := Get(config.BackendSbx).Provision(f.host(), sbxCfg(t, "name: api\ntemplate: my-image:1\n"), Options{}); err != nil {
		t.Fatalf("Provision: %v", err)
	}
	if f.ran("docker build") {
		t.Errorf("lid built an image over a template the user supplied\ncalls: %v", f.calls)
	}
	if !f.ran("sbx create", "--template my-image:1") {
		t.Errorf("the configured template was not used\ncalls: %v", f.calls)
	}
}

func TestSbxRunsOnCreateScriptsInTheNewSandbox(t *testing.T) {
	f := &sbxFake{}

	if _, err := Get(config.BackendSbx).Provision(f.host(), sbxCfg(t, "name: api\nscripts:\n  on_create:\n    - composer install\n"), Options{}); err != nil {
		t.Fatalf("Provision: %v", err)
	}
	if !f.ran("sbx exec", "composer install") {
		t.Errorf("the on_create script never ran\ncalls: %v", f.calls)
	}
}

func TestSbxDoesNotWarnAboutClaudeSettingsItNowApplies(t *testing.T) {
	warnings, err := Get(config.BackendSbx).Validate(sbxCfg(t, "name: api\nclaude:\n  settings:\n    model: claude-opus-5\n"))
	if err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if len(warnings) != 0 {
		t.Errorf("warnings = %v, want none: claude.settings reaches the sandbox now", warnings)
	}
}

func TestSbxDoesNotWarnAboutAThemeItNowInstalls(t *testing.T) {
	cfg := sbxCfg(t, "name: api\nclaude:\n  theme: dark\n")
	warnings, err := Get(config.BackendSbx).Validate(cfg)
	if err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if len(warnings) != 0 {
		t.Errorf("warnings = %v, want none: claude.theme reaches the sandbox now", warnings)
	}
}

// A built-in theme is a name Claude Code already knows, so it belongs in
// settings.json and nothing needs to be written into the sandbox's home.
func TestABuiltInThemeIsNamedInTheSettingsAndNotInstalled(t *testing.T) {
	cfg := sbxCfg(t, "name: api\nclaude:\n  theme: light-daltonized\n")

	settings := claudeSettings(cfg)
	if settings["theme"] != "light-daltonized" || settings["themeId"] != "light-daltonized" {
		t.Errorf("settings = %v, want theme and themeId set to light-daltonized", settings)
	}

	body, err := claudeThemeBody(cfg)
	if err != nil {
		t.Fatalf("claudeThemeBody: %v", err)
	}
	if body != "" {
		t.Errorf("body = %q, want nothing to install for a built-in theme", body)
	}
}

func TestAThemeFileIsInstalledUnderLidsOwnName(t *testing.T) {
	cfg := sbxCfg(t, "name: api\nclaude:\n  theme: ./mocha.json\n")
	if err := os.WriteFile(filepath.Join(cfg.ProjectDir, "mocha.json"), []byte(`{"base":"dark"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	if id := claudeThemeID(cfg); id != "custom:lid" {
		t.Errorf("theme id = %q, want custom:lid", id)
	}

	f := &sbxFake{hash: "written"}
	if err := sbxApplyTheme(f.host(), cfg); err != nil {
		t.Fatalf("sbxApplyTheme: %v", err)
	}
	if !strings.Contains(f.lines(), claudeThemeFile) || !strings.Contains(f.lines(), `{"base":"dark"}`) {
		t.Errorf("the theme was never written into the sandbox\ncalls:\n%s", f.lines())
	}
}

// A theme path that does not resolve is the kind of typo that would otherwise
// leave the agent on its default theme with nothing said about it.
func TestAThemeThatCannotBeReadSaysSoRatherThanBeingSkipped(t *testing.T) {
	cfg := sbxCfg(t, "name: api\nclaude:\n  theme: ./nowhere.json\n")

	err := sbxApplyTheme((&sbxFake{hash: "written"}).host(), cfg)
	if err == nil {
		t.Fatal("a missing theme file was accepted")
	}
	if !strings.Contains(err.Error(), "nowhere.json") {
		t.Errorf("error = %q, want it to name the theme it could not read", err)
	}
}

func TestAThemeThatIsNotJSONIsRefused(t *testing.T) {
	cfg := sbxCfg(t, "name: api\nclaude:\n  theme: ./broken.json\n")
	if err := os.WriteFile(filepath.Join(cfg.ProjectDir, "broken.json"), []byte("base: dark\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	err := sbxApplyTheme((&sbxFake{hash: "written"}).host(), cfg)
	if err == nil {
		t.Fatal("a theme that is not JSON was accepted")
	}
	if !strings.Contains(err.Error(), "not valid JSON") {
		t.Errorf("error = %q, want it to say the theme is not JSON", err)
	}
}

func TestSbxDoesNotWarnAboutMemoryItNowGivesTheAgent(t *testing.T) {
	warnings, err := Get(config.BackendSbx).Validate(sbxCfg(t, "name: api\nmemory: be nice\n"))
	if err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if len(warnings) != 0 {
		t.Errorf("warnings = %v, want none: memory reaches the sandbox now", warnings)
	}
}

// Memory lands in ~/.claude/CLAUDE.md, which only Claude reads, so an agent lid
// has no memory file for still has to be told its memory is going nowhere.
func TestSbxStillWarnsAboutMemoryForAnAgentItCannotGiveItTo(t *testing.T) {
	warnings, err := Get(config.BackendSbx).Validate(sbxCfg(t, "name: api\nagent: codex\nmemory: be nice\n"))
	if err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], "memory") {
		t.Errorf("warnings = %v, want one naming memory", warnings)
	}
}

func TestSbxWarnsAboutNothingWhenTheConfigIsFullyHonoured(t *testing.T) {
	warnings, err := Get(config.BackendSbx).Validate(sbxCfg(t, "name: api\nenv:\n  A: 1\nnetwork:\n  - example.com\nports:\n  - 3000\n"))
	if err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if len(warnings) != 0 {
		t.Errorf("warnings = %v, want none: every key here is honoured", warnings)
	}
}

func TestSbxRenderShowsTheDockerfileAndThePlan(t *testing.T) {
	rendered, err := Get(config.BackendSbx).Render(sbxCfg(t, "name: api\n"))
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if !strings.Contains(rendered, "FROM ") {
		t.Errorf("rendered output is not a Dockerfile:\n%s", rendered)
	}
	if !strings.Contains(rendered, "sbx create") {
		t.Errorf("rendered output does not show what lid would run:\n%s", rendered)
	}
}

func TestSbxBootstrapsTheDashboardShimWhenTheDashboardIsInstalled(t *testing.T) {
	f := &sbxFake{}
	cfg := sbxCfg(t, "name: api\nagent: claude-code\nclaude:\n  plugins:\n    install:\n      - claude-dashboard@claude-dashboard\n")

	if _, err := Get(config.BackendSbx).Provision(f.host(), cfg, Options{}); err != nil {
		t.Fatal(err)
	}
	// Without this the shim only appears once the plugin's own SessionStart hook
	// has run, which is after Claude already tried to render the status line.
	if !f.ran("sbx exec -w / api", "ensure-statusline.mjs", "CLAUDE_PLUGIN_DATA") {
		t.Errorf("the dashboard shim was never bootstrapped\ncalls: %v", f.calls)
	}
}

func TestSbxLeavesTheDashboardAloneWhenItIsNotInstalled(t *testing.T) {
	f := &sbxFake{}
	cfg := sbxCfg(t, "name: api\nagent: claude-code\nclaude:\n  plugins:\n    install:\n      - superpowers@claude-plugins-official\n")

	if _, err := Get(config.BackendSbx).Provision(f.host(), cfg, Options{}); err != nil {
		t.Fatal(err)
	}
	if f.ran("ensure-statusline.mjs") {
		t.Errorf("lid ran the dashboard hook for a sandbox without the dashboard\ncalls: %v", f.calls)
	}
}

func TestSbxLeavesTheDashboardAloneForAnAgentThatIsNotClaude(t *testing.T) {
	f := &sbxFake{}
	cfg := sbxCfg(t, "name: api\nagent: codex\nclaude:\n  plugins:\n    install:\n      - claude-dashboard@claude-dashboard\n")

	if _, err := Get(config.BackendSbx).Provision(f.host(), cfg, Options{}); err != nil {
		t.Fatal(err)
	}
	if f.ran("ensure-statusline.mjs") {
		t.Errorf("lid ran a Claude plugin hook for agent codex\ncalls: %v", f.calls)
	}
}

func TestSbxFindsTheDashboardWhicheverMarketplaceItCameFrom(t *testing.T) {
	f := &sbxFake{}
	cfg := sbxCfg(t, "name: api\nagent: claude-code\nclaude:\n  plugins:\n    install:\n      - claude-dashboard@my-fork\n")

	if _, err := Get(config.BackendSbx).Provision(f.host(), cfg, Options{}); err != nil {
		t.Fatal(err)
	}
	// The plugin's data directory is named <plugin>-<marketplace>, so a fork's
	// shim lands somewhere else entirely.
	if !f.ran("cache/my-fork/claude-dashboard", "data/claude-dashboard-my-fork") {
		t.Errorf("the fork's cache and data paths were not used\ncalls: %v", f.calls)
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

func TestSbxPointsTheStatusLineAtTheDashboardWithoutBeingAsked(t *testing.T) {
	f := &settingsFake{current: `{}`}
	cfg := sbxCfg(t, "name: api\nagent: claude-code\nclaude:\n  plugins:\n    install:\n      - claude-dashboard@claude-dashboard\n")

	if err := (sbx{}).PrepareAgent(f.host(), cfg); err != nil {
		t.Fatal(err)
	}

	line, ok := f.written(t)["statusLine"].(map[string]any)
	if !ok {
		t.Fatalf("no statusLine was written, so the dashboard renders nothing\nsettings: %v", f.written(t))
	}
	// Byte-identical to what the plugin writes itself, so its own
	// migrateStatusLine() recognises the form and never rewrites it.
	want := `node "/home/agent/.claude/plugins/data/claude-dashboard-claude-dashboard/statusline.mjs"`
	if line["command"] != want {
		t.Errorf("command = %v, want %q", line["command"], want)
	}
	if line["type"] != "command" {
		t.Errorf("type = %v, want \"command\"", line["type"])
	}
}

func TestSbxLetsTheConfigOverrideTheStatusLineItWouldPick(t *testing.T) {
	f := &settingsFake{current: `{}`}
	cfg := sbxCfg(t, "name: api\nagent: claude-code\nclaude:\n  plugins:\n    install:\n      - claude-dashboard@claude-dashboard\n  settings:\n    statusLine:\n      type: command\n      command: my-own-statusline\n")

	if err := (sbx{}).PrepareAgent(f.host(), cfg); err != nil {
		t.Fatal(err)
	}

	line := f.written(t)["statusLine"].(map[string]any)
	if line["command"] != "my-own-statusline" {
		t.Errorf("command = %v, want the config's own; lid overrode what the user asked for", line["command"])
	}
}

func TestSbxSetsNoStatusLineWithoutTheDashboard(t *testing.T) {
	f := &settingsFake{current: `{}`}
	cfg := sbxCfg(t, "name: api\nagent: claude-code\nclaude:\n  plugins:\n    install:\n      - superpowers@claude-plugins-official\n")

	if err := (sbx{}).PrepareAgent(f.host(), cfg); err != nil {
		t.Fatal(err)
	}
	if _, ok := f.written(t)["statusLine"]; ok {
		t.Error("lid set a dashboard statusLine for a sandbox without the dashboard")
	}
}

func TestSbxPointsTheStatusLineAtTheForkTheDashboardCameFrom(t *testing.T) {
	f := &settingsFake{current: `{}`}
	cfg := sbxCfg(t, "name: api\nagent: claude-code\nclaude:\n  plugins:\n    install:\n      - claude-dashboard@my-fork\n")

	if err := (sbx{}).PrepareAgent(f.host(), cfg); err != nil {
		t.Fatal(err)
	}

	line := f.written(t)["statusLine"].(map[string]any)
	if !strings.Contains(line["command"].(string), "data/claude-dashboard-my-fork/statusline.mjs") {
		t.Errorf("command = %v, want the fork's own data directory", line["command"])
	}
}

// Auto mode's classifier calls api.anthropic.com from inside the sandbox, and
// without it every tool call that needs a verdict fails.
func TestSbxAllowsTheAnthropicAPIForClaude(t *testing.T) {
	cfg := sbxCfg(t, "name: api\n")
	if allow := sbxNetworkAllow(cfg); !contains(allow, "api.anthropic.com") {
		t.Errorf("allow = %v, want api.anthropic.com for claude-code", allow)
	}
}

func TestSbxAddsNoAgentHostsForOtherAgents(t *testing.T) {
	cfg := sbxCfg(t, "name: api\nagent: codex\n")
	if allow := sbxNetworkAllow(cfg); contains(allow, "api.anthropic.com") {
		t.Errorf("allow = %v, want no anthropic host for a non-claude agent", allow)
	}
}

// The broker is reached through host.docker.internal but allowed as localhost,
// so the default URL must not put host.docker.internal in the policy.
func TestABrokerOnTheHostIsAllowedAsLocalhost(t *testing.T) {
	cfg := sbxCfg(t, "name: api\nhandoff:\n  enabled: true\n")
	if allow := sbxNetworkAllow(cfg); !contains(allow, "localhost:8787") || contains(allow, "host.docker.internal:8787") {
		t.Errorf("allow = %v, want localhost:8787 and not host.docker.internal", allow)
	}
}

// A broker somewhere else on the network is not localhost, and allowing
// localhost for it would leave the sandbox blocked from the URL it was handed.
func TestABrokerElsewhereIsAllowedUnderItsOwnHost(t *testing.T) {
	cfg := sbxCfg(t, "name: api\nhandoff:\n  enabled: true\n  url: http://192.168.1.5:9000\n")
	if allow := sbxNetworkAllow(cfg); !contains(allow, "192.168.1.5:9000") || contains(allow, "localhost:9000") {
		t.Errorf("allow = %v, want [192.168.1.5:9000], the host the agent is told to reach", allow)
	}
}

// Swallowing this error to keep the handoff variables would hand the sandbox a
// create command with every configured variable quietly missing.
func TestAnEnvFileThatCannotBeReadStopsTheStart(t *testing.T) {
	cfg := sbxCfg(t, "name: api\nenv_file:\n  - .nope\nenv:\n  NODE_ENV: development\n")

	_, err := Get(config.BackendSbx).Validate(cfg)
	if err == nil {
		t.Fatal("a missing env_file was accepted, and every variable would be dropped in silence")
	}
	var f *failure.Error
	if !errors.As(err, &f) || f.In != ".nope" {
		t.Errorf("error = %v (in %q), want it to name the entry it could not read", err, f.In)
	}
}

func TestSbxSaysWhenAnAgentGetsNoneOfItsClaudeBlock(t *testing.T) {
	cfg := sbxCfg(t, "name: api\nagent: codex\nclaude:\n  settings:\n    model: x\nmemory: be nice\n")

	warnings, err := Get(config.BackendSbx).Validate(cfg)
	if err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], "claude") || !strings.Contains(warnings[0], "memory") {
		t.Errorf("warnings = %v, want one naming claude and memory", warnings)
	}
}

func TestPHPExtensionsWithoutThePHPRuntimeAreCalledOut(t *testing.T) {
	cfg := sbxCfg(t, "name: api\nphp:\n  extensions:\n    - imagick\n")

	warnings, err := Get(config.BackendSbx).Validate(cfg)
	if err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], "php.extensions") {
		t.Errorf("warnings = %v, want one naming php.extensions", warnings)
	}

	withPHP := sbxCfg(t, "name: api\nruntimes:\n  php: \"8.5\"\nphp:\n  extensions:\n    - imagick\n")
	warnings, err = Get(config.BackendSbx).Validate(withPHP)
	if err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if len(warnings) != 0 {
		t.Errorf("warnings = %v, want none: the php runtime installs them", warnings)
	}
}

type sbxStatusFake struct {
	list  string
	hash  string
	calls [][]string
}

func (f *sbxStatusFake) host() Host {
	return Host{
		LookPath: func(name string) (string, error) { return "/usr/local/bin/" + name, nil },
		Output: func(argv []string) ([]byte, error) {
			f.calls = append(f.calls, argv)
			if strings.Contains(strings.Join(argv, " "), "sbx ls") {
				return []byte(f.list), nil
			}
			if f.hash == "" {
				return nil, errors.New("exit status 1")
			}
			return []byte(f.hash + "\n"), nil
		},
		Exec: func(argv []string, stdout, stderr io.Writer) error {
			f.calls = append(f.calls, argv)
			return nil
		},
		Stdout: io.Discard,
		Stderr: io.Discard,
	}
}

func (f *sbxStatusFake) ran(fragment string) bool {
	for _, call := range f.calls {
		if strings.Contains(strings.Join(call, " "), fragment) {
			return true
		}
	}
	return false
}

func TestSbxReportsASandboxItCannotFindAsNotCreated(t *testing.T) {
	cfg := sbxCfg(t, "name: api\nbackend: sbx\n")
	f := &sbxStatusFake{list: `[{"id": "abc", "name": "other", "status": "running"}]`}

	state, err := Get(config.BackendSbx).Status(f.host(), cfg, StatusOptions{Stale: true})
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if state.Exists {
		t.Error("a sandbox nobody created is reported as existing, so 'lid stop' would try to stop nothing")
	}
}

func TestSbxSeparatesAStoppedSandboxFromARunningOne(t *testing.T) {
	cfg := sbxCfg(t, "name: api\nbackend: sbx\n")
	f := &sbxStatusFake{list: `[{"id": "abc123", "name": "api", "status": "stopped"}]`}

	state, err := Get(config.BackendSbx).Status(f.host(), cfg, StatusOptions{Stale: true})
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if !state.Exists || state.Running {
		t.Fatalf("state = %+v, want a sandbox that exists but is not running", state)
	}
	if len(state.Rows) == 0 || state.Rows[0][1] != "abc123" {
		t.Errorf("rows = %v, want the sandbox id sbx reported", state.Rows)
	}
	if f.ran(sbxConfigHash) {
		t.Error("lid read the config hash out of a stopped sandbox, which cannot answer")
	}
}

func TestSbxCallsARunningSandboxStaleWhenTheConfigMovedOn(t *testing.T) {
	cfg := sbxCfg(t, "name: api\nbackend: sbx\npackages: [ripgrep]\n")
	f := &sbxStatusFake{list: `{"sandboxes": [{"id": "abc", "name": "api", "status": "running"}]}`, hash: "from-an-older-config"}

	state, err := Get(config.BackendSbx).Status(f.host(), cfg, StatusOptions{Stale: true})
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if !state.Running || !state.Stale {
		t.Errorf("state = %+v, want a running sandbox whose config has changed", state)
	}
}

func TestSbxDoesNotCallASandboxStaleWhenItMatchesTheConfig(t *testing.T) {
	cfg := sbxCfg(t, "name: api\nbackend: sbx\npackages: [ripgrep]\n")
	hash, err := cfg.FileHash()
	if err != nil {
		t.Fatal(err)
	}
	f := &sbxStatusFake{list: `[{"id": "abc", "name": "api", "status": "running"}]`, hash: hash}

	state, err := Get(config.BackendSbx).Status(f.host(), cfg, StatusOptions{Stale: true})
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if state.Stale {
		t.Error("a sandbox built from this very config is reported as stale, which asks for a pointless rebuild")
	}
}

func TestSbxStopLeavesTheSandboxInPlace(t *testing.T) {
	cfg := sbxCfg(t, "name: api\nbackend: sbx\n")
	f := &sbxStatusFake{}

	if err := Get(config.BackendSbx).Stop(f.host(), cfg); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if !f.ran("sbx stop api") {
		t.Errorf("calls = %v, want 'sbx stop api'", f.calls)
	}
	if f.ran("sbx rm") {
		t.Error("stop removed the sandbox, so the next start would rebuild it from scratch")
	}
}

func TestSbxSaysSoWhenItCannotReadWhatSbxPrinted(t *testing.T) {
	cfg := sbxCfg(t, "name: api\nbackend: sbx\n")
	f := &sbxStatusFake{list: "not json at all"}

	if _, err := Get(config.BackendSbx).Status(f.host(), cfg, StatusOptions{Stale: true}); err == nil {
		t.Fatal("unreadable output was treated as an empty list, so lid would say the sandbox is not created")
	}
}

func TestSbxFindsTheSandboxListPastAnEmptyKeyBesideIt(t *testing.T) {
	cfg := sbxCfg(t, "name: api\nbackend: sbx\n")
	f := &sbxStatusFake{list: `{"errors": [], "results": [{"id": "abc", "name": "api", "status": "running"}]}`}

	state, err := Get(config.BackendSbx).Status(f.host(), cfg, StatusOptions{})
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if !state.Exists {
		t.Error("an empty key sorted ahead of the sandboxes hid them, so lid reported a running sandbox as not created")
	}
}

func TestSbxDoesNotEnterTheSandboxWhenNobodyAskedAboutStaleness(t *testing.T) {
	cfg := sbxCfg(t, "name: api\nbackend: sbx\npackages: [ripgrep]\n")
	f := &sbxStatusFake{list: `[{"id": "abc", "name": "api", "status": "running"}]`, hash: "from-an-older-config"}

	state, err := Get(config.BackendSbx).Status(f.host(), cfg, StatusOptions{})
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if !state.Running {
		t.Fatal("the running sandbox was not found")
	}
	if f.ran(sbxConfigHash) {
		t.Error("'lid stop' paid for a round trip into the sandbox to answer a question it never asks")
	}
	if state.Stale {
		t.Error("staleness was reported without being probed for")
	}
}

// TestLidsOwnCommandsInASandboxNameADirectoryThatAlwaysExists guards the case
// that made 'lid shell' unusable: a sandbox whose project directory has stopped
// answering. Without -w the runtime calls getcwd on the directory the sandbox
// starts in, which is the project, and refuses the command outright — so even
// reading a settings file under $HOME fails. Naming a directory makes it chdir
// instead, which resolves afresh and works.
func TestLidsOwnCommandsInASandboxNameADirectoryThatAlwaysExists(t *testing.T) {
	cfg := sbxCfg(t, "name: api\nagent: claude-code\nworkspace: /workspace/api\nclaude:\n  plugins:\n    install:\n      - claude-dashboard@claude-dashboard\n")

	housekeeping := map[string][]string{
		"reading the agent's settings": sbxReadSettingsArgv(cfg),
		"writing a file into the home": sbxWriteHomeFileArgv(cfg, ".lid-shellrc", "body"),
		"recording the config hash":    sbxHashArgv(cfg, "abc"),
		"bootstrapping the dashboard":  sbxDashboardShimArgv(cfg, "claude-dashboard"),
		"reading the config hash":      sbxReadHashArgv(cfg),
	}
	for what, argv := range housekeeping {
		if !namesWorkingDir(argv) {
			t.Errorf("%s runs without -w, so it fails outright once the project directory stops answering: %v", what, argv)
		}
	}

	f := &sbxFake{}
	if _, err := Get(config.BackendSbx).Provision(f.host(), cfg, Options{}); err != nil {
		t.Fatal(err)
	}
	for _, call := range f.calls {
		if len(call) > 1 && call[0] == "sbx" && call[1] == "exec" && !namesWorkingDir(call) && !isOnCreateScript(call) {
			t.Errorf("provisioning runs a command without -w: %v", call)
		}
	}
}

// namesWorkingDir reports whether an argv tells the runtime which directory to
// run in rather than leaving it to inherit the sandbox's own.
func namesWorkingDir(argv []string) bool {
	for _, arg := range argv {
		if arg == "-w" {
			return true
		}
	}
	return false
}

// isOnCreateScript spots the one thing lid runs that does want the project
// directory: a script the user wrote, which expects to start where its project
// is.
func isOnCreateScript(argv []string) bool {
	for _, arg := range argv {
		if arg == "-lc" {
			return true
		}
	}
	return false
}

// TestAFailedCommandInASandboxDoesNotClaimTheSandboxIsDown covers a fix that
// used to be a guess. lid cannot tell a sandbox that is down from one that
// refused the command, and saying the wrong one sends whoever reads it after
// the wrong thing while the runtime's own explanation sits right above.
func TestAFailedCommandInASandboxDoesNotClaimTheSandboxIsDown(t *testing.T) {
	cfg := sbxCfg(t, "name: api\nagent: claude-code\n")
	h := Host{
		LookPath: func(name string) (string, error) { return "/usr/local/bin/" + name, nil },
		Output: func(argv []string) ([]byte, error) {
			return []byte("OCI runtime exec failed: getcwd: Operation not permitted"), errors.New("exit status 1")
		},
		Stdout: io.Discard,
		Stderr: io.Discard,
	}

	_, err := Get(config.BackendSbx).ShellArgv(h, cfg, "", nil)
	if err == nil {
		t.Fatal("a sandbox that refused the command is reported as fine")
	}
	if !strings.Contains(err.Error(), "getcwd") {
		t.Errorf("the runtime's own explanation is dropped: %v", err)
	}
	if strings.Contains(err.Error(), "has to be running") {
		t.Errorf("lid still asserts a cause it cannot know: %v", err)
	}
}

func TestSbxClonesTheProjectIntoTheSandboxWhenAsked(t *testing.T) {
	f := &sbxFake{}

	if _, err := Get(config.BackendSbx).Provision(f.host(), sbxCfg(t, "name: api\nclone: true\n"), Options{}); err != nil {
		t.Fatalf("Provision: %v", err)
	}
	if !f.ran("sbx create", "--clone") {
		t.Errorf("the sandbox was not created in clone mode\ncalls: %v", f.calls)
	}
}

func TestSbxBindMountsTheProjectUnlessCloneIsAskedFor(t *testing.T) {
	f := &sbxFake{}

	if _, err := Get(config.BackendSbx).Provision(f.host(), sbxCfg(t, "name: api\n"), Options{}); err != nil {
		t.Fatalf("Provision: %v", err)
	}
	if f.ran("sbx create", "--clone") {
		t.Errorf("the sandbox was cloned without being asked\ncalls: %v", f.calls)
	}
}

func TestSbxCreateGivesTheAgentNoHostMCPServersByDefault(t *testing.T) {
	cfg := sbxCfg(t, "name: api\n")

	argv := strings.Join(sbxCreateArgv(cfg), " ")
	if !strings.Contains(argv, "--static-mcp none ") {
		t.Errorf("argv = %s, want --static-mcp none", argv)
	}
}

func TestSbxCreatePinsTheListedMCPServers(t *testing.T) {
	cfg := sbxCfg(t, "name: api\nmcp:\n  - gaia-api\n  - context7\n")

	argv := strings.Join(sbxCreateArgv(cfg), " ")
	if !strings.Contains(argv, "--static-mcp gaia-api,context7 ") {
		t.Errorf("argv = %s, want --static-mcp gaia-api,context7", argv)
	}
}

func TestSbxWarnsAboutASkippedLocalMarketplace(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "absent")
	cfg := sbxCfg(t, "name: api\nclaude:\n  plugins:\n    marketplaces:\n      - "+missing+"\n    install_optional:\n      - gaia@pinktum\n")

	warnings, err := Get(config.BackendSbx).Validate(cfg)
	if err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], "skipping marketplace "+missing) {
		t.Errorf("warnings = %v, want one about the skipped marketplace", warnings)
	}
}

func TestSbxSkipsMCPServersThatAreNotRegistered(t *testing.T) {
	f := &sbxFake{mcp: []string{"gaia-api", "tinkerwell"}}
	cfg := sbxCfg(t, "name: api\nmcp:\n  - gaia-api\n  - gaia-web\n")

	provisioned, err := Get(config.BackendSbx).Provision(f.host(), cfg, Options{})
	if err != nil {
		t.Fatalf("Provision: %v", err)
	}
	if !f.ran("sbx create", "--static-mcp gaia-api ") {
		t.Errorf("calls:\n%s\nwant sbx create with only gaia-api", f.lines())
	}
	if len(provisioned.Warnings) != 1 || !strings.Contains(provisioned.Warnings[0], "skipping MCP server gaia-web") {
		t.Errorf("warnings = %v, want one about gaia-web", provisioned.Warnings)
	}
}

func TestSbxGivesNoMCPServersWhenNoneListedAreRegistered(t *testing.T) {
	f := &sbxFake{}
	cfg := sbxCfg(t, "name: api\nmcp:\n  - gaia-api\n")

	if _, err := Get(config.BackendSbx).Provision(f.host(), cfg, Options{}); err != nil {
		t.Fatalf("Provision: %v", err)
	}
	if !f.ran("sbx create", "--static-mcp none ") {
		t.Errorf("calls:\n%s\nwant sbx create with --static-mcp none", f.lines())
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

// sharedSkillFake is a sandbox where sbx shares the host's handoff skill
// read-only: writing it fails, and the probe sees the read-only symlink.
func sharedSkillFake(shared bool) *sbxFake {
	return &sbxFake{hash: "written", script: func(script string) ([]byte, error, bool) {
		switch {
		case strings.Contains(script, handoffSkillFile+".lid"):
			return []byte("bash: line 3: SKILL.md.lid: Read-only file system\n"), errors.New("exit status 1"), true
		case strings.Contains(script, "echo shared"):
			if shared {
				return []byte("shared\n"), nil, true
			}
			return nil, nil, true
		}
		return nil, nil, false
	}}
}

// lid's skill is the source of truth: a host copy that sbx shares into the
// sandbox and that says something else is replaced, so the agent gets lid's.
func TestStartingReplacesADifferentHandoffSkillSharedFromTheHost(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	path := filepath.Join(home, filepath.FromSlash(handoffSkillFile))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("an older handoff skill\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := sbxCfg(t, "name: api\nagent: claude-code\nmemory: remember this\nhandoff:\n  enabled: true\n")
	f := sharedSkillFake(true)

	if err := Get(config.BackendSbx).PrepareAgent(f.host(), cfg); err != nil {
		t.Fatalf("PrepareAgent: %v", err)
	}
	if got, _ := os.ReadFile(path); string(got) != handoffSkill {
		t.Errorf("the host copy was not replaced with lid's skill:\n%s", got)
	}
	if !f.ran(claudeMemoryFile) {
		t.Errorf("the agent's memory was not written:\n%s", f.lines())
	}
}

func TestInstallingTheSkillInASandboxThatSharesTheHostsReplacesTheHostCopy(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	cfg := sbxCfg(t, "name: api\nhandoff:\n  enabled: true\n")

	where, err := InstallHandoffSkill(sharedSkillFake(true).host(), cfg, false)
	if err != nil {
		t.Fatalf("InstallHandoffSkill: %v", err)
	}
	path := filepath.Join(home, filepath.FromSlash(handoffSkillFile))
	if where != path {
		t.Errorf("installed at %q, want the host copy %q", where, path)
	}
	if got, _ := os.ReadFile(path); string(got) != handoffSkill {
		t.Errorf("the host copy is not lid's skill:\n%s", got)
	}
}

// A write that fails for any other reason leaves the host alone and still
// costs the agent nothing it was given before the skill.
func TestAHandoffSkillThatCannotBeWrittenLeavesTheHostAlone(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	cfg := sbxCfg(t, "name: api\nagent: claude-code\nmemory: remember this\nhandoff:\n  enabled: true\n")
	f := sharedSkillFake(false)

	err := Get(config.BackendSbx).PrepareAgent(f.host(), cfg)
	if err == nil || !strings.Contains(err.Error(), "cannot write the handoff skill") {
		t.Fatalf("PrepareAgent = %v, want the write failure", err)
	}
	if _, err := os.Stat(filepath.Join(home, filepath.FromSlash(handoffSkillFile))); err == nil {
		t.Error("a skill was written on the host for a sandbox that does not share it")
	}
	if !f.ran(claudeMemoryFile) {
		t.Errorf("the agent's memory was not written:\n%s", f.lines())
	}
}

func TestSbxCreateSizesTheSandbox(t *testing.T) {
	cfg := sbxCfg(t, "name: api\nresources:\n  cpus: 4\n  memory: 8G\n")

	argv := strings.Join(sbxCreateArgv(cfg), " ")
	if !strings.Contains(argv, "--cpus 4 --memory 8g ") {
		t.Errorf("argv = %s, want --cpus 4 --memory 8g", argv)
	}
}

func TestSbxCreateLeavesSizingToSbxByDefault(t *testing.T) {
	argv := strings.Join(sbxCreateArgv(sbxCfg(t, "name: api\n")), " ")
	if strings.Contains(argv, "--cpus") || strings.Contains(argv, "--memory") {
		t.Errorf("argv = %s, want no sizing flags", argv)
	}
}

func TestSbxCreateMountsExtraWorkspacesAfterTheProject(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("no home directory")
	}
	docs, err := os.MkdirTemp(home, "lid-docs-")
	if err != nil {
		t.Skip("cannot write to the home directory")
	}
	t.Cleanup(func() { os.RemoveAll(docs) })
	data := t.TempDir()
	cfg := sbxCfg(t, "name: api\nextra_workspaces:\n  - ~/"+filepath.Base(docs)+"\n  - "+data+":/workspace/data:rw\n")

	argv := sbxCreateArgv(cfg)
	want := []string{cfg.ProjectDir, docs + ":ro", data + ":/workspace/data"}
	if got := argv[len(argv)-3:]; strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("argv tail = %v, want %v", got, want)
	}
}

func TestSbxSkipsAndWarnsAboutAMissingExtraWorkspace(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "• Screenshots")
	present := t.TempDir()
	cfg := sbxCfg(t, "name: api\nextra_workspaces:\n  - \""+missing+"\"\n  - "+present+"\n")

	argv := sbxCreateArgv(cfg)
	if strings.Contains(strings.Join(argv, " "), missing) {
		t.Errorf("argv = %v, want the missing %s left out", argv, missing)
	}
	if argv[len(argv)-1] != present+":ro" {
		t.Errorf("argv tail = %v, want %s:ro still mounted", argv[len(argv)-1], present)
	}

	warnings, err := Get(config.BackendSbx).Validate(cfg)
	if err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if !strings.Contains(strings.Join(warnings, "\n"), missing) {
		t.Errorf("warnings = %v, want one naming %s", warnings, missing)
	}
}

func TestLidLocalYamlReplacesTheExtraWorkspaces(t *testing.T) {
	mine := t.TempDir()
	cfg := sbxCfgWithLocal(t, "name: api\nextra_workspaces:\n  - /nowhere/shared\n", "extra_workspaces:\n  - "+mine+"\n")

	argv := sbxCreateArgv(cfg)
	if got := argv[len(argv)-1]; got != mine+":ro" {
		t.Errorf("argv tail = %v, want %s:ro from lid.local.yaml", got, mine)
	}
	if strings.Contains(strings.Join(argv, " "), "/nowhere/shared") {
		t.Errorf("argv = %v, want lid.yaml's extra workspaces replaced", argv)
	}
}

func TestLidLocalYamlChangesTheConfigHash(t *testing.T) {
	dir := t.TempDir()
	base := sbxCfgWithLocal(t, "name: api\n", "")
	withLocal := sbxCfgWithLocal(t, "name: api\n", "extra_workspaces:\n  - "+dir+"\n")
	a, err := base.FileHash()
	if err != nil {
		t.Fatal(err)
	}
	b, err := withLocal.FileHash()
	if err != nil {
		t.Fatal(err)
	}
	if a == b {
		t.Error("the hash ignores lid.local.yaml, so changing its mounts would not mark the sandbox stale")
	}
}

func sbxCfgWithLocal(t *testing.T, body, local string) *config.Config {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "lid.yaml"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if local != "" {
		if err := os.WriteFile(filepath.Join(dir, config.LocalFile), []byte(local), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cfg, err := config.Load(dir, "")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	return cfg
}

func provisionRemoteControl(t *testing.T, f *sbxFake, yaml string, rebuild bool) []string {
	t.Helper()
	cfg := sbxCfg(t, yaml)
	if !rebuild {
		hash, err := cfg.FileHash()
		if err != nil {
			t.Fatalf("FileHash: %v", err)
		}
		f.sandboxes, f.hash = []string{"api"}, hash
	}
	provisioned, err := Get(config.BackendSbx).Provision(f.host(), cfg, Options{})
	if err != nil {
		t.Fatalf("Provision: %v", err)
	}
	return provisioned.Warnings
}

// Without claude.remoteControl the sbx proxy withholds the credentials, and
// /remote-control fails with a 403 that says nothing about why.
func TestSbxWarnsWhenRemoteControlIsOff(t *testing.T) {
	for _, rebuild := range []bool{false, true} {
		f := &sbxFake{remoteControl: "false"}
		warnings := provisionRemoteControl(t, f, "name: api\nsupports_remote_control: true\n", rebuild)
		if len(warnings) != 1 || !strings.Contains(warnings[0], "sbx settings set claude.remoteControl true") {
			t.Errorf("rebuild=%v: warnings = %v, want one naming the fix", rebuild, warnings)
		}
	}
}

func TestSbxSaysNothingWhenRemoteControlIsOn(t *testing.T) {
	f := &sbxFake{remoteControl: "true"}
	if warnings := provisionRemoteControl(t, f, "name: api\nsupports_remote_control: true\n", false); len(warnings) != 0 {
		t.Errorf("warnings = %v, want none", warnings)
	}
}

func TestSbxSaysNothingWhenItCannotReadTheRemoteControlSetting(t *testing.T) {
	f := &sbxFake{}
	if warnings := provisionRemoteControl(t, f, "name: api\nsupports_remote_control: true\n", false); len(warnings) != 0 {
		t.Errorf("warnings = %v, want none from a sbx without the setting", warnings)
	}
}

func TestSbxLeavesRemoteControlAloneUnlessTheProjectUsesIt(t *testing.T) {
	for _, yaml := range []string{"name: api\n", "name: api\nagent: codex\nsupports_remote_control: true\n"} {
		f := &sbxFake{remoteControl: "false"}
		provisionRemoteControl(t, f, yaml, false)
		if f.ran("sbx settings") {
			t.Errorf("%q: read the sbx setting\ncalls: %v", yaml, f.calls)
		}
	}
}

func TestSbxIgnoresRemoteControlForOtherAgents(t *testing.T) {
	warnings, err := Get(config.BackendSbx).Validate(sbxCfg(t, "name: api\nagent: codex\nsupports_remote_control: true\n"))
	if err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], "ignoring supports_remote_control") {
		t.Errorf("warnings = %v, want supports_remote_control ignored for codex", warnings)
	}
}

// sbx recreates settings.json when it creates a sandbox, so the enabledPlugins
// entry 'claude plugin install' wrote at build time is gone by the first start.
func TestSbxEnablesLidsOwnPlugin(t *testing.T) {
	f := &settingsFake{current: `{}`}
	cfg := sbxCfg(t, "name: api\nagent: claude-code\n")

	if err := (sbx{}).PrepareAgent(f.host(), cfg); err != nil {
		t.Fatal(err)
	}
	enabled, _ := f.written(t)["enabledPlugins"].(map[string]any)
	if enabled[template.LidPlugin] != true {
		t.Errorf("enabledPlugins = %v, want %s enabled", enabled, template.LidPlugin)
	}
}

func TestSbxKeepsTheConfigsPluginsBesideLidsOwn(t *testing.T) {
	f := &settingsFake{current: `{}`}
	cfg := sbxCfg(t, "name: api\nagent: claude-code\nclaude:\n  plugins:\n    install:\n      - superpowers@claude-plugins-official\n")

	if err := (sbx{}).PrepareAgent(f.host(), cfg); err != nil {
		t.Fatal(err)
	}
	enabled, _ := f.written(t)["enabledPlugins"].(map[string]any)
	if enabled[template.LidPlugin] != true || enabled["superpowers@claude-plugins-official"] != true {
		t.Errorf("enabledPlugins = %v, want both lid's plugin and the config's", enabled)
	}
}

func TestSbxLetsTheConfigTurnLidsPluginOff(t *testing.T) {
	f := &settingsFake{current: `{}`}
	cfg := sbxCfg(t, "name: api\nagent: claude-code\nclaude:\n  settings:\n    enabledPlugins:\n      \"lid@lid\": false\n")

	if err := (sbx{}).PrepareAgent(f.host(), cfg); err != nil {
		t.Fatal(err)
	}
	enabled, _ := f.written(t)["enabledPlugins"].(map[string]any)
	if enabled[template.LidPlugin] != false {
		t.Errorf("enabledPlugins = %v, want the config's false to win", enabled)
	}
}

func TestSbxEnablesNoLidPluginInATemplateImage(t *testing.T) {
	f := &settingsFake{current: `{}`}
	cfg := sbxCfg(t, "name: api\nagent: claude-code\ntemplate: my-org/my-template:v1\nclaude:\n  settings:\n    model: x\n")

	if err := (sbx{}).PrepareAgent(f.host(), cfg); err != nil {
		t.Fatal(err)
	}
	if enabled, ok := f.written(t)["enabledPlugins"].(map[string]any); ok && enabled[template.LidPlugin] != nil {
		t.Errorf("enabledPlugins = %v, want no lid plugin in an image lid did not build", enabled)
	}
}

func TestSbxStopsBeforeBuildingWhenThePolicyIsUninitialized(t *testing.T) {
	f := &sbxFake{}
	h := f.host()
	output := h.Output
	h.Output = func(argv []string) ([]byte, error) {
		if len(argv) > 2 && argv[1] == "policy" && argv[2] == "ls" {
			return []byte("error: global network policy has not been initialized\ntry: sbx policy init <allow-all|balanced|deny-all>\n"), errors.New("exit status 1")
		}
		return output(argv)
	}
	_, err := Get(config.BackendSbx).Provision(h, sbxCfg(t, "name: api\n"), Options{})
	if err == nil || !strings.Contains(err.Error(), "sbx policy init") {
		t.Fatalf("Provision err = %v, want one telling the user to run sbx policy init", err)
	}
	if f.ran("docker") || f.ran("sbx", "create") {
		t.Errorf("ran:\n%s\nwant nothing built or created", f.lines())
	}
}

func TestSbxStopsBeforeBuildingWhenNotSignedIn(t *testing.T) {
	f := &sbxFake{}
	h := f.host()
	output := h.Output
	h.Output = func(argv []string) ([]byte, error) {
		if len(argv) > 2 && argv[1] == "policy" && argv[2] == "ls" {
			return []byte("error: not signed in to Docker\n  try: sbx login\n"), errors.New("exit status 1")
		}
		return output(argv)
	}
	_, err := Get(config.BackendSbx).Provision(h, sbxCfg(t, "name: api\n"), Options{})
	if err == nil || !strings.Contains(err.Error(), "sbx login") {
		t.Fatalf("Provision err = %v, want one telling the user to run sbx login", err)
	}
	if f.ran("docker") || f.ran("sbx", "create") {
		t.Errorf("ran:\n%s\nwant nothing built or created", f.lines())
	}
}
