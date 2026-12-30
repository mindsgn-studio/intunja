package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mindsgn-studio/intunja/core/engine"
)

func TestLoadConfigDefaultsAndSaves(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sub", "config.json") // dir does not exist yet
	cfg, err := loadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.IncomingPort == 0 || cfg.DownloadDirectory == "" {
		t.Fatalf("defaults not applied: %+v", cfg)
	}
	if !filepath.IsAbs(cfg.DownloadDirectory) {
		t.Fatalf("default DownloadDirectory = %q, want absolute per-user path", cfg.DownloadDirectory)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("config was not saved to %s: %v", path, err)
	}
	// Round trip: loading the saved file yields the same config.
	cfg2, err := loadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg2 != cfg {
		t.Fatalf("round trip mismatch:\nfirst:  %+v\nsecond: %+v", cfg, cfg2)
	}
}

func TestLoadConfigExistingAndInvalid(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	good := `{"AutoStart":false,"DisableEncryption":true,"DownloadDirectory":"/tmp/mydl","EnableUpload":false,"EnableSeeding":false,"IncomingPort":12345,"TorrentStoreDirectory":"/tmp/mystore"}`
	if err := os.WriteFile(path, []byte(good), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := loadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.IncomingPort != 12345 || cfg.DownloadDirectory != "/tmp/mydl" || !cfg.DisableEncryption || cfg.TorrentStoreDirectory != "/tmp/mystore" {
		t.Fatalf("existing config not honored: %+v", cfg)
	}

	bad := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(bad, []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := loadConfig(bad); err == nil {
		t.Fatal("invalid JSON config: want error, got nil")
	}

	badPort := filepath.Join(dir, "badport.json")
	if err := os.WriteFile(badPort, []byte(`{"IncomingPort":70000,"DownloadDirectory":"/tmp/x"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := loadConfig(badPort); err == nil {
		t.Fatal("out-of-range port: want validation error, got nil")
	}
}

func TestMigrateLegacyDB(t *testing.T) {
	dir := t.TempDir()
	legacy := filepath.Join(dir, "downloads", "intunja.db")
	if err := os.MkdirAll(filepath.Dir(legacy), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(legacy, []byte("LEGACYDB"), 0o644); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(dir, "state", "intunja.db")
	if err := migrateLegacyDB(legacy, dest); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(dest)
	if err != nil || string(got) != "LEGACYDB" {
		t.Fatalf("migrated content = %q, err=%v", got, err)
	}
	// Never overwrite an existing database.
	if err := os.WriteFile(dest, []byte("CURRENT"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := migrateLegacyDB(legacy, dest); err != nil {
		t.Fatal(err)
	}
	got, _ = os.ReadFile(dest)
	if string(got) != "CURRENT" {
		t.Fatalf("existing DB overwritten: %q", got)
	}
	// No legacy file: no error, nothing created.
	dest2 := filepath.Join(dir, "state2", "intunja.db")
	if err := migrateLegacyDB(filepath.Join(dir, "nope.db"), dest2); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dest2); !os.IsNotExist(err) {
		t.Fatalf("dest2 should not exist, stat err = %v", err)
	}
}

func TestTextInputLimitRaised(t *testing.T) {
	m := NewModel(twoTorrentFake())
	if m.textInput.CharLimit <= 500 {
		t.Fatalf("CharLimit = %d, want > 500 (long magnets with many trackers)", m.textInput.CharLimit)
	}
	// A long magnet (3000 chars) must be accepted by the input.
	long := "magnet:?xt=urn:btih:" + strings.Repeat("ab", 20) + "&tr=udp://x" + strings.Repeat("y", 3000)
	m.textInput.SetValue(long)
	if len(m.textInput.Value()) < 3000 {
		t.Fatalf("input truncated to %d chars", len(m.textInput.Value()))
	}
}

var _ = engine.Config{}
