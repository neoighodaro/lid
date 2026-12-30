//go:build !windows

package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInitErrorsWhenNameCannotBeDerived(t *testing.T) {
	parent := t.TempDir()
	dir := filepath.Join(parent, "...")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}

	got, err := run(t, dir, "init")
	if err == nil {
		t.Fatal("init: want error, got nil")
	}
	if !strings.Contains(err.Error(), "--name") {
		t.Errorf("error = %q, want it to suggest --name (stderr: %s)", err.Error(), got.err)
	}
}
