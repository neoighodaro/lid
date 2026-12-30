//go:build !windows

package backend

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/neoighodaro/lid/internal/config"
)

func TestBranchDriftCountsWhatEachSideLacks(t *testing.T) {
	for _, tool := range []string{"git", "bash"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip("no " + tool)
		}
	}
	root := t.TempDir()
	host, clone := filepath.Join(root, "host"), filepath.Join(root, "it's a clone")
	gitIn(t, root, "init", "-q", "-b", "develop", host)
	gitIn(t, host, "commit", "-q", "--allow-empty", "-m", "base")
	gitIn(t, root, "clone", "-q", host, clone)

	cfg := &config.Config{Name: "api", ProjectDir: host, Clone: config.Clone{Enabled: true}}
	h := Host{Output: func(argv []string) ([]byte, error) {
		if argv[0] == "git" {
			return exec.Command(argv[0], argv[1:]...).CombinedOutput()
		}
		script := strings.ReplaceAll(argv[len(argv)-1], "cd "+shellQuote(host), "cd "+shellQuote(clone))
		return []byte(runSandboxScript(t, root, strings.ReplaceAll(script, sbxSource, host))), nil
	}}
	drift := func() Drift {
		t.Helper()
		d, ok := (sbx{}).BranchDrift(h, cfg)
		if !ok {
			t.Fatal("the branches were not compared")
		}
		return d
	}

	if d := drift(); d != (Drift{Branch: "develop"}) {
		t.Errorf("a fresh clone has drifted: %+v", d)
	}
	gitIn(t, host, "commit", "-q", "--allow-empty", "-m", "mine")
	gitIn(t, host, "commit", "-q", "--allow-empty", "-m", "mine too")
	if d := drift(); d != (Drift{Branch: "develop", Behind: 2}) {
		t.Errorf("drift = %+v, want 2 behind", d)
	}
	before := gitIn(t, clone, "for-each-ref")
	gitIn(t, clone, "commit", "-q", "--allow-empty", "-m", "the agent's")
	if d := drift(); d != (Drift{Branch: "develop", Behind: 2, Ahead: 1}) {
		t.Errorf("drift = %+v, want 2 behind and 1 ahead", d)
	}
	if after := gitIn(t, clone, "for-each-ref"); strings.Count(after, "\n") != strings.Count(before, "\n") {
		t.Errorf("comparing left refs behind:\n%s", after)
	}
}
