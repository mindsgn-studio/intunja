package main

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// --version smoke test: build the real binary and run it.
func TestVersionSmoke(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "intunja")
	build := exec.Command("go", "build", "-o", bin, ".")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	out, err := exec.Command(bin, "--version").CombinedOutput()
	if err != nil {
		t.Fatalf("--version: %v\n%s", err, out)
	}
	s := strings.TrimSpace(string(out))
	if !strings.HasPrefix(s, "Intunja v") || len(s) <= len("Intunja v") {
		t.Fatalf("--version output = %q, want 'Intunja v<version>'", s)
	}
}
