package backend

import (
	"errors"
	"testing"

	"github.com/neoighodaro/lid/internal/failure"
	"github.com/neoighodaro/lid/internal/hostos"
)

func asWindows(t *testing.T) {
	t.Helper()
	t.Cleanup(hostos.Set("windows"))
}

func TestNonoRefusedOnWindows(t *testing.T) {
	asWindows(t)
	looked := false
	h := Host{LookPath: func(string) (string, error) {
		looked = true
		return "/usr/bin/nono", nil
	}}

	err := nono{}.EnsureAvailable(h)

	var f *failure.Error
	if !errors.As(err, &f) || f.What != "the nono backend runs on macOS only" || f.Fix != "use 'backend: sbx'" {
		t.Fatalf("err = %#v, want the Windows refusal", err)
	}
	if looked {
		t.Error("looked for nono on a host that cannot run it")
	}
}
