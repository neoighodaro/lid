//go:build !windows

package update

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReplacingTheBinaryLeavesSomethingRunnableBehind(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "lid")
	if err := os.WriteFile(target, []byte("the old lid"), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := Replace(target, []byte("the new lid")); err != nil {
		t.Fatalf("Replace: %v", err)
	}

	body, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != "the new lid" {
		t.Errorf("binary = %q, want the downloaded one", body)
	}

	info, err := os.Stat(target)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm()&0o111 == 0 {
		t.Errorf("mode = %v, want an executable file: the update would leave lid unrunnable", info.Mode())
	}

	left, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(left) != 1 {
		t.Errorf("dir holds %d files, want only lid: a half-written update was left behind", len(left))
	}
}
