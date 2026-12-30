//go:build !windows

package backend

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/neoighodaro/lid/internal/config"
)

// identityHost runs the sandbox's script for real, in a home of its own.
func identityHost(t *testing.T, host map[string]string) (Host, *config.Config, func(...string) string) {
	t.Helper()
	for _, tool := range []string{"git", "bash"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip("no " + tool)
		}
	}
	home, project := t.TempDir(), t.TempDir()
	inSandbox := func(argv ...string) ([]byte, error) {
		cmd := exec.Command(argv[0], argv[1:]...)
		cmd.Dir = project
		cmd.Env = []string{"HOME=" + home, "PATH=" + os.Getenv("PATH"), "GIT_CONFIG_NOSYSTEM=1"}
		return cmd.CombinedOutput()
	}
	h := Host{Output: func(argv []string) ([]byte, error) {
		if argv[0] == "git" {
			value, ok := host[argv[len(argv)-1]]
			if !ok {
				return nil, exec.ErrNotFound
			}
			return []byte(value + "\n"), nil
		}
		return inSandbox("bash", "-c", argv[len(argv)-1])
	}}
	return h, &config.Config{Name: "api", ProjectDir: project}, func(args ...string) string {
		out, _ := inSandbox(append([]string{"git"}, args...)...)
		return strings.TrimSpace(string(out))
	}
}

func TestTheSandboxGetsTheUsersGitIdentity(t *testing.T) {
	h, cfg, git := identityHost(t, map[string]string{"user.name": "Ada O'Neil $(id)", "user.email": "ada@example.com"})

	identified, err := (sbx{}).ShareIdentity(h, cfg)
	if err != nil || !identified {
		t.Fatalf("ShareIdentity = %v, %v, want the sandbox identified", identified, err)
	}
	if got := git("config", "user.name"); got != "Ada O'Neil $(id)" {
		t.Errorf("user.name = %q", got)
	}
	if got := git("config", "user.email"); got != "ada@example.com" {
		t.Errorf("user.email = %q", got)
	}
}

func TestAnIdentitySetInTheSandboxIsKept(t *testing.T) {
	h, cfg, git := identityHost(t, map[string]string{"user.name": "Ada", "user.email": "ada@example.com"})
	git("config", "--global", "user.name", "Bot")
	git("config", "--global", "user.email", "bot@example.com")

	if _, err := (sbx{}).ShareIdentity(h, cfg); err != nil {
		t.Fatal(err)
	}
	if got := git("config", "user.name") + " " + git("config", "user.email"); got != "Bot bot@example.com" {
		t.Errorf("identity = %q, want the sandbox's own", got)
	}
}

func TestASandboxNobodyIdentifiedSaysSo(t *testing.T) {
	h, cfg, git := identityHost(t, nil)

	identified, err := (sbx{}).ShareIdentity(h, cfg)
	if err != nil || identified {
		t.Errorf("ShareIdentity = %v, %v, want an unidentified sandbox", identified, err)
	}
	if got := git("config", "--global", "user.name"); got != "" {
		t.Errorf("made up a name: %q", got)
	}
	if _, err := os.Stat(filepath.Join(cfg.ProjectDir, ".git")); err == nil {
		t.Error("touched the project")
	}
}
