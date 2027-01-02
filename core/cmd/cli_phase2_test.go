package cmd

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mindsgn-studio/intunja/core/settings"
)

func TestMigrateLegacyConfig(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	legacy := `{
  "AutoStart": true,
  "DownloadDirectory": "/tmp/old-downloads",
  "EnableUpload": true,
  "EnableSeeding": false,
  "IncomingPort": 54321,
  "TorrentStoreDirectory": "/tmp/old-store",
  "MaxDownloadRate": 65536,
  "MaxUploadRate": 2048
}`
	if err := os.WriteFile(path, []byte(legacy), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := migrateLegacyConfig(path); err != nil {
		t.Fatal(err)
	}
	st, err := settings.Load(path, "/tmp/default")
	if err != nil {
		t.Fatal(err)
	}
	s := st.Get()
	if s.DownloadDir != "/tmp/old-downloads" {
		t.Errorf("DownloadDir = %q, want /tmp/old-downloads", s.DownloadDir)
	}
	if s.IncomingPort != 54321 {
		t.Errorf("IncomingPort = %d, want 54321", s.IncomingPort)
	}
	if s.EnableSeeding {
		t.Error("EnableSeeding = true, want false")
	}
	if s.MaxDownloadRateKBps != 64 || s.MaxUploadRateKBps != 2 {
		t.Errorf("rates = %d/%d KBps, want 64/2", s.MaxDownloadRateKBps, s.MaxUploadRateKBps)
	}
	// The file is now in settings format, not legacy format.
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var probe map[string]json.RawMessage
	if err := json.Unmarshal(raw, &probe); err != nil {
		t.Fatal(err)
	}
	if _, ok := probe["DownloadDirectory"]; ok {
		t.Error("legacy key still present after migration")
	}
	if _, ok := probe["downloadDir"]; !ok {
		t.Error("migrated file missing downloadDir key")
	}
	// Running migration again is a no-op and keeps the values.
	if err := migrateLegacyConfig(path); err != nil {
		t.Fatal(err)
	}
	s2 := st.Get()
	if s2.DownloadDir != "/tmp/old-downloads" || s2.IncomingPort != 54321 {
		t.Errorf("second migration changed settings: %+v", s2)
	}
}

func TestMigrateLegacyConfigLeavesCorruptFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := migrateLegacyConfig(path); err != nil {
		t.Fatalf("corrupt file should be left for settings recovery, got %v", err)
	}
	raw, _ := os.ReadFile(path)
	if string(raw) != "{not json" {
		t.Fatalf("corrupt file was modified: %q", raw)
	}
	// The shared settings loader recovers it instead of failing startup.
	st, err := settings.Load(path, "/tmp/default")
	if err != nil {
		t.Fatalf("settings.Load after corrupt file: %v", err)
	}
	if st.Get().DownloadDir == "" {
		t.Error("settings.Load did not fall back to defaults")
	}
	if _, err := os.Stat(path + ".corrupt"); err != nil {
		t.Errorf("corrupt copy missing: %v", err)
	}
}

func TestMigrateLegacyConfigRejectsInvalidValues(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	if err := os.WriteFile(path, []byte(`{"IncomingPort":70000,"DownloadDirectory":"/tmp/x"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := migrateLegacyConfig(path); err == nil {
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
