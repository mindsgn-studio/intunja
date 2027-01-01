// Package settings stores the desktop app's user preferences as a small JSON
// file, written atomically.
package settings

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/mindsgn-studio/intunja/locales"
)

// Theme choices.
const (
	ThemeSystem = "system"
	ThemeLight  = "light"
	ThemeDark   = "dark"
)

// Settings are the user-facing preferences and queue state.
type Settings struct {
	DownloadDir         string   `json:"downloadDir"`
	MaxConcurrent       int      `json:"maxConcurrentDownloads"`
	MaxDownloadRateKBps int64    `json:"maxDownloadRateKBps"`
	MaxUploadRateKBps   int64    `json:"maxUploadRateKBps"`
	EnableSeeding       bool     `json:"enableSeeding"`
	IncomingPort        int      `json:"incomingPort"`
	StartAtLogin        bool     `json:"startAtLogin"`
	StartMinimized      bool     `json:"startMinimized"`
	CloseToTray         bool     `json:"closeToTray"`
	Notifications       bool     `json:"notifications"`
	TourSeen            bool     `json:"tourSeen,omitempty"`
	Theme               string   `json:"theme"`
	Queued              []string `json:"queued,omitempty"`
	WindowWidth         int      `json:"windowWidth,omitempty"`
	WindowHeight        int      `json:"windowHeight,omitempty"`
}

// Defaults returns settings suitable for a new install. downloadDir may be
// empty, in which case the platform Downloads folder is used.
func Defaults(downloadDir string) Settings {
	if downloadDir == "" {
		home, err := os.UserHomeDir()
		if err == nil && home != "" {
			downloadDir = filepath.Join(home, "Downloads", "Intunja")
		} else {
			downloadDir = filepath.Join(".", "downloads")
		}
	}
	return Settings{
		DownloadDir:         downloadDir,
		MaxConcurrent:       3,
		MaxDownloadRateKBps: 0,
		MaxUploadRateKBps:   0,
		EnableSeeding:       true,
		IncomingPort:        50007,
		CloseToTray:         true,
		Notifications:       true,
		Theme:               ThemeSystem,
	}
}

// Normalize fills invalid or empty fields with defaults and returns a copy.
func (s Settings) Normalize(downloadDir string) Settings {
	d := Defaults(downloadDir)
	if strings.TrimSpace(s.DownloadDir) == "" {
		s.DownloadDir = d.DownloadDir
	}
	if s.MaxConcurrent < 1 {
		s.MaxConcurrent = d.MaxConcurrent
	}
	if s.MaxConcurrent > 50 {
		s.MaxConcurrent = 50
	}
	if s.MaxDownloadRateKBps < 0 {
		s.MaxDownloadRateKBps = 0
	}
	if s.MaxUploadRateKBps < 0 {
		s.MaxUploadRateKBps = 0
	}
	if s.IncomingPort < 1 || s.IncomingPort > 65535 {
		s.IncomingPort = d.IncomingPort
	}
	switch s.Theme {
	case ThemeSystem, ThemeLight, ThemeDark:
	default:
		s.Theme = ThemeSystem
	}
	return s
}

// Validate reports settings that cannot be applied.
func (s Settings) Validate() error {
	if strings.TrimSpace(s.DownloadDir) == "" {
		return errors.New(locales.SettingsDownloadDirEmpty())
	}
	if strings.IndexByte(s.DownloadDir, 0) >= 0 {
		return errors.New(locales.SettingsDownloadDirInvalidChar())
	}
	if s.MaxConcurrent < 1 || s.MaxConcurrent > 50 {
		return errors.New(locales.SettingsMaxConcurrentRange())
	}
	if s.MaxDownloadRateKBps < 0 || s.MaxUploadRateKBps < 0 {
		return errors.New(locales.SettingsRateLimitsNegative())
	}
	if s.IncomingPort < 1 || s.IncomingPort > 65535 {
		return errors.New(locales.SettingsIncomingPortRange())
	}
	switch s.Theme {
	case ThemeSystem, ThemeLight, ThemeDark:
	default:
		return errors.New(locales.SettingsUnknownTheme(strconv.Quote(s.Theme)))
	}
	return nil
}

// localizedError wraps err with a translated message that keeps err in the
// error chain.
type localizedError struct {
	format func(string) string
	err    error
}

func (e localizedError) Error() string { return e.format(e.err.Error()) }
func (e localizedError) Unwrap() error { return e.err }

func wrapError(format func(string) string, err error) error {
	return localizedError{format: format, err: err}
}

// Store is a concurrency-safe settings file.
type Store struct {
	mu   sync.RWMutex
	path string
	s    Settings
}

// Load reads path, creating it with defaults when missing. A corrupt file is
// preserved beside the new one as path+".corrupt" and defaults are used.
func Load(path, downloadDir string) (*Store, error) {
	st := &Store{path: path, s: Defaults(downloadDir)}
	raw, err := os.ReadFile(path)
	if err != nil {
		if !os.IsNotExist(err) {
			return nil, wrapError(locales.ErrorReadSettings, err)
		}
		if err := st.saveLocked(); err != nil {
			return nil, err
		}
		return st, nil
	}
	loaded := Defaults(downloadDir)
	if err := json.Unmarshal(raw, &loaded); err != nil {
		_ = os.WriteFile(path+".corrupt", raw, 0o600)
		st.s = Defaults(downloadDir)
		if err := st.saveLocked(); err != nil {
			return nil, err
		}
		return st, nil
	}
	// An absent downloadDir key must keep the platform default; JSON
	// unmarshalling into a zero struct cannot tell absent from empty, so an
	// empty value is replaced by the default too.
	loaded = loaded.Normalize(downloadDir)
	if err := loaded.Validate(); err != nil {
		loaded = loaded.Normalize(downloadDir)
	}
	st.s = loaded
	return st, nil
}

// Get returns a deep copy of the current settings.
func (st *Store) Get() Settings {
	st.mu.RLock()
	defer st.mu.RUnlock()
	s := st.s
	s.Queued = append([]string(nil), st.s.Queued...)
	return s
}

// Set validates and atomically saves s.
func (st *Store) Set(s Settings) error {
	if err := s.Validate(); err != nil {
		return err
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	st.s = s
	return st.saveLocked()
}

// SetQueued persists the queue of waiting torrent hashes without changing
// other settings. It does not return an error; a failed queue write is not
// worth interrupting downloads for and will be retried on the next change.
func (st *Store) SetQueued(hashes []string) {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.s.Queued = append([]string(nil), hashes...)
	_ = st.saveLocked()
}

// Path returns the settings file path.
func (st *Store) Path() string { return st.path }

func (st *Store) saveLocked() error {
	if err := os.MkdirAll(filepath.Dir(st.path), 0o755); err != nil {
		return wrapError(locales.ErrorCreateSettingsDirectory, err)
	}
	data, err := json.MarshalIndent(st.s, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp, err := os.CreateTemp(filepath.Dir(st.path), ".settings-*.tmp")
	if err != nil {
		return wrapError(locales.ErrorWriteSettings, err)
	}
	tmpName := tmp.Name()
	cleanup := func() { _ = os.Remove(tmpName) }
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		cleanup()
		return wrapError(locales.ErrorWriteSettings, err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		cleanup()
		return wrapError(locales.ErrorSyncSettings, err)
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return wrapError(locales.ErrorCloseSettings, err)
	}
	if err := os.Rename(tmpName, st.path); err != nil {
		cleanup()
		return wrapError(locales.ErrorReplaceSettings, err)
	}
	return nil
}
