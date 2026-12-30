package update

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func repoFile(t *testing.T, name string) string {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("..", "..", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

func TestInstallScriptsAgreeWithAssetNames(t *testing.T) {
	ps := repoFile(t, "install.ps1")
	asset := AssetName("$version", "windows", "amd64")
	for _, want := range []string{asset, "checksums.txt", "LID_INSTALL_DIR", "LID_VERSION", "neoighodaro/lid", "lid.exe", "SHA256"} {
		if !strings.Contains(ps, want) {
			t.Errorf("install.ps1 does not mention %q", want)
		}
	}
	for _, modern := range []string{"??", "? :", "&&", "||"} {
		if strings.Contains(ps, modern) {
			t.Errorf("install.ps1 uses %q, which Windows PowerShell 5.1 cannot parse", modern)
		}
	}

	sh := repoFile(t, "install.sh")
	if !strings.Contains(sh, "install.ps1") {
		t.Error("install.sh does not point Windows users at install.ps1")
	}
	if !strings.Contains(sh, AssetName("$version", "$os", "$arch")) {
		t.Error("install.sh does not download the asset name 'make assets' packs")
	}
}
