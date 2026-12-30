package cli

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/neoighodaro/lid/internal/hostos"
)

const sharedProjectWarning = "can write to this folder on your machine"

func unboxed(s string) string {
	return strings.Join(strings.Fields(strings.ReplaceAll(s, "│", " ")), " ")
}

// names reports whether s holds path, which a box may have wrapped.
func names(s, path string) bool {
	return strings.Contains(strings.ReplaceAll(unboxed(s), " ", ""), strings.ReplaceAll(path, " ", ""))
}

func TestStartWarnsLoudlyThatTheSandboxSharesTheProject(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "lid.yaml", "name: api\n")
	h := &sbxStartHost{sandbox: "api", settings: "{}"}

	res := runSbxStart(t, dir, h, "start")

	if !strings.Contains(res.err, sharedProjectWarning) {
		t.Fatalf("nothing says the sandbox writes to the host's copy:\n%s", res.err)
	}
	if said := unboxed(res.err); !strings.Contains(said, "clone: true") || !strings.Contains(said, "lid.yaml") {
		t.Errorf("the warning does not say how to close the hole:\n%s", res.err)
	}
	if !strings.Contains(res.err, "╭") {
		t.Errorf("the warning is not boxed, so it reads like any other note:\n%s", res.err)
	}
	if strings.Contains(res.out, sharedProjectWarning) {
		t.Errorf("the warning leaked into stdout:\n%s", res.out)
	}
	if h.argv == nil {
		t.Error("the warning stopped the agent from launching")
	}
}

func TestStartStaysQuietAboutSharingWhenTheSandboxWorksOnAClone(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "lid.yaml", "name: api\nclone: true\n")
	h := &sbxStartHost{sandbox: "api", settings: "{}"}

	res := runSbxStart(t, dir, h, "start")

	if strings.Contains(res.err, sharedProjectWarning) {
		t.Errorf("warned about a shared folder the clone does not share:\n%s", res.err)
	}
}

func TestStartWarnsThatNonoRunsInTheProjectItself(t *testing.T) {
	dir := nonoProject(t)

	res, err := runStart(t, dir, &startHost{}, "start")
	if err != nil {
		t.Fatalf("start: %v", err)
	}

	if !strings.Contains(res.err, sharedProjectWarning) {
		t.Fatalf("nothing says the agent writes to the project:\n%s", res.err)
	}
	if said := unboxed(res.err); !strings.Contains(said, "sbx") || !strings.Contains(said, "clone: true") {
		t.Errorf("the warning does not name the setup that avoids it:\n%s", res.err)
	}
}

func TestStartPrintDoesNotWarnAboutSharing(t *testing.T) {
	dir := nonoProject(t)

	res, err := runStart(t, dir, &startHost{}, "start", "--print")
	if err != nil {
		t.Fatalf("start --print: %v", err)
	}

	if strings.Contains(res.err, sharedProjectWarning) {
		t.Errorf("--print starts nothing, yet warned:\n%s", res.err)
	}
}

func ownCache(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Setenv("LocalAppData", filepath.Join(home, "AppData"))
}

func sharedSbxProject(t *testing.T, config string) string {
	t.Helper()
	dir := t.TempDir()
	write(t, dir, "lid.yaml", config)
	return dir
}

func TestStartAsksBeforeSharingTheProjectAndStopsOnNo(t *testing.T) {
	ownCache(t)
	dir := sharedSbxProject(t, "name: api\n")
	h := &sbxStartHost{sandbox: "api", settings: "{}", interactive: true, stdin: strings.NewReader("n\n")}

	res := runSbxStart(t, dir, h, "start")

	if !strings.Contains(res.err, "Continue? [y/N]") {
		t.Fatalf("did not ask:\n%s", res.err)
	}
	if h.argv != nil {
		t.Errorf("launched %v after the user said no", h.argv)
	}
}

func TestStartAsksOnceThenOnlyWarns(t *testing.T) {
	ownCache(t)
	dir := sharedSbxProject(t, "name: api\n")
	h := &sbxStartHost{sandbox: "api", settings: "{}", interactive: true, stdin: strings.NewReader("y\n")}
	if res := runSbxStart(t, dir, h, "start"); h.argv == nil {
		t.Fatalf("a yes did not start the agent:\n%s", res.err)
	}

	again := &sbxStartHost{sandbox: "api", settings: "{}", interactive: true, stdin: strings.NewReader("")}
	res := runSbxStart(t, dir, again, "start")

	if strings.Contains(res.err, "Continue? [y/N]") {
		t.Errorf("asked again about folders already accepted:\n%s", res.err)
	}
	if !strings.Contains(res.err, sharedProjectWarning) {
		t.Errorf("an accepted warning went quiet:\n%s", res.err)
	}
	if again.argv == nil {
		t.Error("did not start on folders already accepted")
	}
}

func TestStartAsksAgainWhenAnotherFolderBecomesWritable(t *testing.T) {
	ownCache(t)
	extra := t.TempDir()
	dir := sharedSbxProject(t, "name: api\n")
	h := &sbxStartHost{sandbox: "api", settings: "{}", interactive: true, stdin: strings.NewReader("y\n")}
	runSbxStart(t, dir, h, "start")

	write(t, dir, "lid.yaml", "name: api\nextra_workspaces:\n  - "+extra+":rw\n")
	again := &sbxStartHost{sandbox: "api", settings: "{}", interactive: true, stdin: strings.NewReader("n\n")}
	res := runSbxStart(t, dir, again, "start")

	if !strings.Contains(res.err, "Continue? [y/N]") {
		t.Errorf("a new writable folder rode in on the old answer:\n%s", res.err)
	}
}

func TestStartWarnsAboutAWritableExtraWorkspaceEvenOnAClone(t *testing.T) {
	t.Cleanup(hostos.Set(runtime.GOOS))
	extra := t.TempDir()
	readOnly := t.TempDir()
	dir := sharedSbxProject(t, "name: api\nclone: true\nextra_workspaces:\n  - "+extra+":rw\n  - "+readOnly+"\n")
	h := &sbxStartHost{sandbox: "api", settings: "{}"}

	res := runSbxStart(t, dir, h, "start")

	said := unboxed(res.err)
	if !strings.Contains(said, sharedProjectWarning) || !names(res.err, extra) {
		t.Fatalf("nothing names the writable mount:\n%s", res.err)
	}
	if names(res.err, readOnly) || names(res.err, dir) {
		t.Errorf("named a folder the agent cannot write to:\n%s", res.err)
	}
	if !strings.Contains(said, "':rw'") {
		t.Errorf("the warning does not say how to close the hole:\n%s", res.err)
	}
}

func TestStartNamesEveryFolderANonoAgentCanWriteTo(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "lid.yaml", "name: lid\nbackend: nono\npaths:\n  allow:\n    - ~/.cache/my-tool\n")

	res, err := runStart(t, dir, &startHost{}, "start")
	if err != nil {
		t.Fatalf("start: %v", err)
	}

	said := unboxed(res.err)
	if !strings.Contains(said, "these folders") || !strings.Contains(said, "~/.cache/my-tool") {
		t.Errorf("the warning leaves out a paths.allow grant:\n%s", res.err)
	}
}

func TestShellWarnsThatTheSandboxSharesTheProject(t *testing.T) {
	dir := sharedSbxProject(t, "name: api\n")
	h := &sbxStartHost{sandbox: "api", settings: "{}"}

	res := runSbxStart(t, dir, h, "shell")

	if !strings.Contains(res.err, sharedProjectWarning) {
		t.Errorf("lid shell opened a shared sandbox without a word:\n%s", res.err)
	}
}

func TestTheWarningPointsAtTheSbxSectionWhenTheConfigHasSections(t *testing.T) {
	dir := sharedSbxProject(t, "name: api\nbackends:\n  sbx:\n    packages: [jq]\n  nono:\n    audit: true\n")
	h := &sbxStartHost{sandbox: "api", settings: "{}"}

	res := runSbxStart(t, dir, h, "start")

	if said := unboxed(res.err); !strings.Contains(said, "'clone: true' under backends.sbx in lid.yaml") {
		t.Errorf("the fix would put clone where the nono section also reads it:\n%s", res.err)
	}
}
