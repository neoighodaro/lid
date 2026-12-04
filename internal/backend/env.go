package backend

import "github.com/neoighodaro/lid/internal/config"

const (
	sandboxFlagVar    = "IS_SANDBOX"
	sandboxBackendVar = "LID_BACKEND"
)

func sandboxEnv(cfg *config.Config, backend string) map[string]string {
	env := map[string]string{
		sandboxFlagVar:    "1",
		sandboxBackendVar: backend,
	}
	for name, value := range handoffEnv(cfg) {
		env[name] = value
	}
	return env
}
