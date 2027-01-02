package cmd

import (
	"os"
	"sort"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/mindsgn-studio/intunja/core/downloads"
	"github.com/mindsgn-studio/intunja/core/engine"
	"github.com/mindsgn-studio/intunja/core/settings"
)

// fakeEngine is a small fake of the shared downloads manager used by model
// unit tests. It records actions and keeps the rows the TUI polls.
type fakeEngine struct {
	rows        map[string]*downloads.Row
	started     []string
	stopped     []string
	deleted     []string
	magnet      string
	torrentFile string
	settings    settings.Settings
}

func newFakeEngine() *fakeEngine {
	return &fakeEngine{
		rows:     map[string]*downloads.Row{},
		settings: settings.Defaults("/tmp/intunja-downloads"),
	}
}

func (f *fakeEngine) Poll() ([]downloads.Row, []downloads.Event) {
	rows := make([]downloads.Row, 0, len(f.rows))
	for _, r := range f.rows {
		rows = append(rows, *r)
	}
	sort.Slice(rows, func(i, j int) bool {
		a, b := strings.ToLower(rows[i].Name), strings.ToLower(rows[j].Name)
		if a == b {
			return rows[i].InfoHash < rows[j].InfoHash
		}
		return a < b
	})
	return rows, nil
}

func (f *fakeEngine) Settings() settings.Settings { return f.settings }

func (f *fakeEngine) AddMagnet(rawURI, destination string) (downloads.Row, error) {
	clean, _, err := engine.SanitizeMagnet(rawURI)
	if err != nil {
		return downloads.Row{}, &downloads.Error{Code: downloads.CodeInvalidSourceDetail, Detail: err.Error()}
	}
	f.magnet = clean
	ih := strings.ToUpper(strings.TrimPrefix(clean, "magnet:?xt=urn:btih:"))
	ih = strings.ToLower(ih)
	if len(ih) > 40 {
		ih = ih[:40]
	}
	r := downloads.Row{
		InfoHash:    ih,
		Name:        clean,
		Destination: destination,
		Status:      downloads.StatusDownloading,
		Started:     true,
	}
	f.rows[ih] = &r
	return r, nil
}

func (f *fakeEngine) AddTorrentFile(path, destination string) (downloads.Row, error) {
	if _, err := os.Stat(path); err != nil {
		return downloads.Row{}, &downloads.Error{Code: downloads.CodeInvalidSourceNoFile, Err: err}
	}
	f.torrentFile = path
	ih := "cccccccccccccccccccccccccccccccccccccccc"
	r := downloads.Row{
		InfoHash:    ih,
		Name:        "torrent-file",
		Destination: destination,
		Status:      downloads.StatusDownloading,
		Started:     true,
	}
	f.rows[ih] = &r
	return r, nil
}

func (f *fakeEngine) Start(ih string) error {
	r, ok := f.rows[ih]
	if !ok {
		return downloads.ErrNotFound
	}
	f.started = append(f.started, ih)
	r.Started = true
	r.Queued = false
	r.Status = downloads.StatusDownloading
	return nil
}

func (f *fakeEngine) Stop(ih string) error {
	r, ok := f.rows[ih]
	if !ok {
		return downloads.ErrNotFound
	}
	f.stopped = append(f.stopped, ih)
	r.Started = false
	r.Status = downloads.StatusPaused
	return nil
}

func (f *fakeEngine) Delete(ih string, deleteFiles bool) error {
	if _, ok := f.rows[ih]; !ok {
		return downloads.ErrNotFound
	}
	f.deleted = append(f.deleted, ih)
	delete(f.rows, ih)
	return nil
}

func (f *fakeEngine) Destination(ih string) string {
	if r, ok := f.rows[ih]; ok {
		return r.Destination
	}
	return ""
}

func (f *fakeEngine) Magnet(ih string) string {
	if r, ok := f.rows[ih]; ok {
		return r.Magnet
	}
	return ""
}

func twoTorrentFake() *fakeEngine {
	f := newFakeEngine()
	f.rows["aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"] = &downloads.Row{
		InfoHash: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", Name: "alpha", Loaded: true, Percent: 10,
		Status: downloads.StatusDownloading, Started: true,
	}
	f.rows["bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"] = &downloads.Row{
		InfoHash: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", Name: "beta", Loaded: true, Percent: 20,
		Status: downloads.StatusDownloading, Started: true,
	}
	return f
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
	_ = updateModel(t, m, keyMsg("s"))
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
	_ = updateModel(t, m, keyMsg("d"))
	want := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	if len(fake.deleted) != 1 || fake.deleted[0] != want {
		t.Fatalf("deleted = %v, want [%s] after confirmation", fake.deleted, want)
	}
}
