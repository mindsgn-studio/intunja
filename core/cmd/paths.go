package cmd

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/mindsgn-studio/intunja/core/engine"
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

// loadConfig reads config from path, filling defaults for missing/empty
// fields, validating the result, and saving the normalized config back so
// users can discover and edit it. A missing file is created with defaults.
func loadConfig(path string) (engine.Config, error) {
	paths := resolvePaths(path)
	cfg := defaultConfig(paths)

	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			if serr := saveConfig(path, cfg); serr != nil {
				return cfg, fmt.Errorf("create default config: %w", serr)
			}
			return cfg, nil
		}
		return cfg, fmt.Errorf("read config: %w", err)
	}
	// Unmarshal over the defaults: absent fields keep default values,
	// explicitly-set false/0 values in the file win.
	if err := json.Unmarshal(data, &cfg); err != nil {
		return cfg, fmt.Errorf("parse config %s: %w", path, err)
	}
	def := defaultConfig(paths)
	if cfg.DownloadDirectory == "" {
		cfg.DownloadDirectory = def.DownloadDirectory
	}
	if cfg.TorrentStoreDirectory == "" {
		cfg.TorrentStoreDirectory = def.TorrentStoreDirectory
	}
	if err := cfg.Validate(); err != nil {
		return cfg, fmt.Errorf("invalid config %s: %w", path, err)
	}
	if err := saveConfig(path, cfg); err != nil {
		return cfg, fmt.Errorf("save config: %w", err)
	}
	return cfg, nil
}

func saveConfig(path string, cfg engine.Config) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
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
