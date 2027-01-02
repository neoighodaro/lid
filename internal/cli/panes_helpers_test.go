package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/neoighodaro/lid/internal/hostos"
	"github.com/neoighodaro/lid/internal/testenv"
)

var fakeBinDir string

func TestMain(m *testing.M) {
	cleanup, err := testenv.PrivateTemp()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	dir, err := os.MkdirTemp("", "lid-fake-bin")
	if err == nil {
		fakeBinDir, err = filepath.EvalSymlinks(dir)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	pinUnixLogic()
	code := m.Run()
	cleanup()
	os.Exit(code)
}

// fakeBinary is a stand-in for a program on PATH, real enough to resolve.
func fakeBinary(name string) (string, error) {
	path := filepath.Join(fakeBinDir, name)
	if _, err := os.Stat(path); err == nil {
		return path, nil
	}
	return path, os.WriteFile(path, []byte("#!/bin/sh\n"), 0o755)
}

func isolatePanes(t *testing.T) {
	t.Helper()
	cache := t.TempDir()
	testenv.SetCache(t, cache)
	testenv.SetHome(t, cache)
}

func panesProject(t *testing.T, extra string) string {
	t.Helper()
	isolatePanes(t)
	dir := t.TempDir()
	write(t, dir, "lid.yaml", "name: api\nherdr:\n  panes: true\n"+extra)
	return dir
}

func panesPromptOf(t *testing.T, argv []string) (string, bool) {
	t.Helper()
	for i, arg := range argv {
		if arg == "--append-system-prompt" {
			if i != len(argv)-2 {
				t.Errorf("--append-system-prompt is not the last flag: %q", argv)
			}
			return argv[i+1], true
		}
	}
	return "", false
}

// pinUnixLogic keeps the suite's expectations, which are written for a host
// whose paths are the sandbox's, true on a Windows runner. The tests that are
// about Windows say so with asWindows.
func pinUnixLogic() {
	if runtime.GOOS == "windows" {
		hostos.Set("linux")
	}
}
