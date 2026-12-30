package backend

import (
	"regexp"
	"sort"
	"strings"

	"github.com/neoighodaro/lid/internal/config"
)

// CredentialFinder is a backend that can say which credentials for a Git host
// the agent will be able to use. A token that can write lets the agent push,
// merge and tag in the user's name, past any approval step put in front of it.
// What comes back is a hint: lid sees names, not what a token may do, and a
// token under a name it does not know goes unseen.
type CredentialFinder interface {
	GitCredentials(h Host, cfg *config.Config) []string
}

var (
	gitHostName   = regexp.MustCompile(`(^|_)(GH|GITHUB|GL|GLAB|GITLAB|BITBUCKET|GITEA|FORGEJO)(_|$)`)
	gitSecretName = regexp.MustCompile(`(^|_)(TOKEN|PAT|KEY|PASSWORD|SECRET)(_|$)`)
)

// gitTokenEnv names the variables the config hands the agent that look like
// credentials for a Git host.
func gitTokenEnv(cfg *config.Config) []string {
	env, err := cfg.ResolvedEnv()
	if err != nil {
		return nil
	}
	var found []string
	for name, value := range env {
		upper := strings.ToUpper(name)
		if value == "" || !(upper == "CI_JOB_TOKEN" || gitHostName.MatchString(upper) && gitSecretName.MatchString(upper)) {
			continue
		}
		found = append(found, name+", from env or env_file in "+cfg.Ref())
	}
	sort.Strings(found)
	return found
}

func (nono) GitCredentials(_ Host, cfg *config.Config) []string {
	return gitTokenEnv(cfg)
}

// GitCredentials adds the GitHub secret sbx stores on the host. It never
// enters the sandbox, but the proxy signs the agent's requests to GitHub with
// it, which is the same thing to whoever receives the push. A sbx that cannot
// answer is taken to hold none.
func (sbx) GitCredentials(h Host, cfg *config.Config) []string {
	found := gitTokenEnv(cfg)
	for _, scope := range []struct {
		flag  []string
		where string
	}{
		{[]string{"--global"}, "the github secret sbx holds for every sandbox"},
		{[]string{"--sandbox", cfg.Name}, "the github secret sbx holds for the " + cfg.Name + " sandbox"},
	} {
		argv := append([]string{"sbx", "secret", "ls", "--service", "github", "--quiet"}, scope.flag...)
		out, err := h.output(argv)
		if err != nil {
			continue
		}
		for _, line := range strings.Split(out, "\n") {
			if strings.EqualFold(strings.TrimSpace(line), "github") {
				found = append(found, scope.where)
				break
			}
		}
	}
	return found
}
