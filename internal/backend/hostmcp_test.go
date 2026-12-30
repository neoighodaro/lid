package backend

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/neoighodaro/lid/internal/config"
)

const gaiaServer = "name: api\nmcp_servers:\n  - name: gaia\n    command: gaia\n    args: [mcp, --confirm-on-host, --sandbox, \"{sandbox}\"]\n"

// ownCache points os.UserCacheDir at a folder of the test's own.
func ownCache(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Setenv("LocalAppData", filepath.Join(home, "AppData"))
	cache, err := os.UserCacheDir()
	if err != nil {
		t.Fatal(err)
	}
	return cache
}

func TestSbxRegistersItsOwnMCPServerUnderTheSandboxsName(t *testing.T) {
	f := &sbxFake{}
	cfg := sbxCfg(t, "clone: true\n"+gaiaServer)

	if _, err := Get(config.BackendSbx).Provision(f.host(), cfg, Options{}); err != nil {
		t.Fatalf("Provision: %v", err)
	}

	program, err := filepath.Abs("/usr/local/bin/gaia")
	if err != nil {
		t.Fatal(err)
	}
	if !f.ran("sbx mcp add lid-api-gaia --command " + program + " --args=mcp,--confirm-on-host,--sandbox,api --dir " + cfg.ProjectDir) {
		t.Errorf("calls:\n%s\nwant the server registered with the sandbox's name filled in", f.lines())
	}
	if !f.ran("sbx create", "--static-mcp lid-api-gaia ") {
		t.Errorf("calls:\n%s\nwant the sandbox created with the server it registered", f.lines())
	}
	if f.ran("sbx mcp rm") {
		t.Errorf("calls:\n%s\nremoved a registration that was not there", f.lines())
	}
}

func TestSbxReplacesARegistrationLeftByAnEarlierSandbox(t *testing.T) {
	ownCache(t)
	f := &sbxFake{mcp: []string{"lid-api-gaia", "context7"}}
	cfg := sbxCfg(t, gaiaServer+"mcp:\n  - context7\n")

	if _, err := Get(config.BackendSbx).Provision(f.host(), cfg, Options{}); err != nil {
		t.Fatalf("Provision: %v", err)
	}

	lines := f.lines()
	rm, add := strings.Index(lines, "sbx mcp rm --force lid-api-gaia"), strings.Index(lines, "sbx mcp add lid-api-gaia")
	if rm < 0 || add < rm {
		t.Errorf("calls:\n%s\nwant the old registration removed before the new one is added", lines)
	}
	if !f.ran("sbx create", "--static-mcp context7,lid-api-gaia ") {
		t.Errorf("calls:\n%s\nwant both the listed server and lid's own", lines)
	}
}

func TestSbxCopiesIncludedFilesBeforeOnCreateScriptsRun(t *testing.T) {
	f := &sbxFake{}
	cfg := sbxCfg(t, "name: api\nclone:\n  enabled: true\n  include:\n    - .env\n    - storage/oauth key.pem\nscripts:\n  on_create:\n    - pnpm install\n")

	if _, err := Get(config.BackendSbx).Provision(f.host(), cfg, Options{}); err != nil {
		t.Fatalf("Provision: %v", err)
	}

	lines := f.lines()
	create, copied, script := strings.Index(lines, "sbx create"), strings.Index(lines, "for f in '.env' 'storage/oauth key.pem'"), strings.Index(lines, "pnpm install")
	if create < 0 || copied < create || script < copied {
		t.Errorf("calls:\n%s\nwant the files copied after the sandbox exists and before on_create", lines)
	}
	if !strings.Contains(lines, "src='/run/sandbox/source'") {
		t.Errorf("calls:\n%s\nwant the files read from the sandbox's read-only copy of the host repository", lines)
	}
}

func TestSbxCopiesNoFilesIntoASharedProject(t *testing.T) {
	f := &sbxFake{}
	cfg := sbxCfg(t, "name: api\nclone:\n  include:\n    - .env\n")

	if _, err := Get(config.BackendSbx).Provision(f.host(), cfg, Options{}); err != nil {
		t.Fatalf("Provision: %v", err)
	}

	if f.ran("/run/sandbox/source") {
		t.Errorf("calls:\n%s\na shared project already has its ignored files", f.lines())
	}
}

func TestSbxFindsTheGitCredentialsTheAgentCanUse(t *testing.T) {
	f := &sbxFake{secretScopes: []string{"--sandbox api"}}
	cfg := sbxCfg(t, "name: api\nenv:\n  GITLAB_TOKEN: glpat-x\n  GH_TOKEN: \"\"\n  NODE_ENV: development\n  API_KEY: abc\n")

	found := strings.Join(Get(config.BackendSbx).(CredentialFinder).GitCredentials(f.host(), cfg), "\n")

	for _, want := range []string{"GITLAB_TOKEN", "the github secret sbx holds for the api sandbox"} {
		if !strings.Contains(found, want) {
			t.Errorf("found:\n%s\nwant %q", found, want)
		}
	}
	for _, not := range []string{"GH_TOKEN", "NODE_ENV", "API_KEY", "every sandbox", "glpat-x"} {
		if strings.Contains(found, not) {
			t.Errorf("found:\n%s\nwant nothing about %q", found, not)
		}
	}
}

func TestSbxFindsNoCredentialsWhenThereAreNone(t *testing.T) {
	f := &sbxFake{hash: "github"}
	cfg := sbxCfg(t, "name: api\n")

	if found := Get(config.BackendSbx).(CredentialFinder).GitCredentials(f.host(), cfg); len(found) != 0 {
		t.Errorf("found %v, want nothing", found)
	}
}

func TestSbxRefusesAnMCPServerWhoseProgramIsInTheProject(t *testing.T) {
	f := &sbxFake{}
	cfg := sbxCfg(t, "name: api\n")
	ownCache(t)
	cfg.MCPServers = []config.MCPServer{{Name: "gaia", Command: filepath.Join(cfg.ProjectDir, "bin", "gaia")}}

	_, err := Get(config.BackendSbx).Provision(f.host(), cfg, Options{})

	if err == nil || !strings.Contains(err.Error(), "a folder the agent works in") {
		t.Fatalf("err = %v, want a refusal", err)
	}
	if f.ran("sbx mcp add") {
		t.Errorf("calls:\n%s\nregistered a program the agent can rewrite", f.lines())
	}
}

func TestSbxRefusesAProgramReachedThroughALinkInTheProject(t *testing.T) {
	outside := filepath.Join(t.TempDir(), "gaia")
	if err := os.WriteFile(outside, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, clone := range []string{"", "clone: true\n"} {
		ownCache(t)
		f := &sbxFake{}
		cfg := sbxCfg(t, "name: api\n"+clone)
		link := filepath.Join(cfg.ProjectDir, "gaia")
		if err := os.Symlink(outside, link); err != nil {
			t.Fatal(err)
		}
		cfg.MCPServers = []config.MCPServer{{Name: "gaia", Command: link}}

		if _, err := Get(config.BackendSbx).Provision(f.host(), cfg, Options{}); err == nil {
			t.Errorf("clone %q: registered a link in the project that points outside it today", clone)
		}
	}
}

func TestSbxStartsAServerOutsideAProjectTheAgentCanWriteTo(t *testing.T) {
	cache := ownCache(t)
	f := &sbxFake{}
	cfg := sbxCfg(t, "name: api\nmcp_servers:\n  - name: gaia\n    command: gaia\n    args: [mcp, --project, \"{project}\"]\n")

	if _, err := Get(config.BackendSbx).Provision(f.host(), cfg, Options{}); err != nil {
		t.Fatalf("Provision: %v", err)
	}

	if !f.ran("sbx mcp add lid-api-gaia", "--args=mcp,--project,"+cfg.ProjectDir+" --dir "+filepath.Join(cache, "lid", "mcp-cwd")) {
		t.Errorf("calls:\n%s\nwant the server told the project's path and started in a folder of lid's own", f.lines())
	}
}

func TestSbxRefusesToHandAServerAFileTheAgentCanWrite(t *testing.T) {
	for _, arg := range []string{"%s/server.js", "--config=%s/gaia.json"} {
		ownCache(t)
		f := &sbxFake{}
		cfg := sbxCfg(t, "name: api\n")
		cfg.MCPServers = []config.MCPServer{{Name: "gaia", Command: "node", Args: []string{strings.Replace(arg, "%s", "{project}", 1)}}}

		_, err := Get(config.BackendSbx).Provision(f.host(), cfg, Options{})

		if err == nil || !strings.Contains(err.Error(), "the agent can write to") {
			t.Errorf("arg %q: err = %v, want a refusal", arg, err)
		}

		cfg.Clone.Enabled = true
		if _, err := Get(config.BackendSbx).Provision(f.host(), cfg, Options{}); err != nil {
			t.Errorf("arg %q in a clone, which the agent cannot write to: %v", arg, err)
		}
	}
}

func TestSbxTellsAServerWhetherItsSandboxIsAClone(t *testing.T) {
	for clone, want := range map[string]string{"": "shared", "clone: true\n": "clone"} {
		ownCache(t)
		f := &sbxFake{}
		cfg := sbxCfg(t, "name: api\n"+clone+"mcp_servers:\n  - name: gaia\n    command: gaia\n    args: [mcp, --mode, \"{mode}\"]\n")

		if _, err := Get(config.BackendSbx).Provision(f.host(), cfg, Options{}); err != nil {
			t.Fatalf("Provision: %v", err)
		}
		if !f.ran("sbx mcp add lid-api-gaia", "--args=mcp,--mode,"+want+" ") {
			t.Errorf("calls:\n%s\nwant the server told the sandbox is %s", f.lines(), want)
		}
	}
}
