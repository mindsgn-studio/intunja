package engine

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/anacrolix/torrent"
	"github.com/anacrolix/torrent/metainfo"
	"github.com/anacrolix/torrent/mse"
	"github.com/anacrolix/torrent/storage"
	"golang.org/x/time/rate"
)

// Engine wraps an anacrolix/torrent client. mut guards client, config, ts
// (and every stored *Torrent in it) and persister. Public methods lock mut
// themselves; helpers suffixed Locked require the caller to hold mut.
// GetTorrents returns deep copies so callers can never race the stored state.
type Engine struct {
	mut          sync.Mutex
	cacheDir     string
	client       *torrent.Client
	config       Config
	ts           map[string]*Torrent
	persister    *Persister
	storages     map[string]io.Closer
	desiredFiles map[string]map[string]bool
}

func New() *Engine {
	return &Engine{
		ts:           map[string]*Torrent{},
		storages:     map[string]io.Closer{},
		desiredFiles: map[string]map[string]bool{},
	}
}

type persistOp struct {
	Op           string
	InfoHash     string
	Name         string
	Magnet       string
	TorrentPath  string
	DesiredState string
	Destination  string
	FileStates   string
}

// AttachPersister attaches a Persister. Writes are synchronous (see persist),
// so there is no queue to drop or reorder operations on shutdown.
func (e *Engine) AttachPersister(p *Persister) {
	e.mut.Lock()
	defer e.mut.Unlock()
	e.persister = p
}

// DetachPersister clears the persister. In-flight writes already handed the
// *Persister pointer finish normally; callers close it afterwards.
func (e *Engine) DetachPersister() {
	e.mut.Lock()
	defer e.mut.Unlock()
	e.persister = nil
}

// persist runs op synchronously against the attached persister, if any.
// Callers invoke it without holding e.mut so SQLite latency never blocks
// other engine operations, and surface the error instead of dropping writes.
func (e *Engine) persist(op persistOp) error {
	e.mut.Lock()
	p := e.persister
	e.mut.Unlock()
	if p == nil {
		return nil
	}
	switch op.Op {
	case "upsert":
		if err := p.UpsertTorrent(op.InfoHash, op.Name, op.Magnet, op.TorrentPath, op.DesiredState); err != nil {
			return err
		}
		if op.Destination != "" {
			if err := p.SetTorrentDestination(op.InfoHash, op.Destination); err != nil {
				return err
			}
		}
		if op.FileStates != "" {
			if err := p.SetTorrentFileStates(op.InfoHash, op.FileStates); err != nil {
				return err
			}
		}
		return nil
	case "delete":
		return p.DeleteTorrent(op.InfoHash)
	}
	return nil
}

// Close stops the torrent client and releases per-torrent storage.
func (e *Engine) Close() {
	e.mut.Lock()
	client := e.client
	e.client = nil
	e.ts = map[string]*Torrent{}
	storages := e.storages
	e.storages = map[string]io.Closer{}
	e.desiredFiles = map[string]map[string]bool{}
	e.mut.Unlock()
	if client != nil {
		client.Close()
	}
	for _, c := range storages {
		_ = c.Close()
	}
}

// AddClientPeer connects another torrent client to a torrent already in the
// engine. Desktop integration tests use it to pair a local seeder without
// public trackers or DHT.
func (e *Engine) AddClientPeer(infohash string, peer *torrent.Client) error {
	ih, err := str2ih(infohash)
	if err != nil {
		return err
	}
	e.mut.Lock()
	t, ok := e.ts[ih.HexString()]
	var tt *torrent.Torrent
	if ok {
		tt = t.t
	}
	e.mut.Unlock()
	if !ok || tt == nil {
		return fmt.Errorf("missing torrent %x", ih)
	}
	tt.AddClientPeer(peer)
	return nil
}

// RehydrateFromPersister loads persisted torrents and re-adds them to the engine.
func (e *Engine) RehydrateFromPersister() {
	e.mut.Lock()
	p := e.persister
	client := e.client
	e.mut.Unlock()
	if p == nil || client == nil {
		return
	}
	rows, err := p.GetAllTorrents()
	if err != nil {
		log.Printf("rehydrate: failed to read persisted torrents: %v", err)
		return
	}
	e.mut.Lock()
	loopbackOnly := e.config.LoopbackOnly
	e.mut.Unlock()
	dropRestore := func(infohash, format string, args ...any) {
		log.Printf(format, args...)
		if infohash == "" {
			return
		}
		if err := p.DeleteTorrent(infohash); err != nil {
			log.Printf("rehydrate: drop failed row %s: %v", infohash, err)
		}
	}
	for _, r := range rows {
		magnet := r["magnet"]
		infohash := r["infohash"]
		desired := r["desired_state"]
		torrentPath := r["torrent_path"]
		destination := r["destination"]
		if fs := r["files_state"]; fs != "" {
			var states map[string]bool
			if err := json.Unmarshal([]byte(fs), &states); err == nil {
				e.mut.Lock()
				e.desiredFiles[infohash] = states
				e.mut.Unlock()
			}
		}
		var spec *torrent.TorrentSpec
		if magnet != "" {
			san, _, err := SanitizeMagnet(magnet)
			if err != nil {
				dropRestore(infohash, "rehydrate: invalid magnet for %s: %v", infohash, err)
				continue
			}
			spec, err = torrent.TorrentSpecFromMagnetUri(san)
			if err != nil {
				dropRestore(infohash, "rehydrate: failed to parse magnet %s: %v", infohash, err)
				continue
			}
			spec.PeerAddrs = filterPeerAddrs(spec.PeerAddrs, loopbackOnly)
		} else if torrentPath != "" {
			mi, err := metainfo.LoadFromFile(torrentPath)
			if err != nil {
				dropRestore(infohash, "rehydrate: failed to load torrent file %s: %v", torrentPath, err)
				continue
			}
			spec, err = torrent.TorrentSpecFromMetaInfoErr(mi)
			if err != nil {
				dropRestore(infohash, "rehydrate: failed to parse torrent file %s: %v", torrentPath, err)
				continue
			}
		} else {
			dropRestore(infohash, "rehydrate: torrent %s has no source", infohash)
			continue
		}
		closer, err := e.attachStorage(spec, destination)
		if err != nil {
			dropRestore(infohash, "rehydrate: storage for %s: %v", infohash, err)
			continue
		}
		tt, isNew, err := client.AddTorrentSpec(spec)
		if err != nil {
			if closer != nil {
				_ = closer.Close()
			}
			dropRestore(infohash, "rehydrate: failed to add torrent %s: %v", infohash, err)
			continue
		}
		ih := tt.InfoHash().HexString()
		if closer != nil {
			if !isNew {
				_ = closer.Close()
			} else {
				e.mut.Lock()
				e.storages[ih] = closer
				e.mut.Unlock()
			}
		}
		if err := e.newTorrent(tt, desired == "started"); err != nil {
			dropRestore(infohash, "rehydrate: failed to register %s: %v", infohash, err)
		}
	}
}

func (e *Engine) Config() Config {
	e.mut.Lock()
	defer e.mut.Unlock()
	return e.config
}

// clientConfigFor maps our Config onto an anacrolix client config.
// DisableEncryption selects plaintext-only MSE (header obfuscation still
// applies, as in the library default): no RC4 encryption is offered or
// accepted. The default selector prefers plaintext anyway, so this mainly
// prevents peers from negotiating RC4.
func clientConfigFor(c Config) *torrent.ClientConfig {
	config := torrent.NewDefaultClientConfig()
	config.DataDir = c.DownloadDirectory
	config.NoUpload = !c.EnableUpload
	config.Seed = c.EnableSeeding
	config.ListenPort = c.IncomingPort
	config.NoDHT = c.DisableDHT
	config.DisableTrackers = c.DisableTrackers
	config.DisableUTP = c.DisableUTP
	config.NoDefaultPortForwarding = c.NoDefaultPortForwarding
	if c.LoopbackOnly {
		config.ListenHost = torrent.LoopbackListenHost
	}
	if c.MaxDownloadRate > 0 {
		config.DownloadRateLimiter = rate.NewLimiter(rate.Limit(c.MaxDownloadRate), int(max(c.MaxDownloadRate, 32768)))
	}
	if c.MaxUploadRate > 0 {
		config.UploadRateLimiter = rate.NewLimiter(rate.Limit(c.MaxUploadRate), int(max(c.MaxUploadRate, 32768)))
	}
	if c.DisableEncryption {
		config.CryptoProvides = mse.CryptoMethodPlaintext
		config.CryptoSelector = func(provided mse.CryptoMethod) mse.CryptoMethod {
			if provided&mse.CryptoMethodPlaintext != 0 {
				return mse.CryptoMethodPlaintext
			}
			return 0
		}
	}
	return config
}

func (e *Engine) Configure(c Config) error {
	if err := c.Validate(); err != nil {
		return err
	}

	// Close the old client first: the new one usually listens on the same
	// port, which cannot be bound twice. Changing settings therefore causes
	// a short stop and rehydrate, not two clients at once.
	e.mut.Lock()
	old := e.client
	oldStorages := e.storages
	oldConfig := e.config
	e.client = nil
	e.config = c
	e.ts = map[string]*Torrent{} // the new client has no torrents yet
	e.storages = map[string]io.Closer{}
	e.desiredFiles = map[string]map[string]bool{}
	e.mut.Unlock()
	if old != nil {
		old.Close()
	}
	for _, sc := range oldStorages {
		_ = sc.Close()
	}

	config := clientConfigFor(c)
	client, err := torrent.NewClient(config)
	if err != nil {
		// Roll back to the previous configuration when it was working.
		if old != nil {
			if restore, rerr := torrent.NewClient(clientConfigFor(oldConfig)); rerr == nil {
				e.mut.Lock()
				e.client = restore
				e.config = oldConfig
				e.mut.Unlock()
				e.RehydrateFromPersister()
			}
		}
		return err
	}
	e.mut.Lock()
	e.client = client
	e.mut.Unlock()
	return nil
}

func desiredState(started bool) string {
	if started {
		return "started"
	}
	return "stopped"
}

func (e *Engine) NewMagnet(magnetURI string) error {
	return e.NewMagnetAt(magnetURI, "")
}

// NewMagnetAt adds a magnet link. A non-empty destination stores that
// torrent's files under destination instead of the engine's default
// DownloadDirectory.
func (e *Engine) NewMagnetAt(magnetURI, destination string) (err error) {
	safe, err := sanitizeMagnet(magnetURI)
	if err != nil {
		return err
	}
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("panic in AddMagnet: %v", r)
		}
	}()
	spec, err := torrent.TorrentSpecFromMagnetUri(safe)
	if err != nil {
		return err
	}
	return e.addTorrentSpec(spec, "", destination, magnetURI)
}

func (e *Engine) NewTorrent(spec *torrent.TorrentSpec) error {
	return e.addTorrentSpec(spec, "", "", "")
}

// NewTorrentFile adds a .torrent file. The file is copied into the
// configured torrent store (Config.TorrentStoreDirectory) and the stored
// copy's path is persisted, so the torrent can be restored after restart
// even if the original file is moved or deleted.
func (e *Engine) NewTorrentFile(path string) error {
	return e.NewTorrentFileAt(path, "")
}

// NewTorrentFileAt adds a .torrent file and stores its data under the
// given destination (or the engine default when empty).
func (e *Engine) NewTorrentFileAt(path, destination string) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("panic in NewTorrentFile: %v", r)
		}
	}()

	mi, err := metainfo.LoadFromFile(path)
	if err != nil {
		return fmt.Errorf("load torrent file: %w", err)
	}
	spec, err := torrent.TorrentSpecFromMetaInfoErr(mi)
	if err != nil {
		return fmt.Errorf("parse torrent file: %w", err)
	}

	e.mut.Lock()
	storeDir := e.config.TorrentStoreDirectory
	e.mut.Unlock()

	storedPath := ""
	if storeDir != "" {
		if err := os.MkdirAll(storeDir, 0o755); err != nil {
			return fmt.Errorf("create torrent store: %w", err)
		}
		storedPath = filepath.Join(storeDir, spec.InfoHash.HexString()+".torrent")
		if err := copyFile(path, storedPath); err != nil {
			return fmt.Errorf("store torrent file: %w", err)
		}
	}
	return e.addTorrentSpec(spec, storedPath, destination, "")
}

func copyFile(src, dst string) error {
	if absSrc, err1 := filepath.Abs(src); err1 == nil {
		if absDst, err2 := filepath.Abs(dst); err2 == nil && absSrc == absDst {
			return nil
		}
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	tmp := dst + ".tmp"
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := out.ReadFrom(in); err != nil {
		_ = out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, dst)
}

// attachStorage opens a file storage for one torrent when destination is
// set. Callers own the returned closer and close it when the torrent is
// removed or when adding failed.
func (e *Engine) attachStorage(spec *torrent.TorrentSpec, destination string) (io.Closer, error) {
	if destination == "" {
		return nil, nil
	}
	dir := filepath.Clean(destination)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("create download directory %s: %w", dir, err)
	}
	sc := storage.NewFile(dir)
	spec.Storage = sc
	return sc, nil
}

func (e *Engine) addTorrentSpec(spec *torrent.TorrentSpec, torrentPath, destination, magnetURI string) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("panic in AddTorrentSpec: %v", r)
		}
	}()

	e.mut.Lock()
	client := e.client
	autoStart := e.config.AutoStart
	loopbackOnly := e.config.LoopbackOnly
	e.mut.Unlock()
	if client == nil {
		return errors.New("engine not configured: call Configure first")
	}
	spec.PeerAddrs = filterPeerAddrs(spec.PeerAddrs, loopbackOnly)

	closer, err := e.attachStorage(spec, destination)
	if err != nil {
		return err
	}
	tt, isNew, err := client.AddTorrentSpec(spec)
	if err != nil {
		if closer != nil {
			_ = closer.Close()
		}
		return err
	}
	ih := tt.InfoHash().HexString()
	if closer != nil {
		if !isNew {
			_ = closer.Close()
		} else {
			e.mut.Lock()
			e.storages[ih] = closer
			e.mut.Unlock()
		}
	}
	if err := e.newTorrent(tt, autoStart); err != nil {
		return err
	}
	return e.persist(persistOp{
		Op:           "upsert",
		InfoHash:     ih,
		Name:         tt.Name(),
		Magnet:       magnetURI,
		TorrentPath:  torrentPath,
		DesiredState: desiredState(autoStart),
		Destination:  destination,
	})
}

// sanitizeMagnetFull is the single magnet sanitiser. It validates the URI,
// drops trackers with empty or unsupported schemes (reporting them), and
// preserves every other parameter verbatim (xt, dn, ws, x.pe, so, kt, ...).
func sanitizeMagnetFull(m string) (string, []string, error) {
	if strings.TrimSpace(m) == "" {
		return "", nil, errors.New("empty magnet URI")
	}
	if !strings.HasPrefix(m, "magnet:") {
		return "", nil, errors.New("invalid magnet URI: missing 'magnet:' scheme")
	}
	u, err := url.Parse(m)
	if err != nil {
		return "", nil, fmt.Errorf("invalid magnet URI: %w", err)
	}
	q := u.Query()
	if len(q["xt"]) == 0 {
		return "", nil, errors.New("magnet URI missing xt parameter")
	}
	newQ := url.Values{}
	var dropped []string
	for key, vals := range q {
		if key == "tr" {
			continue
		}
		for _, v := range vals {
			newQ.Add(key, v)
		}
	}
	for _, tr := range q["tr"] {
		tu, err := url.Parse(tr)
		if err != nil || tu.Scheme == "" {
			dropped = append(dropped, tr)
			continue
		}
		// Keep only http(s) and udp schemes commonly used by trackers.
		switch strings.ToLower(tu.Scheme) {
		case "http", "https", "udp":
			newQ.Add("tr", tr)
		default:
			dropped = append(dropped, tr)
		}
	}
	u.RawQuery = newQ.Encode()
	return u.String(), dropped, nil
}

// sanitizeMagnet validates/sanitizes for internal use (dropped trackers discarded).
func sanitizeMagnet(m string) (string, error) {
	s, _, err := sanitizeMagnetFull(m)
	return s, err
}

// SanitizeMagnet validates/sanitizes for display, returning dropped trackers
// so the caller can warn the user.
func SanitizeMagnet(m string) (string, []string, error) {
	return sanitizeMagnetFull(m)
}

func (e *Engine) newTorrent(tt *torrent.Torrent, desiredStart bool) error {
	e.mut.Lock()
	t, changed := e.upsertTorrentLocked(tt)
	if desiredStart {
		// Record the started state right away, including for magnets whose
		// metadata has not arrived yet, so a restart keeps them started.
		t.Started = true
		changed = true
	}
	ih, name := t.InfoHash, t.Name
	e.mut.Unlock()
	if changed {
		if err := e.persist(persistOp{Op: "upsert", InfoHash: ih, Name: name, DesiredState: desiredState(desiredStart)}); err != nil {
			log.Printf("persist new torrent %s: %v", ih, err)
		}
	}
	go func() {
		<-tt.GotInfo()
		// A saved (or caller-chosen) "stopped" state wins over AutoStart:
		// only an explicit desiredStart may auto-start here. A manual
		// StartTorrent issued before metadata arrived sets Started, and
		// must not be lost either.
		e.mut.Lock()
		stored, _ := e.upsertTorrentLocked(tt)
		fm := e.desiredFiles[ih]
		if fm != nil {
			for _, f := range stored.Files {
				if f == nil {
					continue
				}
				if wanted, ok := fm[f.Path]; ok {
					f.Started = wanted
				}
			}
		}
		manuallyStarted := stored != nil && stored.Started
		name := ""
		if stored != nil {
			name = stored.Name
		}
		var states []fileState
		if stored != nil {
			states = snapshotFileStates(stored)
		}
		e.mut.Unlock()
		// Metadata gives a magnet its real name; persist it now so a restart
		// before the next Poll/GetTorrents tick still shows the name.
		if name != "" {
			if err := e.persist(persistOp{Op: "upsert", InfoHash: ih, Name: name, DesiredState: desiredState(manuallyStarted)}); err != nil {
				log.Printf("persist metadata name %s: %v", ih, err)
			}
		}
		switch {
		case desiredStart && !manuallyStarted:
			_ = e.StartTorrent(ih)
		case manuallyStarted:
			startUnderlying(tt, states)
		default:
			tt.DisallowDataDownload()
			tt.DisallowDataUpload()
		}
	}()
	return nil
}

// startUnderlying (re-)enables transfer on an underlying torrent. Files
// marked started are scheduled individually; files marked stopped keep no
// priority, so a paused/stopped file is not fetched on resume. Without
// metadata there are no files to schedule yet; the GotInfo goroutine calls
// this again.
func startUnderlying(tt *torrent.Torrent, states []fileState) {
	if tt == nil {
		return
	}
	tt.AllowDataDownload()
	tt.AllowDataUpload()
	if tt.Info() == nil {
		return
	}
	hasHandles := false
	for _, s := range states {
		if s.uf != nil {
			hasHandles = true
			break
		}
	}
	if !hasHandles {
		// No per-file state/handle snapshot yet: fall back to
		// downloading everything.
		tt.DownloadAll()
		return
	}
	// Drop stopped files first, at file and piece level, before started
	// files raise any priorities. Raising every piece first (DownloadAll)
	// and lowering stopped pieces afterwards is racy: effective piece
	// priority is a max, and a peer picker goroutine can fetch a stopped
	// file's piece in the window before it is lowered again.
	for _, s := range states {
		if !s.started && s.uf != nil {
			s.uf.SetPriority(torrent.PiecePriorityNone)
		}
	}
	applyFileStates(tt, states)
	for _, s := range states {
		if s.started && s.uf != nil {
			s.uf.Download()
		}
	}
}

type fileState struct {
	started bool
	uf      *torrent.File
}

// snapshotFileStates copies per-file wanted flags + underlying handles.
// Caller must hold e.mut.
func snapshotFileStates(t *Torrent) []fileState {
	out := make([]fileState, 0, len(t.Files))
	for _, f := range t.Files {
		if f != nil {
			out = append(out, fileState{started: f.Started, uf: f.f})
		}
	}
	return out
}

// applyFileStates re-imposes per-file start/stop after operations like
// DownloadAll, whose piece-priority raise would otherwise override a
// stopped file (piece priority is a max, not a min, in anacrolix).
// Pieces shared with a started file stay wanted.
func applyFileStates(tt *torrent.Torrent, states []fileState) {
	if tt == nil {
		return
	}
	wanted := map[int]bool{}
	for _, s := range states {
		if s.started && s.uf != nil {
			for i := s.uf.BeginPieceIndex(); i < s.uf.EndPieceIndex(); i++ {
				wanted[i] = true
			}
		}
	}
	for _, s := range states {
		if s.started || s.uf == nil {
			continue
		}
		for i := s.uf.BeginPieceIndex(); i < s.uf.EndPieceIndex(); i++ {
			if !wanted[i] {
				tt.Piece(i).SetPriority(torrent.PiecePriorityNone)
			}
		}
	}
}

// GetTorrents refreshes stored state from the client and returns deep
// copies. Persistence happens only for torrents whose identity fields
// (new, name, loaded) actually changed, not on every one-second tick.
func (e *Engine) GetTorrents() map[string]*Torrent {
	e.mut.Lock()
	if e.client == nil {
		e.mut.Unlock()
		return nil
	}
	out := make(map[string]*Torrent, len(e.ts))
	var ops []persistOp
	for _, tt := range e.client.Torrents() {
		t, changed := e.upsertTorrentLocked(tt)
		if changed {
			ops = append(ops, persistOp{Op: "upsert", InfoHash: t.InfoHash, Name: t.Name, DesiredState: desiredState(t.Started)})
		}
		out[t.InfoHash] = copyTorrent(t)
	}
	e.mut.Unlock()
	for _, op := range ops {
		if err := e.persist(op); err != nil {
			log.Printf("persist torrent %s: %v", op.InfoHash, err)
		}
	}
	return out
}

func copyTorrent(t *Torrent) *Torrent {
	if t == nil {
		return nil
	}
	cp := *t
	if t.Files != nil {
		cp.Files = make([]*File, len(t.Files))
		for i, f := range t.Files {
			if f != nil {
				fc := *f
				cp.Files[i] = &fc
			}
		}
	}
	return &cp
}

// upsertTorrentLocked folds tt into the stored state. Caller must hold mut.
// It reports whether identity fields changed (new torrent, name or loaded
// state) — the only changes worth persisting from this path.
func (e *Engine) upsertTorrentLocked(tt *torrent.Torrent) (*Torrent, bool) {
	ih := tt.InfoHash().HexString()
	t, ok := e.ts[ih]
	if !ok {
		t = &Torrent{InfoHash: ih}
		e.ts[ih] = t
	}
	beforeName, beforeLoaded := t.Name, t.Loaded
	t.Update(tt)
	changed := !ok || t.Name != beforeName || t.Loaded != beforeLoaded
	return t, changed
}

// getTorrentLocked returns the stored torrent. Caller must hold mut and
// must finish using it before unlocking.
func (e *Engine) getTorrentLocked(infohash string) (*Torrent, error) {
	ih, err := str2ih(infohash)
	if err != nil {
		return nil, err
	}
	t, ok := e.ts[ih.HexString()]
	if !ok {
		return nil, fmt.Errorf("missing torrent %x", ih)
	}
	return t, nil
}

func (e *Engine) StartTorrent(infohash string) error {
	e.mut.Lock()
	t, err := e.getTorrentLocked(infohash)
	if err != nil {
		e.mut.Unlock()
		return err
	}
	if t.Started {
		e.mut.Unlock()
		return fmt.Errorf("already started")
	}
	// Per-file wanted flags are left alone: files default to wanted, and
	// StopFile may already have deselected some of them.
	t.Started = true
	tt, ih, name := t.t, t.InfoHash, t.Name
	states := snapshotFileStates(t)
	e.mut.Unlock()

	if tt != nil {
		startUnderlying(tt, states)
	}
	return e.persist(persistOp{Op: "upsert", InfoHash: ih, Name: name, DesiredState: "started"})
}

func (e *Engine) StopTorrent(infohash string) error {
	e.mut.Lock()
	t, err := e.getTorrentLocked(infohash)
	if err != nil {
		e.mut.Unlock()
		return err
	}
	if !t.Started {
		e.mut.Unlock()
		return fmt.Errorf("already stopped")
	}
	t.Started = false
	tt, ih, name := t.t, t.InfoHash, t.Name
	e.mut.Unlock()

	// Pause in place. Dropping the torrent here (the old behaviour) made
	// resume impossible without re-adding it from scratch.
	if tt != nil {
		tt.DisallowDataDownload()
		tt.DisallowDataUpload()
	}
	return e.persist(persistOp{Op: "upsert", InfoHash: ih, Name: name, DesiredState: "stopped"})
}

func (e *Engine) DeleteTorrent(infohash string) error {
	ih, err := str2ih(infohash)
	if err != nil {
		return err
	}
	e.mut.Lock()
	t, err := e.getTorrentLocked(infohash)
	if err != nil {
		e.mut.Unlock()
		return err
	}
	delete(e.ts, t.InfoHash)
	delete(e.desiredFiles, t.InfoHash)
	closer := e.storages[t.InfoHash]
	delete(e.storages, t.InfoHash)
	client := e.client
	storeDir := e.config.TorrentStoreDirectory
	e.mut.Unlock()
	if closer != nil {
		_ = closer.Close()
	}

	_ = os.Remove(filepath.Join(e.cacheDir, infohash+".torrent"))
	if storeDir != "" {
		_ = os.Remove(filepath.Join(storeDir, t.InfoHash+".torrent"))
	}
	if client != nil {
		if tt, ok := client.Torrent(ih); ok {
			tt.Drop()
		}
	}
	return e.persist(persistOp{Op: "delete", InfoHash: t.InfoHash})
}

func (e *Engine) findFileLocked(t *Torrent, path string) *File {
	for _, f := range t.Files {
		if f != nil && f.Path == path {
			return f
		}
	}
	return nil
}

func (e *Engine) StartFile(infohash, filepath string) error {
	e.mut.Lock()
	t, err := e.getTorrentLocked(infohash)
	if err != nil {
		e.mut.Unlock()
		return err
	}
	f := e.findFileLocked(t, filepath)
	if f == nil {
		e.mut.Unlock()
		return fmt.Errorf("missing file %s", filepath)
	}
	if f.Started {
		e.mut.Unlock()
		return fmt.Errorf("already started")
	}
	t.Started = true
	f.Started = true
	uf, tt := f.f, t.t
	statesJSON := e.encodeDesiredFileStatesLocked(t)
	ih, name := t.InfoHash, t.Name
	e.mut.Unlock()

	// Actually schedule the file's pieces for download. Before metadata
	// loads there is no underlying file yet; StartTorrent's DownloadAll
	// then covers it, and the Started flag above records the intent.
	if uf != nil {
		uf.Download() // file priority normal; pieces become wanted
	}
	if tt != nil {
		tt.AllowDataDownload()
		tt.AllowDataUpload()
	}
	return e.persist(persistOp{Op: "upsert", InfoHash: ih, Name: name, DesiredState: "started", FileStates: statesJSON})
}

func (e *Engine) StopFile(infohash, filepath string) error {
	e.mut.Lock()
	t, err := e.getTorrentLocked(infohash)
	if err != nil {
		e.mut.Unlock()
		return err
	}
	f := e.findFileLocked(t, filepath)
	if f == nil {
		e.mut.Unlock()
		return fmt.Errorf("missing file %s", filepath)
	}
	if !f.Started {
		e.mut.Unlock()
		return fmt.Errorf("already stopped")
	}
	f.Started = false
	uf := f.f
	tt := t.t
	states := snapshotFileStates(t)
	statesJSON := e.encodeDesiredFileStatesLocked(t)
	ih, name, started := t.InfoHash, t.Name, t.Started
	e.mut.Unlock()

	// Drop this file's pieces to no priority; other files keep downloading.
	// Piece-level cancel is required because DownloadAll's piece-priority
	// raise would otherwise override the file-level priority.
	if uf != nil {
		uf.SetPriority(torrent.PiecePriorityNone)
	}
	applyFileStates(tt, states)
	return e.persist(persistOp{Op: "upsert", InfoHash: ih, Name: name, DesiredState: desiredState(started), FileStates: statesJSON})
}

// encodeDesiredFileStatesLocked saves the wanted flags of all files in a
// deterministic JSON map (path -> wanted). Caller must hold mut.
func (e *Engine) encodeDesiredFileStatesLocked(t *Torrent) string {
	m := make(map[string]bool, len(t.Files))
	for _, f := range t.Files {
		if f != nil {
			m[f.Path] = f.Started
		}
	}
	e.desiredFiles[t.InfoHash] = m
	b, err := json.Marshal(m)
	if err != nil {
		return ""
	}
	return string(b)
}

// filterPeerAddrs drops peer hints that point at private, loopback, link-local
// or unspecified addresses. Magnet links come from untrusted input, so they
// must not make the client probe local or LAN hosts. Loopback-only mode keeps
// loopback peers so local tests and local transfers keep working.
func filterPeerAddrs(addrs []string, loopbackOnly bool) []string {
	if len(addrs) == 0 {
		return addrs
	}
	out := make([]string, 0, len(addrs))
	for _, addr := range addrs {
		host := addr
		if h, _, err := net.SplitHostPort(addr); err == nil {
			host = h
		}
		ip := net.ParseIP(host)
		if ip != nil && blockedPeerIP(ip, loopbackOnly) {
			continue
		}
		out = append(out, addr)
	}
	return out
}

func blockedPeerIP(ip net.IP, loopbackOnly bool) bool {
	if ip.IsLoopback() {
		return !loopbackOnly
	}
	return ip.IsPrivate() || ip.IsUnspecified() || ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() || ip.IsMulticast()
}

func str2ih(str string) (metainfo.Hash, error) {
	var ih metainfo.Hash
	e, err := hex.Decode(ih[:], []byte(str))
	if err != nil {
		return ih, fmt.Errorf("invalid hex string")
	}
	if e != 20 {
		return ih, fmt.Errorf("invalid length")
	}
	return ih, nil
}
