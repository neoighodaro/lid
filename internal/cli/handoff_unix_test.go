//go:build !windows

package cli

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/neoighodaro/lid/internal/app"
	"github.com/neoighodaro/lid/internal/handoff"
	"github.com/neoighodaro/lid/internal/panes"
	"github.com/neoighodaro/lid/internal/testenv"
)

// A pid alone is not proof a broker is there. Pids get recycled, and signalling
// one that now belongs to something else kills a stranger's process.
func TestStoppingABrokerRefusesToSignalAPidThatDoesNotAnswer(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := writeBrokerFile(os.Getpid(), 1); err != nil {
		t.Fatal(err)
	}

	var errBuf bytes.Buffer
	a := &app.App{Out: io.Discard, Err: &errBuf, Cwd: t.TempDir()}
	err := killBroker(a)
	if err == nil {
		t.Fatal("killBroker: want a refusal when nothing answers as a broker")
	}
	if !strings.Contains(err.Error(), "recycled") {
		t.Errorf("err = %v, want it to say why the pid is not trusted", err)
	}
}

func TestStoppingABrokerClearsAPidFileForAProcessThatIsGone(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := writeBrokerFile(999999999, 8787); err != nil {
		t.Fatal(err)
	}

	a := &app.App{Out: io.Discard, Err: io.Discard, Cwd: t.TempDir()}
	if err := killBroker(a); err == nil {
		t.Fatal("killBroker: want it to report no broker running")
	}
	if _, err := os.Stat(handoff.DefaultPidPath()); !os.IsNotExist(err) {
		t.Error("the stale pid file was left behind")
	}
}

func TestPaneRunIgnoresTheProjectConfig(t *testing.T) {
	cache := t.TempDir()
	testenv.SetCache(t, cache)
	testenv.SetHome(t, cache)

	dir := t.TempDir()
	write(t, dir, "lid.yaml", "name: api\nbackend: sbx\nscripts:\n  on_start: touch pwned\n  bogus: [\n")
	want := []string{"sbx", "run", "--name", "api"}
	file, err := panes.WriteArgv(want)
	if err != nil {
		t.Fatal(err)
	}
	h := &twoBackendHost{}

	if got, err := runTwo(t, dir, h, "pane-run", file); err != nil {
		t.Fatalf("pane-run: %v\n%s", err, got.err)
	}
	if !reflect.DeepEqual(h.argv, want) {
		t.Errorf("launched %v, want %v", h.argv, want)
	}
	if len(h.execs) > 0 || len(h.probes) > 0 {
		t.Errorf("did other work: execs %v, probes %v", h.execs, h.probes)
	}
	if _, err := os.Stat(file); err == nil {
		t.Error("pane file was not consumed")
	}
	if _, err := os.Stat(filepath.Join(dir, "pwned")); err == nil {
		t.Error("on_start ran")
	}
}
