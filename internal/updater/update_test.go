package updater

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestUpdate(t *testing.T) {
	asset := "wowsync-gui-" + runtime.GOOS + "-" + runtime.GOARCH
	if runtime.GOOS == "windows" {
		asset += ".exe"
	}
	for _, tc := range []struct {
		version                   string
		install, corrupt, changed bool
	}{
		{"v1.10.0", true, false, true}, {"v1.10.0", false, false, false}, {"v1.10.0", true, true, false}, {"v1.8.0", true, false, false}, {"v1.9.0", true, false, false},
	} {
		exe := filepath.Join(t.TempDir(), "client")
		if err := os.WriteFile(exe, []byte("old"), 0755); err != nil {
			t.Fatal(err)
		}
		get := func(url string, _ int64) ([]byte, error) {
			if url == base+"latest/download/updates.json" {
				return []byte(fmt.Sprintf(`{"version":"%s","sha256":{"%s":"%x"}}`, tc.version, asset, sha256.Sum256([]byte("new")))), nil
			}
			if !tc.install || url != base+"download/v1.10.0/"+asset {
				t.Fatal(url)
			}
			if tc.corrupt {
				return []byte("bad"), nil
			}
			return []byte("new"), nil
		}
		_, err := run("v1.9.0", "wowsync-gui", exe, tc.install, get)
		if (err != nil) != tc.corrupt {
			t.Fatal(tc, err)
		}
		b, err := os.ReadFile(exe)
		want := "old"
		if tc.changed {
			want = "new"
		}
		if err != nil || string(b) != want {
			t.Fatal(tc, string(b), err)
		}
	}
}
