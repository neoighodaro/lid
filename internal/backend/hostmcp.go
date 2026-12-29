package backend

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/neoighodaro/lid/internal/config"
	"github.com/neoighodaro/lid/internal/failure"
)

// sbxRegisterServers registers the config's own MCP servers with sbx under
// names that belong to this sandbox, and returns those names. A server already
// registered under one is replaced, so an edited command takes effect on the
// next rebuild.
func sbxRegisterServers(h Host, cfg *config.Config, registered map[string]bool) ([]string, error) {
	if len(cfg.MCPServers) == 0 {
		return nil, nil
	}
	dir, err := sbxServerDir(cfg)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, server := range cfg.MCPServers {
		name := server.RegisteredName(cfg.Name)
		program, err := sbxServerProgram(h, cfg, server)
		if err != nil {
			return nil, err
		}
		args := server.ResolvedArgs(cfg.Name, cfg.ProjectDir)
		if err := sbxServerArgsSafe(cfg, server, args); err != nil {
			return nil, err
		}
		if registered[name] {
			if out, err := h.output([]string{"sbx", "mcp", "rm", "--force", name}); err != nil {
				return nil, failure.New("cannot replace the MCP server %s registered with sbx: %s", name, firstLine(out)).
					WithFix("remove it yourself with 'sbx mcp rm %s', then run lid again", name)
			}
		}
		argv := []string{"sbx", "mcp", "add", name, "--command", program}
		if len(args) > 0 {
			argv = append(argv, "--args="+strings.Join(args, ","))
		}
		if out, err := h.output(append(argv, "--dir", dir)); err != nil {
			return nil, failure.New("cannot register the MCP server %s with sbx: %s", name, firstLine(out)).
				WithFix("check the mcp_servers entry named %s in %s", server.Name, cfg.Ref())
		}
		names = append(names, name)
	}
	return names, nil
}

// sbxAgentWritable lists the host folders the agent in this sandbox can write
// to. Nothing a host MCP server runs or starts in may come from one: the user
// approved a command line, and the agent could change what it means afterwards.
func sbxAgentWritable(cfg *config.Config) []string {
	var dirs []string
	if !cfg.Clone.Enabled {
		dirs = append(dirs, cfg.ProjectDir)
	}
	home, _ := os.UserHomeDir()
	for _, entry := range cfg.ExtraWorkspaces {
		if w, err := config.ParseExtraWorkspace(entry); err == nil && !w.ReadOnly {
			dirs = append(dirs, w.HostPath(home))
		}
	}
	return dirs
}

func agentWritable(cfg *config.Config, path string) bool {
	abs, err := filepath.Abs(path)
	if err != nil {
		return true
	}
	for _, dir := range sbxAgentWritable(cfg) {
		if within(abs, dir) || within(realPath(abs), realPath(dir)) {
			return true
		}
	}
	return false
}

// sbxServerDir is where a server starts. A clone's project is out of the
// agent's reach, so the server starts there. A shared project is not: a
// program that looks beside itself for modules or config would load what the
// agent left, so it starts in a folder of lid's own and is told the project's
// path only if its arguments ask for it.
func sbxServerDir(cfg *config.Config) (string, error) {
	if !agentWritable(cfg, cfg.ProjectDir) {
		return cfg.ProjectDir, nil
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", failure.New("cannot find a folder to start MCP servers in: %v", err)
	}
	dir := filepath.Join(cache, "lid", "mcp-cwd")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", failure.New("cannot create %s to start MCP servers in: %v", dir, err)
	}
	return dir, nil
}

// sbxServerProgram returns the full path of the server's program, which is
// what gets registered: a bare name would be looked up again at launch. It
// refuses one the agent can write to, whether the file itself is there or a
// link that leads out of there today.
func sbxServerProgram(h Host, cfg *config.Config, server config.MCPServer) (string, error) {
	path := server.Command
	if !filepath.IsAbs(path) {
		found, err := h.lookPath(path)
		if err != nil {
			return "", failure.New("cannot find %s, the command of the MCP server %s", server.Command, server.Name).
				WithFix("install it, or give its full path in mcp_servers in %s", cfg.Ref())
		}
		path = found
	}
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	if agentWritable(cfg, path) || within(path, cfg.ProjectDir) || within(realPath(path), realPath(cfg.ProjectDir)) {
		return "", failure.New("the MCP server %s runs %s, which is in a folder the agent works in", server.Name, path).
			WithFix("the agent may be able to change that file; install the program somewhere else")
	}
	return path, nil
}

// sbxServerArgsSafe refuses an argument that names something in a folder the
// agent can write to, bare or as the value of --flag=value: a script or config
// file handed to the program is as good as the program. The project folder
// itself may be named, since telling a server where the project is hands it
// nothing to run.
func sbxServerArgsSafe(cfg *config.Config, server config.MCPServer, args []string) error {
	for _, arg := range args {
		if strings.Contains(arg, ",") {
			return failure.New("the MCP server %s gets an argument holding a comma: %s", server.Name, arg).
				WithFix("sbx reads arguments as a comma-separated list; a project path with a comma cannot be passed")
		}
		values := []string{arg}
		if _, value, ok := strings.Cut(arg, "="); ok {
			values = append(values, value)
		}
		for _, value := range values {
			if !filepath.IsAbs(value) || filepath.Clean(value) == filepath.Clean(cfg.ProjectDir) {
				continue
			}
			if agentWritable(cfg, value) {
				return failure.New("the MCP server %s is handed %s, which is in a folder the agent can write to", server.Name, value).
					WithFix("the agent could change that file after you approved the command; keep it outside, or use 'clone' so the agent cannot write to the project")
			}
		}
	}
	return nil
}

func realPath(path string) string {
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	if real, err := filepath.EvalSymlinks(path); err == nil {
		return real
	}
	return path
}

func within(path, dir string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
