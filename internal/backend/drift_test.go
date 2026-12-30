package backend

import (
	"errors"
	"testing"

	"github.com/neoighodaro/lid/internal/config"
)

func TestBranchDriftIsQuietWhenItCannotCompare(t *testing.T) {
	clone := &config.Config{Name: "api", ProjectDir: "/p", Clone: config.Clone{Enabled: true}}
	answer := func(out string, err error) Host {
		return Host{Output: func(argv []string) ([]byte, error) {
			if argv[0] == "git" {
				return []byte("develop\n"), nil
			}
			return []byte(out), err
		}}
	}
	for name, h := range map[string]Host{
		"no such branch": answer("fatal: bad revision\n", errors.New("exit status 128")),
		"nonsense":       answer("lots\n", nil),
		"negative":       answer("-1 4\n", nil),
	} {
		if d, ok := (sbx{}).BranchDrift(h, clone); ok {
			t.Errorf("%s: reported %+v", name, d)
		}
	}
	if _, ok := (sbx{}).BranchDrift(answer("0 4\n", nil), &config.Config{Name: "api", ProjectDir: "/p"}); ok {
		t.Error("compared a project that is not a clone")
	}
}
