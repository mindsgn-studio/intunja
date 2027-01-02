package downloads

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/anacrolix/torrent"
	"github.com/anacrolix/torrent/bencode"
	"github.com/anacrolix/torrent/metainfo"
	"github.com/mindsgn-studio/intunja/core/settings"
)

func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port
}

type paths struct {
	settings string
	db       string
	torrents string
	download string
}

func newPaths(t *testing.T) paths {
	t.Helper()
	dir := t.TempDir()
	return paths{
		settings: filepath.Join(dir, "settings.json"),
		db:       filepath.Join(dir, "intunja.db"),
		torrents: filepath.Join(dir, "torrents"),
		download: filepath.Join(dir, "downloads"),
	}
}

func writeTestSettings(t *testing.T, p paths, maxConcurrent int) {
	t.Helper()
	writeTestSettingsWithDir(t, p, p.download, maxConcurrent)
}

func writeTestSettingsWithDir(t *testing.T, p paths, downloadDir string, maxConcurrent int) {
	t.Helper()
	s := settings.Defaults(downloadDir)
	s.IncomingPort = freePort(t)
	s.MaxConcurrent = maxConcurrent
	s.EnableSeeding = true
	s.CloseToTray = true
	s.Notifications = true
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p.settings, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func newTestManager(t *testing.T, p paths, maxConcurrent int) *Manager {
	t.Helper()
	writeTestSettings(t, p, maxConcurrent)
	m, err := New(Config{
		SettingsPath: p.settings,
		DBPath:       p.db,
		TorrentDir:   p.torrents,
		DownloadDir:  p.download,
		LoopbackOnly: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Close() })
	return m
}

const hashA = "0123456789abcdef0123456789abcdef01234567"
const hashB = "89abcdef0123456789abcdef0123456789abcdef"

func magnet(ih string) string { return "magnet:?xt=urn:btih:" + ih }

func TestManagerAddValidateDuplicateAndPersist(t *testing.T) {
	p := newPaths(t)
	m := newTestManager(t, p, 3)

	if _, err := m.AddMagnet("not a magnet", ""); !errors.Is(err, ErrInvalid) {
		t.Fatalf("invalid magnet error = %v, want ErrInvalid", err)
	}
	var typed *Error
	if _, err := m.AddMagnet("not a magnet", ""); !errors.As(err, &typed) || typed.Code != CodeInvalidSourceDetail {
		t.Fatalf("invalid magnet error = %v, want typed CodeInvalidSourceDetail", err)
	}
	row, err := m.AddMagnet(magnet(hashA), "")
	if err != nil {
		t.Fatal(err)
	}
	if row.InfoHash != hashA || !row.Started || row.Status != StatusFetching || row.Destination != p.download {
		t.Fatalf("unexpected row: %+v", row)
	}
	if _, err := m.AddMagnet(magnet(hashA), ""); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("duplicate error = %v, want ErrDuplicate", err)
	}
	if got := len(m.Snapshot()); got != 1 {
		t.Fatalf("snapshot len = %d, want 1", got)
	}
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}

	// Reopen with the same files: torrent is restored and still started.
	writeTestSettings2 := m.Settings()
	_ = writeTestSettings2
	m2, err := New(Config{
		SettingsPath: p.settings,
		DBPath:       p.db,
		TorrentDir:   p.torrents,
		DownloadDir:  p.download,
		LoopbackOnly: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = m2.Close() }()
	rows := m2.Snapshot()
	if len(rows) != 1 || rows[0].InfoHash != hashA || rows[0].Status != StatusFetching || !rows[0].Started {
		t.Fatalf("restored rows = %+v", rows)
	}
	if rows[0].Magnet != magnet(hashA) {
		t.Fatalf("restored magnet = %q", rows[0].Magnet)
	}
	if err := m2.Delete(hashA, false); err != nil {
		t.Fatal(err)
	}
	if len(m2.Snapshot()) != 0 {
		t.Fatal("torrent still present after delete")
	}
}

func TestManagerQueueLimitAndRestart(t *testing.T) {
	p := newPaths(t)
	m := newTestManager(t, p, 1)
	first, err := m.AddMagnet(magnet(hashA), "")
	if err != nil {
		t.Fatal(err)
	}
	if !first.Started || first.Queued {
		t.Fatalf("first row = %+v, want active", first)
	}
	second, err := m.AddMagnet(magnet(hashB), "")
	if err != nil {
		t.Fatal(err)
	}
	if second.Started || !second.Queued || second.Status != StatusQueued {
		t.Fatalf("second row = %+v, want queued", second)
	}
	if err := m.Start(hashB); !errors.Is(err, ErrQueueFull) {
		t.Fatalf("start second while full = %v, want ErrQueueFull", err)
	}
	// Pausing the active torrent starts the next queued one.
	if err := m.Stop(hashA); err != nil {
		t.Fatal(err)
	}
	rows := m.Snapshot()
	byHash := map[string]Row{}
	for _, r := range rows {
		byHash[r.InfoHash] = r
	}
	if byHash[hashA].Started || byHash[hashA].Status != StatusPaused {
		t.Fatalf("first after stop = %+v", byHash[hashA])
	}
	if !byHash[hashB].Started || byHash[hashB].Queued {
		t.Fatalf("second after stop = %+v", byHash[hashB])
	}

	// Queue only one again, then restart: the queued one must not start.
	if err := m.Stop(hashB); err != nil {
		t.Fatal(err)
	}
	if err := m.Start(hashA); err != nil {
		t.Fatalf("start paused first: %v", err)
	}
	if _, err := m.AddMagnet(magnet(hashB), ""); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("duplicate error = %v", err)
	}
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}

	m2, err := New(Config{
		SettingsPath: p.settings,
		DBPath:       p.db,
		TorrentDir:   p.torrents,
		DownloadDir:  p.download,
		LoopbackOnly: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = m2.Close() }()
	rows = m2.Snapshot()
	byHash = map[string]Row{}
	for _, r := range rows {
		byHash[r.InfoHash] = r
	}
	if len(rows) != 2 {
		t.Fatalf("restored %d rows, want 2", len(rows))
	}
	if !byHash[hashA].Started || byHash[hashB].Started {
		t.Fatalf("restored states: A=%+v B=%+v", byHash[hashA], byHash[hashB])
	}
	// Deleting the active torrent promotes the paused one only if it was
	// queued; a user pause stays paused. So pause B is not queued now.
	if err := m2.Stop(hashA); err != nil {
		t.Fatal(err)
	}
	if m2.Snapshot()[0].Started && len(m2.Snapshot()) == 1 {
		// The remaining row B was deliberately paused, so it must stay paused.
		for _, r := range m2.Snapshot() {
			if r.InfoHash == hashB && r.Started {
				t.Fatal("deliberately paused torrent was restarted")
			}
		}
	}

	// A queued torrent survives a restart as queued and starts when a slot frees.
	p2 := newPaths(t)
	m3 := newTestManager(t, p2, 1)
	if _, err := m3.AddMagnet(magnet(hashA), ""); err != nil {
		t.Fatal(err)
	}
	if _, err := m3.AddMagnet(magnet(hashB), ""); err != nil {
		t.Fatal(err)
	}
	_ = m3.Close()
	m4, err := New(Config{
		SettingsPath: p2.settings,
		DBPath:       p2.db,
		TorrentDir:   p2.torrents,
		DownloadDir:  p2.download,
		LoopbackOnly: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = m4.Close() }()
	byHash = map[string]Row{}
	for _, r := range m4.Snapshot() {
		byHash[r.InfoHash] = r
	}
	if !byHash[hashA].Started || byHash[hashB].Started || !byHash[hashB].Queued {
		t.Fatalf("restored queue: A=%+v B=%+v", byHash[hashA], byHash[hashB])
	}
	if err := m4.Delete(hashA, false); err != nil {
		t.Fatal(err)
	}
	rows = m4.Snapshot()
	if len(rows) != 1 || rows[0].InfoHash != hashB || !rows[0].Started || rows[0].Queued {
		t.Fatalf("queued torrent not promoted after delete: %+v", rows)
	}
}

func TestManagerApplySettings(t *testing.T) {
	p := newPaths(t)
	m := newTestManager(t, p, 2)
	next := m.Settings()
	newDir := filepath.Join(t.TempDir(), "newdl")
	next.DownloadDir = newDir
	next.MaxConcurrent = 1
	next.MaxDownloadRateKBps = 256
	next.MaxUploadRateKBps = 128
	next.Theme = settings.ThemeDark
	next.Notifications = false
	if err := m.ApplySettings(next); err != nil {
		t.Fatal(err)
	}
	got := m.Settings()
	if got.DownloadDir != newDir || got.MaxConcurrent != 1 || got.MaxDownloadRateKBps != 256 || got.Theme != settings.ThemeDark || got.Notifications {
		t.Fatalf("applied settings = %+v", got)
	}
	if _, err := os.Stat(newDir); err != nil {
		t.Fatalf("new download dir missing: %v", err)
	}
	// Invalid settings are rejected without changing the stored ones.
	bad := got
	bad.MaxConcurrent = 0
	if err := m.ApplySettings(bad); err == nil {
		t.Fatal("invalid settings accepted")
	}
	if m.Settings().MaxConcurrent != 1 {
		t.Fatalf("settings changed after failed apply: %+v", m.Settings())
	}
}

func startSeeder(t *testing.T) (*torrent.Client, string, string, string) {
	t.Helper()
	dir := t.TempDir()
	content := strings.Repeat("hello, intunja\n", 4096)
	if err := os.WriteFile(filepath.Join(dir, "greeting"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	info := metainfo.Info{Name: "greeting", PieceLength: 16384, Length: int64(len(content))}
	if err := info.GeneratePieces(func(metainfo.FileInfo) (io.ReadCloser, error) {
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
	if err := mi.Write(f); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return seeder, ih, magnet(ih), torrentPath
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

func TestManagerLocalTransferNotificationsAndDeleteFiles(t *testing.T) {
	seeder, ih, mag, _ := startSeeder(t)
	p := newPaths(t)
	m := newTestManager(t, p, 2)
	dest := filepath.Join(t.TempDir(), "custom")
	if _, err := m.AddMagnet(mag, dest); err != nil {
		t.Fatal(err)
	}
	var events []Event
	waitFor(t, "local download complete", func() bool {
		if err := m.eng.AddClientPeer(ih, seeder); err != nil {
			t.Logf("add peer: %v", err)
		}
		rows, evs := m.Poll()
		events = append(events, evs...)
		if len(rows) == 0 || rows[0].Percent < 100 {
			return false
		}
		b, err := os.ReadFile(filepath.Join(dest, "greeting"))
		return err == nil && len(b) == 61440
	})
	count := 0
	for _, ev := range events {
		if ev.Kind == EventCompleted && ev.InfoHash == ih {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("completion events = %d, want 1", count)
	}
	// Polling again must not repeat the completion event.
	_, evs := m.Poll()
	for _, ev := range evs {
		if ev.Kind == EventCompleted {
			t.Fatalf("duplicate completion event: %+v", ev)
		}
	}
	if err := m.Delete(ih, true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dest, "greeting")); !os.IsNotExist(err) {
		t.Fatalf("downloaded file still exists after Delete(true): %v", err)
	}
}

func TestManagerAddTorrentFile(t *testing.T) {
	p := newPaths(t)
	m := newTestManager(t, p, 2)
	if _, err := m.AddTorrentFile("/tmp/does-not-exist.torrent", ""); !errors.Is(err, ErrInvalid) {
		t.Fatalf("missing file error = %v, want ErrInvalid", err)
	}
	_, ih, _, torrentPath := startSeeder(t)
	row, err := m.AddTorrentFile(torrentPath, "")
	if err != nil {
		t.Fatal(err)
	}
	if row.InfoHash != ih || row.Status != StatusDownloading || !row.Started || !row.Loaded {
		t.Fatalf("torrent file row = %+v", row)
	}
	if _, err := m.AddTorrentFile(torrentPath, ""); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("duplicate torrent file error = %v, want ErrDuplicate", err)
	}
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	// Reopen: the stored .torrent file restores the torrent.
	m2, err := New(Config{
		SettingsPath: p.settings,
		DBPath:       p.db,
		TorrentDir:   p.torrents,
		DownloadDir:  p.download,
		LoopbackOnly: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = m2.Close() }()
	rows := m2.Snapshot()
	if len(rows) != 1 || rows[0].InfoHash != ih || !rows[0].Loaded || !rows[0].Started {
		t.Fatalf("restored torrent file rows = %+v", rows)
	}
}

// A persisted download directory that can no longer be used (deleted volume,
// permission denied, replaced by a file, made read-only) must not stop the
// app from starting: the manager falls back to the default download
// directory (the user's Downloads/Intunja, passed as Config.DownloadDir)
// and persists the fallback so the next launch starts cleanly too.
func TestManagerFallsBackWhenDownloadDirUnusable(t *testing.T) {
	cases := map[string]func(t *testing.T) string{
		"parent is a file": func(t *testing.T) string {
			// Hermetic stand-in for /Volumes/Torrents: MkdirAll fails
			// with "not a directory" just as it fails with
			// "permission denied" on an unmounted volume.
			f := filepath.Join(t.TempDir(), "not-a-dir")
			if err := os.WriteFile(f, []byte("x"), 0o600); err != nil {
				t.Fatal(err)
			}
			return filepath.Join(f, "Torrents")
		},
		"path is a file": func(t *testing.T) string {
			f := filepath.Join(t.TempDir(), "downloads")
			if err := os.WriteFile(f, []byte("x"), 0o600); err != nil {
				t.Fatal(err)
			}
			return f
		},
		"read-only directory": func(t *testing.T) string {
			if os.Geteuid() == 0 {
				t.Skip("root can write to a read-only directory")
			}
			d := t.TempDir()
			if err := os.Chmod(d, 0o555); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(d, 0o755) })
			return d
		},
	}
	for name, makeBadDir := range cases {
		t.Run(name, func(t *testing.T) {
			p := newPaths(t)
			writeTestSettingsWithDir(t, p, makeBadDir(t), 2)
			m, err := New(Config{
				SettingsPath: p.settings,
				DBPath:       p.db,
				TorrentDir:   p.torrents,
				DownloadDir:  p.download,
				LoopbackOnly: true,
			})
			if err != nil {
				t.Fatalf("New() with unusable download dir = %v, want fallback to default", err)
			}
			defer func() { _ = m.Close() }()
			if got := m.Settings().DownloadDir; got != p.download {
				t.Fatalf("DownloadDir = %q, want fallback %q", got, p.download)
			}
			if info, err := os.Stat(p.download); err != nil || !info.IsDir() {
				t.Fatalf("fallback dir not created: info=%v err=%v", info, err)
			}
			// The fallback is persisted: the settings file on disk now
			// points at the default, not the unusable directory.
			raw, err := os.ReadFile(p.settings)
			if err != nil {
				t.Fatal(err)
			}
			var saved settings.Settings
			if err := json.Unmarshal(raw, &saved); err != nil {
				t.Fatal(err)
			}
			if saved.DownloadDir != p.download {
				t.Fatalf("persisted DownloadDir = %q, want %q", saved.DownloadDir, p.download)
			}
			// New torrents are stored under the fallback directory.
			row, err := m.AddMagnet(magnet(hashA), "")
			if err != nil {
				t.Fatal(err)
			}
			if row.Destination != p.download {
				t.Fatalf("row destination = %q, want %q", row.Destination, p.download)
			}
		})
	}
}

// A download directory that was deleted but whose parent still exists is
// recreated in place instead of silently moving downloads to the default.
func TestManagerRecreatesDeletedDownloadDir(t *testing.T) {
	p := newPaths(t)
	custom := filepath.Join(t.TempDir(), "gone", "dl")
	writeTestSettingsWithDir(t, p, custom, 2)
	m, err := New(Config{
		SettingsPath: p.settings,
		DBPath:       p.db,
		TorrentDir:   p.torrents,
		DownloadDir:  p.download,
		LoopbackOnly: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = m.Close() }()
	if got := m.Settings().DownloadDir; got != custom {
		t.Fatalf("DownloadDir = %q, want recreated custom %q", got, custom)
	}
	if info, err := os.Stat(custom); err != nil || !info.IsDir() {
		t.Fatalf("deleted dir not recreated: info=%v err=%v", info, err)
	}
}

// Choosing an unusable directory explicitly in Settings is a user error the
// UI can report, so ApplySettings still rejects it (unlike startup) and
// keeps the previously working settings.
func TestManagerApplySettingsRejectsUnusableDownloadDir(t *testing.T) {
	p := newPaths(t)
	m := newTestManager(t, p, 2)
	f := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(f, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	next := m.Settings()
	next.DownloadDir = filepath.Join(f, "dl")
	if err := m.ApplySettings(next); err == nil {
		t.Fatal("ApplySettings accepted an unusable download directory")
	}
	if got := m.Settings().DownloadDir; got != p.download {
		t.Fatalf("DownloadDir after rejected apply = %q, want unchanged %q", got, p.download)
	}
}
