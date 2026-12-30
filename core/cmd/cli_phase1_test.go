package cmd

import (
	"testing"

	"github.com/anacrolix/torrent"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/mindsgn-studio/intunja/core/engine"
)

type fakeEngine struct {
	torrents    map[string]*engine.Torrent
	started     []string
	stopped     []string
	deleted     []string
	magnet      string
	torrentFile string
}

func (f *fakeEngine) Config() engine.Config                   { return engine.Config{} }
func (f *fakeEngine) Configure(engine.Config) error           { return nil }
func (f *fakeEngine) NewMagnet(s string) error                { f.magnet = s; return nil }
func (f *fakeEngine) NewTorrentFile(s string) error           { f.torrentFile = s; return nil }
func (f *fakeEngine) NewTorrent(*torrent.TorrentSpec) error   { return nil }
func (f *fakeEngine) GetTorrents() map[string]*engine.Torrent { return f.torrents }
func (f *fakeEngine) StartTorrent(ih string) error            { f.started = append(f.started, ih); return nil }
func (f *fakeEngine) StopTorrent(ih string) error             { f.stopped = append(f.stopped, ih); return nil }
func (f *fakeEngine) DeleteTorrent(ih string) error           { f.deleted = append(f.deleted, ih); return nil }
func (f *fakeEngine) StartFile(string, string) error          { return nil }
func (f *fakeEngine) StopFile(string, string) error           { return nil }
func (f *fakeEngine) AttachPersister(*engine.Persister)       {}
func (f *fakeEngine) DetachPersister()                        {}
func (f *fakeEngine) RehydrateFromPersister()                 {}

func twoTorrentFake() *fakeEngine {
	return &fakeEngine{torrents: map[string]*engine.Torrent{
		"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa": {InfoHash: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", Name: "alpha", Loaded: true, Percent: 10},
		"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb": {InfoHash: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", Name: "beta", Loaded: true, Percent: 20},
	}}
}

func keyMsg(s string) tea.KeyMsg {
	switch s {
	case "down":
		return tea.KeyMsg{Type: tea.KeyDown}
	case "up":
		return tea.KeyMsg{Type: tea.KeyUp}
	default:
		return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
	}
}

func updateModel(t *testing.T, m Model, msg tea.Msg) Model {
	t.Helper()
	next, _ := m.Update(msg)
	model, ok := next.(Model)
	if !ok {
		t.Fatalf("Update returned %T, want Model", next)
	}
	return model
}

func TestUpdateSetsRowsBeforeView(t *testing.T) {
	fake := twoTorrentFake()
	m := NewModel(fake)
	m = updateModel(t, m, tickMsg{})
	// Rows must be set by Update (tick), not only as a side effect of View.
	if got := len(m.mainTable.Rows()); got != 2 {
		t.Fatalf("after tick Update, table rows = %d, want 2", got)
	}
}

func TestSelectedRowIsActedOn(t *testing.T) {
	fake := twoTorrentFake()
	m := NewModel(fake)
	m = updateModel(t, m, tickMsg{})
	m = updateModel(t, m, keyMsg("down")) // select "beta" (sorted by name)
	m = updateModel(t, m, keyMsg("s"))
	want := "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	if len(fake.started) != 1 || fake.started[0] != want {
		t.Fatalf("started = %v, want [%s]", fake.started, want)
	}
}

func TestDeleteRequiresConfirmation(t *testing.T) {
	fake := twoTorrentFake()
	m := NewModel(fake)
	m = updateModel(t, m, tickMsg{})
	m = updateModel(t, m, keyMsg("d"))
	if len(fake.deleted) != 0 {
		t.Fatalf("delete happened on first press: %v", fake.deleted)
	}
	m = updateModel(t, m, keyMsg("d"))
	want := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	if len(fake.deleted) != 1 || fake.deleted[0] != want {
		t.Fatalf("deleted = %v, want [%s] after confirmation", fake.deleted, want)
	}
}
