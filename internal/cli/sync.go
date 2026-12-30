package cli

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/neoighodaro/lid/internal/app"
	"github.com/neoighodaro/lid/internal/backend"
	"github.com/neoighodaro/lid/internal/config"
	"github.com/neoighodaro/lid/internal/failure"
	"github.com/neoighodaro/lid/internal/ui"
	"github.com/spf13/cobra"
)

var syncEvery = func(cfg *config.Config) time.Duration { return cfg.CloneSyncInterval() }

// syncNotice is how long a copy may take before lid says it is still at it.
var syncNotice = 2 * time.Second

func newGitCommand(a *app.App) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "git",
		Short: "Move work between a clone sandbox and this repository",
		Long: "Move work between a clone sandbox and this repository.\n\n" +
			"With 'clone: true' the agent works on its own git clone inside the sandbox, so\n" +
			"its work reaches this repository only when it is brought over. 'sync' keeps a\n" +
			"safety copy of everything, and 'pull' moves your branch forward to the agent's\n" +
			"commits once you have looked at them.",
	}
	cmd.AddCommand(newGitSyncCommand(a), newGitPullCommand(a))
	return cmd
}

func cloneKeeper(a *app.App) (*config.Config, backend.WorkKeeper, error) {
	cfg, err := a.Config()
	if err != nil {
		return nil, nil, err
	}
	b, err := resolveBackend(a, cfg)
	if err != nil {
		return nil, nil, err
	}
	keeper := workKeeper(b, cfg)
	if keeper == nil {
		return nil, nil, failure.New("%s works in this folder, so there is nothing to bring over", cfg.Name).
			WithFix("only a sandbox with 'clone: true' keeps its own copy of the project")
	}
	return cfg, keeper, nil
}

func newGitSyncCommand(a *app.App) *cobra.Command {
	return &cobra.Command{
		Use:   "sync",
		Short: "Copy the work in a clone sandbox into this repository",
		Long: "Copy the work in a clone sandbox into this repository.\n\n" +
			"With 'clone: true' the project lives in the sandbox, and removing the sandbox\n" +
			"removes the work. This fetches the sandbox's branches, and a snapshot of what\n" +
			"the agent has not committed, into refs under refs/lid/ in this repository.\n" +
			"Nothing is checked out and none of your branches move.\n\n" +
			"'lid start' does the same in the background while a session runs.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, keeper, err := cloneKeeper(a)
			if err != nil {
				return err
			}
			prefix, err := keeper.SyncWork(a.SandboxHost(), cfg)
			if err != nil {
				return err
			}
			if prefix == "" {
				return failure.New("there is no %s clone sandbox to copy from", cfg.Name).
					WithFix("run 'lid start' to create it")
			}
			reportSynced(a, prefix)
			reportPruned(a, backend.PruneSyncedWork(a.SandboxHost(), cfg, prefix))
			reportPending(a, cfg, prefix)
			return nil
		},
	}
}

func newGitPullCommand(a *app.App) *cobra.Command {
	var uncommitted, yes bool

	cmd := &cobra.Command{
		Use:   "pull [branch]",
		Short: "Bring the commits the agent made in a clone sandbox into your branch",
		Long: "Bring the commits the agent made in a clone sandbox into your branch.\n\n" +
			"This copies the sandbox's work out first, as 'lid git sync' does, then lists the\n" +
			"commits the branch you are on does not have, names any changed file that runs\n" +
			"on its own or configures a tool, and asks before fast-forwarding. It never\n" +
			"merges: a branch with commits of its own is left for you.\n\n" +
			"Without a branch it works on the one you are on, and lists the agent's other\n" +
			"branches that hold commits you do not have. Name one to bring it over: it is\n" +
			"created here if you do not have it, and your working tree stays as it is.\n\n" +
			"--uncommitted also brings what the agent has not committed, as unstaged\n" +
			"changes. When the sandbox is gone, the last copy lid kept is used.",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, keeper, err := cloneKeeper(a)
			if err != nil {
				return err
			}
			host := a.SandboxHost()

			prefix, syncErr := keeper.SyncWork(host, cfg)
			if prefix == "" {
				prefix = backend.LatestSyncedWork(host, cfg)
				if prefix == "" {
					if syncErr != nil {
						return syncErr
					}
					return failure.New("there is no %s clone sandbox, and no copy of an earlier one", cfg.Name).
						WithFix("run 'lid start' to create it")
				}
				fmt.Fprintln(a.Err, ui.Err.Warn.Render("The sandbox did not answer, so this uses the last copy lid kept: "+prefix))
			} else if syncErr != nil {
				fmt.Fprintln(a.Err, ui.RenderError(syncErr))
			}

			var pending backend.Pending
			if len(args) == 1 {
				pending, err = backend.PendingBranch(host, cfg, prefix, args[0])
			} else {
				pending, err = backend.PendingWork(host, cfg, prefix)
			}
			if err != nil {
				return err
			}
			if uncommitted && !pending.Current {
				return failure.New("--uncommitted changes the files you have open, so it needs %s checked out", pending.Branch).
					WithFix("run 'lid git pull %s', switch to it, then run 'lid git pull --uncommitted'", backend.ShellWord(pending.Branch))
			}
			if len(args) == 0 {
				defer reportOthers(a, cfg, prefix)
			}
			take := len(pending.Uncommitted) > 0 && uncommitted
			if len(pending.Commits) == 0 && !take && !pending.New {
				fmt.Fprintln(a.Err, ui.Err.Info.Render(pending.Branch+" already has every commit the agent made"))
				if len(pending.Uncommitted) > 0 {
					fmt.Fprintln(a.Err, ui.Err.Info.Render(fmt.Sprintf("  the agent has %s it has not committed; 'lid git pull --uncommitted' brings them over", countOf(len(pending.Uncommitted), "file"))))
				}
				return nil
			}

			describePending(a, pending, take)
			if !yes {
				question := "Bring this into " + pending.Branch + "? [y/N] "
				if pending.New {
					question = "Create " + pending.Branch + " from this? [y/N] "
				}
				fmt.Fprint(a.Err, ui.Err.Info.Render(question))
				answer, entered := readAnswer(a.In)
				if !entered {
					fmt.Fprintln(a.Err)
				}
				if !isYes(answer) {
					left := "Left " + pending.Branch + " where it was"
					if pending.New {
						left = "Did not create " + pending.Branch
					}
					fmt.Fprintln(a.Err, ui.Err.Info.Render(left))
					return nil
				}
			}

			if err := backend.PullWork(host, cfg, pending, uncommitted); err != nil {
				return err
			}
			if pending.New {
				fmt.Fprintln(a.Err, ui.Err.Success.Render("Created "+pending.Branch))
				fmt.Fprintln(a.Err, ui.Err.Info.Render("  'git switch "+backend.ShellWord(pending.Branch)+"' checks it out"))
			} else if n := len(pending.Commits); n > 0 {
				fmt.Fprintln(a.Err, ui.Err.Success.Render(fmt.Sprintf("Moved %s forward by %s", pending.Branch, countOf(n, "commit"))))
			}
			if take {
				fmt.Fprintln(a.Err, ui.Err.Success.Render(fmt.Sprintf("Brought over %s of uncommitted changes, unstaged", countOf(len(pending.Uncommitted), "file"))))
			}
			return nil
		},
	}

	cmd.Flags().BoolVar(&uncommitted, "uncommitted", false, "also bring what the agent has not committed, as unstaged changes")
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "do not ask before moving the branch")
	return cmd
}

const pendingShown = 20

func describePending(a *app.App, p backend.Pending, uncommitted bool) {
	if p.New {
		fmt.Fprintln(a.Err, ui.Err.Strong.Render(fmt.Sprintf("%s is a branch you do not have, with %s none of your branches hold", p.Branch, countOf(len(p.Commits), "commit"))))
	}
	if n := len(p.Commits); n > 0 {
		if !p.New {
			fmt.Fprintln(a.Err, ui.Err.Strong.Render(fmt.Sprintf("%s the agent made that %s does not have:", countOf(n, "commit"), p.Branch)))
		}
		for i, line := range p.Commits {
			if i == pendingShown {
				fmt.Fprintln(a.Err, ui.Err.Info.Render(fmt.Sprintf("  and %d more; 'git log %s..%s' lists them all", n-pendingShown, backend.ShellWord(p.Base), backend.ShellWord(p.Ref))))
				break
			}
			fmt.Fprintln(a.Err, "  "+line)
		}
	}
	if uncommitted {
		fmt.Fprintln(a.Err, ui.Err.Strong.Render(fmt.Sprintf("%s the agent changed without committing:", countOf(len(p.Uncommitted), "file"))))
		for i, line := range p.Uncommitted {
			if i == pendingShown {
				fmt.Fprintln(a.Err, ui.Err.Info.Render(fmt.Sprintf("  and %d more", len(p.Uncommitted)-pendingShown)))
				break
			}
			fmt.Fprintln(a.Err, "  "+line)
		}
	}
	if len(p.Risky) > 0 {
		fmt.Fprintln(a.Err, ui.RenderWarning(
			"this changes files your machine runs or obeys without being asked",
			"  "+strings.Join(p.Risky, "\n  ")+"\n\nBuild and task files, editor and CI configuration, and lid's own config take effect the next time a tool reads them. Read these before you run anything here.",
			"answer no, read the changes with the command below, then rerun",
		))
		fmt.Fprintln(a.Err, "  "+reviewCommand(p, uncommitted))
	}
}

// reviewCommand is the diff that shows everything a pull would bring. It is
// printed on a line of its own, outside the box, so it can be copied whole.
// Uncommitted changes sit in the snapshot on top of the agent's branch, so
// when they are coming too the snapshot is what to compare against.
func reviewCommand(p backend.Pending, uncommitted bool) string {
	against := p.Ref
	if uncommitted && len(p.Uncommitted) > 0 {
		against = p.Prefix + "/wip"
	}
	return "git diff " + backend.ShellWord(p.Base) + " " + backend.ShellWord(against)
}

// reportPending says, after a copy, that the agent has work the branch checked
// out here lacks. It is a hint, so anything that stops it from telling is
// passed over in silence.
func reportPending(a *app.App, cfg *config.Config, prefix string) {
	defer reportOthers(a, cfg, prefix)
	p, err := backend.PendingWork(a.SandboxHost(), cfg, prefix)
	if err != nil {
		return
	}
	if n := len(p.Commits); n > 0 {
		fmt.Fprintln(a.Err, ui.Err.Info.Render(fmt.Sprintf("  %s not in %s yet; 'lid git pull' brings them over", countOf(n, "commit"), p.Branch)))
	}
	if n := len(p.Uncommitted); n > 0 {
		fmt.Fprintln(a.Err, ui.Err.Info.Render(fmt.Sprintf("  %s changed but not committed; 'lid git pull --uncommitted' brings them over too", countOf(n, "file"))))
	}
}

// reportOthers names the agent's branches, besides the one checked out here,
// that hold commits the user lacks, each with the command that brings it over.
func reportOthers(a *app.App, cfg *config.Config, prefix string) {
	others := backend.OtherWork(a.SandboxHost(), cfg, prefix)
	if len(others) == 0 {
		return
	}
	fmt.Fprintln(a.Err, ui.Err.Info.Render("  the agent's other branches with commits you do not have:"))
	for i, other := range others {
		if i == pendingShown {
			fmt.Fprintln(a.Err, ui.Err.Info.Render(fmt.Sprintf("    and %d more", len(others)-pendingShown)))
			break
		}
		what := countOf(other.Commits, "commit")
		if other.New {
			what += ", a new branch"
		}
		fmt.Fprintln(a.Err, ui.Err.Info.Render("    lid git pull "+backend.ShellWord(other.Name)+"  ("+what+")"))
	}
}

func countOf(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

// clonePrompt tells the agent what working in a clone means, since nothing in
// the sandbox says so and its habits assume the user sees its files.
func clonePrompt(cfg *config.Config) string {
	return fmt.Sprintf(clonePromptText, cfg.CloneSyncInterval())
}

// identityPrompt is for a sandbox where neither the user's machine nor the
// sandbox says who the user is.
const identityPrompt = `# Ask who the user is before you commit

Git in this sandbox has no name and email for the user, so commits would carry a made-up author. Before your first commit, ask the user which name and email to use, then set them with "git config --global user.name" and "git config --global user.email". Do not guess them.`

const clonePromptText = `# You are working in a clone

This project directory is a private git clone on the sandbox's own disk, not the user's copy of the project. The user cannot see your files as you edit them. Only git carries your work to them.

- To hand work over, commit it on a branch, then tell the user which command to run on their machine: "lid git pull" when they are on that branch, "lid git pull <branch>" for any other, including one they do not have yet. It shows them your commits, warns about files that run on their own, then moves or creates the branch. Do not have them use refs/lid/ directly, which skips that review.
- Whenever you mention a commit or branch of yours, say where it is: only in this sandbox until they pull it. Do not say work is delivered until it is committed and they have pulled it.
- "lid git pull" copies your latest commits out first, so never tell the user to wait for a sync or try again after one.
- Before you say a branch is merged or safe to delete, check the user's repository and not this clone, since their branches may be behind yours: git -C /run/sandbox/source merge-base --is-ancestor <branch> <target>. If their target lacks your merge, tell them to pull it first.
- lid copies your branches and your uncommitted changes out every %s as a safety copy. "lid git pull --uncommitted" lets the user bring uncommitted changes over, but committing is the normal way.
- The user's repository is mounted read-only at /run/sandbox/source. To get commits they made after this sandbox was created, run "git pull /run/sandbox/source <branch>", or "git fetch /run/sandbox/source" and merge FETCH_HEAD.
- To refresh the upstream branches the user has, run: git fetch /run/sandbox/source '+refs/remotes/origin/*:refs/remotes/origin/*'
- Files git ignores, such as .env, are not in this clone. Copy the ones you need from /run/sandbox/source.
- Do not push to a remote unless the user asks you to.
- "lid" does not run in here. lid commands are for the user to run on their own machine.`

func workKeeper(b backend.Backend, cfg *config.Config) backend.WorkKeeper {
	keeper, ok := b.(backend.WorkKeeper)
	if !ok || !keeper.KeepsWork(cfg) {
		return nil
	}
	return keeper
}

func reportSynced(a *app.App, prefix string) {
	fmt.Fprintln(a.Err, ui.Err.Info.Render("Copied the sandbox's work to "+prefix+"/ (branches under heads/, uncommitted changes in wip)"))
}

func reportPruned(a *app.App, removed []string) {
	for _, prefix := range removed {
		fmt.Fprintln(a.Err, ui.Err.Info.Render("Removed "+prefix+"/, an earlier sandbox's copy that your branches already hold"))
	}
}

// syncInBackground copies a clone sandbox's work out on a timer for as
// long as a session runs, and returns the function that ends it: one last copy,
// then a line saying where the work is or why it could not be copied. It says
// nothing while the session runs, because the agent owns the terminal then.
func syncInBackground(a *app.App, b backend.Backend, cfg *config.Config) func() {
	keeper := workKeeper(b, cfg)
	if keeper == nil {
		return func() {}
	}

	host := a.SandboxHost()
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		ticker := time.NewTicker(syncEvery(cfg))
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				keeper.SyncWork(host, cfg)
			}
		}
	}()

	return func() {
		close(stop)
		type result struct {
			prefix string
			err    error
		}
		done := make(chan result, 1)
		go func() {
			wg.Wait()
			prefix, err := keeper.SyncWork(host, cfg)
			done <- result{prefix, err}
		}()

		var last result
		select {
		case last = <-done:
		case <-time.After(syncNotice):
			fmt.Fprintln(a.Err, ui.Err.Info.Render("Copying the sandbox's work out, which gives up after "+backend.SyncTimeout.String()+"…"))
			last = <-done
		}
		if last.err != nil {
			fmt.Fprintln(a.Err, ui.RenderError(last.err))
			return
		}
		if last.prefix != "" {
			reportSynced(a, last.prefix)
			reportPruned(a, backend.PruneSyncedWork(host, cfg, last.prefix))
			reportPending(a, cfg, last.prefix)
		}
	}
}

// warnCloneBehind says when the branch checked out here has commits the
// clone's lacks, and returns what to tell the agent about it. Nothing carries
// them over on its own, and an agent building on the old commits leaves two
// branches 'lid git pull' cannot fast-forward. agentTold says whether that text
// will reach an agent; when it will not, the user has to pass it on.
func warnCloneBehind(a *app.App, b backend.Backend, cfg *config.Config, agentTold bool) string {
	drifter, ok := b.(backend.Drifter)
	if !ok {
		return ""
	}
	d, ok := drifter.BranchDrift(a.SandboxHost(), cfg)
	if !ok || d.Behind == 0 {
		return ""
	}
	fmt.Fprintln(a.Err, ui.Err.Warn.Render(fmt.Sprintf("The clone's %s is %s behind yours", d.Branch, countOf(d.Behind, "commit"))))
	if d.Ahead > 0 {
		fmt.Fprintln(a.Err, ui.Err.Info.Render(fmt.Sprintf("  it also has %s you do not, so 'lid git pull' will refuse until the agent merges yours", countOf(d.Ahead, "commit"))))
	}
	next := fmt.Sprintf("  tell the agent: \"update your %s branch from /run/sandbox/source\"", d.Branch)
	if agentTold {
		next = "  lid told the agent, which should bring it up to date before it starts work"
		if d.Ahead > 0 {
			next = "  lid told the agent, which should ask you before it merges yours"
		}
	}
	fmt.Fprintln(a.Err, ui.Err.Info.Render(next))
	return cloneBehindPrompt(d)
}

const cloneBehindTitle = "# This clone is behind the user's repository"

func cloneBehindPrompt(d backend.Drift) string {
	text := fmt.Sprintf("%s\n\nWhen this session started, the user's %s branch had %s that yours lacks.", cloneBehindTitle, d.Branch, countOf(d.Behind, "commit"))
	branch := backend.ShellWord(d.Branch)
	if d.Ahead > 0 {
		return text + fmt.Sprintf(" Yours also has %s the user does not, so \"lid git pull\" refuses until you merge theirs. Tell the user, and ask the user before you merge. With that branch checked out and nothing uncommitted, run: git pull --no-rebase /run/sandbox/source %s", countOf(d.Ahead, "commit"), branch)
	}
	return text + fmt.Sprintf(" Bring it up to date before you start work, and say that you did. With that branch checked out, run: git pull --ff-only /run/sandbox/source %s\nIf you have uncommitted changes or are on another branch, tell the user and ask first. Do not stash or discard anything to do it.", branch)
}

// saveWorkBeforeReplace copies a clone sandbox's work out before the sandbox
// is replaced, and reports whether that worked. A sandbox that works in the
// project folder has nothing to lose, so it counts as saved.
func saveWorkBeforeReplace(a *app.App, b backend.Backend, cfg *config.Config) bool {
	keeper := workKeeper(b, cfg)
	if keeper == nil {
		return true
	}
	prefix, err := keeper.SyncWork(a.SandboxHost(), cfg)
	if err != nil {
		what, fix := err.Error(), ""
		var f *failure.Error
		if errors.As(err, &f) {
			what, fix = f.What, f.Fix
		}
		fmt.Fprintln(a.Err, ui.RenderWarning(
			"the work in the "+cfg.Name+" sandbox could not be copied out",
			"Replacing the sandbox deletes whatever in it is not already in this repository.\n\n"+what,
			fix,
		))
		return false
	}
	if prefix != "" {
		reportSynced(a, prefix)
	}
	return true
}

// confirmWorkLoss is saveWorkBeforeReplace that asks whether to go ahead when
// the work could not be saved.
func confirmWorkLoss(a *app.App, b backend.Backend, cfg *config.Config) bool {
	if saveWorkBeforeReplace(a, b, cfg) {
		return true
	}
	fmt.Fprint(a.Err, ui.Err.Info.Render("Replace it anyway? [y/N] "))
	answer, entered := readAnswer(a.In)
	if !entered {
		fmt.Fprintln(a.Err)
	}
	if isYes(answer) {
		return true
	}
	fmt.Fprintln(a.Err, ui.Err.Info.Render("Left the "+cfg.Name+" sandbox where it was"))
	return false
}
