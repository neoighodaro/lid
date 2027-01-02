package backend

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

// pruneFake answers the listings 'lid prune' reads. Its defaults are a real
// machine: two sandboxes running, one stopped, and nothing orphaned.
type pruneFake struct {
	// lists answers each 'sbx ls --json' in turn; the last one repeats.
	lists     []string
	templates string
	mcp       string
	images    string
	// labelled maps a label value to the IDs of the images that carry it.
	labelled   map[string]string
	dangling   string
	containers string
	noSbx      bool
	// fail holds the start of each command that fails.
	fail  []string
	calls []string
	// before runs ahead of every command.
	before func(line string)
}

const pruneSandboxes = `[
  {"name": "cloo", "id": "a6b83d07", "agent": "claude", "status": "running"},
  {"name": "dotfiles", "id": "24124345", "agent": "claude", "status": "stopped"},
  {"name": "lid", "id": "8be6ef58", "agent": "claude", "status": "running"}
]`

const pruneTemplates = `[
  {"id": "sha256:189", "repository": "docker.io/library/cloo-sandbox", "tag": "latest"},
  {"id": "sha256:f4b", "repository": "docker.io/library/dotfiles-sandbox", "tag": "latest"},
  {"id": "sha256:adc", "repository": "docker.io/library/lid-sandbox", "tag": "latest"},
  {"id": "sha256:f4b", "repository": "docker.io/library/sandbox-kit-assembled", "tag": "416c36eeca123e23"}
]`

const pruneImages = "cloo-sandbox\tlatest\tsha256:189\n" +
	"dotfiles-sandbox\tlatest\tsha256:f4b\n" +
	"lid-sandbox\tlatest\tsha256:adc\n"

func newPruneFake() *pruneFake {
	return &pruneFake{lists: []string{pruneSandboxes}, templates: pruneTemplates, images: pruneImages}
}

func (f *pruneFake) host() Host {
	return Host{
		LookPath: func(name string) (string, error) {
			if f.noSbx {
				return "", errors.New("executable file not found in $PATH")
			}
			return "/usr/local/bin/" + name, nil
		},
		Output: func(argv []string) ([]byte, error) {
			line := strings.Join(argv, " ")
			if f.before != nil {
				f.before(line)
			}
			f.calls = append(f.calls, line)
			for _, prefix := range f.fail {
				if strings.HasPrefix(line, prefix) {
					return []byte("it broke\n"), errors.New("exit status 1")
				}
			}
			switch {
			case line == "sbx ls --json":
				out := f.lists[0]
				if len(f.lists) > 1 {
					f.lists = f.lists[1:]
				}
				return []byte(out), nil
			case line == "sbx template ls --json":
				return []byte(f.templates), nil
			case line == "sbx mcp ls --quiet":
				return []byte(f.mcp), nil
			case strings.HasPrefix(line, "docker image ls") && strings.Contains(line, "dangling=true"):
				return []byte(f.dangling), nil
			case strings.HasPrefix(line, "docker image ls") && strings.Contains(line, "label=dev.lid.sandbox="):
				_, rest, _ := strings.Cut(line, "label=dev.lid.sandbox=")
				return []byte(f.labelled[strings.Fields(rest)[0]]), nil
			case strings.HasPrefix(line, "docker image ls"):
				return []byte(f.images), nil
			case strings.HasPrefix(line, "docker container ls --all"):
				return []byte(f.containers), nil
			}
			return nil, nil
		},
	}
}

func (f *pruneFake) ran(prefix string) bool {
	return slices.ContainsFunc(f.calls, func(call string) bool { return strings.HasPrefix(call, prefix) })
}

func writeTar(t *testing.T, name string, age time.Duration) string {
	t.Helper()
	path := sbxTarPath(name)
	if err := os.WriteFile(path, []byte("image"), 0o600); err != nil {
		t.Fatal(err)
	}
	then := time.Now().Add(-age)
	if err := os.Chtimes(path, then, then); err != nil {
		t.Fatal(err)
	}
	return path
}

func itemKeys(items []PruneItem) []string {
	keys := make([]string, 0, len(items))
	for _, item := range items {
		keys = append(keys, string(item.Kind)+" "+filepath.Base(item.Ref))
	}
	return keys
}

func planned(t *testing.T, f *pruneFake, full bool) PrunePlan {
	t.Helper()
	plan, err := PlanPrune(f.host(), full)
	if err != nil {
		t.Fatalf("PlanPrune: %v", err)
	}
	return plan
}

func TestPlanPruneDefault(t *testing.T) {
	ownTempDir(t)
	for _, name := range []string{"cloo", "dotfiles", "lid"} {
		writeTar(t, name, 2*time.Hour)
	}
	plan := planned(t, newPruneFake(), false)
	want := []string{
		"image tarball cloo-sandbox.tar", "image tarball dotfiles-sandbox.tar", "image tarball lid-sandbox.tar",
		"Docker image cloo-sandbox:latest", "Docker image dotfiles-sandbox:latest", "Docker image lid-sandbox:latest",
	}
	if got := itemKeys(plan.Items); !reflect.DeepEqual(got, want) {
		t.Errorf("items = %q\nwant %q", got, want)
	}
	if plan.Items[0].Size != int64(len("image")) {
		t.Errorf("tar size = %d", plan.Items[0].Size)
	}
	if len(plan.Busy)+len(plan.Unproven)+len(plan.Warnings) != 0 {
		t.Errorf("unexpected notes: %+v", plan)
	}
}

func TestPlanPruneFull(t *testing.T) {
	ownTempDir(t)
	f := newPruneFake()
	f.mcp = "lid-dotfiles-db\nlid-cloo-db\n"
	plan := planned(t, f, true)
	if plan.Items[0].Kind != PruneSandbox || plan.Items[0].Ref != "dotfiles" {
		t.Errorf("first item = %+v, want the dotfiles sandbox", plan.Items[0])
	}
	want := []string{
		"sandbox dotfiles",
		"Docker image cloo-sandbox:latest", "Docker image dotfiles-sandbox:latest", "Docker image lid-sandbox:latest",
		"sbx image dotfiles-sandbox:latest", "MCP server lid-dotfiles-db",
	}
	if got := itemKeys(plan.Items); !reflect.DeepEqual(got, want) {
		t.Errorf("items = %q\nwant %q", got, want)
	}
	if ref := plan.Items[4].Ref; ref != "docker.io/library/dotfiles-sandbox:latest" {
		t.Errorf("sbx image ref = %q", ref)
	}
}

func TestPlanPruneTakesWhatAGoneSandboxLeft(t *testing.T) {
	ownTempDir(t)
	f := &pruneFake{
		lists:     []string{pruneSandboxes},
		templates: `[{"repository": "docker.io/library/old-sandbox", "tag": "latest"}]`,
		mcp:       "github\nlid-old-db\n",
	}
	want := []string{"sbx image old-sandbox:latest", "MCP server lid-old-db"}
	if got := itemKeys(planned(t, f, false).Items); !reflect.DeepEqual(got, want) {
		t.Errorf("items = %q, want %q", got, want)
	}
}

func TestPlanPruneReadsDashedNames(t *testing.T) {
	ownTempDir(t)
	f := &pruneFake{
		lists:     []string{`[{"name": "my-api", "status": "running"}]`},
		templates: `[]`,
		mcp:       "lid-my-api-db\nlid-my-db\n",
	}
	want := []string{"MCP server lid-my-db"}
	if got := itemKeys(planned(t, f, false).Items); !reflect.DeepEqual(got, want) {
		t.Errorf("items = %q, want %q", got, want)
	}
}

func TestPlanPruneStopsWhenSandboxesCannotBeListed(t *testing.T) {
	for name, f := range map[string]*pruneFake{
		"exit error": {lists: []string{"[]"}, fail: []string{"sbx ls"}},
		"empty":      {lists: []string{""}},
		"prose":      {lists: []string{"No sandboxes"}},
		"null":       {lists: []string{"null"}},
		"null list":  {lists: []string{`{"sandboxes": null}`}},
		"no name":    {lists: []string{`[{"name": ""}]`}},
		"no sbx":     {lists: []string{"[]"}, noSbx: true},
	} {
		t.Run(name, func(t *testing.T) {
			ownTempDir(t)
			writeTar(t, "old", 2*time.Hour)
			f.templates, f.images = pruneTemplates, pruneImages
			plan, err := PlanPrune(f.host(), true)
			if err == nil {
				t.Error("no error")
			}
			if len(plan.Items) != 0 {
				t.Errorf("items = %q, want none", itemKeys(plan.Items))
			}
		})
	}
}

func TestPlanPruneAcceptsAnEmptyList(t *testing.T) {
	ownTempDir(t)
	f := newPruneFake()
	f.lists = []string{"[]"}
	got := itemKeys(planned(t, f, false).Items)
	if !slices.Contains(got, "sbx image cloo-sandbox:latest") {
		t.Errorf("items = %q, want cloo's sbx image", got)
	}
}

func TestPlanPruneSkipsAStartInProgress(t *testing.T) {
	ownTempDir(t)
	writeTar(t, "new", time.Minute)
	f := &pruneFake{
		lists:     []string{"[]"},
		templates: `[{"repository": "docker.io/library/new-sandbox", "tag": "latest"}]`,
		mcp:       "lid-new-db\n",
		images:    "new-sandbox\tlatest\tsha256:1\n",
	}
	plan := planned(t, f, true)
	if len(plan.Items) != 0 {
		t.Errorf("items = %q, want none", itemKeys(plan.Items))
	}
	if !reflect.DeepEqual(plan.Busy, []string{"new"}) {
		t.Errorf("busy = %q", plan.Busy)
	}
}

func TestPlanPruneMarksWhatItKnowsByNameOnly(t *testing.T) {
	ownTempDir(t)
	f := newPruneFake()
	f.lists = []string{`[{"name": "cloo", "status": "stopped"}, {"name": "dotfiles", "status": "stopped"}]`}
	// lid-sandbox was built FROM cloo-sandbox, so it carries cloo's label.
	f.labelled = map[string]string{"cloo": "sha256:189\nsha256:adc\n"}
	items := planned(t, f, true).Items
	if len(items) != 8 {
		t.Fatalf("items = %q, want 2 sandboxes, 3 Docker images and 3 sbx images", itemKeys(items))
	}
	for _, item := range items {
		if want := item.Sandbox != "cloo"; item.NameOnly != want {
			t.Errorf("%s %s: NameOnly = %v, want %v", item.Kind, item.Ref, item.NameOnly, want)
		}
	}
}

func TestPlanPruneIgnoresOtherImages(t *testing.T) {
	ownTempDir(t)
	f := &pruneFake{
		lists:     []string{"[]"},
		templates: `[{"repository": "docker.io/library/sandbox-kit-assembled", "tag": "416c"}, {"repository": "ghcr.io/me/x-sandbox", "tag": "latest"}]`,
		images:    "WARNING: a notice\nmy-app\tlatest\tsha256:1\napi-sandbox\tv2\tsha256:2\nghcr.io/me/x-sandbox\tlatest\tsha256:3\n",
		labelled:  map[string]string{"my-app": "sha256:1\n"},
	}
	if got := itemKeys(planned(t, f, false).Items); len(got) != 0 {
		t.Errorf("items = %q, want none", got)
	}
}

func TestPlanPruneTakesUntaggedLidImages(t *testing.T) {
	ownTempDir(t)
	f := &pruneFake{
		lists:      []string{"[]"},
		templates:  "[]",
		dangling:   "sha256:aaaaaaaaaaaaaaaa\nsha256:bbbbbbbbbbbbbbbb\nsha256:cccccccccccccccc\n",
		containers: "bbbbbbbbbbbb\nsha256:cccccccccccccccc\n",
	}
	want := []string{"Docker image sha256:aaaaaaaaaaaaaaaa"}
	if got := itemKeys(planned(t, f, false).Items); !reflect.DeepEqual(got, want) {
		t.Errorf("items = %q, want %q", got, want)
	}
}

func TestPlanPruneLeavesImagesAContainerUses(t *testing.T) {
	ownTempDir(t)
	f := newPruneFake()
	f.containers = "cloo-sandbox\ndotfiles-sandbox:latest\n"
	want := []string{"sandbox dotfiles", "Docker image lid-sandbox:latest", "sbx image dotfiles-sandbox:latest"}
	if got := itemKeys(planned(t, f, true).Items); !reflect.DeepEqual(got, want) {
		t.Errorf("items = %q, want %q", got, want)
	}
}

func TestPlanPruneWithoutDocker(t *testing.T) {
	ownTempDir(t)
	writeTar(t, "old", 2*time.Hour)
	f := newPruneFake()
	f.lists = []string{"[]"}
	f.fail = []string{"docker"}
	plan := planned(t, f, false)
	if len(plan.Warnings) != 1 {
		t.Errorf("warnings = %q, want one", plan.Warnings)
	}
	got := itemKeys(plan.Items)
	if !slices.Contains(got, "image tarball old-sandbox.tar") || !slices.Contains(got, "sbx image lid-sandbox:latest") {
		t.Errorf("items = %q, want the tarball and sbx's images", got)
	}
}

func TestPlanPruneWarnsWhenSbxCannotListTheRest(t *testing.T) {
	ownTempDir(t)
	f := newPruneFake()
	f.fail = []string{"sbx template ls", "sbx mcp ls"}
	plan := planned(t, f, true)
	if len(plan.Warnings) != 2 {
		t.Errorf("warnings = %q, want two", plan.Warnings)
	}
	if plan.Items[0].Ref != "dotfiles" {
		t.Errorf("items = %q, want dotfiles proven by its Docker image", itemKeys(plan.Items))
	}
}

func TestPlanPruneNamesSandboxesItCannotProve(t *testing.T) {
	ownTempDir(t)
	f := &pruneFake{lists: []string{`[{"name": "mine", "status": "Stopped"}, {"name": "odd", "status": "paused"}]`}, templates: "[]"}
	plan := planned(t, f, true)
	if !reflect.DeepEqual(plan.Unproven, []string{"mine"}) || len(plan.Items) != 0 {
		t.Errorf("unproven = %q, items = %q", plan.Unproven, itemKeys(plan.Items))
	}
	if plan := planned(t, f, false); len(plan.Unproven) != 0 {
		t.Errorf("unproven = %q without --full", plan.Unproven)
	}
}

// runPlan carries a plan out and returns what was reported against each item.
func runPlan(f *pruneFake, items ...PruneItem) (map[string]error, int) {
	reported := map[string]error{}
	failed := RunPrune(f.host(), PrunePlan{Items: items}, func(item PruneItem, err error) {
		reported[string(item.Kind)] = err
	})
	return reported, failed
}

var (
	pruneBox    = PruneItem{Kind: PruneSandbox, Sandbox: "dotfiles", Ref: "dotfiles"}
	pruneDocker = PruneItem{Kind: PruneDockerImage, Sandbox: "dotfiles", Ref: "dotfiles-sandbox:latest"}
	pruneSbx    = PruneItem{Kind: PruneSbxImage, Sandbox: "dotfiles", Ref: "docker.io/library/dotfiles-sandbox:latest"}
	pruneServer = PruneItem{Kind: PruneMCP, Sandbox: "dotfiles", Ref: "lid-dotfiles-db"}
)

func TestRunPruneRemovesEachKind(t *testing.T) {
	ownTempDir(t)
	tar := writeTar(t, "dotfiles", 2*time.Hour)
	f := &pruneFake{lists: []string{pruneSandboxes, "[]"}}
	reported, failed := runPlan(f, pruneBox, PruneItem{Kind: PruneTar, Sandbox: "dotfiles", Ref: tar}, pruneDocker, pruneSbx, pruneServer)
	if failed != 0 || len(reported) != 5 {
		t.Errorf("failed = %d, reported = %v", failed, reported)
	}
	for _, want := range []string{
		"sbx rm -f dotfiles",
		"docker image rm dotfiles-sandbox:latest",
		"sbx template rm --force docker.io/library/dotfiles-sandbox:latest",
		"sbx mcp rm --force lid-dotfiles-db",
	} {
		if !slices.Contains(f.calls, want) {
			t.Errorf("never ran %q\ncalls: %q", want, f.calls)
		}
	}
	if exists(tar) {
		t.Error("the tar is still there")
	}
}

func TestRunPruneCountsAMissingTarAsDone(t *testing.T) {
	ownTempDir(t)
	if _, failed := runPlan(&pruneFake{}, PruneItem{Kind: PruneTar, Sandbox: "old", Ref: sbxTarPath("old")}); failed != 0 {
		t.Errorf("failed = %d", failed)
	}
}

func TestRunPruneLeavesASandboxThatStarted(t *testing.T) {
	ownTempDir(t)
	f := &pruneFake{lists: []string{`[{"name": "dotfiles", "status": "running"}]`}}
	reported, failed := runPlan(f, pruneBox)
	if failed != 1 || reported["sandbox"] == nil || f.ran("sbx rm") {
		t.Errorf("failed = %d, reported = %v, calls = %q", failed, reported, f.calls)
	}
}

func TestRunPruneKeepsWhatAStuckSandboxNeeds(t *testing.T) {
	ownTempDir(t)
	f := &pruneFake{lists: []string{pruneSandboxes}, fail: []string{"sbx rm"}}
	if _, failed := runPlan(f, pruneBox, pruneDocker, pruneSbx, pruneServer); failed != 3 {
		t.Errorf("failed = %d, want 3", failed)
	}
	if f.ran("sbx template rm") || f.ran("sbx mcp rm") {
		t.Errorf("removed what the sandbox still needs: %q", f.calls)
	}
	if !f.ran("docker image rm") {
		t.Error("Docker's copy was kept")
	}
}

func TestRunPruneLeavesAStartThatBeganMeanwhile(t *testing.T) {
	ownTempDir(t)
	tar := writeTar(t, "dotfiles", time.Second)
	f := &pruneFake{lists: []string{"[]"}}
	_, failed := runPlan(f, PruneItem{Kind: PruneTar, Sandbox: "dotfiles", Ref: tar}, pruneDocker, pruneSbx, pruneServer)
	if failed != 4 || !exists(tar) {
		t.Errorf("failed = %d, tar there = %v", failed, exists(tar))
	}
	for _, call := range f.calls {
		if strings.Contains(call, " rm ") {
			t.Errorf("ran %q", call)
		}
	}
}

func TestRunPruneStopsTrustingAFailedListing(t *testing.T) {
	ownTempDir(t)
	f := &pruneFake{lists: []string{""}}
	if _, failed := runPlan(f, pruneBox, pruneSbx, pruneServer); failed != 3 {
		t.Errorf("failed = %d, want 3", failed)
	}
	if f.ran("sbx rm") || f.ran("sbx template rm") || f.ran("sbx mcp rm") {
		t.Errorf("removed something without knowing the sandboxes: %q", f.calls)
	}
}

func TestRunPruneCarriesOnAfterAFailure(t *testing.T) {
	ownTempDir(t)
	f := &pruneFake{fail: []string{"docker image rm dotfiles"}, dangling: "sha256:aaa\n"}
	_, failed := runPlan(f, pruneDocker, PruneItem{Kind: PruneDockerImage, Ref: "sha256:aaa"})
	if failed != 1 || !f.ran("docker image rm sha256:aaa") {
		t.Errorf("failed = %d, calls = %q", failed, f.calls)
	}
}

func TestRunPruneCountsAMissingSandboxAsDone(t *testing.T) {
	ownTempDir(t)
	f := &pruneFake{lists: []string{"[]"}}
	if _, failed := runPlan(f, pruneBox); failed != 0 || f.ran("sbx rm") {
		t.Errorf("failed = %d, calls = %q", failed, f.calls)
	}
}

func TestRunPruneLeavesAnUntaggedImageThatGotATag(t *testing.T) {
	for name, f := range map[string]*pruneFake{
		"tagged since":   {dangling: "sha256:bbb\n"},
		"cannot be read": {dangling: "sha256:aaa\n", fail: []string{"docker image ls"}},
	} {
		t.Run(name, func(t *testing.T) {
			ownTempDir(t)
			_, failed := runPlan(f, PruneItem{Kind: PruneDockerImage, Ref: "sha256:aaa"})
			if failed != 1 || f.ran("docker image rm") {
				t.Errorf("failed = %d, calls = %q", failed, f.calls)
			}
		})
	}
}

func TestPlanPruneSaysWhenItCouldNotCheckASandbox(t *testing.T) {
	for _, listing := range []string{"sbx template ls", "docker image ls"} {
		t.Run(listing, func(t *testing.T) {
			ownTempDir(t)
			f := &pruneFake{lists: []string{`[{"name": "mine", "status": "stopped"}]`}, templates: "[]", fail: []string{listing}}
			plan := planned(t, f, true)
			if !reflect.DeepEqual(plan.Unchecked, []string{"mine"}) || len(plan.Unproven) != 0 {
				t.Errorf("unchecked = %q, unproven = %q", plan.Unchecked, plan.Unproven)
			}
		})
	}
}
