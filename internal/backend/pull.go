package backend

import (
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/neoighodaro/lid/internal/config"
	"github.com/neoighodaro/lid/internal/failure"
)

// Pending is what a copy of a sandbox's work holds that the branch checked
// out on the host does not.
type Pending struct {
	Prefix string
	Branch string
	Ref    string
	// Commits the host branch lacks, newest first, one line each.
	Commits []string
	// Diverged says the host branch has commits of its own, so it cannot be
	// fast-forwarded.
	Diverged bool
	// Risky lists changed files that run on their own or configure a tool.
	Risky []string
	// Uncommitted lists what the agent has changed without committing, as git
	// prints name and status.
	Uncommitted []string
	// OnBranch says those changes sit on top of Ref rather than another branch.
	OnBranch bool

	// Tip and Wip are the commits Ref and the uncommitted snapshot pointed at
	// when this was worked out. A copy running in the background can move both
	// refs, so what is pulled is these, the commits the user was shown.
	Tip string
	Wip string
}

func hostGit(h Host, cfg *config.Config, deadline time.Time) func(args ...string) (string, error) {
	return func(args ...string) (string, error) {
		out, err := h.outputBy(deadline, append([]string{"git", "-C", cfg.ProjectDir}, args...))
		return strings.TrimSpace(out), err
	}
}

// LatestSyncedWork returns the prefix of the newest copy lid holds for cfg's
// sandbox, or "" when there is none. It is how work is still reached after the
// sandbox itself is gone.
func LatestSyncedWork(h Host, cfg *config.Config) string {
	git := hostGit(h, cfg, time.Now().Add(SyncTimeout))
	base := syncRefs(cfg)
	listed, err := git("for-each-ref", "--format=%(refname)", base)
	if err != nil {
		return ""
	}
	latest := ""
	for _, ref := range strings.Fields(listed) {
		instance, rest, _ := strings.Cut(strings.TrimPrefix(ref, base), "/")
		if strings.HasPrefix(ref, base) && rest != "memory" && syncInstance.MatchString(instance) && instance > latest {
			latest = instance
		}
	}
	if latest == "" {
		return ""
	}
	return base + latest
}

// PendingWork compares the copy under prefix with the branch checked out on
// the host.
func PendingWork(h Host, cfg *config.Config, prefix string) (Pending, error) {
	git := hostGit(h, cfg, time.Now().Add(SyncTimeout))
	p := Pending{Prefix: prefix}

	branch, err := git("symbolic-ref", "--short", "-q", "HEAD")
	if err != nil || branch == "" {
		return p, failure.New("this repository is not on a branch, so there is nothing to move forward").
			WithFix("switch to the branch that should receive the agent's commits")
	}
	p.Branch, p.Ref = branch, prefix+"/heads/"+branch

	tip, err := git("rev-parse", "--verify", "--quiet", p.Ref+"^{commit}")
	if err != nil || tip == "" {
		has, _ := git("for-each-ref", "--format=%(refname:lstrip=5)", prefix+"/heads/")
		fix := "the agent has not made a branch yet"
		if names := strings.Fields(has); len(names) > 0 {
			fix = "it has " + printable(strings.Join(names, ", ")) + "; take one as a new branch with 'git switch -c <branch> " + prefix + "/heads/<branch>'"
		}
		return p, failure.New("the sandbox has no %s branch", branch).WithFix("%s", fix)
	}
	p.Tip = tip

	log, err := git("log", "--format=%h %s", "HEAD.."+p.Tip)
	if err != nil {
		return p, failure.New("cannot list the agent's commits: %s", firstLine(log))
	}
	if log != "" {
		for _, line := range strings.Split(log, "\n") {
			p.Commits = append(p.Commits, printable(line))
		}
		if _, err := git("merge-base", "--is-ancestor", "HEAD", p.Tip); err != nil {
			p.Diverged = true
		}
		risky, err := riskyChanges(git, "HEAD", p.Tip)
		if err != nil {
			return p, err
		}
		p.Risky = risky
	}

	wip, err := git("rev-parse", "--verify", "--quiet", prefix+"/wip^{commit}")
	if err != nil || wip == "" {
		return p, nil
	}
	status, err := git("diff", "--name-status", "--no-renames", "-z", wip+"^", wip)
	if err != nil {
		return p, failure.New("cannot list the agent's uncommitted changes: %s", firstLine(status))
	}
	fields := strings.Split(strings.TrimRight(status, "\x00"), "\x00")
	for i := 0; i+1 < len(fields); i += 2 {
		p.Uncommitted = append(p.Uncommitted, printable(fields[i])+" "+displayName(fields[i+1]))
	}
	if len(p.Uncommitted) == 0 {
		return p, nil
	}
	p.Wip = wip
	under, err := git("rev-parse", "--verify", "--quiet", wip+"^")
	p.OnBranch = err == nil && under == p.Tip
	risky, err := riskyChanges(git, wip+"^", wip)
	if err != nil {
		return p, err
	}
	p.Risky = mergeSorted(p.Risky, risky)
	return p, nil
}

const (
	gitModeSymlink   = "120000"
	gitModeSubmodule = "160000"
)

// riskyChanges lists, ready to show, what differs between two commits that a
// machine runs or obeys without being asked. Beyond the files riskyPaths
// knows by name, that is every symbolic link and submodule the change adds or
// alters: a link standing where .vscode or a Makefile should be has a name
// that says nothing about where it leads.
func riskyChanges(git func(...string) (string, error), from, to string) ([]string, error) {
	out, err := git("diff", "--raw", "--no-renames", "--no-abbrev", "-z", from, to)
	if err != nil {
		return nil, failure.New("cannot list what changed between %s and %s: %s", from, to, firstLine(out))
	}
	var names, risky []string
	fields := strings.Split(out, "\x00")
	for i := 0; i+1 < len(fields); i += 2 {
		meta := strings.Fields(strings.TrimPrefix(fields[i], ":"))
		name := fields[i+1]
		if len(meta) < 2 || name == "" {
			return nil, failure.New("cannot read what changed between %s and %s", from, to)
		}
		switch meta[1] {
		case gitModeSymlink:
			risky = append(risky, displayName(name)+" (a symbolic link)")
		case gitModeSubmodule:
			risky = append(risky, displayName(name)+" (a submodule)")
		default:
			names = append(names, name)
		}
	}
	return mergeSorted(risky, riskyPaths(names)), nil
}

// changedNames lists the files that differ between two commits, exactly as
// git stores them: -z keeps git from quoting or escaping a name, which would
// let an awkward one slip past a check made on its text.
func changedNames(git func(...string) (string, error), from, to string, filter ...string) ([]string, error) {
	args := append([]string{"diff", "--name-only", "--no-renames", "-z"}, filter...)
	out, err := git(append(args, from, to)...)
	if err != nil {
		return nil, failure.New("cannot list what changed between %s and %s: %s", from, to, firstLine(out))
	}
	var names []string
	for _, name := range strings.Split(out, "\x00") {
		if name != "" {
			names = append(names, name)
		}
	}
	return names, nil
}

// printable drops everything a terminal would act on rather than show. The
// sandbox writes commit subjects and file names, and they are printed right
// above a question the user answers.
func printable(s string) string {
	return strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, s)
}

// displayName shows a file name as it is when it is plain, and quoted, with
// its odd characters escaped, when it is not.
func displayName(name string) string {
	if printable(name) == name && strings.TrimSpace(name) == name {
		return name
	}
	return strconv.Quote(name)
}

// PullWork fast-forwards the host branch to the sandbox's commits. With
// uncommitted it then makes the working tree match the agent's, leaving those
// changes unstaged, exactly as the agent has them.
func PullWork(h Host, cfg *config.Config, p Pending, uncommitted bool) error {
	git := hostGit(h, cfg, time.Now().Add(SyncTimeout))

	if len(p.Commits) > 0 {
		if p.Diverged {
			return failure.New("%s has commits the sandbox's %s does not, so it cannot be fast-forwarded", p.Branch, p.Branch).
				WithFix("merge or rebase it yourself: 'git merge %s'", p.Ref)
		}
		if out, err := git("merge", "--ff-only", p.Tip); err != nil {
			return failure.New("git would not fast-forward %s: %s", p.Branch, firstLine(out)).
				WithFix("commit or stash the changes it names, then run 'lid git pull' again")
		}
	}
	if !uncommitted || len(p.Uncommitted) == 0 {
		return nil
	}

	if !p.OnBranch {
		return failure.New("the agent's uncommitted changes sit on another branch than %s", p.Branch).
			WithFix("take them as a branch of their own: 'git switch -c <name> %s/wip'", p.Prefix)
	}
	if dirty, err := git("status", "--porcelain", "--untracked-files=no"); err != nil || dirty != "" {
		return failure.New("this working tree has changes of its own, which the agent's would overwrite").
			WithFix("commit or stash them, then run 'lid git pull --uncommitted' again")
	}
	top, err := git("rev-parse", "--show-toplevel")
	if err != nil {
		return failure.New("cannot find the top of this repository")
	}
	added, err := changedNames(git, "HEAD", p.Wip, "--diff-filter=A")
	if err != nil {
		return err
	}
	for _, name := range added {
		if _, err := os.Lstat(filepath.Join(top, filepath.FromSlash(name))); err == nil {
			return failure.New("%s exists here untracked, and the agent's copy would overwrite it", displayName(name)).
				WithFix("move it aside, then run 'lid git pull --uncommitted' again")
		}
	}
	if out, err := git("restore", "--source="+p.Wip, "--worktree", "--", ":/"); err != nil {
		return failure.New("git would not bring the uncommitted changes over: %s", firstLine(out))
	}
	return nil
}

// riskyNames and riskyDirs are lowercase, and names are lowered before they
// are compared: a Mac's file system does not tell MAKEFILE from Makefile, so
// neither may the check.
var riskyNames = map[string]bool{
	"makefile": true, "gnumakefile": true, "justfile": true,
	"taskfile.yml": true, "taskfile.yaml": true, "package.json": true, "composer.json": true,
	"setup.py": true, "conftest.py": true, "build.gradle": true, "rakefile": true,
	".envrc": true, ".pre-commit-config.yaml": true, ".gitlab-ci.yml": true,
	".gitattributes": true, ".gitmodules": true, "lid.yaml": true, "lid.local.yaml": true,
}

var riskyDirs = []string{".vscode/", ".idea/", ".github/", ".husky/", ".claude/", ".cursor/", ".devcontainer/", ".config/lid/"}

// riskyPaths picks out files a machine runs or obeys without being asked:
// build and task files, editor and CI configuration, git's own, and lid's.
// It returns them ready to show.
func riskyPaths(names []string) []string {
	var risky []string
	for _, name := range names {
		lower := strings.ToLower(name)
		hit := riskyNames[path.Base(lower)] || strings.HasSuffix(lower, ".mk")
		within := "/" + lower + "/"
		for _, dir := range riskyDirs {
			if strings.Contains(within, "/"+dir) {
				hit = true
			}
		}
		if hit {
			risky = append(risky, displayName(name))
		}
	}
	return risky
}

func mergeSorted(a, b []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, name := range append(a, b...) {
		if !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}
