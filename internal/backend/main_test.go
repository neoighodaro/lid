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
