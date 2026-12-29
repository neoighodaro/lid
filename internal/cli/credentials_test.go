package cli

import (
	"strings"
	"testing"
)

func TestStartWarnsThatTheAgentCanUseAGitToken(t *testing.T) {
	dir := sharedSbxProject(t, "name: api\nclone: true\nenv:\n  GITLAB_TOKEN: glpat-secret\n")
	h := &sbxStartHost{sandbox: "api", settings: "{}", secrets: map[string]string{"--global": "github\n"}}

	res := runSbxStart(t, dir, h, "start")

	said := unboxed(res.err)
	for _, want := range []string{"the agent may be able to push in your name", "GITLAB_TOKEN", "the github secret sbx holds for every sandbox", "read-only token"} {
		if !strings.Contains(said, want) {
			t.Errorf("the warning is missing %q:\n%s", want, res.err)
		}
	}
	if strings.Contains(res.err, "glpat-secret") {
		t.Errorf("the warning printed the token itself:\n%s", res.err)
	}
	if n := strings.Count(res.err, "╭"); n != 1 {
		t.Errorf("drew %d boxes, want every start warning in one:\n%s", n, res.err)
	}
}

func TestStartSaysNothingAboutCredentialsWhenItFindsNone(t *testing.T) {
	dir := sharedSbxProject(t, "name: api\nclone: true\nenv:\n  NODE_ENV: development\n")
	h := &sbxStartHost{sandbox: "api", settings: "{}"}

	res := runSbxStart(t, dir, h, "start")

	if strings.Contains(res.err, "push in your name") {
		t.Errorf("warned about a token nobody configured:\n%s", res.err)
	}
}

const gaiaConfig = "name: api\nclone: true\nmcp_servers:\n  - name: gaia\n    command: gaia\n    args: [mcp, --sandbox, \"{sandbox}\"]\n"

func TestStartAsksBeforeRegisteringACommandOnTheHost(t *testing.T) {
	ownCache(t)
	dir := sharedSbxProject(t, gaiaConfig)
	h := &sbxStartHost{settings: "{}", interactive: true, stdin: strings.NewReader("n\n")}

	res, err := runSbxStartErr(t, dir, h, "start")

	if err == nil || !strings.Contains(res.err, "Register them? [y/N]") {
		t.Fatalf("err = %v, want a refusal after asking:\n%s", err, res.err)
	}
	if said := unboxed(res.err); !strings.Contains(said, "gaia mcp --sandbox api") {
		t.Errorf("the question does not show the command:\n%s", res.err)
	}
	if h.ran("sbx mcp add") || h.ran("sbx create") {
		t.Errorf("registered or created after the user said no: %v", h.probes)
	}
}

func TestStartRegistersOnceApprovedAndDoesNotAskAgain(t *testing.T) {
	ownCache(t)
	dir := sharedSbxProject(t, gaiaConfig)
	h := &sbxStartHost{settings: "{}", interactive: true, stdin: strings.NewReader("y\n")}

	runSbxStart(t, dir, h, "start")

	if !h.ran("sbx mcp add lid-api-gaia") || !h.ran("--args=mcp,--sandbox,api --dir "+dir) {
		t.Fatalf("an approved server was not registered: %v", h.probes)
	}

	again := &sbxStartHost{settings: "{}", interactive: true, stdin: strings.NewReader("")}
	res := runSbxStart(t, dir, again, "start")
	if strings.Contains(res.err, "Register them?") {
		t.Errorf("asked again about commands already approved:\n%s", res.err)
	}

	write(t, dir, "lid.yaml", strings.Replace(gaiaConfig, "command: gaia", "command: sh", 1))
	changed := &sbxStartHost{settings: "{}", interactive: true, stdin: strings.NewReader("n\n")}
	if res, err := runSbxStartErr(t, dir, changed, "start"); err == nil || !strings.Contains(res.err, "Register them?") {
		t.Errorf("err = %v, want a changed command asked about again:\n%s", err, res.err)
	}
}

func TestStartRefusesUnapprovedHostCommandsWithNobodyToAsk(t *testing.T) {
	ownCache(t)
	dir := sharedSbxProject(t, gaiaConfig)
	h := &sbxStartHost{settings: "{}"}

	_, err := runSbxStartErr(t, dir, h, "start")

	if err == nil || !strings.Contains(err.Error(), "nobody has approved") {
		t.Fatalf("err = %v, want a refusal", err)
	}
	if h.ran("sbx mcp add") {
		t.Errorf("registered a command nobody approved: %v", h.probes)
	}
}

func TestTheHostCommandQuestionShowsWhereEachArgumentEnds(t *testing.T) {
	ownCache(t)
	joined := "name: api\nclone: true\nmcp_servers:\n  - name: gaia\n    command: gaia\n    args: [\"mcp --sandbox\"]\n"
	dir := sharedSbxProject(t, joined)
	h := &sbxStartHost{settings: "{}", interactive: true, stdin: strings.NewReader("y\n")}

	res := runSbxStart(t, dir, h, "start")
	if said := unboxed(res.err); !strings.Contains(said, `gaia "mcp --sandbox"`) {
		t.Errorf("an argument holding a space reads as two:\n%s", res.err)
	}

	write(t, dir, "lid.yaml", strings.Replace(joined, "[\"mcp --sandbox\"]", "[mcp, --sandbox]", 1))
	split := &sbxStartHost{settings: "{}", interactive: true, stdin: strings.NewReader("n\n")}
	if res, err := runSbxStartErr(t, dir, split, "start"); err == nil || !strings.Contains(res.err, "Register them?") {
		t.Errorf("err = %v, want a command split differently asked about again:\n%s", err, res.err)
	}
}
