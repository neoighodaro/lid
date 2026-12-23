package backend

import (
	"errors"
	"strings"
	"testing"
)

const mountDenied = "error: mount policy denied: /Users/me/api: fs:mount:read denied: denied by policy\n"

type policyFake struct {
	sbxFake
	stale     bool
	stuck     bool
	refreshes int
}

func (f *policyFake) host() Host {
	h := f.sbxFake.host()
	answer := h.Output
	h.Output = func(argv []string) ([]byte, error) {
		if strings.Join(argv, " ") == "sbx policy refresh" {
			f.refreshes++
			f.stale = f.stuck
			return nil, nil
		}
		if len(argv) > 1 && argv[1] == "exec" && f.stale {
			return []byte(mountDenied), errors.New("exit status 1")
		}
		return answer(argv)
	}
	return h
}

func TestSbxRefreshesAStalePolicyBeforeTheAgentStarts(t *testing.T) {
	cfg := sbxCfg(t, "name: api\nagent: claude-code\nmemory: remember this\n")
	f := &policyFake{sbxFake: sbxFake{sandboxes: []string{"api"}, hash: "older"}, stale: true}

	provisioned, err := (sbx{}).Provision(f.host(), cfg, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if !provisioned.Stale {
		t.Error("the config hash was not read again once the policy was refreshed")
	}
	if err := (sbx{}).PrepareAgent(f.host(), cfg); err != nil {
		t.Fatalf("PrepareAgent: %v", err)
	}
	if f.refreshes != 1 {
		t.Errorf("refreshed the policy %d times, want once", f.refreshes)
	}
}

func TestSbxSaysWhatToDoWhenARefreshDoesNotLiftTheDenial(t *testing.T) {
	cfg := sbxCfg(t, "name: api\nagent: claude-code\nclaude:\n  settings:\n    model: opus\n")
	f := &policyFake{stale: true, stuck: true}

	err := (sbx{}).PrepareAgent(f.host(), cfg)
	if err == nil {
		t.Fatal("want an error while sbx still denies the mounts")
	}
	if f.refreshes != 1 {
		t.Errorf("refreshed the policy %d times, want once", f.refreshes)
	}
	if !strings.Contains(err.Error(), "sbx login") {
		t.Errorf("error = %q, want it to name the Docker login", err)
	}
	if strings.Contains(err.Error(), "fs:mount") {
		t.Errorf("error = %q, want it without the list of paths", err)
	}
}

func TestSbxLeavesThePolicyAloneForOtherFailures(t *testing.T) {
	cfg := sbxCfg(t, "name: api\nagent: claude-code\nclaude:\n  settings:\n    model: opus\n")
	f := &policyFake{}
	f.script = func(string) ([]byte, error, bool) {
		return []byte("Error: sandbox is not running\n"), errors.New("exit status 1"), true
	}

	err := (sbx{}).PrepareAgent(f.host(), cfg)
	if err == nil || !strings.Contains(err.Error(), "sandbox is not running") {
		t.Errorf("error = %v, want sbx's own words", err)
	}
	if f.refreshes != 0 {
		t.Errorf("refreshed the policy %d times for a failure it cannot fix", f.refreshes)
	}
}
