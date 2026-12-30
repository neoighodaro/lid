package update

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

const sleepEnv = "LID_TEST_SLEEP"

func TestHelperSleep(t *testing.T) {
	if os.Getenv(sleepEnv) == "" {
		t.Skip("only runs as the stand-in for a running lid.exe on Windows")
	}
	time.Sleep(30 * time.Second)
}

func runningCopy(t *testing.T, target string) {
	t.Helper()
	self, err := os.Open(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	defer self.Close()
	out, err := os.Create(target)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(out, self); err != nil {
		t.Fatal(err)
	}
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(target, "-test.run=^TestHelperSleep$")
	cmd.Env = append(os.Environ(), sleepEnv+"=1")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
	})
}

func holds(t *testing.T, path, want string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil || string(got) != want {
		t.Fatalf("%s = %q, %v; want %q", filepath.Base(path), got, err, want)
	}
}

func TestReplaceWithExistingOld(t *testing.T) {
	target := filepath.Join(t.TempDir(), "lid.exe")
	for path, body := range map[string]string{target: "the old lid", target + ".old": "an older lid"} {
		if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	if err := Replace(target, []byte("the new lid")); err != nil {
		t.Fatalf("Replace: %v", err)
	}

	holds(t, target, "the new lid")
	holds(t, target+".old", "the old lid")
}

func TestReplaceWhileTargetIsRunning(t *testing.T) {
	target := filepath.Join(t.TempDir(), "lid.exe")
	runningCopy(t, target)

	if err := Replace(target, []byte("the new lid")); err != nil {
		t.Fatalf("Replace over a running lid.exe: %v", err)
	}
	holds(t, target, "the new lid")

	if err := Replace(target, []byte("a newer lid")); err != nil {
		t.Fatalf("Replace with the first lid.exe still running from lid.exe.old: %v", err)
	}
	holds(t, target, "a newer lid")

	CleanupOld(target)
	holds(t, target, "a newer lid")
}

func TestReplaceWhenTheOldCopyCannotBeMoved(t *testing.T) {
	target := filepath.Join(t.TempDir(), "lid.exe")
	for path, body := range map[string]string{target: "the old lid", target + ".old": "an older lid"} {
		if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	held, err := os.Open(target + ".old")
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()

	if err := Replace(target, []byte("the new lid")); err != nil {
		t.Fatalf("Replace with lid.exe.old held open by another program: %v", err)
	}
	holds(t, target, "the new lid")
}
