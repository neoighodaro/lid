package testenv

import "os"

// PrivateTemp points the temp folder at a new one for a whole test binary, so
// its tests cannot remove the tarballs of a real 'lid start'. Call the
// returned func when the tests are done.
func PrivateTemp() (func(), error) {
	dir, err := os.MkdirTemp("", "lid-test")
	if err != nil {
		return nil, err
	}
	for _, name := range []string{"TMPDIR", "TMP", "TEMP"} {
		if err := os.Setenv(name, dir); err != nil {
			return nil, err
		}
	}
	return func() { os.RemoveAll(dir) }, nil
}
