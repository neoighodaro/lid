package cli

import (
	"fmt"
	"slices"
	"strings"

	"github.com/neoighodaro/lid/internal/app"
	"github.com/neoighodaro/lid/internal/backend"
	"github.com/neoighodaro/lid/internal/failure"
	"github.com/neoighodaro/lid/internal/ui"
	"github.com/spf13/cobra"
)

func newPruneCommand(a *app.App) *cobra.Command {
	var full, dryRun, force bool

	cmd := &cobra.Command{
		Use:   "prune",
		Short: "Remove what sbx sandboxes left behind on this machine",
		Long: "Remove what sbx sandboxes left behind on this machine, for every project.\n\n" +
			"This takes image tarballs, Docker's copies of the images lid built, and the\n" +
			"sbx images and MCP servers of sandboxes that are gone. It lists them and asks\n" +
			"first.\n\n" +
			"--full also removes the stopped sandboxes lid made. Their agent sessions,\n" +
			"unretained memory and unsynced clone work go with them.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			h := a.SandboxHost()
			plan, err := backend.PlanPrune(h, full)
			if err != nil {
				return err
			}
			printPruneNotes(a, plan)
			if len(plan.Items) == 0 {
				fmt.Fprintln(a.Err, ui.Err.Info.Render("nothing to prune"))
				return nil
			}
			printPruneItems(a, plan.Items)
			if slices.ContainsFunc(plan.Items, func(item backend.PruneItem) bool { return item.Kind == backend.PruneSandbox }) {
				fmt.Fprintln(a.Err, ui.Err.Warn.Render("Removing a stopped sandbox destroys its agent sessions, unretained memory and unsynced clone work"))
			}
			if dryRun {
				return nil
			}
			if !force {
				if !a.Interactive {
					return failure.New("there is nobody here to confirm this").
						WithFix("run it in a terminal, or add --force to remove these without asking")
				}
				if !confirmPrune(a) {
					fmt.Fprintln(a.Err, ui.Err.Info.Render("Removed nothing"))
					return nil
				}
			}

			failed := backend.RunPrune(h, plan, func(item backend.PruneItem, err error) {
				if err != nil {
					fmt.Fprintln(a.Err, ui.Err.Warn.Render(fmt.Sprintf("kept %s %s: %v", item.Kind, item.Ref, err)))
				}
			})
			if failed > 0 {
				return failure.New("could not remove %d of %d items", failed, len(plan.Items)).
					WithFix("the lines above say why")
			}
			noun := "items"
			if len(plan.Items) == 1 {
				noun = "item"
			}
			fmt.Fprintln(a.Out, ui.Success.Render(fmt.Sprintf("Removed %d %s", len(plan.Items), noun)))
			return nil
		},
	}

	cmd.Flags().BoolVar(&full, "full", false, "also remove the stopped sandboxes lid made, and what is in them")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "list what would be removed, and remove nothing")
	cmd.Flags().BoolVarP(&force, "force", "f", false, "remove without asking first")
	return cmd
}

func printPruneNotes(a *app.App, plan backend.PrunePlan) {
	for _, warning := range plan.Warnings {
		fmt.Fprintln(a.Err, ui.Err.Warn.Render(warning))
	}
	if len(plan.Busy) > 0 {
		fmt.Fprintln(a.Err, ui.Err.Info.Render(fmt.Sprintf("skipping %s: 'lid start' built or may be building there within the last hour", strings.Join(plan.Busy, ", "))))
	}
	for _, name := range plan.Unchecked {
		fmt.Fprintln(a.Err, ui.Err.Info.Render(fmt.Sprintf("leaving the stopped %s sandbox: without the full list of images, lid cannot tell whether lid made it", name)))
	}
	for _, name := range plan.Unproven {
		fmt.Fprintln(a.Err, ui.Err.Info.Render(fmt.Sprintf("leaving the stopped %s sandbox: nothing shows lid made it; remove it with 'sbx rm %s'", name, name)))
	}
}

func printPruneItems(a *app.App, items []backend.PruneItem) {
	rows := make([][2]string, 0, len(items))
	for _, item := range items {
		ref := item.Ref
		if item.Kind == backend.PruneTar {
			ref += fmt.Sprintf(" (%.1f MB)", float64(item.Size)/1e6)
		}
		if item.Sandbox == "" {
			ref += " (untagged)"
		}
		if item.NameOnly {
			ref += " (matched by name)"
		}
		rows = append(rows, [2]string{string(item.Kind), ref})
	}
	printRows(a.Out, rows)
}

func confirmPrune(a *app.App) bool {
	fmt.Fprint(a.Err, ui.Err.Info.Render("Remove these? [y/N] "))
	answer, entered := readAnswer(a.In)
	if !entered {
		fmt.Fprintln(a.Err)
	}
	return isYes(answer)
}
