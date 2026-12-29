package cli

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/neoighodaro/lid/internal/app"
	"github.com/neoighodaro/lid/internal/backend"
	"github.com/neoighodaro/lid/internal/config"
	"github.com/neoighodaro/lid/internal/ui"
)

// sharedFolders lists the host directories the agent can write to, and what
// would take them away from it. Whatever the agent leaves in one runs as the
// user, outside the sandbox, the next time they use Git there or run a script.
func sharedFolders(cfg *config.Config) (dirs []string, fix string) {
	if cfg.Backend == config.BackendNono {
		dirs = append([]string{cfg.ProjectDir}, cfg.Paths.Allow...)
		return dirs, "nono always works in the project itself; run on sbx with 'clone: true' under backends.sbx to keep the agent out of it"
	}

	var fixes []string
	if !cfg.Clone {
		dirs = append(dirs, cfg.ProjectDir)
		where := "in " + cfg.Ref()
		if cfg.Sectioned {
			where = "under backends.sbx in " + cfg.Ref()
		}
		fixes = append(fixes, "set 'clone: true' "+where+" so the agent works on its own copy and 'lid git pull' brings you its commits")
	}
	home, _ := os.UserHomeDir()
	writable := false
	for _, entry := range cfg.ExtraWorkspaces {
		w, err := config.ParseExtraWorkspace(entry)
		if err != nil || w.ReadOnly {
			continue
		}
		if info, err := os.Stat(w.HostPath(home)); err != nil || !info.IsDir() {
			continue
		}
		dirs = append(dirs, w.HostPath(home))
		writable = true
	}
	if writable {
		fixes = append(fixes, "drop ':rw' from extra_workspaces to mount those read-only")
	}
	return dirs, strings.Join(fixes, ", and ")
}

// confirmEntering shows, in one box, everything the user must know before
// lid puts them in the sandbox, and says whether to go ahead. It asks only
// about folders the agent can write to, only when somebody is there to answer,
// and only when they have not accepted these same folders for this project.
func confirmEntering(a *app.App, b backend.Backend, cfg *config.Config) bool {
	var warnings []ui.Warning

	dirs, fix := sharedFolders(cfg)
	if len(dirs) > 0 {
		title := "the agent can write to this folder on your machine"
		if len(dirs) > 1 {
			title = "the agent can write to these folders on your machine"
		}
		warnings = append(warnings, ui.Warning{
			Title: title,
			Body: "  " + strings.Join(dirs, "\n  ") + "\n\n" +
				"Anything it leaves there runs as you, outside the sandbox, the next time you use Git there, open it in an editor or run its scripts. In a repository that includes .git/config and .git/hooks. Review what changed before you do.",
			Fix: fix,
		})
	}
	if workKeeper(b, cfg) != nil {
		warnings = append(warnings, ui.Warning{
			Title: "the agent's work lives only in the " + cfg.Name + " sandbox",
			Body: "Removing the sandbox, with lid or with 'sbx rm', deletes whatever was not copied out. " +
				"During a session lid copies the agent's branches and uncommitted changes into refs/lid/" + cfg.Name + "/ every " + cfg.CloneSyncInterval().String() + ", and again when it ends.",
			Fix: "run 'lid git sync' before removing the sandbox yourself",
		})
	}
	if len(warnings) == 0 {
		return true
	}
	fmt.Fprintln(a.Err, ui.RenderWarnings(warnings...))

	if len(dirs) == 0 || !a.Interactive || sharingAccepted(cfg, dirs) {
		return true
	}

	fmt.Fprint(a.Err, ui.Err.Info.Render("Continue? [y/N] "))
	answer, entered := readAnswer(a.In)
	if !entered {
		fmt.Fprintln(a.Err)
	}
	if !isYes(answer) {
		fmt.Fprintln(a.Err, ui.Err.Info.Render("Stopped, and started nothing"))
		return false
	}
	if err := acceptSharing(cfg, dirs); err != nil {
		fmt.Fprintln(a.Err, ui.Err.Warn.Render("cannot remember that answer, so lid will ask again: "+err.Error()))
	}
	return true
}

// sharingPath is where the answer for one project is kept: in lid's cache
// dir, which no sandbox can write to, rather than in the project, where the
// agent could answer for the user.
func sharingPath(cfg *config.Config) (string, error) {
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(cfg.ProjectDir))
	return filepath.Join(cache, "lid", "shared", hex.EncodeToString(sum[:])+".json"), nil
}

func sharingAccepted(cfg *config.Config, dirs []string) bool {
	path, err := sharingPath(cfg)
	if err != nil {
		return false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	var accepted []string
	if err := json.Unmarshal(data, &accepted); err != nil {
		return false
	}
	return slices.Equal(accepted, dirs)
}

func acceptSharing(cfg *config.Config, dirs []string) error {
	path, err := sharingPath(cfg)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.Marshal(dirs)
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}
