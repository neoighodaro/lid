//go:build !windows

package config

import (
	"os"
	"testing"
)

func TestEditingTheConfigKeepsItsPermissions(t *testing.T) {
	path := writeConfig(t, "name: api\n")
	if err := os.Chmod(path, 0o640); err != nil {
		t.Fatalf("chmod: %v", err)
	}

	if err := AddNetworkDomains(path, []string{"github.com"}, "sbx"); err != nil {
		t.Fatalf("AddNetworkDomains: %v", err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if got := info.Mode().Perm(); got != 0o640 {
		t.Errorf("mode = %v, want 0640", got)
	}
}
