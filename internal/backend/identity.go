package backend

import (
	"fmt"
	"strings"

	"github.com/neoighodaro/lid/internal/config"
	"github.com/neoighodaro/lid/internal/failure"
)

// Identifier is a backend whose sandbox does not see the user's git config, so
// the agent's commits carry a made-up author unless it is told who the user is.
type Identifier interface {
	// ShareIdentity gives the sandbox the name and email git uses for the
	// project on the host, leaving alone what the sandbox already has. It
	// reports whether commits made in the sandbox have an author.
	ShareIdentity(h Host, cfg *config.Config) (bool, error)
}

const sbxIdentified = "identified"

func (sbx) ShareIdentity(h Host, cfg *config.Config) (bool, error) {
	script := fmt.Sprintf("cd %s 2>/dev/null || true\n", shellQuote(mountedDir(cfg)))
	for _, key := range []string{"user.name", "user.email"} {
		value := hostGitConfig(h, cfg, key)
		if value == "" {
			continue
		}
		script += fmt.Sprintf("[ -n \"$(git config %s)\" ] || git config --global %s %s || exit 1\n", key, key, shellQuote(value))
	}
	script += `if [ -n "$(git config user.name)" ] && [ -n "$(git config user.email)" ]; then echo ` + sbxIdentified + "; fi\n"

	out, err := h.output(sbxSelfArgv(cfg, script))
	if err != nil {
		return false, failure.New("cannot set your git name and email in the %s sandbox: %s", cfg.Name, firstLine(out)).
			WithFix("the agent's commits may not carry your name; set user.name and user.email with 'lid shell'")
	}
	return lastLine(out) == sbxIdentified, nil
}

func hostGitConfig(h Host, cfg *config.Config, key string) string {
	out, err := h.output([]string{"git", "-C", cfg.ProjectDir, "config", "--get", key})
	value := strings.TrimSpace(out)
	if err != nil || printable(value) != value {
		return ""
	}
	return value
}
