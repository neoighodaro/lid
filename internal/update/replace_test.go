package update

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestReplaceSwapsContent(t *testing.T) {
	target := filepath.Join(t.TempDir(), "lid.exe")
	if err := os.WriteFile(target, []byte("the old lid"), 0o755); err != nil {
		t.Fatal(err)
	}

	for _, body := range []string{"the new lid", "a newer lid"} {
		if err := Replace(target, []byte(body)); err != nil {
			t.Fatalf("Replace: %v", err)
		}
		got, err := os.ReadFile(target)
		if err != nil || string(got) != body {
			t.Fatalf("binary = %q, %v; want %q", got, err, body)
		}
	}

	left, err := filepath.Glob(filepath.Join(filepath.Dir(target), ".lid-update-*"))
	if err != nil || len(left) != 0 {
		t.Errorf("a half-written update was left behind: %v, %v", left, err)
	}
}

func TestCleanupOldRemovesLeftovers(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "lid.exe")
	leftovers := []string{target + ".old", target + ".old.123"}
	for _, path := range append([]string{target, filepath.Join(dir, "lid.exe.older")}, leftovers...) {
		if err := os.WriteFile(path, []byte("x"), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	CleanupOld(target)

	for _, path := range leftovers {
		_, err := os.Stat(path)
		if gone := os.IsNotExist(err); gone != (runtime.GOOS == "windows") {
			t.Errorf("%s gone = %v on %s", filepath.Base(path), gone, runtime.GOOS)
		}
	}
	for _, path := range []string{target, filepath.Join(dir, "lid.exe.older")} {
		if _, err := os.Stat(path); err != nil {
			t.Errorf("CleanupOld removed %s", filepath.Base(path))
		}
	}
}
