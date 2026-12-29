package backend

import (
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
	var names []string
	for _, server := range cfg.MCPServers {
		name := server.RegisteredName(cfg.Name)
		if err := sbxServerOutsideProject(h, cfg, server); err != nil {
			return nil, err
		}
		if registered[name] {
			if out, err := h.output([]string{"sbx", "mcp", "rm", "--force", name}); err != nil {
				return nil, failure.New("cannot replace the MCP server %s registered with sbx: %s", name, firstLine(out)).
					WithFix("remove it yourself with 'sbx mcp rm %s', then run lid again", name)
			}
		}
		if out, err := h.output(sbxMCPAddArgv(cfg, server)); err != nil {
			return nil, failure.New("cannot register the MCP server %s with sbx: %s", name, firstLine(out)).
				WithFix("check the mcp_servers entry named %s in %s", server.Name, cfg.Ref())
		}
		names = append(names, name)
	}
	return names, nil
}

func sbxMCPAddArgv(cfg *config.Config, server config.MCPServer) []string {
	argv := []string{"sbx", "mcp", "add", server.RegisteredName(cfg.Name), "--command", server.Command}
	if args := server.ResolvedArgs(cfg.Name); len(args) > 0 {
		argv = append(argv, "--args="+strings.Join(args, ","))
	}
	return append(argv, "--dir", cfg.ProjectDir)
}

// sbxServerOutsideProject refuses a server whose program lives in the project.
// The user approved a command line, not a file's contents, and an agent that
// can write to the project could swap what the name runs after the approval.
func sbxServerOutsideProject(h Host, cfg *config.Config, server config.MCPServer) error {
	path := server.Command
	if !filepath.IsAbs(path) {
		found, err := h.lookPath(path)
		if err != nil {
			return failure.New("cannot find %s, the command of the MCP server %s", server.Command, server.Name).
				WithFix("install it, or give its full path in mcp_servers in %s", cfg.Ref())
		}
		path = found
	}
	if within(realPath(path), realPath(cfg.ProjectDir)) {
		return failure.New("the MCP server %s runs %s, which is inside the project", server.Name, path).
			WithFix("the agent may be able to change that file; install the program outside the project")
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
