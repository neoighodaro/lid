package backend

import (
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
