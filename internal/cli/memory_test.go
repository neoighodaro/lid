package cli

import (
	"strings"
	"testing"
)

func memoryHost(t *testing.T, stdin string) (string, *sbxStartHost) {
	t.Helper()
	dir, h := restartHost(t, stdin)
	h.memory = "MEMORY.md\nuser_role.md\n"
	return dir, h
}

func TestStartRebuildAsksBeforeDeletingUnretainedMemory(t *testing.T) {
	dir, h := memoryHost(t, "n\n")

	res := runSbxStart(t, dir, h, "start", "--rebuild")

	if h.ran("sbx rm") {
		t.Errorf("declining destroyed the sandbox and its memory anyway: %v", h.probes)
	}
	for _, want := range []string{"2 agent memory files", "/lid:memory-retain", "Replace it anyway? [y/N]", "Left the api sandbox where it was"} {
		if !strings.Contains(res.err, want) {
			t.Errorf("stderr is missing %q:\n%s", want, res.err)
		}
	}
}

func TestStartRebuildGoesAheadWhenTheUserAcceptsLosingMemory(t *testing.T) {
	dir, h := memoryHost(t, "y\n")

	runSbxStart(t, dir, h, "start", "--rebuild")

	if !h.ran("sbx rm") {
		t.Errorf("a confirmed rebuild left the sandbox standing: %v", h.probes)
	}
}

func TestStartRebuildDoesNotAskWhenAllMemoryIsRetained(t *testing.T) {
	dir, h := restartHost(t, "")

	res := runSbxStart(t, dir, h, "start", "--rebuild")

	if strings.Contains(res.err, "Replace it anyway?") {
		t.Errorf("asked with nothing at risk:\n%s", res.err)
	}
	if !h.ran("sbx rm") {
		t.Errorf("the rebuild did not happen: %v", h.probes)
	}
}

func TestShellRebuildAsksBeforeDeletingUnretainedMemory(t *testing.T) {
	dir, h := memoryHost(t, "")

	runSbxStart(t, dir, h, "shell", "--rebuild")

	if h.ran("sbx rm") {
		t.Errorf("a rebuild nobody answered destroyed unretained memory: %v", h.probes)
	}
}

func TestRestartWarnsAboutMemoryInItsOneQuestion(t *testing.T) {
	dir, h := memoryHost(t, "n\n")

	res := runSbxStart(t, dir, h, "restart")

	if !strings.Contains(res.err, "/lid:memory-retain") {
		t.Errorf("nothing says the memory goes with the sandbox:\n%s", res.err)
	}
	if n := strings.Count(res.err, "[y/N]"); n != 1 {
		t.Errorf("asked %d times, want one question:\n%s", n, res.err)
	}
}

func TestRestartForceStillSaysWhichMemoryIsLost(t *testing.T) {
	dir, h := memoryHost(t, "")

	res := runSbxStart(t, dir, h, "restart", "--force")

	if !h.ran("sbx rm") {
		t.Errorf("--force did not replace the sandbox: %v", h.probes)
	}
	if !strings.Contains(res.err, "2 agent memory files") {
		t.Errorf("--force deleted memory without a word:\n%s", res.err)
	}
}

func TestACloneIsToldItsRetainedMemoryLeavesWithItsWork(t *testing.T) {
	dir, h := memoryHost(t, "n\n")
	h.holdsProject = true
	write(t, dir, "lid.yaml", "name: api\nclone: true\n")

	res := runSbxStart(t, dir, h, "start", "--rebuild")

	if !strings.Contains(res.err, "/lid:memory-retain") || !strings.Contains(res.err, "copies them out") {
		t.Errorf("a clone is not told how its memory gets out:\n%s", res.err)
	}
}

func TestASharedSandboxBecomingACloneCanStillRetainItsMemory(t *testing.T) {
	dir, h := memoryHost(t, "n\n")
	write(t, dir, "lid.yaml", "name: api\nclone: true\n")

	res := runSbxStart(t, dir, h, "start", "--rebuild")

	if !strings.Contains(res.err, ".config/lid/memory/") || strings.Contains(res.err, "copies them out") {
		t.Errorf("the sandbox being replaced still shares the folder, so retaining lands in the project:\n%s", res.err)
	}
}

func TestInitIgnoresRetainedMemory(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, ".git/HEAD", "ref: refs/heads/main\n")

	if _, err := run(t, dir, "init"); err != nil {
		t.Fatalf("init: %v", err)
	}

	body := read(t, dir+"/.gitignore")
	if strings.Count(body, "# lid") != 1 || !strings.Contains(body, ".config/lid/memory/") {
		t.Errorf(".gitignore should hold both lid entries under one header:\n%s", body)
	}
}
