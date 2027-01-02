// Package downloads wraps the core torrent engine for the desktop app. It
// validates and de-duplicates additions, enforces the concurrent download
// limit with a persisted queue, maps engine state to UI rows, and exposes
// file selection, removal and settings reconfiguration.
package downloads

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/anacrolix/torrent"
	"github.com/anacrolix/torrent/metainfo"
	"github.com/mindsgn-studio/intunja/core/engine"
	"github.com/mindsgn-studio/intunja/core/settings"
)

// Status values shown in the UI.
const (
	StatusQueued      = "Queued"
	StatusFetching    = "Fetching metadata"
	StatusDownloading = "Downloading"
	StatusSeeding     = "Seeding"
	StatusCompleted   = "Completed"
	StatusPaused      = "Paused"
)

// EventKind identifies manager notifications.
const (
	EventCompleted = "completed"
)

// Event is a manager notification for the desktop shell (system notifications).
type Event struct {
	Kind     string
	InfoHash string
	Name     string
}

// Row is the desktop view of a torrent.
type Row struct {
	InfoHash     string
	Name         string
	Magnet       string
	Destination  string
	Status       string
	Started      bool
	Queued       bool
	Loaded       bool
	Percent      float32
	Downloaded   int64
	Size         int64
	DownloadRate float32
	UploadRate   float32
	Peers        int
	Seeders      int
	Files        []FileRow
}

// FileRow is one file inside a torrent.
type FileRow struct {
	Path      string
	Size      int64
	Completed int
	Chunks    int
	Percent   float32
	Started   bool
}

// Manager owns the engine, persistence and queue for the desktop app.
type Manager struct {
	mu           sync.Mutex
	eng          *engine.Engine
	pers         *engine.Persister
	store        *settings.Store
	dbPath       string
	torrentDir   string
	queued       []string
	completeSeen map[string]bool
	loopback     bool
	closed       bool
	lock         *engine.DirLock
}

// Config configures a Manager.
type Config struct {
	SettingsPath string
	DBPath       string
	TorrentDir   string
	DownloadDir  string // default download directory for new installs
	// LoopbackOnly disables DHT, trackers, UPnP and µTP and listens only
	// on loopback. Tests use it to stay fully local.
	LoopbackOnly bool
}

// New creates the manager, configures the engine, restores persisted
// torrents and reconciles the queue.
func New(cfg Config) (*Manager, error) {
	if cfg.SettingsPath == "" || cfg.DBPath == "" || cfg.TorrentDir == "" {
		return nil, &Error{Code: CodeConfigRequired}
	}
	if err := os.MkdirAll(filepath.Dir(cfg.DBPath), 0o755); err != nil {
		return nil, wrapError(CodeCreateDataDirectory, err)
	}
	dirLock, err := engine.AcquireDirLock(filepath.Dir(cfg.DBPath))
	if err != nil {
		return nil, wrapError(CodeDataDirLocked, err)
	}
	succeeded := false
	defer func() {
		if !succeeded {
			_ = dirLock.Release()
		}
	}()
	store, err := settings.Load(cfg.SettingsPath, cfg.DownloadDir)
	if err != nil {
		return nil, err
	}
	// A saved download directory may no longer exist or be usable (the
	// volume was unmounted, the folder was deleted, permissions changed).
	// That must not stop the app from starting: fall back to the default
	// download directory (the user's Downloads folder) and persist it so
	// the next launch starts cleanly too.
	s := store.Get()
	fallbacks := []string{
		settings.Defaults(cfg.DownloadDir).DownloadDir,
		filepath.Join(filepath.Dir(cfg.SettingsPath), "downloads"),
	}
	dir, err := usableDownloadDir(s.DownloadDir, fallbacks)
	if err != nil {
		return nil, wrapError(CodeCreateDownloadDirectory, err)
	}
	dir = resolveDir(dir)
	if dir != s.DownloadDir {
		log.Printf("download directory %q is unavailable; using %q instead", s.DownloadDir, dir)
		s.DownloadDir = dir
		if err := store.Set(s); err != nil {
			return nil, err
		}
	}
	eng := engine.New()
	m := &Manager{
		eng:          eng,
		store:        store,
		dbPath:       cfg.DBPath,
		torrentDir:   cfg.TorrentDir,
		completeSeen: map[string]bool{},
		loopback:     cfg.LoopbackOnly,
		lock:         dirLock,
	}
	for _, ih := range store.Get().Queued {
		if ih != "" && !m.isQueuedLocked(ih) {
			m.queued = append(m.queued, ih)
		}
	}
	if err := m.applyEngineConfig(store.Get()); err != nil {
		eng.Close()
		return nil, err
	}
	pers, err := engine.NewPersister(cfg.DBPath)
	if err != nil {
		eng.Close()
		return nil, wrapError(CodeOpenTorrentDatabase, err)
	}
	m.pers = pers
	eng.AttachPersister(pers)
	eng.RehydrateFromPersister()

	m.mu.Lock()
	m.reconcileLocked()
	for ih, t := range eng.GetTorrents() {
		if t != nil && t.Loaded && t.Percent >= 100 {
			m.completeSeen[ih] = true
		}
	}
	m.mu.Unlock()
	succeeded = true
	return m, nil
}

// resolveDir returns an absolute, cleaned directory path. Empty stays empty.
func resolveDir(dir string) string {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return ""
	}
	if abs, err := filepath.Abs(dir); err == nil {
		return filepath.Clean(abs)
	}
	return filepath.Clean(dir)
}

func engineConfig(s settings.Settings, torrentDir string) engine.Config {
	return engine.Config{
		// The manager starts torrents explicitly so it can enforce the
		// concurrent download limit.
		AutoStart:             false,
		DownloadDirectory:     s.DownloadDir,
		EnableUpload:          true,
		EnableSeeding:         s.EnableSeeding,
		IncomingPort:          s.IncomingPort,
		TorrentStoreDirectory: torrentDir,
		MaxDownloadRate:       s.MaxDownloadRateKBps * 1024,
		MaxUploadRate:         s.MaxUploadRateKBps * 1024,
	}
}

// ensureDownloadDir creates dir when missing and verifies it is a
// writable directory, so a deleted folder whose parent still exists is
// recreated while an uncreatable or read-only one is reported.
func ensureDownloadDir(dir string) error {
	if strings.TrimSpace(dir) == "" {
		return fmt.Errorf("download directory is empty")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	info, err := os.Stat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%s is not a directory", dir)
	}
	probe, err := os.CreateTemp(dir, ".intunja-write-test-*")
	if err != nil {
		return err
	}
	name := probe.Name()
	if err := probe.Close(); err != nil {
		_ = os.Remove(name)
		return err
	}
	return os.Remove(name)
}

// usableDownloadDir returns the first usable directory among preferred and
// fallbacks, creating it when needed. Duplicates are tried only once.
func usableDownloadDir(preferred string, fallbacks []string) (string, error) {
	seen := map[string]bool{}
	var lastErr error
	for _, dir := range append([]string{preferred}, fallbacks...) {
		dir = strings.TrimSpace(dir)
		if dir == "" {
			continue
		}
		if key := filepath.Clean(dir); !seen[key] {
			seen[key] = true
		} else {
			continue
		}
		if err := ensureDownloadDir(dir); err != nil {
			lastErr = err
			continue
		}
		return dir, nil
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("no download directory configured")
	}
	return "", lastErr
}

func (m *Manager) engineConfigFor(s settings.Settings) engine.Config {
	cfg := engineConfig(s, m.torrentDir)
	if m.loopback {
		cfg.DisableDHT = true
		cfg.DisableTrackers = true
		cfg.DisableUTP = true
		cfg.NoDefaultPortForwarding = true
		cfg.LoopbackOnly = true
	}
	return cfg
}

func (m *Manager) applyEngineConfig(s settings.Settings) error {
	if err := ensureDownloadDir(s.DownloadDir); err != nil {
		return wrapError(CodeCreateDownloadDirectory, err)
	}
	if err := m.eng.Configure(m.engineConfigFor(s)); err != nil {
		return wrapError(CodeConfigureTorrentEngine, err)
	}
	return nil
}

// Settings returns the current preferences.
func (m *Manager) Settings() settings.Settings { return m.store.Get() }

// SettingsPath returns the settings file path.
func (m *Manager) SettingsPath() string { return m.store.Path() }

// ApplySettings saves new preferences and applies the ones the engine needs.
func (m *Manager) ApplySettings(next settings.Settings) error {
	if err := next.Validate(); err != nil {
		return err
	}
	old := m.store.Get()
	next = next.Normalize(old.DownloadDir)
	next.DownloadDir = resolveDir(next.DownloadDir)
	// Keep the existing queue; queued hashes are managed by the manager.
	next.Queued = old.Queued
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return errManagerClosed
	}
	if m.engineConfigFor(old) != m.engineConfigFor(next) {
		if err := m.applyEngineConfig(next); err != nil {
			return err
		}
		if m.pers != nil {
			m.eng.RehydrateFromPersister()
		}
	}
	if err := m.store.Set(next); err != nil {
		return wrapError(CodeSaveSettings, err)
	}
	m.reconcileLocked()
	return nil
}

// Close stops the engine, closes the database and releases the data-dir lock.
func (m *Manager) Close() error {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return nil
	}
	m.closed = true
	pers := m.pers
	m.pers = nil
	lock := m.lock
	m.lock = nil
	m.mu.Unlock()
	m.eng.DetachPersister()
	m.eng.Close()
	var firstErr error
	if pers != nil {
		firstErr = pers.Close()
	}
	if lock != nil {
		if err := lock.Release(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// IsClosed reports whether Close was called.
func (m *Manager) IsClosed() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.closed
}

// AddMagnet adds a magnet link and queues or starts it.
func (m *Manager) AddMagnet(rawURI, destination string) (Row, error) {
	cleanURI, _, err := engine.SanitizeMagnet(rawURI)
	if err != nil {
		return Row{}, invalidSourceDetail(err.Error())
	}
	spec, err := torrent.TorrentSpecFromMagnetUri(cleanURI)
	if err != nil {
		return Row{}, invalidSourceDetail(err.Error())
	}
	ih := spec.InfoHash.HexString()
	if ih == "" {
		return Row{}, invalidSourceNoInfoHash()
	}
	destination = resolveDir(destination)

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return Row{}, errManagerClosed
	}
	if m.hasTorrentLocked(ih) {
		return Row{}, ErrDuplicate
	}
	if err := m.eng.NewMagnetAt(rawURI, destination); err != nil {
		return Row{}, wrapError(CodeAddMagnet, err)
	}
	m.admitNewLocked(ih)
	return m.rowLocked(ih, m.eng.GetTorrents(), m.persistedInfoLocked())
}

// AddTorrentFile adds a .torrent file and queues or starts it.
func (m *Manager) AddTorrentFile(path, destination string) (Row, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return Row{}, invalidSourceNoFile()
	}
	mi, err := metainfo.LoadFromFile(path)
	if err != nil {
		return Row{}, invalidSourceDetail(err.Error())
	}
	ih := mi.HashInfoBytes().HexString()

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return Row{}, errManagerClosed
	}
	if m.hasTorrentLocked(ih) {
		return Row{}, ErrDuplicate
	}
	if err := m.eng.NewTorrentFileAt(path, resolveDir(destination)); err != nil {
		return Row{}, wrapError(CodeAddTorrentFile, err)
	}
	m.admitNewLocked(ih)
	return m.rowLocked(ih, m.eng.GetTorrents(), m.persistedInfoLocked())
}

func (m *Manager) hasTorrentLocked(ih string) bool {
	if _, ok := m.eng.GetTorrents()[ih]; ok {
		return true
	}
	return false
}

// admitNewLocked starts a newly added torrent when a slot is free, or puts
// it in the queue. Caller must hold m.mu.
func (m *Manager) admitNewLocked(ih string) {
	if len(m.activeLocked(m.eng.GetTorrents())) < m.maxConcurrent() {
		if err := m.eng.StartTorrent(ih); err == nil {
			return
		}
	}
	m.enqueueLocked(ih)
	m.saveQueuedLocked()
}

func (m *Manager) isQueuedLocked(ih string) bool {
	for _, q := range m.queued {
		if q == ih {
			return true
		}
	}
	return false
}

func (m *Manager) removeQueuedLocked(ih string) bool {
	for i, q := range m.queued {
		if q == ih {
			copy(m.queued[i:], m.queued[i+1:])
			m.queued = m.queued[:len(m.queued)-1]
			return true
		}
	}
	return false
}

func (m *Manager) enqueueLocked(ih string) {
	if !m.isQueuedLocked(ih) {
		m.queued = append(m.queued, ih)
	}
}

// isComplete reports whether a torrent is fully downloaded. Completed torrents
// that keep seeding do not hold a concurrent download slot.
func isComplete(t *engine.Torrent) bool {
	return t != nil && t.Loaded && t.Percent >= 100
}

func (m *Manager) maxConcurrent() int {
	n := m.store.Get().MaxConcurrent
	if n < 1 {
		n = 1
	}
	return n
}

// activeLocked returns sorted active (started, not queued, not complete)
// hashes.
func (m *Manager) activeLocked(ts map[string]*engine.Torrent) []string {
	var out []string
	for ih, t := range ts {
		if t != nil && t.Started && !m.isQueuedLocked(ih) && !isComplete(t) {
			out = append(out, ih)
		}
	}
	sort.Strings(out)
	return out
}

func (m *Manager) saveQueuedLocked() {
	m.store.SetQueued(append([]string(nil), m.queued...))
}

// reconcileLocked enforces the queue after load or a settings change.
// Caller must hold m.mu.
func (m *Manager) reconcileLocked() {
	oldQueued := append([]string(nil), m.queued...)
	ts := m.eng.GetTorrents()
	kept := make([]string, 0, len(m.queued))
	for _, ih := range m.queued {
		if _, ok := ts[ih]; !ok {
			continue
		}
		kept = append(kept, ih)
	}
	m.queued = kept
	// Queued entries must be stopped (for example after a restart where
	// the torrent was saved as started before the limit was lowered).
	for _, ih := range m.queued {
		if t := ts[ih]; t != nil && t.Started {
			_ = m.eng.StopTorrent(ih)
			t.Started = false
		}
	}
	max := m.maxConcurrent()
	active := m.activeLocked(ts)
	if len(active) > max {
		for _, ih := range active[max:] {
			if err := m.eng.StopTorrent(ih); err == nil {
				m.enqueueLocked(ih)
			}
		}
		active = active[:max]
	}
	// Fill free slots from the queue in FIFO order (oldest addition first).
	waiting := make([]string, 0, len(m.queued))
	for i, ih := range m.queued {
		if len(active) >= max {
			waiting = append(waiting, m.queued[i:]...)
			break
		}
		if err := m.eng.StartTorrent(ih); err != nil {
			waiting = append(waiting, ih)
			continue
		}
		active = append(active, ih)
	}
	m.queued = waiting
	if !sameQueue(oldQueued, m.queued) {
		m.saveQueuedLocked()
	}
}

func sameQueue(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// Start resumes a torrent. It returns ErrQueueFull when no slot is free.
func (m *Manager) Start(ih string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return errManagerClosed
	}
	ts := m.eng.GetTorrents()
	t, ok := ts[ih]
	if !ok {
		return ErrNotFound
	}
	if t.Started && !m.isQueuedLocked(ih) {
		return nil
	}
	wasQueued := m.isQueuedLocked(ih)
	if len(m.activeLocked(ts)) >= m.maxConcurrent() {
		// Keep it queued and tell the caller to free a slot first.
		return ErrQueueFull
	}
	oldQueue := append([]string(nil), m.queued...)
	m.removeQueuedLocked(ih)
	if err := m.eng.StartTorrent(ih); err != nil {
		if wasQueued {
			m.queued = oldQueue
		}
		m.saveQueuedLocked()
		return err
	}
	m.saveQueuedLocked()
	return nil
}

// Stop pauses a torrent and starts the next queued torrent when one waits.
func (m *Manager) Stop(ih string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return errManagerClosed
	}
	if _, ok := m.eng.GetTorrents()[ih]; !ok {
		return ErrNotFound
	}
	m.removeQueuedLocked(ih)
	err := m.eng.StopTorrent(ih)
	m.reconcileLocked()
	return err
}

// Delete removes a torrent from the list. The engine drops the torrent and
// releases its files first; when deleteFiles is true, the downloaded files,
// their .part files and the stored .torrent copy are removed afterwards.
func (m *Manager) Delete(ih string, deleteFiles bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return errManagerClosed
	}
	ts := m.eng.GetTorrents()
	t, ok := ts[ih]
	if !ok {
		return ErrNotFound
	}
	info := m.persistedInfoLocked()[ih]
	if err := m.eng.DeleteTorrent(ih); err != nil {
		return err
	}
	m.removeQueuedLocked(ih)
	delete(m.completeSeen, ih)
	if deleteFiles {
		dest := info.destination
		if dest == "" {
			dest = m.store.Get().DownloadDir
		}
		deleteTorrentFiles(dest, t)
		if info.torrentPath != "" {
			_ = os.Remove(info.torrentPath)
		}
	}
	m.reconcileLocked()
	return nil
}

func deleteTorrentFiles(dest string, t *engine.Torrent) {
	if t == nil || dest == "" {
		return
	}
	base, err := filepath.Abs(dest)
	if err != nil {
		return
	}
	for _, f := range t.Files {
		if f == nil || f.Path == "" {
			continue
		}
		p := filepath.Join(base, filepath.FromSlash(f.Path))
		rel, err := filepath.Rel(base, p)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			continue
		}
		_ = os.Remove(p + ".part")
		_ = os.Remove(p)
		// Remove empty parent directories, stopping at the destination.
		for dir := filepath.Dir(p); dir != base && strings.HasPrefix(dir, base+string(filepath.Separator)); dir = filepath.Dir(dir) {
			if err := os.Remove(dir); err != nil {
				break
			}
		}
	}
}

// StartFile resumes one file of a torrent. Starting a queued or paused
// torrent's file must not bypass the concurrent download limit.
func (m *Manager) StartFile(ih, path string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return errManagerClosed
	}
	ts := m.eng.GetTorrents()
	t, ok := ts[ih]
	if !ok {
		return ErrNotFound
	}
	if t.Started && !m.isQueuedLocked(ih) {
		return m.eng.StartFile(ih, path)
	}
	if len(m.activeLocked(ts)) >= m.maxConcurrent() {
		return ErrQueueFull
	}
	oldQueue := append([]string(nil), m.queued...)
	m.removeQueuedLocked(ih)
	if err := m.eng.StartFile(ih, path); err != nil {
		m.queued = oldQueue
		m.saveQueuedLocked()
		return err
	}
	m.saveQueuedLocked()
	return nil
}

// StopFile pauses one file of a torrent.
func (m *Manager) StopFile(ih, path string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return errManagerClosed
	}
	return m.eng.StopFile(ih, path)
}

// Destination returns the effective download directory for a torrent.
func (m *Manager) Destination(ih string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	info := m.persistedInfoLocked()[ih]
	if info.destination != "" {
		return info.destination
	}
	return m.store.Get().DownloadDir
}

// RevealTarget returns a path to show in the file manager: the first file of
// the torrent when it exists, otherwise its destination directory.
func (m *Manager) RevealTarget(ih string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	t := m.eng.GetTorrents()[ih]
	info := m.persistedInfoLocked()[ih]
	dest := info.destination
	if dest == "" {
		dest = m.store.Get().DownloadDir
	}
	if t != nil {
		for _, f := range t.Files {
			if f == nil || f.Path == "" {
				continue
			}
			p := filepath.Join(dest, filepath.FromSlash(f.Path))
			if _, err := os.Stat(p); err == nil {
				return p
			}
		}
	}
	return dest
}

// Magnet returns the stored magnet link for a torrent.
func (m *Manager) Magnet(ih string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.persistedInfoLocked()[ih].magnet
}

type persistedInfo struct {
	magnet      string
	destination string
	torrentPath string
}

func (m *Manager) persistedInfoLocked() map[string]persistedInfo {
	out := map[string]persistedInfo{}
	if m.pers == nil {
		return out
	}
	rows, err := m.pers.GetAllTorrents()
	if err != nil {
		return out
	}
	for _, r := range rows {
		out[r["infohash"]] = persistedInfo{magnet: r["magnet"], destination: r["destination"], torrentPath: r["torrent_path"]}
	}
	return out
}

// Snapshot returns the current rows sorted by name then hash.
func (m *Manager) Snapshot() []Row {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil
	}
	return m.snapshotLocked()
}

func (m *Manager) snapshotLocked() []Row {
	ts := m.eng.GetTorrents()
	info := m.persistedInfoLocked()
	rows := make([]Row, 0, len(ts))
	for ih := range ts {
		r, err := m.rowLocked(ih, ts, info)
		if err == nil {
			rows = append(rows, r)
		}
	}
	sort.Slice(rows, func(i, j int) bool {
		a, b := strings.ToLower(rows[i].Name), strings.ToLower(rows[j].Name)
		if a == b {
			return rows[i].InfoHash < rows[j].InfoHash
		}
		if a == "" {
			return false
		}
		if b == "" {
			return true
		}
		return a < b
	})
	return rows
}

func (m *Manager) rowLocked(ih string, ts map[string]*engine.Torrent, info map[string]persistedInfo) (Row, error) {
	t, ok := ts[ih]
	if !ok || t == nil {
		return Row{}, ErrNotFound
	}
	pi := info[ih]
	dest := pi.destination
	if dest == "" {
		dest = m.store.Get().DownloadDir
	}
	queued := m.isQueuedLocked(ih)
	status := StatusPaused
	switch {
	case queued:
		status = StatusQueued
	case t.Started && !t.Loaded:
		status = StatusFetching
	case t.Started && t.Percent >= 100 && m.store.Get().EnableSeeding:
		status = StatusSeeding
	case t.Started:
		status = StatusDownloading
	case t.Loaded && t.Percent >= 100:
		status = StatusCompleted
	}
	r := Row{
		InfoHash:     ih,
		Name:         t.Name,
		Magnet:       pi.magnet,
		Destination:  dest,
		Status:       status,
		Started:      t.Started,
		Queued:       queued,
		Loaded:       t.Loaded,
		Percent:      t.Percent,
		Downloaded:   t.Downloaded,
		Size:         t.Size,
		DownloadRate: t.DownloadRate,
		UploadRate:   t.UploadRate,
		Peers:        t.Peers,
		Seeders:      t.Seeders,
	}
	if r.Name == "" {
		r.Name = t.InfoHash
	}
	for _, f := range t.Files {
		if f == nil {
			continue
		}
		r.Files = append(r.Files, FileRow{
			Path:      f.Path,
			Size:      f.Size,
			Completed: f.Completed,
			Chunks:    f.Chunks,
			Percent:   f.Percent,
			Started:   f.Started,
		})
	}
	return r, nil
}

// Poll returns a fresh snapshot and completion events for newly finished
// torrents. The desktop calls it on a timer while the app runs, so
// completion notifications work even when the window is hidden.
func (m *Manager) Poll() ([]Row, []Event) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil, nil
	}
	// A finished download frees its slot; promote the next queued torrent.
	m.reconcileLocked()
	rows := m.snapshotLocked()
	var events []Event
	present := map[string]bool{}
	for _, r := range rows {
		present[r.InfoHash] = true
		done := r.Loaded && r.Percent >= 100
		if done && !m.completeSeen[r.InfoHash] {
			m.completeSeen[r.InfoHash] = true
			events = append(events, Event{Kind: EventCompleted, InfoHash: r.InfoHash, Name: r.Name})
		} else if !done {
			delete(m.completeSeen, r.InfoHash)
		}
	}
	for ih := range m.completeSeen {
		if !present[ih] {
			delete(m.completeSeen, ih)
		}
	}
	return rows, events
}

// ActiveSummary returns total download and upload rates in bytes per second.
func (m *Manager) ActiveSummary(rows []Row) (down, up float32, active int) {
	for _, r := range rows {
		if r.Started && !r.Queued {
			active++
			down += r.DownloadRate
			up += r.UploadRate
		}
	}
	return down, up, active
}
