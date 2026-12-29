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
		Use:   "pull",
		Short: "Move this branch forward to the commits the agent made in a clone sandbox",
		Long: "Move this branch forward to the commits the agent made in a clone sandbox.\n\n" +
			"This copies the sandbox's work out first, as 'lid git sync' does, then lists the\n" +
			"commits the branch you are on does not have, names any changed file that runs\n" +
			"on its own or configures a tool, and asks before fast-forwarding. It never\n" +
			"merges: a branch with commits of its own is left for you.\n\n" +
			"--uncommitted also brings what the agent has not committed, as unstaged\n" +
			"changes. When the sandbox is gone, the last copy lid kept is used.",
		Args: cobra.NoArgs,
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

			pending, err := backend.PendingWork(host, cfg, prefix)
			if err != nil {
				return err
			}
			take := len(pending.Uncommitted) > 0 && uncommitted
			if len(pending.Commits) == 0 && !take {
				fmt.Fprintln(a.Err, ui.Err.Info.Render(pending.Branch+" already has every commit the agent made"))
				if len(pending.Uncommitted) > 0 {
					fmt.Fprintln(a.Err, ui.Err.Info.Render(fmt.Sprintf("  the agent has %s it has not committed; 'lid git pull --uncommitted' brings them over", countOf(len(pending.Uncommitted), "file"))))
				}
				return nil
			}

			describePending(a, pending, take)
			if !yes {
				fmt.Fprint(a.Err, ui.Err.Info.Render("Bring this into "+pending.Branch+"? [y/N] "))
				answer, entered := readAnswer(a.In)
				if !entered {
					fmt.Fprintln(a.Err)
				}
				if !isYes(answer) {
					fmt.Fprintln(a.Err, ui.Err.Info.Render("Left "+pending.Branch+" where it was"))
					return nil
				}
			}

			if err := backend.PullWork(host, cfg, pending, uncommitted); err != nil {
				return err
			}
			if n := len(pending.Commits); n > 0 {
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
	if n := len(p.Commits); n > 0 {
		fmt.Fprintln(a.Err, ui.Err.Strong.Render(fmt.Sprintf("%s the agent made that %s does not have:", countOf(n, "commit"), p.Branch)))
		for i, line := range p.Commits {
			if i == pendingShown {
				fmt.Fprintln(a.Err, ui.Err.Info.Render(fmt.Sprintf("  and %d more; 'git log %s..%s' lists them all", n-pendingShown, p.Branch, p.Ref)))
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
	return "git diff " + p.Branch + " " + against
}

// reportPending says, after a copy, that the agent has work the branch checked
// out here lacks. It is a hint, so anything that stops it from telling is
// passed over in silence.
func reportPending(a *app.App, cfg *config.Config, prefix string) {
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

const clonePromptText = `# You are working in a clone

This project directory is a private git clone on the sandbox's own disk, not the user's copy of the project. The user cannot see your files as you edit them. Only git carries your work to them.

- To hand work over, commit it on a branch, then tell the user to run "lid git pull" on their machine. It shows them your commits and moves their branch forward. Do not say work is delivered until it is committed.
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
