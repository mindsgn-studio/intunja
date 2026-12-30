package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anacrolix/torrent/mse"
)

func TestSanitizeMagnetPreservesExtraParams(t *testing.T) {
	ih := strings.Repeat("ab", 20)
	in := "magnet:?xt=urn:btih:" + ih +
		"&dn=Some+Name" +
		"&tr=udp%3A%2F%2Ftracker.example%3A1337%2Fannounce" +
		"&tr=ftp%3A%2F%2Fbad.example%2Fannounce" + // dropped: unsupported scheme
		"&ws=https%3A%2F%2Fseed.example%2Ffile" +
		"&x.pe=1.2.3.4%3A6881" +
		"&so=abc123" +
		"&kt=tag1+tag2"
	out, dropped, err := SanitizeMagnet(in)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"ws=", "x.pe=", "so=", "kt=", "udp%3A%2F%2Ftracker.example", "dn=Some+Name"} {
		if !strings.Contains(out, want) {
			t.Errorf("sanitized magnet missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "bad.example") {
		t.Errorf("unsupported tracker not dropped:\n%s", out)
	}
	if len(dropped) != 1 {
		t.Errorf("dropped = %v, want 1 tracker", dropped)
	}
	// The private sanitiser used by NewMagnet must agree with the exported one.
	priv, err := sanitizeMagnet(in)
	if err != nil {
		t.Fatal(err)
	}
	if priv != out {
		t.Errorf("sanitisers disagree:\nprivate: %s\nexported: %s", priv, out)
	}
}

func TestClientConfigHonorsDisableEncryption(t *testing.T) {
	off := clientConfigFor(Config{DisableEncryption: true, DownloadDirectory: t.TempDir(), IncomingPort: 1})
	if off.CryptoProvides != mse.CryptoMethodPlaintext {
		t.Errorf("DisableEncryption=true: CryptoProvides = %v, want plaintext only", off.CryptoProvides)
	}
	on := clientConfigFor(Config{DisableEncryption: false, DownloadDirectory: t.TempDir(), IncomingPort: 1})
	if on.CryptoProvides&mse.CryptoMethodRC4 == 0 {
		t.Errorf("DisableEncryption=false: CryptoProvides = %v, want RC4 offered by default", on.CryptoProvides)
	}
}

func TestConfigValidate(t *testing.T) {
	base := Config{AutoStart: true, DownloadDirectory: "/tmp/dl", EnableUpload: true, EnableSeeding: true, IncomingPort: 50007}
	if err := base.Validate(); err != nil {
		t.Fatalf("valid config rejected: %v", err)
	}
	for name, mut := range map[string]func(*Config){
		"port zero":     func(c *Config) { c.IncomingPort = 0 },
		"port negative": func(c *Config) { c.IncomingPort = -1 },
		"port too big":  func(c *Config) { c.IncomingPort = 70000 },
		"empty dir":     func(c *Config) { c.DownloadDirectory = "" },
	} {
		c := base
		mut(&c)
		if err := c.Validate(); err == nil {
			t.Errorf("%s: Validate() = nil, want error", name)
		}
	}
}

func TestNewTorrentNilSpecReturnsErrorNotPanic(t *testing.T) {
	e, _ := newTestEngine(t, testConfig(t, false), "")
	defer e.DetachPersister()
	if err := e.NewTorrent(nil); err == nil {
		t.Fatal("NewTorrent(nil) = nil error, want error (and no panic)")
	}
	if err := e.NewTorrentFile(filepath.Join(t.TempDir(), "does-not-exist.torrent")); err == nil {
		t.Fatal("NewTorrentFile(missing) = nil error, want error")
	}
}

func TestTorrentFileAddAndRestore(t *testing.T) {
	_, ih, _, torrentPath := startSeeder(t)
	dbPath := filepath.Join(t.TempDir(), "intunja.db")
	storeDir := filepath.Join(t.TempDir(), "torrents")

	cfg := testConfig(t, false)
	cfg.TorrentStoreDirectory = storeDir
	e, p := newTestEngine(t, cfg, dbPath)
	if err := e.NewTorrentFile(torrentPath); err != nil {
		t.Fatal(err)
	}
	if _, ok := e.GetTorrents()[ih]; !ok {
		t.Fatalf("torrent %s not added from .torrent file", ih)
	}
	e.DetachPersister()
	_ = p.Close()

	rows := readRows(t, dbPath)
	if len(rows) != 1 || rows[0]["torrent_path"] == "" {
		t.Fatalf("persisted rows = %v, want 1 with torrent_path set", rows)
	}
	storedPath := rows[0]["torrent_path"]
	if _, err := os.Stat(storedPath); err != nil {
		t.Fatalf("stored torrent copy missing: %v", err)
	}

	// Remove the user's original: restore must work from the stored copy.
	if err := os.Remove(torrentPath); err != nil {
		t.Fatal(err)
	}

	cfg2 := testConfig(t, false)
	cfg2.TorrentStoreDirectory = storeDir
	e2, p2 := newTestEngine(t, cfg2, dbPath)
	defer e2.DetachPersister()
	defer func() { _ = p2.Close() }()
	e2.RehydrateFromPersister()
	if _, ok := e2.GetTorrents()[ih]; !ok {
		t.Fatalf("torrent %s not restored from stored .torrent after restart", ih)
	}
}

func readRows(t *testing.T, dbPath string) []map[string]string {
	t.Helper()
	p, err := NewPersister(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = p.Close() }()
	rows, err := p.GetAllTorrents()
	if err != nil {
		t.Fatal(err)
	}
	return rows
}
