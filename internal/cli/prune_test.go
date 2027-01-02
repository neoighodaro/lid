package cli

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/neoighodaro/lid/internal/app"
	"github.com/neoighodaro/lid/internal/backend"
	"github.com/neoighodaro/lid/internal/failure"
)

type pruneMachine struct {
	sandboxes string
	images    string
	dangling  string
	// fail is the start of a command that fails.
	fail  string
	calls []string
}

func stoppedMachine() *pruneMachine {
	return &pruneMachine{
		sandboxes: `[{"name": "api", "status": "stopped"}, {"name": "mine", "status": "stopped"}]`,
		images:    "api-sandbox\tlatest\tsha256:1\n",
	}
}

func (m *pruneMachine) output(argv []string) ([]byte, error) {
	line := strings.Join(argv, " ")
	m.calls = append(m.calls, line)
	switch {
	case m.fail != "" && strings.HasPrefix(line, m.fail):
		return []byte("it is stuck\n"), errors.New("exit status 1")
	case line == "sbx ls --json":
		return []byte(m.sandboxes), nil
	case line == "sbx template ls --json":
		return []byte("[]"), nil
	case strings.Contains(line, "dangling=true"):
		return []byte(m.dangling), nil
	case strings.HasPrefix(line, "docker image ls") && !strings.Contains(line, "--filter"):
		return []byte(m.images), nil
	}
	return nil, nil
}

func (m *pruneMachine) removed() bool {
	for _, call := range m.calls {
		if strings.Contains(call, " rm ") {
			return true
		}
	}
	return false
}

// emptyTemp keeps a test away from tarballs on the machine it runs on.
func emptyTemp(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, name := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(name, dir)
	}
	return dir
}

func runPrune(t *testing.T, m *pruneMachine, answer string, interactive bool, args ...string) (result, error) {
	t.Helper()
	var out, errBuf bytes.Buffer
	a := &app.App{
		In:          strings.NewReader(answer),
		Out:         &out,
		Err:         &errBuf,
		Interactive: interactive,
		Cwd:         t.TempDir(),
		Host: backend.Host{
			LookPath: func(name string) (string, error) { return "/usr/local/bin/" + name, nil },
			Output:   m.output,
		},
	}
	root := NewRootCommand(a)
	root.SetArgs(append([]string{"prune"}, args...))
	err := root.Execute()
	return result{out: out.String(), err: errBuf.String()}, err
}

func TestPruneDryRunRemovesNothing(t *testing.T) {
	emptyTemp(t)
	m := stoppedMachine()
	res, err := runPrune(t, m, "", false, "--full", "--dry-run")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"sandbox", "Docker image", "api-sandbox:latest", "(matched by name)"} {
		if !strings.Contains(res.out, want) {
			t.Errorf("stdout is missing %q:\n%s", want, res.out)
		}
	}
	if !strings.Contains(res.err, "sbx rm mine") {
		t.Errorf("stderr does not say how to remove mine:\n%s", res.err)
	}
	if m.removed() {
		t.Errorf("a dry run removed something: %q", m.calls)
	}
}

func TestPruneListsTarballsWithTheirSize(t *testing.T) {
	dir := emptyTemp(t)
	tar := filepath.Join(dir, "api-sandbox.tar")
	write(t, dir, "api-sandbox.tar", strings.Repeat("x", 2_500_000))
	then := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(tar, then, then); err != nil {
		t.Fatal(err)
	}
	res, err := runPrune(t, stoppedMachine(), "", true, "--force")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.out, tar) || !strings.Contains(res.out, "2.5 MB") {
		t.Errorf("stdout = %s", res.out)
	}
	if _, err := os.Stat(tar); err == nil {
		t.Error("the tarball is still there")
	}
}

func TestPruneAsksFirst(t *testing.T) {
	emptyTemp(t)
	for answer, want := range map[string]bool{"y\n": true, "yes\n": true, "n\n": false, "": false} {
		t.Run(strings.TrimSpace(answer), func(t *testing.T) {
			m := stoppedMachine()
			res, err := runPrune(t, m, answer, true)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(res.err, "Remove these? [y/N]") {
				t.Errorf("never asked:\n%s", res.err)
			}
			if m.removed() != want {
				t.Errorf("removed = %v, want %v", m.removed(), want)
			}
			if !want && !strings.Contains(res.err, "Removed nothing") {
				t.Errorf("stderr = %s", res.err)
			}
		})
	}
}

func TestPruneForceDoesNotAsk(t *testing.T) {
	emptyTemp(t)
	m := stoppedMachine()
	res, err := runPrune(t, m, "", false, "-f", "--full")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(res.err, "[y/N]") || !m.removed() {
		t.Errorf("removed = %v, stderr:\n%s", m.removed(), res.err)
	}
	if !strings.Contains(res.err, "unsynced clone work") {
		t.Errorf("--force dropped the warning:\n%s", res.err)
	}
}

func TestPruneWithoutATerminalRemovesNothing(t *testing.T) {
	emptyTemp(t)
	m := stoppedMachine()
	_, err := runPrune(t, m, "y\n", false)
	var f *failure.Error
	if !errors.As(err, &f) || !strings.Contains(f.Fix, "--force") {
		t.Errorf("error = %v, want one that names --force", err)
	}
	if m.removed() {
		t.Errorf("removed something: %q", m.calls)
	}
}

func TestPruneFullWarnsAboutLostWork(t *testing.T) {
	emptyTemp(t)
	for _, full := range []bool{true, false} {
		args := []string{}
		if full {
			args = append(args, "--full")
		}
		res, err := runPrune(t, stoppedMachine(), "n\n", true, args...)
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(res.err, "unsynced clone work"); got != full {
			t.Errorf("full = %v, warned = %v:\n%s", full, got, res.err)
		}
	}
}

func TestPruneWithNothingToDo(t *testing.T) {
	emptyTemp(t)
	res, err := runPrune(t, &pruneMachine{sandboxes: "[]"}, "", false)
	if err != nil || !strings.Contains(res.err, "nothing to prune") {
		t.Errorf("err = %v, stderr = %s", err, res.err)
	}
}

func TestPruneReportsWhatFailed(t *testing.T) {
	emptyTemp(t)
	m := stoppedMachine()
	m.fail = "docker image rm"
	res, err := runPrune(t, m, "", false, "--force")
	if err == nil || !strings.Contains(err.Error(), "1 of 1") {
		t.Errorf("error = %v, want it to count the failures", err)
	}
	if !strings.Contains(res.err, "api-sandbox:latest") || !strings.Contains(res.err, "it is stuck") {
		t.Errorf("stderr does not say what failed and why:\n%s", res.err)
	}
}

func TestPruneWorksWithoutAConfig(t *testing.T) {
	emptyTemp(t)
	m := stoppedMachine()
	if _, err := runPrune(t, m, "", false, "--force"); err != nil {
		t.Errorf("prune in a folder with no lid.yaml: %v", err)
	}
	if !m.removed() {
		t.Error("removed nothing")
	}
}

func TestPruneMarksUntaggedImagesInTheList(t *testing.T) {
	emptyTemp(t)
	res, err := runPrune(t, &pruneMachine{sandboxes: "[]", dangling: "sha256:abc\n"}, "", false, "--dry-run")
	if err != nil || !strings.Contains(res.out, "sha256:abc (untagged)") {
		t.Errorf("err = %v, stdout = %s", err, res.out)
	}
}

func TestPruneDoesNotSuggestRemovingASandboxItCouldNotCheck(t *testing.T) {
	emptyTemp(t)
	m := stoppedMachine()
	m.fail = "docker image ls"
	res, err := runPrune(t, m, "", false, "--full", "--dry-run")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(res.err, "sbx rm") || !strings.Contains(res.err, "cannot tell whether lid made it") {
		t.Errorf("stderr = %s", res.err)
	}
}

func TestPruneCountsOneItemAsOne(t *testing.T) {
	emptyTemp(t)
	res, err := runPrune(t, stoppedMachine(), "", false, "--force")
	if err != nil || !strings.Contains(res.out, "Removed 1 item\n") {
		t.Errorf("err = %v, stdout = %q", err, res.out)
	}
}
