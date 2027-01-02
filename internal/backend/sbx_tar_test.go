package backend

import (
	"bufio"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/neoighodaro/lid/internal/config"
)

func ownTempDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, name := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(name, dir)
	}
	return dir
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

func TestSbxProvisionHoldsATarWhileItWorks(t *testing.T) {
	for name, body := range map[string]string{
		"own image":       "name: api\n",
		"custom template": "name: api\ntemplate: mine:latest\n",
	} {
		t.Run(name, func(t *testing.T) {
			ownTempDir(t)
			cfg := sbxCfg(t, body)
			h := (&sbxFake{}).host()
			ran := 0
			h.Exec = func(argv []string, _, _ io.Writer) error {
				ran++
				if !exists(sbxImageTar(cfg)) {
					t.Errorf("no tar while running %v", argv)
				}
				return nil
			}
			if _, err := Get(config.BackendSbx).Provision(h, cfg, Options{}); err != nil {
				t.Fatal(err)
			}
			if ran == 0 {
				t.Error("nothing ran")
			}
			if exists(sbxImageTar(cfg)) {
				t.Error("the tar was left behind")
			}
		})
	}
}

func TestSbxProvisionRemovesTheTarWhenAStepFails(t *testing.T) {
	ownTempDir(t)
	cfg := sbxCfg(t, "name: api\n")
	h := (&sbxFake{}).host()
	h.Exec = func(argv []string, _, _ io.Writer) error {
		if strings.HasPrefix(strings.Join(argv, " "), "docker image save") {
			return os.WriteFile(sbxImageTar(cfg), []byte("image"), 0o600)
		}
		if argv[1] == "create" {
			return errors.New("exit status 1")
		}
		return nil
	}
	if _, err := Get(config.BackendSbx).Provision(h, cfg, Options{}); err == nil {
		t.Fatal("Provision succeeded though sbx create failed")
	}
	if exists(sbxImageTar(cfg)) {
		t.Error("the tar was left behind")
	}
}

func TestSbxProvisionHoldsATarBeforeRegisteringServers(t *testing.T) {
	ownTempDir(t)
	cfg := sbxCfg(t, gaiaServer)
	h := (&sbxFake{}).host()
	output, added := h.Output, false
	h.Output = func(argv []string) ([]byte, error) {
		if strings.HasPrefix(strings.Join(argv, " "), "sbx mcp add") {
			added = true
			if !exists(sbxImageTar(cfg)) {
				t.Error("the server was registered before the tar existed")
			}
		}
		return output(argv)
	}
	if _, err := Get(config.BackendSbx).Provision(h, cfg, Options{}); err != nil {
		t.Fatal(err)
	}
	if !added {
		t.Error("no server was registered")
	}
}

func TestSbxProvisionLeavesTheTarAloneForAnExistingSandbox(t *testing.T) {
	ownTempDir(t)
	cfg := sbxCfg(t, "name: api\n")
	if err := os.WriteFile(sbxImageTar(cfg), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	f := &sbxFake{sandboxes: []string{"api"}}
	if _, err := Get(config.BackendSbx).Provision(f.host(), cfg, Options{}); err != nil {
		t.Fatal(err)
	}
	if !exists(sbxImageTar(cfg)) {
		t.Error("a start that built nothing removed the tar")
	}
}

func TestSbxProvisionDoesNotFollowALinkAtTheTarPath(t *testing.T) {
	dir := ownTempDir(t)
	cfg := sbxCfg(t, "name: api\n")
	target := filepath.Join(dir, "precious")
	if err := os.WriteFile(target, []byte("keep me"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, sbxImageTar(cfg)); err != nil {
		t.Skipf("cannot make a symlink here: %v", err)
	}
	if _, err := Get(config.BackendSbx).Provision((&sbxFake{}).host(), cfg, Options{}); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(target); err != nil || string(got) != "keep me" {
		t.Errorf("the link's target now holds %q (%v)", got, err)
	}
}

// TestSbxProvisionUntilInterrupted is the process the test below interrupts.
func TestSbxProvisionUntilInterrupted(t *testing.T) {
	if os.Getenv("LID_TEST_INTERRUPTED") == "" {
		t.Skip("runs only as a child process")
	}
	cfg := sbxCfg(t, "name: api\n")
	h := (&sbxFake{}).host()
	h.Exec = func([]string, io.Writer, io.Writer) error {
		os.Stdout.WriteString("tar=" + sbxImageTar(cfg) + "\n")
		time.Sleep(time.Minute)
		return nil
	}
	_, _ = Get(config.BackendSbx).Provision(h, cfg, Options{})
}

func TestSbxProvisionRemovesTheTarWhenInterrupted(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a test cannot send Ctrl-C here")
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestSbxProvisionUntilInterrupted$")
	cmd.Env = append(os.Environ(), "LID_TEST_INTERRUPTED=1")
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer cmd.Process.Kill()
	tar := ""
	for lines := bufio.NewScanner(out); tar == "" && lines.Scan(); {
		_, tar, _ = strings.Cut(lines.Text(), "tar=")
	}
	if !exists(tar) {
		t.Fatalf("no tar at %q before the interrupt", tar)
	}
	if err := cmd.Process.Signal(os.Interrupt); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err == nil {
		t.Error("the interrupted process reported success")
	}
	if exists(tar) {
		t.Error("the tar was left behind")
	}
}
