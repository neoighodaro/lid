package cli

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/neoighodaro/lid/internal/app"
	"github.com/neoighodaro/lid/internal/config"
	"github.com/neoighodaro/lid/internal/failure"
	"github.com/neoighodaro/lid/internal/herdr"
	"github.com/neoighodaro/lid/internal/hostos"
)

func asWindows(t *testing.T) {
	t.Helper()
	t.Cleanup(hostos.Set("windows"))
}

func TestHandoffRefusedOnWindows(t *testing.T) {
	asWindows(t)
	for _, args := range [][]string{{"handoff"}, {"handoff", "-D"}, {"handoff", "-K"}, {"handoff", "--install-skill"}} {
		config := t.TempDir()
		t.Setenv("XDG_CONFIG_HOME", config)

		_, err := run(t, t.TempDir(), args...)

		if err == nil || err.Error() != "lid handoff is not supported on Windows" {
			t.Errorf("%v: err = %v, want the Windows refusal", args, err)
		}
		if _, statErr := os.Stat(filepath.Join(config, "lid")); !os.IsNotExist(statErr) {
			t.Errorf("%v: wrote under the handoff dir", args)
		}
	}
}

func TestPanesOffOnWindows(t *testing.T) {
	asWindows(t)
	var stderr bytes.Buffer
	a := &app.App{Err: &stderr, Herdr: herdr.Session{TerminalID: "t7"}}
	cfg := &config.Config{Agent: config.DefaultAgent}
	cfg.Herdr.Panes = true

	if panesWanted(a, cfg) {
		t.Error("panes were wanted on Windows")
	}
	if !strings.Contains(stderr.String(), "panes are not supported on Windows") {
		t.Errorf("stderr does not say why panes are off:\n%s", stderr.String())
	}
}

func TestInitNonoRefusedOnWindows(t *testing.T) {
	asWindows(t)
	dir := t.TempDir()

	_, err := run(t, dir, "init", "nono")

	var f *failure.Error
	if !errors.As(err, &f) || f.What != "the nono backend runs on macOS only" || f.Fix != "use 'backend: sbx'" {
		t.Fatalf("err = %#v, want the Windows refusal", err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Errorf("init wrote %d entries after refusing", len(entries))
	}
}

func TestDoctorOnWindows(t *testing.T) {
	asWindows(t)
	dir := herdrProject(t, "herdr:\n  panes: true\nhandoff:\n  enabled: true\n")
	h := &twoBackendHost{herdrID: "t1"}

	out, err := doctor(t, dir, h)

	if runtime.GOOS == "windows" {
		exitedWith(t, err, 0)
	}
	for _, name := range []string{"nono", "herdr", "handoff"} {
		line := lineFor(t, out, name)
		if !strings.HasPrefix(line, "-") || !strings.Contains(line, "not on Windows") {
			t.Errorf("%s line = %q, want a skipped 'not on Windows' row", name, line)
		}
	}
	if line := lineFor(t, out, "sbx"); !strings.HasPrefix(line, "✓") {
		t.Errorf("sbx line = %q, want it to pass", line)
	}
	if h.probed("nono --version") {
		t.Errorf("doctor probed nono on Windows: %v", h.probes)
	}
}

func TestDoctorOnWindowsStillFailsWithoutSbx(t *testing.T) {
	asWindows(t)

	out, err := doctor(t, apiProject(t, "sbx"), &twoBackendHost{noSbx: true})

	exitedWith(t, err, 1)
	if line := lineFor(t, out, "sbx"); !strings.HasPrefix(line, "✗") {
		t.Errorf("sbx line = %q, want it to fail", line)
	}
}
