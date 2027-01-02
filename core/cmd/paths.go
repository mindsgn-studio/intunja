package cmd

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/mindsgn-studio/intunja/core/engine"
	"github.com/mindsgn-studio/intunja/core/settings"
)

// userPaths resolves where Intunja keeps its per-user state. Everything is
// anchored to the user's config/home directories, never to the directory
// the binary happened to be launched from.
type userPaths struct {
	ConfigPath        string
	DBPath            string
	DownloadDirectory string
	TorrentStoreDir   string
}

func resolvePaths(configPath string) userPaths {
	if configPath == "" {
		configPath = defaultConfigPath()
	}
	dir := filepath.Dir(configPath)
	return userPaths{
		ConfigPath:        configPath,
		DBPath:            filepath.Join(dir, "intunja.db"),
		DownloadDirectory: defaultDownloadDir(),
		TorrentStoreDir:   filepath.Join(dir, "torrents"),
	}
}

func defaultConfigPath() string {
	dir, err := os.UserConfigDir()
	if err != nil || dir == "" {
		home, herr := os.UserHomeDir()
		if herr != nil {
			return "config.json"
		}
		dir = filepath.Join(home, ".config")
	}
	return filepath.Join(dir, "intunja", "config.json")
}

func defaultDownloadDir() string {
	home, err := os.UserHomeDir()
	if err == nil && home != "" {
		return filepath.Join(home, "Downloads", "intunja")
	}
	dir, derr := os.UserConfigDir()
	if derr != nil || dir == "" {
		return "downloads"
	}
	return filepath.Join(dir, "intunja", "downloads")
}

// defaultConfig returns the old engine-style configuration used by releases
// before the TUI switched to the shared settings store. It is kept to read
// and migrate that file and for the legacy database path.
func defaultConfig(paths userPaths) engine.Config {
	return engine.Config{
		AutoStart:             true,
		DisableEncryption:     false,
		DownloadDirectory:     paths.DownloadDirectory,
		EnableUpload:          true,
		EnableSeeding:         true,
		IncomingPort:          50007,
		TorrentStoreDirectory: paths.TorrentStoreDir,
	}
}

// legacyConfigKeys are the JSON keys written by the old engine.Config file.
var legacyConfigKeys = []string{
	"DownloadDirectory",
	"IncomingPort",
	"TorrentStoreDirectory",
	"EnableSeeding",
	"MaxDownloadRate",
	"MaxUploadRate",
	"AutoStart",
}

// migrateLegacyConfig converts a pre-Phase-3 engine.Config JSON file at path
// into the shared settings format. The old file is read with the same
// defaults and validation as before; an absent, already-migrated or corrupt
// file is left for the shared settings loader (which creates defaults or
// keeps a .corrupt copy).
func migrateLegacyConfig(path string) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("read legacy config: %w", err)
	}
	var probe map[string]json.RawMessage
	if err := json.Unmarshal(raw, &probe); err != nil {
		return nil
	}
	legacy := false
	for _, key := range legacyConfigKeys {
		if _, ok := probe[key]; ok {
			legacy = true
			break
		}
	}
	if !legacy {
		return nil
	}
	paths := resolvePaths(path)
	cfg := defaultConfig(paths)
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return fmt.Errorf("parse legacy config %s: %w", path, err)
	}
	if cfg.DownloadDirectory == "" {
		cfg.DownloadDirectory = paths.DownloadDirectory
	}
	if cfg.TorrentStoreDirectory == "" {
		cfg.TorrentStoreDirectory = paths.TorrentStoreDir
	}
	if err := cfg.Validate(); err != nil {
		return fmt.Errorf("invalid legacy config %s: %w", path, err)
	}
	s := settings.Defaults(cfg.DownloadDirectory)
	s.IncomingPort = cfg.IncomingPort
	s.EnableSeeding = cfg.EnableSeeding
	s.MaxDownloadRateKBps = cfg.MaxDownloadRate / 1024
	s.MaxUploadRateKBps = cfg.MaxUploadRate / 1024
	if err := s.Validate(); err != nil {
		return fmt.Errorf("migrate config %s: %w", path, err)
	}
	if err := saveSettingsFile(path, s); err != nil {
		return fmt.Errorf("save migrated config: %w", err)
	}
	return nil
}

func saveSettingsFile(path string, s settings.Settings) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// migrateLegacyDB copies a pre-Phase-2 database (./downloads/intunja.db
// relative to the launch directory) to its new per-user location. It is a
// no-op if the destination already exists, if there is nothing to migrate,
// and it never modifies or deletes the legacy file.
func migrateLegacyDB(legacyPath, destPath string) error {
	if _, err := os.Stat(destPath); err == nil {
		return nil
	}
	in, err := os.Open(legacyPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	defer func() { _ = in.Close() }()
	if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
		return err
	}
	tmp := destPath + ".tmp"
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, destPath)
}
