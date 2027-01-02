package downloads

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/mindsgn-studio/intunja/core/settings"
)

const (
	hashC = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	hashD = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	hashE = "ffffffffffffffffffffffffffffffffffffffff"
)

func TestManagerQueueIsFIFO(t *testing.T) {
	p := newPaths(t)
	m := newTestManager(t, p, 1)
	if _, err := m.AddMagnet(magnet(hashE), ""); err != nil {
		t.Fatal(err)
	}
	if _, err := m.AddMagnet(magnet(hashD), ""); err != nil {
		t.Fatal(err)
	}
	if _, err := m.AddMagnet(magnet(hashC), ""); err != nil {
		t.Fatal(err)
	}
	// Stop the active torrent: the first added queued torrent (hashD) must
	// start, not the alphabetically smaller hashC.
	if err := m.Stop(hashE); err != nil {
		t.Fatal(err)
	}
	byHash := rowsByHash(m.Snapshot())
	if !byHash[hashD].Started || byHash[hashD].Queued {
		t.Fatalf("first queued torrent not started: %+v", byHash[hashD])
	}
	if byHash[hashC].Started || !byHash[hashC].Queued {
		t.Fatalf("second queued torrent should wait: %+v", byHash[hashC])
	}
	if err := m.Stop(hashD); err != nil {
		t.Fatal(err)
	}
	byHash = rowsByHash(m.Snapshot())
	if !byHash[hashC].Started || byHash[hashC].Queued {
		t.Fatalf("third torrent not started after slot freed: %+v", byHash[hashC])
	}
}

func rowsByHash(rows []Row) map[string]Row {
	out := map[string]Row{}
	for _, r := range rows {
		out[r.InfoHash] = r
	}
	return out
}

func TestManagerStartFileRespectsQueueLimit(t *testing.T) {
	p := newPaths(t)
	m := newTestManager(t, p, 1)
	if _, err := m.AddMagnet(magnet(hashA), ""); err != nil {
		t.Fatal(err)
	}
	if _, err := m.AddMagnet(magnet(hashB), ""); err != nil {
		t.Fatal(err)
	}
	if err := m.StartFile(hashB, "file.bin"); !errors.Is(err, ErrQueueFull) {
		t.Fatalf("StartFile on queued torrent = %v, want ErrQueueFull", err)
	}
	byHash := rowsByHash(m.Snapshot())
	if byHash[hashB].Started || !byHash[hashB].Queued {
		t.Fatalf("queued torrent state changed after rejected StartFile: %+v", byHash[hashB])
	}
}

func TestManagerCompletedTorrentFreesQueueSlot(t *testing.T) {
	seeder, ih, mag, _ := startSeeder(t)
	p := newPaths(t)
	m := newTestManager(t, p, 1)
	if _, err := m.AddMagnet(mag, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := m.AddMagnet(magnet(hashB), ""); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "queued torrent promoted after completion", func() bool {
		if err := m.eng.AddClientPeer(ih, seeder); err != nil {
			t.Logf("add peer: %v", err)
		}
		rows, _ := m.Poll()
		byHash := rowsByHash(rows)
		if byHash[ih].Percent < 100 {
			return false
		}
		b := byHash[hashB]
		return b.Started && !b.Queued
	})
	_ = m.Delete(ih, false)
}

func TestManagerApplySettingsSkipsUnneededEngineRebuild(t *testing.T) {
	p := newPaths(t)
	m := newTestManager(t, p, 2)
	if _, err := m.AddMagnet(magnet(hashA), ""); err != nil {
		t.Fatal(err)
	}
	// Make runtime state (stopped) differ from persisted desired state
	// (started). A needless engine rebuild rehydrates and restarts it.
	if err := m.eng.StopTorrent(hashA); err != nil {
		t.Fatal(err)
	}
	if err := m.pers.UpsertTorrent(hashA, "", "", "", "started"); err != nil {
		t.Fatal(err)
	}
	next := m.Settings()
	next.Theme = settings.ThemeDark
	next.Notifications = !next.Notifications
	if err := m.ApplySettings(next); err != nil {
		t.Fatal(err)
	}
	if byHash := rowsByHash(m.Snapshot()); byHash[hashA].Started {
		t.Fatalf("non-engine settings change rebuilt the engine: %+v", byHash[hashA])
	}
	// An engine setting change does rebuild and rehydrate from the database.
	next.MaxDownloadRateKBps = 64
	if err := m.ApplySettings(next); err != nil {
		t.Fatal(err)
	}
	if byHash := rowsByHash(m.Snapshot()); !byHash[hashA].Started {
		t.Fatalf("engine settings change did not rehydrate desired state: %+v", byHash[hashA])
	}
}

func TestManagerResolvesSavedDestinationAndSettingsDir(t *testing.T) {
	p := newPaths(t)
	m := newTestManager(t, p, 2)
	work := t.TempDir()
	t.Chdir(work)

	row, err := m.AddMagnet(magnet(hashA), "relative-dl")
	if err != nil {
		t.Fatal(err)
	}
	wantDest := filepath.Join(work, "relative-dl")
	if row.Destination != wantDest {
		t.Fatalf("Destination = %q, want resolved %q", row.Destination, wantDest)
	}
	if got := m.Destination(hashA); got != wantDest {
		t.Fatalf("saved Destination = %q, want resolved %q", got, wantDest)
	}
	next := m.Settings()
	next.DownloadDir = "relative-settings"
	if err := m.ApplySettings(next); err != nil {
		t.Fatal(err)
	}
	wantDir := filepath.Join(work, "relative-settings")
	if got := m.Settings().DownloadDir; got != wantDir {
		t.Fatalf("saved DownloadDir = %q, want resolved %q", got, wantDir)
	}
}

func TestManagerDeleteRemovesPartAndStoredTorrent(t *testing.T) {
	_, ih, _, torrentPath := startSeeder(t)
	p := newPaths(t)
	m := newTestManager(t, p, 2)
	if _, err := m.AddTorrentFile(torrentPath, ""); err != nil {
		t.Fatal(err)
	}
	stored := filepath.Join(p.torrents, ih+".torrent")
	if _, err := os.Stat(stored); err != nil {
		t.Fatalf("stored torrent missing: %v", err)
	}
	final := filepath.Join(p.download, "greeting")
	part := final + ".part"
	for _, f := range []string{final, part} {
		if err := os.WriteFile(f, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := m.Delete(ih, true); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{final, part, stored} {
		if _, err := os.Stat(f); !os.IsNotExist(err) {
			t.Fatalf("%s still exists after Delete(true): %v", f, err)
		}
	}
}

func TestManagerDataDirLock(t *testing.T) {
	p := newPaths(t)
	writeTestSettings(t, p, 2)
	cfg := Config{
		SettingsPath: p.settings,
		DBPath:       p.db,
		TorrentDir:   p.torrents,
		DownloadDir:  p.download,
		LoopbackOnly: true,
	}
	first, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	_, err = New(cfg)
	var typed *Error
	if !errors.As(err, &typed) || typed.Code != CodeDataDirLocked {
		t.Fatalf("second New error = %v, want typed CodeDataDirLocked", err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	second, err := New(cfg)
	if err != nil {
		t.Fatalf("New after Close: %v", err)
	}
	if err := second.Close(); err != nil {
		t.Fatal(err)
	}
}
