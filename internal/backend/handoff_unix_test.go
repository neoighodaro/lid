//go:build !windows

package backend

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/neoighodaro/lid/internal/handoff"
)

func skillMonitorLoop(t *testing.T) string {
	t.Helper()
	section := handoffSkill[strings.Index(handoffSkill, "## Start monitoring"):]
	start := strings.Index(section, "```bash\n")
	if start < 0 {
		t.Fatal("the skill has no monitor loop")
	}
	block := section[start+len("```bash\n"):]
	end := strings.Index(block, "```")
	if end < 0 {
		t.Fatal("the monitor loop is unterminated")
	}
	// sleep 5 is the retry pause for a dead broker; the test cannot wait it out.
	return strings.Replace(block[:end], "sleep 5", "sleep 0.2", 1)
}

func runSkillMonitor(t *testing.T, url, name string) *lockedBuffer {
	t.Helper()
	script := filepath.Join(t.TempDir(), "monitor.sh")
	if err := os.WriteFile(script, []byte(skillMonitorLoop(t)), 0o755); err != nil {
		t.Fatal(err)
	}
	out := lockedBuffer{}
	cmd := exec.Command("bash", script)
	cmd.Env = append(os.Environ(), "LID_HANDOFF_URL="+url, "LID_SANDBOX="+name)
	cmd.Stdout = &out
	// Its own process group: killing bash alone leaves curl parked on a long
	// poll, and the server cannot close with that connection still open.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		_, _ = cmd.Process.Wait()
	})
	return &out
}

type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func waitForLine(t *testing.T, out *lockedBuffer, want string, within time.Duration) string {
	t.Helper()
	deadline := time.Now().Add(within)
	for time.Now().Before(deadline) {
		if got := out.String(); strings.Contains(got, want) {
			return got
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("waited %s for %q, got:\n%s", within, want, out.String())
	return ""
}

func TestTheSkillsMonitorLoopDeliversATurnOnce(t *testing.T) {
	store := handoff.NewStore(filepath.Join(t.TempDir(), "threads.json"))
	server := httptest.NewServer(handoff.NewServer(store))
	t.Cleanup(server.Close)

	out := runSkillMonitor(t, server.URL, "api")
	time.Sleep(200 * time.Millisecond)

	thread, err := store.Open("web", "api", "auth header", "which one?")
	if err != nil {
		t.Fatal(err)
	}
	waitForLine(t, out, "handoff: web — auth header ["+thread.ID+"]", 5*time.Second)

	// The cursor is what keeps an unanswered thread from re-firing every poll.
	time.Sleep(700 * time.Millisecond)
	if n := strings.Count(out.String(), thread.ID); n != 1 {
		t.Errorf("the thread was reported %d times, want once:\n%s", n, out.String())
	}
}

// A monitor that only reports questions looks the same whether nobody is asking
// or the broker died, so the agent keeps saying it is watching.
func TestTheSkillsMonitorLoopSaysWhenTheBrokerIsGone(t *testing.T) {
	store := handoff.NewStore(filepath.Join(t.TempDir(), "threads.json"))
	var down atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if down.Load() {
			conn, _, err := w.(http.Hijacker).Hijack()
			if err == nil {
				conn.Close()
			}
			return
		}
		handoff.NewServer(store).ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)

	out := runSkillMonitor(t, server.URL, "api")
	down.Store(true)
	waitForLine(t, out, "broker unreachable", 5*time.Second)

	if n := strings.Count(out.String(), "broker unreachable"); n != 1 {
		t.Errorf("said it %d times, want once until it recovers:\n%s", n, out.String())
	}

	down.Store(false)
	waitForLine(t, out, "broker reachable again", 5*time.Second)
}
