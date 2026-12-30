package update

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

const oldSuffix = ".old"

// Replace swaps a lid.exe that may be running. Windows will not let a running
// program be overwritten or deleted, but it can be renamed, so the old one is
// moved aside and left for CleanupOld. When an earlier lid.exe.old cannot be
// deleted, because it is still running or another program holds it, the old
// one takes a numbered name instead.
func Replace(target string, binary []byte) error {
	name, err := writeBeside(target, binary)
	if err != nil {
		return err
	}
	defer os.Remove(name)

	old := target + oldSuffix
	if err := os.Remove(old); err != nil && !errors.Is(err, fs.ErrNotExist) {
		old = fmt.Sprintf("%s.%d", old, time.Now().UnixNano())
	}
	if err := os.Rename(target, old); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := os.Rename(name, target); err != nil {
		_ = os.Rename(old, target)
		return err
	}
	return nil
}

func CleanupOld(target string) {
	_ = os.Remove(target + oldSuffix)
	leftovers, err := filepath.Glob(target + oldSuffix + ".*")
	if err != nil {
		return
	}
	for _, path := range leftovers {
		_ = os.Remove(path)
	}
}
