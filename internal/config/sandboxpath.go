package config

import (
	"strings"

	"github.com/neoighodaro/lid/internal/failure"
)

// SandboxPathFor is where a host directory appears inside an sbx sandbox:
// unchanged on macOS and Linux, and C:\a\b as /c/a/b on Windows.
func SandboxPathFor(goos, hostPath string) (string, error) {
	if goos != "windows" {
		return hostPath, nil
	}
	if !IsHostAbs(goos, hostPath) {
		return "", failure.New("%q is not on a local drive", hostPath).
			WithFix("put the project on a local drive such as C:")
	}
	mapped := "/" + strings.ToLower(hostPath[:1])
	for _, part := range strings.FieldsFunc(hostPath[2:], isWindowsSeparator) {
		mapped += "/" + part
	}
	return mapped, nil
}

func IsSandboxAbs(p string) bool {
	return strings.HasPrefix(p, "/")
}

func IsHostAbs(goos, p string) bool {
	if goos != "windows" {
		return strings.HasPrefix(p, "/")
	}
	return len(p) >= 3 && isDriveLetter(p[0]) && p[1] == ':' && isWindowsSeparator(rune(p[2]))
}

func isDriveLetter(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

func isWindowsSeparator(r rune) bool {
	return r == '\\' || r == '/'
}
