package main

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// --version smoke test: build the real binary with an injected version and run it.
func TestVersionSmoke(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "intunja")
	build := exec.Command("go", "build", "-ldflags", "-X main.version=v9.8.7-test", "-o", bin, ".")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	out, err := exec.Command(bin, "--version").CombinedOutput()
	if err != nil {
		t.Fatalf("--version: %v\n%s", err, out)
	}
	if s := strings.TrimSpace(string(out)); s != "Intunja v9.8.7-test" {
		t.Fatalf("--version output = %q, want %q", s, "Intunja v9.8.7-test")
	}
}
