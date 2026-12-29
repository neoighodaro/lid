package cli

import (
	"fmt"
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

func newSyncCommand(a *app.App) *cobra.Command {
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
			cfg, err := a.Config()
			if err != nil {
				return err
			}
			b, err := resolveBackend(a, cfg)
			if err != nil {
				return err
			}
			keeper := workKeeper(b, cfg)
			if keeper == nil {
				return failure.New("%s works in this folder, so there is nothing to copy out", cfg.Name).
					WithFix("only a sandbox with 'clone: true' keeps its own copy of the project")
			}
			prefix, err := keeper.SyncWork(a.SandboxHost(), cfg)
			if err != nil {
				return err
			}
			if prefix == "" {
				return failure.New("there is no %s sandbox to copy from", cfg.Name).
					WithFix("run 'lid start' to create it")
			}
			reportSynced(a, prefix)
			reportPruned(a, backend.PruneSyncedWork(a.SandboxHost(), cfg, prefix))
			return nil
		},
	}
}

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
		fmt.Fprintln(a.Err, ui.RenderError(err))
		fmt.Fprintln(a.Err, ui.Err.Warn.Render("Replacing the "+cfg.Name+" sandbox deletes whatever work in it was not copied out"))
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
