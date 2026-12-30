package engine

import (
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/anacrolix/torrent"
	"github.com/anacrolix/torrent/metainfo"
)

// Engine wraps an anacrolix/torrent client. mut guards client, config, ts
// (and every stored *Torrent in it) and persister. Public methods lock mut
// themselves; helpers suffixed Locked require the caller to hold mut.
// GetTorrents returns deep copies so callers can never race the stored state.
type Engine struct {
	mut       sync.Mutex
	cacheDir  string
	client    *torrent.Client
	config    Config
	ts        map[string]*Torrent
	persister *Persister
}

func New() *Engine {
	return &Engine{ts: map[string]*Torrent{}}
}

type persistOp struct {
	Op           string
	InfoHash     string
	Name         string
	Magnet       string
	TorrentPath  string
	DesiredState string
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
		return p.UpsertTorrent(op.InfoHash, op.Name, op.Magnet, op.TorrentPath, op.DesiredState)
	case "delete":
		return p.DeleteTorrent(op.InfoHash)
	}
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
	for _, r := range rows {
		magnet := r["magnet"]
		infohash := r["infohash"]
		desired := r["desired_state"]
		torrentPath := r["torrent_path"]
		if magnet != "" {
			// sanitize and add
			san, _, err := SanitizeMagnet(magnet)
			if err != nil {
				log.Printf("rehydrate: invalid magnet for %s: %v", infohash, err)
				continue
			}
			// directly add magnet and control desired start
			tt, err := client.AddMagnet(san)
			if err != nil {
				log.Printf("rehydrate: failed to add magnet %s: %v", infohash, err)
				continue
			}
			if err := e.newTorrent(tt, desired == "started"); err != nil {
				log.Printf("rehydrate: failed to register magnet %s: %v", infohash, err)
				continue
			}
			// proceed to next persisted row
			continue
		}
		// attempt to restore from a stored .torrent file path
		if torrentPath != "" {
			// Adding from a .torrent file is not implemented in rehydration yet.
			// Implementing this requires constructing a torrent spec from the
			// .torrent meta-info and calling client.AddTorrentSpec, which
			// depends on the anacrolix API. We'll skip for now and log.
			log.Printf("rehydrate: skipping torrent file restore for %s (path=%s)", infohash, torrentPath)
			continue
		}
		// TODO: support torrent_path restore
		_ = infohash
	}
}

func (e *Engine) Config() Config {
	e.mut.Lock()
	defer e.mut.Unlock()
	return e.config
}

func (e *Engine) Configure(c Config) error {
	if c.IncomingPort <= 0 {
		return fmt.Errorf("Invalid incoming port (%d)", c.IncomingPort)
	}

	config := torrent.NewDefaultClientConfig()
	config.DataDir = c.DownloadDirectory
	config.NoUpload = !c.EnableUpload
	config.Seed = c.EnableSeeding
	config.ListenPort = c.IncomingPort
	// Build the client without holding mut: NewClient binds listeners and
	// may block, and holding the lock across it would stall every call.
	client, err := torrent.NewClient(config)
	if err != nil {
		return err
	}
	e.mut.Lock()
	old := e.client
	e.client = client
	e.config = c
	e.ts = map[string]*Torrent{} // the new client has no torrents yet
	e.mut.Unlock()
	if old != nil {
		old.Close()
	}
	return nil
}

func desiredState(started bool) string {
	if started {
		return "started"
	}
	return "stopped"
}

func (e *Engine) NewMagnet(magnetURI string) (err error) {
	// defensive: validate magnet and sanitize trackers
	safe, err := sanitizeMagnet(magnetURI)
	if err != nil {
		return err
	}

	// Recover panics from the client library into a real error. The
	// deferred func must assign the named return: returning a value from
	// it (as the old code did) silently discards the recovered failure.
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("panic in AddMagnet: %v", r)
		}
	}()

	e.mut.Lock()
	client := e.client
	autoStart := e.config.AutoStart
	e.mut.Unlock()
	if client == nil {
		return errors.New("engine not configured: call Configure first")
	}

	tt, err := client.AddMagnet(safe)
	if err != nil {
		return err
	}
	if err := e.newTorrent(tt, autoStart); err != nil {
		return err
	}
	// Persist the original magnet URI so no parameters are lost on restore.
	return e.persist(persistOp{
		Op:           "upsert",
		InfoHash:     tt.InfoHash().HexString(),
		Name:         tt.Name(),
		Magnet:       magnetURI,
		DesiredState: desiredState(autoStart),
	})
}

func (e *Engine) NewTorrent(spec *torrent.TorrentSpec) (err error) {
	// Recover panics from the client library into a real error (see NewMagnet).
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("panic in AddTorrentSpec: %v", r)
		}
	}()

	e.mut.Lock()
	client := e.client
	autoStart := e.config.AutoStart
	e.mut.Unlock()
	if client == nil {
		return errors.New("engine not configured: call Configure first")
	}

	tt, _, err := client.AddTorrentSpec(spec)
	if err != nil {
		return err
	}
	if err := e.newTorrent(tt, autoStart); err != nil {
		return err
	}
	return e.persist(persistOp{
		Op:           "upsert",
		InfoHash:     tt.InfoHash().HexString(),
		Name:         tt.Name(),
		DesiredState: desiredState(autoStart),
	})
}

// sanitizeMagnet removes invalid trackers and validates the magnet URI.
// It returns a possibly modified magnet URI or an error if the input is invalid.
func sanitizeMagnet(m string) (string, error) {
	if strings.TrimSpace(m) == "" {
		return "", errors.New("empty magnet URI")
	}
	if !strings.HasPrefix(m, "magnet:") {
		return "", errors.New("invalid magnet URI: missing 'magnet:' scheme")
	}
	u, err := url.Parse(m)
	if err != nil {
		return "", fmt.Errorf("invalid magnet URI: %w", err)
	}
	// Ensure xt contains urn:btih
	q := u.Query()
	xts := q["xt"]
	if len(xts) == 0 {
		return "", errors.New("magnet URI missing xt parameter")
	}
	// Sanitize trackers: remove trackers with empty or unknown schemes
	goodTr := []string{}
	for _, tr := range q["tr"] {
		tu, err := url.Parse(tr)
		if err != nil || tu.Scheme == "" {
			// skip invalid tracker
			continue
		}
		// keep only http(s) and udp schemes commonly used by trackers
		switch strings.ToLower(tu.Scheme) {
		case "http", "https", "udp":
			goodTr = append(goodTr, tr)
		default:
			// skip unknown scheme
		}
	}
	// Rebuild query with sanitized trackers
	newQ := url.Values{}
	for _, xt := range xts {
		newQ.Add("xt", xt)
	}
	if dn := q.Get("dn"); dn != "" {
		newQ.Set("dn", dn)
	}
	for _, tr := range goodTr {
		newQ.Add("tr", tr)
	}
	u.RawQuery = newQ.Encode()
	return u.String(), nil
}

// SanitizeMagnet is an exported wrapper that returns the sanitized magnet URI
// along with a list of dropped trackers (for user-facing warnings).
func SanitizeMagnet(m string) (string, []string, error) {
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
	goodTr := []string{}
	dropped := []string{}
	for _, tr := range q["tr"] {
		tu, err := url.Parse(tr)
		if err != nil || tu.Scheme == "" {
			dropped = append(dropped, tr)
			continue
		}
		switch strings.ToLower(tu.Scheme) {
		case "http", "https", "udp":
			goodTr = append(goodTr, tr)
		default:
			dropped = append(dropped, tr)
		}
	}
	newQ := url.Values{}
	for _, xt := range q["xt"] {
		newQ.Add("xt", xt)
	}
	if dn := q.Get("dn"); dn != "" {
		newQ.Set("dn", dn)
	}
	for _, tr := range goodTr {
		newQ.Add("tr", tr)
	}
	u.RawQuery = newQ.Encode()
	return u.String(), dropped, nil
}

func (e *Engine) newTorrent(tt *torrent.Torrent, desiredStart bool) error {
	e.mut.Lock()
	t, changed := e.upsertTorrentLocked(tt)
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
		stored := e.ts[ih]
		manuallyStarted := stored != nil && stored.Started
		e.mut.Unlock()
		switch {
		case desiredStart && !manuallyStarted:
			_ = e.StartTorrent(ih)
		case manuallyStarted:
			startUnderlying(tt)
		default:
			tt.DisallowDataDownload()
			tt.DisallowDataUpload()
		}
	}()
	return nil
}

// startUnderlying (re-)enables transfer on an underlying torrent. Safe to
// call repeatedly and on a torrent that was paused with StopTorrent;
// DownloadAll is a no-op without metadata, hence the Info check.
func startUnderlying(tt *torrent.Torrent) {
	tt.AllowDataDownload()
	tt.AllowDataUpload()
	if tt.Info() != nil {
		tt.DownloadAll()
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
		return nil, fmt.Errorf("Missing torrent %x", ih)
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
		return fmt.Errorf("Already started")
	}
	t.Started = true
	for _, f := range t.Files {
		if f != nil {
			f.Started = true
		}
	}
	tt, ih, name := t.t, t.InfoHash, t.Name
	e.mut.Unlock()

	if tt != nil {
		startUnderlying(tt)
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
		return fmt.Errorf("Already stopped")
	}
	t.Started = false
	for _, f := range t.Files {
		if f != nil {
			f.Started = false
		}
	}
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
	client := e.client
	e.mut.Unlock()

	_ = os.Remove(filepath.Join(e.cacheDir, infohash+".torrent"))
	if client != nil {
		if tt, ok := client.Torrent(ih); ok {
			tt.Drop()
		}
	}
	return e.persist(persistOp{Op: "delete", InfoHash: t.InfoHash})
}

func (e *Engine) StartFile(infohash, filepath string) error {
	e.mut.Lock()
	defer e.mut.Unlock()
	t, err := e.getTorrentLocked(infohash)
	if err != nil {
		return err
	}
	var f *File
	for _, file := range t.Files {
		if file.Path == filepath {
			f = file
			break
		}
	}
	if f == nil {
		return fmt.Errorf("Missing file %s", filepath)
	}
	if f.Started {
		return fmt.Errorf("Already started")
	}
	t.Started = true
	f.Started = true
	return nil
}

func (e *Engine) StopFile(infohash, filepath string) error {
	return fmt.Errorf("Unsupported")
}

func str2ih(str string) (metainfo.Hash, error) {
	var ih metainfo.Hash
	e, err := hex.Decode(ih[:], []byte(str))
	if err != nil {
		return ih, fmt.Errorf("Invalid hex string")
	}
	if e != 20 {
		return ih, fmt.Errorf("Invalid length")
	}
	return ih, nil
}
