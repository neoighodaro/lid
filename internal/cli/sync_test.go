package cli

import (
	"strings"
	"testing"
	"time"

	"github.com/neoighodaro/lid/internal/backend"
	"github.com/neoighodaro/lid/internal/config"
)

const syncedPrefix = "refs/lid/api/20261229-101500"

func cloneProject(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	write(t, dir, "lid.yaml", "name: api\nclone: true\n")
	return dir
}

func (h *sbxStartHost) fetches() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	var fetches []string
	for _, probe := range h.probes {
		if probe[0] == "git" && strings.Contains(strings.Join(probe, " "), " fetch ") {
			fetches = append(fetches, strings.Join(probe, " "))
		}
	}
	return fetches
}

func TestSyncFetchesTheSandboxesBranchesAndItsUncommittedWork(t *testing.T) {
	dir := cloneProject(t)
	h := &sbxStartHost{sandbox: "api", settings: "{}"}

	res := runSbxStart(t, dir, h, "sync")

	fetches := strings.Join(h.fetches(), "\n")
	for _, want := range []string{
		"git -C " + dir + " -c fetch.fsckObjects=true fetch",
		"sandbox-api +refs/heads/*:" + syncedPrefix + "/heads/*",
		"sandbox-api +refs/lid/wip:" + syncedPrefix + "/wip",
	} {
		if !strings.Contains(fetches, want) {
			t.Errorf("no fetch with %q:\n%s", want, fetches)
		}
	}
	if !strings.Contains(res.err, syncedPrefix) {
		t.Errorf("nothing says where the work went:\n%s", res.err)
	}
}

func TestSyncNeverMovesTheUsersOwnRefs(t *testing.T) {
	dir := cloneProject(t)
	h := &sbxStartHost{sandbox: "api", settings: "{}"}

	runSbxStart(t, dir, h, "sync")

	for _, fetch := range h.fetches() {
		refspec := fetch[strings.LastIndex(fetch, " ")+1:]
		_, dst, _ := strings.Cut(refspec, ":")
		if !strings.HasPrefix(dst, "refs/lid/api/") {
			t.Errorf("fetched into %q, outside lid's own refs: %s", dst, fetch)
		}
		for _, flag := range []string{"fetch.fsckObjects=true", "--no-tags", "--no-write-fetch-head", "--no-recurse-submodules"} {
			if !strings.Contains(fetch, flag) {
				t.Errorf("fetch without %s: %s", flag, fetch)
			}
		}
	}
}

func TestSyncRefusesAProjectThatIsNotAClone(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "lid.yaml", "name: api\n")
	h := &sbxStartHost{sandbox: "api", settings: "{}"}

	_, err := runSbxStartErr(t, dir, h, "sync")

	if err == nil || !strings.Contains(err.Error(), "nothing to copy out") {
		t.Errorf("sync of a shared project = %v, want it to say there is nothing to copy", err)
	}
	if len(h.fetches()) > 0 {
		t.Errorf("fetched anyway: %v", h.fetches())
	}
}

func TestStartSyncsAClonesWorkWhenTheSessionEnds(t *testing.T) {
	dir := cloneProject(t)
	h := &sbxStartHost{sandbox: "api", settings: "{}"}

	res := runSbxStart(t, dir, h, "start")

	if len(h.fetches()) == 0 {
		t.Fatalf("the session ended with the work still only in the sandbox: %v", h.probes)
	}
	if !strings.Contains(res.err, syncedPrefix) {
		t.Errorf("nothing says where the work went:\n%s", res.err)
	}
}

func TestStartSyncsAClonesWorkWhileTheSessionRuns(t *testing.T) {
	old := syncEvery
	syncEvery = func(*config.Config) time.Duration { return 5 * time.Millisecond }
	t.Cleanup(func() { syncEvery = old })

	dir := cloneProject(t)
	h := &sbxStartHost{sandbox: "api", settings: "{}"}
	during := 0
	h.onAttach = func([]string) error {
		deadline := time.Now().Add(2 * time.Second)
		for len(h.fetches()) == 0 && time.Now().Before(deadline) {
			time.Sleep(time.Millisecond)
		}
		during = len(h.fetches())
		return nil
	}

	runSbxStart(t, dir, h, "start")

	if during == 0 {
		t.Error("nothing was copied out while the session was running")
	}
}

func TestStartDoesNotSyncASharedProject(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "lid.yaml", "name: api\n")
	h := &sbxStartHost{sandbox: "api", settings: "{}"}

	runSbxStart(t, dir, h, "start")

	if len(h.fetches()) > 0 {
		t.Errorf("fetched from a sandbox that works in the project itself: %v", h.fetches())
	}
}

func TestStartSaysSoWhenTheWorkCouldNotBeCopiedOut(t *testing.T) {
	dir := cloneProject(t)
	h := &sbxStartHost{sandbox: "api", settings: "{}", noRemote: true}

	res := runSbxStart(t, dir, h, "start")

	if !strings.Contains(res.err, "cannot fetch the agent's commits") {
		t.Errorf("a failed sync went unreported:\n%s", res.err)
	}
}

func TestRebuildCopiesTheWorkOutBeforeReplacingAClone(t *testing.T) {
	dir := cloneProject(t)
	h := &sbxStartHost{sandbox: "api", settings: "{}"}
	fetchedBeforeRemoval := false
	h.onExec = func(argv []string) {
		if strings.HasPrefix(strings.Join(argv, " "), "sbx rm") {
			fetchedBeforeRemoval = len(h.fetches()) > 0
		}
	}

	runSbxStart(t, dir, h, "start", "--rebuild")

	if !h.ran("sbx rm") {
		t.Fatalf("--rebuild left the old sandbox standing: %v", h.probes)
	}
	if !fetchedBeforeRemoval {
		t.Error("the sandbox was removed before its work was copied out")
	}
}

func TestRebuildKeepsACloneWhoseWorkCouldNotBeCopiedOut(t *testing.T) {
	dir := cloneProject(t)
	h := &sbxStartHost{sandbox: "api", settings: "{}", noRemote: true}

	res := runSbxStart(t, dir, h, "start", "--rebuild")

	if h.ran("sbx rm") {
		t.Errorf("removed a sandbox holding work nobody has a copy of: %v", h.probes)
	}
	if !strings.Contains(res.err, "Replace it anyway? [y/N]") {
		t.Errorf("did not ask before giving up the work:\n%s", res.err)
	}
}

func TestRebuildGoesAheadOnAYesWhenTheWorkCouldNotBeCopiedOut(t *testing.T) {
	dir := cloneProject(t)
	h := &sbxStartHost{sandbox: "api", settings: "{}", noRemote: true, stdin: strings.NewReader("y\n")}

	runSbxStart(t, dir, h, "start", "--rebuild")

	if !h.ran("sbx rm") {
		t.Errorf("a yes did not replace the sandbox: %v", h.probes)
	}
}

func TestAHungSandboxCannotHangTheSync(t *testing.T) {
	old := backend.SyncTimeout
	backend.SyncTimeout = 50 * time.Millisecond
	t.Cleanup(func() { backend.SyncTimeout = old })

	dir := cloneProject(t)
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	h := &sbxStartHost{sandbox: "api", settings: "{}"}
	h.hang = release

	done := make(chan error, 1)
	go func() {
		_, err := runSbxStartErr(t, dir, h, "sync")
		done <- err
	}()

	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "did not answer in time") {
			t.Errorf("sync against a hung sandbox = %v, want it to say the sandbox did not answer", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("lid sync hung along with the sandbox")
	}
}

func TestTheSyncIntervalComesFromTheConfig(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "lid.yaml", "name: api\nclone: true\nclone_sync_interval: 2m\n")
	cfg, err := config.Load(dir, "")
	if err != nil {
		t.Fatal(err)
	}

	if got := syncEvery(cfg); got != 2*time.Minute {
		t.Errorf("syncing every %s, want the configured 2m", got)
	}
}
