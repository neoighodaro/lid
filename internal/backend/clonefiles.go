package backend

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/neoighodaro/lid/internal/config"
)

const sbxSource = "/run/sandbox/source"

// sbxCloneFilesScript puts the files a clone leaves behind, the ones git
// ignores, into the clone. The sandbox reads them from the read-only mount of
// the host's repository, so they land owned by the agent and nothing is sent
// from the host. A missing file is said and skipped: a project without a .env
// is no reason to refuse the sandbox.
func sbxCloneFilesScript(cfg *config.Config) string {
	quoted := make([]string, len(cfg.Clone.Include))
	for i, file := range cfg.Clone.Include {
		quoted[i] = shellQuote(filepath.ToSlash(filepath.Clean(file)))
	}
	return fmt.Sprintf(`src=%s
dst=%s
[ -d "$src" ] || { echo "clone.include: the sandbox has no copy of your repository at $src" >&2; exit 1; }
for f in %s; do
  if [ ! -e "$src/$f" ] && [ ! -L "$src/$f" ]; then
    echo "clone.include: $f is not in the project, so the clone starts without it" >&2
    continue
  fi
  mkdir -p "$(dirname "$dst/$f")" || exit 1
  rm -rf "$dst/$f"
  cp -a "$src/$f" "$dst/$f" || exit 1
done
`, shellQuote(sbxSource), shellQuote(mountedDir(cfg)), strings.Join(quoted, " "))
}

// HoldsProject reports whether the sandbox that exists now keeps the project
// on its own disk. The config says what the next sandbox will do, which is
// not the same thing while one is being replaced.
func (sbx) HoldsProject(h Host, cfg *config.Config) bool {
	_, err := h.output(sbxSelfArgv(cfg, "[ -d "+sbxSource+" ]"))
	return err == nil
}
