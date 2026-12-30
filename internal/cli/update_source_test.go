package cli

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/neoighodaro/lid/internal/app"
	"github.com/neoighodaro/lid/internal/update"
)

func fakeRelease(t *testing.T, tag string, binary []byte) *httptest.Server {
	t.Helper()
	asset := update.AssetName(tag, runtime.GOOS, runtime.GOARCH)
	archive := releaseArchive(t, asset, binary)
	sum := sha256.Sum256(archive)
	checksums := hex.EncodeToString(sum[:]) + "  " + asset + "\n"

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/test/lid/releases/latest":
			_ = json.NewEncoder(w).Encode(update.Release{TagName: tag, Assets: []update.Asset{
				{Name: asset, URL: srv.URL + "/asset"},
				{Name: "checksums.txt", URL: srv.URL + "/checksums"},
			}})
		case "/asset":
			_, _ = w.Write(archive)
		case "/checksums":
			_, _ = w.Write([]byte(checksums))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func runSourceUpdate(t *testing.T, version, stdin string) (string, string, error) {
	t.Helper()
	srv := fakeRelease(t, "v9.9.9", []byte("released lid"))
	target := filepath.Join(t.TempDir(), "lid")
	if err := os.WriteFile(target, []byte("source build"), 0o755); err != nil {
		t.Fatal(err)
	}

	oldTarget, oldClient := updateTarget, newUpdateClient
	t.Cleanup(func() { updateTarget, newUpdateClient = oldTarget, oldClient })
	updateTarget = func() (string, error) { return target, nil }
	newUpdateClient = func() *update.Client {
		c := update.NewClient("test/lid")
		c.BaseURL = srv.URL
		return c
	}

	var out, errBuf bytes.Buffer
	a := &app.App{Version: version, In: strings.NewReader(stdin), Out: &out, Err: &errBuf, Cwd: t.TempDir()}
	root := NewRootCommand(a)
	root.SetArgs([]string{"update"})
	err := root.Execute()

	installed, readErr := os.ReadFile(target)
	if readErr != nil {
		t.Fatal(readErr)
	}
	return string(installed), errBuf.String(), err
}

func TestUpdateAsksBeforeReplacingASourceBuildWithTheRelease(t *testing.T) {
	installed, stderr, err := runSourceUpdate(t, "dev", "y\n")
	if err != nil {
		t.Fatalf("update: %v\n%s", err, stderr)
	}
	if !strings.Contains(stderr, "v9.9.9") || !strings.Contains(stderr, "[y/N]") {
		t.Errorf("the prompt does not name the release it would install:\n%s", stderr)
	}
	if installed != "released lid" {
		t.Errorf("after a yes the binary is %q, want the release", installed)
	}
}

func TestUpdateKeepsASourceBuildUnlessTheAnswerIsYes(t *testing.T) {
	for _, stdin := range []string{"", "n\n", "\n", "sure\n"} {
		for _, version := range []string{"dev", "v1.2.3-4-g8a17b2a-dirty"} {
			installed, stderr, err := runSourceUpdate(t, version, stdin)
			if err != nil {
				t.Fatalf("update on %s with %q: %v\n%s", version, stdin, err, stderr)
			}
			if installed != "source build" {
				t.Errorf("update on %s with answer %q overwrote the developer's own build", version, stdin)
			}
		}
	}
}

func releaseArchive(t *testing.T, asset string, binary []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	if strings.HasSuffix(asset, ".zip") {
		zw := zip.NewWriter(&buf)
		w, err := zw.Create("lid.exe")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(binary); err != nil {
			t.Fatal(err)
		}
		if err := zw.Close(); err != nil {
			t.Fatal(err)
		}
		return buf.Bytes()
	}
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: "lid", Mode: 0o755, Size: int64(len(binary)), Typeflag: tar.TypeReg}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(binary); err != nil {
		t.Fatal(err)
	}
	tw.Close()
	gz.Close()
	return buf.Bytes()
}

func updateNoticeFrom(t *testing.T, target string) string {
	t.Helper()
	old := updateTarget
	t.Cleanup(func() { updateTarget = old })
	updateTarget = func() (string, error) { return target, nil }

	var out, errBuf bytes.Buffer
	printUpdateNotice(&app.App{Version: "v1.2.3", PendingUpdate: "v1.3.0", Out: &out, Err: &errBuf})
	return errBuf.String()
}

func TestTheUpdateNoticeNamesTheCommandThatUpgradesThisInstall(t *testing.T) {
	for target, want := range map[string]string{
		"/opt/homebrew/Cellar/lid/1.2.3/bin/lid": "brew upgrade lid",
		"/home/linuxbrew/.linuxbrew/bin/lid":     "brew upgrade lid",
		"/nix/store/abc-lid-1.2.3/bin/lid":       "nix profile upgrade lid",
		"/Users/someone/go/bin/lid":              "go install github.com/neoighodaro/lid@latest",
		"/Users/someone/.local/bin/lid":          "lid update",
	} {
		notice := updateNoticeFrom(t, target)

		if !strings.Contains(notice, "run '"+want+"'") {
			t.Errorf("from %s the notice does not say to run %q:\n%s", target, want, notice)
		}
		if want != "lid update" && strings.Contains(notice, "lid update") {
			t.Errorf("from %s the notice still sends them to 'lid update', which refuses:\n%s", target, notice)
		}
	}
}
