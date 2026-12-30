package engine

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestMagnetParsingTable(t *testing.T) {
	ih := strings.Repeat("ab", 20)
	cases := []struct {
		name    string
		in      string
		wantErr bool
	}{
		{"empty", "", true},
		{"spaces", "   ", true},
		{"no scheme", ih, true},
		{"no xt", "magnet:?dn=name", true},
		{"minimal", "magnet:?xt=urn:btih:" + ih, false},
		{"with trackers", "magnet:?xt=urn:btih:" + ih + "&tr=udp://tracker:80/announce&tr=https://t.example/a", false},
		{"all trackers dropped", "magnet:?xt=urn:btih:" + ih + "&tr=ftp://x/y", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := SanitizeMagnet(tc.in)
			if tc.wantErr && err == nil {
				t.Fatalf("SanitizeMagnet(%q) = nil error, want error", tc.in)
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("SanitizeMagnet(%q) error: %v", tc.in, err)
			}
			e, _ := newTestEngine(t, testConfig(t, false), "")
			err = e.NewMagnet(tc.in)
			if tc.wantErr && err == nil {
				t.Fatalf("NewMagnet(%q) = nil error, want error", tc.in)
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("NewMagnet(%q) error: %v", tc.in, err)
			}
		})
	}
}

func TestEngineErrorPaths(t *testing.T) {
	e, _ := newTestEngine(t, testConfig(t, false), "")
	defer e.DetachPersister()

	// Unconfigured engine.
	raw := New()
	if raw.GetTorrents() != nil {
		t.Error("unconfigured GetTorrents should return nil")
	}
	if err := raw.NewMagnet("magnet:?xt=urn:btih:" + strings.Repeat("ab", 20)); err == nil {
		t.Error("NewMagnet on unconfigured engine should error")
	}
	if got := raw.Config(); got.IncomingPort != 0 {
		t.Errorf("zero Config() = %+v", got)
	}

	ih := strings.Repeat("cd", 20)
	magnet := "magnet:?xt=urn:btih:" + ih
	if err := e.NewMagnet(magnet); err != nil {
		t.Fatal(err)
	}
	// Config() reflects Configure.
	if got := e.Config(); got.IncomingPort == 0 {
		t.Error("Config() after Configure has zero port")
	}

	// Start/stop state machine errors.
	if err := e.StopTorrent(ih); err == nil {
		t.Error("Stop before start should error")
	}
	if err := e.StartTorrent(ih); err != nil {
		t.Fatal(err)
	}
	if err := e.StartTorrent(ih); err == nil {
		t.Error("double StartTorrent should error")
	}
	if err := e.StopTorrent(ih); err != nil {
		t.Fatal(err)
	}
	if err := e.StopTorrent(ih); err == nil {
		t.Error("double StopTorrent should error")
	}

	// Missing / malformed infohashes.
	missing := strings.Repeat("ef", 20)
	if err := e.StartTorrent(missing); err == nil {
		t.Error("StartTorrent(missing) should error")
	}
	if err := e.StopTorrent(missing); err == nil {
		t.Error("StopTorrent(missing) should error")
	}
	if err := e.DeleteTorrent(missing); err == nil {
		t.Error("DeleteTorrent(missing) should error")
	}
	if err := e.StartTorrent("zz"); err == nil {
		t.Error("StartTorrent(bad hex) should error")
	}
	if err := e.StartTorrent("abcd"); err == nil {
		t.Error("StartTorrent(short hex) should error")
	}
	if err := e.StartFile(ih, "nope.bin"); err == nil {
		t.Error("StartFile(missing file) should error")
	}
	if err := e.StopFile(ih, "nope.bin"); err == nil {
		t.Error("StopFile(missing file) should error")
	}

	// Configure validation goes through Config.Validate.
	if err := e.Configure(Config{}); err == nil {
		t.Error("Configure(empty) should error")
	}

	// Delete works once, then the torrent is gone everywhere.
	if err := e.DeleteTorrent(ih); err != nil {
		t.Fatal(err)
	}
	if _, ok := e.GetTorrents()[ih]; ok {
		t.Error("deleted torrent still in GetTorrents")
	}
}

func TestPersisterBasics(t *testing.T) {
	// Zero-value persister Close is a no-op.
	_ = (&Persister{}).Close()

	p, err := NewPersister(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = p.Close() }()

	// Deleting a nonexistent torrent is not an error.
	if err := p.DeleteTorrent("nope"); err != nil {
		t.Fatalf("delete nonexistent: %v", err)
	}

	// Empty magnet/torrent_path never overwrite stored values (direct unit test).
	if err := p.UpsertTorrent("ih1", "n1", "magnet:?xt=urn:btih:x", "/tmp/a.torrent", "started"); err != nil {
		t.Fatal(err)
	}
	if err := p.UpsertTorrent("ih1", "", "", "", "stopped"); err != nil {
		t.Fatal(err)
	}
	rows, err := p.GetAllTorrents()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("rows = %d", len(rows))
	}
	r := rows[0]
	if r["magnet"] == "" || r["torrent_path"] == "" || r["name"] == "" {
		t.Errorf("empty upsert clobbered stored values: %v", r)
	}
	if r["desired_state"] != "stopped" {
		t.Errorf("desired_state = %q, want stopped (explicit updates win)", r["desired_state"])
	}

	// File-backed DB persists across reopen.
	path := filepath.Join(t.TempDir(), "db.sqlite")
	p2, err := NewPersister(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := p2.UpsertTorrent("ih2", "n2", "m2", "", "started"); err != nil {
		t.Fatal(err)
	}
	_ = p2.Close()
	p3, err := NewPersister(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = p3.Close() }()
	rows, err = p3.GetAllTorrents()
	if err != nil || len(rows) != 1 || rows[0]["infohash"] != "ih2" {
		t.Fatalf("reopened rows = %v err=%v", rows, err)
	}
}

func TestRehydrateSkipsBadRows(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "db.sqlite")
	p, err := NewPersister(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct{ ih, magnet, path string }{
		{strings.Repeat("11", 20), "not-a-magnet", ""},
		{strings.Repeat("22", 20), "", filepath.Join(t.TempDir(), "missing.torrent")},
		{strings.Repeat("33", 20), "", ""},
	}
	for _, c := range cases {
		if err := p.UpsertTorrent(c.ih, "n", c.magnet, c.path, "started"); err != nil {
			t.Fatal(err)
		}
	}
	_ = p.Close()

	e, p2 := newTestEngine(t, testConfig(t, false), dbPath)
	defer e.DetachPersister()
	defer func() { _ = p2.Close() }()
	e.RehydrateFromPersister() // must not panic; bad rows are skipped
	if got := len(e.GetTorrents()); got != 0 {
		t.Fatalf("bad rows rehydrated: %d torrents", got)
	}
}
