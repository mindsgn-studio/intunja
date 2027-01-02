package cmd

import (
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/mindsgn-studio/intunja/core/downloads"
	"github.com/mindsgn-studio/intunja/core/settings"
)

func tickedModel(t *testing.T, fake *fakeEngine) Model {
	t.Helper()
	m := updateModel(t, NewModel(fake), tickMsg{})
	return m
}

func TestViewsRender(t *testing.T) {
	fake := twoTorrentFake()
	// Give the fake a config to render.
	m := tickedModel(t, fake)

	if out := m.View(); !strings.Contains(out, "alpha") || !strings.Contains(out, "beta") {
		t.Errorf("main view missing torrent names:\n%s", out)
	}

	mDetails := updateModel(t, m, keyMsg("enter"))
	if out := mDetails.View(); !strings.Contains(out, "Torrent Details") {
		t.Errorf("details view:\n%s", out)
	}

	mSettings := updateModel(t, m, keyMsg("c"))
	if out := mSettings.View(); !strings.Contains(out, "Configuration") {
		t.Errorf("settings view:\n%s", out)
	}
	mBack := updateModel(t, mSettings, tea.KeyMsg{Type: tea.KeyEscape})
	if mBack.currentView != viewMain {
		t.Errorf("esc from settings: view = %v, want main", mBack.currentView)
	}

	mInput := updateModel(t, m, keyMsg("m"))
	if out := mInput.View(); !strings.Contains(out, "magnet") {
		t.Errorf("input view:\n%s", out)
	}
	if cmd := m.Init(); cmd == nil {
		t.Error("Init() returned nil cmd")
	}
}

func TestEmptyMainViewAndQuit(t *testing.T) {
	m := NewModel(newFakeEngine())
	m = updateModel(t, m, tickMsg{})
	if out := m.View(); !strings.Contains(out, "No active torrents") {
		t.Errorf("empty view:\n%s", out)
	}
	_, cmd := m.Update(keyMsg("q"))
	if cmd == nil {
		t.Error("'q' should return a quit cmd")
	}
	// Navigation with no torrents must not panic.
	_ = updateModel(t, m, keyMsg("down"))
	_ = updateModel(t, m, keyMsg("up"))
	_ = updateModel(t, m, keyMsg("s"))
	_ = updateModel(t, m, keyMsg("d"))
}

func TestHandleInputModeMagnetAndTorrentFile(t *testing.T) {
	fake := twoTorrentFake()
	m := tickedModel(t, fake)

	submit := func(prompt, value string) Model {
		mm := updateModel(t, m, keyMsg("m")) // enter input mode
		mm.inputPrompt = prompt
		mm.textInput.SetValue(value)
		return updateModel(t, mm, tea.KeyMsg{Type: tea.KeyEnter})
	}

	// Valid magnet.
	good := "magnet:?xt=urn:btih:" + strings.Repeat("ab", 20)
	got := submit("Enter magnet URI:", good)
	if fake.magnet == "" {
		t.Error("valid magnet was not passed to engine")
	}
	if got.inputMode {
		t.Error("input mode should close after successful magnet add")
	}

	// Invalid magnet: stays in input mode with error.
	fake.magnet = ""
	bad := submit("Enter magnet URI:", "not-a-magnet")
	if !bad.inputMode {
		t.Error("invalid magnet should keep input mode open")
	}
	if fake.magnet != "" {
		t.Error("invalid magnet reached engine")
	}

	// Empty input: error, stays open.
	empty := submit("Enter magnet URI:", "   ")
	if !empty.inputMode {
		t.Error("empty input should keep input mode open")
	}

	// Esc cancels without calling the engine.
	mEsc := updateModel(t, m, keyMsg("m"))
	mEsc = updateModel(t, mEsc, tea.KeyMsg{Type: tea.KeyEscape})
	if mEsc.inputMode {
		t.Error("esc should exit input mode")
	}

	// Torrent file: missing file errors, existing file is added.
	dir := t.TempDir()
	torrentFile := filepath.Join(dir, "x.torrent")
	if err := os.WriteFile(torrentFile, []byte("fake"), 0o644); err != nil {
		t.Fatal(err)
	}
	submit("Enter .torrent file path:", torrentFile)
	if fake.torrentFile == "" {
		t.Error(".torrent path was not passed to engine")
	}
	missing := submit("Enter .torrent file path:", filepath.Join(dir, "missing.torrent"))
	if missing.inputMode != true {
		t.Error("missing torrent file should keep input mode open")
	}
}

func TestKeyPressBranches(t *testing.T) {
	fake := twoTorrentFake()
	m := tickedModel(t, fake)

	m = updateModel(t, m, keyMsg("a")) // add-file prompt
	if !m.inputMode {
		t.Error("'a' should enter input mode")
	}
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyEscape})

	m = updateModel(t, m, keyMsg("down"))
	m = updateModel(t, m, keyMsg("up"))
	if m.selectedIdx != 0 {
		t.Errorf("after down+up selectedIdx = %d, want 0", m.selectedIdx)
	}

	m = updateModel(t, m, keyMsg("p")) // pause first (alpha)
	if len(fake.stopped) != 1 || fake.stopped[0] != "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" {
		t.Errorf("stopped = %v", fake.stopped)
	}

	// Delete confirmation cancels on another key.
	m = updateModel(t, m, keyMsg("d"))
	m = updateModel(t, m, keyMsg("s")) // any other key cancels pending delete
	m = updateModel(t, m, keyMsg("d")) // first press again: still no delete
	if len(fake.deleted) != 0 {
		t.Errorf("delete fired without confirmation: %v", fake.deleted)
	}
}

func TestFormatBytesAndTruncate(t *testing.T) {
	cases := map[int64]string{
		0: "0 B", 512: "512 B", 1024: "1.0 KiB", 1024 * 1024: "1.0 MiB",
	}
	for in, want := range cases {
		if got := formatBytes(in); got != want {
			t.Errorf("formatBytes(%d) = %q, want %q", in, got, want)
		}
	}
	if got := truncate("short", 40); got != "short" {
		t.Errorf("truncate short = %q", got)
	}
	if got := truncate(strings.Repeat("x", 50), 40); len(got) != 40 || !strings.HasSuffix(got, "...") {
		t.Errorf("truncate long = %q (len %d)", got, len(got))
	}
}

func TestUpdateWindowSizeAndTyping(t *testing.T) {
	m := tickedModel(t, twoTorrentFake())
	m = updateModel(t, m, tea.WindowSizeMsg{Width: 120, Height: 40})
	if m.width != 120 || m.height != 40 {
		t.Errorf("size = %dx%d, want 120x40", m.width, m.height)
	}
	m = updateModel(t, m, keyMsg("m"))
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("ab")})
	if got := m.textInput.Value(); got != "ab" {
		t.Errorf("typed value = %q, want ab", got)
	}
}

func TestRunRejectsLockedDataDir(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "config.json")
	m, err := downloads.New(downloads.Config{
		SettingsPath: configPath,
		DBPath:       filepath.Join(dir, "intunja.db"),
		TorrentDir:   filepath.Join(dir, "torrents"),
		DownloadDir:  filepath.Join(dir, "downloads"),
		LoopbackOnly: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = m.Close() }()
	if err := Run(configPath, "test"); err == nil {
		t.Fatal("Run with a locked data directory should error before starting the TUI")
	}
}

// TestTUIWithSharedManager drives the model against the real shared manager:
// queue limit, pause promoting the next torrent, duplicate add and delete.
func TestTUIWithSharedManager(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "config.json")

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()

	s := settings.Defaults(filepath.Join(dir, "downloads"))
	s.IncomingPort = port
	s.MaxConcurrent = 1
	data, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(configPath, data, 0o600); err != nil {
		t.Fatal(err)
	}

	mgr, err := downloads.New(downloads.Config{
		SettingsPath: configPath,
		DBPath:       filepath.Join(dir, "intunja.db"),
		TorrentDir:   filepath.Join(dir, "torrents"),
		DownloadDir:  filepath.Join(dir, "downloads"),
		LoopbackOnly: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = mgr.Close() }()

	m := newModel(mgr, "test")
	m = updateModel(t, m, tickMsg{})
	if out := m.View(); !strings.Contains(out, "No active torrents") {
		t.Fatalf("empty view:\n%s", out)
	}

	hash1 := strings.Repeat("1", 40)
	hash2 := strings.Repeat("2", 40)
	submit := func(m Model, uri string) Model {
		m = updateModel(t, m, keyMsg("m"))
		m.textInput.SetValue(uri)
		return updateModel(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	}
	mag := func(hash string) string { return "magnet:?xt=urn:btih:" + hash }

	m = submit(m, mag(hash1))
	m = submit(m, mag(hash2))

	rows, _ := mgr.Poll()
	byHash := map[string]downloads.Row{}
	for _, r := range rows {
		byHash[r.InfoHash] = r
	}
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want 2", len(rows))
	}
	if !byHash[hash1].Started || byHash[hash1].Queued {
		t.Fatalf("first torrent should be active: %+v", byHash[hash1])
	}
	if byHash[hash2].Started || !byHash[hash2].Queued || byHash[hash2].Status != downloads.StatusQueued {
		t.Fatalf("second torrent should be queued: %+v", byHash[hash2])
	}
	if out := m.View(); !strings.Contains(out, "Queued") || !strings.Contains(out, "infohash:1111") || !strings.Contains(out, "infohash:2222") {
		t.Fatalf("main view missing torrents/status:\n%s", out)
	}

	// Duplicate add stays in input mode with an error.
	m = submit(m, mag(hash1))
	if !m.inputMode {
		t.Error("duplicate magnet should keep input mode open")
	}
	if !strings.Contains(m.statusMsg, "already") {
		t.Errorf("duplicate status = %q, want translated duplicate message", m.statusMsg)
	}
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyEscape})

	// Pausing the active torrent promotes the queued one (FIFO).
	m = updateModel(t, m, keyMsg("p"))
	rows, _ = mgr.Poll()
	byHash = map[string]downloads.Row{}
	for _, r := range rows {
		byHash[r.InfoHash] = r
	}
	if byHash[hash1].Started {
		t.Fatalf("paused torrent still active: %+v", byHash[hash1])
	}
	if !byHash[hash2].Started || byHash[hash2].Queued {
		t.Fatalf("queued torrent not promoted after pause: %+v", byHash[hash2])
	}

	// Details and settings views render shared manager data.
	m = updateModel(t, m, keyMsg("enter"))
	if out := m.View(); !strings.Contains(out, "Torrent Details") || !strings.Contains(out, "Destination") {
		t.Fatalf("details view:\n%s", out)
	}
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyEscape})
	m = updateModel(t, m, keyMsg("c"))
	if out := m.View(); !strings.Contains(out, s.DownloadDir) {
		t.Fatalf("settings view missing download dir:\n%s", out)
	}
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyEscape})

	// Delete the first torrent after confirmation.
	m = updateModel(t, m, keyMsg("up")) // select first torrent
	m = updateModel(t, m, keyMsg("d"))
	m = updateModel(t, m, keyMsg("d"))
	if rows, _ := mgr.Poll(); len(rows) != 1 {
		t.Fatalf("rows after delete = %d, want 1", len(rows))
	}

	// The re-added torrent waits behind the active one because the limit is 1.
	m = submit(m, mag(hash1))
	if m.inputMode {
		t.Error("re-adding a deleted torrent should succeed")
	}
	rows, _ = mgr.Poll()
	byHash = map[string]downloads.Row{}
	for _, r := range rows {
		byHash[r.InfoHash] = r
	}
	if byHash[hash1].Started || !byHash[hash1].Queued {
		t.Fatalf("re-added torrent should be queued behind the active one: %+v", byHash[hash1])
	}
}

func TestResolvePathsExplicit(t *testing.T) {
	p := resolvePaths(filepath.Join(t.TempDir(), "cfg", "my.json"))
	if filepath.Base(p.DBPath) != "intunja.db" {
		t.Errorf("DBPath = %q", p.DBPath)
	}
	if !filepath.IsAbs(p.DownloadDirectory) {
		t.Errorf("DownloadDirectory = %q, want absolute", p.DownloadDirectory)
	}
	def := resolvePaths("")
	if def.ConfigPath == "" || filepath.IsAbs(def.ConfigPath) == false {
		t.Errorf("default ConfigPath = %q", def.ConfigPath)
	}
}
