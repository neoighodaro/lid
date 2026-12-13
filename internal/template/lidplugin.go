package template

import (
	"embed"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/neoighodaro/lid/internal/config"
	"github.com/neoighodaro/lid/internal/failure"
)

//go:embed all:lidplugin
var lidPluginFS embed.FS

//go:embed lid-memory.sh
var memoryScript string

const (
	lidPluginDir     = "lid-plugin"
	memoryScriptFile = "lid-memory.sh"
	LidPluginRoot    = "/opt/lid/plugin"
	MemoryScriptPath = "/usr/local/bin/lid-memory"
	LidPlugin        = "lid@lid"
	MemoryIgnore     = ".config/lid/memory/"
)

// writeLidPlugin puts lid's own plugin and the lid-memory helper it calls into
// the build directory. A config for another agent gets neither, and loses any
// copy an earlier build left behind.
func writeLidPlugin(cfg *config.Config, kitDir string) error {
	root := filepath.Join(kitDir, lidPluginDir)
	script := filepath.Join(kitDir, memoryScriptFile)
	if err := os.RemoveAll(root); err != nil {
		return failure.New("cannot clear lid's plugin from the build directory").At(root).WithFix("%v", err)
	}
	if !config.IsClaudeAgent(cfg.Agent) {
		_ = os.Remove(script)
		return nil
	}

	sub, err := fs.Sub(lidPluginFS, "lidplugin")
	if err != nil {
		return failure.New("cannot read lid's plugin: %v", err).WithFix("this is a bug in lid, not a problem with your config")
	}
	err = fs.WalkDir(sub, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		target := filepath.Join(root, filepath.FromSlash(path))
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		body, err := fs.ReadFile(sub, path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, body, 0o644)
	})
	if err != nil {
		return failure.New("cannot write lid's plugin").At(root).WithFix("%v", err)
	}

	if err := os.WriteFile(script, []byte(memoryScript), 0o755); err != nil {
		return failure.New("cannot write the lid-memory helper").At(script).WithFix("%v", err)
	}
	return nil
}
