package backend

import (
	"os"
	"runtime"
	"testing"

	"github.com/neoighodaro/lid/internal/hostos"
)

// The suite's expectations are written for a host whose paths are the
// sandbox's. On a Windows runner that logic is pinned, and the tests that are
// about Windows say so with asWindows.
func TestMain(m *testing.M) {
	if runtime.GOOS == "windows" {
		hostos.Set("linux")
	}
	os.Exit(m.Run())
}

// realHost undoes the pin for a test that mounts directories it made, which
// are only this machine's own kind of path.
func realHost(t *testing.T) {
	t.Helper()
	t.Cleanup(hostos.Set(runtime.GOOS))
}
