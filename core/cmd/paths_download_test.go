package cmd

import (
	"os"
	"path/filepath"
	"testing"
)

// A configured download directory that can no longer be used (deleted
// volume, permission denied, replaced by a file) must fall back to the
// default instead of stopping the CLI from starting.
func TestUsableDownloadDirFallback(t *testing.T) {
	file := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	fallback := filepath.Join(t.TempDir(), "Downloads", "intunja")

	got, err := usableDownloadDir(filepath.Join(file, "Torrents"), []string{fallback})
	if err != nil {
		t.Fatal(err)
	}
	if got != fallback {
		t.Fatalf("usableDownloadDir = %q, want fallback %q", got, fallback)
	}
	if info, err := os.Stat(fallback); err != nil || !info.IsDir() {
		t.Fatalf("fallback dir not created: info=%v err=%v", info, err)
	}

	// A usable preferred directory is kept (and recreated when deleted).
	custom := filepath.Join(t.TempDir(), "gone", "dl")
	got, err = usableDownloadDir(custom, []string{fallback})
	if err != nil {
		t.Fatal(err)
	}
	if got != custom {
		t.Fatalf("usableDownloadDir = %q, want custom %q", got, custom)
	}
	if info, err := os.Stat(custom); err != nil || !info.IsDir() {
		t.Fatalf("custom dir not recreated: info=%v err=%v", info, err)
	}

	// When every candidate is unusable, an error is returned.
	if _, err := usableDownloadDir(filepath.Join(file, "a"), []string{filepath.Join(file, "b")}); err == nil {
		t.Fatal("usableDownloadDir with all candidates unusable = nil error, want error")
	}
}
