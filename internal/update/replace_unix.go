//go:build !windows

package update

import "os"

func Replace(target string, binary []byte) error {
	name, err := writeBeside(target, binary)
	if err != nil {
		return err
	}
	defer os.Remove(name)

	mode := os.FileMode(0o755)
	if info, err := os.Stat(target); err == nil {
		mode = info.Mode().Perm() | 0o111
	}
	if err := os.Chmod(name, mode); err != nil {
		return err
	}
	return os.Rename(name, target)
}

func CleanupOld(target string) {}
