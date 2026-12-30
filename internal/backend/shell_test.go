package backend

import (
	"reflect"
	"strings"
	"testing"
)

func TestShellRCKeepsTheUsersOwnBashrc(t *testing.T) {
	rc := shellRC(sbxCfg(t, "name: api\n"), "/work")

	if !strings.Contains(rc, `. "$HOME/.bashrc"`) {
		t.Errorf("rc drops the shell the user already configured:\n%s", rc)
	}
}

func TestShellRCDefinesTheConfiguredAliases(t *testing.T) {
	cfg := sbxCfg(t, "name: api\nshell:\n  aliases:\n    g: git\n    ll: ls -la\n")

	rc := shellRC(cfg, "/work")

	for _, want := range []string{"alias g='git'", "alias ll='ls -la'"} {
		if !strings.Contains(rc, want) {
			t.Errorf("rc missing %q:\n%s", want, rc)
		}
	}
}

func TestShellRCOrdersAliasesSoTheFileIsStable(t *testing.T) {
	cfg := sbxCfg(t, "name: api\nshell:\n  aliases:\n    zz: echo z\n    aa: echo a\n")

	rc := shellRC(cfg, "/work")

	if strings.Index(rc, "alias aa=") > strings.Index(rc, "alias zz=") {
		t.Errorf("aliases are not sorted, so the file churns between runs:\n%s", rc)
	}
}

func TestShellRCQuotesAnAliasThatCarriesAQuote(t *testing.T) {
	cfg := sbxCfg(t, "name: api\nshell:\n  aliases:\n    say: echo 'hi'\n")

	rc := shellRC(cfg, "/work")

	if strings.Contains(rc, "alias say='echo 'hi''") {
		t.Errorf("the quote in the alias body escapes its own quoting:\n%s", rc)
	}
	if !strings.Contains(rc, `alias say='echo '\''hi'\'''`) {
		t.Errorf("rc missing the escaped alias:\n%s", rc)
	}
}

func TestShellRCStartsInTheGivenDirectory(t *testing.T) {
	rc := shellRC(sbxCfg(t, "name: api\n"), "/work")

	if !strings.Contains(rc, "cd '/work'") {
		t.Errorf("rc does not enter the working directory:\n%s", rc)
	}
}

func TestShellDirectoryPrefersTheConfiguredOne(t *testing.T) {
	cfg := sbxCfg(t, "name: api\nshell:\n  directory: /home/agent/project\n")

	if got := shellDir(cfg, "/fallback"); got != "/home/agent/project" {
		t.Errorf("shellDir = %q, want the configured directory", got)
	}
}

func TestShellDirectoryFallsBackWhenUnset(t *testing.T) {
	if got := shellDir(sbxCfg(t, "name: api\n"), "/fallback"); got != "/fallback" {
		t.Errorf("shellDir = %q, want the fallback", got)
	}
}

func TestSbxShellWritesTheRCIntoTheSandbox(t *testing.T) {
	f := &sbxFake{sandboxes: []string{"api"}, hash: "written"}
	cfg := sbxCfg(t, "name: api\nshell:\n  aliases:\n    g: git\n")

	if _, err := Get("sbx").ShellArgv(f.host(), cfg, "", nil); err != nil {
		t.Fatalf("ShellArgv: %v", err)
	}

	if !f.ran("sbx exec", "api", "alias g='git'") {
		t.Errorf("the aliases never reached the sandbox: %v", f.calls)
	}
}

func TestSbxShellStartsBashUnderTheRC(t *testing.T) {
	f := &sbxFake{sandboxes: []string{"api"}, hash: "written"}
	cfg := sbxCfg(t, "name: api\n")

	argv, err := Get("sbx").ShellArgv(f.host(), cfg, "", nil)
	if err != nil {
		t.Fatalf("ShellArgv: %v", err)
	}

	want := "sbx exec -it -w " + cfg.ProjectDir + " api -- bash --rcfile /home/agent/.lid-shellrc -i"
	if got := strings.Join(argv, " "); got != want {
		t.Errorf("argv = %q, want %q", got, want)
	}
}

// Without a pseudo-TTY bash comes up with no job control, which is not a shell
// anyone can work in: no ctrl-C, no fg, no line editing.
func TestSbxShellAsksForATerminal(t *testing.T) {
	f := &sbxFake{sandboxes: []string{"api"}, hash: "written"}

	argv, err := Get("sbx").ShellArgv(f.host(), sbxCfg(t, "name: api\n"), "", nil)
	if err != nil {
		t.Fatalf("ShellArgv: %v", err)
	}

	if !contains(argv, "-it") {
		t.Errorf("argv = %v, want a pseudo-TTY for the interactive shell", argv)
	}
}

// A one-off command keeps stdin, but takes no terminal: 'lid shell -- ls | head'
// has to stay pipeable.
func TestSbxShellKeepsStdinButNoTerminalForACommand(t *testing.T) {
	f := &sbxFake{sandboxes: []string{"api"}, hash: "written"}

	argv, err := Get("sbx").ShellArgv(f.host(), sbxCfg(t, "name: api\n"), "", []string{"ls"})
	if err != nil {
		t.Fatalf("ShellArgv: %v", err)
	}

	if !contains(argv, "-i") {
		t.Errorf("argv = %v, want stdin held open for the command", argv)
	}
	if contains(argv, "-it") || contains(argv, "-t") {
		t.Errorf("argv = %v, want no terminal for a command that may be piped", argv)
	}
}

func TestSbxShellStartsInTheWorkspaceWhenThereIsOne(t *testing.T) {
	f := &sbxFake{sandboxes: []string{"api"}, hash: "written"}
	cfg := sbxCfg(t, "name: api\nworkspace: /home/agent/project\n")

	argv, err := Get("sbx").ShellArgv(f.host(), cfg, "", nil)
	if err != nil {
		t.Fatalf("ShellArgv: %v", err)
	}

	if !contains(argv, "-w") || !contains(argv, "/home/agent/project") {
		t.Errorf("argv = %v, want the shell to start in the workspace", argv)
	}
}

// The rc file leaves the directory to sbx's own -w, so a shell.directory that
// does not exist fails visibly instead of silently landing somewhere else.
func TestSbxShellLeavesTheDirectoryToTheSandbox(t *testing.T) {
	f := &sbxFake{sandboxes: []string{"api"}, hash: "written"}
	cfg := sbxCfg(t, "name: api\nshell:\n  directory: /home/agent/project\n")

	if _, err := Get("sbx").ShellArgv(f.host(), cfg, "", nil); err != nil {
		t.Fatalf("ShellArgv: %v", err)
	}

	if f.ran("sbx exec", "cd '/home/agent/project'") {
		t.Errorf("the rc file still cds, duplicating what -w already did: %v", f.calls)
	}
}

func TestSbxShellRunsACommandWithoutTouchingTheRC(t *testing.T) {
	f := &sbxFake{sandboxes: []string{"api"}, hash: "written"}
	cfg := sbxCfg(t, "name: api\nworkspace: /home/agent/project\n")

	argv, err := Get("sbx").ShellArgv(f.host(), cfg, "", []string{"npm", "test"})
	if err != nil {
		t.Fatalf("ShellArgv: %v", err)
	}

	if got, want := strings.Join(argv, " "), "sbx exec -i -w /home/agent/project api -- bash -lc npm test"; got != want {
		t.Errorf("argv = %q, want %q", got, want)
	}
	if f.ran("lid-shellrc") {
		t.Errorf("a one-off command wrote the interactive rc file: %v", f.calls)
	}
}

func TestSbxShellQuotesACommandArgumentWithSpaces(t *testing.T) {
	f := &sbxFake{sandboxes: []string{"api"}, hash: "written"}

	argv, err := Get("sbx").ShellArgv(f.host(), sbxCfg(t, "name: api\n"), "", []string{"git", "commit", "-m", "a message"})
	if err != nil {
		t.Fatalf("ShellArgv: %v", err)
	}

	if !strings.Contains(argv[len(argv)-1], `git commit -m 'a message'`) {
		t.Errorf("argv = %q, want the argument to survive as one word", argv[len(argv)-1])
	}
}

func TestNoBackendCallsTheShellBlockIgnored(t *testing.T) {
	for _, name := range Names() {
		cfg := cfgFor(t, "name: api\nbackend: "+name+"\nshell:\n  directory: /work\n  aliases:\n    ll: ls -la\n")

		warnings, err := Get(name).Validate(cfg)
		if err != nil {
			t.Fatalf("%s Validate: %v", name, err)
		}
		for _, warning := range warnings {
			if strings.Contains(warning, "shell") || strings.Contains(warning, "aliases") {
				t.Errorf("%s calls the shell block ignored, but 'lid shell' honours it: %q", name, warning)
			}
		}
	}
}

const paneCmd = `npm run dev; echo "$HOME"`

func TestShellRCRunsThePaneCommand(t *testing.T) {
	rc := shellRC(sbxCfg(t, "name: api\n"), "/work")

	want := "if [ -n \"${LID_PANE_CMD:-}\" ]; then\n" +
		"  __lid_pane_cmd=$LID_PANE_CMD\n" +
		"  unset LID_PANE_CMD\n" +
		"  history -s \"$__lid_pane_cmd\"\n" +
		"  eval \"$__lid_pane_cmd\"\n" +
		"fi\n"
	if !strings.HasSuffix(rc, want) {
		t.Errorf("rc does not end with the pane trailer:\n%s", rc)
	}
}

func TestSbxPaneArgvHasATTY(t *testing.T) {
	f := &sbxFake{sandboxes: []string{"api"}, hash: "written"}
	cfg := sbxCfg(t, "name: api\n")

	argv, err := Get("sbx").PaneArgv(f.host(), cfg, "", paneCmd)
	if err != nil {
		t.Fatalf("PaneArgv: %v", err)
	}

	want := []string{"/usr/local/bin/sbx", "exec", "-it", "-w", cfg.ProjectDir, "api", "--", "env", "LID_PANE_CMD=" + paneCmd, "bash", "--rcfile", "/home/agent/.lid-shellrc", "-i"}
	if !reflect.DeepEqual(argv, want) {
		t.Errorf("argv = %q, want %q", argv, want)
	}
	if !f.ran("sbx exec", "api", "LID_PANE_CMD") {
		t.Errorf("the rc was never written into the sandbox: %v", f.calls)
	}
}
