package backend

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/neoighodaro/lid/internal/config"
)

func cfgFor(t *testing.T, body string) *config.Config {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "lid.yaml"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(dir, "")
	if err != nil {
		t.Fatalf("Load: %v\nconfig:\n%s", err, body)
	}
	return cfg
}

func hasWarning(warnings []string, substring string) bool {
	for _, warning := range warnings {
		if strings.Contains(warning, substring) {
			return true
		}
	}
	return false
}

func render(t *testing.T, body string) string {
	t.Helper()
	out, err := Get(config.BackendNono).Render(cfgFor(t, body))
	if err != nil {
		t.Fatalf("Render: %v\nconfig:\n%s", err, body)
	}
	return out
}

// profileOf strips the generated header so the body can be asserted as JSON.
func profileOf(t *testing.T, body string) map[string]any {
	t.Helper()
	out := render(t, body)

	var lines []string
	for _, line := range strings.Split(out, "\n") {
		if !strings.HasPrefix(strings.TrimSpace(line), "//") {
			lines = append(lines, line)
		}
	}

	var profile map[string]any
	if err := json.Unmarshal([]byte(strings.Join(lines, "\n")), &profile); err != nil {
		t.Fatalf("profile body is not valid JSON: %v\n%s", err, out)
	}
	return profile
}

func groupsOf(t *testing.T, body string) []string {
	t.Helper()
	profile := profileOf(t, body)

	groups, ok := profile["groups"].(map[string]any)
	if !ok {
		t.Fatalf("profile has no groups object: %v", profile)
	}
	include, ok := groups["include"].([]any)
	if !ok {
		t.Fatalf("groups has no include array: %v", groups)
	}
	names := make([]string, 0, len(include))
	for _, g := range include {
		names = append(names, g.(string))
	}
	return names
}

func hasGroup(groups []string, want string) bool {
	for _, g := range groups {
		if g == want {
			return true
		}
	}
	return false
}
