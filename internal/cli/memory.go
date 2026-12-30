package cli

import (
	"fmt"

	"github.com/neoighodaro/lid/internal/app"
	"github.com/neoighodaro/lid/internal/backend"
	"github.com/neoighodaro/lid/internal/config"
	"github.com/neoighodaro/lid/internal/ui"
)

// unretainedMemory lists the agent's memory files a replaced sandbox would take
// with it. Not being able to look is a warning, not a reason to stop: the user
// asked for the rebuild.
func unretainedMemory(a *app.App, b backend.Backend, cfg *config.Config) []string {
	keeper, ok := b.(backend.MemoryKeeper)
	if !ok {
		return nil
	}
	files, err := keeper.UnretainedMemory(a.SandboxHost(), cfg)
	if err != nil {
		fmt.Fprintln(a.Err, ui.Err.Warn.Render(err.Error()))
		return nil
	}
	return files
}

// warnUnretainedMemory says what replacing the sandbox deletes and how to keep
// it. Retaining writes into the project. A sandbox that shares the folder has
// saved it by then; one that holds its own copy has not until lid copies the
// clone's work out, so the two are told different things. It is what the
// sandbox being replaced does that counts, not what the config asks of the
// next one.
func warnUnretainedMemory(a *app.App, b backend.Backend, cfg *config.Config, files []string) {
	noun := "files"
	if len(files) == 1 {
		noun = "file"
	}
	fmt.Fprintln(a.Err, ui.Err.Warn.Render(fmt.Sprintf("The %s sandbox holds %d agent memory %s that are not retained, and replacing it deletes them", cfg.Name, len(files), noun)))
	if keeper, ok := b.(backend.MemoryKeeper); ok && keeper.HoldsProject(a.SandboxHost(), cfg) {
		fmt.Fprintln(a.Err, ui.Err.Info.Render("  run /lid:memory-retain in the sandbox, and lid copies them out with the rest of the clone's work"))
		return
	}
	fmt.Fprintln(a.Err, ui.Err.Info.Render("  run /lid:memory-retain in the sandbox to keep them in .config/lid/memory/"))
}

// confirmMemoryLoss asks before a rebuild deletes memory nobody retained, and
// says whether to go ahead. With nothing at risk it does not ask.
func confirmMemoryLoss(a *app.App, b backend.Backend, cfg *config.Config) bool {
	files := unretainedMemory(a, b, cfg)
	if len(files) == 0 {
		return true
	}
	warnUnretainedMemory(a, b, cfg, files)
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
