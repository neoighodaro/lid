package config

import (
	"strings"
	"testing"
)

func TestSandboxPathFor(t *testing.T) {
	const notLocal = "is not on a local drive"
	rows := []struct {
		goos, host, want, wantErr string
	}{
		{"linux", "/home/a/p", "/home/a/p", ""},
		{"darwin", "/Users/a/p", "/Users/a/p", ""},
		{"windows", `C:\lidprobe`, "/c/lidprobe", ""},
		{"windows", `C:\Users\First Last\my app`, "/c/Users/First Last/my app", ""},
		{"windows", `d:\src\p`, "/d/src/p", ""},
		{"windows", `D:/src/p/`, "/d/src/p", ""},
		{"windows", `C:\`, "/c", ""},
		{"windows", `\\server\share\p`, "", notLocal},
		{"windows", `proj`, "", notLocal},
		{"windows", `C:proj`, "", notLocal},
		{"windows", ``, "", notLocal},
	}
	for _, row := range rows {
		got, err := SandboxPathFor(row.goos, row.host)
		switch {
		case row.wantErr != "":
			if err == nil || !strings.Contains(err.Error(), row.wantErr) {
				t.Errorf("SandboxPathFor(%s, %q) = %q, %v; want an error containing %q", row.goos, row.host, got, err, row.wantErr)
			} else if !strings.Contains(err.Error(), "put the project on a local drive such as C:") {
				t.Errorf("SandboxPathFor(%s, %q) error has no fix: %v", row.goos, row.host, err)
			}
		case err != nil || got != row.want:
			t.Errorf("SandboxPathFor(%s, %q) = %q, %v; want %q", row.goos, row.host, got, err, row.want)
		}
	}
}

func TestIsSandboxAbs(t *testing.T) {
	for p, want := range map[string]bool{"/workspace": true, "workspace": false, `C:\x`: false} {
		if got := IsSandboxAbs(p); got != want {
			t.Errorf("IsSandboxAbs(%q) = %v, want %v", p, got, want)
		}
	}
}

func TestIsHostAbs(t *testing.T) {
	rows := []struct {
		goos, p string
		want    bool
	}{
		{"windows", `C:\x`, true},
		{"windows", `C:/x`, true},
		{"windows", `/x`, false},
		{"windows", `x`, false},
		{"windows", `C:x`, false},
		{"linux", `/x`, true},
		{"linux", `C:\x`, false},
	}
	for _, row := range rows {
		if got := IsHostAbs(row.goos, row.p); got != row.want {
			t.Errorf("IsHostAbs(%s, %q) = %v, want %v", row.goos, row.p, got, row.want)
		}
	}
}
