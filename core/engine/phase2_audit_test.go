package engine

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFilterPeerAddrsBlocksPrivateAndLoopback(t *testing.T) {
	in := []string{
		"127.0.0.1:6881",
		"10.0.0.5:6881",
		"192.168.1.20:6881",
		"169.254.1.2:6881",
		"0.0.0.0:6881",
		"8.8.8.8:6881",
		"example.com:6881",
	}
	got := filterPeerAddrs(in, false)
	want := []string{"8.8.8.8:6881", "example.com:6881"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("filterPeerAddrs(false) = %v, want %v", got, want)
	}
	gotLoop := filterPeerAddrs(in, true)
	if len(gotLoop) != 3 || gotLoop[0] != "127.0.0.1:6881" {
		t.Fatalf("filterPeerAddrs(true) = %v, want loopback allowed", gotLoop)
	}
}

func TestMagnetMetadataNamePersisted(t *testing.T) {
	seeder, ih, magnet, _ := startSeeder(t)
	dbPath := filepath.Join(t.TempDir(), "intunja.db")
	e, p := newTestEngine(t, testConfig(t, false), dbPath)
	defer e.DetachPersister()
	defer func() { _ = p.Close() }()
	if err := e.NewMagnet(magnet); err != nil {
		t.Fatal(err)
	}
	engineTorrent(t, e, ih).AddClientPeer(seeder)
	// Do not call GetTorrents: the metadata name must be persisted by the
	// background metadata handler itself.
	waitFor(t, "metadata name persisted", func() bool {
		rows, err := p.GetAllTorrents()
		if err != nil || len(rows) == 0 {
			return false
		}
		return rows[0]["name"] == "greeting"
	})
	rows, err := p.GetAllTorrents()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0]["magnet"] == "" {
		t.Fatalf("persisted rows = %v, want magnet preserved", rows)
	}
}

func TestRehydrateDropsFailedRowsFromDatabase(t *testing.T) {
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
	e.RehydrateFromPersister()
	rows, err := p2.GetAllTorrents()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 0 {
		t.Fatalf("failed restores left %d rows in the database: %v", len(rows), rows)
	}
}

func TestDeleteTorrentRemovesStoredTorrentFile(t *testing.T) {
	_, ih, _, torrentPath := startSeeder(t)
	storeDir := filepath.Join(t.TempDir(), "torrents")
	cfg := testConfig(t, false)
	cfg.TorrentStoreDirectory = storeDir
	e, _ := newTestEngine(t, cfg, "")
	defer e.DetachPersister()
	if err := e.NewTorrentFile(torrentPath); err != nil {
		t.Fatal(err)
	}
	stored := filepath.Join(storeDir, ih+".torrent")
	if _, err := os.Stat(stored); err != nil {
		t.Fatalf("stored torrent missing before delete: %v", err)
	}
	if err := e.DeleteTorrent(ih); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(stored); !os.IsNotExist(err) {
		t.Fatalf("stored torrent still exists after delete: %v", err)
	}
}

func TestAcquireDirLockExcludesSecondHolder(t *testing.T) {
	dir := t.TempDir()
	first, err := AcquireDirLock(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := AcquireDirLock(dir); !errors.Is(err, ErrDataDirLocked) {
		t.Fatalf("second lock error = %v, want ErrDataDirLocked", err)
	}
	if err := first.Release(); err != nil {
		t.Fatal(err)
	}
	second, err := AcquireDirLock(dir)
	if err != nil {
		t.Fatalf("lock after release: %v", err)
	}
	_ = second.Release()
}
