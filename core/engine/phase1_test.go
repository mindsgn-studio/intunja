package engine

import (
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/anacrolix/torrent"
	"github.com/anacrolix/torrent/bencode"
	"github.com/anacrolix/torrent/metainfo"
)

func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	return l.Addr().(*net.TCPAddr).Port
}

func testConfig(t *testing.T, autoStart bool) Config {
	t.Helper()
	return Config{
		AutoStart:         autoStart,
		DownloadDirectory: t.TempDir(),
		EnableUpload:      true,
		EnableSeeding:     true,
		IncomingPort:      freePort(t),
	}
}

func newTestEngine(t *testing.T, cfg Config, dbPath string) (*Engine, *Persister) {
	t.Helper()
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	e := New()
	var p *Persister
	if dbPath != "" {
		var err error
		p, err = NewPersister(dbPath)
		if err != nil {
			t.Fatal(err)
		}
		e.AttachPersister(p)
	}
	// Tests are hermetic: no DHT, no public trackers, no UPnP, no µTP,
	// and listen only on loopback. The production Configure path is
	// covered separately by Configure tests.
	clientCfg := clientConfigFor(cfg)
	clientCfg.NoDHT = true
	clientCfg.DisableTrackers = true
	clientCfg.NoDefaultPortForwarding = true
	clientCfg.DisableUTP = true
	clientCfg.ListenHost = torrent.LoopbackListenHost
	client, err := torrent.NewClient(clientCfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		e.DetachPersister()
		client.Close()
	})
	e.mut.Lock()
	e.client = client
	e.config = cfg
	e.mut.Unlock()
	return e, p
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

const unusedHash = "0123456789012345678901234567890123456789" // 40 hex chars

func TestMagnetSurvivesGetTorrentsAndRestart(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "intunja.db")
	magnet := "magnet:?xt=urn:btih:" + unusedHash + "&dn=unused"

	e, p := newTestEngine(t, testConfig(t, false), dbPath)
	if err := e.NewMagnet(magnet); err != nil {
		t.Fatal(err)
	}
	// Simulate the TUI ticker calling GetTorrents every second.
	for i := 0; i < 5; i++ {
		e.GetTorrents()
	}
	e.DetachPersister()
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}

	// Fresh persister over the same file: magnet must still be there.
	p2, err := NewPersister(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = p2.Close() }()
	rows, err := p2.GetAllTorrents()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("want 1 persisted torrent, got %d (%v)", len(rows), rows)
	}
	if rows[0]["magnet"] == "" {
		t.Fatal("magnet was erased from the database")
	}

	// Restart: a fresh engine must re-add the torrent from the magnet.
	e2, _ := newTestEngine(t, testConfig(t, false), "")
	e2.AttachPersister(p2)
	defer e2.DetachPersister()
	e2.RehydrateFromPersister()
	if _, ok := e2.GetTorrents()[unusedHash]; !ok {
		t.Fatalf("torrent %s not restored after restart; got %v", unusedHash, e2.GetTorrents())
	}
}

// startSeeder returns a client seeding a small generated file, plus its
// infohash, magnet link and the path of its .torrent file on disk.
func startSeeder(t *testing.T) (*torrent.Client, string, string, string) {
	t.Helper()
	dir := t.TempDir()
	content := strings.Repeat("hello, intunja\n", 4096) // ~60KiB
	if err := os.WriteFile(filepath.Join(dir, "greeting"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	info := metainfo.Info{
		Name:        "greeting",
		PieceLength: 16384,
		Length:      int64(len(content)),
	}
	if err := info.GeneratePieces(func(fi metainfo.FileInfo) (io.ReadCloser, error) {
		return io.NopCloser(strings.NewReader(content)), nil
	}); err != nil {
		t.Fatal(err)
	}
	infoBytes, err := bencode.Marshal(info)
	if err != nil {
		t.Fatal(err)
	}
	mi := &metainfo.MetaInfo{InfoBytes: infoBytes}
	cfg := torrent.NewDefaultClientConfig()
	cfg.DataDir = dir
	cfg.Seed = true
	cfg.NoDHT = true
	cfg.DisableTrackers = true
	cfg.ListenHost = torrent.LoopbackListenHost
	cfg.ListenPort = 0
	cfg.DisableUTP = true
	cfg.NoDefaultPortForwarding = true
	seeder, err := torrent.NewClient(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { seeder.Close() })
	st, _, err := seeder.AddTorrentSpec(torrent.TorrentSpecFromMetaInfo(mi))
	if err != nil {
		t.Fatal(err)
	}
	_ = st.VerifyDataContext(context.Background())
	ih := mi.HashInfoBytes().HexString()
	torrentPath := filepath.Join(t.TempDir(), "greeting.torrent")
	f, err := os.Create(torrentPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	if err := mi.Write(f); err != nil {
		t.Fatal(err)
	}
	return seeder, ih, "magnet:?xt=urn:btih:" + ih, torrentPath
}

func engineTorrent(t *testing.T, e *Engine, ih string) *torrent.Torrent {
	t.Helper()
	// e.client is only touched here during single-threaded test setup.
	if tt, ok := e.client.Torrent(mustHash(t, ih)); ok {
		return tt
	}
	t.Fatalf("engine client no longer has torrent %s", ih)
	return nil
}

func mustHash(t *testing.T, ih string) (h [20]byte) {
	t.Helper()
	parsed, err := str2ih(ih)
	if err != nil {
		t.Fatal(err)
	}
	copy(h[:], parsed[:])
	return h
}

func TestPauseThenResumeKeepsTorrent(t *testing.T) {
	seeder, ih, magnet, _ := startSeeder(t)
	e, _ := newTestEngine(t, testConfig(t, false), "")
	defer e.DetachPersister()

	if err := e.NewMagnet(magnet); err != nil {
		t.Fatal(err)
	}
	engineTorrent(t, e, ih).AddClientPeer(seeder)

	waitFor(t, "torrent metadata", func() bool {
		torr, ok := e.GetTorrents()[ih]
		return ok && torr.Loaded
	})
	if err := e.StartTorrent(ih); err != nil {
		t.Fatal(err)
	}
	// Re-add the seeder peer while waiting: under full-suite load the
	// initial connection can drop before metadata/data transfer finishes.
	waitFor(t, "download complete", func() bool {
		engineTorrent(t, e, ih).AddClientPeer(seeder)
		torr, ok := e.GetTorrents()[ih]
		return ok && torr.Percent >= 100
	})

	if err := e.StopTorrent(ih); err != nil {
		t.Fatal(err)
	}
	// The bug: StopTorrent dropped the torrent, so resume could not work.
	engineTorrent(t, e, ih)

	if err := e.StartTorrent(ih); err != nil {
		t.Fatalf("resume after pause failed: %v", err)
	}
	torr := e.GetTorrents()[ih]
	if torr == nil || !torr.Started || !torr.Loaded {
		t.Fatalf("after resume: %+v", torr)
	}
}

func TestStoppedStaysStoppedAfterRestart(t *testing.T) {
	seeder, ih, magnet, _ := startSeeder(t)
	dbPath := filepath.Join(t.TempDir(), "intunja.db")

	p, err := NewPersister(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.UpsertTorrent(ih, "greeting", magnet, "", "stopped"); err != nil {
		t.Fatal(err)
	}
	_ = p.Close()

	// AutoStart=true must NOT override the saved "stopped" state.
	e, p2 := newTestEngine(t, testConfig(t, true), dbPath)
	defer e.DetachPersister()
	defer func() { _ = p2.Close() }()
	e.RehydrateFromPersister()
	engineTorrent(t, e, ih).AddClientPeer(seeder)

	waitFor(t, "torrent metadata", func() bool {
		torr, ok := e.GetTorrents()[ih]
		return ok && torr.Loaded
	})
	// Give the (buggy) auto-start goroutine a chance to fire.
	time.Sleep(500 * time.Millisecond)
	torr := e.GetTorrents()[ih]
	if torr.Started {
		t.Fatal("saved stopped state was overridden by AutoStart")
	}
	if torr.Downloaded != 0 {
		t.Fatalf("stopped torrent downloaded %d bytes", torr.Downloaded)
	}
}

func TestConcurrentAddStartDeleteWithRace(t *testing.T) {
	e, _ := newTestEngine(t, testConfig(t, false), filepath.Join(t.TempDir(), "db.sqlite"))
	defer e.DetachPersister()

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			hash := fmt.Sprintf("%040x", i+1)
			magnet := "magnet:?xt=urn:btih:" + hash
			if err := e.NewMagnet(magnet); err != nil {
				t.Errorf("add %s: %v", hash, err)
				return
			}
			_ = e.StartTorrent(hash)
			_ = e.StopTorrent(hash)
			_ = e.StartTorrent(hash)
			for range e.GetTorrents() { //nolint:revive // exercise range over copies
			}
			if err := e.DeleteTorrent(hash); err != nil {
				t.Errorf("delete %s: %v", hash, err)
			}
		}(i)
	}
	wg.Wait()
	if got := len(e.GetTorrents()); got != 0 {
		t.Fatalf("want 0 torrents after deletes, got %d", got)
	}
}
