package backend

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/neoighodaro/lid/internal/config"
	"github.com/neoighodaro/lid/internal/failure"
	"github.com/neoighodaro/lid/internal/hostos"
)

const (
	windowsProject = `C:\Users\First Last\my app`
	mappedProject  = "/c/Users/First Last/my app"
)

func windowsCfg(t *testing.T, body string) *config.Config {
	t.Helper()
	asWindows(t)
	cfg := sbxCfg(t, body)
	cfg.ProjectDir = windowsProject
	return cfg
}

func flagValue(argv []string, flag string) string {
	if i := slices.Index(argv, flag); i >= 0 && i+1 < len(argv) {
		return argv[i+1]
	}
	return ""
}

func TestSbxCreateKeepsHostPathOnWindows(t *testing.T) {
	cfg := windowsCfg(t, "name: api\n")

	argv := sbxCreateArgv(cfg)

	if last := argv[len(argv)-1]; last != windowsProject {
		t.Errorf("workspace argument = %q, want the host path %q", last, windowsProject)
	}
	if want := "LID_PROJECT_DIR=" + mappedProject; !slices.Contains(argv, want) {
		t.Errorf("argv has no %q: %q", want, argv)
	}
}

func TestSbxShellUsesSandboxPathOnWindows(t *testing.T) {
	cfg := windowsCfg(t, "name: api\n")

	argv, err := Get("sbx").ShellArgv((&sbxFake{}).host(), cfg, "", []string{"ls"})

	if err != nil {
		t.Fatal(err)
	}
	if got := flagValue(argv, "-w"); got != mappedProject {
		t.Errorf("-w = %q, want %q", got, mappedProject)
	}
}

func TestSbxPaneUsesSandboxPathOnWindows(t *testing.T) {
	cfg := windowsCfg(t, "name: api\n")

	f := &sbxFake{sandboxes: []string{"api"}, hash: "written"}
	argv, err := Get("sbx").PaneArgv(f.host(), cfg, "", "ls")

	if err != nil {
		t.Fatal(err)
	}
	if got := flagValue(argv, "-w"); got != mappedProject {
		t.Errorf("-w = %q, want %q", got, mappedProject)
	}
}

func TestSbxWorkspaceLinkOnWindows(t *testing.T) {
	cfg := windowsCfg(t, "name: api\nworkspace: /workspace\n")

	want := `mkdir -p "/" && ln -sfn "/c/Users/First Last/my app" "/workspace"`
	found := false
	for _, step := range sbxSteps(cfg) {
		if step[len(step)-1] == want {
			found = true
		}
	}
	if !found {
		t.Errorf("no step runs %q in:\n%q", want, sbxSteps(cfg))
	}

	argv, err := Get("sbx").ShellArgv((&sbxFake{}).host(), cfg, "", []string{"ls"})
	if err != nil {
		t.Fatal(err)
	}
	if got := flagValue(argv, "-w"); got != "/workspace" {
		t.Errorf("-w = %q, want /workspace", got)
	}
}

func TestSbxMemoryLooksUnderTheSandboxPathOnWindows(t *testing.T) {
	cfg := windowsCfg(t, "name: api\n")

	script := sbxUnretainedMemoryScript(cfg)

	for _, want := range []string{claudeMemoryDir(mappedProject), `saved="` + mappedProject + `/`} {
		if !strings.Contains(script, want) {
			t.Errorf("memory script has no %q:\n%s", want, script)
		}
	}
	if strings.Contains(script, `C:`) {
		t.Errorf("memory script names a Windows path:\n%s", script)
	}
}

func TestSbxRejectsNetworkPathOnWindows(t *testing.T) {
	cfg := windowsCfg(t, "name: api\n")
	cfg.ProjectDir = `\\server\share\p`

	_, err := Get("sbx").Validate(cfg)

	var f *failure.Error
	if !errors.As(err, &f) || !strings.Contains(f.What, "is not on a local drive") {
		t.Fatalf("Validate = %v, want the local drive failure", err)
	}
	if _, err := Get("sbx").ShellArgv((&sbxFake{}).host(), cfg, "", []string{"ls"}); err == nil {
		t.Error("ShellArgv accepted a network path")
	}
}

func TestSbxPathsUnchangedOnUnix(t *testing.T) {
	t.Cleanup(hostos.Set("linux"))
	cfg := sbxCfg(t, "name: api\n")
	cfg.ProjectDir = "/home/a/p"

	create := sbxCreateArgv(cfg)
	if last := create[len(create)-1]; last != "/home/a/p" {
		t.Errorf("workspace argument = %q", last)
	}
	if !slices.Contains(create, "LID_PROJECT_DIR=/home/a/p") {
		t.Errorf("argv has no LID_PROJECT_DIR=/home/a/p: %q", create)
	}
	argv, err := Get("sbx").ShellArgv((&sbxFake{}).host(), cfg, "", []string{"ls"})
	if err != nil {
		t.Fatal(err)
	}
	if got := flagValue(argv, "-w"); got != "/home/a/p" {
		t.Errorf("-w = %q", got)
	}
}

func TestSbxSkipsAnExtraWorkspaceWrittenForAnotherSystem(t *testing.T) {
	const elsewhere = "/opt/elsewhere"
	cfg := windowsCfg(t, "name: api\n")
	cfg.ExtraWorkspaces = []string{elsewhere}

	mounts, missing := sbxExtraWorkspaces(cfg)

	if len(mounts) != 0 || len(missing) != 1 || missing[0] != elsewhere {
		t.Errorf("mounts = %q, missing = %q; want the Unix path skipped and named", mounts, missing)
	}
}

func TestSandboxGitScriptsUseTheSandboxPathOnWindows(t *testing.T) {
	cfg := windowsCfg(t, "name: api\n")
	var identity string
	h := Host{Output: func(argv []string) ([]byte, error) {
		if argv[0] == "sbx" {
			identity = argv[len(argv)-1]
		}
		return nil, nil
	}}
	if _, err := (sbx{}).ShareIdentity(h, cfg); err != nil {
		t.Fatal(err)
	}

	for name, script := range map[string]string{
		"snapshot": sbxSnapshotScript(cfg),
		"restore":  sbxRestoreMemoryScript(cfg),
		"identity": identity,
		"drift":    sbxDriftScript(cfg, "main", "abc123"),
	} {
		if !strings.Contains(script, mappedProject) || strings.Contains(script, `C:\`) {
			t.Errorf("the %s script does not work in %q:\n%s", name, mappedProject, script)
		}
	}
}
