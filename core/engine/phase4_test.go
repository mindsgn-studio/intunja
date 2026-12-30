package engine

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPerTorrentDestination(t *testing.T) {
	seeder, ih, magnet, _ := startSeeder(t)
	want := strings.Repeat("hello, intunja\n", 4096)
	dest := filepath.Join(t.TempDir(), "custom")
	e, _ := newTestEngine(t, testConfig(t, true), "")
	defer e.DetachPersister()
	if err := e.NewMagnetAt(magnet, dest); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "destination download complete on disk", func() bool {
		engineTorrent(t, e, ih).AddClientPeer(seeder)
		b, err := os.ReadFile(filepath.Join(dest, "greeting"))
		return err == nil && string(b) == want
	})
	if _, err := os.Stat(filepath.Join(e.Config().DownloadDirectory, "greeting")); !os.IsNotExist(err) {
		t.Fatalf("file also written to default directory: err=%v", err)
	}
}

func TestFileStatesPersistAndRestore(t *testing.T) {
	seeder, ih, magnet, _ := startSeeder(t)
	dbPath := filepath.Join(t.TempDir(), "intunja.db")
	dest := t.TempDir()
	cfg := testConfig(t, true)
	cfg.DownloadDirectory = dest
	e, p := newTestEngine(t, cfg, dbPath)
	if err := e.NewMagnet(magnet); err != nil {
		t.Fatal(err)
	}
	engineTorrent(t, e, ih).AddClientPeer(seeder)
	waitFor(t, "metadata loaded", func() bool {
		torr := e.GetTorrents()[ih]
		return torr != nil && torr.Loaded
	})
	if err := e.StopFile(ih, "greeting"); err != nil {
		t.Fatal(err)
	}
	row, err := p.GetAllTorrents()
	if err != nil {
		t.Fatal(err)
	}
	if len(row) == 0 {
		t.Fatal("no persisted rows")
	}
	var states map[string]bool
	if err := json.Unmarshal([]byte(row[0]["files_state"]), &states); err != nil {
		t.Fatal(err)
	}
	if states["greeting"] {
		t.Fatalf("files_state = %v, want greeting=false", states)
	}
	e.DetachPersister()
	_ = p.Close()

	cfg2 := testConfig(t, false)
	cfg2.DownloadDirectory = dest
	e2, p2 := newTestEngine(t, cfg2, dbPath)
	defer e2.DetachPersister()
	defer func() { _ = p2.Close() }()
	e2.RehydrateFromPersister()
	waitFor(t, "restored file selection", func() bool {
		engineTorrent(t, e2, ih).AddClientPeer(seeder)
		torr := e2.GetTorrents()[ih]
		return torr != nil && torr.Loaded && len(torr.Files) == 1
	})
	if f := e2.GetTorrents()[ih].Files[0]; f.Started {
		t.Fatal("restored stopped file is started")
	}
}

func TestRateLimitConfigValidation(t *testing.T) {
	base := Config{AutoStart: true, DownloadDirectory: t.TempDir(), EnableUpload: true, EnableSeeding: true, IncomingPort: freePort(t), MaxDownloadRate: 1 << 20, MaxUploadRate: 1 << 20}
	if err := base.Validate(); err != nil {
		t.Fatalf("valid rate config rejected: %v", err)
	}
	for _, mod := range []func(*Config){
		func(c *Config) { c.MaxDownloadRate = -1 },
		func(c *Config) { c.MaxUploadRate = -1 },
	} {
		c := base
		mod(&c)
		if err := c.Validate(); err == nil {
			t.Fatal("negative rate accepted")
		}
	}
	cc := clientConfigFor(base)
	if cc.DownloadRateLimiter == nil || cc.UploadRateLimiter == nil {
		t.Fatal("rate limiters not set")
	}
}
