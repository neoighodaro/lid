package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/neoighodaro/lid/internal/app"
	"github.com/neoighodaro/lid/internal/backend"
	"github.com/neoighodaro/lid/internal/config"
	"github.com/neoighodaro/lid/internal/failure"
	"github.com/neoighodaro/lid/internal/hostos"
	"github.com/neoighodaro/lid/internal/template"
	"github.com/neoighodaro/lid/internal/ui"
	"github.com/spf13/cobra"
)

const kitIgnoreEntry = ".config/lid/.kit/"

func newInitCommand(a *app.App) *cobra.Command {
	var name string
	var runtimes []string

	cmd := &cobra.Command{
		Use:   "init [backend]",
		Short: "Create a starter lid config",
		Long:  "Create a starter lid config for a backend, defaulting to " + config.DefaultBackend + ".",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := takeBackendArg(a, args); err != nil {
				return err
			}
			return runInit(a, name, a.Backend, runtimes)
		},
	}
	cmd.Flags().StringVar(&name, "name", "", "sandbox name (defaults to the directory name)")
	cmd.Flags().StringSliceVar(&runtimes, "runtimes", nil, "runtimes to pin, like node@24,go@1.27 ("+config.BackendSbx+" only)")

	return cmd
}

func runInit(a *app.App, name, requested string, runtimes []string) error {
	if requested != "" {
		if err := config.ValidateBackend(requested); err != nil {
			return err
		}
		if requested == config.BackendNono && hostos.IsWindows() {
			return backend.NonoOnWindows()
		}
	}

	if existing, err := config.Discover(a.Cwd); err == nil {
		if declared := config.DeclaredBackend(existing); requested != "" && declared != requested {
			return failure.New("a %s config already exists, so lid init %s wrote nothing", declared, requested).
				At(existing).
				WithFix("run 'lid start %s' to use %s with this config, or delete it and run 'lid init %s' again", requested, requested, requested)
		}
		fmt.Fprintln(a.Out, ui.Info.Render("Config already exists at "+existing))
		return nil
	}

	chosen := requested
	if chosen == "" {
		chosen = config.DefaultBackend
	}
	if err := config.ValidateBackend(chosen); err != nil {
		return err
	}

	name, err := initName(a.Cwd, name)
	if err != nil {
		return err
	}

	pins, err := initRuntimes(chosen, runtimes)
	if err != nil {
		return err
	}

	body, err := config.Starter(config.StarterOptions{Name: name, Backend: chosen, Runtimes: pins})
	if err != nil {
		return err
	}

	configDir := filepath.Join(a.Cwd, ".config", "lid")
	if err := os.MkdirAll(filepath.Join(configDir, ".kit"), 0o755); err != nil {
		return failure.New("cannot create the config directory").At(configDir).WithFix("%v", err)
	}

	path := filepath.Join(configDir, "lid.yaml")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		return failure.New("cannot write the starter config").At(path).WithFix("%v", err)
	}

	if err := ensureGitignored(a.Cwd, kitIgnoreEntry, template.MemoryIgnore, "/"+config.LocalFile, ".config/lid/"+config.LocalFile); err != nil {
		return err
	}

	fmt.Fprintln(a.Out, ui.Success.Render("Created "+path))
	for _, line := range cloneSuggestion(chosen, path) {
		fmt.Fprintln(a.Out, ui.Info.Render(line))
	}
	fmt.Fprintln(a.Out, ui.Info.Render("Edit it, then run 'lid start' to create your sandbox."))
	return nil
}

func cloneSuggestion(backend, path string) []string {
	cost := "The cost: its edits don't show up live in your editor. Its work comes back as commits when you run 'lid git pull'."
	if backend == config.BackendNono {
		return []string{
			"nono always works in the project itself, so the agent can write to your copy of it.",
			"To keep it out, run 'lid start sbx' with 'clone: true' under backends.sbx in " + path + ".",
			cost,
		}
	}
	return []string{
		"Recommended: set 'clone: true' under backends.sbx in " + path + ".",
		"The agent then works on its own git clone and cannot write to your copy of the project.",
		cost,
	}
}

func initRuntimes(backend string, entries []string) ([]config.RuntimePin, error) {
	if len(entries) == 0 {
		return nil, nil
	}
	if backend != config.BackendSbx {
		return nil, failure.New("the %s backend installs no runtimes, so --runtimes has nothing to pin", backend).
			WithFix("drop the flag and add 'runtimes:' by hand to grant the host's toolchains, or run 'lid init %s'", config.BackendSbx)
	}
	return config.ParseRuntimePins(entries)
}

func initName(cwd, flag string) (string, error) {
	if flag != "" {
		if err := config.ValidateName(flag); err != nil {
			return "", err
		}
		return flag, nil
	}

	name := config.SanitizeName(filepath.Base(cwd))
	if name == "" {
		return "", failure.New("cannot derive a sandbox name from the directory %q", filepath.Base(cwd)).
			WithFix("pass --name")
	}
	return name, nil
}

func ensureGitignored(projectDir string, entries ...string) error {
	if _, err := os.Stat(filepath.Join(projectDir, ".git")); err != nil {
		return nil
	}

	path := filepath.Join(projectDir, ".gitignore")
	existing, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return failure.New("cannot read .gitignore").At(path).WithFix("%v", err)
	}

	content := string(existing)
	present := map[string]bool{}
	for _, line := range strings.Split(content, "\n") {
		present[strings.TrimSpace(line)] = true
	}
	var missing []string
	for _, entry := range entries {
		if !present[entry] {
			missing = append(missing, entry)
		}
	}
	if len(missing) == 0 {
		return nil
	}

	var b strings.Builder
	if content != "" {
		b.WriteString(content)
		if !strings.HasSuffix(content, "\n") {
			b.WriteString("\n")
		}
		b.WriteString("\n")
	}
	b.WriteString("# lid\n")
	for _, entry := range missing {
		b.WriteString(entry + "\n")
	}

	if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
		return failure.New("cannot update .gitignore").At(path).WithFix("%v", err)
	}
	return nil
}
