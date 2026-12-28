// Package hostos names the operating system lid is running on, in one place,
// so that what lid does on Windows can be tested from any machine.
package hostos

import "runtime"

var current = runtime.GOOS

func Name() string { return current }

func IsWindows() bool { return current == "windows" }

// Set makes lid behave as it would on goos until the returned function is
// called. It is for tests.
func Set(goos string) (restore func()) {
	old := current
	current = goos
	return func() { current = old }
}
