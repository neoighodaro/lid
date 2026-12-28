package update

import (
	"os"
	"testing"
)

func TestCheckCommandRunsFromAnExistingDir(t *testing.T) {
	dir := checkCommand("lid").Dir
	if dir != idleDir() {
		t.Fatalf("Dir = %q, want idleDir %q", dir, idleDir())
	}
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		t.Fatalf("Dir %q is not an existing directory: %v", dir, err)
	}
}
