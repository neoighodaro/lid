package backend

import (
	"fmt"
	"os"
	"runtime"
	"testing"

	"github.com/neoighodaro/lid/internal/hostos"
	"github.com/neoighodaro/lid/internal/testenv"
)

// The suite's expectations are written for a host whose paths are the
// sandbox's. On a Windows runner that logic is pinned, and the tests that are
// about Windows say so with asWindows.
func TestMain(m *testing.M) {
	if runtime.GOOS == "windows" {
		hostos.Set("linux")
	}
	cleanup, err := testenv.PrivateTemp()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	code := m.Run()
	cleanup()
	os.Exit(code)
}

// realHost undoes the pin for a test that mounts directories it made, which
// are only this machine's own kind of path.
func realHost(t *testing.T) {
	t.Helper()
	t.Cleanup(hostos.Set(runtime.GOOS))
}
