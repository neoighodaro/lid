package backend

import (
	"errors"
	"strings"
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

func TestMissingDockerOnWindowsDoesNotSuggestNono(t *testing.T) {
	asWindows(t)
	h := Host{LookPath: func(name string) (string, error) {
		if name == "docker" {
			return "", errors.New("not found")
		}
		return `C:\bin\` + name + ".exe", nil
	}}

	err := sbx{}.EnsureAvailable(h)

	var f *failure.Error
	if !errors.As(err, &f) || f.What != "docker is not installed" {
		t.Fatalf("err = %#v, want docker named as missing", err)
	}
	if strings.Contains(f.Fix, "nono") || !strings.Contains(f.Fix, "Docker Desktop") {
		t.Errorf("fix = %q, want Docker Desktop and no nono", f.Fix)
	}
}
