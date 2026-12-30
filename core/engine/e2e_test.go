package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// End-to-end: a local seeder (raw anacrolix client) serves a generated file
// over localhost; the Engine downloader fetches it via magnet link, the
// bytes on disk must match exactly, and after a simulated restart (new
// Engine + same DB + same download dir) the torrent is restored complete.
func TestE2ELocalhostTransferAndRestart(t *testing.T) {
	seeder, ih, magnet, _ := startSeeder(t)
	want := []byte(strings.Repeat("hello, intunja\n", 4096))

	downloadDir := t.TempDir()
	dbPath := filepath.Join(t.TempDir(), "intunja.db")
	cfg := testConfig(t, true) // AutoStart: downloading begins on metadata
	cfg.DownloadDirectory = downloadDir

	e, p := newTestEngine(t, cfg, dbPath)
	if err := e.NewMagnet(magnet); err != nil {
		t.Fatal(err)
	}
	engineTorrent(t, e, ih).AddClientPeer(seeder)

	waitFor(t, "e2e download complete", func() bool {
		engineTorrent(t, e, ih).AddClientPeer(seeder)
		torr, ok := e.GetTorrents()[ih]
		return ok && torr.Loaded && torr.Percent >= 100
	})

	got, err := os.ReadFile(filepath.Join(downloadDir, "greeting"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Fatalf("downloaded content mismatch: got %d bytes, want %d", len(got), len(want))
	}
	e.DetachPersister()
	_ = p.Close()

	// Restart: fresh engine, same DB and download dir; torrent restores
	// and the on-disk data verifies complete without re-downloading.
	cfg2 := testConfig(t, false)
	cfg2.DownloadDirectory = downloadDir
	e2, p2 := newTestEngine(t, cfg2, dbPath)
	defer e2.DetachPersister()
	defer func() { _ = p2.Close() }()
	e2.RehydrateFromPersister()
	engineTorrent(t, e2, ih).AddClientPeer(seeder)
	waitFor(t, "restored torrent complete", func() bool {
		engineTorrent(t, e2, ih).AddClientPeer(seeder)
		torr, ok := e2.GetTorrents()[ih]
		return ok && torr.Loaded && torr.Percent >= 100
	})
	// Saved state was AutoStart=true at add time, so it should be started.
	if torr := e2.GetTorrents()[ih]; torr != nil && !torr.Started {
		t.Error("restored torrent with saved started state is not started")
	}
}
