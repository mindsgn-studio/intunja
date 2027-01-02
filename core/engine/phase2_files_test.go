package engine

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/anacrolix/torrent"
	"github.com/anacrolix/torrent/bencode"
	"github.com/anacrolix/torrent/metainfo"
)

// Two-file torrent, each file exactly two whole pieces (no shared piece).
func TestStartAndStopFileChangeWhatDownloads(t *testing.T) {
	dir := t.TempDir()
	aData := strings.Repeat("a", 32768)
	bData := strings.Repeat("b", 32768)
	payload := filepath.Join(dir, "payload")
	if err := os.MkdirAll(payload, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(payload, "a.bin"), []byte(aData), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(payload, "b.bin"), []byte(bData), 0o644); err != nil {
		t.Fatal(err)
	}
	info := metainfo.Info{
		Name:        "payload",
		PieceLength: 16384,
		Files: []metainfo.FileInfo{
			{Path: []string{"a.bin"}, Length: int64(len(aData))},
			{Path: []string{"b.bin"}, Length: int64(len(bData))},
		},
	}
	files := map[string]string{"a.bin": aData, "b.bin": bData}
	if err := info.GeneratePieces(func(fi metainfo.FileInfo) (io.ReadCloser, error) {
		return io.NopCloser(strings.NewReader(files[strings.Join(fi.BestPath(), "/")])), nil
	}); err != nil {
		t.Fatal(err)
	}
	infoBytes, err := bencode.Marshal(info)
	if err != nil {
		t.Fatal(err)
	}
	mi := &metainfo.MetaInfo{InfoBytes: infoBytes}
	ih := mi.HashInfoBytes().HexString()

	cfg := torrent.NewDefaultClientConfig()
	cfg.DataDir = dir
	cfg.Seed = true
	cfg.NoDHT = true
	cfg.DisableTrackers = true
	cfg.NoDefaultPortForwarding = true
	cfg.ListenHost = torrent.LoopbackListenHost
	cfg.ListenPort = 0
	cfg.DisableUTP = true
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

	e, _ := newTestEngine(t, testConfig(t, false), "")
	defer e.DetachPersister()
	if err := e.NewMagnet("magnet:?xt=urn:btih:" + ih); err != nil {
		t.Fatal(err)
	}
	engineTorrent(t, e, ih).AddClientPeer(seeder)

	findFile := func(suffix string) (path string, filePercent func() float32, completed func() int) {
		torr := e.GetTorrents()[ih]
		if torr == nil {
			return "", nil, nil
		}
		for _, f := range torr.Files {
			if strings.HasSuffix(f.Path, suffix) {
				f := f
				return f.Path, func() float32 { return e.GetTorrents()[ih].filePercent(suffix) }, func() int {
					return e.GetTorrents()[ih].fileCompleted(suffix)
				}
			}
		}
		return "", nil, nil
	}

	waitFor(t, "metadata loaded", func() bool {
		torr, ok := e.GetTorrents()[ih]
		return ok && torr.Loaded && len(torr.Files) == 2
	})
	pathB, _, _ := findFile("b.bin")
	pathA, _, _ := findFile("a.bin")
	if pathA == "" || pathB == "" {
		t.Fatalf("files not found: a=%q b=%q", pathA, pathB)
	}

	if err := e.StopFile(ih, pathB); err != nil {
		t.Fatal(err)
	}
	if err := e.StartTorrent(ih); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "file a complete", func() bool {
		_, pa, _ := findFile("a.bin")
		return pa != nil && pa() >= 100
	})
	// Overall progress counts wanted files only: stopping b must not stop the
	// torrent from reaching 100%.
	if got := e.GetTorrents()[ih].Percent; got < 100 {
		t.Fatalf("wanted-only percent = %.2f, want 100 with b stopped", got)
	}
	// Give a buggy implementation a moment to (wrongly) fetch b too.
	time.Sleep(500 * time.Millisecond)
	if got := e.GetTorrents()[ih].fileCompleted("b.bin"); got != 0 {
		t.Fatalf("stopped file b has %d completed pieces, want 0", got)
	}

	if err := e.StartFile(ih, pathB); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "file b complete after StartFile", func() bool {
		return e.GetTorrents()[ih].filePercent("b.bin") >= 100
	})
}

func (t *Torrent) filePercent(suffix string) float32 {
	for _, f := range t.Files {
		if strings.HasSuffix(f.Path, suffix) {
			return f.Percent
		}
	}
	return 0
}

func (t *Torrent) fileCompleted(suffix string) int {
	for _, f := range t.Files {
		if strings.HasSuffix(f.Path, suffix) {
			return f.Completed
		}
	}
	return 0
}
