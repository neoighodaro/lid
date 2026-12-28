//go:build !windows

package template

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestRenderEnablesTheLocaleWhetherOrNotLocaleGenExists(t *testing.T) {
	out := render(t, "name: lid\n")
	first := strings.Index(out, "/etc/locale.gen")
	end := strings.Index(out, "&& locale-gen")
	if first < 0 || end < first {
		t.Fatalf("locale setup changed shape, update this test:\n%s", out)
	}
	start := strings.LastIndex(out[:first], "&& ") + len("&& ")

	for name, existing := range map[string]*string{
		"missing on Debian hardened images": nil,
		"commented out on Ubuntu":           ptr("# en_US ISO-8859-1\n# en_US.UTF-8 UTF-8\n# fr_FR.UTF-8 UTF-8\n"),
		"already enabled":                   ptr("en_US.UTF-8 UTF-8\n"),
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "locale.gen")
			if existing != nil {
				if err := os.WriteFile(path, []byte(*existing), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			script := strings.ReplaceAll(out[start:end], "/etc/locale.gen", path)
			if output, err := exec.Command("sh", "-c", script).CombinedOutput(); err != nil {
				t.Fatalf("locale setup failed: %v\n%s\nscript:\n%s", err, output, script)
			}
			body, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			enabled := 0
			for _, line := range strings.Split(string(body), "\n") {
				if line == "en_US.UTF-8 UTF-8" {
					enabled++
				}
			}
			if enabled != 1 {
				t.Errorf("en_US.UTF-8 enabled %d times, want 1:\n%s", enabled, body)
			}
		})
	}
}

// The hook is sourced by every non-interactive bash. Without the guard, an
// on_start command that itself runs bash would re-source it and recurse until
// the sandbox dies.
func TestTheHookRefusesToRunItselfAgainInAChildShell(t *testing.T) {
	dir := t.TempDir()
	counter := filepath.Join(dir, "runs")
	cfg := cfgFor(t, "name: api\nscripts:\n  on_start:\n    - bash -c 'true'\n")
	out, err := Render(cfg)
	if err != nil {
		t.Fatalf("Render: %v", err)
	}

	hook := filepath.Join(dir, "hook.sh")
	build := strings.Replace(hookScript(t, out), ">> /etc/sandbox-persistent.sh", ">> "+hook, 1)
	if output, err := exec.Command("bash", "-c", build).CombinedOutput(); err != nil {
		t.Fatalf("cannot write the hook: %v\n%s", err, output)
	}
	// Count every time the block runs, then source it the way BASH_ENV does.
	body, err := os.ReadFile(hook)
	if err != nil {
		t.Fatal(err)
	}
	counted := strings.Replace(string(body), "export LID_ON_START=1", "export LID_ON_START=1; echo x >> "+counter, 1)
	if err := os.WriteFile(hook, []byte(counted), 0o644); err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command("bash", "-c", ". "+hook)
	cmd.Env = append(os.Environ(), "BASH_ENV="+hook)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("sourcing the hook failed: %v\n%s", err, output)
	}

	runs, err := os.ReadFile(counter)
	if err != nil {
		t.Fatalf("the block never ran: %v", err)
	}
	if got := strings.Count(string(runs), "x"); got != 1 {
		t.Errorf("the block ran %d times, want once: the guard did not hold", got)
	}
}

func TestSocatIsNotInstalledTwiceWhenItWasAskedFor(t *testing.T) {
	out, err := Render(cfgFor(t, "name: api\npackages:\n  - socat\nbridges:\n  - name: db\n    port: 5432\n    host_port: 5432\n"))
	if err != nil {
		t.Fatalf("Render: %v", err)
	}

	if strings.Count(out, "socat") != 1 {
		t.Errorf("socat appears %d times, want once:\n%s", strings.Count(out, "socat"), out)
	}
}

// hookContents runs the generated RUN and returns what it appended, which is
// what the sandbox actually sources — the Dockerfile text is quoted for printf,
// so asserting against it would be asserting against the wrong layer.
func hookContents(t *testing.T, dockerfile string) string {
	t.Helper()
	hook := filepath.Join(t.TempDir(), "sandbox-persistent.sh")
	script := strings.Replace(hookScript(t, dockerfile), ">> /etc/sandbox-persistent.sh", ">> "+hook, 1)
	if out, err := exec.Command("bash", "-c", script).CombinedOutput(); err != nil {
		t.Fatalf("the generated hook is not valid shell: %v\n%s\nscript:\n%s", err, out, script)
	}
	body, err := os.ReadFile(hook)
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

func TestABridgeIsCopiedInAndBroughtUpEverySession(t *testing.T) {
	out, err := Render(cfgFor(t, "name: api\nbridges:\n  - name: db\n    port: 5432\n    host_port: 15432\n    env: DB_HOST\n"))
	if err != nil {
		t.Fatalf("Render: %v", err)
	}

	if !strings.Contains(out, "COPY bridge.sh "+BridgeScriptPath) {
		t.Errorf("the bridge helper is not copied into the image:\n%s", out)
	}
	if !strings.Contains(hookContents(t, out), BridgeScriptPath+" db 5432 15432 DB_HOST") {
		t.Errorf("the bridge is not brought up with its config:\n%s", out)
	}
}

func TestAnOnStartCommandRunsInTheProjectDirectory(t *testing.T) {
	cfg := cfgFor(t, "name: api\nscripts:\n  on_start:\n    - php artisan serve\n")
	out, err := Render(cfg)
	if err != nil {
		t.Fatalf("Render: %v", err)
	}

	if !strings.Contains(hookContents(t, out), "cd '"+cfg.ProjectDir+"' && php artisan serve") {
		t.Errorf("on_start does not run in the project:\n%s", out)
	}
}

func TestAWorkspaceIsWhereOnStartRuns(t *testing.T) {
	out, err := Render(cfgFor(t, "name: api\nworkspace: /workspace/api\nscripts:\n  on_start:\n    - pwd\n"))
	if err != nil {
		t.Fatalf("Render: %v", err)
	}

	if !strings.Contains(hookContents(t, out), "cd '/workspace/api' && pwd") {
		t.Errorf("on_start ignores the workspace it was linked into:\n%s", out)
	}
}

// The emitted RUN is a printf whose arguments are single-quoted shell. A
// command carrying a quote of its own has to survive that intact.
func TestTheGeneratedHookIsWhatARealShellWrites(t *testing.T) {
	cfg := cfgFor(t, "name: api\nscripts:\n  on_start:\n    - echo 'it worked'\n")
	out, err := Render(cfg)
	if err != nil {
		t.Fatalf("Render: %v", err)
	}

	written := hookContents(t, out)
	if !strings.Contains(written, `echo 'it worked'`) {
		t.Errorf("the quoted command did not survive:\n%s", written)
	}
	if !strings.Contains(written, "export LID_ON_START=1") {
		t.Errorf("the guard is missing:\n%s", written)
	}
}

// bridgeHarness runs the real bridge script against stubbed system tools, with a
// fixed process list standing in for what is already running.
func bridgeHarness(t *testing.T, procs string, args ...string) (started string, log string) {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(bin, name), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write("pgrep", "#!/usr/bin/env bash\nprintf '%s\\n' \"$FAKE_PROCS\" | grep -qE \"$2\"\n")
	write("socat", "#!/usr/bin/env bash\necho \"$@\" >> \"$SOCAT_LOG\"\n")
	write("setsid", "#!/usr/bin/env bash\n[ \"$1\" = -f ] && shift\nexec \"$@\"\n")
	write("sudo", "#!/usr/bin/env bash\nexec \"$@\"\n")

	script := filepath.Join(dir, "bridge.sh")
	if err := os.WriteFile(script, []byte(bridgeScript), 0o755); err != nil {
		t.Fatal(err)
	}

	socatLog := filepath.Join(dir, "socat.log")
	bridgeLog := filepath.Join(dir, "bridge.log")
	cmd := exec.Command("bash", append([]string{script}, args...)...)
	cmd.Env = append(os.Environ(),
		"PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"),
		"FAKE_PROCS="+procs,
		"SOCAT_LOG="+socatLog,
		"LID_HOSTS_FILE="+filepath.Join(dir, "hosts"),
		"CLAUDE_ENV_FILE="+filepath.Join(dir, "env.sh"),
		"LID_BRIDGE_LOG="+bridgeLog,
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("bridge.sh: %v\n%s", err, out)
	}
	body, _ := os.ReadFile(socatLog)
	logged, _ := os.ReadFile(bridgeLog)
	return string(body), string(logged)
}

// A listener on 33060 must not pass for one on 3306. Without the comma the
// liveness check matches on the prefix, and the shorter bridge is reported up
// while nothing is listening for it.
func TestABridgeIsNotConfusedByALongerPortThatStartsWithItsOwn(t *testing.T) {
	started, log := bridgeHarness(t,
		"socat TCP-LISTEN:33060,bind=127.0.0.1,reuseaddr,fork TCP:host.docker.internal:13306",
		"db", "3306", "13306")

	if !strings.Contains(started, "TCP-LISTEN:3306,") {
		t.Errorf("the bridge was not started; the 33060 listener was taken for it\nlog:\n%s", log)
	}
}

func TestABridgeThatIsAlreadyUpIsLeftAlone(t *testing.T) {
	started, log := bridgeHarness(t,
		"socat TCP-LISTEN:3306,bind=127.0.0.1,reuseaddr,fork TCP:host.docker.internal:13306",
		"db", "3306", "13306")

	if started != "" {
		t.Errorf("a second socat was started for a bridge already up: %s\nlog:\n%s", started, log)
	}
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
