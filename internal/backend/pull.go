package backend

import (
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/neoighodaro/lid/internal/config"
	"github.com/neoighodaro/lid/internal/failure"
)

// Pending is what a copy of a sandbox's work holds that a branch on the host
// does not.
type Pending struct {
	Prefix string
	Branch string
	Ref    string
	// Current says Branch is the one checked out, and New that the host has no
	// such branch yet.
	Current bool
	New     bool
	// Base is what the agent's commits are compared with: the host's branch,
	// or for a new one the commit it left the user's work at.
	Base string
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
	branch := currentBranch(git)
	if branch == "" {
		return Pending{Prefix: prefix}, failure.New("this repository is not on a branch, so there is nothing to move forward").
			WithFix("switch to the branch that should receive the agent's commits, or name one: 'lid git pull <branch>'")
	}
	return pendingOn(git, prefix, branch, true)
}

// PendingBranch compares the copy under prefix with the host's branch of that
// name, which need not be checked out, or exist.
func PendingBranch(h Host, cfg *config.Config, prefix, branch string) (Pending, error) {
	git := hostGit(h, cfg, time.Now().Add(SyncTimeout))
	if _, err := git("check-ref-format", "refs/heads/"+branch); err != nil || strings.HasPrefix(branch, "-") {
		return Pending{Prefix: prefix}, failure.New("%s is not a branch name git accepts", displayName(branch)).
			WithFix("'lid git sync' lists the branches the agent has work on")
	}
	return pendingOn(git, prefix, branch, branch == currentBranch(git))
}

func currentBranch(git func(...string) (string, error)) string {
	branch, err := git("symbolic-ref", "--short", "-q", "HEAD")
	if err != nil {
		return ""
	}
	return branch
}

// notTheUsers narrows a rev-list to commits none of the user's branches hold.
// A sandbox remote's branches do not count: sbx deletes them with the sandbox.
var notTheUsers = []string{"--not", "--branches", "--exclude=sandbox-*/*", "--remotes"}

func pendingOn(git func(...string) (string, error), prefix, branch string, current bool) (Pending, error) {
	p := Pending{Prefix: prefix, Branch: branch, Ref: prefix + "/heads/" + branch, Current: current}

	tip, err := git("rev-parse", "--verify", "--quiet", p.Ref+"^{commit}")
	if err != nil || tip == "" {
		has, _ := git("for-each-ref", "--format=%(refname:lstrip=5)", prefix+"/heads/")
		fix := "the agent has not made a branch yet"
		if names := strings.Fields(has); len(names) > 0 {
			fix = "it has " + printable(strings.Join(names, ", ")) + "; bring one over with 'lid git pull <branch>'"
		}
		return p, failure.New("the sandbox has no %s branch", branch).WithFix("%s", fix)
	}
	p.Tip = tip

	newCommits := []string{"HEAD.." + p.Tip}
	p.Base = branch
	from := "HEAD"
	if !current {
		from = "refs/heads/" + branch
		newCommits = []string{from + ".." + p.Tip}
		if _, err := git("rev-parse", "--verify", "--quiet", from+"^{commit}"); err != nil {
			p.New = true
			newCommits = append([]string{p.Tip}, notTheUsers...)
			from, err = git("merge-base", "HEAD", p.Tip)
			if err != nil || from == "" {
				if from, err = git("mktree"); err != nil {
					return p, failure.New("cannot work out what %s changes: %s", displayName(branch), firstLine(from))
				}
			}
			p.Base = from
		}
	}

	log, err := git(append([]string{"log", "--format=%h %s"}, newCommits...)...)
	if err != nil {
		return p, failure.New("cannot list the agent's commits: %s", firstLine(log))
	}
	if log != "" {
		for _, line := range strings.Split(log, "\n") {
			p.Commits = append(p.Commits, printable(line))
		}
	}
	if log != "" && !p.New {
		if _, err := git("merge-base", "--is-ancestor", from, p.Tip); err != nil {
			p.Diverged = true
		}
	}
	if log != "" || p.New {
		risky, err := riskyChanges(git, from, p.Tip)
		if err != nil {
			return p, err
		}
		p.Risky = risky
	}
	if !current {
		return p, nil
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

// BranchWork is a branch in the sandbox with commits the user lacks.
type BranchWork struct {
	Name    string
	Commits int
	// New says the host has no branch of this name.
	New bool
}

// OtherWork lists the branches in the copy under prefix, besides the one
// checked out on the host, that hold commits the user does not have. A branch
// the host has is compared with the host's; any other counts only what no
// branch of the user's holds, so one that was merged is not brought up again.
func OtherWork(h Host, cfg *config.Config, prefix string) []BranchWork {
	git := hostGit(h, cfg, time.Now().Add(SyncTimeout))
	current := currentBranch(git)
	listed, err := git("for-each-ref", "--format=%(refname)", prefix+"/heads/")
	if err != nil {
		return nil
	}
	var others []BranchWork
	for _, ref := range strings.Fields(listed) {
		name, ok := strings.CutPrefix(ref, prefix+"/heads/")
		if !ok || name == current {
			continue
		}
		work := BranchWork{Name: name}
		lacking := []string{"refs/heads/" + name + ".." + ref}
		if _, err := git("rev-parse", "--verify", "--quiet", "refs/heads/"+name+"^{commit}"); err != nil {
			work.New = true
			lacking = append([]string{ref}, notTheUsers...)
		}
		out, err := git(append([]string{"rev-list", "--count"}, lacking...)...)
		if err != nil {
			continue
		}
		if work.Commits, err = strconv.Atoi(out); err == nil && work.Commits > 0 {
			others = append(others, work)
		}
	}
	return others
}

var plainWord = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/+-]*$`)

// ShellWord is s as one word of a command shown for the user to copy. Git lets
// a branch name hold most of what a shell acts on, and the agent picks it.
func ShellWord(s string) string {
	if plainWord.MatchString(s) {
		return s
	}
	return shellQuote(printable(s))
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

// pullElsewhere creates or fast-forwards a branch that is not checked out,
// leaving the working tree alone. 'git branch' itself refuses a branch another
// worktree has checked out, which would be left looking modified.
func pullElsewhere(git func(...string) (string, error), p Pending) error {
	if p.New {
		if out, err := git("branch", "--no-track", p.Branch, p.Tip); err != nil {
			return failure.New("git would not create %s: %s", displayName(p.Branch), firstLine(out))
		}
		return nil
	}
	if len(p.Commits) == 0 {
		return nil
	}
	if _, err := git("merge-base", "--is-ancestor", "refs/heads/"+p.Branch, p.Tip); err != nil {
		return failure.New("%s has commits the sandbox's %s does not, so it cannot be fast-forwarded", p.Branch, p.Branch).
			WithFix("switch to it and merge or rebase it yourself: 'git merge %s'", ShellWord(p.Ref))
	}
	if out, err := git("branch", "--no-track", "-f", p.Branch, p.Tip); err != nil {
		return failure.New("git would not fast-forward %s: %s", displayName(p.Branch), firstLine(out)).
			WithFix("if another worktree has it checked out, run 'git merge --ff-only %s' there", ShellWord(p.Ref))
	}
	return nil
}

// PullWork fast-forwards the host branch to the sandbox's commits. With
// uncommitted it then makes the working tree match the agent's, leaving those
// changes unstaged, exactly as the agent has them.
func PullWork(h Host, cfg *config.Config, p Pending, uncommitted bool) error {
	git := hostGit(h, cfg, time.Now().Add(SyncTimeout))

	if !p.Current {
		return pullElsewhere(git, p)
	}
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
