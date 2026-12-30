package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func sharedTeamDir(t *testing.T, convert func(string) string) string {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("testdata", "shared-team.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "lid.yaml"), []byte(convert(string(body))), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func checkSharedTeam(t *testing.T, cfg *Config) {
	t.Helper()
	if cfg.Name != "acme-shop-frontend" || cfg.Backend != BackendSbx || cfg.Workspace != "/workspace" {
		t.Errorf("name, backend, workspace = %q, %q, %q", cfg.Name, cfg.Backend, cfg.Workspace)
	}
	if len(cfg.Bridges) != 2 || !cfg.Handoff.Enabled {
		t.Errorf("bridges = %d, handoff = %v; want 2, true", len(cfg.Bridges), cfg.Handoff.Enabled)
	}
}

func TestSharedTeamConfigLoads(t *testing.T) {
	dir := sharedTeamDir(t, func(s string) string { return strings.ReplaceAll(s, "\r\n", "\n") })

	cfg, err := LoadFor(dir, "", "")

	if err != nil {
		t.Fatalf("LoadFor: %v", err)
	}
	checkSharedTeam(t, cfg)
}

func TestConfigCRLF(t *testing.T) {
	dir := sharedTeamDir(t, func(s string) string {
		return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\n", "\r\n")
	})

	cfg, err := LoadFor(dir, "", "")

	if err != nil {
		t.Fatalf("LoadFor: %v", err)
	}
	checkSharedTeam(t, cfg)
	for name, value := range map[string]string{
		"name": cfg.Name, "agent": cfg.Agent, "workspace": cfg.Workspace, "memory": cfg.Memory,
		"alias": cfg.Shell.Aliases["dev"], "on_create": strings.Join(cfg.Scripts.OnCreate, "\n"),
		"packages": strings.Join(cfg.Packages, "\n"), "bridge": cfg.Bridges[0].Name,
	} {
		if strings.Contains(value, "\r") {
			t.Errorf("%s carries a carriage return: %q", name, value)
		}
	}
}

func TestWorkspaceAbsoluteIsPosix(t *testing.T) {
	if cfg := loadBody(t, "name: api\nworkspace: /workspace\n"); cfg.Workspace != "/workspace" {
		t.Errorf("Workspace = %q", cfg.Workspace)
	}
	if err := loadBodyErr(t, "name: api\nworkspace: workspace\n"); err == nil || !strings.Contains(err.Error(), "not an absolute path") {
		t.Errorf("workspace: workspace = %v, want the absolute path failure", err)
	}
}

func TestNonoPathsAreAbsoluteFromSlashOnEveryHost(t *testing.T) {
	loadBody(t, "name: api\nbackend: nono\npaths:\n  read:\n    - /opt/shared\n    - ~/.yarn\n")
	if err := loadBodyErr(t, "name: api\nbackend: nono\npaths:\n  read:\n    - shared\n"); err == nil {
		t.Error("a relative nono path was accepted")
	}
}

func TestParseExtraWorkspaceWindows(t *testing.T) {
	for entry, want := range map[string]ExtraWorkspace{
		`C:\data`:              {Host: `C:\data`, ReadOnly: true},
		`C:\data:rw`:           {Host: `C:\data`},
		`C:\data:/mnt/data`:    {Host: `C:\data`, Sandbox: "/mnt/data", ReadOnly: true},
		`C:/data:/mnt/data:rw`: {Host: `C:/data`, Sandbox: "/mnt/data"},
		`~\notes`:              {Host: `~\notes`, ReadOnly: true},
		`~/notes`:              {Host: `~/notes`, ReadOnly: true},
		`~`:                    {Host: `~`, ReadOnly: true},
		`d:\My Data:/mnt/d:ro`: {Host: `d:\My Data`, Sandbox: "/mnt/d", ReadOnly: true},
	} {
		got, err := ParseExtraWorkspaceFor("windows", entry)
		if err != nil || got != want {
			t.Errorf("ParseExtraWorkspaceFor(windows, %q) = %+v, %v; want %+v", entry, got, err, want)
		}
	}
	for entry, want := range map[string]string{
		`data`:               "from a drive letter or ~",
		`C:\data:mnt`:        "is not a workspace mount",
		`C:\data:D:\mnt`:     "is not a workspace mount",
		`\\server\share\dir`: "from a drive letter or ~",
	} {
		_, err := ParseExtraWorkspaceFor("windows", entry)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("ParseExtraWorkspaceFor(windows, %q) = %v; want an error containing %q", entry, err, want)
		}
	}
}

func TestParseExtraWorkspaceUnixUnchanged(t *testing.T) {
	for entry, want := range map[string]ExtraWorkspace{
		"/data:/mnt/data:rw": {Host: "/data", Sandbox: "/mnt/data"},
		"~/x":                {Host: "~/x", ReadOnly: true},
	} {
		got, err := ParseExtraWorkspaceFor("linux", entry)
		if err != nil || got != want {
			t.Errorf("ParseExtraWorkspaceFor(linux, %q) = %+v, %v; want %+v", entry, got, err, want)
		}
	}
	for _, entry := range []string{`~\notes`, "data"} {
		if _, err := ParseExtraWorkspaceFor("linux", entry); err == nil {
			t.Errorf("ParseExtraWorkspaceFor(linux, %q) succeeded", entry)
		}
	}
}

func TestExtraWorkspaceHostPathExpandsWindowsHome(t *testing.T) {
	w := ExtraWorkspace{Host: `~\notes`}
	if got, want := w.HostPath("home"), filepath.Join("home", "notes"); got != want {
		t.Errorf("HostPath = %q, want %q", got, want)
	}
}

func TestAnotherSystemsAbsolutePathIsNotAConfigError(t *testing.T) {
	for goos, entries := range map[string]map[string]ExtraWorkspace{
		"windows": {
			"/opt/shared":           {Host: "/opt/shared", ReadOnly: true},
			"/opt/shared:/mnt/s:rw": {Host: "/opt/shared", Sandbox: "/mnt/s"},
		},
		"linux": {
			`C:\data`:              {Host: `C:\data`, ReadOnly: true},
			`C:\data:/mnt/data:rw`: {Host: `C:\data`, Sandbox: "/mnt/data"},
		},
	} {
		for entry, want := range entries {
			got, err := ParseExtraWorkspaceFor(goos, entry)
			if err != nil || got != want {
				t.Errorf("ParseExtraWorkspaceFor(%s, %q) = %+v, %v; want %+v", goos, entry, got, err, want)
			}
			if got.OnHost(goos) {
				t.Errorf("%q was taken for a directory a %s machine can have", entry, goos)
			}
		}
	}
	for goos, entry := range map[string]string{"windows": `C:\data`, "linux": "/data", "darwin": "~/data"} {
		w, err := ParseExtraWorkspaceFor(goos, entry)
		if err != nil || !w.OnHost(goos) {
			t.Errorf("%q on %s: OnHost = false, %v", entry, goos, err)
		}
	}
}
