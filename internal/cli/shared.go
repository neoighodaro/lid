package cli

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/neoighodaro/lid/internal/app"
	"github.com/neoighodaro/lid/internal/backend"
	"github.com/neoighodaro/lid/internal/config"
	"github.com/neoighodaro/lid/internal/failure"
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
	if !cfg.Clone.Enabled {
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
	if finder, ok := b.(backend.CredentialFinder); ok {
		if found := finder.GitCredentials(a.SandboxHost(), cfg); len(found) > 0 {
			warnings = append(warnings, ui.Warning{
				Title: "the agent may be able to push in your name",
				Body: "  " + strings.Join(found, "\n  ") + "\n\n" +
					"With a token that can write, the agent can push, merge and tag without asking you, whatever approval step sits in front of it. lid sees only the name, not what the token may do.",
				Fix: "remove it, or swap it for a read-only token; 'sbx secret rm' removes one sbx holds",
			})
		}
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

// answerPath is where one kind of answer for one project is kept: in lid's
// cache dir, which no sandbox can write to, rather than in the project, where
// the agent could answer for the user.
func answerPath(cfg *config.Config, kind string) (string, error) {
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(cfg.ProjectDir))
	return filepath.Join(cache, "lid", kind, hex.EncodeToString(sum[:])+".json"), nil
}

func answered(cfg *config.Config, kind string, items []string) bool {
	path, err := answerPath(cfg, kind)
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
	return slices.Equal(accepted, items)
}

func rememberAnswer(cfg *config.Config, kind string, items []string) error {
	path, err := answerPath(cfg, kind)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.Marshal(items)
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

func sharingAccepted(cfg *config.Config, dirs []string) bool {
	return answered(cfg, "shared", dirs)
}

func acceptSharing(cfg *config.Config, dirs []string) error {
	return rememberAnswer(cfg, "shared", dirs)
}

// hostServers lists the commands the config asks lid to register as MCP
// servers: once as the user reads them and once as the answer is kept. An
// argument that is not plain text is shown quoted, so where one ends and what
// it holds cannot be dressed up. The kept form is the exact argv, so two
// commands that read alike are never taken for the same one.
func hostServers(cfg *config.Config) (shown, keys []string) {
	if cfg.Backend != config.BackendSbx {
		return nil, nil
	}
	for _, server := range cfg.MCPServers {
		argv := append([]string{server.Command}, server.ResolvedArgs(cfg.Name, cfg.ProjectDir)...)
		parts := make([]string, len(argv))
		for i, arg := range argv {
			parts[i] = arg
			if !plainWord.MatchString(arg) {
				parts[i] = strconv.QuoteToASCII(arg)
			}
		}
		shown = append(shown, strings.Join(parts, " "))
		key, _ := json.Marshal(append([]string{server.Name}, argv...))
		keys = append(keys, string(key))
	}
	return shown, keys
}

var plainWord = regexp.MustCompile(`^[A-Za-z0-9_@%+=:,./{}~-]+$`)

// confirmHostServers refuses to register a command the user has not seen. An
// MCP server runs on their machine, outside the sandbox, and the config that
// names it sits in the project, where an agent sharing the folder can edit it.
// So the answer is asked of a person, once per set of commands, and kept where
// no sandbox can reach.
func confirmHostServers(a *app.App, cfg *config.Config) error {
	servers, keys := hostServers(cfg)
	if len(servers) == 0 || answered(cfg, "mcp", keys) {
		return nil
	}
	title := "lid is asked to run this command on your machine, outside the sandbox"
	if len(servers) > 1 {
		title = "lid is asked to run these commands on your machine, outside the sandbox"
	}
	fmt.Fprintln(a.Err, ui.RenderWarning(
		title,
		"  "+strings.Join(servers, "\n  ")+"\n\n"+
			"mcp_servers in "+cfg.Ref()+" registers each with sbx as an MCP server the agent can call. It runs as you, with everything you can reach.",
		"answer no if you did not add them, and remove mcp_servers from "+cfg.Ref(),
	))
	if !a.Interactive {
		return failure.New("nobody has approved the commands in mcp_servers").
			WithFix("run 'lid start' in a terminal once and answer the question")
	}
	fmt.Fprint(a.Err, ui.Err.Info.Render("Register them? [y/N] "))
	answer, entered := readAnswer(a.In)
	if !entered {
		fmt.Fprintln(a.Err)
	}
	if !isYes(answer) {
		return failure.New("the commands in mcp_servers were not approved").
			WithFix("remove mcp_servers from %s, or run lid again and answer yes", cfg.Ref())
	}
	if err := rememberAnswer(cfg, "mcp", keys); err != nil {
		fmt.Fprintln(a.Err, ui.Err.Warn.Render("cannot remember that answer, so lid will ask again: "+err.Error()))
	}
	return nil
}
