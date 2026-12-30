package backend

import (
	"fmt"
	"strings"
	"time"

	"github.com/neoighodaro/lid/internal/config"
)

// Drift is how far a clone's branch and the user's branch of the same name
// have moved apart.
type Drift struct {
	Branch string
	// Behind counts the user's commits the clone lacks, and Ahead the clone's
	// commits the user lacks.
	Behind int
	Ahead  int
}

// Drifter is a backend whose sandbox can fall behind the user's branches.
type Drifter interface {
	// BranchDrift compares the branch checked out on the host with the
	// clone's. It reports false when there is nothing to compare: no clone,
	// no such branch in it, or no answer in time.
	BranchDrift(h Host, cfg *config.Config) (Drift, bool)
}

// DriftTimeout bounds the comparison, which every start waits for.
var DriftTimeout = 10 * time.Second

func (b sbx) BranchDrift(h Host, cfg *config.Config) (Drift, bool) {
	if !b.KeepsWork(cfg) {
		return Drift{}, false
	}
	deadline := time.Now().Add(DriftTimeout)
	git := hostGit(h, cfg, deadline)
	branch := currentBranch(git)
	if branch == "" {
		return Drift{}, false
	}
	tip, err := git("rev-parse", "--verify", "--quiet", "HEAD^{commit}")
	if err != nil || tip == "" {
		return Drift{}, false
	}
	out, err := h.outputBy(deadline, sbxSelfArgv(cfg, sbxDriftScript(cfg, branch, tip)))
	if err != nil {
		return Drift{}, false
	}
	d := Drift{Branch: branch}
	if n, err := fmt.Sscanf(lastLine(out), "%d %d", &d.Ahead, &d.Behind); err != nil || n != 2 || d.Ahead < 0 || d.Behind < 0 {
		return Drift{}, false
	}
	return d, true
}

// sbxDriftScript counts the commits each side lacks. Neither side holds the
// other's newest commits, so it borrows the objects of the host's repository,
// mounted read-only, for the one command. Nothing is fetched and no ref moves.
func sbxDriftScript(cfg *config.Config, branch, tip string) string {
	return strings.Join([]string{
		"src=" + shellQuote(sbxSource),
		`[ -d "$src" ] || exit 1`,
		"cd " + shellQuote(mountedDir(cfg)) + " || exit 1",
		`GIT_ALTERNATE_OBJECT_DIRECTORIES=$(git -c safe.directory='*' -C "$src" rev-parse --path-format=absolute --git-path objects) || exit 1`,
		"export GIT_ALTERNATE_OBJECT_DIRECTORIES",
		"git rev-list --left-right --count " + shellQuote("refs/heads/"+branch+"..."+tip) + " --",
	}, "\n") + "\n"
}
