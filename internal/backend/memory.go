package backend

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/neoighodaro/lid/internal/config"
	"github.com/neoighodaro/lid/internal/failure"
	"github.com/neoighodaro/lid/internal/template"
)

// MemoryKeeper is a backend whose sandbox holds the agent's memory, so that
// replacing the sandbox throws the memory away with it.
type MemoryKeeper interface {
	UnretainedMemory(h Host, cfg *config.Config) ([]string, error)
	// HoldsProject reports whether the sandbox that exists now keeps the
	// project on its own disk, where memory retained into it goes too.
	HoldsProject(h Host, cfg *config.Config) bool
}

var claudeSlugChars = regexp.MustCompile(`[^A-Za-z0-9]`)

// claudeMemoryDir is where Claude Code keeps memory for a project it was
// started in: its path, with everything but letters and digits made a dash.
func claudeMemoryDir(project string) string {
	return "$HOME/.claude/projects/" + claudeSlugChars.ReplaceAllString(project, "-") + "/memory"
}

// UnretainedMemory lists the memory files in the sandbox that no retained copy
// in the project matches, so lid can say what a rebuild would lose. Both the
// project and its workspace are tried: the agent may have been started in
// either.
func (sbx) UnretainedMemory(h Host, cfg *config.Config) ([]string, error) {
	if !config.IsClaudeAgent(cfg.Agent) || !sbxExists(h, cfg) {
		return nil, nil
	}
	out, err := h.output(sbxSelfArgv(cfg, sbxUnretainedMemoryScript(cfg)))
	if err != nil {
		return nil, failure.New("cannot look at the agent's memory in the %s sandbox: %s", cfg.Name, firstLine(out)).
			WithFix(sbxExecFix)
	}
	var files []string
	for _, line := range strings.Split(out, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			files = append(files, line)
		}
	}
	return files, nil
}

func sbxUnretainedMemoryScript(cfg *config.Config) string {
	project := mountedDir(cfg)
	dirs := []string{claudeMemoryDir(project)}
	if cfg.Workspace != "" && cfg.Workspace != project {
		dirs = append(dirs, claudeMemoryDir(cfg.Workspace))
	}
	quoted := make([]string, len(dirs))
	for i, dir := range dirs {
		quoted[i] = fmt.Sprintf("%q", dir)
	}
	saved := project + "/" + strings.TrimSuffix(template.MemoryIgnore, "/")
	return fmt.Sprintf(`saved=%q
for live in %s; do
  [ -d "$live" ] || continue
  (cd "$live" && find . -type f | sed 's|^\./||' | LC_ALL=C sort) | while IFS= read -r f; do
    cmp -s "$live/$f" "$saved/$f" || printf '%%s\n' "$f"
  done
done
`, saved, strings.Join(quoted, " "))
}
