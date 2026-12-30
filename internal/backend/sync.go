package backend

import (
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/neoighodaro/lid/internal/config"
	"github.com/neoighodaro/lid/internal/failure"
	"github.com/neoighodaro/lid/internal/template"
)

// WorkKeeper is a backend whose sandbox can hold the only copy of the agent's
// work, so that losing the sandbox loses the work unless it was copied out.
type WorkKeeper interface {
	// KeepsWork reports whether cfg puts the project inside the sandbox.
	KeepsWork(cfg *config.Config) bool
	// SyncWork copies the sandbox's branches and its uncommitted changes into
	// refs in the host repository, and returns the prefix they landed under.
	// It returns "" when there is no sandbox to copy from.
	SyncWork(h Host, cfg *config.Config) (string, error)
}

func (sbx) KeepsWork(cfg *config.Config) bool { return cfg.Clone.Enabled }

// SyncTimeout bounds one whole copy, however many commands it takes.
var SyncTimeout = 2 * time.Minute

// syncInstance is the name a sandbox gives itself the first time it is synced.
// A sandbox made later under the same name gets another, so its refs land
// beside the old ones instead of on top of them. The sandbox chooses it and it
// ends up in a refspec on the host, so nothing but this shape is accepted.
var syncInstance = regexp.MustCompile(`^[0-9]{8}-[0-9]{6}$`)

const (
	syncInstanceFile = "$HOME/.lid-sync-id"
	syncSnapshotRef  = "refs/lid/wip"
	syncMemoryRef    = "refs/lid/memory"

	// syncNotAClone is what a sandbox answers when it was created sharing the
	// project folder: the config can say clone before the sandbox is rebuilt
	// into one, and until then the work is already on the host.
	syncNotAClone = "not-a-clone"
)

func syncRefs(cfg *config.Config) string { return "refs/lid/" + cfg.Name + "/" }

func (b sbx) SyncWork(h Host, cfg *config.Config) (string, error) {
	if !b.KeepsWork(cfg) {
		return "", nil
	}
	deadline := time.Now().Add(SyncTimeout)

	listed, err := h.outputBy(deadline, []string{"sbx", "ls", "--quiet"})
	if err != nil || !listsSandbox(listed, cfg.Name) {
		if errors.Is(err, errTimedOut) {
			return "", failure.New("cannot tell whether the %s sandbox exists: sbx did not answer in time", cfg.Name).
				WithFix("'sbx ls' should answer at once; if it hangs, restart Docker Sandboxes")
		}
		return "", nil
	}

	out, err := h.outputBy(deadline, sbxSelfArgv(cfg, sbxSnapshotScript(cfg)))
	if err != nil {
		return "", failure.New("cannot snapshot the work in the %s sandbox: %s", cfg.Name, syncWhy(out, err)).
			WithFix(sbxExecFix)
	}
	instance := lastLine(out)
	if instance == syncNotAClone {
		return "", nil
	}
	if !syncInstance.MatchString(instance) {
		return "", failure.New("the %s sandbox did not say which copy of the project it holds", cfg.Name).
			WithFix("remove %s in the sandbox, then run 'lid git sync' again", syncInstanceFile)
	}

	prefix := syncRefs(cfg) + instance
	remote := "sandbox-" + cfg.Name
	fetch := func(refspec string) (string, error) {
		return h.outputBy(deadline, []string{
			"git", "-C", cfg.ProjectDir, "-c", "fetch.fsckObjects=true", "fetch", "--quiet",
			"--no-tags", "--no-prune", "--no-recurse-submodules", "--no-write-fetch-head",
			remote, refspec,
		})
	}

	if out, err := fetch("+refs/heads/*:" + prefix + "/heads/*"); err != nil {
		return "", failure.New("cannot fetch the agent's commits from the %s remote: %s", remote, syncWhy(out, err)).
			WithFix("the remote only answers while the sandbox is up; 'lid status' says whether it is")
	}
	if out, err := fetch("+" + syncSnapshotRef + ":" + prefix + "/wip"); err != nil {
		return prefix, failure.New("the agent's commits are in %s, but its uncommitted changes could not be fetched: %s", prefix, syncWhy(out, err)).
			WithFix("have the agent commit its work, then run 'lid git sync'")
	}
	if out, err := fetch("+" + syncMemoryRef + ":" + prefix + "/memory"); err != nil {
		return prefix, failure.New("the agent's work is in %s, but its retained memory could not be fetched: %s", prefix, syncWhy(out, err)).
			WithFix("run 'lid git sync' again before replacing the sandbox")
	}
	return prefix, nil
}

func listsSandbox(listed, name string) bool {
	for _, line := range strings.Split(listed, "\n") {
		if strings.TrimSpace(line) == name {
			return true
		}
	}
	return false
}

func syncWhy(out string, err error) string {
	if errors.Is(err, errTimedOut) {
		return err.Error()
	}
	return firstLine(out)
}

// PruneSyncedWork deletes the refs of earlier sandboxes whose work is already
// in the user's own branches, and returns the prefixes it removed. Refs are
// what keep a copy alive, so the copies would otherwise pile up one sandbox at
// a time. A copy holding anything the user's branches do not is left alone,
// as is current, the sandbox still in use. Remote-tracking refs of a sandbox
// remote do not count as the user's: sbx deletes them along with the sandbox.
func PruneSyncedWork(h Host, cfg *config.Config, current string) []string {
	deadline := time.Now().Add(SyncTimeout)
	git := func(args ...string) (string, error) {
		out, err := h.outputBy(deadline, append([]string{"git", "-C", cfg.ProjectDir}, args...))
		return strings.TrimSpace(out), err
	}

	base := syncRefs(cfg)
	listed, err := git("for-each-ref", "--format=%(refname)", base)
	if err != nil {
		return nil
	}
	copies := map[string][]string{}
	newestMemory := ""
	for _, ref := range strings.Fields(listed) {
		instance, rest, _ := strings.Cut(strings.TrimPrefix(ref, base), "/")
		if !strings.HasPrefix(ref, base) || !syncInstance.MatchString(instance) {
			continue
		}
		if rest == "memory" && instance > newestMemory {
			newestMemory = instance
		}
		if base+instance == current {
			continue
		}
		copies[base+instance] = append(copies[base+instance], ref)
	}

	kept := func(commit string) bool {
		out, err := git("rev-list", "-n", "1", commit, "--not", "--branches", "--exclude=sandbox-*/*", "--remotes")
		return err == nil && out == ""
	}
	// Memory is in no branch, so it is spent in another way: a later sandbox
	// took it over when it was made, or there was none to take.
	spentMemory := func(ref string) bool {
		if strings.TrimSuffix(strings.TrimPrefix(ref, base), "/memory") < newestMemory {
			return true
		}
		names, err := git("ls-tree", "--name-only", ref)
		return err == nil && names == ""
	}
	redundant := func(ref string) bool {
		if strings.HasSuffix(ref, "/memory") {
			return spentMemory(ref)
		}
		if !strings.HasSuffix(ref, "/wip") {
			return kept(ref)
		}
		tree, err := git("rev-parse", "--verify", "--quiet", ref+"^{tree}")
		under, underErr := git("rev-parse", "--verify", "--quiet", ref+"^^{tree}")
		return err == nil && underErr == nil && tree != "" && tree == under && kept(ref+"^")
	}

	var removed []string
	for prefix, refs := range copies {
		var work []string
		memory := ""
		for _, ref := range refs {
			if ref == prefix+"/memory" {
				memory = ref
			} else {
				work = append(work, ref)
			}
		}
		all := true
		for _, ref := range work {
			if !redundant(ref) {
				all = false
				break
			}
		}
		if !all {
			continue
		}
		deleted := true
		if memory != "" {
			if redundant(memory) {
				work = append(work, memory)
			} else {
				deleted = false
			}
		}
		for _, ref := range work {
			if _, err := git("update-ref", "-d", ref); err != nil {
				deleted = false
			}
		}
		if deleted {
			removed = append(removed, prefix)
		}
	}
	sort.Strings(removed)
	return removed
}

// sbxSnapshotScript commits the project's working tree, untracked files
// included, to a ref of its own, and prints the sandbox's sync instance on the
// last line. It works through a copy of the index, so the agent's branch,
// index and files are left exactly as they were. The copy keeps the index's
// stat cache, so only files that changed are read again. The ref is moved,
// never added to, so earlier snapshots become unreachable and git's own
// housekeeping collects them.
//
// Retained memory gets a ref too. Git ignores its folder, so the working tree
// snapshot never holds it. A sandbox with nothing retained says so with an
// empty tree, which is how the host learns that an earlier sandbox's memory
// was restored and need not be offered again.
func sbxSnapshotScript(cfg *config.Config) string {
	return fmt.Sprintf(`set -e
[ -d /run/sandbox/source ] || { echo %s; exit 0; }
cd %q
id_file=%q
[ -s "$id_file" ] || date -u +%%Y%%m%%d-%%H%%M%%S > "$id_file"
dir=$(git rev-parse --absolute-git-dir)
find "$dir" -maxdepth 1 -name 'lid-sync-index.*' -mmin +10 -delete 2>/dev/null || true
index=$(mktemp "$dir/lid-sync-index.XXXXXX")
kept=$(mktemp "$dir/lid-sync-index.XXXXXX")
trap 'rm -f "$index" "$index.lock" "$kept" "$kept.lock"' EXIT
rm -f "$kept"
saved=%q
if [ -d "$saved" ] && [ ! -L "$saved" ]; then
  (cd "$saved" && GIT_DIR="$dir" GIT_WORK_TREE="$PWD" GIT_INDEX_FILE="$kept" git add -A -f . >/dev/null 2>&1)
fi
tree=$(GIT_INDEX_FILE="$kept" git write-tree)
ref=%q
if [ "$(git rev-parse -q --verify "$ref^{tree}" || true)" != "$tree" ]; then
  commit=$(git -c user.name=lid -c user.email=lid@localhost commit-tree "$tree" -m "lid: retained memory")
  git update-ref "$ref" "$commit"
fi
if head=$(git rev-parse -q --verify HEAD^{commit}); then
  if [ -f "$dir/index" ]; then cp "$dir/index" "$index"; else rm -f "$index"; fi
  export GIT_INDEX_FILE="$index"
  [ -f "$index" ] || git read-tree "$head"
  git add -A >/dev/null 2>&1
  tree=$(git write-tree)
  ref=%q
  if [ "$(git rev-parse -q --verify "$ref^{tree}" || true)" != "$tree" ] ||
     [ "$(git rev-parse -q --verify "$ref^" || true)" != "$head" ]; then
    commit=$(git -c user.name=lid -c user.email=lid@localhost commit-tree "$tree" -p "$head" -m "lid: uncommitted work")
    git update-ref "$ref" "$commit"
  fi
fi
cat "$id_file"
`, syncNotAClone, cfg.ProjectDir, syncInstanceFile, savedMemoryDir, syncMemoryRef, syncSnapshotRef)
}

// savedMemoryDir is where lid-memory retains memory, relative to the project.
var savedMemoryDir = strings.TrimSuffix(template.MemoryIgnore, "/")

// sbxRestoreMemoryScript puts the memory the last clone retained into a new
// one, where the agent's own restore finds it. It reads the newest memory ref
// from the read-only mount of the host's repository, so nothing is sent from
// the host and nothing lands in the user's working folder. It runs once, when
// the sandbox is made: after that the folder is the agent's to keep or clear.
// Whatever goes wrong, the sandbox still starts.
func sbxRestoreMemoryScript(cfg *config.Config) string {
	return fmt.Sprintf(`src=%s
[ -d "$src" ] || exit 0
cd %q || exit 0
saved=%q
[ -e "$saved" ] && exit 0
from() { git -c safe.directory='*' -C "$src" "$@"; }
ref=$(from for-each-ref --format='%%(refname)' %q 2>/dev/null |
  grep -E '^%s[0-9]{8}-[0-9]{6}/memory$' | LC_ALL=C sort | tail -n 1)
[ -n "$ref" ] || exit 0
[ -n "$(from ls-tree --name-only "$ref" 2>/dev/null)" ] || exit 0
tmp="$saved.tmp.$$"
rm -rf "$tmp"
mkdir -p "$tmp" || exit 0
if from archive --format=tar "$ref" | tar -xf - -C "$tmp"; then
  find "$tmp" ! -type f ! -type d -delete 2>/dev/null
  mv "$tmp" "$saved"
  git check-ignore -q "$saved/MEMORY.md" 2>/dev/null ||
    printf '%%s/\n' "$saved" >> "$(git rev-parse --git-path info/exclude)"
  echo "put the memory an earlier sandbox retained into $saved"
else
  rm -rf "$tmp"
  echo "could not read the memory an earlier sandbox retained from $ref" >&2
fi
exit 0
`, shellQuote(sbxSource), cfg.ProjectDir, savedMemoryDir, syncRefs(cfg)+"*/memory", regexp.QuoteMeta(syncRefs(cfg)))
}

func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}
